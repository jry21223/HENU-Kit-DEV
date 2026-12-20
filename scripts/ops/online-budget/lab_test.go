package budget

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"henukit.dev/portal-summary/internal/summary"
	"henukit.dev/quizcraft"
)

const bankJSON = `{"meta":{"name":"Synthetic","version":"v1","color":"#2563eb","total":1,"source_files":["test.md"],"chapters":[{"id":"ch01","name":"Arithmetic"}]},"questions":[{"id":"q0001","number":"1","type":"single","chapter_id":"ch01","chapter":"Arithmetic","content":"1+1=?","options":["1","2"],"answer":1,"analysis":""}]}`

type lab struct {
	wire                              meter
	sha, htmlDigest                   string
	pools                             []*pgxpool.Pool
	tls                               *http.Client
	cache                             *redis.Client
	dir                               string
	quiz                              *pgxpool.Pool
	home, catalog, bankID, catalogKey string
	summary                           *summary.Service
	client                            *http.Client
	children                          []*exec.Cmd
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func readHome(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("homepage fixture is not a regular file")
	}
	if info.Size() > 2<<20 {
		return nil, fmt.Errorf("homepage fixture exceeds 2 MiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(data, []byte("<main")) {
		return nil, fmt.Errorf("homepage fixture missing <main>")
	}
	return data, nil
}

func (l *lab) command(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.Dir = l.dir
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C", "HOME=" + l.dir}
	return c
}

func (l *lab) start(t *testing.T, socket string, c *exec.Cmd) {
	t.Helper()
	must(t, c.Start())
	l.children = append(l.children, c)
	t.Cleanup(func() {
		_ = c.Process.Signal(os.Interrupt)
		timer := time.AfterFunc(5*time.Second, func() { _ = c.Process.Kill() })
		defer timer.Stop()
		_ = c.Wait()
	})
	for range 200 {
		if _, err := os.Stat(filepath.Join(l.dir, socket)); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("private socket unavailable")
}

func (l *lab) database(t *testing.T, name, owner string) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dsn := "user=budget host=" + l.dir + " port=5432 sslmode=disable pool_max_conns=2 dbname="
	admin, err := pgxpool.New(ctx, dsn+"postgres")
	must(t, err)
	defer admin.Close()
	// The Unix socket exists before PostgreSQL finishes startup (57P03).
	// Wait for readiness without retrying CREATE DATABASE itself.
	for {
		err = admin.Ping(ctx)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("isolated PostgreSQL readiness: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	_, err = admin.Exec(ctx, "CREATE DATABASE "+name)
	must(t, err)
	cfg, err := pgxpool.ParseConfig(dsn + name)
	must(t, err)
	cfg.ConnConfig.DialFunc = l.wire.dial
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	must(t, err)
	t.Cleanup(pool.Close)
	l.pools = append(l.pools, pool)
	files, err := filepath.Glob("../../../" + owner + "/db/migrations/*.up.sql")
	must(t, err)
	if len(files) == 0 {
		t.Fatal("missing migrations for " + name)
	}
	for _, file := range files {
		script, err := os.ReadFile(file)
		must(t, err)
		if _, err = pool.Exec(ctx, string(script)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	return pool
}

func serve(t *testing.T, handler http.Handler) string {
	s := httptest.NewServer(handler)
	t.Cleanup(s.Close)
	return s.URL
}

func newLab(t *testing.T) *lab {
	t.Helper()
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "PG") {
			t.Setenv(strings.SplitN(e, "=", 2)[0], "")
		}
	}
	dir, err := os.MkdirTemp("/tmp", "hk722-")
	must(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	var fs syscall.Statfs_t
	must(t, syscall.Statfs(dir, &fs))
	if uint64(fs.Bavail)*uint64(fs.Bsize) < 4<<30 {
		t.Fatal("less than 4 GiB free")
	}
	tr := &http.Transport{}
	t.Cleanup(tr.CloseIdleConnections)
	l := &lab{dir: dir, client: &http.Client{Timeout: time.Second, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	must(t, l.command("initdb", "-D", "data", "-U", "budget", "-A", "trust", "--encoding=UTF8", "--no-locale", "-c", "max_connections=8", "-c", "max_worker_processes=1", "-c", "max_wal_senders=0", "-c", "autovacuum_max_workers=1").Run())
	l.start(t, ".s.PGSQL.5432", l.command("postgres", "-D", "data", "-k", dir, "-h", "", "-p", "5432", "-B", "1024", "-N", "8", "-c", "max_wal_size=128MB"))
	tr.DialContext = l.wire.dial
	l.quiz = l.database(t, "quiz", "products/quizcraft/go-service")
	importer, err := quizcraft.New(quizcraft.Config{Database: l.quiz, AllowTestBootstrapActivation: true})
	must(t, err)
	report, err := importer.ImportJSON(t.Context(), "budget", []byte(bankJSON))
	must(t, err)
	if !report.Accepted {
		t.Fatal("synthetic bank rejected")
	}
	l.bankID = report.BankID
	l.catalogKey = rand.Text() + rand.Text()
	handler, err := quizcraft.NewPracticeHTTP(quizcraft.PracticeHTTPConfig{Database: l.quiz, AuthHMACSecret: []byte(rand.Text() + rand.Text()), CatalogClientID: "portal-gateway", CatalogKeys: map[string]string{"active": l.catalogKey}})
	must(t, err)
	l.catalog = serve(t, handler)
	html := []byte("<main>synthetic</main>")
	if name := os.Getenv("BUDGET_HOME_HTML"); name != "" {
		html, err = readHome(name)
		must(t, err)
	}
	l.home = serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(html) }))
	sha, err := exec.Command("git", "rev-parse", "HEAD").Output()
	must(t, err)
	l.sha = strings.TrimSpace(string(sha))
	l.htmlDigest = digest(html)
	l.summary, err = summary.New(summary.Config{Version: "synthetic", CommitSHA: l.sha, DeployedAt: time.Now(), ReadinessURL: l.home, KeyProbes: []summary.Probe{{Name: "home", URL: l.home}}, EntryProbes: []summary.Probe{{Name: "quiz", URL: l.catalog + "/readyz"}}}, l.client)
	must(t, err)
	return l
}

func (l *lab) unpublish(t *testing.T) func() {
	var version string
	must(t, l.quiz.QueryRow(t.Context(), "SELECT active_version_id FROM quizcraft_banks WHERE id=$1", l.bankID).Scan(&version))
	_, err := l.quiz.Exec(t.Context(), "UPDATE quizcraft_banks SET active_version_id=NULL WHERE id=$1", l.bankID)
	must(t, err)
	return func() {
		_, err := l.quiz.Exec(t.Context(), "UPDATE quizcraft_banks SET active_version_id=$2 WHERE id=$1", l.bankID, version)
		must(t, err)
	}
}

func signed(ctx context.Context, method, base, path, key string) *http.Request {
	req, _ := http.NewRequestWithContext(ctx, method, base+path, nil)
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := make([]byte, 24)
	rand.Read(nonce)
	n := base64.RawURLEncoding.EncodeToString(nonce)
	mac := hmac.New(sha256.New, []byte(key))
	fmt.Fprintf(mac, "%s\n%s\n%s\n%s\n%x", method, path, stamp, n, sha256.Sum256(nil))
	req.SetBasicAuth("portal-gateway", key)
	req.Header.Set("X-Service-Id", "portal-gateway")
	req.Header.Set("X-Key-Id", "active")
	req.Header.Set("X-Request-Id", "req_"+rand.Text())
	req.Header.Set("X-Timestamp", stamp)
	req.Header.Set("X-Nonce", n)
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	return req
}

func (l *lab) banks(ctx context.Context) bool {
	req := signed(ctx, "GET", l.catalog, "/api/v1/banks", l.catalogKey)
	req.Header.Set("X-Permission-Code", "portal.practice.read")
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "quizcraft")
	res, err := l.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var body struct {
		Data []struct {
			ID    string `json:"bank_id"`
			Count int    `json:"question_count"`
		}
	}
	return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&body) == nil && len(body.Data) == 1 && body.Data[0].ID == l.bankID && body.Data[0].Count == 1
}

func (l *lab) practice(ctx context.Context) bool {
	report, err := quizcraft.VerifyPracticeFlow(ctx, l.quiz)
	return err == nil && report.BankID.String() == l.bankID
}

type health struct {
	Home, Bank, Practice bool
	Alarm                string
}

func (l *lab) check(ctx context.Context) health {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	h := health{}
	for _, m := range l.summary.Build(ctx).Metrics {
		if m.Label == "关键探测" {
			h.Home = m.Value == "1/1"
		}
	}
	h.Bank = l.banks(ctx)
	h.Practice = l.practice(ctx)
	if !h.Bank || !h.Practice {
		h.Alarm = "quizcraft"
	}
	return h
}
