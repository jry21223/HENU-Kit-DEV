package library

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestConsoleAuditCursorIsSignedAndReleaseBound(t *testing.T) {
	keys := map[string]string{"active": strings.Repeat("a", 32)}
	cursor := consoleAuditCursor{
		Version:    consoleAuditCursorVersion,
		ReleaseID:  strings.Repeat("1", 40) + "-" + strings.Repeat("2", 16),
		OccurredAt: time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC),
		EventID:    "11111111-1111-4111-8111-111111111111",
	}
	encoded, err := encodeConsoleAuditCursor(cursor, keys)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeConsoleAuditCursor(encoded, keys)
	if err != nil || decoded.ReleaseID != cursor.ReleaseID || decoded.EventID != cursor.EventID || !decoded.OccurredAt.Equal(cursor.OccurredAt) {
		t.Fatalf("decoded cursor = %+v, err=%v", decoded, err)
	}
	if _, err := decodeConsoleAuditCursor(encoded+"x", keys); err == nil {
		t.Fatal("tampered cursor accepted")
	}
	if _, err := decodeConsoleAuditCursor(encoded, map[string]string{"other": strings.Repeat("b", 32)}); err == nil {
		t.Fatal("cursor signed with another key accepted")
	}
}

func TestConsoleAuditCursorRejectsUnsignedConfiguration(t *testing.T) {
	_, err := encodeConsoleAuditCursor(consoleAuditCursor{
		Version:    consoleAuditCursorVersion,
		ReleaseID:  strings.Repeat("1", 40) + "-" + strings.Repeat("2", 16),
		OccurredAt: time.Now().UTC(),
		EventID:    "11111111-1111-4111-8111-111111111111",
	}, nil)
	if err == nil {
		t.Fatal("cursor encoded without a signing key")
	}
}

func TestReconcileDeliveryWithActiveFactKeepsAuditSnapshotBound(t *testing.T) {
	now := time.Date(2027, 1, 1, 6, 0, 0, 0, time.UTC)
	activeID := strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16)
	otherID := strings.Repeat("c", 40) + "-" + strings.Repeat("d", 16)
	fact := &ReleaseActivationFact{ReleaseID: activeID, ReceiptSHA256: strings.Repeat("e", 64), ActivatedAt: now, DownloadStarts: 2}
	newDelivery := func(releaseID string) MaterialsReleaseDeliveryEvidence {
		return MaterialsReleaseDeliveryEvidence{
			ReleaseID: releaseID, ReceiptSHA256: fact.ReceiptSHA256, State: "missing_receipt",
			Stages: MaterialsReleaseStages{
				Accepted:         MaterialsReleaseStageEvidence{Status: "confirmed"},
				Prepared:         MaterialsReleaseStageEvidence{Status: "confirmed"},
				Sealed:           MaterialsReleaseStageEvidence{Status: "confirmed"},
				OSSCommit:        MaterialsReleaseStageEvidence{Status: "confirmed"},
				Activation:       MaterialsReleaseStageEvidence{Status: "confirmed"},
				DownloadReadback: MaterialsReleaseStageEvidence{Status: "missing"},
			},
		}
	}
	matching := newDelivery(activeID)
	reconcileDeliveryWithActiveFact(&matching, fact)
	if matching.State != "verified" || matching.Stages.DownloadReadback.Status != "confirmed" {
		t.Fatalf("matching delivery was not reconciled: %+v", matching)
	}
	unrelated := newDelivery(otherID)
	reconcileDeliveryWithActiveFact(&unrelated, fact)
	if unrelated.State != "missing_receipt" || unrelated.Stages.DownloadReadback.Status != "missing" {
		t.Fatalf("unrelated delivery was reconciled: %+v", unrelated)
	}
}

func TestConsoleAuditFailsClosedWhenDatabaseIsUnavailable(t *testing.T) {
	const secret = "library-audit-test-secret-at-least-32-bytes"
	const actorID = "11111111-1111-4111-8111-111111111111"
	handler, err := New(Config{
		Database: &pgxpool.Pool{}, Redis: newMemoryNonceRedis(), ClientID: "console-gateway",
		Keys: map[string]string{"test": secret}, DownloadClientID: "portal-gateway",
		DownloadKeys: map[string]string{"test": "independent-download-secret-at-least-32-bytes"}, DownloadStore: unusedReadinessStore{},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	resp := signedConsoleRequest(t, server, time.Now(), http.MethodGet, "/api/v1/console/audit", secret, "library.read", "product", "library", actorID, true)
	if resp.StatusCode != http.StatusServiceUnavailable || strings.Contains(readResponseBody(t, resp), "object_key") {
		t.Fatalf("unavailable audit response = %d", resp.StatusCode)
	}
	for _, tc := range []struct {
		name, permission string
		auth             bool
		want             int
	}{
		{name: "wrong permission", permission: "library.manage", auth: true, want: http.StatusForbidden},
		{name: "unsigned", permission: "library.read", auth: false, want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := signedConsoleRequest(t, server, time.Now(), http.MethodGet, "/api/v1/console/audit", secret, tc.permission, "product", "library", actorID, tc.auth)
			if result.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", result.StatusCode, tc.want)
			}
		})
	}
}

func readResponseBody(t *testing.T, response *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
