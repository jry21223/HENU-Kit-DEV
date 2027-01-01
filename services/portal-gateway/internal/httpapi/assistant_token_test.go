package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/henubotmcp"
)

func TestAssistantTokenExchange(t *testing.T) {
	const token = "opaque-personal-fixture"
	const path = "/internal/portal/assistant-token"
	const secret = "ops-test-secret"
	expiry := time.Now().Add(120 * time.Second).UTC().Format(time.RFC3339)
	valid := fmt.Sprintf(`{"access_token":%q,"token_type":"Bearer","user_id":%q,"scopes":["campus:read"],"expires_in":120,"expires_at":%q}`, token, mcpTestActor, expiry)
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"bound", 201, valid, token},
		{"unbound", 409, `{"error":{"code":"ACCOUNT_UNBOUND"}}`, ""},
		{"expired", 409, `{"error":{"code":"ACCOUNT_EXPIRED"}}`, ""},
		{"unavailable", 503, valid, ""},
		{"unexpected status", 200, valid, ""},
		{"invalid JSON", 201, "{", ""},
		{"wrong user", 201, strings.Replace(valid, mcpTestActor, "22222222-2222-4222-8222-222222222222", 1), ""},
		{"write scope", 201, strings.Replace(valid, `"campus:read"`, `"campus:read","campus:write"`, 1), ""},
		{"long TTL", 201, strings.Replace(valid, `"expires_in":120`, `"expires_in":3600`, 1), ""},
		{"unsafe header", 201, strings.Replace(valid, token, `bad\r\nheader`, 1), ""},
		{"stale grant", 201, strings.Replace(valid, expiry, "2000-01-01T00:00:00Z", 1), ""},
		{"timeout", 0, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var issued atomic.Int32
			ops := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				issued.Add(1)
				body, _ := io.ReadAll(r.Body)
				if r.Method != "POST" || r.RequestURI != path || string(body) != "{}" || r.Header.Get("X-Kit-User-Id") != mcpTestActor || r.Header.Get("Content-Type") != "application/json" {
					t.Error("incorrect exchange request")
				}
				for _, k := range []string{"Origin", "Authorization", "Cookie", "X-Henubot-Personal-Token"} {
					if r.Header.Values(k) != nil {
						t.Error("browser data sent to Ops", k)
					}
				}
				mac := hmac.New(sha256.New, []byte(secret))
				fmt.Fprintf(mac, "POST\n%s\n%s\n%s\n%s\n%s\n%x", path, r.Header.Get("X-Kit-Timestamp"), r.Header.Get("X-Kit-Nonce"), mcpTestActor, r.Header.Get("X-Kit-Display-Name"), sha256.Sum256([]byte("{}")))
				if r.Header.Get("X-Kit-Signature") != fmt.Sprintf("%x", mac.Sum(nil)) {
					t.Error("invalid Ops signature")
				}
				if tc.status == 0 {
					select {
					case <-r.Context().Done():
					case <-time.After(3 * time.Second):
						t.Error("exchange deadline exceeded")
					}
					return
				}
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer ops.Close()
			chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				checkChatHeaders(t, r.Header, tc.want)
				if tc.want == "" && r.Header.Values("X-Henubot-Personal-Token") != nil {
					t.Error("fallback must omit header")
				}
				for _, k := range []string{"X-Kit-User-Id", "Authorization", "Cookie"} {
					if r.Header.Values(k) != nil {
						t.Error("browser data sent to chat", k)
					}
				}
				io.WriteString(w, "data: hello\n\n")
			}))
			defer chat.Close()
			h := chatHandler(t, chat.URL)
			var err error
			h.mcp, err = henubotmcp.NewClient(ops.URL, secret)
			if err != nil {
				t.Fatal(err)
			}
			serveMCP(t, h, chatRequest(t, h, ""), 401)
			r := chatRequest(t, h, mcpTestActor)
			for _, k := range []string{"X-Kit-User-Id", "Authorization", "X-Henubot-Personal-Token", "X-Henubot-Signature", "X-Henubot-Actor"} {
				r.Header.Set(k, "forged")
			}
			w := serveMCP(t, h, r, 200)
			if issued.Load() != 1 || w.Body.String() != "data: hello\n\n" || w.Header().Values("X-Henubot-Personal-Token") != nil {
				t.Error("expected one exchange and only chat output")
			}
		})
	}
}
