package httpapi

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Match the student service's per-actor window across gateway replicas.
var assistantQuota = redis.NewScript(`
local hits = redis.call('INCR', KEYS[1])
if redis.call('TTL', KEYS[1]) < 0 then redis.call('EXPIRE', KEYS[1], 60) end
return hits
`)

var assistantClient = &http.Client{
	Transport:     assistantTransport(),
	Timeout:       5 * time.Minute,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func assistantTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	return transport
}

func assistantHeaders(key, origin, actor string, raw []byte, personal string) http.Header {
	digest := func(data []byte) string {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	ts, nonce := strconv.FormatInt(time.Now().Unix(), 10), uuid()
	fields := []string{"POST", "/api/chat", origin, actor, ts, nonce, digest(raw)}
	headers := make(http.Header)
	headers.Set("Origin", origin)
	headers.Set("Content-Type", "application/json")
	headers.Set("Accept", "text/event-stream")
	headers.Set("X-Henubot-Actor", actor)
	headers.Set("X-Henubot-Ts", ts)
	headers.Set("X-Henubot-Nonce", nonce)
	if personal != "" {
		fields = append(fields, digest([]byte(personal)))
		headers.Set("X-Henubot-Personal-Token", personal)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(strings.Join(fields, "\n")))
	headers.Set("X-Henubot-Signature", hex.EncodeToString(mac.Sum(nil)))
	return headers
}

func (h *Handler) assistantChat(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	w.Header().Set("Referrer-Policy", "no-referrer")
	actor, ok := h.mcpSessionActor(w, r)
	if !ok {
		return
	}
	if !h.sameOriginJSON(r) {
		writeError(w, r, 403, "ORIGIN_REJECTED", "请在 HENU KIT 网站内重试")
		return
	}
	base, err := url.Parse(h.assistantURL)
	if err != nil || base.Hostname() == "" ||
		(base.Scheme != "http" && base.Scheme != "https") || base.User != nil ||
		(base.Path != "" && base.Path != "/") || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" ||
		len(strings.TrimSpace(h.assistantKey)) < 32 || h.redis == nil {
		assistantUnavailable(w, r)
		return
	}
	hits, err := assistantQuota.Run(r.Context(), h.redis, []string{"portal:assistant:chat:" + strings.ToLower(actor.UserID)}).Int()
	if err != nil {
		assistantUnavailable(w, r)
		return
	}
	if hits > 6 {
		w.Header().Set("Retry-After", "60")
		writeError(w, r, 429, "RATE_LIMITED", "请求过于频繁，请一分钟后重试")
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 6<<20))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, 413, "MESSAGE_TOO_LARGE", "消息太大，请删减附件后重试")
		return
	}
	if err != nil || !json.Valid(raw) {
		writeError(w, r, 400, "INVALID_MESSAGE", "消息内容无效，请新建对话后重试")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, base.JoinPath("api/chat").String(), bytes.NewReader(raw))
	if err != nil {
		assistantUnavailable(w, r)
		return
	}
	actor.UserID = strings.ToLower(actor.UserID)
	// Only the authenticated session may supply identity. Never reuse a grant.
	personal := ""
	if h.mcp != nil {
		personal = h.mcp.AssistantToken(r.Context(), actor)
	}
	req.Header = assistantHeaders(h.assistantKey, h.portalOrigin, actor.UserID, raw, personal)
	resp, err := assistantClient.Do(req)
	if err != nil {
		assistantUnavailable(w, r)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		assistantUnavailable(w, r)
		return
	}
	for _, key := range []string{"Content-Type", "X-Vercel-AI-UI-Message-Stream", "X-Vercel-AI-Data-Stream", "Retry-After"} {
		if value := resp.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	controller := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			if controller.Flush() != nil {
				return
			}
		}
		if readErr != nil {
			return
		}
	}
}

func assistantUnavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, 503, "ASSISTANT_UNAVAILABLE", "学生助手暂时不可用，请稍后重试")
}
