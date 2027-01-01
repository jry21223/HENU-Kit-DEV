package library

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"henukit.dev/library/internal/contract"
)

const (
	testActiveReleaseID   = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb"
	testRetainedReleaseID = "cccccccccccccccccccccccccccccccccccccccc-dddddddddddddddd"
	testReceiptSHA        = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func validReleaseChangeInput() releaseChangeRequestInput {
	return releaseChangeRequestInput{
		Operation:                     "replacement",
		ExpectedActiveReleaseID:       testActiveReleaseID,
		ExpectedActiveReceiptSHA256:   testReceiptSHA,
		ExpectedRetainedReleaseID:     testRetainedReleaseID,
		ExpectedRetainedReceiptSHA256: testReceiptSHA,
	}
}

func TestReleaseChangeRequestInputRequiresDistinctExactReceiptBoundIdentities(t *testing.T) {
	input := validReleaseChangeInput()
	if err := validateReleaseChangeRequestInput(input); err != nil {
		t.Fatalf("valid release change input rejected: %v", err)
	}
	for _, operation := range []string{"replacement", "restore"} {
		input.Operation = operation
		if err := validateReleaseChangeRequestInput(input); err != nil {
			t.Fatalf("%s input rejected: %v", operation, err)
		}
	}

	input.ExpectedRetainedReceiptSHA256 = strings.ToUpper(testReceiptSHA)
	if err := validateReleaseChangeRequestInput(input); err == nil {
		t.Fatal("uppercase receipt unexpectedly accepted despite the database lower-case contract")
	}
	input = validReleaseChangeInput()
	input.ExpectedRetainedReleaseID = input.ExpectedActiveReleaseID
	if err := validateReleaseChangeRequestInput(input); err == nil {
		t.Fatal("same active and retained release unexpectedly accepted")
	}
}

func TestReleaseChangeConfirmationTokenBindsRetainedIdentityInCanonicalBody(t *testing.T) {
	now := time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	h := &service{now: func() time.Time { return now }, keys: map[string]string{"active": "release-change-secret-at-least-32-bytes-long"}}
	input := validReleaseChangeInput()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := h.issueMaterialChangeToken("11111111-1111-4111-8111-111111111111", body, input.ExpectedActiveReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	if tokenErr := h.verifyMaterialChangeToken(token, "11111111-1111-4111-8111-111111111111", body, input.ExpectedActiveReleaseID); tokenErr != nil {
		t.Fatalf("token did not verify: %v", tokenErr)
	}
	input.ExpectedRetainedReleaseID = testActiveReleaseID
	changedBody, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if tokenErr := h.verifyMaterialChangeToken(token, "11111111-1111-4111-8111-111111111111", changedBody, input.ExpectedActiveReleaseID); tokenErr == nil || tokenErr.code != "CONFIRMATION_CONFLICT" {
		t.Fatalf("retained identity change was not rejected: %v", tokenErr)
	}
}

func TestReleaseChangeMigrationHasIndependentClaimCompleteLockContract(t *testing.T) {
	raw, err := os.ReadFile("db/migrations/000016_release_change_requests.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, fragment := range []string{
		"CREATE TABLE IF NOT EXISTS library_release_change_requests",
		"expected_active_release_id",
		"expected_active_receipt_sha256",
		"expected_retained_release_id",
		"expected_retained_receipt_sha256",
		"library_release_change_requests_status_check",
		"'needs_reconcile', 'unknown'",
		"status = 'pending'",
		"expires_at > now()",
		"pg_advisory_xact_lock(484821409, 334)",
		"state = 'active'",
		"receipt_sha256 = claimed.expected_active_receipt_sha256",
		"receipt_sha256 = claimed.expected_retained_receipt_sha256",
		"CREATE OR REPLACE FUNCTION library_claim_next_release_change_request",
		"ORDER BY created_at ASC, id ASC",
		"CREATE OR REPLACE FUNCTION library_complete_release_change_request",
		"p_result NOT IN ('succeeded', 'failed', 'conflict', 'needs_reconcile')",
		"completed.status <> 'claimed'",
		"release_change_request_complete",
		"ELSE 'needs_reconcile'",
		"never activates",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("release claim contract missing %q", fragment)
		}
	}
	if strings.Contains(sql, "library_material_change_requests") || strings.Contains(sql, "library_material_change_request_items") {
		t.Fatal("release migration references material withdrawal tables")
	}
}

func TestReleaseChangeNeedsReconcileIsAnExplicitRequestStatus(t *testing.T) {
	response := releaseChangeRequestResponse{Status: "needs_reconcile", CompletionResult: "needs_reconcile"}
	raw, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if value["status"] != "needs_reconcile" || value["completion_result"] != "needs_reconcile" {
		t.Fatalf("needs_reconcile response = %s", raw)
	}
}

func TestReleaseChangeRoutesUseGeneratedContract(t *testing.T) {
	if contract.ReleaseChangeDryRunRoute != "/api/v1/console/release-change-requests/dry-run" || contract.ReleaseChangeConfirmRoute != "/api/v1/console/release-change-requests" || contract.ReleaseChangeStatusRoute != "/api/v1/console/release-change-requests/{request_id}" {
		t.Fatalf("generated release routes are out of sync: %q %q %q", contract.ReleaseChangeDryRunRoute, contract.ReleaseChangeConfirmRoute, contract.ReleaseChangeStatusRoute)
	}
}

func TestReleaseChangeConfirmSchemaIsFlatWithAllRequiredFields(t *testing.T) {
	raw, err := os.ReadFile("../../packages/api-contracts/openapi/library.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec := string(raw)
	start := strings.Index(spec, "    ReleaseChangeConfirmRequest:\n")
	if start < 0 {
		t.Fatal("ReleaseChangeConfirmRequest schema block not found")
	}
	end := strings.Index(spec[start:], "    ReleaseChangeDryRun:\n")
	if end < 0 {
		t.Fatal("ReleaseChangeDryRun schema boundary not found")
	}
	block := spec[start : start+end]
	if strings.Contains(block, "allOf:") || !strings.Contains(block, "      type: object\n") || !strings.Contains(block, "      additionalProperties: false\n") {
		t.Fatalf("confirmation schema is not a flat closed object:\n%s", block)
	}
	for _, field := range []string{"operation", "expected_active_release_id", "expected_active_receipt_sha256", "expected_retained_release_id", "expected_retained_receipt_sha256", "confirmation_token"} {
		if !strings.Contains(block, field) {
			t.Fatalf("confirmation schema missing %q:\n%s", field, block)
		}
	}
}

func TestReleaseChangeUnknownStatusOmitsUnsetFields(t *testing.T) {
	raw, err := json.Marshal(releaseChangeRequestResponse{Status: "unknown"})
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
	if value["status"] != "unknown" {
		t.Fatalf("status = %v", value["status"])
	}
}
