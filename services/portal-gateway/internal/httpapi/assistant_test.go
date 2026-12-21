package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

const chatPath = "/api/v1/assistant/chat"
const chatBody = " { \"messages\": [] }\n"

func chatRequest(t *testing.T, h *Handler, actor string) *http.Request {
	r := mcpRequest(t, h, http.MethodPost, "", chatBody, actor)
	r.URL.Path = chatPath
	r.RequestURI = chatPath
	return r
}

func TestAssistantGate(t *testing.T) {
	h := testMCPHandler(t, "")
	serveMCP(t, h, chatRequest(t, h, ""), 401)
	serveMCP(t, h, httptest.NewRequest(http.MethodPost, chatPath, nil), 401)
	serveMCP(t, h, chatRequest(t, h, mcpTestActor), 503)
	for key, value := range map[string]string{"Origin": "https://other.test", "Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain"} {
		r := chatRequest(t, h, mcpTestActor)
		r.Header.Set(key, value)
		serveMCP(t, h, r, 403)
	}
}

const chatTestKey = "test-only-student-gateway-key-0000"

func checkChatHeaders(t *testing.T, headers http.Header, token string) {
	t.Helper()
	ts, nonce := headers.Get("X-Henubot-Ts"), headers.Get("X-Henubot-Nonce")
	seconds, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(seconds, 0)).Abs() > 30*time.Second || len(nonce) < 24 || len(nonce) > 80 {
		t.Error("invalid timestamp or nonce")
	}
	if headers.Get("Origin") != mcpTestOrigin || headers.Get("X-Henubot-Actor") != mcpTestActor || headers.Get("X-Henubot-Personal-Token") != token {
		t.Error("wrong actor, origin or token")
	}
	mac := hmac.New(sha256.New, []byte(chatTestKey))
	fmt.Fprintf(mac, "POST\n/api/chat\n%s\n%s\n%s\n%s\n%x", mcpTestOrigin, mcpTestActor, ts, nonce, sha256.Sum256([]byte(chatBody)))
	if token != "" {
		fmt.Fprintf(mac, "\n%x", sha256.Sum256([]byte(token)))
	}
	if headers.Get("X-Henubot-Signature") != fmt.Sprintf("%x", mac.Sum(nil)) {
		t.Error("invalid signature")
	}
}

func TestAssistantPersonalSignature(t *testing.T) {
	headers := assistantHeaders(chatTestKey, mcpTestOrigin, mcpTestActor, []byte(chatBody), "personal-fixture")
	checkChatHeaders(t, headers, "personal-fixture")
}

func chatHandler(t *testing.T, upstream string) *Handler {
	h := testMCPHandler(t, "")
	h.assistantURL, h.assistantKey = upstream, chatTestKey
	h.redis = redis.NewClient(&redis.Options{Addr: miniredis.RunT(t).Addr()})
	t.Cleanup(func() { h.redis.Close() })
	return h
}

func TestAssistantStreamAndQuota(t *testing.T) {
	const event = "data: hello\n\n"
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.RequestURI != "/api/chat" || string(body) != chatBody {
			t.Error("changed request")
		}
		checkChatHeaders(t, r.Header, "")
		for _, key := range []string{"Accept-Encoding", "Cookie", "Authorization", "X-Henubot-Extra", "X-Henubot-Personal-Token"} {
			if r.Header.Values(key) != nil {
				t.Error("forwarded", key)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Vercel-AI-UI-Message-Stream", "v1")
		w.Header().Set("Set-Cookie", "unexpected=1")
		io.WriteString(w, event)
	}))
	defer owner.Close()
	h := chatHandler(t, owner.URL)
	for range 6 {
		r := chatRequest(t, h, mcpTestActor)
		for _, key := range []string{"Authorization", "X-Henubot-Extra", "X-Henubot-Actor", "X-Henubot-Signature", "X-Henubot-Personal-Token"} {
			r.Header.Set(key, "forged")
		}
		w := serveMCP(t, h, r, 200)
		if !w.Flushed || w.Body.String() != event || w.Header().Get("X-Accel-Buffering") != "no" || w.Header().Get("X-Vercel-AI-UI-Message-Stream") != "v1" || w.Header().Get("Set-Cookie") != "" {
			t.Error("incorrect stream")
		}
	}
	serveMCP(t, h, chatRequest(t, h, mcpTestActor), 429)
}

func TestAssistantDisconnect(t *testing.T) {
	canceled := make(chan struct{})
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: first\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(5 * time.Second):
			t.Error("stream was buffered or not canceled")
		}
	}))
	defer owner.Close()
	h := chatHandler(t, owner.URL)
	gateway := httptest.NewTLSServer(h.Router())
	defer gateway.Close()
	original := chatRequest(t, h, mcpTestActor)
	req, _ := http.NewRequest("POST", gateway.URL+chatPath, strings.NewReader(chatBody))
	req.Header = original.Header
	resp, err := gateway.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadFull(resp.Body, make([]byte, 13))
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, err)
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("upstream still connected")
	}
}

func TestAssistantQuotaRepairsMissingExpiry(t *testing.T) {
	h := chatHandler(t, "http://unused.test")
	ctx := t.Context()
	key := "portal:assistant:chat:" + mcpTestActor
	if err := h.redis.Set(ctx, key, 6, 0).Err(); err != nil {
		t.Fatal(err)
	}
	serveMCP(t, h, chatRequest(t, h, mcpTestActor), 429)
	if ttl, err := h.redis.TTL(ctx, key).Result(); err != nil || ttl != time.Minute {
		t.Fatalf("quota TTL = %v, err = %v", ttl, err)
	}
}
