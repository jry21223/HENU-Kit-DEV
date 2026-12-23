package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, data any) *http.Response {
	b, _ := json.Marshal(object{"data": data})
	return &http.Response{StatusCode: status, Body: io.NopCloser(bytes.NewReader(b)), Header: make(http.Header)}
}

func rpc(t *testing.T, c config, method string, params object, wantError bool) any {
	t.Helper()
	h, err := newHandler(c)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(object{"jsonrpc": "2.0", "id": 7, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8791/mcp", bytes.NewReader(b))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Accept", "application/json, text/event-stream")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || c.sensitive(w.Body.String()) {
		t.Fatalf("unsafe response or HTTP %d", w.Code)
	}
	var out struct {
		Error  json.RawMessage `json:"error"`
		Result struct {
			IsError bool
			Content []struct{ Text string }
			Tools   []struct{ Name string }
		}
	}
	if json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatal("bad response")
	}
	if (len(out.Error) > 0 || out.Result.IsError) != wantError {
		t.Fatalf("unexpected error state %s %s", params["name"], out.Error)
	}
	if wantError {
		return nil
	}
	if method == "tools/list" {
		return len(out.Result.Tools)
	}
	if len(out.Result.Content) != 1 {
		t.Fatal("missing tool result")
	}
	var data any
	if json.Unmarshal([]byte(out.Result.Content[0].Text), &data) != nil {
		t.Fatal("invalid tool JSON")
	}
	return data
}
func call(t *testing.T, c config, name string, args object, fail bool) any {
	t.Helper()
	return rpc(t, c, "tools/call", object{"name": name, "arguments": args}, fail)
}

func readObject(t *testing.T, path string) object {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var o object
	if json.Unmarshal(b, &o) != nil {
		t.Fatal("invalid fixture")
	}
	return o
}

// The optional offline package is never copied to the repository or sent over the network.
func TestLifecycle(t *testing.T) {
	root := os.Getenv("QC_TEST_PACKAGE")
	if root == "" {
		c := testConfig(t)
		qs := []any{}
		for i := 0; i < 237; i++ {
			qs = append(qs, object{"source_question_id": fmt.Sprintf("q%d", i), "chapter_id": "ch1", "chapter": "Chapter", "type": "single", "content": fmt.Sprintf("Question %d", i), "options": []any{"A", "B"}, "answer": float64(0)})
		}
		cycle(t, c, qs)
		return
	}
	files, err := filepath.Glob(filepath.Join(root, "ready", "*.json"))
	if err != nil || len(files) != 5 {
		t.Fatal("expected five approved banks")
	}
	total := 0
	for _, file := range files {
		c := testConfig(t)
		name := filepath.Base(file)
		create := readObject(t, filepath.Join(root, "create", name))
		p := readObject(t, filepath.Join(root, "precheck", name))
		ready := readObject(t, file)
		if p["safe"] != true || p["source_sha256"] != ready["source_sha256"] {
			t.Fatal("unapproved package")
		}
		c.Grants = []grant{{Key: create["bank_key"].(string), Name: create["name"].(string), Bank: p["bank_id"].(string), Version: p["bank_version_id"].(string), Content: p["content_sha256"].(string), Source: p["source_sha256"].(string)}}
		qs := ready["questions"].([]any)
		total += len(qs)
		t.Run(name, func(t *testing.T) { cycle(t, c, qs) })
	}
	if total != 237 {
		t.Fatal(total)
	}
}

func cycle(t *testing.T, c config, qs []any) {
	t.Helper()
	g := c.Grants[0]
	bank := workshop + "/banks/" + g.Bank
	version := bank + "/versions/" + g.Version
	state := 0
	var stored any
	const note = "reviewed"
	c.transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		if c.workshopToken != "" {
			if r.URL.Scheme != "https" || r.URL.Host != "console.henukit.cn" || r.Header.Get("Authorization") != "Bearer "+c.workshopToken || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != origin {
				t.Fatal("unexpected bearer identity or host")
			}
			if r.URL.Path == workshop+"/whoami" {
				return reply(200, object{
					"auth_type":   "service_token",
					"user":        object{"id": c.Operator},
					"token":       object{"id": "22222222-3333-4444-5555-666666666666", "name": "owner-automation", "operator_label": "owner-automation"},
					"permissions": []string{"quizcraft.workshop.read", "quizcraft.workshop.write", "quizcraft.workshop.publish"},
					"expires_at":  time.Now().Add(time.Hour),
				}), nil
			}
		} else {
			cookie, err := r.Cookie("__Host-henukit_console_session")
			if r.URL.Scheme != "https" || r.URL.Host != "console.henukit.cn" || r.Header.Get("Authorization") != "" || r.Header.Get("Origin") != origin || err != nil || cookie.Value != c.session {
				t.Fatal("unexpected identity or host")
			}
			if r.URL.Path == "/api/v1/session" {
				return reply(200, object{"user": object{"id": c.Operator}, "expires_at": time.Now().Add(time.Hour)}), nil
			}
		}
		if r.Method == "GET" {
			switch r.URL.Path {
			case workshop + "/catalog":
				return reply(200, []any{}), nil
			case version:
				return reply(200, object{"questions": stored, "content_sha256": g.Content}), nil
			}
			t.Fatal("unexpected GET")
		}
		var b object
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&b) != nil {
			t.Fatal("invalid POST")
		}
		if r.URL.Path == bank+"/precheck" {
			ok := b["source_sha256"] == g.Source && reflect.DeepEqual(b["questions"], qs)
			return reply(200, object{"safe": ok, "bank_id": g.Bank, "bank_version_id": g.Version, "content_sha256": g.Content, "source_sha256": g.Source, "question_count": len(qs), "answered_count": len(qs), "errors": []any{}}), nil
		}
		if r.Header.Get("Idempotency-Key") != fmt.Sprintf("test-key-%016d", state) {
			t.Fatal("lost idempotency key")
		}
		if state > 0 && b["expected_version"] != float64(state) {
			t.Fatal("stale version")
		}
		want := []string{workshop + "/banks", bank + "/imports", version + "/validate", version + "/publish", version + "/unpublish"}
		if state >= len(want) || r.URL.Path != want[state] {
			t.Fatal("incorrect action")
		}
		if state == 0 && (b["name"] != g.Name || b["bank_key"] != g.Key) {
			t.Fatal("incorrect create")
		}
		if state == 1 {
			stored = b["questions"]
		}
		if state >= 2 && b["note"] != note {
			t.Fatal("missing audit note")
		}
		state++
		return reply(201, object{"accepted": true}), nil
	})
	if rpc(t, c, "tools/list", object{}, false) != 8 {
		t.Fatal("tool set")
	}
	call(t, c, "list_workshop_catalog", object{}, false)
	write := func(args object) object {
		args["operator"] = c.Operator
		args["note"] = note
		args["idempotency_key"] = fmt.Sprintf("test-key-%016d", state)
		return args
	}
	create := write(object{"bank_key": g.Key, "name": g.Name})
	call(t, c, "create_workshop_bank", create, true)
	c.Mode = "draft"
	call(t, c, "create_workshop_bank", create, false)
	payload := object{"questions": qs, "bank_id": g.Bank, "source_sha256": g.Source, "expected_version": 1}
	if call(t, c, "precheck_workshop_import", payload, false).(object)["safe"] != true {
		t.Fatal("precheck failed")
	}
	bad := write(object{"questions": []any{object{"content": "changed"}}, "bank_id": g.Bank, "source_sha256": g.Source, "expected_version": 1})
	call(t, c, "import_workshop_draft", bad, true)
	call(t, c, "import_workshop_draft", write(payload), false)
	detail := call(t, c, "get_workshop_version", object{"bank_id": g.Bank, "bank_version_id": g.Version}, false).(object)
	if !reflect.DeepEqual(detail["questions"], qs) || detail["content_sha256"] != g.Content {
		t.Fatal("readback mismatch")
	}
	for _, action := range []string{"validate", "publish", "unpublish"} {
		args := write(object{"bank_id": g.Bank, "bank_version_id": g.Version, "expected_version": state})
		call(t, c, action+"_workshop_version", args, true)
		c.Mode = action
		call(t, c, action+"_workshop_version", args, false)
	}
	if state != 5 {
		t.Fatal("missing writes")
	}
}

func TestLifecycleWithWorkshopServiceToken(t *testing.T) {
	c := testTokenConfig(t)
	qs := []any{}
	for i := 0; i < 12; i++ {
		qs = append(qs, object{"source_question_id": fmt.Sprintf("q%d", i), "chapter_id": "ch1", "chapter": "Chapter", "type": "single", "content": fmt.Sprintf("Question %d", i), "options": []any{"A", "B"}, "answer": float64(0)})
	}
	cycle(t, c, qs)
}
