package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	accountportfolio "henukit.dev/account-portfolio"
)

const (
	internalNotifyClientID = "library-internal-notifier"
	internalNotifyKeyID    = "internal-notify-key-1"
	internalNotifySecret   = "internal-notify-isolated-secret-32-bytes-minimum"
)

func randomNonce24(t *testing.T) string {
	t.Helper()
	var buf [24]byte
	if _, err := rand.Read(buf[:]); err != nil {
		t.Fatal(err)
	}
	return base64.RawURLEncoding.EncodeToString(buf[:])
}

func signInternalNotifyRequestAt(t *testing.T, request *http.Request, clientID, keyID, secret, nonce string, body []byte, timestamp time.Time) {
	t.Helper()
	ts := timestamp.UTC().Unix()
	tsStr := formatInt64(ts)
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		request.Method,
		request.URL.RequestURI(),
		tsStr,
		nonce,
		hex.EncodeToString(digest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	request.SetBasicAuth(clientID, secret)
	request.Header.Set("X-Service-Id", clientID)
	request.Header.Set("X-Key-Id", keyID)
	request.Header.Set("X-Timestamp", tsStr)
	request.Header.Set("X-Nonce", nonce)
	request.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
}

func formatInt64(v int64) string {
	return string(bytes.TrimSpace([]byte(json.Number(strings.TrimSpace(func() string {
		b, _ := json.Marshal(v)
		return string(b)
	}())))))
}

func sendInternalNotifyRaw(t *testing.T, baseURL string, body []byte) *http.Response {
	t.Helper()
	return sendInternalNotifyWithCreds(t, baseURL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, randomNonce24(t), time.Now().UTC(), body)
}

func sendInternalNotifyWithCreds(t *testing.T, baseURL, clientID, keyID, secret, nonce string, ts time.Time, body []byte) *http.Response {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, baseURL+"/api/v1/internal/notifications", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	signInternalNotifyRequestAt(t, request, clientID, keyID, secret, nonce, body, ts)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func newInternalNotifyServer(t *testing.T, pool *pgxpool.Pool) *httptest.Server {
	t.Helper()
	handler, err := accountportfolio.New(accountportfolio.Config{
		Database:               pool,
		ClientID:               "portal-gateway",
		Keys:                   map[string]string{"account-key": serviceSecret},
		ConsoleClientID:        "console-gateway",
		ConsoleKeys:            map[string]string{"console-key": consoleServiceSecret},
		BotClientID:            "henu-bot-membership",
		BotKeys:                map[string]string{"bot-key": botSecret},
		InternalNotifyClientID: internalNotifyClientID,
		InternalNotifyKeys:     map[string]string{internalNotifyKeyID: internalNotifySecret},
		PointCursorKey:         pointCursorTestKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func TestInternalNotifyKeyringIsolationAndConfigValidation(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	baseConfig := func() accountportfolio.Config {
		return accountportfolio.Config{
			Database:               pool,
			ClientID:               "portal-gateway",
			Keys:                   map[string]string{"account-key": serviceSecret},
			ConsoleClientID:        "console-gateway",
			ConsoleKeys:            map[string]string{"console-key": consoleServiceSecret},
			BotClientID:            "henu-bot-membership",
			BotKeys:                map[string]string{"bot-key": botSecret},
			InternalNotifyClientID: internalNotifyClientID,
			InternalNotifyKeys:     map[string]string{internalNotifyKeyID: internalNotifySecret},
			PointCursorKey:         pointCursorTestKey,
		}
	}

	for name, mutate := range map[string]func(*accountportfolio.Config){
		"missing client id": func(c *accountportfolio.Config) { c.InternalNotifyClientID = "" },
		"missing keys":      func(c *accountportfolio.Config) { c.InternalNotifyKeys = nil },
		"short secret":      func(c *accountportfolio.Config) { c.InternalNotifyKeys = map[string]string{"k1": "too-short"} },
		"empty key id":      func(c *accountportfolio.Config) { c.InternalNotifyKeys = map[string]string{" ": internalNotifySecret} },
		"reuses portal id":  func(c *accountportfolio.Config) { c.InternalNotifyClientID = c.ClientID },
		"reuses console id": func(c *accountportfolio.Config) { c.InternalNotifyClientID = c.ConsoleClientID },
		"reuses bot id":     func(c *accountportfolio.Config) { c.InternalNotifyClientID = c.BotClientID },
		"reuses portal key": func(c *accountportfolio.Config) { c.InternalNotifyKeys = c.Keys },
		"reuses console key": func(c *accountportfolio.Config) {
			c.InternalNotifyKeys = c.ConsoleKeys
		},
		"reuses bot key": func(c *accountportfolio.Config) { c.InternalNotifyKeys = c.BotKeys },
		"reuses cursor key": func(c *accountportfolio.Config) {
			c.PointCursorKey = []byte(internalNotifySecret[:32])
			c.InternalNotifyKeys = map[string]string{"k1": internalNotifySecret[:32]}
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := baseConfig()
			mutate(&cfg)
			if _, err := accountportfolio.New(cfg); err == nil {
				t.Fatalf("expected invalid internal-notify config %q to be rejected", name)
			}
		})
	}

	t.Run("unconfigured internal notify boots and fails closed with 401 INTERNAL_NOTIFY_UNAUTHORIZED", func(t *testing.T) {
		cfg := baseConfig()
		cfg.InternalNotifyClientID = ""
		cfg.InternalNotifyKeys = nil
		handler, err := accountportfolio.New(cfg)
		if err != nil {
			t.Fatalf("New() without internal notify = %v", err)
		}
		server := httptest.NewServer(handler)
		defer server.Close()
		payload, _ := json.Marshal(map[string]any{
			"user_id":         uuid.NewString(),
			"source_service":  "library",
			"source_event_id": "evt-unconfigured-1",
			"kind":            "submission_published",
			"title":           "资料已收录",
			"body":            "你的资料已进入公开资料库。",
		})
		resp := sendInternalNotifyRaw(t, server.URL, payload)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), `"INTERNAL_NOTIFY_UNAUTHORIZED"`) {
			t.Fatalf("unconfigured status=%d body=%s, want 401 INTERNAL_NOTIFY_UNAUTHORIZED", resp.StatusCode, body)
		}
	})
}

func TestInternalNotifyAuthAndKeyringIsolation(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	clearAccountPortfolio(t, pool)
	server := newInternalNotifyServer(t, pool)

	validBody, _ := json.Marshal(map[string]any{
		"user_id":         uuid.NewString(),
		"source_service":  "library",
		"source_event_id": "evt-auth-1",
		"kind":            "submission_published",
		"title":           "资料已收录",
		"body":            "你的资料已收录。",
	})

	assertUnauthorized := func(t *testing.T, resp *http.Response, label string) {
		t.Helper()
		raw := readBody(t, resp)
		if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(string(raw), `"INTERNAL_NOTIFY_UNAUTHORIZED"`) {
			t.Fatalf("%s: status=%d body=%s, want 401 INTERNAL_NOTIFY_UNAUTHORIZED", label, resp.StatusCode, raw)
		}
	}

	t.Run("rejects wrong credentials, wrong keyring, expired timestamp, bad nonce, bad signature", func(t *testing.T) {
		now := time.Now().UTC()
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, "portal-gateway", "account-key", serviceSecret, randomNonce24(t), now, validBody), "portal keyring")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, "console-gateway", "console-key", consoleServiceSecret, randomNonce24(t), now, validBody), "console keyring")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, "henu-bot-membership", "bot-key", botSecret, randomNonce24(t), now, validBody), "bot keyring")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, "wrong-key", internalNotifySecret, randomNonce24(t), now, validBody), "wrong key id")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, "wrong-secret-01234567890123456789", randomNonce24(t), now, validBody), "wrong secret")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, randomNonce24(t), now.Add(-6*time.Minute), validBody), "expired timestamp")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, randomNonce24(t), now.Add(6*time.Minute), validBody), "future timestamp")
		assertUnauthorized(t, sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, "not-24-bytes", now, validBody), "invalid nonce")

		// Mismatched Basic auth vs X-Service-Id
		req, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/internal/notifications", bytes.NewReader(validBody))
		signInternalNotifyRequestAt(t, req, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, randomNonce24(t), validBody, now)
		req.Header.Set("X-Service-Id", "other-service")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		assertUnauthorized(t, resp, "mismatched X-Service-Id")

		// 6-line actor signature instead of 5-line actorless signature
		uid := uuid.NewString()
		nonce6 := randomNonce24(t)
		tsStr := formatInt64(now.Unix())
		digest := sha256.Sum256(validBody)
		canonical6 := strings.Join([]string{"POST", "/api/v1/internal/notifications", tsStr, nonce6, hex.EncodeToString(digest[:]), uid}, "\n")
		mac6 := hmac.New(sha256.New, []byte(internalNotifySecret))
		mac6.Write([]byte(canonical6))
		req6, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/internal/notifications", bytes.NewReader(validBody))
		req6.SetBasicAuth(internalNotifyClientID, internalNotifySecret)
		req6.Header.Set("X-Service-Id", internalNotifyClientID)
		req6.Header.Set("X-Key-Id", internalNotifyKeyID)
		req6.Header.Set("X-Timestamp", tsStr)
		req6.Header.Set("X-Nonce", nonce6)
		req6.Header.Set("X-Actor-User-Id", uid)
		req6.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac6.Sum(nil)))
		resp6, err := http.DefaultClient.Do(req6)
		if err != nil {
			t.Fatal(err)
		}
		assertUnauthorized(t, resp6, "6-line actor signature")
	})

	t.Run("replayed nonce returns 401 INTERNAL_NOTIFY_UNAUTHORIZED", func(t *testing.T) {
		clearAccountPortfolio(t, pool)
		nonce := randomNonce24(t)
		now := time.Now().UTC()
		first := sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, nonce, now, validBody)
		firstRaw := readBody(t, first)
		if first.StatusCode != http.StatusCreated {
			t.Fatalf("first status=%d body=%s, want 201", first.StatusCode, firstRaw)
		}
		replayBody, _ := json.Marshal(map[string]any{
			"user_id":         uuid.NewString(),
			"source_service":  "library",
			"source_event_id": "evt-auth-2",
			"kind":            "submission_published",
			"title":           "资料已收录",
			"body":            "你的资料已收录。",
		})
		second := sendInternalNotifyWithCreds(t, server.URL, internalNotifyClientID, internalNotifyKeyID, internalNotifySecret, nonce, now, replayBody)
		assertUnauthorized(t, second, "replayed nonce")
	})

	t.Run("internal notify key rejected on existing portal, console, and bot endpoints", func(t *testing.T) {
		uid := uuid.NewString()
		for _, tc := range []struct {
			method string
			path   string
		}{
			{http.MethodGet, "/api/v1/account/summary"},
			{http.MethodGet, "/api/v1/account/notifications"},
			{http.MethodGet, "/api/v1/console/tickets"},
			{http.MethodGet, "/api/v1/bot/membership-entitlement"},
		} {
			req, _ := http.NewRequest(tc.method, server.URL+tc.path, nil)
			nonce := randomNonce24(t)
			now := time.Now().UTC()
			tsStr := formatInt64(now.Unix())
			digest := sha256.Sum256(nil)
			canonical := strings.Join([]string{tc.method, tc.path, tsStr, nonce, hex.EncodeToString(digest[:]), uid}, "\n")
			mac := hmac.New(sha256.New, []byte(internalNotifySecret))
			mac.Write([]byte(canonical))
			req.SetBasicAuth(internalNotifyClientID, internalNotifySecret)
			req.Header.Set("X-Service-Id", internalNotifyClientID)
			req.Header.Set("X-Key-Id", internalNotifyKeyID)
			req.Header.Set("X-Timestamp", tsStr)
			req.Header.Set("X-Nonce", nonce)
			req.Header.Set("X-Actor-User-Id", uid)
			req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = readBody(t, resp)
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s %s status=%d, want 401", tc.method, tc.path, resp.StatusCode)
			}
		}
	})
}

func TestInternalNotifyCreateReplayConflictAccountInitAndReads(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	clearAccountPortfolio(t, pool)
	server := newInternalNotifyServer(t, pool)

	brandNewUserID := uuid.NewString()
	payloadWithHref, _ := json.Marshal(map[string]any{
		"user_id":         brandNewUserID,
		"source_service":  "library",
		"source_event_id": "submission:sub-123:published",
		"kind":            "submission_published",
		"title":           "资料投稿已收录",
		"body":            "你提交的《计算机网络复习》已正式收录到公开资料库。",
		"action_href":     "/library/submissions?highlight=sub-123",
	})

	// 1. First write -> 201 Created + auto-initializes Account Portfolio rows
	resp1 := sendInternalNotifyRaw(t, server.URL, payloadWithHref)
	raw1 := readBody(t, resp1)
	if resp1.StatusCode != http.StatusCreated {
		t.Fatalf("first create status=%d body=%s, want 201", resp1.StatusCode, raw1)
	}
	var env1 struct {
		Data struct {
			Notification struct {
				ID         string  `json:"id"`
				Title      string  `json:"title"`
				Body       string  `json:"body"`
				Kind       string  `json:"kind"`
				ActionHref *string `json:"action_href"`
			} `json:"notification"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(raw1, &env1); err != nil {
		t.Fatal(err)
	}
	if env1.Data.Replayed || env1.Data.Notification.ID == "" || env1.Data.Notification.ActionHref == nil || *env1.Data.Notification.ActionHref != "/library/submissions?highlight=sub-123" || env1.RequestID == "" {
		t.Fatalf("unexpected 201 response: %s", raw1)
	}

	var accounts, points, memberships int
	if err := pool.QueryRow(t.Context(), `
		SELECT
			(SELECT count(*) FROM account_portfolio_accounts WHERE user_id=$1),
			(SELECT count(*) FROM account_portfolio_points WHERE user_id=$1 AND balance=0),
			(SELECT count(*) FROM account_portfolio_memberships WHERE user_id=$1 AND plan='free')
	`, brandNewUserID).Scan(&accounts, &points, &memberships); err != nil {
		t.Fatal(err)
	}
	if accounts != 1 || points != 1 || memberships != 1 {
		t.Fatalf("auto-initialized account rows = %d/%d/%d, want 1/1/1", accounts, points, memberships)
	}

	// 2. Replay -> 200 OK with replayed: true and same notification ID
	resp2 := sendInternalNotifyRaw(t, server.URL, payloadWithHref)
	raw2 := readBody(t, resp2)
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("replay status=%d body=%s, want 200", resp2.StatusCode, raw2)
	}
	var env2 struct {
		Data struct {
			Notification struct {
				ID         string  `json:"id"`
				ActionHref *string `json:"action_href"`
			} `json:"notification"`
			Replayed bool `json:"replayed"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw2, &env2); err != nil {
		t.Fatal(err)
	}
	if !env2.Data.Replayed || env2.Data.Notification.ID != env1.Data.Notification.ID {
		t.Fatalf("unexpected replay response: %s", raw2)
	}

	// 3. Cross-user event_id conflict -> 409 Conflict, no account created for other user
	otherUserID := uuid.NewString()
	conflictPayload, _ := json.Marshal(map[string]any{
		"user_id":         otherUserID,
		"source_service":  "library",
		"source_event_id": "submission:sub-123:published",
		"kind":            "submission_published",
		"title":           "资料投稿已收录",
		"body":            "冲突用户",
	})
	respConflict := sendInternalNotifyRaw(t, server.URL, conflictPayload)
	rawConflict := readBody(t, respConflict)
	if respConflict.StatusCode != http.StatusConflict {
		t.Fatalf("cross-user conflict status=%d body=%s, want 409", respConflict.StatusCode, rawConflict)
	}
	var otherAccounts int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM account_portfolio_accounts WHERE user_id=$1`, otherUserID).Scan(&otherAccounts); err != nil {
		t.Fatal(err)
	}
	if otherAccounts != 0 {
		t.Fatalf("conflicting user should not have initialized account rows, got %d", otherAccounts)
	}

	// 4. Create second notification WITHOUT action_href and verify GET + mark-read
	noHrefPayload, _ := json.Marshal(map[string]any{
		"user_id":         brandNewUserID,
		"source_service":  "library",
		"source_event_id": "submission:sub-124:rejected",
		"kind":            "submission_rejected",
		"title":           "资料投稿未通过",
		"body":            "请补充清晰页码后重新提交。",
	})
	respNoHref := sendInternalNotifyRaw(t, server.URL, noHrefPayload)
	rawNoHref := readBody(t, respNoHref)
	if respNoHref.StatusCode != http.StatusCreated {
		t.Fatalf("no-href create status=%d body=%s, want 201", respNoHref.StatusCode, rawNoHref)
	}
	if bytes.Contains(rawNoHref, []byte(`"action_href"`)) {
		t.Fatalf("null action_href should be omitted in JSON: %s", rawNoHref)
	}

	listResp := sendOwnerJSON(t, server.URL, http.MethodGet, brandNewUserID, "/api/v1/account/notifications", "owner-list-notif-1", "", "")
	listRaw := readBody(t, listResp)
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("owner notifications status=%d body=%s", listResp.StatusCode, listRaw)
	}
	var listEnv struct {
		Data struct {
			Notifications []map[string]any `json:"notifications"`
		} `json:"data"`
	}
	if err := json.Unmarshal(listRaw, &listEnv); err != nil {
		t.Fatal(err)
	}
	if len(listEnv.Data.Notifications) != 2 {
		t.Fatalf("notifications len=%d, want 2", len(listEnv.Data.Notifications))
	}
	foundWithHref := false
	foundWithoutHref := false
	for _, item := range listEnv.Data.Notifications {
		if item["id"] == env1.Data.Notification.ID {
			foundWithHref = item["action_href"] == "/library/submissions?highlight=sub-123"
		} else {
			_, hasHref := item["action_href"]
			foundWithoutHref = !hasHref
		}
	}
	if !foundWithHref || !foundWithoutHref {
		t.Fatalf("list notifications action_href mismatch: %s", listRaw)
	}

	// Mark read preserves action_href
	readResp := sendOwnerJSON(t, server.URL, http.MethodPost, brandNewUserID, "/api/v1/account/notifications/"+env1.Data.Notification.ID+"/read", "owner-mark-read-1", "idem-read-notif-1", "")
	readRaw := readBody(t, readResp)
	if readResp.StatusCode != http.StatusOK {
		t.Fatalf("mark-read status=%d body=%s", readResp.StatusCode, readRaw)
	}
	if !strings.Contains(string(readRaw), `"/library/submissions?highlight=sub-123"`) {
		t.Fatalf("mark-read response missing action_href: %s", readRaw)
	}
}

func TestInternalNotifyConcurrentDuplicates(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	clearAccountPortfolio(t, pool)
	server := newInternalNotifyServer(t, pool)

	userID := uuid.NewString()
	payload, _ := json.Marshal(map[string]any{
		"user_id":         userID,
		"source_service":  "library",
		"source_event_id": "concurrent-event-1",
		"kind":            "submission_pr_opened",
		"title":           "已生成审核 PR",
		"body":            "系统已为你的投稿生成仓库 PR。",
		"action_href":     "/library/submissions",
	})

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	type outcome struct {
		status   int
		id       string
		replayed bool
		raw      string
	}
	outcomes := make(chan outcome, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp := sendInternalNotifyRaw(t, server.URL, payload)
			raw := readBody(t, resp)
			var env struct {
				Data struct {
					Notification struct {
						ID string `json:"id"`
					} `json:"notification"`
					Replayed bool `json:"replayed"`
				} `json:"data"`
			}
			_ = json.Unmarshal(raw, &env)
			outcomes <- outcome{status: resp.StatusCode, id: env.Data.Notification.ID, replayed: env.Data.Replayed, raw: string(raw)}
		}()
	}
	close(start)
	wg.Wait()
	close(outcomes)

	createdCount := 0
	replayedCount := 0
	var seenID string
	for out := range outcomes {
		if seenID == "" {
			seenID = out.id
		} else if out.id != seenID {
			t.Fatalf("concurrent requests created distinct IDs: %s vs %s (%s)", seenID, out.id, out.raw)
		}
		switch out.status {
		case http.StatusCreated:
			if out.replayed {
				t.Fatalf("201 response had replayed=true: %s", out.raw)
			}
			createdCount++
		case http.StatusOK:
			if !out.replayed {
				t.Fatalf("200 response had replayed=false: %s", out.raw)
			}
			replayedCount++
		default:
			t.Fatalf("unexpected concurrent status %d: %s", out.status, out.raw)
		}
	}
	if createdCount != 1 || replayedCount != workers-1 {
		t.Fatalf("created=%d replayed=%d, want 1 and %d", createdCount, replayedCount, workers-1)
	}
	var dbRows int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM account_portfolio_notifications WHERE source_service='library' AND source_event_id='concurrent-event-1'`).Scan(&dbRows); err != nil {
		t.Fatal(err)
	}
	if dbRows != 1 {
		t.Fatalf("db row count=%d, want 1", dbRows)
	}
}

func TestInternalNotifyValidation(t *testing.T) {
	pool, err := pgxpool.New(t.Context(), testDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	clearAccountPortfolio(t, pool)
	server := newInternalNotifyServer(t, pool)

	base := func() map[string]any {
		return map[string]any{
			"user_id":         uuid.NewString(),
			"source_service":  "library",
			"source_event_id": "evt-validate-" + uuid.NewString(),
			"kind":            "submission_published",
			"title":           "通知标题",
			"body":            "通知正文内容",
		}
	}

	assertBadRequest := func(t *testing.T, raw []byte, label string) {
		t.Helper()
		resp := sendInternalNotifyRaw(t, server.URL, raw)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), `"INVALID_REQUEST"`) {
			t.Fatalf("%s: status=%d body=%s, want 400 INVALID_REQUEST", label, resp.StatusCode, body)
		}
	}

	for name, href := range map[string]string{
		"protocol-relative": "//evil.com",
		"backslash":         `/\evil`,
		"tab control":       "/\t/evil",
		"newline control":   "/\n/evil",
		"trailing newline":  "/library\n",
		"delete control":    "/library\x7f",
		"absolute https":    "https://evil.com",
		"empty":             "",
		"missing slash":     "library/submissions",
		"too long":          "/" + strings.Repeat("a", 512),
	} {
		t.Run("rejects unsafe action_href: "+name, func(t *testing.T) {
			m := base()
			m["action_href"] = href
			raw, _ := json.Marshal(m)
			assertBadRequest(t, raw, name)
		})
	}

	for name, mutate := range map[string]func(map[string]any){
		"unknown field":            func(m map[string]any) { m["extra"] = "nope" },
		"invalid user_id":          func(m map[string]any) { m["user_id"] = "not-a-uuid" },
		"urn:uuid user_id":         func(m map[string]any) { m["user_id"] = "urn:uuid:" + uuid.NewString() },
		"braced user_id":           func(m map[string]any) { m["user_id"] = "{" + uuid.NewString() + "}" },
		"hyphen-free user_id":      func(m map[string]any) { m["user_id"] = strings.ReplaceAll(uuid.NewString(), "-", "") },
		"invalid source_service":   func(m map[string]any) { m["source_service"] = "Library" },
		"empty source_event_id":    func(m map[string]any) { m["source_event_id"] = "   " },
		"nul byte source_event_id": func(m map[string]any) { m["source_event_id"] = "evt\x00-1" },
		"too long source_event":    func(m map[string]any) { m["source_event_id"] = strings.Repeat("e", 201) },
		"invalid kind":             func(m map[string]any) { m["kind"] = "BAD KIND!" },
		"empty title":              func(m map[string]any) { m["title"] = "   " },
		"nul byte title":           func(m map[string]any) { m["title"] = "通知\x00标题" },
		"title exceeds 160 runes":  func(m map[string]any) { m["title"] = strings.Repeat("字", 161) },
		"empty body":               func(m map[string]any) { m["body"] = "  " },
		"nul byte body":            func(m map[string]any) { m["body"] = "通知\x00正文" },
		"body exceeds 2000 runes":  func(m map[string]any) { m["body"] = strings.Repeat("文", 2001) },
	} {
		t.Run("rejects invalid body: "+name, func(t *testing.T) {
			m := base()
			mutate(m)
			raw, _ := json.Marshal(m)
			assertBadRequest(t, raw, name)
		})
	}

	t.Run("non-canonical user_id replay never returns 409 or 503 and uppercase canonical replay returns 200", func(t *testing.T) {
		canonicalUser := uuid.NewString()
		eventID := "evt-uuid-replay-" + uuid.NewString()
		createPayload, _ := json.Marshal(map[string]any{
			"user_id":         canonicalUser,
			"source_service":  "library",
			"source_event_id": eventID,
			"kind":            "submission_published",
			"title":           "资料已收录",
			"body":            "你的资料已进入公开资料库。",
		})
		resp := sendInternalNotifyRaw(t, server.URL, createPayload)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("seed notification status=%d body=%s, want 201", resp.StatusCode, body)
		}

		for variant, variantUserID := range map[string]string{
			"braced":      "{" + canonicalUser + "}",
			"hyphen-free": strings.ReplaceAll(canonicalUser, "-", ""),
			"urn:uuid":    "urn:uuid:" + canonicalUser,
		} {
			replayPayload, _ := json.Marshal(map[string]any{
				"user_id":         variantUserID,
				"source_service":  "library",
				"source_event_id": eventID,
				"kind":            "submission_published",
				"title":           "资料已收录",
				"body":            "你的资料已进入公开资料库。",
			})
			assertBadRequest(t, replayPayload, "replay "+variant)
		}

		upperPayload, _ := json.Marshal(map[string]any{
			"user_id":         strings.ToUpper(canonicalUser),
			"source_service":  "library",
			"source_event_id": eventID,
			"kind":            "submission_published",
			"title":           "资料已收录",
			"body":            "你的资料已进入公开资料库。",
		})
		upperResp := sendInternalNotifyRaw(t, server.URL, upperPayload)
		upperBody := readBody(t, upperResp)
		if upperResp.StatusCode != http.StatusOK || !strings.Contains(string(upperBody), `"replayed":true`) {
			t.Fatalf("uppercase canonical replay status=%d body=%s, want 200 replayed=true", upperResp.StatusCode, upperBody)
		}
	})

	t.Run("accepts exact 160-rune title, 2000-rune body, and root slash action_href", func(t *testing.T) {
		m := base()
		m["title"] = strings.Repeat("字", 160)
		m["body"] = strings.Repeat("文", 2000)
		m["action_href"] = "/"
		raw, _ := json.Marshal(m)
		resp := sendInternalNotifyRaw(t, server.URL, raw)
		body := readBody(t, resp)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("boundary create status=%d body=%s, want 201", resp.StatusCode, body)
		}
	})
}

func TestServiceNotificationsMigrationUpDownAndConstraints(t *testing.T) {
	ctx := context.Background()
	pool := newIsolatedMigrationPool(t, "account_portfolio_service_notifications_mig")
	defer pool.Close()

	if err := accountportfolio.ApplyMigrations(ctx, pool); err != nil {
		t.Fatalf("initial ApplyMigrations() = %v", err)
	}

	// Verify 000009 down reverses all columns, constraints, indexes, and version record, and up replays cleanly.
	down := readMigration(t, "000009_service_notifications.down.sql")
	if _, err := pool.Exec(ctx, down); err != nil {
		t.Fatalf("000009 down = %v", err)
	}
	var colCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*)
		FROM information_schema.columns
		WHERE table_schema=current_schema()
		  AND table_name='account_portfolio_notifications'
		  AND column_name IN ('source_service', 'source_event_id', 'action_href')
	`).Scan(&colCount); err != nil {
		t.Fatal(err)
	}
	if colCount != 0 {
		t.Fatalf("000009 down left %d columns, want 0", colCount)
	}

	if err := accountportfolio.ApplyMigrations(ctx, pool); err != nil {
		t.Fatalf("reapply ApplyMigrations() = %v", err)
	}

	const userID = "11111111-1111-4111-8111-111111111111"
	if _, err := pool.Exec(ctx, `INSERT INTO account_portfolio_accounts(user_id) VALUES($1)`, userID); err != nil {
		t.Fatal(err)
	}

	// NULL source_service/source_event_id allows multiple non-service notifications.
	for i := 0; i < 2; i++ {
		if _, err := pool.Exec(ctx, `
			INSERT INTO account_portfolio_notifications(id, user_id, title, body, kind)
			VALUES($1, $2, 'title', 'body', 'ticket_status')
		`, uuid.NewString(), userID); err != nil {
			t.Fatalf("insert null source notification %d: %v", i, err)
		}
	}

	// DB constraints reject invalid source_service, source_event_id, action_href, and duplicate (source_service, source_event_id).
	if _, err := pool.Exec(ctx, `
		INSERT INTO account_portfolio_notifications(id, user_id, title, body, kind, source_service, source_event_id, action_href)
		VALUES($1, $2, 't', 'b', 'k', 'library', 'evt-1', '/library')
	`, uuid.NewString(), userID); err != nil {
		t.Fatalf("insert valid service notification: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO account_portfolio_notifications(id, user_id, title, body, kind, source_service, source_event_id)
		VALUES($1, $2, 't', 'b', 'k', 'library', 'evt-1')
	`, uuid.NewString(), userID); err == nil {
		t.Fatal("expected duplicate (source_service, source_event_id) to fail")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO account_portfolio_notifications(id, user_id, title, body, kind, source_service, source_event_id, action_href)
		VALUES($1, $2, 't', 'b', 'k', 'library', 'evt-bad-href', '//evil.com')
	`, uuid.NewString(), userID); err == nil {
		t.Fatal("expected protocol-relative action_href to violate DB constraint")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO account_portfolio_notifications(id, user_id, title, body, kind, source_service, source_event_id)
		VALUES($1, $2, 't', 'b', 'k', 'BadService', 'evt-bad-svc')
	`, uuid.NewString(), userID); err == nil {
		t.Fatal("expected invalid source_service to violate DB constraint")
	}
}
