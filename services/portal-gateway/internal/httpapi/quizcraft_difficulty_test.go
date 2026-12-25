package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/contract"
)

func newPracticeDifficultyHandler(t *testing.T, coreURL string) *Handler {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := config.Config{
		SessionKey:              []byte(strings.Repeat("k", 32)),
		PortalOrigin:            "https://portal.test",
		PlatformCoreURL:         "https://platform.test",
		PortalRedirectURI:       "https://portal.test/api/v1/auth/callback",
		PlatformClientID:        "portal-client",
		PlatformSecret:          strings.Repeat("p", 32),
		PlatformKeyID:           "platform-key-1",
		PortalAPIURL:            "https://portal-api.test",
		PracticeURL:             coreURL,
		QuizCraftCoreURL:        coreURL,
		QuizCraftCatalogEnabled: true,
		QuizCraftV2ReadsEnabled: true,
		PracticeCommandsEnabled: true,
		PracticeAuth: config.ServiceAuth{
			ClientID:     "portal-gateway",
			ClientSecret: strings.Repeat("r", 32),
			KeyID:        "portal-read-key-1",
		},
		QuizCraftCoreAuth: config.ServiceAuth{
			ClientID:     "portal-gateway",
			ClientSecret: strings.Repeat("r", 32),
			KeyID:        "portal-read-key-1",
		},
		PracticeCommandAuth: config.ServiceAuth{
			ClientID:     "portal-gateway",
			ClientSecret: practiceCommandSecret,
			KeyID:        "portal-practice-command-key",
		},
	}
	handler, err := New(cfg, rdb)
	if err != nil {
		t.Fatalf("New handler: %v", err)
	}
	return handler
}

func TestQuizCraftCatalogForwardsDifficultySummariesAndStaysBackwardCompatible(t *testing.T) {
	const bankID = "33333333-3333-4333-8333-333333333333"
	const versionID = "44444444-4444-4444-8444-444444444444"
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/banks" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"request_id": "req_core_cat_diff",
			"data": [
				{
					"bank_id": "` + bankID + `",
					"bank_version_id": "` + versionID + `",
					"bank_key": "discrete-math",
					"name": "离散数学",
					"content_sha256": "` + strings.Repeat("a", 64) + `",
					"question_count": 120,
					"chapters": [{"id": "ch01", "name": "命题逻辑"}],
					"objective_difficulty": {"level": "medium", "correct_rate": 0.68, "sample_count": 124},
					"community_difficulty": {"summary_level": "hard", "average_score": 2.42, "rating_count": 12, "distribution": {"easy": 2, "medium": 3, "hard": 7}}
				},
				{
					"bank_id": "55555555-5555-4555-8555-555555555555",
					"bank_version_id": "66666666-6666-4666-8666-666666666666",
					"bank_key": "legacy-shape",
					"name": "旧版兼容题库",
					"content_sha256": "` + strings.Repeat("b", 64) + `",
					"question_count": 20,
					"chapters": []
				}
			]
		}`))
	}))
	defer core.Close()

	handler := newPracticeDifficultyHandler(t, core.URL)
	req := httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/catalog", nil)
	rec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("catalog status = %d: %s", rec.Code, rec.Body.String())
	}
	var res contract.QuizCraftCatalogResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Banks) != 2 {
		t.Fatalf("banks count = %d, want 2", len(res.Banks))
	}
	first := res.Banks[0]
	if first.ObjectiveDifficulty == nil || first.ObjectiveDifficulty.Level != "medium" || first.ObjectiveDifficulty.CorrectRate == nil || *first.ObjectiveDifficulty.CorrectRate != 0.68 || first.ObjectiveDifficulty.SampleCount != 124 {
		t.Fatalf("unexpected objective difficulty: %+v", first.ObjectiveDifficulty)
	}
	if first.CommunityDifficulty == nil || first.CommunityDifficulty.SummaryLevel != "hard" || first.CommunityDifficulty.RatingCount != 12 || first.CommunityDifficulty.Distribution.Hard != 7 {
		t.Fatalf("unexpected community difficulty: %+v", first.CommunityDifficulty)
	}
	if res.Banks[1].ObjectiveDifficulty != nil || res.Banks[1].CommunityDifficulty != nil {
		t.Fatalf("expected omitted difficulty on legacy bank, got %+v", res.Banks[1])
	}
}

func TestPracticeBankDifficultySupportsAnonymousAndSignedInAndStrictDecode(t *testing.T) {
	const bankID = "33333333-3333-4333-8333-333333333333"
	const legacyBankID = "44444444-4444-4444-8444-444444444444"
	const badTimestampBankID = "77777777-7777-4777-8777-777777777777"
	const strayTimestampBankID = "88888888-8888-4888-8888-888888888888"
	var seenPaths []string
	var seenActors []string
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPaths = append(seenPaths, r.URL.Path)
		seenActors = append(seenActors, r.Header.Get("X-Actor-User-Id"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/banks/" + bankID + "/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_pub","data":{"bank_id":"` + bankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.5,"rating_count":4,"distribution":{"easy":0,"medium":2,"hard":2}},"my_rating":null,"can_rate":false,"answered_count":0,"required_count":10,"completed_session_count":0,"required_sessions":1}}`))
		case "/api/v1/portal/practice/banks/" + bankID + "/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_user","data":{"bank_id":"` + bankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.5,"rating_count":4,"distribution":{"easy":0,"medium":2,"hard":2}},"my_rating":3,"my_rating_updated_at":"2026-12-25T09:50:00Z","can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		case "/api/v1/portal/practice/banks/" + legacyBankID + "/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_user_legacy","data":{"bank_id":"` + legacyBankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.5,"rating_count":4,"distribution":{"easy":0,"medium":2,"hard":2}},"my_rating":2,"can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		case "/api/v1/portal/practice/banks/" + badTimestampBankID + "/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_bad_ts","data":{"bank_id":"` + badTimestampBankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.5,"rating_count":4,"distribution":{"easy":0,"medium":2,"hard":2}},"my_rating":3,"my_rating_updated_at":"not-a-timestamp","can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		case "/api/v1/portal/practice/banks/" + strayTimestampBankID + "/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_stray_ts","data":{"bank_id":"` + strayTimestampBankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.5,"rating_count":4,"distribution":{"easy":0,"medium":2,"hard":2}},"my_rating":null,"my_rating_updated_at":"2026-12-25T09:50:00Z","can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		case "/api/v1/banks/99999999-9999-4999-8999-999999999999/difficulty":
			_, _ = w.Write([]byte(`{"request_id":"req_bad","data":{"bank_id":"99999999-9999-4999-8999-999999999999","unexpected_field":1,"objective_difficulty":{"level":"insufficient_data","correct_rate":null,"sample_count":0},"community_difficulty":{"summary_level":"insufficient_data","average_score":null,"rating_count":0,"distribution":{"easy":0,"medium":0,"hard":0}},"my_rating":null,"can_rate":false,"answered_count":0,"required_count":10,"completed_session_count":0,"required_sessions":1}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"request_id":"req_404","error":{"code":"bank_not_found","message":"not found"}}`))
		}
	}))
	defer core.Close()

	handler := newPracticeDifficultyHandler(t, core.URL)

	// Anonymous read -> public route, omits my_rating_updated_at.
	anonReq := httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/banks/"+bankID+"/difficulty", nil)
	anonRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusOK || !strings.Contains(anonRec.Body.String(), `"can_rate":false`) || strings.Contains(anonRec.Body.String(), `"my_rating_updated_at"`) {
		t.Fatalf("anonymous difficulty = %d %s", anonRec.Code, anonRec.Body.String())
	}

	// Signed-in read -> actor-bound route, forwards my_rating_updated_at intact.
	signedReq := authenticatedPracticeCommandRequest(t, handler, http.MethodGet, "/api/v1/practice/banks/"+bankID+"/difficulty", "", "")
	signedRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(signedRec, signedReq)
	if signedRec.Code != http.StatusOK || !strings.Contains(signedRec.Body.String(), `"my_rating":3`) || !strings.Contains(signedRec.Body.String(), `"my_rating_updated_at":"2026-12-25T09:50:00Z"`) || !strings.Contains(signedRec.Body.String(), `"can_rate":true`) {
		t.Fatalf("signed-in difficulty = %d %s", signedRec.Code, signedRec.Body.String())
	}

	// Backward compatibility: older Core omitting my_rating_updated_at succeeds.
	legacyReq := authenticatedPracticeCommandRequest(t, handler, http.MethodGet, "/api/v1/practice/banks/"+legacyBankID+"/difficulty", "", "")
	legacyRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(legacyRec, legacyReq)
	if legacyRec.Code != http.StatusOK || !strings.Contains(legacyRec.Body.String(), `"my_rating":2`) || strings.Contains(legacyRec.Body.String(), `"my_rating_updated_at"`) {
		t.Fatalf("legacy signed-in difficulty = %d %s", legacyRec.Code, legacyRec.Body.String())
	}

	// Malformed timestamp rejected -> 502.
	badTSReq := authenticatedPracticeCommandRequest(t, handler, http.MethodGet, "/api/v1/practice/banks/"+badTimestampBankID+"/difficulty", "", "")
	badTSRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(badTSRec, badTSReq)
	if badTSRec.Code != http.StatusBadGateway {
		t.Fatalf("invalid my_rating_updated_at from Core = %d %s, want 502", badTSRec.Code, badTSRec.Body.String())
	}

	// Timestamp without rating rejected -> 502.
	strayTSReq := authenticatedPracticeCommandRequest(t, handler, http.MethodGet, "/api/v1/practice/banks/"+strayTimestampBankID+"/difficulty", "", "")
	strayTSRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(strayTSRec, strayTSReq)
	if strayTSRec.Code != http.StatusBadGateway {
		t.Fatalf("stray my_rating_updated_at without my_rating = %d %s, want 502", strayTSRec.Code, strayTSRec.Body.String())
	}

	// Unknown field rejected by DisallowUnknownFields -> 502.
	badCoreReq := httptest.NewRequest(http.MethodGet, "https://portal.test/api/v1/practice/banks/99999999-9999-4999-8999-999999999999/difficulty", nil)
	badCoreRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(badCoreRec, badCoreReq)
	if badCoreRec.Code != http.StatusBadGateway {
		t.Fatalf("unknown field from Core = %d %s, want 502", badCoreRec.Code, badCoreRec.Body.String())
	}

	if len(seenPaths) < 2 || seenPaths[0] != "/api/v1/banks/"+bankID+"/difficulty" || seenActors[0] != "anonymous" || seenPaths[1] != "/api/v1/portal/practice/banks/"+bankID+"/difficulty" || seenActors[1] != practiceCommandUserID {
		t.Fatalf("unexpected Core calls: paths=%v actors=%v", seenPaths, seenActors)
	}
}

func TestPracticeDifficultyRatingWriteValidatesAuthPayloadIneligibleAndSuccess(t *testing.T) {
	const bankID = "33333333-3333-4333-8333-333333333333"
	coreMode := "ineligible"
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/portal/practice/banks/"+bankID+"/difficulty-rating" {
			t.Fatalf("unexpected Core request %s %s", r.Method, r.URL.Path)
		}
		body := readPracticeCommandBody(t, r)
		assertSignedPracticeCommand(t, r, body, practiceCommandUserID)
		w.Header().Set("Content-Type", "application/json")
		switch coreMode {
		case "ineligible":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"request_id":"req_403","error":{"code":"difficulty_rating_ineligible","message":"在本题库作答满 10 题或完成 1 轮练习后即可评价体感难度","answered_count":4,"required_count":10,"completed_session_count":0,"required_sessions":1}}`))
		case "rate_limited":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"request_id":"req_429","error":{"code":"rate_limited","message":"too many"}}`))
		case "bad_timestamp":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"request_id":"req_bad_ts","data":{"bank_id":"` + bankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.6,"rating_count":5,"distribution":{"easy":0,"medium":2,"hard":3}},"my_rating":3,"my_rating_updated_at":"not-rfc3339","can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"request_id":"req_ok","data":{"bank_id":"` + bankID + `","objective_difficulty":{"level":"medium","correct_rate":0.62,"sample_count":50},"community_difficulty":{"summary_level":"hard","average_score":2.6,"rating_count":5,"distribution":{"easy":0,"medium":2,"hard":3}},"my_rating":3,"my_rating_updated_at":"2026-12-25T09:50:05.123456Z","can_rate":true,"answered_count":12,"required_count":10,"completed_session_count":1,"required_sessions":1}}`))
		}
	}))
	defer core.Close()

	handler := newPracticeDifficultyHandler(t, core.URL)

	// 1. Unauthenticated -> 401.
	anonReq := httptest.NewRequest(http.MethodPut, "https://portal.test/api/v1/practice/banks/"+bankID+"/difficulty-rating", strings.NewReader(`{"rating":3}`))
	anonReq.Header.Set("Idempotency-Key", "practice-difficulty-anon-0001")
	anonRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated PUT = %d, want 401", anonRec.Code)
	}

	// 2. Out-of-range rating -> 400.
	badReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPut, "/api/v1/practice/banks/"+bankID+"/difficulty-rating", `{"rating":4}`, "practice-difficulty-bad-0001")
	badRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("invalid rating PUT = %d, want 400", badRec.Code)
	}

	// 3. Ineligible 403 preserves structured progress fields.
	ineligibleReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPut, "/api/v1/practice/banks/"+bankID+"/difficulty-rating", `{"rating":3}`, "practice-difficulty-403-0001")
	ineligibleRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(ineligibleRec, ineligibleReq)
	if ineligibleRec.Code != http.StatusForbidden {
		t.Fatalf("ineligible PUT = %d %s, want 403", ineligibleRec.Code, ineligibleRec.Body.String())
	}
	var ineligible difficultyIneligibleResponse
	if err := json.Unmarshal(ineligibleRec.Body.Bytes(), &ineligible); err != nil {
		t.Fatal(err)
	}
	if ineligible.Error != "difficulty_rating_ineligible" || ineligible.AnsweredCount != 4 || ineligible.RequiredCount != 10 || ineligible.RequiredSessions != 1 {
		t.Fatalf("unexpected 403 response: %+v", ineligible)
	}

	// 4. Rate limited -> 429.
	coreMode = "rate_limited"
	rlReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPut, "/api/v1/practice/banks/"+bankID+"/difficulty-rating", `{"rating":3}`, "practice-difficulty-429-0001")
	rlRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(rlRec, rlReq)
	if rlRec.Code != http.StatusTooManyRequests || !strings.Contains(rlRec.Body.String(), `"RATE_LIMITED"`) {
		t.Fatalf("rate-limited PUT = %d %s, want 429", rlRec.Code, rlRec.Body.String())
	}

	// 5. Eligible success -> 200 with updated aggregates and my_rating_updated_at preserved.
	coreMode = "ok"
	okReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPut, "/api/v1/practice/banks/"+bankID+"/difficulty-rating", `{"rating":3}`, "practice-difficulty-ok-0001")
	okRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"my_rating":3`) || !strings.Contains(okRec.Body.String(), `"my_rating_updated_at":"2026-12-25T09:50:05.123456Z"`) || !strings.Contains(okRec.Body.String(), `"rating_count":5`) {
		t.Fatalf("success PUT = %d %s, want 200", okRec.Code, okRec.Body.String())
	}

	// 6. Malformed upstream my_rating_updated_at rejected -> 502.
	coreMode = "bad_timestamp"
	badTSPutReq := authenticatedPracticeCommandRequest(t, handler, http.MethodPut, "/api/v1/practice/banks/"+bankID+"/difficulty-rating", `{"rating":3}`, "practice-difficulty-badts-0001")
	badTSPutRec := httptest.NewRecorder()
	handler.Router().ServeHTTP(badTSPutRec, badTSPutReq)
	if badTSPutRec.Code != http.StatusBadGateway {
		t.Fatalf("bad timestamp PUT = %d %s, want 502", badTSPutRec.Code, badTSPutRec.Body.String())
	}
}
