package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"henukit.dev/portal-gateway/internal/practice"
)

func TestPracticeReviewQuestionsAuthenticatesAndForwardsSignedRead(t *testing.T) {
	platform := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		t.Fatalf("unexpected Platform Core RBAC call to %s", request.URL.Path)
	}))
	defer platform.Close()

	const bankID = "10ca9b18-c303-4b7a-ab14-1241e41b665a"
	core := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != practice.GetPortalReviewQuestionsPath {
			t.Fatalf("path = %q, want %q", request.URL.Path, practice.GetPortalReviewQuestionsPath)
		}
		q := request.URL.Query()
		if q.Get("source") != "wrong" || q.Get("bank_id") != bankID || q.Get("limit") != "20" || q.Get("offset") != "0" {
			t.Fatalf("unexpected query: %s", request.URL.RawQuery)
		}
		assertActorBoundStatsSignature(t, request, personalStatsUserID, "catalog-secret-with-enough-entropy")
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"request_id":"req_review_ok",
			"data":{
				"source":"wrong",
				"bank_id":"10ca9b18-c303-4b7a-ab14-1241e41b665a",
				"total":1,
				"limit":20,
				"offset":0,
				"has_more":false,
				"next_offset":null,
				"banks":[{"bank_id":"10ca9b18-c303-4b7a-ab14-1241e41b665a","bank_name":"数字逻辑","count":1}],
				"items":[{
					"bank_id":"10ca9b18-c303-4b7a-ab14-1241e41b665a",
					"bank_name":"数字逻辑",
					"question_id":"55555555-5555-4555-8555-555555555555",
					"question_version_id":"66666666-6666-4666-8666-666666666666",
					"type":"single",
					"chapter_id":"ch-1",
					"chapter":"逻辑代数基础",
					"content":"化简 $\\overline{A+B}$",
					"options":["$\\overline{A}\\cdot\\overline{B}$","$A+B$"],
					"answer":0,
					"analysis":"根据德摩根律。",
					"attempt_count":2,
					"correct_count":0,
					"recorded_at":"2026-12-23T08:00:00Z"
				}]
			}
		}`))
	}))
	defer core.Close()

	portalAPI := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("review questions must never fall back to Portal API")
	}))
	defer portalAPI.Close()

	handler := newPersonalStatsHandler(t, platform.URL, core.URL, portalAPI.URL)
	cookie := sessionCookie(t, handler, personalStatsUserID)

	// Unauthenticated request gets 401.
	anonRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(anonRec, httptest.NewRequest(http.MethodGet, "http://portal.test/api/v1/practice/review-questions?source=wrong", nil))
	if anonRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", anonRec.Code)
	}

	// Invalid source gets 400.
	badReq := httptest.NewRequest(http.MethodGet, "http://portal.test/api/v1/practice/review-questions?source=invalid", nil)
	badReq.AddCookie(cookie)
	badRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid query status = %d, want 400", badRec.Code)
	}

	// Valid authenticated request returns typed page.
	req := httptest.NewRequest(http.MethodGet, "http://portal.test/api/v1/practice/review-questions?source=wrong&bank_id="+bankID+"&limit=20&offset=0", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d body=%s", rec.Code, rec.Body.String())
	}
	var envelope practice.ReviewQuestionsEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.Total != 1 || len(envelope.Data.Items) != 1 || envelope.Data.Items[0].BankName != "数字逻辑" {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
}
