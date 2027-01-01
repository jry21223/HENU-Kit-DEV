package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	platformcore "henukit.dev/platform-core"
	"henukit.dev/platform-core/internal/contract"
	"henukit.dev/platform-core/internal/servicetoken"
)

func TestPlatformServiceTokenLifecycleRegistryAndIsolation(t *testing.T) {
	ctx := context.Background()
	pool, redisClient := openDependencies(t, ctx)
	resetIdentityTables(t, ctx, pool, redisClient)
	seedIdentity(t, ctx, pool)

	var actorID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM users LIMIT 1`).Scan(&actorID); err != nil {
		t.Fatalf("load seeded user: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO permission_codes (code, description, status) VALUES
			('quizcraft.workshop.read', 'read workshop', 'active'),
			('quizcraft.workshop.write', 'write workshop', 'active'),
			('quizcraft.workshop.publish', 'publish workshop', 'active'),
			('library.read', 'read library', 'active'),
			('platform.operations.read', 'read platform ops', 'active')
		ON CONFLICT (code) DO UPDATE SET status = 'active'
	`); err != nil {
		t.Fatalf("seed permissions: %v", err)
	}
	var roleID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO authorization_roles (code, display_name, status)
		VALUES ('multi-product-operator', 'Multi-Product Operator', 'active')
		RETURNING id::text
	`).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO role_permissions (role_id, permission_code) VALUES
			($1::uuid, 'quizcraft.workshop.read'),
			($1::uuid, 'quizcraft.workshop.write'),
			($1::uuid, 'quizcraft.workshop.publish'),
			($1::uuid, 'library.read'),
			($1::uuid, 'platform.operations.read')
	`, roleID); err != nil {
		t.Fatalf("seed role permissions: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO user_role_grants (user_id, role_id, scope_kind, product_code)
		VALUES ($1::uuid, $2::uuid, 'product', 'quizcraft'),
		       ($1::uuid, $2::uuid, 'product', 'library'),
		       ($1::uuid, $2::uuid, 'platform', NULL)
	`, actorID, roleID); err != nil {
		t.Fatalf("seed user role grants: %v", err)
	}

	var logBuf bytes.Buffer
	handler, err := platformcore.New(platformcore.Config{
		Database: pool, Redis: redisClient, Logger: slog.New(slog.NewJSONHandler(&logBuf, nil)),
		IdempotencyEncryptionKey: testIdempotencyEncryptionKey,
	})
	if err != nil {
		t.Fatalf("create platform core: %v", err)
	}
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)

	// Disabled product scope (library.read) MUST be rejected at mint even though actor holds RBAC grant.
	if _, err := servicetoken.Mint(ctx, pool, servicetoken.MintInput{
		Name:        "disabled-library-token",
		ActorUserID: actorID,
		Scopes:      []string{"library.read"},
		TTLDays:     30,
	}); !errors.Is(err, servicetoken.ErrScopeDisabled) {
		t.Fatalf("mint disabled scope err = %v, want ErrScopeDisabled", err)
	}

	// Mint enabled QuizCraft Workshop scopes.
	minted, err := servicetoken.Mint(ctx, pool, servicetoken.MintInput{
		Name:          "owner-automation",
		ActorUserID:   actorID,
		OperatorLabel: "owner-automation",
		Scopes:        []string{servicetoken.ScopeQuizcraftWorkshopRead, servicetoken.ScopeQuizcraftWorkshopWrite},
		TTLDays:       90,
	})
	if err != nil {
		t.Fatalf("Mint() error = %v", err)
	}
	if !strings.HasPrefix(minted.Plaintext, servicetoken.TokenPrefix) {
		t.Fatalf("unexpected token prefix: %q", minted.Plaintext)
	}

	// Verify plaintext is never stored in DB.
	var storedHash []byte
	var storedPrefix string
	if err := pool.QueryRow(ctx, `SELECT token_hash, token_prefix FROM platform_service_tokens WHERE id = $1::uuid`, minted.Token.ID).Scan(&storedHash, &storedPrefix); err != nil {
		t.Fatalf("query stored token: %v", err)
	}
	expectedHash := servicetoken.HashToken(minted.Plaintext)
	if !bytes.Equal(storedHash, expectedHash[:]) {
		t.Fatal("stored hash does not match SHA-256 of plaintext")
	}
	if storedPrefix == minted.Plaintext || strings.Contains(string(storedHash), minted.Plaintext) {
		t.Fatal("plaintext leaked into database")
	}

	verify := func(nonce string, payload map[string]any) (int, []byte) {
		t.Helper()
		raw, _ := json.Marshal(payload)
		req, reqErr := http.NewRequest(http.MethodPost, server.URL+"/api/v1/service-tokens/verify", bytes.NewReader(raw))
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		req.SetBasicAuth(testClientID, testClientSecret)
		req.Header.Set(contract.ServiceIDHeader, testClientID)
		req.Header.Set(contract.KeyIDHeader, testKeyID)
		req.Header.Set(contract.TimestampHeader, fmt.Sprintf("%d", time.Now().Unix()))
		req.Header.Set(contract.NonceHeader, nonce)
		signExchangeRequest(t, req)
		resp, doErr := server.Client().Do(req)
		if doErr != nil {
			t.Fatal(doErr)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(body), minted.Plaintext) {
			t.Fatal("plaintext token leaked in HTTP response")
		}
		return resp.StatusCode, body
	}

	// 1. Product-scoped whoami succeeds and returns actor + token metadata + effective permissions.
	status, body := verify("nonce_st_whoami", map[string]any{
		"token":   minted.Plaintext,
		"product": "quizcraft",
		"scope":   map[string]string{"kind": "product", "product_code": "quizcraft"},
	})
	if status != http.StatusOK {
		t.Fatalf("whoami status = %d body = %s, want 200", status, body)
	}
	var env struct {
		Data struct {
			Allowed              bool     `json:"allowed"`
			TokenID              string   `json:"token_id"`
			TokenName            string   `json:"token_name"`
			OperatorLabel        string   `json:"operator_label"`
			ActorUserID          string   `json:"actor_user_id"`
			Product              string   `json:"product"`
			EffectivePermissions []string `json:"effective_permissions"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode whoami: %v", err)
	}
	if !env.Data.Allowed || env.Data.TokenID != minted.Token.ID || env.Data.TokenName != "owner-automation" || env.Data.ActorUserID != actorID || env.Data.Product != "quizcraft" {
		t.Fatalf("unexpected whoami payload: %+v", env.Data)
	}

	// 2. Allowed read & write on bank resource scope.
	bankID := uuid.NewString()
	for idx, perm := range []string{servicetoken.ScopeQuizcraftWorkshopRead, servicetoken.ScopeQuizcraftWorkshopWrite} {
		code, respBody := verify(fmt.Sprintf("nonce_st_allow_%d", idx), map[string]any{
			"token":           minted.Plaintext,
			"product":         "quizcraft",
			"permission_code": perm,
			"scope":           map[string]string{"kind": "resource", "product_code": "quizcraft", "resource_type": "bank", "resource_id": bankID},
		})
		if code != http.StatusOK {
			t.Fatalf("%s status = %d body = %s, want 200", perm, code, respBody)
		}
	}

	// 3. Missing publish scope returns 403.
	status, body = verify("nonce_st_missing_publish", map[string]any{
		"token":           minted.Plaintext,
		"product":         "quizcraft",
		"permission_code": servicetoken.ScopeQuizcraftWorkshopPublish,
		"scope":           map[string]string{"kind": "resource", "product_code": "quizcraft", "resource_type": "bank", "resource_id": bankID},
	})
	if status != http.StatusForbidden {
		t.Fatalf("missing publish scope status = %d body = %s, want 403", status, body)
	}

	// 4. Disabled product / unregistered permission / cross-product requests ALL return 403.
	for idx, tc := range []map[string]any{
		{
			"token":           minted.Plaintext,
			"product":         "library",
			"permission_code": "library.read",
			"scope":           map[string]string{"kind": "product", "product_code": "library"},
		},
		{
			"token":   minted.Plaintext,
			"product": "library",
			"scope":   map[string]string{"kind": "product", "product_code": "library"},
		},
		{
			"token":           minted.Plaintext,
			"product":         "platform",
			"permission_code": "platform.operations.read",
			"scope":           map[string]string{"kind": "platform"},
		},
		{
			"token":           minted.Plaintext,
			"product":         "food",
			"permission_code": servicetoken.ScopeQuizcraftWorkshopRead,
			"scope":           map[string]string{"kind": "product", "product_code": "food"},
		},
	} {
		code, _ := verify(fmt.Sprintf("nonce_st_isolated_%d", idx), tc)
		if code != http.StatusForbidden {
			t.Fatalf("isolated case %d status = %d, want 403", idx, code)
		}
	}

	// 5. Forged / wrong-prefix tokens return 401.
	for idx, badToken := range []string{
		"hkw_" + strings.TrimPrefix(minted.Plaintext, servicetoken.TokenPrefix),
		"bad_" + strings.TrimPrefix(minted.Plaintext, servicetoken.TokenPrefix),
		servicetoken.TokenPrefix + strings.Repeat("A", 43),
		"not-a-token",
	} {
		code, _ := verify(fmt.Sprintf("nonce_st_bad_%d", idx), map[string]any{
			"token":           badToken,
			"product":         "quizcraft",
			"permission_code": servicetoken.ScopeQuizcraftWorkshopRead,
			"scope":           map[string]string{"kind": "product", "product_code": "quizcraft"},
		})
		if code != http.StatusUnauthorized {
			t.Fatalf("bad token %d status = %d, want 401", idx, code)
		}
	}

	// 6. List with product filter returns matching token with populated last_used_at, and empty for unrelated product.
	items, err := servicetoken.List(ctx, pool, servicetoken.ListFilter{Product: "quizcraft"})
	if err != nil || len(items) != 1 || items[0].LastUsedAt == nil {
		t.Fatalf("List(quizcraft) = %+v, err = %v", items, err)
	}
	empty, err := servicetoken.List(ctx, pool, servicetoken.ListFilter{Product: "library"})
	if err != nil || len(empty) != 0 {
		t.Fatalf("List(library) = %+v, err = %v, want empty", empty, err)
	}

	// 7. Expired token returns 401.
	expired, err := servicetoken.Mint(ctx, pool, servicetoken.MintInput{
		Name:        "expired-token",
		ActorUserID: actorID,
		Scopes:      []string{servicetoken.ScopeQuizcraftWorkshopRead},
		TTLDays:     1,
	})
	if err != nil {
		t.Fatalf("mint expired token: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE platform_service_tokens SET created_at = now() - interval '2 days', expires_at = now() - interval '1 hour' WHERE id = $1::uuid`, expired.Token.ID); err != nil {
		t.Fatalf("backdate expired token: %v", err)
	}
	status, _ = verify("nonce_st_expired", map[string]any{
		"token":           expired.Plaintext,
		"product":         "quizcraft",
		"permission_code": servicetoken.ScopeQuizcraftWorkshopRead,
		"scope":           map[string]string{"kind": "product", "product_code": "quizcraft"},
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d, want 401", status)
	}

	// 8. Revoking token immediately invalidates it (401).
	revoked, err := servicetoken.Revoke(ctx, pool, servicetoken.RevokeInput{
		Name:   "owner-automation",
		Reason: "rotation_test",
	})
	if err != nil || !revoked.Changed || revoked.Token.RevokedAt == nil {
		t.Fatalf("Revoke() = %+v, err = %v", revoked, err)
	}
	status, _ = verify("nonce_st_revoked", map[string]any{
		"token":           minted.Plaintext,
		"product":         "quizcraft",
		"permission_code": servicetoken.ScopeQuizcraftWorkshopRead,
		"scope":           map[string]string{"kind": "product", "product_code": "quizcraft"},
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("revoked token status = %d, want 401", status)
	}

	// 9. Verify audit events recorded product_code, allowed, and denied decisions.
	var allowedCount, deniedCount int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE decision = 'allowed' AND product_code = 'quizcraft'),
		       count(*) FILTER (WHERE decision = 'denied' AND product_code = 'quizcraft')
		FROM platform_service_token_audit_events
		WHERE token_id = $1::uuid
	`, minted.Token.ID).Scan(&allowedCount, &deniedCount); err != nil {
		t.Fatalf("query audit events: %v", err)
	}
	if allowedCount != 3 || deniedCount != 2 {
		t.Fatalf("audit counts allowed=%d denied=%d, want allowed=3 denied=2", allowedCount, deniedCount)
	}

	// 10. Plaintext token must never appear in server logs.
	if strings.Contains(logBuf.String(), minted.Plaintext) || strings.Contains(logBuf.String(), expired.Plaintext) {
		t.Fatal("plaintext token leaked into Platform Core logs")
	}
}
