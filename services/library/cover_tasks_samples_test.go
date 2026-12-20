package library

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCoverTaskRegistrationValidation(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// Non-PDF published materials must be rejected with 422 UNSUPPORTED_MATERIAL_FORMAT
	for _, tc := range []struct {
		name string
		file string
		sha  string
	}{
		{"plain text", "notes.txt", strings.Repeat("1", 64)},
		{"docx", "slides.docx", strings.Repeat("2", 64)},
		{"png image", "diagram.png", strings.Repeat("3", 64)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := env.seedMaterial(tc.file, tc.sha, 512)
			resp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
				"material_id": snap.MaterialID.String(),
			})
			_, code := decodeEnvelope(t, resp)
			if resp.StatusCode != http.StatusUnprocessableEntity || code != "UNSUPPORTED_MATERIAL_FORMAT" {
				t.Fatalf("status=%d code=%s, want 422 UNSUPPORTED_MATERIAL_FORMAT", resp.StatusCode, code)
			}
		})
	}

	// Inactive / missing material -> 404 MATERIAL_NOT_AVAILABLE
	missingResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id": uuid.NewString(),
	})
	_, missingCode := decodeEnvelope(t, missingResp)
	if missingResp.StatusCode != http.StatusNotFound || missingCode != "MATERIAL_NOT_AVAILABLE" {
		t.Fatalf("missing material status=%d code=%s, want 404 MATERIAL_NOT_AVAILABLE", missingResp.StatusCode, missingCode)
	}

	// Invalid material_id, invalid render_version, unknown JSON field -> 400 INVALID_REQUEST
	for _, payload := range []map[string]any{
		{"material_id": "not-a-uuid"},
		{"material_id": uuid.NewString(), "render_version": "../bad"},
		{"material_id": uuid.NewString(), "unexpected_field": true},
	} {
		resp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", payload)
		_, code := decodeEnvelope(t, resp)
		if resp.StatusCode != http.StatusBadRequest || code != "INVALID_REQUEST" {
			t.Fatalf("invalid payload %v: status=%d code=%s, want 400 INVALID_REQUEST", payload, resp.StatusCode, code)
		}
	}

	// Source object integrity failures (digest mismatch, wrong encryption, wrong byte size) -> 503 SOURCE_OBJECT_UNAVAILABLE
	badSnap := env.seedMaterial("tampered.pdf", strings.Repeat("4", 64), 2048)
	env.oss.mu.Lock()
	env.oss.sources[badSnap.ObjectKey+"@"+badSnap.ObjectVersionID] = DownloadObjectState{
		Bytes: 2048, SHA256: strings.Repeat("f", 64), Encryption: "AES256", VersionID: badSnap.ObjectVersionID,
	}
	env.oss.mu.Unlock()
	tamperedResp := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id": badSnap.MaterialID.String(),
	})
	_, tamperedCode := decodeEnvelope(t, tamperedResp)
	if tamperedResp.StatusCode != http.StatusServiceUnavailable || tamperedCode != "SOURCE_OBJECT_UNAVAILABLE" {
		t.Fatalf("tampered source status=%d code=%s, want 503 SOURCE_OBJECT_UNAVAILABLE", tamperedResp.StatusCode, tamperedCode)
	}

	// Idempotent registration keyed by (source_sha256, render_version): 201 then 200 with same task_id
	goodSnap := env.seedMaterial("valid.pdf", strings.Repeat("5", 64), 4096)
	r1 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id": goodSnap.MaterialID.String(),
	})
	d1, _ := decodeEnvelope(t, r1)
	if r1.StatusCode != http.StatusCreated || d1["created"] != true {
		t.Fatalf("first register status=%d data=%v, want 201 created=true", r1.StatusCode, d1)
	}
	r2 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{
		"material_id": goodSnap.MaterialID.String(),
	})
	d2, _ := decodeEnvelope(t, r2)
	if r2.StatusCode != http.StatusOK || d2["created"] != false || d2["task_id"] != d1["task_id"] {
		t.Fatalf("second register status=%d data=%v, want 200 created=false same task_id", r2.StatusCode, d2)
	}
}

func TestCoverTaskSampleContrastAndGrantProxy(t *testing.T) {
	env := newCoverTestEnv(t, nil)

	// 1. Distinct page-1 PDF sample: renders valid static WebP, promotes to covers/rendered/,
	//    serves via existing cover-grant proxy, leaves source digest unchanged, 0 Download Starts.
	distinctPDF := env.seedMaterial("page1-marked.pdf", strings.Repeat("a", 64), 8192)
	// Before cover commit, cover-grant returns 404 (default style)
	preGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+distinctPDF.MaterialID.String()+"/cover-grant")
	_, preCode := decodeEnvelope(t, preGrant)
	if preGrant.StatusCode != http.StatusNotFound || preCode != "COVER_NOT_AVAILABLE" {
		t.Fatalf("pre-commit cover-grant status=%d code=%s, want 404 COVER_NOT_AVAILABLE", preGrant.StatusCode, preCode)
	}

	reg1 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": distinctPDF.MaterialID.String()})
	reg1Data, _ := decodeEnvelope(t, reg1)
	if reg1.StatusCode != http.StatusCreated {
		t.Fatalf("register distinct PDF status=%d, want 201", reg1.StatusCode)
	}
	task1ID := reg1Data["task_id"].(string)

	claim1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim1Data, _ := decodeEnvelope(t, claim1)
	if claim1.StatusCode != http.StatusOK {
		t.Fatalf("claim distinct PDF status=%d, want 200", claim1.StatusCode)
	}
	// Verify bounded exact-version source GET grant and single staging PUT grant
	srcGrant := claim1Data["source_grant"].(map[string]any)
	srcURL, err := url.Parse(srcGrant["location"].(string))
	if err != nil || srcGrant["method"] != http.MethodGet || srcURL.Path != "/"+distinctPDF.ObjectKey || srcURL.Query().Get("versionId") != distinctPDF.ObjectVersionID {
		t.Fatalf("unexpected source grant: %+v", srcGrant)
	}
	stgGrant := claim1Data["staging_upload"].(map[string]any)
	stgKey := stgGrant["object_key"].(string)
	if stgGrant["method"] != http.MethodPut || !strings.HasPrefix(stgKey, coverStagingPrefix) || strings.Contains(stgKey, "covers/") || strings.Contains(stgKey, "releases/") {
		t.Fatalf("unexpected staging upload grant: %+v", stgGrant)
	}

	page1WebP := buildTestVP8LWebP(640, 900)
	coverSHA := sha256HexBytes(page1WebP)
	env.oss.stageBytes(stgKey, "stg-v1", page1WebP)
	commit1 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task1ID+"/commit", "node-a", map[string]any{
		"node_id":                   "node-a",
		"attempt":                   1,
		"lease_token":               claim1Data["lease_token"].(string),
		"route_generation":          1,
		"outcome":                   "rendered",
		"source_sha256":             distinctPDF.SHA256,
		"staging_object_key":        stgKey,
		"staging_object_version_id": "stg-v1",
		"cover_sha256":              coverSHA,
	})
	commit1Data, _ := decodeEnvelope(t, commit1)
	if commit1.StatusCode != http.StatusOK || commit1Data["status"] != coverTaskStatusCompleted || commit1Data["cover_sha256"] != coverSHA {
		t.Fatalf("commit distinct PDF status=%d data=%+v", commit1.StatusCode, commit1Data)
	}

	// Cover grant now resolves via existing sha256 mapping to immutable covers/rendered/... object
	postGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+distinctPDF.MaterialID.String()+"/cover-grant")
	postGrantData, _ := decodeEnvelope(t, postGrant)
	if postGrant.StatusCode != http.StatusOK || postGrantData["method"] != http.MethodGet {
		t.Fatalf("post-commit cover-grant status=%d data=%+v", postGrant.StatusCode, postGrantData)
	}
	wantFormalKey := buildFormalCoverObjectKey(defaultCoverRenderVersion, distinctPDF.SHA256, coverSHA)
	parsedGrant, err := url.Parse(postGrantData["location"].(string))
	if err != nil || parsedGrant.Host != publicOSSHost || parsedGrant.Path != "/"+wantFormalKey {
		t.Fatalf("unexpected cover-grant URL %q, want path /%s", postGrantData["location"], wantFormalKey)
	}
	// Original material snapshot digest & object remain completely untouched
	afterSnap, ok, _ := env.store.LookupActiveMaterial(t.Context(), distinctPDF.MaterialID)
	if !ok || afterSnap.SHA256 != distinctPDF.SHA256 || afterSnap.ObjectKey != distinctPDF.ObjectKey || afterSnap.ObjectVersionID != distinctPDF.ObjectVersionID {
		t.Fatalf("original material snapshot mutated: %+v", afterSnap)
	}

	// 2. Blank page-1 (page 2 has text) PDF -> skipped(blank_first_page), NO formal cover, cover-grant stays 404
	blankPDF := env.seedMaterial("blank-p1-text-p2.pdf", strings.Repeat("b", 64), 4096)
	reg2 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": blankPDF.MaterialID.String()})
	reg2Data, _ := decodeEnvelope(t, reg2)
	task2ID := reg2Data["task_id"].(string)
	claim2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim2Data, _ := decodeEnvelope(t, claim2)
	commit2 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task2ID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      claim2Data["lease_token"].(string),
		"route_generation": 1,
		"outcome":          "skipped",
		"source_sha256":    blankPDF.SHA256,
		"reason":           "blank_first_page",
	})
	commit2Data, _ := decodeEnvelope(t, commit2)
	if commit2.StatusCode != http.StatusOK || commit2Data["status"] != coverTaskStatusSkipped || commit2Data["outcome_reason"] != "blank_first_page" {
		t.Fatalf("blank page-1 commit status=%d data=%+v", commit2.StatusCode, commit2Data)
	}
	blankGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+blankPDF.MaterialID.String()+"/cover-grant")
	if blankGrant.StatusCode != http.StatusNotFound {
		t.Fatalf("blank page-1 cover-grant status=%d, want 404", blankGrant.StatusCode)
	}
	_ = blankGrant.Body.Close()

	// 3. Corrupted PDF -> quarantined(corrupted_pdf), NO formal cover, cover-grant stays 404
	corruptPDF := env.seedMaterial("corrupted.pdf", strings.Repeat("c", 64), 2048)
	reg3 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": corruptPDF.MaterialID.String()})
	reg3Data, _ := decodeEnvelope(t, reg3)
	task3ID := reg3Data["task_id"].(string)
	claim3 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task3ID+"/claim", "node-a", map[string]any{"node_id": "node-a"})
	claim3Data, _ := decodeEnvelope(t, claim3)
	commit3 := env.workerReq(http.MethodPost, "/api/v1/internal/cover-tasks/"+task3ID+"/commit", "node-a", map[string]any{
		"node_id":          "node-a",
		"attempt":          1,
		"lease_token":      claim3Data["lease_token"].(string),
		"route_generation": 1,
		"outcome":          "failed",
		"source_sha256":    corruptPDF.SHA256,
		"reason":           "corrupted_pdf",
	})
	commit3Data, _ := decodeEnvelope(t, commit3)
	if commit3.StatusCode != http.StatusOK || commit3Data["status"] != coverTaskStatusQuarantined || commit3Data["outcome_reason"] != "corrupted_pdf" {
		t.Fatalf("corrupted PDF commit status=%d data=%+v", commit3.StatusCode, commit3Data)
	}
	corruptGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+corruptPDF.MaterialID.String()+"/cover-grant")
	if corruptGrant.StatusCode != http.StatusNotFound {
		t.Fatalf("corrupted PDF cover-grant status=%d, want 404", corruptGrant.StatusCode)
	}
	_ = corruptGrant.Body.Close()

	// 4. Plain-text sample -> rejected at registration (422), cover-grant stays 404
	txtSample := env.seedMaterial("readme.txt", strings.Repeat("d", 64), 256)
	reg4 := env.consoleReq(http.MethodPost, "/api/v1/cover-tasks", "library.manage", map[string]any{"material_id": txtSample.MaterialID.String()})
	if reg4.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("plain text register status=%d, want 422", reg4.StatusCode)
	}
	_ = reg4.Body.Close()
	txtGrant := env.portalReq(http.MethodGet, "/api/v1/public-materials/"+txtSample.MaterialID.String()+"/cover-grant")
	if txtGrant.StatusCode != http.StatusNotFound {
		t.Fatalf("plain text cover-grant status=%d, want 404", txtGrant.StatusCode)
	}
	_ = txtGrant.Body.Close()

	// Only the single valid page-1 PDF promoted one immutable formal cover object.
	env.oss.mu.Lock()
	formalCount := env.oss.formalPuts
	env.oss.mu.Unlock()
	if formalCount != 1 {
		t.Fatalf("formal cover puts = %d, want 1", formalCount)
	}
}
