// Command quizcraft-workshop-mcp is a single-operator, loopback-only Console client.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	address             = "127.0.0.1:8791"
	origin              = "https://console.henukit.cn"
	maxBody             = 2 << 20
	workshopTokenPrefix = "hkst_"
)

var (
	invalid       = errors.New("invalid private configuration")
	keyPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,78}[a-z0-9]$`)
	digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type grant struct {
	Key     string `json:"bank_key"`
	Name    string `json:"name"`
	Bank    string `json:"bank_id"`
	Version string `json:"bank_version_id"`
	Content string `json:"content_sha256"`
	Source  string `json:"source_sha256"`
}

type config struct {
	Operator       string  `json:"operator"`
	Mode           string  `json:"mode"`
	Grants         []grant `json:"grants"`
	enabled        bool
	token, session string
	workshopToken  string
	transport      http.RoundTripper
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

func validEntropyBytes(raw []byte) bool {
	if len(raw) != 32 {
		return false
	}
	distinct := make(map[byte]bool, len(raw))
	for _, v := range raw {
		distinct[v] = true
	}
	return len(distinct) >= 20
}

func validWorkshopServiceToken(s string) bool {
	if !strings.HasPrefix(s, workshopTokenPrefix) || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(s, workshopTokenPrefix))
	return err == nil && validEntropyBytes(decoded)
}

func (c config) valid() bool {
	token, err := base64.RawURLEncoding.Strict().DecodeString(c.token)
	if !c.enabled || err != nil || !validEntropyBytes(token) || !validID(c.Operator) || strings.ContainsAny(c.token, "\r\n") {
		return false
	}
	hasSession := c.session != ""
	hasWorkshopToken := c.workshopToken != ""
	// Exactly one upstream credential mode must be configured.
	if hasSession == hasWorkshopToken {
		return false
	}
	if hasSession {
		if len(c.session) < 64 || len(c.session) > 4096 || strings.Contains(c.session, c.token) {
			return false
		}
		if _, err := base64.RawURLEncoding.Strict().DecodeString(c.session); err != nil || strings.ContainsAny(c.session, "\r\n") {
			return false
		}
	}
	if hasWorkshopToken {
		if !validWorkshopServiceToken(c.workshopToken) || strings.Contains(c.workshopToken, c.token) || strings.Contains(c.token, c.workshopToken) {
			return false
		}
	}
	switch c.Mode {
	case "read", "draft", "validate", "publish", "unpublish":
	default:
		return false
	}
	if len(c.Grants) == 0 || len(c.Grants) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, g := range c.Grants {
		if !keyPattern.MatchString(g.Key) || strings.TrimSpace(g.Name) == "" || len([]rune(g.Name)) > 160 || !validID(g.Bank) || !validID(g.Version) || !digestPattern.MatchString(g.Content) || !digestPattern.MatchString(g.Source) || seen[g.Key] || seen[g.Bank] || c.sensitive(g.Name+g.Key+g.Source+g.Content) {
			return false
		}
		seen[g.Key] = true
		seen[g.Bank] = true
	}
	return true
}

func (c config) sensitive(s string) bool {
	if c.token != "" && strings.Contains(s, c.token) {
		return true
	}
	if c.session != "" && strings.Contains(s, c.session) {
		return true
	}
	if c.workshopToken != "" && strings.Contains(s, c.workshopToken) {
		return true
	}
	return false
}

func privateFile(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 128<<10 {
		return nil, invalid
	}
	return io.ReadAll(io.LimitReader(f, 128<<10))
}

// strictTokenFile enforces exact 0600 permissions and rejects symlinks for
// persistent Workshop Service Token files.
func strictTokenFile(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, invalid
	}
	lst, err := os.Lstat(path)
	if err != nil || !lst.Mode().IsRegular() || lst.Mode().Perm() != 0600 || lst.Size() > 128<<10 {
		return nil, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(lst, st) || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Size() > 128<<10 {
		return nil, invalid
	}
	return io.ReadAll(io.LimitReader(f, 128<<10))
}

type loadOptions struct {
	tokenFile   string
	sessionFile string
}

func load() (config, error) {
	return loadWithOptions(loadOptions{})
}

func loadWithOptions(opts loadOptions) (config, error) {
	var c config
	if os.Getenv("QC_MCP_ENABLED") != "1" {
		return c, invalid
	}
	policy, e1 := privateFile(os.Getenv("QC_MCP_POLICY_FILE"))
	token, e2 := privateFile(os.Getenv("QC_MCP_TOKEN_FILE"))
	dec := json.NewDecoder(bytes.NewReader(policy))
	dec.DisallowUnknownFields()
	if e1 != nil || e2 != nil || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
		return config{}, invalid
	}

	tokenFilePath := strings.TrimSpace(opts.tokenFile)
	if tokenFilePath == "" {
		tokenFilePath = strings.TrimSpace(os.Getenv("QUIZCRAFT_WORKSHOP_TOKEN_FILE"))
	}
	sessionFilePath := strings.TrimSpace(opts.sessionFile)
	if sessionFilePath == "" {
		sessionFilePath = strings.TrimSpace(os.Getenv("QC_MCP_SESSION_FILE"))
	}
	// Fail closed if both or neither upstream credential source is configured.
	if (tokenFilePath != "") == (sessionFilePath != "") {
		return config{}, invalid
	}

	if tokenFilePath != "" {
		raw, err := strictTokenFile(tokenFilePath)
		if err != nil {
			return config{}, invalid
		}
		c.workshopToken = strings.TrimSpace(string(raw))
	} else {
		raw, err := privateFile(sessionFilePath)
		if err != nil {
			return config{}, invalid
		}
		c.session = strings.TrimSpace(string(raw))
	}

	c.enabled = true
	c.token = strings.TrimSpace(string(token))
	return c, nil
}

func parseCLIOptions(args []string) (loadOptions, error) {
	fs := flag.NewFlagSet("quizcraft-workshop-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts loadOptions
	fs.StringVar(&opts.tokenFile, "token-file", "", "path to 0600 Platform Service Token (hkst_...) file")
	fs.StringVar(&opts.sessionFile, "session-file", "", "path to private Console session cookie file")
	if err := fs.Parse(args); err != nil {
		return loadOptions{}, invalid
	}
	if fs.NArg() != 0 {
		return loadOptions{}, invalid
	}
	return opts, nil
}

func newHandler(c config) (http.Handler, error) {
	if !c.valid() {
		return nil, invalid
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "quizcraft-workshop", Version: "1.0.0"}, &mcp.ServerOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	register(srv, c)
	rpc := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	expected := sha256.Sum256([]byte("Bearer " + c.token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/healthz" && r.Method == "GET" {
			w.WriteHeader(200)
			return
		}
		if r.URL.Path != "/mcp" || r.URL.RawQuery != "" {
			w.WriteHeader(404)
			return
		}
		supplied := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if len(r.Header.Values("Authorization")) != 1 || subtle.ConstantTimeCompare(supplied[:], expected[:]) != 1 {
			w.WriteHeader(401)
			return
		}
		if r.Header.Get("Origin") != "" {
			w.WriteHeader(403)
			return
		}
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			w.WriteHeader(413)
			return
		}
		// Normalize JSON escapes before checking credentials. Never echo a rejected payload.
		var req map[string]any
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if dec.Decode(&req) != nil || req == nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		encoded, _ := json.Marshal(req)
		if len(encoded) > maxBody || c.sensitive(string(encoded)) {
			w.WriteHeader(400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(encoded))
		r.ContentLength = int64(len(encoded))
		rpc.ServeHTTP(w, r)
	}), nil
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "generate-token" {
		var raw [32]byte
		rand.Read(raw[:])
		f, err := os.OpenFile(os.Args[2], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			log.Fatal("Choose a new private token file.")
		}
		_, err = f.WriteString(base64.RawURLEncoding.EncodeToString(raw[:]))
		if closeErr := f.Close(); err != nil || closeErr != nil {
			log.Fatal("Could not write token. Remove the incomplete file.")
		}
		return
	}
	opts, err := parseCLIOptions(os.Args[1:])
	if err != nil {
		log.Fatal("Use --token-file (0600) or --session-file with QC_MCP_ENABLED=1.")
	}
	c, err := loadWithOptions(opts)
	if err != nil {
		log.Fatal("Set QC_MCP_ENABLED and private policy, loopback MCP token, and either --token-file (0600) or --session-file.")
	}
	h, err := newHandler(c)
	if err != nil {
		log.Fatal("Check operator, grants, mode and credentials.")
	}
	if c.workshopToken != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		identity, checkErr := c.verifyWorkshopToken(ctx)
		cancel()
		if checkErr != nil {
			log.Fatal("Platform service token startup self-check failed. Verify token status, operator UUID, and required scopes.")
		}
		log.Printf("platform service token verified operator=%s token_id=%s token_name=%s mode=%s", identity.User.ID, identity.Token.ID, identity.Token.Name, c.Mode)
	}
	server := http.Server{Addr: address, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	if server.ListenAndServe() != nil {
		log.Fatal("Workshop MCP stopped. Check loopback port.")
	}
}
