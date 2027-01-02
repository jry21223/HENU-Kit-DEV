package library

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMaterialChangeRequestInputRejectsDuplicateAndUnsafeItems(t *testing.T) {
	item := materialChangeRequestItemInput{MaterialID: "11111111-1111-4111-8111-111111111111", ExpectedSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ExpectedRevision: "v1"}
	base := materialChangeRequestInput{Operation: "withdraw", ExpectedReleaseID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb", ExpectedReleaseSHA: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Materials: []materialChangeRequestItemInput{item, item}}
	if err := validateMaterialChangeRequestInput(base); err == nil {
		t.Fatal("duplicate material IDs unexpectedly accepted")
	}
	base.Materials = []materialChangeRequestItemInput{{MaterialID: item.MaterialID, ExpectedSHA256: item.ExpectedSHA256, ExpectedRevision: ""}}
	if err := validateMaterialChangeRequestInput(base); err == nil {
		t.Fatal("empty revision unexpectedly accepted")
	}
}

func TestMaterialChangeConfirmationTokenBindsActorBodyAndExpiry(t *testing.T) {
	now := time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	h := &service{now: func() time.Time { return now }, keys: map[string]string{"active": "material-change-secret-at-least-32-bytes-long"}}
	token, expires, err := h.issueMaterialChangeToken("11111111-1111-4111-8111-111111111111", []byte(`{"operation":"withdraw"}`), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb")
	if err != nil || expires.IsZero() {
		t.Fatalf("issue token = %q %v %v", token, expires, err)
	}
	if err := h.verifyMaterialChangeToken(token, "11111111-1111-4111-8111-111111111111", []byte(`{"operation":"withdraw"}`), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"); err != nil {
		t.Fatalf("verify token = %v", err)
	}
	if err := h.verifyMaterialChangeToken(token, "22222222-2222-4222-8222-222222222222", []byte(`{"operation":"withdraw"}`), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"); err == nil || err.code != "INVALID_CONFIRMATION_TOKEN" {
		t.Fatalf("actor-bound token error = %v", err)
	}
	if err := h.verifyMaterialChangeToken(token, "11111111-1111-4111-8111-111111111111", []byte(`{"operation":"other"}`), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"); err == nil || err.code != "CONFIRMATION_CONFLICT" {
		t.Fatalf("body-bound token error = %v", err)
	}
	now = now.Add(materialChangeConfirmationTTL + time.Second)
	if err := h.verifyMaterialChangeToken(token, "11111111-1111-4111-8111-111111111111", []byte(`{"operation":"withdraw"}`), "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"); err == nil || err.code != "CONFIRMATION_EXPIRED" {
		t.Fatalf("expired token error = %v", err)
	}
}

func TestMaterialChangeRequestsRemainDisabledWithoutExplicitReadiness(t *testing.T) {
	h := &service{managementReady: true, changeRequestReady: false}
	if h.changeRequestsReady() {
		t.Fatal("change request queue unexpectedly ready without explicit enablement")
	}
	if !h.managementReady {
		t.Fatal("management readiness changed unexpectedly")
	}
}

func TestMaterialChangeUnknownStatusOmitsUnsetFields(t *testing.T) {
	raw, err := json.Marshal(materialChangeRequestResponse{Status: "unknown", Items: []materialChangeRequestItemState{}})
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if _, ok := value["request_id"]; ok {
		t.Fatalf("unknown status leaked request_id: %s", raw)
	}
	if _, ok := value["operation"]; ok {
		t.Fatalf("unknown status leaked operation: %s", raw)
	}
	if value["status"] != "unknown" {
		t.Fatalf("status = %v", value["status"])
	}
}

func TestMaterialChangeItemsMatchRejectsMissingRequestedRow(t *testing.T) {
	materialID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	current := []materialChangeSnapshot{{MaterialID: materialID, Status: "published", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Revision: "v1"}}
	expected := []materialChangeRequestItemInput{
		{MaterialID: materialID.String(), ExpectedSHA256: current[0].SHA256, ExpectedRevision: "v1"},
		{MaterialID: "22222222-2222-4222-8222-222222222222", ExpectedSHA256: current[0].SHA256, ExpectedRevision: "v1"},
	}
	if materialChangeItemsMatch(current, expected) {
		t.Fatal("missing requested material unexpectedly matched")
	}
}

func TestMaterialChangeClaimContractGuardsExpiryAndAlignsChildren(t *testing.T) {
	raw, err := os.ReadFile("db/migrations/000015_material_change_requests.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, fragment := range []string{
		"status = 'pending'",
		"expires_at > now()",
		"pg_advisory_xact_lock(484821409, 334)",
		"state = 'active'",
		"receipt_sha256 = claimed.expected_release_sha256",
		"snapshot.object_version_id <> item.expected_revision",
		"SET outcome = 'confirmed'",
		"SET outcome = 'conflict'",
		"material_change_request_claim",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("claim contract missing %q", fragment)
		}
	}
}
