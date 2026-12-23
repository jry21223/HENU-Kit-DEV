package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const workshop = "/api/v1/quizcraft/workshop"

var denied = errors.New("Check the operator, approved bank/version, mode and required inputs.")
var failed = errors.New("Console unavailable or invalid response. Check session and refresh catalog before retrying.")
var keyFormat = regexp.MustCompile(`^[A-Za-z0-9._:-]{16,160}$`)

type object = map[string]any
type versionInput struct {
	Bank    string `json:"bank_id"`
	Version string `json:"bank_version_id"`
}

type writeInput struct {
	Operator string `json:"operator"`
	Key      string `json:"idempotency_key"`
	Note     string `json:"note"`
}

type createInput struct {
	writeInput
	BankKey string `json:"bank_key"`
	Name    string `json:"name"`
}

type importInput struct {
	Bank      string           `json:"bank_id"`
	Expected  int64            `json:"expected_version"`
	Source    string           `json:"source_sha256"`
	Questions []map[string]any `json:"questions"`
}

type draftInput struct {
	writeInput
	importInput
}

type commandInput struct {
	writeInput
	versionInput
	Expected int64 `json:"expected_version"`
}

func (c config) request(ctx context.Context, path string, body any, key string) (json.RawMessage, error) {
	method := http.MethodGet
	var buf []byte
	if body != nil {
		method = http.MethodPost
		var err error
		buf, err = json.Marshal(body)
		if err != nil || len(buf) > maxBody || c.sensitive(string(buf)) {
			return nil, denied
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(buf))
	if err != nil {
		return nil, failed
	}
	if c.workshopToken != "" {
		req.Header.Set("Authorization", "Bearer "+c.workshopToken)
	} else {
		req.AddCookie(&http.Cookie{Name: "__Host-henukit_console_session", Value: c.session})
	}
	req.Header.Set("Origin", origin)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	client := http.Client{Transport: c.transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, failed
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200, 201:
	case 401, 403:
		return nil, errors.New("Console denied access. Renew login or check Workshop permissions.")
	case 409:
		return nil, errors.New("Conflict. Refresh catalog and check the previous operation before continuing.")
	default:
		return nil, failed
	}
	const limit = 8 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err != nil || len(data) > limit || json.Unmarshal(data, &envelope) != nil || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return nil, failed
	}
	var normalized any
	dec := json.NewDecoder(bytes.NewReader(envelope.Data))
	dec.UseNumber()
	if dec.Decode(&normalized) != nil {
		return nil, failed
	}
	clean, _ := json.Marshal(normalized)
	if c.sensitive(string(clean)) {
		return nil, failed
	}
	return clean, nil
}

type workshopWhoami struct {
	AuthType string `json:"auth_type"`
	User     struct {
		ID string `json:"id"`
	} `json:"user"`
	Token struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		OperatorLabel string `json:"operator_label"`
	} `json:"token"`
	Permissions []string  `json:"permissions"`
	Expires     time.Time `json:"expires_at"`
}

func (c config) requiredPermissionsForMode() []string {
	switch c.Mode {
	case "read":
		return []string{"quizcraft.workshop.read"}
	case "draft", "validate":
		return []string{"quizcraft.workshop.read", "quizcraft.workshop.write"}
	case "publish", "unpublish":
		return []string{"quizcraft.workshop.read", "quizcraft.workshop.publish"}
	default:
		return nil
	}
}

func (c config) verifyWorkshopToken(ctx context.Context) (workshopWhoami, error) {
	data, err := c.request(ctx, workshop+"/whoami", nil, "")
	if err != nil {
		return workshopWhoami{}, err
	}
	var w workshopWhoami
	if json.Unmarshal(data, &w) != nil ||
		w.AuthType != "service_token" ||
		w.User.ID != c.Operator ||
		!validID(w.Token.ID) ||
		strings.TrimSpace(w.Token.Name) == "" ||
		!w.Expires.After(time.Now()) {
		return workshopWhoami{}, denied
	}
	for _, perm := range c.requiredPermissionsForMode() {
		if !slices.Contains(w.Permissions, perm) {
			return workshopWhoami{}, denied
		}
	}
	return w, nil
}

func (c config) sessionOK(ctx context.Context) error {
	if c.workshopToken != "" {
		_, err := c.verifyWorkshopToken(ctx)
		return err
	}
	data, err := c.request(ctx, "/api/v1/session", nil, "")
	if err != nil {
		return err
	}
	var s struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
		Expires time.Time `json:"expires_at"`
	}
	if json.Unmarshal(data, &s) != nil || s.User.ID != c.Operator || !s.Expires.After(time.Now()) {
		return denied
	}
	return nil
}

func (c config) find(id string) (grant, error) {
	for _, g := range c.Grants {
		if id == g.Bank {
			return g, nil
		}
	}
	return grant{}, denied
}

func (c config) authorize(w writeInput, mode string) error {
	if c.Mode != mode || w.Operator != c.Operator || strings.TrimSpace(w.Note) == "" || len([]rune(w.Note)) > 1000 || !keyFormat.MatchString(w.Key) {
		return denied
	}
	return nil
}

// Create/import have no note field in the Console contract. Correlate their
// native actor audit with the local intent, without logging free text.
func (c config) write(ctx context.Context, path string, body any, w writeInput) (json.RawMessage, error) {
	log.Printf("workshop intent operator=%s path=%s key_sha256=%x note_sha256=%x", c.Operator, path, sha256.Sum256([]byte(w.Key)), sha256.Sum256([]byte(w.Note)))
	return c.request(ctx, workshop+path, body, w.Key)
}

func (c config) create(ctx context.Context, in createInput) (json.RawMessage, error) {
	if c.authorize(in.writeInput, "draft") != nil {
		return nil, denied
	}
	for _, g := range c.Grants {
		if g.Key == in.BankKey && g.Name == in.Name {
			return c.write(ctx, "/banks", object{"bank_key": g.Key, "name": g.Name}, in.writeInput)
		}
	}
	return nil, denied
}

func (c config) check(ctx context.Context, in importInput, w *writeInput) (json.RawMessage, error) {
	g, err := c.find(in.Bank)
	if err != nil || in.Source != g.Source || in.Expected < 1 || len(in.Questions) == 0 || len(in.Questions) > 5000 {
		return nil, denied
	}
	if w != nil && c.authorize(*w, "draft") != nil {
		return nil, denied
	}
	path := "/banks/" + g.Bank
	body := object{"questions": in.Questions, "source_sha256": g.Source, "expected_version": in.Expected}
	report, err := c.request(ctx, workshop+path+"/precheck", body, "")
	if err != nil || w == nil {
		return report, err
	}
	var p struct {
		Safe     bool              `json:"safe"`
		Bank     string            `json:"bank_id"`
		Version  string            `json:"bank_version_id"`
		Source   string            `json:"source_sha256"`
		Content  string            `json:"content_sha256"`
		Count    int               `json:"question_count"`
		Answered int               `json:"answered_count"`
		Errors   []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(report, &p) != nil || !p.Safe || p.Bank != g.Bank || p.Version != g.Version || p.Source != g.Source || p.Content != g.Content || len(p.Errors) != 0 || p.Count != len(in.Questions) || p.Answered != p.Count {
		return nil, errors.New("Precheck did not match the approved version. Review the bank package.")
	}
	return c.write(ctx, path+"/imports", body, *w)
}

func (c config) versionPath(v versionInput) (string, error) {
	g, err := c.find(v.Bank)
	if err != nil || v.Version != g.Version {
		return "", denied
	}
	return fmt.Sprintf("/banks/%s/versions/%s", g.Bank, g.Version), nil
}

func add[I any](s *mcp.Server, c config, name, description string, call func(context.Context, I) (json.RawMessage, error)) {
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: description}, func(ctx context.Context, _ *mcp.CallToolRequest, in I) (*mcp.CallToolResult, any, error) {
		if err := c.sessionOK(ctx); err != nil {
			return nil, nil, err
		}
		data, err := call(ctx, in)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	})
}

func register(s *mcp.Server, c config) {
	add(s, c, "list_workshop_catalog", "List Console-visible banks and lifecycle versions.", func(ctx context.Context, _ struct{}) (json.RawMessage, error) {
		return c.request(ctx, workshop+"/catalog", nil, "")
	})
	add(s, c, "create_workshop_bank", "Create the approved empty bank in draft mode.", c.create)
	add(s, c, "precheck_workshop_import", "Run native validation without importing.", func(ctx context.Context, in importInput) (json.RawMessage, error) { return c.check(ctx, in, nil) })
	add(s, c, "import_workshop_draft", "Precheck the approved content then import an immutable draft.", func(ctx context.Context, in draftInput) (json.RawMessage, error) {
		return c.check(ctx, in.importInput, &in.writeInput)
	})
	add(s, c, "get_workshop_version", "Read all questions and the content digest of an approved version.", func(ctx context.Context, in versionInput) (json.RawMessage, error) {
		path, err := c.versionPath(in)
		if err != nil {
			return nil, err
		}
		return c.request(ctx, workshop+path, nil, "")
	})
	for _, op := range []string{"validate", "publish", "unpublish"} {
		add(s, c, op+"_workshop_version", "Only after explicit operator approval: "+op+" the pinned version.", func(ctx context.Context, in commandInput) (json.RawMessage, error) {
			path, err := c.versionPath(in.versionInput)
			if err != nil || in.Expected < 1 || c.authorize(in.writeInput, op) != nil {
				return nil, denied
			}
			return c.write(ctx, path+"/"+op, object{"expected_version": in.Expected, "note": in.Note}, in.writeInput)
		})
	}
}
