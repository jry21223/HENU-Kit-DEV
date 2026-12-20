package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

type memoryNonceRedis struct {
	redis.UniversalClient
	mu   sync.Mutex
	seen map[string]struct{}
}

func newMemoryNonceRedis() *memoryNonceRedis {
	return &memoryNonceRedis{seen: map[string]struct{}{}}
}

func (m *memoryNonceRedis) SetNX(_ context.Context, key string, _ any, _ time.Duration) *redis.BoolCmd {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.seen[key]; exists {
		return redis.NewBoolResult(false, nil)
	}
	m.seen[key] = struct{}{}
	return redis.NewBoolResult(true, nil)
}

type fakeReleaseFacts struct {
	active *ReleaseActivationFact
	byID   map[string]*ReleaseActivationFact
}

func (f fakeReleaseFacts) ActiveReleaseFact(context.Context) (*ReleaseActivationFact, error) {
	return f.active, nil
}

func (f fakeReleaseFacts) ReleaseFact(_ context.Context, releaseID string) (*ReleaseActivationFact, error) {
	if f.byID == nil {
		return nil, nil
	}
	return f.byID[releaseID], nil
}

func signedConsoleRequest(t *testing.T, server *httptest.Server, now time.Time, method, path, secret, permission, scopeKind, productCode, actorID string, auth bool) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Actor-User-Id", actorID)
	req.Header.Set("X-Permission-Code", permission)
	req.Header.Set("X-Scope-Kind", scopeKind)
	req.Header.Set("X-Product-Code", productCode)
	if auth {
		req.SetBasicAuth("console-gateway", secret)
		req.Header.Set("X-Service-Id", "console-gateway")
		req.Header.Set("X-Key-Id", "test")
		ts := strconv.FormatInt(now.Unix(), 10)
		nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Nonce", nonce)
		digest := sha256.Sum256(nil)
		canonical := strings.Join([]string{method, path, ts, nonce, hex.EncodeToString(digest[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestConsoleReleaseEvidenceAuthScopeAndReadOnlyBoundary(t *testing.T) {
	const secret = "library-release-evidence-secret-at-least-32-bytes"
	const actorID = "11111111-1111-4111-8111-111111111111"
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	handler, err := New(Config{
		Database:             &pgxpool.Pool{},
		Redis:                newMemoryNonceRedis(),
		ClientID:             "console-gateway",
		Keys:                 map[string]string{"test": secret},
		DownloadClientID:     "portal-gateway",
		DownloadKeys:         map[string]string{"test": "independent-download-secret-at-least-32-bytes"},
		DownloadStore:        unusedReadinessStore{},
		Now:                  func() time.Time { return now },
		AppVersion:           "app-2026-12-20",
		MaterialsToolVersion: "runtime-2026-12-20",
		ReleaseEvidenceFacts: fakeReleaseFacts{
			active: &ReleaseActivationFact{
				ReleaseID:      strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
				State:          "active",
				ReceiptSHA256:  strings.Repeat("c", 64),
				ActivatedAt:    now.Add(-10 * time.Minute),
				DownloadStarts: 5,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()

	// Missing projection degrades cleanly with separated versions and non_blocking=true.
	resp := signedConsoleRequest(t, server, now, http.MethodGet, "/api/v1/console/release-evidence", secret, "library.read", "product", "library", actorID, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var env struct {
		Data MaterialsReleaseEvidenceSnapshot `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	if !env.Data.ReadOnly || !env.Data.NonBlocking || env.Data.ProjectionStatus != "missing" {
		t.Fatalf("unexpected snapshot: %+v", env.Data)
	}
	if env.Data.Versions.AppVersion != "app-2026-12-20" || env.Data.Versions.MaterialsToolVersion != "runtime-2026-12-20" || env.Data.Versions.ActiveMaterialsReleaseID == "" {
		t.Fatalf("versions not separated: %+v", env.Data.Versions)
	}

	// Auth, permission, scope, and read-only enforcement.
	cases := []struct {
		name, method, path, perm, scope, product, actor string
		auth                                            bool
		want                                            int
	}{
		{"unauthenticated", http.MethodGet, "/api/v1/console/release-evidence", "library.read", "product", "library", actorID, false, 401},
		{"wrong permission", http.MethodGet, "/api/v1/console/release-evidence", "library.manage", "product", "library", actorID, true, 403},
		{"foreign product scope", http.MethodGet, "/api/v1/console/release-evidence", "library.read", "product", "notice", actorID, true, 403},
		{"platform scope rejected", http.MethodGet, "/api/v1/console/release-evidence", "library.read", "platform", "", actorID, true, 403},
		{"invalid actor", http.MethodGet, "/api/v1/console/release-evidence", "library.read", "product", "library", "not-a-uuid", true, 401},
		{"write method rejected", http.MethodPost, "/api/v1/console/release-evidence", "library.read", "product", "library", actorID, true, 405},
		{"invalid delivery id", http.MethodGet, "/api/v1/console/release-evidence/bad_id!", "library.read", "product", "library", actorID, true, 400},
		{"unknown delivery 404", http.MethodGet, "/api/v1/console/release-evidence/del-404", "library.read", "product", "library", actorID, true, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := signedConsoleRequest(t, server, now, tc.method, tc.path, secret, tc.perm, tc.scope, tc.product, tc.actor, tc.auth)
			if r.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", r.StatusCode, tc.want)
			}
		})
	}
}

func TestConsoleReleaseEvidenceProjectionDegradationAndReconciliation(t *testing.T) {
	const secret = "library-release-evidence-secret-at-least-32-bytes"
	const actorID = "22222222-2222-4222-8222-222222222222"
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	relID := strings.Repeat("1", 40) + "-" + strings.Repeat("2", 16)
	recSHA := strings.Repeat("3", 64)

	t.Run("reconciles download readback for complete release without overriding unknown_commit", func(t *testing.T) {
		dir := t.TempDir()
		projPath := filepath.Join(dir, "projection.json")
		proj := ReleaseEvidenceProjection{
			Version:     1,
			ProjectedAt: now.Add(-1 * time.Minute),
			Versions: MaterialsReleaseEvidenceVersions{
				AppVersion:               "app-v1",
				MaterialsToolVersion:     "tool-v2",
				ActiveMaterialsReleaseID: relID,
			},
			Deliveries: []MaterialsReleaseDeliveryEvidence{
				{
					DeliveryID:                   "del-complete-needs-db-readback",
					CorrelationKind:              "webhook_delivery",
					Repository:                   "jry21223/HENU-Final-Review",
					Ref:                          "refs/heads/main",
					SourceSHA:                    strings.Repeat("1", 40),
					ReleaseID:                    relID,
					ReceiptSHA256:                recSHA,
					State:                        "missing_receipt",
					RecommendedAction:            "inspect",
					Guidance:                     "missing readback",
					RunbookRef:                   "docs/operations/henukit-materials-oss-release.md#failure-evidence",
					WebhookSucceededNotPublished: true,
					Stages: MaterialsReleaseStages{
						Accepted:         MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Prepared:         MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Sealed:           MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						OSSCommit:        MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Activation:       MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						DownloadReadback: MaterialsReleaseStageEvidence{Status: "missing", Summary: "missing"},
					},
				},
				{
					DeliveryID:        "del-unknown-stays-unknown",
					CorrelationKind:   "webhook_delivery",
					Repository:        "jry21223/HENU-Final-Review",
					Ref:               "refs/heads/main",
					SourceSHA:         strings.Repeat("1", 40),
					ReleaseID:         relID,
					ReceiptSHA256:     recSHA,
					State:             "unknown_commit",
					RecommendedAction: "inspect",
					Guidance:          "check journal",
					RunbookRef:        "docs/operations/henukit-materials-oss-release.md#failure-evidence",
					Stages: MaterialsReleaseStages{
						Accepted:         MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Prepared:         MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Sealed:           MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						OSSCommit:        MaterialsReleaseStageEvidence{Status: "confirmed", Summary: "ok"},
						Activation:       MaterialsReleaseStageEvidence{Status: "unknown", Summary: "unknown"},
						DownloadReadback: MaterialsReleaseStageEvidence{Status: "missing", Summary: "missing"},
					},
				},
			},
		}
		raw, _ := json.Marshal(proj)
		if err := os.WriteFile(projPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		handler, err := New(Config{
			Database:                  &pgxpool.Pool{},
			Redis:                     newMemoryNonceRedis(),
			ClientID:                  "console-gateway",
			Keys:                      map[string]string{"test": secret},
			DownloadClientID:          "portal-gateway",
			DownloadKeys:              map[string]string{"test": "independent-download-secret-at-least-32-bytes"},
			DownloadStore:             unusedReadinessStore{},
			Now:                       func() time.Time { return now },
			ReleaseEvidenceProjection: projPath,
			ReleaseEvidenceFacts: fakeReleaseFacts{
				active: &ReleaseActivationFact{ReleaseID: relID, State: "active", ReceiptSHA256: recSHA, ActivatedAt: now.Add(-2 * time.Minute), DownloadStarts: 4},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(handler)
		defer server.Close()

		resp := signedConsoleRequest(t, server, now, http.MethodGet, "/api/v1/console/release-evidence/del-complete-needs-db-readback", secret, "library.read", "product", "library", actorID, true)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("detail status = %d, want 200", resp.StatusCode)
		}
		var detail struct {
			Data MaterialsReleaseEvidenceDetail `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
			t.Fatal(err)
		}
		if detail.Data.Delivery.State != "verified" || detail.Data.Delivery.Stages.DownloadReadback.Status != "confirmed" {
			t.Fatalf("expected DB readback reconciliation to verify complete delivery: %+v", detail.Data.Delivery)
		}

		resp2 := signedConsoleRequest(t, server, now, http.MethodGet, "/api/v1/console/release-evidence/del-unknown-stays-unknown", secret, "library.read", "product", "library", actorID, true)
		var detail2 struct {
			Data MaterialsReleaseEvidenceDetail `json:"data"`
		}
		if err := json.NewDecoder(resp2.Body).Decode(&detail2); err != nil {
			t.Fatal(err)
		}
		if detail2.Data.Delivery.State != "unknown_commit" {
			t.Fatalf("unknown_commit must never be overridden: %+v", detail2.Data.Delivery)
		}
	})

	t.Run("stale, corrupt, and symlink projections degrade honestly", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			setup    func(dir string) string
			wantStat string
		}{
			{
				name: "stale projection",
				setup: func(dir string) string {
					p := filepath.Join(dir, "stale.json")
					raw, _ := json.Marshal(ReleaseEvidenceProjection{Version: 1, ProjectedAt: now.Add(-2 * time.Hour), Versions: MaterialsReleaseEvidenceVersions{AppVersion: "a", MaterialsToolVersion: "t"}})
					_ = os.WriteFile(p, raw, 0o644)
					return p
				},
				wantStat: "stale",
			},
			{
				name: "corrupt json",
				setup: func(dir string) string {
					p := filepath.Join(dir, "bad.json")
					_ = os.WriteFile(p, []byte("{bad"), 0o644)
					return p
				},
				wantStat: "unreadable",
			},
			{
				name: "symlink rejected",
				setup: func(dir string) string {
					realPath := filepath.Join(dir, "real.json")
					raw, _ := json.Marshal(ReleaseEvidenceProjection{Version: 1, ProjectedAt: now, Versions: MaterialsReleaseEvidenceVersions{AppVersion: "a", MaterialsToolVersion: "t"}})
					_ = os.WriteFile(realPath, raw, 0o644)
					link := filepath.Join(dir, "link.json")
					_ = os.Symlink(realPath, link)
					return link
				},
				wantStat: "unreadable",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				p := tc.setup(t.TempDir())
				handler, err := New(Config{
					Database:                  &pgxpool.Pool{},
					Redis:                     newMemoryNonceRedis(),
					ClientID:                  "console-gateway",
					Keys:                      map[string]string{"test": secret},
					DownloadClientID:          "portal-gateway",
					DownloadKeys:              map[string]string{"test": "independent-download-secret-at-least-32-bytes"},
					DownloadStore:             unusedReadinessStore{},
					Now:                       func() time.Time { return now },
					ReleaseEvidenceProjection: p,
				})
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(handler)
				defer server.Close()
				resp := signedConsoleRequest(t, server, now, http.MethodGet, "/api/v1/console/release-evidence", secret, "library.read", "product", "library", actorID, true)
				var env struct {
					Data MaterialsReleaseEvidenceSnapshot `json:"data"`
				}
				if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
					t.Fatal(err)
				}
				if env.Data.ProjectionStatus != tc.wantStat {
					t.Fatalf("projection_status = %q, want %q", env.Data.ProjectionStatus, tc.wantStat)
				}
			})
		}
	})
}
