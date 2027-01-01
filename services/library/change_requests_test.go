package library

import (
	"testing"
	"time"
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
