package tests

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPlatformOperationsSessionRevocationIsIdempotentAuditedAndQueryable(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	targetUserID := uuid.New()
	targetSessionID := uuid.New()
	tokenHash := sha256.Sum256([]byte("target-session-" + targetSessionID.String()))
	if _, err := fixture.pool.Exec(context.Background(), `
		INSERT INTO users (id, email_verified, status) VALUES ($1, true, 'active');
	`, targetUserID); err != nil {
		t.Fatalf("seed revocation target user: %v", err)
	}
	if _, err := fixture.pool.Exec(context.Background(), `
		INSERT INTO sessions (id, user_id, kind, token_hash, expires_at)
		VALUES ($1, $2, 'core', $3, now() + interval '1 hour')
	`, targetSessionID, targetUserID, tokenHash[:]); err != nil {
		t.Fatalf("seed revocation target Session: %v", err)
	}

	path := "/api/v1/platform-operations/sessions/" + targetSessionID.String() + "/revocations"
	key := "idem_" + uuid.NewString()
	first := sendInboxRequest(t, fixture, http.MethodPost, path, `{"expected_active":true}`, key, "nonce_"+uuid.NewString(), "req_platform_session_revoke")
	firstPayload := decodePlatformOperation(t, first, http.StatusOK)
	if firstPayload.Status != "succeeded" || firstPayload.Operation != "session_revoke" || firstPayload.ResourceID != targetSessionID.String() {
		t.Fatalf("unexpected Session revocation result: %+v", firstPayload)
	}
	replay := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, path, `{"expected_active":true}`, key, "nonce_"+uuid.NewString(), "req_platform_session_replay"), http.StatusOK)
	if replay != firstPayload {
		t.Fatalf("idempotent Session replay changed result: first=%+v replay=%+v", firstPayload, replay)
	}

	statusPath := "/api/v1/platform-operations/operations/session_revoke"
	resolved := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodGet, statusPath, "", key, "nonce_"+uuid.NewString(), "req_platform_session_status"), http.StatusOK)
	if resolved != firstPayload {
		t.Fatalf("resolved operation status = %+v, want %+v", resolved, firstPayload)
	}
	unknown := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodGet, statusPath, "", "idem_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_platform_session_unknown"), http.StatusOK)
	if unknown.Status != "unknown" || unknown.Operation != "session_revoke" || unknown.ResourceID != "" {
		t.Fatalf("unknown operation status = %+v", unknown)
	}

	var revoked bool
	var audits int
	if err := fixture.pool.QueryRow(context.Background(), `
		SELECT revoked_at IS NOT NULL,
		       (SELECT count(*) FROM platform_operations_audit_events WHERE resource_id = $1)
		FROM sessions WHERE id = $1
	`, targetSessionID).Scan(&revoked, &audits); err != nil {
		t.Fatalf("read Session revocation facts: %v", err)
	}
	if !revoked || audits != 1 {
		t.Fatalf("Session revoked/audits = %t/%d, want true/1", revoked, audits)
	}
}

func TestPlatformOperationsAccessUpdateUsesRevisionIdempotencyAndAudit(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	targetUserID := uuid.New()
	if _, err := fixture.pool.Exec(context.Background(), `INSERT INTO users (id, email_verified, status) VALUES ($1, true, 'active')`, targetUserID); err != nil {
		t.Fatalf("seed access-update target: %v", err)
	}

	path := "/api/v1/platform-operations/users/" + targetUserID.String() + "/access-updates"
	body := `{"expected_revision":1,"status":"suspended","grants":[{"role_code":"operations-operator","scope":{"kind":"product","product_code":"quizcraft"}}]}`
	key := "idem_" + uuid.NewString()
	first := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, path, body, key, "nonce_"+uuid.NewString(), "req_platform_access_update"), http.StatusOK)
	if first.Status != "succeeded" || first.Operation != "access_update" || first.ResourceID != targetUserID.String() || first.ResourceVersion != 2 {
		t.Fatalf("unexpected access-update result: %+v", first)
	}
	replay := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, path, body, key, "nonce_"+uuid.NewString(), "req_platform_access_replay"), http.StatusOK)
	if replay != first {
		t.Fatalf("idempotent access replay changed result: first=%+v replay=%+v", first, replay)
	}
	changedBody := `{"expected_revision":1,"status":"deleted","grants":[]}`
	changedReplay := sendInboxRequest(t, fixture, http.MethodPost, path, changedBody, key, "nonce_"+uuid.NewString(), "req_platform_access_changed_replay")
	changedReplay.Body.Close()
	if changedReplay.StatusCode != http.StatusConflict {
		t.Fatalf("changed idempotent replay = %d, want 409", changedReplay.StatusCode)
	}

	stale := sendInboxRequest(t, fixture, http.MethodPost, path, body, "idem_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_platform_access_stale")
	defer stale.Body.Close()
	if stale.StatusCode != http.StatusConflict {
		payload, _ := io.ReadAll(stale.Body)
		t.Fatalf("stale access update = %d: %s, want 409", stale.StatusCode, payload)
	}

	var status, scopeKind, productCode string
	var revision int64
	var audits int
	if err := fixture.pool.QueryRow(context.Background(), `
		SELECT users.status, users.authorization_revision, grants.scope_kind, grants.product_code,
		       (SELECT count(*) FROM platform_operations_audit_events WHERE resource_id = users.id)
		FROM users
		JOIN user_role_grants AS grants ON grants.user_id = users.id AND grants.status = 'active'
		WHERE users.id = $1
	`, targetUserID).Scan(&status, &revision, &scopeKind, &productCode, &audits); err != nil {
		t.Fatalf("read updated access facts: %v", err)
	}
	if status != "suspended" || revision != 2 || scopeKind != "product" || productCode != "quizcraft" || audits != 1 {
		t.Fatalf("updated access = status:%s revision:%d scope:%s/%s audits:%d", status, revision, scopeKind, productCode, audits)
	}
	if _, err := fixture.pool.Exec(context.Background(), `UPDATE platform_operations_audit_events SET request_id = 'req_mutated' WHERE resource_id = $1`, targetUserID); err == nil {
		t.Fatal("append-only Platform Operations audit accepted UPDATE")
	}
	if _, err := fixture.pool.Exec(context.Background(), `DELETE FROM platform_operations_audit_events WHERE resource_id = $1`, targetUserID); err == nil {
		t.Fatal("append-only Platform Operations audit accepted DELETE")
	}
}

func TestPlatformOperationsDeniesProductScopedGrant(t *testing.T) {
	fixture := newInboxFixture(t)
	ctx := context.Background()
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO permission_codes (code, description) VALUES ('platform.operations.read', 'Read Platform Operations') ON CONFLICT DO NOTHING`, nil},
		{`INSERT INTO role_permissions (role_id, permission_code) SELECT id, 'platform.operations.read' FROM authorization_roles WHERE code = 'operations-operator' ON CONFLICT DO NOTHING`, nil},
	}
	for _, statement := range statements {
		if _, err := fixture.pool.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatalf("seed product-scoped grant: %v", err)
		}
	}
	response := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_platform_operations_product_scope")
	defer response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("product-scoped Platform Operations read = %d: %s, want 403", response.StatusCode, payload)
	}
}

type platformOperationResult struct {
	Operation       string `json:"operation"`
	Status          string `json:"status"`
	ResourceID      string `json:"resource_id,omitempty"`
	ResourceVersion int64  `json:"resource_version,omitempty"`
}

func decodePlatformOperation(t *testing.T, response *http.Response, wantStatus int) platformOperationResult {
	t.Helper()
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != wantStatus {
		t.Fatalf("Platform Operation = %d: %s, want %d", response.StatusCode, payload, wantStatus)
	}
	var envelope struct {
		Data platformOperationResult `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode Platform Operation: %v", err)
	}
	return envelope.Data
}

func TestPlatformOperationsSnapshotIsScopedAndContainsNoSecrets(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	seedPlatformOperationsFacts(t, fixture)

	response := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_platform_operations_read")
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(response.Body)
		t.Fatalf("Platform Operations snapshot = %d: %s, want 200", response.StatusCode, payload)
	}
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"token_hash", "secret_hash", "provider_message_id", "code_hash", "recipient_ciphertext", "source body must stay private"} {
		if strings.Contains(string(payload), secret) {
			t.Fatalf("Platform Operations response leaked %q: %s", secret, payload)
		}
	}

	var envelope struct {
		Data struct {
			Accounts []struct {
				ID                    string  `json:"id"`
				DisplayName           *string `json:"display_name"`
				Email                 string  `json:"email"`
				Status                string  `json:"status"`
				AuthorizationRevision int64   `json:"authorization_revision"`
				Grants                []struct {
					RoleCode string `json:"role_code"`
				} `json:"grants"`
			} `json:"accounts"`
			Sessions []struct {
				ID          string  `json:"id"`
				UserID      string  `json:"user_id"`
				DisplayName *string `json:"display_name"`
				Email       string  `json:"email"`
			} `json:"sessions"`
			Mail struct {
				Pending   int64 `json:"pending"`
				Delivered int64 `json:"delivered"`
				Failed    int64 `json:"failed"`
			} `json:"mail"`
			InboxItems []struct {
				SourceProductCode string `json:"source_product_code"`
				SourceResourceID  string `json:"source_resource_id"`
			} `json:"inbox_items"`
			Audit []struct {
				RequestID      string  `json:"request_id"`
				PermissionCode string  `json:"permission_code"`
				DisplayName    *string `json:"display_name"`
				Email          string  `json:"email"`
			} `json:"audit"`
			Dependencies struct {
				Postgres string `json:"postgres"`
				Redis    string `json:"redis"`
			} `json:"dependencies"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode Platform Operations snapshot: %v", err)
	}
	if len(envelope.Data.Accounts) == 0 || len(envelope.Data.Sessions) == 0 || len(envelope.Data.InboxItems) == 0 || len(envelope.Data.Audit) == 0 {
		t.Fatalf("snapshot omitted an operational area: %+v", envelope.Data)
	}
	if len(envelope.Data.Accounts[0].Grants) == 0 {
		t.Fatalf("snapshot omitted account permission grants: %+v", envelope.Data.Accounts[0])
	}
	if envelope.Data.Accounts[0].DisplayName == nil || *envelope.Data.Accounts[0].DisplayName == "" {
		t.Fatalf("snapshot account omitted display_name: %+v", envelope.Data.Accounts[0])
	}
	if envelope.Data.Accounts[0].Email == "" || envelope.Data.Sessions[0].Email == "" || envelope.Data.Audit[0].Email == "" {
		t.Fatalf("snapshot omitted Platform Core-owned email: account=%+v session=%+v audit=%+v", envelope.Data.Accounts[0], envelope.Data.Sessions[0], envelope.Data.Audit[0])
	}
	if envelope.Data.Sessions[0].DisplayName == nil || *envelope.Data.Sessions[0].DisplayName == "" {
		t.Fatalf("snapshot Session omitted display_name: %+v", envelope.Data.Sessions[0])
	}
	if envelope.Data.Audit[0].DisplayName == nil || *envelope.Data.Audit[0].DisplayName == "" {
		t.Fatalf("snapshot audit event omitted display_name: %+v", envelope.Data.Audit[0])
	}
	if envelope.Data.Mail.Pending != 1 || envelope.Data.Mail.Delivered != 1 || envelope.Data.Mail.Failed != 1 {
		t.Fatalf("mail status counts = %+v, want pending/delivered/failed = 1/1/1", envelope.Data.Mail)
	}
	if envelope.Data.Dependencies.Postgres != "ready" || envelope.Data.Dependencies.Redis != "ready" {
		t.Fatalf("dependency status = %+v, want ready/ready", envelope.Data.Dependencies)
	}

}

func TestPlatformOperationsPagesPastInitialBoundedWindow(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	ctx := context.Background()

	for index := 0; index < 21; index++ {
		seedLookupIdentity(t, fixture, fmt.Sprintf("platform-page-%02d@henu.edu.cn", index), fmt.Sprintf("分页账户 %02d", index))
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO sessions (id, user_id, kind, token_hash, expires_at, created_at)
		SELECT gen_random_uuid(), $1, 'core', digest('platform-page-session-' || value::text, 'sha256'), now() + interval '1 day', now() - value * interval '1 minute'
		FROM generate_series(1, 25) AS value`, fixture.userID); err != nil {
		t.Fatalf("seed paged Sessions: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO operations_inbox_items (source_product_code, source_resource_type, source_resource_id, priority, created_by, updated_by, updated_at)
		SELECT 'quizcraft', 'feedback', 'paged-feedback-' || value::text, 'normal', $1, $1, now() - value * interval '1 minute'
		FROM generate_series(1, 25) AS value`, fixture.userID); err != nil {
		t.Fatalf("seed paged Inbox items: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO platform_operations_audit_events (actor_user_id, request_id, operation, resource_kind, resource_id, result_payload, created_at)
		SELECT $1, 'req_platform_page_' || value::text, 'access_update', 'user', gen_random_uuid(), '{"status":"succeeded"}'::jsonb, now() - value * interval '1 minute'
		FROM generate_series(1, 25) AS value`, fixture.userID); err != nil {
		t.Fatalf("seed paged audit events: %v", err)
	}

	decode := func(path string) struct {
		Accounts   []json.RawMessage `json:"accounts"`
		Sessions   []json.RawMessage `json:"sessions"`
		InboxItems []json.RawMessage `json:"inbox_items"`
		Audit      []json.RawMessage `json:"audit"`
		Pagination struct {
			Accounts   platformPageState `json:"accounts"`
			Sessions   platformPageState `json:"sessions"`
			InboxItems platformPageState `json:"inbox_items"`
			Audit      platformPageState `json:"audit"`
		} `json:"pagination"`
		GeneratedAt time.Time `json:"generated_at"`
	} {
		t.Helper()
		response := sendInboxRequest(t, fixture, http.MethodGet, path, "", "", "nonce_"+uuid.NewString(), "req_platform_operations_page")
		defer response.Body.Close()
		payload, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("Platform Operations page = %d: %s", response.StatusCode, payload)
		}
		var envelope struct {
			Data struct {
				Accounts   []json.RawMessage `json:"accounts"`
				Sessions   []json.RawMessage `json:"sessions"`
				InboxItems []json.RawMessage `json:"inbox_items"`
				Audit      []json.RawMessage `json:"audit"`
				Pagination struct {
					Accounts   platformPageState `json:"accounts"`
					Sessions   platformPageState `json:"sessions"`
					InboxItems platformPageState `json:"inbox_items"`
					Audit      platformPageState `json:"audit"`
				} `json:"pagination"`
				GeneratedAt time.Time `json:"generated_at"`
			} `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decode Platform Operations page: %v", err)
		}
		return envelope.Data
	}

	first := decode("/api/v1/platform-operations")
	for name, state := range map[string]platformPageState{"accounts": first.Pagination.Accounts, "sessions": first.Pagination.Sessions, "inbox": first.Pagination.InboxItems, "audit": first.Pagination.Audit} {
		if state.Page != 1 || state.NextPage == nil || *state.NextPage != 2 || state.NextCursor == nil || *state.NextCursor == "" {
			t.Fatalf("%s first page state = %+v, want page 1 -> 2", name, state)
		}
	}
	missingSnapshot := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations?accounts_page=2", "", "", "nonce_"+uuid.NewString(), "req_platform_operations_missing_snapshot")
	missingSnapshot.Body.Close()
	if missingSnapshot.StatusCode != http.StatusBadRequest {
		t.Fatalf("Platform Operations continuation without snapshot = %d, want 400", missingSnapshot.StatusCode)
	}
	tamperedCursor := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations?accounts_page=2&accounts_cursor=tampered&snapshot_at="+url.QueryEscape(first.GeneratedAt.Format(time.RFC3339Nano)), "", "", "nonce_"+uuid.NewString(), "req_platform_operations_bad_cursor")
	tamperedCursor.Body.Close()
	if tamperedCursor.StatusCode != http.StatusBadRequest {
		t.Fatalf("Platform Operations tampered cursor = %d, want 400", tamperedCursor.StatusCode)
	}
	oversizedCursor := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations?accounts_page=2&accounts_cursor="+strings.Repeat("x", 513)+"&snapshot_at="+url.QueryEscape(first.GeneratedAt.Format(time.RFC3339Nano)), "", "", "nonce_"+uuid.NewString(), "req_platform_operations_oversized_cursor")
	oversizedCursor.Body.Close()
	if oversizedCursor.StatusCode != http.StatusBadRequest {
		t.Fatalf("Platform Operations oversized cursor = %d, want 400", oversizedCursor.StatusCode)
	}
	var originalAccountCount int
	if err := fixture.pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE created_at <= $1`, first.GeneratedAt).Scan(&originalAccountCount); err != nil {
		t.Fatalf("count snapshot accounts: %v", err)
	}
	deletedAccountID := ""
	for _, raw := range first.Accounts {
		var account struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &account); err == nil && account.ID != fixture.userID.String() {
			deletedAccountID = account.ID
			break
		}
	}
	if deletedAccountID == "" {
		t.Fatal("no removable account found on first page")
	}
	if _, err := fixture.pool.Exec(ctx, `DELETE FROM email_identities WHERE user_id=$1`, deletedAccountID); err != nil {
		t.Fatalf("delete first-page identity between continuations: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, deletedAccountID); err != nil {
		t.Fatalf("delete first-page account between continuations: %v", err)
	}
	seedLookupIdentity(t, fixture, "platform-page-new@henu.edu.cn", "新增账户")
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO sessions (id, user_id, kind, token_hash, expires_at) VALUES (gen_random_uuid(), $1, 'core', digest('platform-page-new-session', 'sha256'), now() + interval '1 day')`, fixture.userID); err != nil {
		t.Fatalf("seed Session after snapshot: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO operations_inbox_items (source_product_code, source_resource_type, source_resource_id, priority, created_by, updated_by) VALUES ('quizcraft', 'feedback', 'paged-feedback-new', 'normal', $1, $1)`, fixture.userID); err != nil {
		t.Fatalf("seed Inbox item after snapshot: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO platform_operations_audit_events (actor_user_id, request_id, operation, resource_kind, resource_id, result_payload) VALUES ($1, 'req_platform_page_new', 'access_update', 'user', gen_random_uuid(), '{"status":"succeeded"}'::jsonb)`, fixture.userID); err != nil {
		t.Fatalf("seed audit event after snapshot: %v", err)
	}

	second := decode("/api/v1/platform-operations?accounts_page=2&accounts_cursor=" + url.QueryEscape(*first.Pagination.Accounts.NextCursor) + "&sessions_page=2&sessions_cursor=" + url.QueryEscape(*first.Pagination.Sessions.NextCursor) + "&inbox_page=2&inbox_cursor=" + url.QueryEscape(*first.Pagination.InboxItems.NextCursor) + "&audit_page=2&audit_cursor=" + url.QueryEscape(*first.Pagination.Audit.NextCursor) + "&snapshot_at=" + url.QueryEscape(first.GeneratedAt.Format(time.RFC3339Nano)))
	if len(second.Accounts) == 0 || len(second.Accounts) > 20 || len(second.Sessions) == 0 || len(second.Sessions) > 20 || len(second.InboxItems) == 0 || len(second.InboxItems) > 20 || len(second.Audit) == 0 || len(second.Audit) > 20 {
		t.Fatalf("second page sizes accounts=%d sessions=%d inbox=%d audit=%d", len(second.Accounts), len(second.Sessions), len(second.InboxItems), len(second.Audit))
	}
	for name, state := range map[string]platformPageState{"accounts": second.Pagination.Accounts, "sessions": second.Pagination.Sessions, "inbox": second.Pagination.InboxItems, "audit": second.Pagination.Audit} {
		if state.Page != 2 || state.NextPage != nil || state.NextCursor != nil {
			t.Fatalf("%s second page state = %+v, want exhausted page 2", name, state)
		}
	}
	if len(first.Accounts)+len(second.Accounts) != originalAccountCount {
		t.Fatalf("stable account continuation returned %d rows across deletion, want %d", len(first.Accounts)+len(second.Accounts), originalAccountCount)
	}
	for name, pages := range map[string][][]json.RawMessage{"accounts": {first.Accounts, second.Accounts}, "sessions": {first.Sessions, second.Sessions}, "inbox": {first.InboxItems, second.InboxItems}, "audit": {first.Audit, second.Audit}} {
		seen := map[string]struct{}{}
		for _, page := range pages {
			for _, item := range page {
				if _, duplicate := seen[string(item)]; duplicate {
					t.Fatalf("%s stable snapshot repeated a row across pages: %s", name, item)
				}
				seen[string(item)] = struct{}{}
			}
		}
	}
	rateKey := "platform-core:platform-read-minute:" + testClientID + ":" + fixture.userID.String()
	if err := fixture.redisClient.Set(ctx, rateKey, 120, time.Minute).Err(); err != nil {
		t.Fatalf("seed actor-scoped Platform Operations rate limit: %v", err)
	}
	rateLimited := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_platform_operations_rate_limited")
	rateLimited.Body.Close()
	if rateLimited.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("actor-scoped Platform Operations rate limit = %d, want 429", rateLimited.StatusCode)
	}
}

func TestPlatformOperationsAccountSearchUsesBodyAndReturnsEditableAccount(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	targetID := seedLookupIdentity(t, fixture, "target.operator@henu.edu.cn", "目标运营员")
	if _, err := fixture.pool.Exec(context.Background(), `
		INSERT INTO user_role_grants (user_id, role_id, scope_kind)
		SELECT $1, id, 'platform' FROM authorization_roles WHERE code = 'operations-operator'`, targetID); err != nil {
		t.Fatalf("grant target account: %v", err)
	}

	for _, query := range []string{"目标运营", "target.operator@henu.edu.cn"} {
		body := fmt.Sprintf(`{"query":%q,"page":1,"snapshot_at":%q}`, query, time.Now().UTC().Format(time.RFC3339Nano))
		response := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-operations/accounts/search", body, "", "nonce_"+uuid.NewString(), "req_platform_account_search")
		payload, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("account search %q = %d: %s", query, response.StatusCode, payload)
		}
		var envelope struct {
			Data struct {
				Accounts []struct {
					ID     string `json:"id"`
					Email  string `json:"email"`
					Grants []struct {
						RoleCode string `json:"role_code"`
					} `json:"grants"`
				} `json:"accounts"`
				NextPage *int `json:"next_page"`
			} `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil || len(envelope.Data.Accounts) != 1 || envelope.Data.Accounts[0].ID != targetID || envelope.Data.Accounts[0].Email != "target.operator@henu.edu.cn" || len(envelope.Data.Accounts[0].Grants) != 1 || envelope.Data.Accounts[0].Grants[0].RoleCode != "operations-operator" || envelope.Data.NextPage != nil {
			t.Fatalf("account search %q payload=%s err=%v", query, payload, err)
		}
	}

	invalid := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-operations/accounts/search", `{"query":"","page":0}`, "", "nonce_"+uuid.NewString(), "req_platform_account_search_invalid")
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid account page = %d, want 400", invalid.StatusCode)
	}
	oversizedBody := fmt.Sprintf(`{"query":%q,"page":1,"snapshot_at":%q}`, strings.Repeat("x", 101), time.Now().UTC().Format(time.RFC3339Nano))
	oversized := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-operations/accounts/search", oversizedBody, "", "nonce_"+uuid.NewString(), "req_platform_account_search_oversized")
	oversized.Body.Close()
	if oversized.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized account search = %d, want 400", oversized.StatusCode)
	}
}

func TestPlatformOperationsAccountSearchCursorIsStableAndQueryBound(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	for index := 0; index < 21; index++ {
		seedLookupIdentity(t, fixture, fmt.Sprintf("cursor-search-%02d@henu.edu.cn", index), fmt.Sprintf("游标目标 %02d", index))
	}
	snapshotResponse := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_platform_account_cursor_snapshot")
	var snapshotEnvelope struct {
		Data struct {
			GeneratedAt time.Time `json:"generated_at"`
		} `json:"data"`
	}
	if snapshotResponse.StatusCode != http.StatusOK || json.NewDecoder(snapshotResponse.Body).Decode(&snapshotEnvelope) != nil {
		snapshotResponse.Body.Close()
		t.Fatalf("read account search snapshot = %d", snapshotResponse.StatusCode)
	}
	snapshotResponse.Body.Close()
	snapshotAt := snapshotEnvelope.Data.GeneratedAt
	type searchPage struct {
		Accounts []struct {
			ID string `json:"id"`
		} `json:"accounts"`
		NextPage   *int    `json:"next_page"`
		NextCursor *string `json:"next_cursor"`
	}
	decode := func(body, requestID string) (searchPage, int) {
		t.Helper()
		response := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-operations/accounts/search", body, "", "nonce_"+uuid.NewString(), requestID)
		defer response.Body.Close()
		payload, _ := io.ReadAll(response.Body)
		if response.StatusCode != http.StatusOK {
			return searchPage{}, response.StatusCode
		}
		var envelope struct {
			Data searchPage `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decode account cursor page: %v", err)
		}
		return envelope.Data, response.StatusCode
	}
	firstBody := fmt.Sprintf(`{"query":"游标目标","page":1,"snapshot_at":%q}`, snapshotAt.Format(time.RFC3339Nano))
	first, status := decode(firstBody, "req_platform_account_cursor_first")
	if status != http.StatusOK || len(first.Accounts) != 20 || first.NextPage == nil || *first.NextPage != 2 || first.NextCursor == nil {
		t.Fatalf("first account cursor page = status %d payload %+v", status, first)
	}
	alteredBody := fmt.Sprintf(`{"query":"其他目标","page":2,"snapshot_at":%q,"cursor":%q}`, snapshotAt.Format(time.RFC3339Nano), *first.NextCursor)
	if _, alteredStatus := decode(alteredBody, "req_platform_account_cursor_altered"); alteredStatus != http.StatusBadRequest {
		t.Fatalf("cursor reused with another query = %d, want 400", alteredStatus)
	}
	secondBody := fmt.Sprintf(`{"query":"游标目标","page":2,"snapshot_at":%q,"cursor":%q}`, snapshotAt.Format(time.RFC3339Nano), *first.NextCursor)
	second, secondStatus := decode(secondBody, "req_platform_account_cursor_second")
	if secondStatus != http.StatusOK || len(second.Accounts) == 0 || second.NextPage != nil || second.NextCursor != nil {
		t.Fatalf("second account cursor page = status %d payload %+v", secondStatus, second)
	}
	seen := map[string]struct{}{}
	for _, account := range append(first.Accounts, second.Accounts...) {
		if _, duplicate := seen[account.ID]; duplicate {
			t.Fatalf("account cursor repeated %s", account.ID)
		}
		seen[account.ID] = struct{}{}
	}
}

type platformPageState struct {
	Page       int     `json:"page"`
	NextPage   *int    `json:"next_page"`
	NextCursor *string `json:"next_cursor"`
}

func TestPlatformOperationsSnapshotRetainsAuditRowsAfterActorHardDelete(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)
	ctx := context.Background()
	actorID := uuid.New()
	sessionID := uuid.New()
	tokenHash := sha256.Sum256([]byte("audit-actor-session-" + actorID.String()))
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO users (id, email_verified, status, display_name) VALUES ($1, true, 'active', '已删除审计员')`, actorID); err != nil {
		t.Fatalf("seed audit actor: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `INSERT INTO sessions (id, user_id, kind, token_hash, expires_at) VALUES ($1, $2, 'core', $3, now() + interval '1 hour')`, sessionID, actorID, tokenHash[:]); err != nil {
		t.Fatalf("seed audit actor Session: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO authorization_audit_events (
			session_id, actor_user_id, request_id, service_id, permission_code,
			target_kind, decision, reason_code
		) VALUES ($1, $2, 'req_audit_actor_deleted', $3, 'platform.operations.read', 'platform', 'denied', 'NO_GRANT')
	`, sessionID, actorID, testClientID); err != nil {
		t.Fatalf("seed authorization audit event: %v", err)
	}
	before := snapshotAuditEvent(t, fixture, "req_audit_actor_deleted")
	if before.DisplayName == nil || *before.DisplayName != "已删除审计员" {
		t.Fatalf("audit event display_name = %v, want 已删除审计员", before.DisplayName)
	}
	if before.ActorUserID != actorID.String() || before.PermissionCode != "platform.operations.read" || before.TargetKind != "platform" || before.Decision != "denied" || before.ReasonCode != "NO_GRANT" || before.CreatedAt == "" || before.RequestID != "req_audit_actor_deleted" {
		t.Fatalf("audit event missing auditable facts: %+v", before)
	}

	// Simulate an out-of-band hard delete that future FK policy could permit:
	// the audit row must survive via LEFT JOIN and keep every other fact.
	if _, err := fixture.pool.Exec(ctx, `ALTER TABLE authorization_audit_events DROP CONSTRAINT authorization_audit_events_actor_user_id_fkey, DROP CONSTRAINT authorization_audit_events_session_id_fkey`); err != nil {
		t.Fatalf("drop audit actor foreign keys: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = fixture.pool.Exec(cleanupCtx, `DELETE FROM authorization_audit_events WHERE actor_user_id = $1`, actorID)
		_, _ = fixture.pool.Exec(cleanupCtx, `ALTER TABLE authorization_audit_events ADD CONSTRAINT authorization_audit_events_actor_user_id_fkey FOREIGN KEY (actor_user_id) REFERENCES users(id) ON DELETE RESTRICT, ADD CONSTRAINT authorization_audit_events_session_id_fkey FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE RESTRICT`)
	})
	if _, err := fixture.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, actorID); err != nil {
		t.Fatalf("hard delete audit actor: %v", err)
	}
	after := snapshotAuditEvent(t, fixture, "req_audit_actor_deleted")
	if after.RequestID != before.RequestID || after.ActorUserID != before.ActorUserID || after.PermissionCode != before.PermissionCode || after.TargetKind != before.TargetKind || after.Decision != before.Decision || after.ReasonCode != before.ReasonCode {
		t.Fatalf("audit row lost facts after actor hard delete: before=%+v after=%+v", before, after)
	}
	if after.DisplayName != nil {
		t.Fatalf("audit row retained display_name of a deleted actor: %+v", after)
	}
}

type snapshotAuditFact struct {
	RequestID      string  `json:"request_id"`
	ActorUserID    string  `json:"actor_user_id"`
	DisplayName    *string `json:"display_name"`
	PermissionCode string  `json:"permission_code"`
	TargetKind     string  `json:"target_kind"`
	Decision       string  `json:"decision"`
	ReasonCode     string  `json:"reason_code"`
	CreatedAt      string  `json:"created_at"`
}

func snapshotAuditEvent(t *testing.T, fixture inboxFixture, requestID string) snapshotAuditFact {
	t.Helper()
	response := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_platform_snapshot_audit")
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("Platform Operations snapshot = %d: %s, want 200", response.StatusCode, payload)
	}
	var envelope struct {
		Data struct {
			Audit []snapshotAuditFact `json:"audit"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode audit snapshot: %v", err)
	}
	for _, event := range envelope.Data.Audit {
		if event.RequestID == requestID {
			return event
		}
	}
	t.Fatalf("snapshot omitted audit event %s: %s", requestID, payload)
	return snapshotAuditFact{}
}

func grantPlatformOperations(t *testing.T, fixture inboxFixture) {
	t.Helper()
	ctx := context.Background()
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO permission_codes (code, description)
		  VALUES ('platform.operations.read', 'Read Platform Operations'),
		         ('platform.operations.write', 'Write Platform Operations')
		  ON CONFLICT (code) DO NOTHING`, nil},
		{`INSERT INTO role_permissions (role_id, permission_code)
		  SELECT id, permission
		  FROM authorization_roles
		  CROSS JOIN unnest(ARRAY['platform.operations.read', 'platform.operations.write']) AS permission
		  WHERE code = 'operations-operator'
		  ON CONFLICT DO NOTHING`, nil},
		{`INSERT INTO user_role_grants (user_id, role_id, scope_kind)
		  SELECT $1, id, 'platform' FROM authorization_roles WHERE code = 'operations-operator'`, []any{fixture.userID}},
	}
	for _, statement := range statements {
		if _, err := fixture.pool.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatalf("grant Platform Operations access: %v", err)
		}
	}
}

func seedPlatformOperationsFacts(t *testing.T, fixture inboxFixture) {
	t.Helper()
	ctx := context.Background()
	if _, err := fixture.pool.Exec(ctx, `
		WITH seeded_codes AS (
			INSERT INTO verification_codes (
				email_lookup_hash, purpose, request_key, request_fingerprint,
				code_nonce, code_hash, expires_at
			)
			SELECT decode(repeat('00', 32), 'hex'), 'login', 'request-key-' || value,
			       decode(repeat('01', 32), 'hex'), decode(repeat('02', 16), 'hex'),
			       decode(repeat('03', 32), 'hex'), now() + interval '10 minutes'
			FROM generate_series(1, 3) AS value
			RETURNING id, request_key
		)
		INSERT INTO mail_outbox (
			verification_code_id, dedupe_key, request_id, kind, priority,
			recipient_ciphertext, payload_ciphertext, status,
			accepted_at, delivered_at, failed_at
		)
		SELECT id, 'dedupe-' || request_key, 'req_mail_' || right(request_key, 1),
		       'verification_code', 'critical', decode('00', 'hex'), decode('00', 'hex'),
		       CASE right(request_key, 1) WHEN '1' THEN 'pending' WHEN '2' THEN 'delivered' ELSE 'failed' END,
		       CASE WHEN right(request_key, 1) = '2' THEN now() END,
		       CASE WHEN right(request_key, 1) = '2' THEN now() END,
		       CASE WHEN right(request_key, 1) = '3' THEN now() END
		FROM seeded_codes
	`); err != nil {
		t.Fatalf("seed Platform Operations mail facts: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO operations_inbox_items (
			source_product_code, source_resource_type, source_resource_id,
			priority, created_by, updated_by
		) VALUES ('quizcraft', 'feedback', 'feedback-private-reference', 'high', $1, $1)
	`, fixture.userID); err != nil {
		t.Fatalf("seed Platform Operations Inbox facts: %v", err)
	}
}

func TestPlatformOperationsWorkerControlPauseDrainResumeAuditIdempotencyAndRevocation(t *testing.T) {
	fixture := newInboxFixture(t)
	grantPlatformOperations(t, fixture)

	nodeID := uuid.New()
	workerA := uuid.New()
	workerB := uuid.New()
	now := time.Now().UTC().Format(time.RFC3339Nano)

	sendHeartbeat := func(slotsA int, reqID string) {
		t.Helper()
		hbBody := fmt.Sprintf(`{
			"node_id":%q,"name":"wsl-home","version":"1.2.0","source":"wsl-private","source_at":%q,
			"processes":[
				{"id":%q,"name":"cover-worker-a","capability":"cover.render","version":"1.2.0","slots_used":%d,"slots_total":2},
				{"id":%q,"name":"cover-worker-b","capability":"cover.render","version":"1.2.0","slots_used":0,"slots_total":2}
			]
		}`, nodeID, now, workerA, slotsA, workerB)
		resp := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-nodes/heartbeats", hbBody, "", "nonce_"+uuid.NewString(), reqID)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			payload, _ := io.ReadAll(resp.Body)
			t.Fatalf("heartbeat = %d: %s, want 202", resp.StatusCode, payload)
		}
	}

	readWorkerStatus := func(workerID string) (nodeStatus, procStatus, desired string, rev int64) {
		t.Helper()
		resp := sendInboxRequest(t, fixture, http.MethodGet, "/api/v1/platform-operations", "", "", "nonce_"+uuid.NewString(), "req_worker_snap_"+uuid.NewString()[:8])
		defer resp.Body.Close()
		payload, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("snapshot = %d: %s, want 200", resp.StatusCode, payload)
		}
		var env struct {
			Data struct {
				Nodes []struct {
					ID        string `json:"id"`
					Status    string `json:"status"`
					Processes []struct {
						ID           string `json:"id"`
						Status       string `json:"status"`
						DesiredState string `json:"desired_state"`
						Revision     int64  `json:"revision"`
					} `json:"processes"`
				} `json:"nodes"`
			} `json:"data"`
		}
		if err := json.Unmarshal(payload, &env); err != nil {
			t.Fatalf("decode snapshot: %v", err)
		}
		for _, n := range env.Data.Nodes {
			if n.ID != nodeID.String() {
				continue
			}
			for _, p := range n.Processes {
				if p.ID == workerID {
					return n.Status, p.Status, p.DesiredState, p.Revision
				}
			}
		}
		t.Fatalf("worker %s not found in snapshot: %s", workerID, payload)
		return "", "", "", 0
	}

	// Register node with workerA carrying 1 in-flight slot and workerB idle.
	sendHeartbeat(1, "req_hb_initial")

	controlPath := "/api/v1/platform-operations/workers/" + workerA.String() + "/controls"
	pauseKey := "idem_pause_" + uuid.NewString()
	pauseBody := `{"action":"pause","expected_revision":1,"reason":"switch host to gaming"}`

	// 1. Pause workerA -> revision 2.
	paused := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, controlPath, pauseBody, pauseKey, "nonce_"+uuid.NewString(), "req_worker_pause"), http.StatusOK)
	if paused.Status != "succeeded" || paused.Operation != "worker_control" || paused.ResourceID != workerA.String() || paused.ResourceVersion != 2 {
		t.Fatalf("pause result = %+v", paused)
	}

	// 2. Idempotent replay with same key & body returns exact original result.
	replayed := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, controlPath, pauseBody, pauseKey, "nonce_"+uuid.NewString(), "req_worker_pause_replay"), http.StatusOK)
	if replayed != paused {
		t.Fatalf("idempotent replay = %+v, want %+v", replayed, paused)
	}

	// 3. Reusing same key with different payload returns 409 IDEMPOTENCY_CONFLICT.
	conflictReplay := sendInboxRequest(t, fixture, http.MethodPost, controlPath, `{"action":"drain","expected_revision":1,"reason":"changed"}`, pauseKey, "nonce_"+uuid.NewString(), "req_worker_idem_conflict")
	conflictReplay.Body.Close()
	if conflictReplay.StatusCode != http.StatusConflict {
		t.Fatalf("idempotency conflict status = %d, want 409", conflictReplay.StatusCode)
	}

	// 4. Stale expected_revision with a new key returns 409 VERSION_CONFLICT.
	stale := sendInboxRequest(t, fixture, http.MethodPost, controlPath, `{"action":"drain","expected_revision":1,"reason":"stale rev"}`, "idem_stale_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_worker_stale")
	stale.Body.Close()
	if stale.StatusCode != http.StatusConflict {
		t.Fatalf("stale revision status = %d, want 409", stale.StatusCode)
	}

	// 5. Resolve operation status by original idempotency key.
	statusPath := "/api/v1/platform-operations/operations/worker_control"
	resolved := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodGet, statusPath, "", pauseKey, "nonce_"+uuid.NewString(), "req_worker_status"), http.StatusOK)
	if resolved != paused {
		t.Fatalf("resolved worker_control status = %+v, want %+v", resolved, paused)
	}

	// 6. Heartbeat preserves paused desired_state and revision; with slots_used=1 status is draining, with slots_used=0 status is drained.
	sendHeartbeat(1, "req_hb_while_draining")
	nStatus, pStatus, desired, rev := readWorkerStatus(workerA.String())
	if nStatus != "online" || pStatus != "draining" || desired != "paused" || rev != 2 {
		t.Fatalf("while in-flight: node=%q proc=%q desired=%q rev=%d, want online/draining/paused/2", nStatus, pStatus, desired, rev)
	}

	sendHeartbeat(0, "req_hb_drained")
	nStatus, pStatus, desired, rev = readWorkerStatus(workerA.String())
	if nStatus != "online" || pStatus != "drained" || desired != "paused" || rev != 2 {
		t.Fatalf("after in-flight zero: node=%q proc=%q desired=%q rev=%d, want online/drained/paused/2", nStatus, pStatus, desired, rev)
	}

	// 7. Transition paused -> draining -> running (resume).
	drained := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, controlPath, `{"action":"drain","expected_revision":2,"reason":"drain before maintenance"}`, "idem_drain_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_worker_drain"), http.StatusOK)
	if drained.ResourceVersion != 3 {
		t.Fatalf("drain revision = %d, want 3", drained.ResourceVersion)
	}
	resumed := decodePlatformOperation(t, sendInboxRequest(t, fixture, http.MethodPost, controlPath, `{"action":"resume","expected_revision":3,"reason":"maintenance finished"}`, "idem_resume_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_worker_resume"), http.StatusOK)
	if resumed.ResourceVersion != 4 {
		t.Fatalf("resume revision = %d, want 4", resumed.ResourceVersion)
	}
	nStatus, pStatus, desired, rev = readWorkerStatus(workerA.String())
	if nStatus != "online" || pStatus != "online" || desired != "running" || rev != 4 {
		t.Fatalf("after resume: node=%q proc=%q desired=%q rev=%d, want online/online/running/4", nStatus, pStatus, desired, rev)
	}

	// 8. Audit table records 3 immutable entries for worker_process with operator, reason, and desired_state.
	var auditCount int
	var lastAuditPayload []byte
	if err := fixture.pool.QueryRow(context.Background(), `
		SELECT count(*),
		       (SELECT result_payload FROM platform_operations_audit_events WHERE resource_kind = 'worker_process' AND resource_id = $1 ORDER BY created_at DESC LIMIT 1)
		FROM platform_operations_audit_events
		WHERE resource_kind = 'worker_process' AND resource_id = $1 AND actor_user_id = $2
	`, workerA, fixture.userID).Scan(&auditCount, &lastAuditPayload); err != nil {
		t.Fatalf("query worker control audit: %v", err)
	}
	if auditCount != 3 || !strings.Contains(string(lastAuditPayload), `"maintenance finished"`) || !strings.Contains(string(lastAuditPayload), `"running"`) {
		t.Fatalf("audit count=%d payload=%s", auditCount, lastAuditPayload)
	}

	// 9. Revoking the node permanently blocks resume (409).
	revokeResp := sendInboxRequest(t, fixture, http.MethodPost, "/api/v1/platform-nodes/"+nodeID.String()+"/revocations", "", "", "nonce_"+uuid.NewString(), "req_node_revoke")
	revokeResp.Body.Close()
	if revokeResp.StatusCode != http.StatusOK {
		t.Fatalf("node revoke = %d, want 200", revokeResp.StatusCode)
	}
	revokedResume := sendInboxRequest(t, fixture, http.MethodPost, controlPath, `{"action":"resume","expected_revision":5,"reason":"try resume revoked"}`, "idem_revoked_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_worker_revoked_resume")
	revokedResume.Body.Close()
	if revokedResume.StatusCode != http.StatusConflict {
		t.Fatalf("resume revoked node worker = %d, want 409", revokedResume.StatusCode)
	}

	// 10. Revoking operator permission blocks replaying/querying original idempotency key (403).
	if _, err := fixture.pool.Exec(context.Background(), `UPDATE user_role_grants SET status = 'revoked', revoked_at = now() WHERE user_id = $1`, fixture.userID); err != nil {
		t.Fatalf("revoke operator grant: %v", err)
	}
	deniedStatus := sendInboxRequest(t, fixture, http.MethodGet, statusPath, "", pauseKey, "nonce_"+uuid.NewString(), "req_worker_status_denied")
	deniedStatus.Body.Close()
	if deniedStatus.StatusCode != http.StatusForbidden {
		t.Fatalf("revoked operator operation lookup = %d, want 403", deniedStatus.StatusCode)
	}
	deniedReplay := sendInboxRequest(t, fixture, http.MethodPost, controlPath, pauseBody, pauseKey, "nonce_"+uuid.NewString(), "req_worker_replay_denied")
	deniedReplay.Body.Close()
	if deniedReplay.StatusCode != http.StatusForbidden {
		t.Fatalf("revoked operator replay = %d, want 403", deniedReplay.StatusCode)
	}
}

func TestPlatformOperationsWorkerControlDeniesProductScope(t *testing.T) {
	fixture := newInboxFixture(t)
	ctx := context.Background()
	for _, stmt := range []string{
		`INSERT INTO permission_codes (code, description) VALUES ('platform.operations.write', 'Write Platform Operations') ON CONFLICT DO NOTHING`,
		`INSERT INTO role_permissions (role_id, permission_code) SELECT id, 'platform.operations.write' FROM authorization_roles WHERE code = 'operations-operator' ON CONFLICT DO NOTHING`,
	} {
		if _, err := fixture.pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("seed product-scoped write grant: %v", err)
		}
	}
	path := "/api/v1/platform-operations/workers/" + uuid.NewString() + "/controls"
	resp := sendInboxRequest(t, fixture, http.MethodPost, path, `{"action":"pause","expected_revision":1,"reason":"unauthorized scope"}`, "idem_scope_"+uuid.NewString(), "nonce_"+uuid.NewString(), "req_worker_scope_denied")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("product-scoped worker control = %d: %s, want 403", resp.StatusCode, payload)
	}
}
