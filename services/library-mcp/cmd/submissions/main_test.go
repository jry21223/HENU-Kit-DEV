package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSubmissionToolsAreSeparateAndBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	b := newBridge("127.0.0.1:40000", func(string) error { return nil })
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server := b.server()
	go server.Run(ctx, serverTransport)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	tools, err := client.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 3 {
		t.Fatal(tools, err)
	}
	for _, arg := range []map[string]any{
		{"batch": strings.Repeat("a", 64), "index": 1, "confirmed": true},
		{"batch": strings.Repeat("a", 64), "index": 1, "user_id": "another"},
		{"batch": strings.Repeat("a", 64), "index": 1, "url": "https://example.invalid"},
		{"batch": strings.Repeat("a", 64), "index": 1, "path": "/tmp/other"},
		{"batch": strings.Repeat("a", 64), "index": 21},
		{"batch": strings.Repeat("a", 64), "index": 1},
	} {
		res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "submit_library_material", Arguments: arg})
		if err == nil && !res.IsError {
			t.Fatalf("allowed without authorization: %v", arg)
		}
	}
	res, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "preflight_library_submissions", Arguments: map[string]any{}})
	data, _ := json.Marshal(res)
	if err != nil || res.IsError || strings.Contains(string(data), b.secret) || !strings.Contains(string(data), "browser_opened") {
		t.Fatal("unexpected preflight")
	}
}

func TestLocalBridgeRejectsUnpairedAndUntrustedPeers(t *testing.T) {
	b := newBridge("127.0.0.1:40000", nil)
	for _, tc := range []struct{ origin, host, secret string }{
		{portal, "127.0.0.1:40000", "wrong"},
		{"https://example.invalid", "127.0.0.1:40000", b.secret},
		{portal, "example.invalid", b.secret},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://"+tc.host+"/exchange", strings.NewReader("{}"))
		req.Header.Set("Origin", tc.origin)
		req.Header.Set("Authorization", "Bearer "+tc.secret)
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, req)
		if rec.Code != 403 {
			t.Fatal(rec.Code)
		}
	}
}

func TestOpeningAnotherPageInvalidatesEarlierPairing(t *testing.T) {
	var launches []string
	b := newBridge("127.0.0.1:40000", func(s string) error { launches = append(launches, s); return nil })
	for range 2 {
		if _, _, err := b.call(t.Context(), "preflight", item{}); err != nil {
			t.Fatal(err)
		}
	}
	if launches[0] == launches[1] {
		t.Fatal("multiple pages share a pairing")
	}
}

func TestConcurrentCallsDoNotReplaceTheActiveCommand(t *testing.T) {
	opened, release := make(chan struct{}), make(chan struct{})
	b := newBridge("127.0.0.1:40000", func(string) error {
		close(opened)
		<-release
		return nil
	})
	first := make(chan error, 1)
	go func() { _, _, err := b.call(t.Context(), "preflight", item{}); first <- err }()
	<-opened
	_, _, err := b.call(t.Context(), "submit", item{Batch: strings.Repeat("b", 64), Index: 1})
	close(release)
	if err == nil || <-first != nil {
		t.Fatal("expected a busy error without replacing the first command")
	}
}
