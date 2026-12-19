package budget

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const cadence = 200 * time.Millisecond

type meter struct{ read, written atomic.Int64 }
type connection struct {
	net.Conn
	m *meter
}

func (m *meter) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	return connection{c, m}, nil
}

func (c connection) Read(buf []byte) (int, error) {
	n, err := c.Conn.Read(buf)
	c.m.read.Add(int64(n))
	return n, err
}
func (c connection) Write(buf []byte) (int, error) {
	n, err := c.Conn.Write(buf)
	c.m.written.Add(int64(n))
	return n, err
}

func (l *lab) homepage(ctx context.Context) bool {
	req, _ := http.NewRequestWithContext(ctx, "GET", l.home, nil)
	res, err := l.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return err == nil && res.StatusCode == 200 && digest(data) == l.htmlDigest
}

func attempt(ctx context.Context, p probe) (time.Duration, bool, bool) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	start := time.Now()
	ok := p(ctx)
	d := time.Since(start)
	timeout := d >= time.Second || ctx.Err() == context.DeadlineExceeded
	return d, ok && !timeout, timeout
}

type incident struct {
	Name                    string
	Home                    bool
	DetectionMS, RecoveryMS float64
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

// Local receiver only. No SMTP, Console, webhook or production credential.
func (l *lab) inject(t *testing.T) incident {
	ctx := t.Context()
	if h := l.check(ctx); !h.Home || h.Alarm != "" {
		t.Fatal("fault baseline unavailable")
	}
	start := time.Now()
	restore := l.unpublish(t)
	time.Sleep(cadence)
	h := l.check(ctx)
	if !h.Home || h.Bank || h.Practice {
		t.Fatal("fault not isolated")
	}
	event := incident{Name: h.Alarm, Home: h.Home, DetectionMS: ms(time.Since(start))}
	t.Logf("ALERT target=%s home=%t detection_ms=%.3f", event.Name, event.Home, event.DetectionMS)
	start = time.Now()
	restore()
	time.Sleep(cadence)
	if h = l.check(ctx); !h.Home || h.Alarm != "" {
		t.Fatal("recovery unconfirmed")
	}
	event.RecoveryMS = ms(time.Since(start))
	return event
}

func freeMiB(dir string) int {
	var fs syscall.Statfs_t
	if syscall.Statfs(dir, &fs) != nil {
		return 0
	}
	return int(uint64(fs.Bavail) * uint64(fs.Bsize) >> 20)
}

func usage(t *testing.T) syscall.Rusage {
	var r syscall.Rusage
	must(t, syscall.Getrusage(syscall.RUSAGE_SELF, &r))
	return r
}

func (l *lab) resources(t *testing.T, w *window) {
	w.MinFreeMiB = min(w.MinFreeMiB, freeMiB(l.dir))
	if w.MinFreeMiB < 4096 {
		t.Fatal("disk guard stopped measurement")
	}
	out, err := exec.Command("ps", "-p", strconv.Itoa(os.Getpid()), "-o", "rss=").Output()
	must(t, err)
	rss, err := strconv.Atoi(strings.TrimSpace(string(out)))
	must(t, err)
	w.RSSMiB = max(w.RSSMiB, float64(rss)/1024)
	for _, child := range l.children {
		if child.Process.Signal(syscall.Signal(0)) != nil {
			t.Fatal("child unavailable, restart status unknown")
		}
	}
}

func runBatches(ctx context.Context, b *batch, start time.Time, seq int) (transfer, error) {
	var sum transfer
	for i := range 10 {
		time.Sleep(time.Until(start.Add(time.Duration(i) * 2 * cadence)))
		if freeMiB(b.dir) < 4096 {
			return sum, fmt.Errorf("disk guard")
		}
		moved, err := b.run(ctx, seq+i)
		if err != nil {
			return sum, err
		}
		sum.Objects += moved.Objects
		sum.Written += moved.Written
		sum.Read += moved.Read
	}
	return sum, nil
}

func (l *lab) observe(t *testing.T, name string, p probe, b *batch, seq int) window {
	l.client.CloseIdleConnections()
	l.tls.CloseIdleConnections()
	for _, pool := range l.pools {
		pool.Reset()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	cold, ok, _ := attempt(ctx, p)
	if !ok {
		t.Fatalf("cold %s failed", name)
	}
	w := window{Name: name, Loaded: b != nil, ColdMS: ms(cold), MinFreeMiB: freeMiB(l.dir)}
	before := usage(t)
	read, written := l.wire.read.Load(), l.wire.written.Load()
	start := time.Now()
	type outcome struct {
		io  transfer
		err error
	}
	done := make(chan outcome, 1)
	if b != nil {
		defer func() { cancel(); <-done }()
		go func() {
			defer close(done)
			moved, err := runBatches(ctx, b, start, seq)
			done <- outcome{moved, err}
		}()
	}
	var s samples
	for i := range 20 {
		time.Sleep(time.Until(start.Add(time.Duration(i) * cadence)))
		d, ok, timeout := attempt(ctx, p)
		s.add(d, ok, timeout)
		if i%2 == 0 {
			l.resources(t, &w)
		}
		if ctx.Err() != nil {
			t.Fatalf("%s window exceeded", name)
		}
	}
	time.Sleep(time.Until(start.Add(20 * cadence)))
	if b != nil {
		result := <-done
		must(t, result.err)
		w.IO = result.io
	}
	elapsed := time.Since(start)
	after := usage(t)
	w.ElapsedMS = ms(elapsed)
	w.Latency = s.result()
	w.WireRead = l.wire.read.Load() - read
	w.WireWritten = l.wire.written.Load() - written
	w.CPUPercent = 100 * float64(after.Utime.Nano()+after.Stime.Nano()-before.Utime.Nano()-before.Stime.Nano()) / float64(elapsed)
	w.InBlocks = int64(after.Inblock - before.Inblock)
	w.OutBlocks = int64(after.Oublock - before.Oublock)
	d, ok, _ := attempt(ctx, p)
	if !ok {
		t.Fatalf("%s recovery unknown", name)
	}
	w.RecoveryMS = ms(d)
	return w
}

type report struct {
	Commit, HomeSHA256, Go, OS, Time string
	Expand                           bool
	Rows                             []window
	Incident                         incident
}

func (l *lab) measure(t *testing.T) report {
	r := report{Commit: l.sha, HomeSHA256: l.htmlDigest, Go: runtime.Version(), OS: runtime.GOOS + "/" + runtime.GOARCH, Time: time.Now().UTC().Format(time.RFC3339)}
	login := l.account(t)
	download := l.library(t)
	b := l.materials(t)
	entries := []struct {
		name string
		p    probe
	}{{"home", l.homepage}, {"login", login}, {"banks", l.banks}, {"download", download.download}, {"practice", l.practice}}
	for i, e := range entries {
		control := l.observe(t, e.name, e.p, nil, 0)
		limit := freeze(control)
		control.Limits = limit
		control.Stop = limit.stop(control)
		loaded := l.observe(t, e.name, e.p, b, i*10+1)
		loaded.Limits = limit
		loaded.Stop = limit.stop(loaded)
		for _, w := range []window{control, loaded} {
			if w.Stop != "" {
				t.Logf("ALERT target=%s stop=%s", w.Name, w.Stop)
			}
			r.Rows = append(r.Rows, w)
		}
	}
	r.Incident = l.inject(t)
	var residue int
	must(t, l.quiz.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM quizcraft_practice_sessions)+(SELECT count(*) FROM quizcraft_practice_attempts)+(SELECT COALESCE(sum(attempt_count),0) FROM quizcraft_question_stats)`).Scan(&residue))
	if residue != 0 {
		t.Fatal("practice rollback residue")
	}
	raw, err := json.Marshal(r)
	must(t, err)
	t.Logf("BUDGET %s", raw)
	return r
}
