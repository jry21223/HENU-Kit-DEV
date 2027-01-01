package tests

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	library "henukit.dev/library"
)

const testCallbackSecret = "submission-callback-hmac-secret-at-least-32-bytes"

type fakeSubmissionStore struct {
	mu                   sync.Mutex
	versions             map[string]map[string][]byte
	latestVersion        map[string]string
	nextVersionSeq       int
	putPresignCalls      int
	presignedGetVersions map[string][]string
	openVersionOverride  *string
	putErr               error
	getErr               error
}

func newFakeSubmissionStore() *fakeSubmissionStore {
	return &fakeSubmissionStore{
		versions:             map[string]map[string][]byte{},
		latestVersion:        map[string]string{},
		presignedGetVersions: map[string][]string{},
	}
}

func (s *fakeSubmissionStore) putObject(key string, content []byte) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextVersionSeq++
	ver := fmt.Sprintf("ver-%d", s.nextVersionSeq)
	copied := append([]byte(nil), content...)
	if s.versions[key] == nil {
		s.versions[key] = map[string][]byte{}
	}
	s.versions[key][ver] = copied
	s.latestVersion[key] = ver
	return ver
}

func (s *fakeSubmissionStore) PresignSubmissionPut(_ context.Context, key, contentType string, ttl time.Duration) (library.SignedUpload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putPresignCalls++
	if s.putErr != nil {
		return library.SignedUpload{}, s.putErr
	}
	return library.SignedUpload{
		URL:    "https://henukit.oss-cn-beijing.aliyuncs.com/" + key + "?x-oss-signature=testput",
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type":                 contentType,
			"x-oss-server-side-encryption": "AES256",
		},
		ExpiresAt: time.Now().UTC().Add(ttl),
	}, nil
}

func (s *fakeSubmissionStore) HeadSubmissionObject(_ context.Context, key, versionID string) (library.StagedObjectHead, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if versionID == "" {
		versionID = s.latestVersion[key]
	}
	if versionID == "" {
		return library.StagedObjectHead{}, false, nil
	}
	data, ok := s.versions[key][versionID]
	if !ok {
		return library.StagedObjectHead{}, false, nil
	}
	return library.StagedObjectHead{
		ContentLength: int64(len(data)),
		VersionID:     versionID,
	}, true, nil
}

func (s *fakeSubmissionStore) OpenSubmissionObject(_ context.Context, key string) (io.ReadCloser, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return nil, "", false, s.getErr
	}
	ver := s.latestVersion[key]
	if ver == "" {
		return nil, "", false, nil
	}
	data, ok := s.versions[key][ver]
	if !ok {
		return nil, "", false, nil
	}
	returnedVer := ver
	if s.openVersionOverride != nil {
		returnedVer = *s.openVersionOverride
	}
	return io.NopCloser(bytes.NewReader(data)), returnedVer, true, nil
}

func (s *fakeSubmissionStore) PresignSubmissionGet(_ context.Context, key, versionID, _ string, ttl time.Duration) (library.SignedDownload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if versionID == "" {
		return library.SignedDownload{}, errors.New("version id is required")
	}
	s.presignedGetVersions[key] = append(s.presignedGetVersions[key], versionID)
	return library.SignedDownload{
		URL:       fmt.Sprintf("https://henukit.oss-cn-beijing.aliyuncs.com/%s?versionId=%s&x-oss-signature=testget", key, versionID),
		ExpiresAt: time.Now().UTC().Add(ttl),
	}, nil
}

type fakeWorkflowDispatcher struct {
	mu         sync.Mutex
	err        error
	onDispatch func(ctx context.Context) error
	dispatches []struct{ SubmissionID, Token string }
}

func (d *fakeWorkflowDispatcher) DispatchSubmissionIngest(ctx context.Context, submissionID, ingestToken string) error {
	d.mu.Lock()
	d.dispatches = append(d.dispatches, struct{ SubmissionID, Token string }{submissionID, ingestToken})
	hook := d.onDispatch
	defaultErr := d.err
	d.mu.Unlock()
	if hook != nil {
		return hook(ctx)
	}
	return defaultErr
}

func (d *fakeWorkflowDispatcher) lastToken() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.dispatches) == 0 {
		return ""
	}
	return d.dispatches[len(d.dispatches)-1].Token
}

type submissionTestEnvOpts struct {
	clock                    *time.Time
	rateLimits               *library.SubmissionRateLimitConfig
	leaderboardSalt          *string
	exposeCatalogAttribution bool
	redisAddrOverride        string
}

func newSubmissionTestEnv(t *testing.T, clock *time.Time, rateLimits *library.SubmissionRateLimitConfig) (*httptest.Server, *pgxpool.Pool, *fakeSubmissionStore, *fakeWorkflowDispatcher) {
	t.Helper()
	return newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
		clock:      clock,
		rateLimits: rateLimits,
	})
}

func newSubmissionTestEnvWithOptions(t *testing.T, opts submissionTestEnvOpts) (*httptest.Server, *pgxpool.Pool, *fakeSubmissionStore, *fakeWorkflowDispatcher) {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), envDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	redisAddr := envRedisAddr(t)
	if opts.redisAddrOverride != "" {
		redisAddr = opts.redisAddrOverride
	}
	redisClient := redis.NewClient(&redis.Options{
		Addr:         redisAddr,
		DialTimeout:  200 * time.Millisecond,
		ReadTimeout:  500 * time.Millisecond,
		WriteTimeout: 500 * time.Millisecond,
		MaxRetries:   0,
	})
	t.Cleanup(func() { _ = redisClient.Close() })
	if opts.redisAddrOverride == "" {
		if err := redisClient.FlushDB(context.Background()).Err(); err != nil {
			t.Fatal(err)
		}
	}

	// Clean submission/season/outbox tables for isolated test determinism.
	// Note: library_contribution_events is append-only, so we keep it intact across tests
	// or create fresh users/seasons/submissions per test; clean non-append-only tables only.
	if _, err := pool.Exec(context.Background(), `
		DELETE FROM library_submission_idempotency;
		DELETE FROM library_notification_outbox;
		UPDATE library_contribution_seasons SET status = 'ended' WHERE status = 'active';
	`); err != nil {
		t.Fatal(err)
	}

	subStore := newFakeSubmissionStore()
	dispatcher := &fakeWorkflowDispatcher{}
	var nowMu sync.Mutex
	nowFn := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		if opts.clock != nil {
			return *opts.clock
		}
		return time.Now().UTC()
	}

	salt := "test-leaderboard-salt-32-bytes-00"
	if opts.leaderboardSalt != nil {
		salt = *opts.leaderboardSalt
	}

	handler, err := library.New(library.Config{
		Database:                 pool,
		Redis:                    redisClient,
		ClientID:                 "console-gateway",
		Keys:                     map[string]string{"active": serviceSecret},
		DownloadClientID:         "portal-gateway",
		DownloadKeys:             map[string]string{"active": downloadServiceSecret},
		DownloadStore:            &fakeDownloadStore{},
		SubmissionStore:          subStore,
		WorkflowDispatcher:       dispatcher,
		SubmissionCallbackSecret: testCallbackSecret,
		LeaderboardSalt:          salt,
		ExposeCatalogAttribution: opts.exposeCatalogAttribution,
		RateLimits:               opts.rateLimits,
		Now:                      nowFn,
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server, pool, subStore, dispatcher
}

func sendPortalSub(t *testing.T, baseURL, method, path, actorUserID string, body []byte, idemKey string, now time.Time) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth("portal-gateway", downloadServiceSecret)
	req.Header.Set("X-Service-Id", "portal-gateway")
	req.Header.Set("X-Key-Id", "active")
	if actorUserID != "" {
		req.Header.Set("X-Actor-User-Id", actorUserID)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	ts := strconv.FormatInt(now.UTC().Unix(), 10)
	nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{method, path, ts, nonce, hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(downloadServiceSecret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func sendConsoleSub(t *testing.T, baseURL, actorID, permission, method, path string, body []byte, idemKey string, now time.Time) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.SetBasicAuth("console-gateway", serviceSecret)
	req.Header.Set("X-Service-Id", "console-gateway")
	req.Header.Set("X-Key-Id", "active")
	req.Header.Set("X-Actor-User-Id", actorID)
	req.Header.Set("X-Permission-Code", permission)
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "library")
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	ts := strconv.FormatInt(now.UTC().Unix(), 10)
	nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{method, path, ts, nonce, hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(serviceSecret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func sendInternalSubCallback(t *testing.T, baseURL, subID, action string, body []byte, secret string, ts int64, nonce string) *http.Response {
	t.Helper()
	internalPath := fmt.Sprintf("/api/v1/internal/submissions/%s/%s", subID, action)
	canonicalExternalPath := fmt.Sprintf("/api/v1/library/internal/submissions/%s/%s", subID, action)
	req, err := http.NewRequest(http.MethodPost, baseURL+internalPath, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	tsStr := strconv.FormatInt(ts, 10)
	bodySum := sha256.Sum256(body)
	canonical := strings.Join([]string{http.MethodPost, canonicalExternalPath, tsStr, nonce, hex.EncodeToString(bodySum[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Submission-Timestamp", tsStr)
	req.Header.Set("X-Submission-Nonce", nonce)
	req.Header.Set("X-Submission-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decodeEnvelope(t *testing.T, resp *http.Response) (map[string]any, string) {
	t.Helper()
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("failed to unmarshal %q: %v", string(raw), err)
	}
	errCode := ""
	if errObj, ok := out["error"].(map[string]any); ok {
		errCode, _ = errObj["code"].(string)
	}
	return out, errCode
}

func sha256Of(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestPortalSubmissionUploadFinalizeWithdrawAndRateLimits(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	limits := &library.SubmissionRateLimitConfig{
		UploadIntentLimit:  2,
		UploadIntentWindow: time.Hour,
		FinalizeLimit:      5,
		FinalizeWindow:     time.Hour,
	}
	server, _, subStore, _ := newSubmissionTestEnv(t, &now, limits)
	studentA := uuid.NewString()
	studentB := uuid.NewString()

	fileBytes := []byte("%PDF-1.4\nHENU discrete math sample " + uuid.NewString())
	fileHash := sha256Of(fileBytes)

	makeIntentBody := func(overrides map[string]any) []byte {
		m := map[string]any{
			"subject":             "离散数学",
			"material_type":       "exam",
			"title":               "离散数学2025期末真题",
			"original_filename":   "离散数学_真题_2025.pdf",
			"content_type":        "application/pdf",
			"byte_size":           len(fileBytes),
			"sha256":              fileHash,
			"year":                "2025",
			"college":             "软件学院",
			"attribution_mode":    "named",
			"attribution_role":    "collector",
			"public_display_name": "明伦小助手",
			"source_type":         "student-recall",
			"source_note":         "同校同学回忆整理，无隐私信息。",
			"license_status":      "learning-reference",
			"no_pii_confirmed":    true,
			"copyright_confirmed": true,
		}
		for k, v := range overrides {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}

	// 1. Oversized file rejected with SUBMISSION_FILE_TOO_LARGE
	resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntentBody(map[string]any{"byte_size": 100_000_001}), "idem-oversize-1", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversize status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_FILE_TOO_LARGE" {
		t.Fatalf("oversize code = %q, want SUBMISSION_FILE_TOO_LARGE", code)
	}

	// 2. Disallowed extension rejected with SUBMISSION_EXTENSION_NOT_ALLOWED
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntentBody(map[string]any{"original_filename": "malware.exe"}), "idem-ext-1", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("ext status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_EXTENSION_NOT_ALLOWED" {
		t.Fatalf("ext code = %q, want SUBMISSION_EXTENSION_NOT_ALLOWED", code)
	}

	// 3. Contact details in display name rejected with SUBMISSION_ATTRIBUTION_INVALID
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntentBody(map[string]any{"public_display_name": "alice@henu.edu.cn"}), "idem-attr-1", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("attr status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_ATTRIBUTION_INVALID" {
		t.Fatalf("attr code = %q, want SUBMISSION_ATTRIBUTION_INVALID", code)
	}

	// 4. unknown-reviewing source_type rejected
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntentBody(map[string]any{"source_type": "unknown-reviewing"}), "idem-src-1", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown-reviewing status = %d, want 400", resp.StatusCode)
	}
	resp.Body.Close()

	// 5. Valid upload intent + idempotent replay
	intentBody := makeIntentBody(nil)
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentA, intentBody, "idem-intent-ok-1", now)
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("intent status = %d, body = %s", resp.StatusCode, body)
	}
	env, _ := decodeEnvelope(t, resp)
	data := env["data"].(map[string]any)
	sub := data["submission"].(map[string]any)
	subID := sub["id"].(string)
	headers := data["upload_headers"].(map[string]any)
	if headers["x-oss-server-side-encryption"] != "AES256" {
		t.Fatalf("missing AES256 upload header: %v", headers)
	}
	uploadURL := data["upload_url"].(string)
	// Extract staged object key from presigned URL
	keyStart := strings.Index(uploadURL, "submissions/pending/")
	keyEnd := strings.Index(uploadURL, "?")
	if keyStart < 0 || keyEnd <= keyStart {
		t.Fatalf("unexpected upload_url: %s", uploadURL)
	}
	stagedKey := uploadURL[keyStart:keyEnd]

	// Idempotent replay returns exact same submission id without consuming extra rate limit
	replayResp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentA, intentBody, "idem-intent-ok-1", now)
	if replayResp.StatusCode != http.StatusCreated {
		t.Fatalf("replay status = %d, want 201", replayResp.StatusCode)
	}
	replayEnv, _ := decodeEnvelope(t, replayResp)
	if replayEnv["data"].(map[string]any)["submission"].(map[string]any)["id"] != subID {
		t.Fatal("idempotent replay returned a different submission id")
	}

	// 6. Finalize before OSS object exists -> 400 SUBMISSION_OBJECT_NOT_FOUND
	finBody, _ := json.Marshal(map[string]any{"sha256": fileHash, "byte_size": len(fileBytes)})
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", studentA, finBody, "idem-fin-missing", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing object finalize status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_OBJECT_NOT_FOUND" {
		t.Fatalf("missing object code = %q, want SUBMISSION_OBJECT_NOT_FOUND", code)
	}

	// 7. Put tampered bytes of identical length -> HeadObject passes, streaming GetObject SHA-256 catches mismatch!
	tampered := bytes.Repeat([]byte("X"), len(fileBytes))
	subStore.putObject(stagedKey, tampered)
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", studentA, finBody, "idem-fin-tampered", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("tampered finalize status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_DIGEST_MISMATCH" {
		t.Fatalf("tampered code = %q, want SUBMISSION_DIGEST_MISMATCH", code)
	}

	// 8. Put exact matching bytes -> finalize succeeds (pending_review)
	subStore.putObject(stagedKey, fileBytes)
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", studentA, finBody, "idem-fin-ok-1", now)
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("finalize ok status = %d, body = %s", resp.StatusCode, body)
	}
	finEnv, _ := decodeEnvelope(t, resp)
	if finEnv["data"].(map[string]any)["status"] != "pending_review" {
		t.Fatalf("expected pending_review, got %v", finEnv["data"])
	}

	// 9. Duplicate SHA-256 rejected with 409 SUBMISSION_DUPLICATE_MATERIAL
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentA, intentBody, "idem-intent-dup-1", now)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate status = %d, want 409", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_DUPLICATE_MATERIAL" {
		t.Fatalf("duplicate code = %q, want SUBMISSION_DUPLICATE_MATERIAL", code)
	}

	// 10. Rate limit (limit=2 for studentA: attempt 1 succeeded, attempt 2 hit dup after consuming token, attempt 3 hits 429)
	otherBytes := []byte("%PDF-1.4\nother file " + uuid.NewString())
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentA, makeIntentBody(map[string]any{
		"byte_size": len(otherBytes),
		"sha256":    sha256Of(otherBytes),
	}), "idem-intent-rl-3", now)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate limit status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header on 429 response")
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_RATE_LIMITED" {
		t.Fatalf("rate limit code = %q, want SUBMISSION_RATE_LIMITED", code)
	}

	// 11. List mine returns studentA's submission and not studentB's
	resp = sendPortalSub(t, server.URL, http.MethodGet, "/api/v1/submissions/mine", studentA, nil, "", now)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mine status = %d", resp.StatusCode)
	}
	mineEnv, _ := decodeEnvelope(t, resp)
	if len(mineEnv["data"].(map[string]any)["submissions"].([]any)) != 1 {
		t.Fatalf("expected 1 submission for studentA, got %v", mineEnv["data"])
	}

	// 12. Withdraw: other user gets 404, stale version gets 409, valid version succeeds
	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/withdraw", studentB, []byte(`{"version":2}`), "idem-wd-other", now)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other user withdraw status = %d, want 404", resp.StatusCode)
	}
	resp.Body.Close()

	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/withdraw", studentA, []byte(`{"version":1}`), "idem-wd-stale", now)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale withdraw status = %d, want 409", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_VERSION_CONFLICT" {
		t.Fatalf("stale withdraw code = %q", code)
	}

	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/withdraw", studentA, []byte(`{"version":2}`), "idem-wd-ok", now)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("withdraw ok status = %d, want 200", resp.StatusCode)
	}
	wdEnv, _ := decodeEnvelope(t, resp)
	if wdEnv["data"].(map[string]any)["status"] != "withdrawn" {
		t.Fatalf("withdraw status = %v", wdEnv["data"])
	}
}

func TestConsoleReviewTextbookDispatchFailureRetryAndCallbacks(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, subStore, dispatcher := newSubmissionTestEnv(t, &now, nil)
	studentID := uuid.NewString()
	reviewerID := uuid.NewString()
	managerID := uuid.NewString()

	createFinalized := func(materialType, licenseStatus string, content []byte) (string, string) {
		t.Helper()
		h := sha256Of(content)
		body, _ := json.Marshal(map[string]any{
			"subject":             "数据结构",
			"material_type":       materialType,
			"title":               "数据结构资料-" + uuid.NewString()[:6],
			"original_filename":   "ds_material.pdf",
			"content_type":        "application/pdf",
			"byte_size":           len(content),
			"sha256":              h,
			"attribution_mode":    "named",
			"attribution_role":    "author",
			"public_display_name": "算法小能手",
			"source_type":         "personal-note",
			"source_note":         "CC-BY-4.0 授权公开分享。",
			"license_status":      licenseStatus,
			"no_pii_confirmed":    true,
			"copyright_confirmed": true,
		})
		resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentID, body, "idem-up-"+uuid.NewString(), now)
		if resp.StatusCode != http.StatusCreated {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("upload intent status=%d body=%s", resp.StatusCode, raw)
		}
		env, _ := decodeEnvelope(t, resp)
		data := env["data"].(map[string]any)
		subID := data["submission"].(map[string]any)["id"].(string)
		uploadURL := data["upload_url"].(string)
		stagedKey := uploadURL[strings.Index(uploadURL, "submissions/pending/"):strings.Index(uploadURL, "?")]
		subStore.putObject(stagedKey, content)

		finBody, _ := json.Marshal(map[string]any{"sha256": h, "byte_size": len(content)})
		resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", studentID, finBody, "idem-fin-"+uuid.NewString(), now)
		if resp.StatusCode != http.StatusOK {
			raw, _ := io.ReadAll(resp.Body)
			t.Fatalf("finalize status=%d body=%s", resp.StatusCode, raw)
		}
		resp.Body.Close()
		return subID, h
	}

	// 1. Season RBAC & single active season constraint
	s1Body, _ := json.Marshal(map[string]any{
		"slug":           "s-" + uuid.NewString()[:8],
		"name":           "2026 秋季赛",
		"starts_at":      now.Add(-time.Hour).Format(time.RFC3339),
		"ends_at":        now.Add(24 * time.Hour).Format(time.RFC3339),
		"prize_summary":  "前三名送周边",
		"claim_guidance": "站内通知领奖",
		"status":         "active",
	})
	resp := sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/contribution-seasons", s1Body, "idem-season-forbidden", now)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("library.review creating season status = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()

	resp = sendConsoleSub(t, server.URL, managerID, "library.manage", http.MethodPost, "/api/v1/console/contribution-seasons", s1Body, "idem-season-ok-1", now)
	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("create season status = %d, body = %s", resp.StatusCode, raw)
	}
	s1Env, _ := decodeEnvelope(t, resp)
	s1ID := s1Env["data"].(map[string]any)["id"].(string)

	// Second active season -> 409 CONTRIBUTION_SEASON_ACTIVE_CONFLICT
	s2Body, _ := json.Marshal(map[string]any{
		"slug":      "s-" + uuid.NewString()[:8],
		"name":      "冲突赛季",
		"starts_at": now.Format(time.RFC3339),
		"ends_at":   now.Add(48 * time.Hour).Format(time.RFC3339),
		"status":    "active",
	})
	resp = sendConsoleSub(t, server.URL, managerID, "library.manage", http.MethodPost, "/api/v1/console/contribution-seasons", s2Body, "idem-season-conflict", now)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second active season status = %d, want 409", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "CONTRIBUTION_SEASON_ACTIVE_CONFLICT" {
		t.Fatalf("active season conflict code = %q", code)
	}

	// Update season with stale version -> 409 CONTRIBUTION_SEASON_VERSION_CONFLICT
	resp = sendConsoleSub(t, server.URL, managerID, "library.manage", http.MethodPatch, "/api/v1/console/contribution-seasons/"+s1ID, []byte(`{"version":99,"name":"bad"}`), "idem-season-stale", now)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale season patch status = %d, want 409", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "CONTRIBUTION_SEASON_VERSION_CONFLICT" {
		t.Fatalf("stale season code = %q", code)
	}

	// 2. Textbook submission requires review_status=verified + authorized-redistribution
	tbID, _ := createFinalized("textbook", "learning-reference", []byte("%PDF-1.4\ntextbook "+uuid.NewString()))
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/approve", []byte(`{"version":2}`), "idem-tb-reject-1", now)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unverified textbook status = %d, want 400", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_TEXTBOOK_EVIDENCE_REQUIRED" {
		t.Fatalf("textbook error code = %q", code)
	}

	// Download grant works for library.review, forbidden for library.read
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.read", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/download-grant", nil, "", now)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read download-grant status = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()

	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/download-grant", nil, "", now)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("review download-grant status = %d, want 201", resp.StatusCode)
	}
	resp.Body.Close()

	// Reject queues submission_rejected outbox notification
	rejID, _ := createFinalized("note", "learning-reference", []byte("%PDF-1.4\nreject-me "+uuid.NewString()))
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+rejID+"/reject", []byte(`{"version":2,"review_note":"扫描不清晰，请重新拍摄"}`), "idem-rej-1", now)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reject status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	var rejNotifs int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM library_notification_outbox WHERE source_event_id = $1 AND kind = 'submission_rejected'`, "library:submission:"+rejID+":rejected").Scan(&rejNotifs); err != nil || rejNotifs != 1 {
		t.Fatalf("expected 1 rejection outbox notification, got %d (err=%v)", rejNotifs, err)
	}

	// 3. Approve with synchronous workflow_dispatch failure -> returns 200 with persisted pr_failed!
	dispatcher.err = errors.New("github 502 bad gateway")
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/approve",
		[]byte(`{"version":2,"license_status":"authorized-redistribution","review_status":"verified"}`), "idem-tb-approve-fail", now)
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("approve sync fail status = %d, body = %s", resp.StatusCode, raw)
	}
	failEnv, _ := decodeEnvelope(t, resp)
	failSub := failEnv["data"].(map[string]any)
	if failSub["status"] != "pr_failed" || failSub["pr_error"] == nil {
		t.Fatalf("expected pr_failed with pr_error, got %v", failSub)
	}
	curVersion := int(failSub["version"].(float64))

	// 4. retry-pr from pr_failed succeeds when GitHub recovers
	dispatcher.err = nil
	retryBody, _ := json.Marshal(map[string]any{"version": curVersion})
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/retry-pr", retryBody, "idem-retry-1", now)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retry-pr status = %d", resp.StatusCode)
	}
	retryEnv, _ := decodeEnvelope(t, resp)
	curVersion = int(retryEnv["data"].(map[string]any)["version"].(float64))
	if retryEnv["data"].(map[string]any)["status"] != "pr_creating" {
		t.Fatalf("expected pr_creating, got %v", retryEnv["data"])
	}
	firstToken := dispatcher.lastToken()

	// 5. retry-pr while pr_creating with unexpired token -> 409 SUBMISSION_PR_CREATION_IN_PROGRESS
	retryBody2, _ := json.Marshal(map[string]any{"version": curVersion})
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/retry-pr", retryBody2, "idem-retry-inprog", now)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("unexpired retry-pr status = %d, want 409", resp.StatusCode)
	}
	if _, code := decodeEnvelope(t, resp); code != "SUBMISSION_PR_CREATION_IN_PROGRESS" {
		t.Fatalf("unexpired retry-pr code = %q", code)
	}

	// 6. Advance clock past 15-min token expiry -> retry-pr from stuck pr_creating succeeds & rotates token!
	now = now.Add(16 * time.Minute)
	resp = sendConsoleSub(t, server.URL, reviewerID, "library.review", http.MethodPost, "/api/v1/console/submissions/"+tbID+"/retry-pr", retryBody2, "idem-retry-expired", now)
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("expired retry-pr status = %d, body = %s", resp.StatusCode, raw)
	}
	resp.Body.Close()
	rotatedToken := dispatcher.lastToken()
	if rotatedToken == "" || rotatedToken == firstToken {
		t.Fatal("expected rotated ingest token on retry-pr")
	}

	// 7. Internal ingest-payload: bad HMAC -> 401; old token -> 401; valid rotated token -> 200; replay -> 409
	ingestBody, _ := json.Marshal(map[string]any{"ingest_token": rotatedToken})
	badSigResp := sendInternalSubCallback(t, server.URL, tbID, "ingest-payload", ingestBody, "wrong-secret-32-bytes-0000000000", now.Unix(), "nonce_bad_sig_0001")
	if badSigResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad sig status = %d, want 401", badSigResp.StatusCode)
	}
	if _, code := decodeEnvelope(t, badSigResp); code != "SUBMISSION_SIGNATURE_INVALID" {
		t.Fatalf("bad sig code = %q", code)
	}

	oldTokBody, _ := json.Marshal(map[string]any{"ingest_token": firstToken})
	oldTokResp := sendInternalSubCallback(t, server.URL, tbID, "ingest-payload", oldTokBody, testCallbackSecret, now.Unix(), "nonce_old_tok_0001")
	if oldTokResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old token status = %d, want 401", oldTokResp.StatusCode)
	}
	if _, code := decodeEnvelope(t, oldTokResp); code != "SUBMISSION_INGEST_TOKEN_INVALID" {
		t.Fatalf("old token code = %q", code)
	}

	okIngest := sendInternalSubCallback(t, server.URL, tbID, "ingest-payload", ingestBody, testCallbackSecret, now.Unix(), "nonce_ingest_ok_01")
	if okIngest.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(okIngest.Body)
		t.Fatalf("ingest-payload status = %d, body = %s", okIngest.StatusCode, raw)
	}
	ingEnv, _ := decodeEnvelope(t, okIngest)
	ingData := ingEnv["data"].(map[string]any)
	if ingData["role"] != "电子版教材" || ingData["review_status"] != "verified" || ingData["contains_personal_info"] != false {
		t.Fatalf("unexpected ingest payload: %v", ingData)
	}

	// Replayed nonce -> 401 SUBMISSION_SIGNATURE_INVALID
	replayNonce := sendInternalSubCallback(t, server.URL, tbID, "ingest-payload", ingestBody, testCallbackSecret, now.Unix(), "nonce_ingest_ok_01")
	if replayNonce.StatusCode != http.StatusUnauthorized {
		t.Fatalf("replayed nonce status = %d, want 401", replayNonce.StatusCode)
	}
	if _, code := decodeEnvelope(t, replayNonce); code != "SUBMISSION_SIGNATURE_INVALID" {
		t.Fatalf("replayed nonce code = %q", code)
	}

	// Consumed token with fresh nonce -> 409 SUBMISSION_INGEST_TOKEN_CONSUMED
	consumedResp := sendInternalSubCallback(t, server.URL, tbID, "ingest-payload", ingestBody, testCallbackSecret, now.Unix(), "nonce_ingest_ok_02")
	if consumedResp.StatusCode != http.StatusConflict {
		t.Fatalf("consumed token status = %d, want 409", consumedResp.StatusCode)
	}
	if _, code := decodeEnvelope(t, consumedResp); code != "SUBMISSION_INGEST_TOKEN_CONSUMED" {
		t.Fatalf("consumed token code = %q", code)
	}

	// 8. pr-callback transition table: pr_failed -> pr_open recovery -> exact replay -> stale pr_failed rejected 409!
	cbFailBody := []byte(`{"outcome":"pr_failed","pr_error":"transient network error"}`)
	cbResp := sendInternalSubCallback(t, server.URL, tbID, "pr-callback", cbFailBody, testCallbackSecret, now.Unix(), "nonce_cb_fail_0001")
	if cbResp.StatusCode != http.StatusOK {
		t.Fatalf("pr_failed cb status = %d", cbResp.StatusCode)
	}
	cbResp.Body.Close()

	cbOpenBody := []byte(`{"outcome":"pr_open","github_pr_number":77,"github_pr_url":"https://github.com/jry21223/HENU-Final-Review/pull/77","github_branch":"submission/` + tbID + `"}`)
	cbResp = sendInternalSubCallback(t, server.URL, tbID, "pr-callback", cbOpenBody, testCallbackSecret, now.Unix(), "nonce_cb_open_0001")
	if cbResp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(cbResp.Body)
		t.Fatalf("pr_open recovery status = %d, body = %s", cbResp.StatusCode, raw)
	}
	openEnv, _ := decodeEnvelope(t, cbResp)
	if openEnv["data"].(map[string]any)["replayed"] != false {
		t.Fatalf("expected replayed=false, got %v", openEnv["data"])
	}

	// Exact pr_open replay -> 200 replayed=true, still only 1 outbox notification
	cbResp = sendInternalSubCallback(t, server.URL, tbID, "pr-callback", cbOpenBody, testCallbackSecret, now.Unix(), "nonce_cb_open_0002")
	if cbResp.StatusCode != http.StatusOK {
		t.Fatalf("pr_open replay status = %d", cbResp.StatusCode)
	}
	openReplayEnv, _ := decodeEnvelope(t, cbResp)
	if openReplayEnv["data"].(map[string]any)["replayed"] != true {
		t.Fatalf("expected replayed=true, got %v", openReplayEnv["data"])
	}
	var prOpenNotifs int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM library_notification_outbox WHERE source_event_id = $1`, "library:submission:"+tbID+":pr_open").Scan(&prOpenNotifs); err != nil || prOpenNotifs != 1 {
		t.Fatalf("expected 1 pr_open notification, got %d", prOpenNotifs)
	}

	// Stale pr_failed MUST NEVER override pr_open -> 409 SUBMISSION_INVALID_STATE
	cbResp = sendInternalSubCallback(t, server.URL, tbID, "pr-callback", cbFailBody, testCallbackSecret, now.Unix(), "nonce_cb_stale_001")
	if cbResp.StatusCode != http.StatusConflict {
		t.Fatalf("stale pr_failed status = %d, want 409", cbResp.StatusCode)
	}
	if _, code := decodeEnvelope(t, cbResp); code != "SUBMISSION_INVALID_STATE" {
		t.Fatalf("stale pr_failed code = %q", code)
	}
}

type attributedTestAsset struct {
	path       string
	title      string
	body       []byte
	collectors []string
}

func buildAttributedBundle(t0 time.Time, assets []attributedTestAsset, store *activationStore) library.PublicReleaseActivation {
	manifestAssets := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		entry := map[string]any{
			"subject": "高等数学", "role": "复习讲义", "title": a.title,
			"publicPath": a.path, "bytes": len(a.body), "sha256": sha256Of(a.body),
		}
		if len(a.collectors) > 0 {
			entry["attribution"] = map[string]any{"collectors": a.collectors}
		}
		manifestAssets = append(manifestAssets, entry)
	}
	manifest, _ := json.Marshal(map[string]any{
		"version": 1, "generatedAt": t0.Format(time.RFC3339),
		"subjects": []map[string]any{{"name": "高等数学", "note": "公开资料", "assets": manifestAssets}},
	})
	manifestDigest := sha256Of(manifest)
	sourceSHA := strings.Repeat("d", 40)
	releaseID := sourceSHA + "-" + manifestDigest[:16]
	receipt, _ := json.Marshal(map[string]any{
		"version": 1, "release_id": releaseID,
		"source":           map[string]any{"repository": "https://github.com/jry21223/HENU-Final-Review.git", "ref": "refs/heads/main", "sha": sourceSHA},
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("e", 64), "tree_sha256": strings.Repeat("f", 64),
		"reviewed_assets": len(assets),
		"slides":          map[string]any{"status": "disabled", "source_slide_assets": 0},
	})
	receiptDigest := sha256Of(receipt)
	emptySlides := sha256Of([]byte("[]\n"))
	emptyIndex := sha256Of([]byte(fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", releaseID)))
	bundle := library.PublicReleaseActivation{
		Version: 1, ReleaseID: releaseID, ManifestJSON: manifest, SealedReceiptJSON: receipt,
		Derived: library.PublicReleaseDerivedArtifacts{ReleaseID: releaseID, SlidesSHA256: emptySlides, IndexSHA256: emptyIndex},
	}
	commitAssets := make([]map[string]any, 0, len(assets))
	for _, a := range assets {
		sha := sha256Of(a.body)
		key := "releases/" + releaseID + "/receipts/" + receiptDigest + "/objects/" + sha + "/" + a.path
		ver := "version-" + sha[:16]
		bundle.Objects = append(bundle.Objects, library.PublicReleaseObject{PublicPath: a.path, ObjectKey: key, ObjectVersionID: ver})
		commitAssets = append(commitAssets, map[string]any{"public_path": a.path, "sha256": sha, "bytes": len(a.body), "object_key": key, "object_version_id": ver})
		store.objects[key] = library.DownloadObjectState{Bytes: int64(len(a.body)), SHA256: sha, Encryption: "AES256", VersionID: ver}
	}
	bundle.ReleaseCommitJSON, _ = json.Marshal(map[string]any{
		"version": 1, "state": "release_committed_not_activated", "release_id": releaseID,
		"receipt_sha256": receiptDigest, "manifest_sha256": manifestDigest,
		"inventory_sha256": strings.Repeat("e", 64), "tree_sha256": strings.Repeat("f", 64),
		"asset_count": len(assets), "assets": commitAssets,
	})
	return bundle
}

func TestActivationReconciliationRollbackSeasonPinningAndLeaderboard(t *testing.T) {
	t0 := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	now := t0
	server, pool, _, _ := newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
		clock:                    &now,
		exposeCatalogAttribution: true,
	})

	// Start cleanly with no active release
	clearPublicCatalog(t, pool)

	userA := uuid.New()
	userB := uuid.New()

	// Create active Season 1 covering [t0-1h, t0+24h)
	season1ID := uuid.New()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO library_contribution_seasons (id, slug, name, starts_at, ends_at, prize_summary, claim_guidance, status, version)
		VALUES ($1, $2, '2026 第一赛季', $3, $4, '奖品一', '私信领奖', 'active', 1)
	`, season1ID, "season-1-"+season1ID.String()[:8], t0.Add(-time.Hour), t0.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	bodyA1 := []byte("%PDF-1.4\nA1-" + uuid.NewString())
	bodyA2 := []byte("%PDF-1.4\nA2-" + uuid.NewString())
	bodyB1 := []byte("%PDF-1.4\nB1-" + uuid.NewString())
	bodyUnapproved := []byte("%PDF-1.4\nUNAPPROVED-" + uuid.NewString())

	insertSub := func(userID uuid.UUID, status, attrMode, displayName string, content []byte, createdAt time.Time) uuid.UUID {
		id := uuid.New()
		h := sha256Of(content)
		if _, err := pool.Exec(context.Background(), `
			INSERT INTO library_submissions (
				id, submitter_user_id, status, subject, material_type, title,
				proposed_filename, original_filename, content_type, byte_size, sha256,
				oss_object_key, attribution_mode, attribution_role, public_display_name,
				source_type, source_note, license_status, no_pii_confirmed, copyright_confirmed,
				version, created_at, updated_at
			) VALUES (
				$1, $2, $3, '高等数学', 'handout', '高数讲义',
				'高数讲义.pdf', '高数讲义.pdf', 'application/pdf', $4, $5,
				$6, $7, 'collector', $8,
				'community-note', '同校整理', 'learning-reference', true, true,
				2, $9, $9
			)
		`, id, userID, status, len(content), h, "submissions/pending/"+id.String()+"/f.pdf", attrMode, displayName, createdAt); err != nil {
			t.Fatal(err)
		}
		return id
	}

	subA1 := insertSub(userA, "pr_open", "named", "老张", bodyA1, t0.Add(-30*time.Minute))
	subA2 := insertSub(userA, "pr_failed", "anonymous", "", bodyA2, t0.Add(-20*time.Minute)) // callback failed, still credited on activation!
	subB1 := insertSub(userB, "pr_creating", "named", "小李", bodyB1, t0.Add(-10*time.Minute)) // callback lost, still credited on activation!
	subUnapproved := insertSub(userB, "pending_review", "named", "小李", bodyUnapproved, t0.Add(-5*time.Minute))

	// Activate Release 1 containing A1 (with historical attribution), A2, B1, and Unapproved's SHA
	store1 := &activationStore{objects: map[string]library.DownloadObjectState{}}
	bundle1 := buildAttributedBundle(t0, []attributedTestAsset{
		{path: "高等数学/复习讲义/a1.pdf", title: "A1讲义.pdf", body: bodyA1, collectors: []string{"历史贡献者甲"}},
		{path: "高等数学/复习讲义/a2.pdf", title: "A2讲义.pdf", body: bodyA2},
		{path: "高等数学/复习讲义/b1.pdf", title: "B1讲义.pdf", body: bodyB1},
		{path: "高等数学/复习讲义/unapproved.pdf", title: "未审讲义.pdf", body: bodyUnapproved},
	}, store1)
	tAct1 := t0.Add(time.Minute)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store1, bundle1, func() time.Time { return tAct1 }); err != nil {
		t.Fatal(err)
	}

	// Verify A1, A2 (pr_failed), B1 (pr_creating) all became published with Season 1 pinned, while Unapproved stayed pending_review!
	for _, id := range []uuid.UUID{subA1, subA2, subB1} {
		var status string
		var pinnedSeason *uuid.UUID
		if err := pool.QueryRow(context.Background(), `SELECT status, season_id FROM library_submissions WHERE id = $1`, id).Scan(&status, &pinnedSeason); err != nil {
			t.Fatal(err)
		}
		if status != "published" || pinnedSeason == nil || *pinnedSeason != season1ID {
			t.Fatalf("submission %s got status=%s season=%v, want published/%s", id, status, pinnedSeason, season1ID)
		}
	}
	var unapprovedStatus string
	var unapprovedEvents int
	_ = pool.QueryRow(context.Background(), `SELECT status FROM library_submissions WHERE id = $1`, subUnapproved).Scan(&unapprovedStatus)
	_ = pool.QueryRow(context.Background(), `SELECT count(*) FROM library_contribution_events WHERE submission_id = $1`, subUnapproved).Scan(&unapprovedEvents)
	if unapprovedStatus != "pending_review" || unapprovedEvents != 0 {
		t.Fatalf("unapproved submission was touched: status=%s events=%d", unapprovedStatus, unapprovedEvents)
	}

	// Verify append-only trigger on library_contribution_events
	if _, err := pool.Exec(context.Background(), `DELETE FROM library_contribution_events WHERE submission_id = $1`, subA1); err == nil {
		t.Fatal("append-only library_contribution_events accepted DELETE")
	}

	// Verify catalog surfaces optional attribution
	catResp := sendPortalSub(t, server.URL, http.MethodGet, "/api/v1/public-materials", "", nil, "", now)
	if catResp.StatusCode != http.StatusOK {
		t.Fatalf("catalog status = %d", catResp.StatusCode)
	}
	catEnv, _ := decodeEnvelope(t, catResp)
	catMaterials := catEnv["data"].(map[string]any)["materials"].([]any)
	foundAttr := false
	for _, item := range catMaterials {
		m := item.(map[string]any)
		if m["file_name"] == "a1.pdf" {
			attr, ok := m["attribution"].(map[string]any)
			if !ok || len(attr["collectors"].([]any)) != 1 || attr["collectors"].([]any)[0] != "历史贡献者甲" {
				t.Fatalf("unexpected attribution on a1.pdf: %v", m)
			}
			foundAttr = true
		}
		if m["file_name"] == "a2.pdf" {
			if _, exists := m["attribution"]; exists {
				t.Fatalf("a2.pdf should omit empty attribution, got %v", m["attribution"])
			}
		}
	}
	if !foundAttr {
		t.Fatal("a1.pdf attribution not found in catalog response")
	}

	// Verify Leaderboard: UserA (mixed named + anonymous) MUST appear ONCE as anonymous `匿名同学 #xxxx` with count=2
	lbResp := sendPortalSub(t, server.URL, http.MethodGet, "/api/v1/public-leaderboard", userA.String(), nil, "", now)
	if lbResp.StatusCode != http.StatusOK {
		t.Fatalf("leaderboard status = %d", lbResp.StatusCode)
	}
	lbEnv, _ := decodeEnvelope(t, lbResp)
	lbData := lbEnv["data"].(map[string]any)
	seasonRankings := lbData["season_rankings"].([]any)
	if len(seasonRankings) != 2 {
		t.Fatalf("expected 2 users in season_rankings, got %d: %v", len(seasonRankings), seasonRankings)
	}
	rank1 := seasonRankings[0].(map[string]any)
	if int(rank1["count"].(float64)) != 2 || rank1["is_anonymous"] != true || !strings.HasPrefix(rank1["display_name"].(string), "匿名同学 #") {
		t.Fatalf("mixed named+anon userA privacy rule failed: %v", rank1)
	}
	myRank := lbData["my_rank"].(map[string]any)
	if int(myRank["rank"].(float64)) != 1 || myRank["display_name"] != rank1["display_name"] {
		t.Fatalf("unexpected my_rank: %v", myRank)
	}
	acks := lbData["historical_acknowledgements"].([]any)
	if len(acks) != 1 || acks[0].(map[string]any)["name"] != "历史贡献者甲" {
		t.Fatalf("unexpected historical_acknowledgements: %v", acks)
	}

	// Now end Season 1, activate Season 2, and activate Release 2 removing A2 (rollback/removal)!
	season2ID := uuid.New()
	if _, err := pool.Exec(context.Background(), `UPDATE library_contribution_seasons SET status = 'ended' WHERE id = $1`, season1ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO library_contribution_seasons (id, slug, name, starts_at, ends_at, status, version)
		VALUES ($1, $2, '2026 第二赛季', $3, $4, 'active', 1)
	`, season2ID, "season-2-"+season2ID.String()[:8], t0.Add(25*time.Hour), t0.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}

	store2 := &activationStore{objects: map[string]library.DownloadObjectState{}}
	bundle2 := buildAttributedBundle(t0, []attributedTestAsset{
		{path: "高等数学/复习讲义/a1.pdf", title: "A1讲义.pdf", body: bodyA1, collectors: []string{"历史贡献者甲"}},
		{path: "高等数学/复习讲义/b1.pdf", title: "B1讲义.pdf", body: bodyB1},
	}, store2)
	tAct2 := t0.Add(26 * time.Hour)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store2, bundle2, func() time.Time { return tAct2 }); err != nil {
		t.Fatal(err)
	}

	// Verify A2 got -1 (removed_after_publish) pinned to Season 1 (NOT Season 2!)
	var reversalSeason uuid.UUID
	var reversalReason string
	if err := pool.QueryRow(context.Background(), `
		SELECT season_id, reason FROM library_contribution_events
		WHERE submission_id = $1 AND delta = -1
	`, subA2).Scan(&reversalSeason, &reversalReason); err != nil {
		t.Fatal(err)
	}
	if reversalSeason != season1ID || reversalReason != "removed_after_publish" {
		t.Fatalf("reversal pinned wrong season/reason: %s/%s", reversalSeason, reversalReason)
	}

	// With A2 reversed (net=0), UserA only has named A1 net-credited -> all-time shows UserA as named "老张" (count=1)
	lbResp2 := sendPortalSub(t, server.URL, http.MethodGet, "/api/v1/public-leaderboard", "", nil, "", now)
	lbEnv2, _ := decodeEnvelope(t, lbResp2)
	allTime2 := lbEnv2["data"].(map[string]any)["all_time_rankings"].([]any)
	foundNamedUserA := false
	for _, entry := range allTime2 {
		m := entry.(map[string]any)
		if m["display_name"] == "老张" && m["is_anonymous"] == false && int(m["count"].(float64)) == 1 {
			foundNamedUserA = true
		}
	}
	if !foundNamedUserA {
		t.Fatalf("expected userA to display named 老张 after anonymous A2 reversal, got %v", allTime2)
	}

	// Re-activate Release 1 (restoring A2) -> appends +1 (republished) pinned to Season 1, NO duplicate published notification!
	tAct3 := t0.Add(27 * time.Hour)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store1, bundle1, func() time.Time { return tAct3 }); err != nil {
		t.Fatal(err)
	}
	var repubSeason uuid.UUID
	var repubCount int
	if err := pool.QueryRow(context.Background(), `
		SELECT season_id, count(*) FROM library_contribution_events
		WHERE submission_id = $1 AND reason = 'republished' AND delta = 1
		GROUP BY season_id
	`, subA2).Scan(&repubSeason, &repubCount); err != nil {
		t.Fatal(err)
	}
	if repubSeason != season1ID || repubCount != 1 {
		t.Fatalf("expected 1 republished event pinned to season1, got %d/%s", repubCount, repubSeason)
	}
	var pubNotifCount int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM library_notification_outbox WHERE source_event_id = $1
	`, "library:submission:"+subA2.String()+":published").Scan(&pubNotifCount); err != nil || pubNotifCount != 1 {
		t.Fatalf("expected exactly 1 submission_published notification after republish, got %d", pubNotifCount)
	}

	// Out-of-order late pr_open and pr_failed callbacks after publication/rollback/restore must be rejected
	// and never enqueue another first-publish or pr_open notification.
	lateOpenBody := []byte(`{"outcome":"pr_open","github_pr_number":99,"github_pr_url":"https://github.com/jry21223/HENU-Final-Review/pull/99","github_branch":"submission/late"}`)
	lateOpenResp := sendInternalSubCallback(t, server.URL, subB1.String(), "pr-callback", lateOpenBody, testCallbackSecret, now.Unix(), "nonce_late_open_pub_001")
	if lateOpenResp.StatusCode != http.StatusConflict {
		t.Fatalf("late pr_open after published status = %d, want 409", lateOpenResp.StatusCode)
	}
	lateFailBody := []byte(`{"outcome":"pr_failed","pr_error":"late out-of-order failure"}`)
	lateFailResp := sendInternalSubCallback(t, server.URL, subA2.String(), "pr-callback", lateFailBody, testCallbackSecret, now.Unix(), "nonce_late_fail_pub_001")
	if lateFailResp.StatusCode != http.StatusConflict {
		t.Fatalf("late pr_failed after published status = %d, want 409", lateFailResp.StatusCode)
	}
	var b1PubNotifCount int
	if err := pool.QueryRow(context.Background(), `
		SELECT count(*) FROM library_notification_outbox WHERE source_event_id = $1
	`, "library:submission:"+subB1.String()+":published").Scan(&b1PubNotifCount); err != nil || b1PubNotifCount != 1 {
		t.Fatalf("expected exactly 1 submission_published notification for subB1 after late callbacks, got %d", b1PubNotifCount)
	}
}

func TestNotificationOutboxDeliverySigningAndRetry(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	_, pool, _, _ := newSubmissionTestEnv(t, &now, nil)

	const (
		notifyClientID = "library-internal-notify"
		notifyKeyID    = "notify-key-1"
		notifySecret   = "isolated-internal-notify-secret-32bytes"
	)

	var mu sync.Mutex
	calls := 0
	mockAP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/internal/notifications" {
			t.Errorf("unexpected notify request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("X-Actor-User-Id") != "" {
			t.Errorf("internal notify must not send X-Actor-User-Id")
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != notifyClientID || pass != notifySecret || r.Header.Get("X-Service-Id") != notifyClientID || r.Header.Get("X-Key-Id") != notifyKeyID {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get("X-Timestamp")
		nonce := r.Header.Get("X-Nonce")
		if decoded, err := base64.RawURLEncoding.DecodeString(nonce); err != nil || len(decoded) != 24 {
			t.Errorf("invalid 24-byte base64url nonce: %q", nonce)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{http.MethodPost, "/api/v1/internal/notifications", ts, nonce, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(notifySecret))
		_, _ = mac.Write([]byte(canonical))
		wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(r.Header.Get("X-Signature")), []byte(wantSig)) {
			t.Errorf("signature mismatch: got %q want %q", r.Header.Get("X-Signature"), wantSig)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		mu.Lock()
		calls++
		curCall := calls
		mu.Unlock()
		if curCall == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if curCall == 2 {
			w.WriteHeader(http.StatusCreated)
			return
		}
		w.WriteHeader(http.StatusOK) // idempotent replay status 200
	}))
	defer mockAP.Close()

	// Seed 2 pending outbox rows
	ev1 := "library:test:outbox:" + uuid.NewString()
	ev2 := "library:test:outbox:" + uuid.NewString()
	for _, ev := range []string{ev1, ev2} {
		if _, err := pool.Exec(context.Background(), `
			INSERT INTO library_notification_outbox (id, source_event_id, user_id, kind, title, body, action_href, next_attempt_at)
			VALUES ($1, $2, $3, 'submission_published', '资料投稿已正式上架', '测试通知', '/library', $4)
		`, uuid.New(), ev, uuid.New(), now.Add(-time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	cfg := library.InternalNotifyConfig{
		URL:      mockAP.URL + "/api/v1/internal/notifications",
		ClientID: notifyClientID,
		KeyID:    notifyKeyID,
		Secret:   notifySecret,
	}

	// First flush: row 1 gets 503 (backed off), row 2 gets 201 (delivered).
	delivered, err := library.FlushNotificationOutboxOnce(context.Background(), pool, cfg, func() time.Time { return now })
	if err != nil || delivered != 1 {
		t.Fatalf("first flush delivered=%d err=%v, want 1/nil", delivered, err)
	}

	// Immediate second flush before backoff expires delivers 0
	delivered, err = library.FlushNotificationOutboxOnce(context.Background(), pool, cfg, func() time.Time { return now.Add(2 * time.Second) })
	if err != nil || delivered != 0 {
		t.Fatalf("backoff flush delivered=%d err=%v, want 0/nil", delivered, err)
	}

	// Flush after backoff expires: row 1 gets 200 (replay) and is marked delivered
	delivered, err = library.FlushNotificationOutboxOnce(context.Background(), pool, cfg, func() time.Time { return now.Add(30 * time.Second) })
	if err != nil || delivered != 1 {
		t.Fatalf("retry flush delivered=%d err=%v, want 1/nil", delivered, err)
	}
}

func TestMigration000007DownUpRoundTripInIsolatedSchema(t *testing.T) {
	// Verify 000007 down and up SQL apply cleanly end-to-end on a fresh temporary schema.
	pool, err := pgxpool.New(context.Background(), envDatabaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	schema := "mig000007_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SET search_path TO public")
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	}()
	if _, err := conn.Exec(ctx, "SET search_path TO "+schema); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"000001_library_adapter.up.sql",
		"000002_public_downloads.up.sql",
		"000003_public_release_activation.up.sql",
		"000004_electronic_textbooks.up.sql",
		"000005_canonical_material_types.up.sql",
		"000006_library_catalog_management.up.sql",
		"000007_library_submissions_and_leaderboard.up.sql",
		"000007_library_submissions_and_leaderboard.down.sql",
		"000007_library_submissions_and_leaderboard.up.sql",
	} {
		sqlBytes, err := os.ReadFile("../db/migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, string(sqlBytes)); err != nil {
			t.Fatalf("apply %s in isolated schema: %v", name, err)
		}
	}
}

func TestCatalogAttributionCompatibilityGateAndLeaderboardSaltFailClosed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)

	// 1. Default ExposeCatalogAttribution=false keeps legacy strict Portal Gateway decoder happy
	// while activation still persists attribution and leaderboard still exposes historical_acknowledgements.
	serverDefault, pool, _, _ := newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
		clock:                    &now,
		exposeCatalogAttribution: false,
	})
	store := &activationStore{objects: map[string]library.DownloadObjectState{}}
	bundle := buildAttributedBundle(now, []attributedTestAsset{
		{path: "高等数学/复习讲义/compat.pdf", title: "兼容性测试讲义.pdf", body: []byte("compat-" + uuid.NewString()), collectors: []string{"历史贡献者兼容"}},
	}, store)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store, bundle, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}

	catResp := sendPortalSub(t, serverDefault.URL, http.MethodGet, "/api/v1/public-materials", "", nil, "", now)
	if catResp.StatusCode != http.StatusOK {
		t.Fatalf("default catalog status = %d, want 200", catResp.StatusCode)
	}
	// Decode with DisallowUnknownFields into a struct WITHOUT Attribution (exact legacy Portal Gateway shape).
	type legacyPublicMaterial struct {
		ID                string `json:"id"`
		Type              string `json:"type"`
		Subject           string `json:"subject"`
		Title             string `json:"title"`
		Role              string `json:"role"`
		FileName          string `json:"file_name"`
		FileSize          int64  `json:"file_size"`
		Downloads         int64  `json:"downloads"`
		DownloadAvailable bool   `json:"download_available"`
	}
	type legacyCatalogEnvelope struct {
		Data struct {
			ReleaseID      *string                `json:"release_id"`
			Materials      []legacyPublicMaterial `json:"materials"`
			MaterialCount  int                    `json:"material_count"`
			DownloadStarts int64                  `json:"download_starts"`
			CountingSince  *string                `json:"counting_since"`
			AsOf           string                 `json:"as_of"`
		} `json:"data"`
		RequestID string `json:"request_id"`
	}
	dec := json.NewDecoder(catResp.Body)
	dec.DisallowUnknownFields()
	var parsed legacyCatalogEnvelope
	if err := dec.Decode(&parsed); err != nil {
		t.Fatalf("legacy strict Portal Gateway decoder rejected default catalog: %v", err)
	}
	catResp.Body.Close()
	if len(parsed.Data.Materials) != 1 {
		t.Fatalf("expected 1 material in default catalog, got %d", len(parsed.Data.Materials))
	}

	// Leaderboard still reads attribution from snapshot for historical_acknowledgements.
	lbResp := sendPortalSub(t, serverDefault.URL, http.MethodGet, "/api/v1/public-leaderboard", "", nil, "", now)
	if lbResp.StatusCode != http.StatusOK {
		t.Fatalf("leaderboard status = %d, want 200", lbResp.StatusCode)
	}
	lbEnv, _ := decodeEnvelope(t, lbResp)
	acks := lbEnv["data"].(map[string]any)["historical_acknowledgements"].([]any)
	if len(acks) != 1 || acks[0].(map[string]any)["name"] != "历史贡献者兼容" {
		t.Fatalf("expected historical_acknowledgements from snapshot even when catalog attribution is off, got %v", acks)
	}

	// 2. ExposeCatalogAttribution=true includes attribution on catalog materials.
	serverExposed, _, _, _ := newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
		clock:                    &now,
		exposeCatalogAttribution: true,
	})
	catExposedResp := sendPortalSub(t, serverExposed.URL, http.MethodGet, "/api/v1/public-materials", "", nil, "", now)
	if catExposedResp.StatusCode != http.StatusOK {
		t.Fatalf("exposed catalog status = %d, want 200", catExposedResp.StatusCode)
	}
	catExposedEnv, _ := decodeEnvelope(t, catExposedResp)
	mats := catExposedEnv["data"].(map[string]any)["materials"].([]any)
	if mats[0].(map[string]any)["attribution"] == nil {
		t.Fatalf("expected attribution when ExposeCatalogAttribution=true, got %v", mats[0])
	}

	// 3. Missing or short LeaderboardSalt fails closed with 503 DEPENDENCY_UNAVAILABLE (Finding 3).
	for _, badSalt := range []string{"", "short-salt-under-32-bytes"} {
		s := badSalt
		srvBadSalt, _, _, _ := newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
			clock:           &now,
			leaderboardSalt: &s,
		})
		resp := sendPortalSub(t, srvBadSalt.URL, http.MethodGet, "/api/v1/public-leaderboard", "", nil, "", now)
		if resp.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("salt=%q status = %d, want 503", badSalt, resp.StatusCode)
		}
		if _, code := decodeEnvelope(t, resp); code != "DEPENDENCY_UNAVAILABLE" {
			t.Fatalf("salt=%q code = %q, want DEPENDENCY_UNAVAILABLE", badSalt, code)
		}
	}
}

func TestDuplicateConsistencyAcrossPRFailedAndRemovedPublished(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, subStore, dispatcher := newSubmissionTestEnv(t, &now, nil)

	studentA := uuid.NewString()
	studentB := uuid.NewString()
	reviewer := uuid.NewString()
	fileBytes := []byte("dup-consistency-pdf-" + uuid.NewString())
	sum := sha256.Sum256(fileBytes)
	fileHash := hex.EncodeToString(sum[:])

	seasonID := uuid.New()
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO library_contribution_seasons (id, slug, name, starts_at, ends_at, status, version)
		VALUES ($1, $2, '去重一致性测试赛季', $3, $4, 'active', 1)
	`, seasonID, "dup-season-"+seasonID.String()[:8], now.Add(-time.Hour), now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	makeIntent := func(title string) []byte {
		b, _ := json.Marshal(map[string]any{
			"subject":             "计算机网络",
			"material_type":       "handout",
			"title":               title,
			"original_filename":   "net.pdf",
			"content_type":        "application/pdf",
			"byte_size":           len(fileBytes),
			"sha256":              fileHash,
			"attribution_mode":    "named",
			"attribution_role":    "collector",
			"public_display_name": "小陈",
			"source_type":         "student-recall",
			"source_note":         "同校整理，无隐私。",
			"license_status":      "learning-reference",
			"no_pii_confirmed":    true,
			"copyright_confirmed": true,
		})
		return b
	}

	// Both A and B create uploading intents before either finalizes.
	respA := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentA, makeIntent("网络复习A"), "idem-dup-a-1", now)
	if respA.StatusCode != http.StatusCreated {
		t.Fatalf("intent A status = %d", respA.StatusCode)
	}
	envA, _ := decodeEnvelope(t, respA)
	subID_A := envA["data"].(map[string]any)["submission"].(map[string]any)["id"].(string)
	urlA := envA["data"].(map[string]any)["upload_url"].(string)
	keyA := urlA[strings.Index(urlA, "submissions/pending/"):strings.Index(urlA, "?")]

	respB := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", studentB, makeIntent("网络复习B"), "idem-dup-b-1", now)
	if respB.StatusCode != http.StatusCreated {
		t.Fatalf("intent B status = %d", respB.StatusCode)
	}
	envB, _ := decodeEnvelope(t, respB)
	subID_B := envB["data"].(map[string]any)["submission"].(map[string]any)["id"].(string)
	urlB := envB["data"].(map[string]any)["upload_url"].(string)
	keyB := urlB[strings.Index(urlB, "submissions/pending/"):strings.Index(urlB, "?")]

	subStore.putObject(keyA, fileBytes)
	subStore.putObject(keyB, fileBytes)
	finBody, _ := json.Marshal(map[string]any{"sha256": fileHash, "byte_size": len(fileBytes)})

	// A finalizes -> pending_review; approve with failing dispatch -> pr_failed.
	finA := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID_A+"/finalize", studentA, finBody, "idem-dup-fin-a", now)
	if finA.StatusCode != http.StatusOK {
		t.Fatalf("finalize A status = %d", finA.StatusCode)
	}
	finA.Body.Close()

	dispatcher.err = errors.New("github unavailable")
	appBody, _ := json.Marshal(map[string]any{"version": 2})
	appResp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID_A+"/approve", appBody, "idem-dup-app-a", now)
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve A status = %d", appResp.StatusCode)
	}
	appEnv, _ := decodeEnvelope(t, appResp)
	if appEnv["data"].(map[string]any)["status"] != "pr_failed" {
		t.Fatalf("expected pr_failed, got %v", appEnv["data"].(map[string]any)["status"])
	}

	// While A is pr_failed: B's finalize AND any new upload-intent MUST fail with 409 SUBMISSION_DUPLICATE_MATERIAL!
	finB := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID_B+"/finalize", studentB, finBody, "idem-dup-fin-b", now)
	if finB.StatusCode != http.StatusConflict {
		t.Fatalf("finalize B while A is pr_failed status = %d, want 409", finB.StatusCode)
	}
	if _, code := decodeEnvelope(t, finB); code != "SUBMISSION_DUPLICATE_MATERIAL" {
		t.Fatalf("finalize B code = %q, want SUBMISSION_DUPLICATE_MATERIAL", code)
	}

	intentC := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntent("网络复习C"), "idem-dup-c-1", now)
	if intentC.StatusCode != http.StatusConflict {
		t.Fatalf("upload-intent C while A is pr_failed status = %d, want 409", intentC.StatusCode)
	}
	if _, code := decodeEnvelope(t, intentC); code != "SUBMISSION_DUPLICATE_MATERIAL" {
		t.Fatalf("upload-intent C code = %q, want SUBMISSION_DUPLICATE_MATERIAL", code)
	}

	// Activate release containing fileBytes -> A is published and credited (+1).
	store1 := &activationStore{objects: map[string]library.DownloadObjectState{}}
	bundle1 := buildAttributedBundle(now, []attributedTestAsset{
		{path: "高等数学/复习讲义/net.pdf", title: "网络复习A.pdf", body: fileBytes},
	}, store1)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store1, bundle1, func() time.Time { return now.Add(time.Minute) }); err != nil {
		t.Fatal(err)
	}

	// Next release removes fileBytes -> A gets -1 removed_after_publish (net=0, status still published).
	store2 := &activationStore{objects: map[string]library.DownloadObjectState{}}
	bundle2 := buildAttributedBundle(now, []attributedTestAsset{
		{path: "高等数学/复习讲义/other.pdf", title: "其他讲义.pdf", body: []byte("other-" + uuid.NewString())},
	}, store2)
	if _, err := library.ActivatePublicRelease(context.Background(), pool, store2, bundle2, func() time.Time { return now.Add(2 * time.Minute) }); err != nil {
		t.Fatal(err)
	}

	// While fileBytes is removed (A is published with net=0), B still cannot re-submit same sha256!
	intentD := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), makeIntent("网络复习D"), "idem-dup-d-1", now)
	if intentD.StatusCode != http.StatusConflict {
		t.Fatalf("upload-intent D after removal status = %d, want 409", intentD.StatusCode)
	}
	if _, code := decodeEnvelope(t, intentD); code != "SUBMISSION_DUPLICATE_MATERIAL" {
		t.Fatalf("upload-intent D code = %q, want SUBMISSION_DUPLICATE_MATERIAL", code)
	}
}

func TestDispatchFailureDetachedContextAndNoStalePRCreating(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, subStore, dispatcher := newSubmissionTestEnv(t, &now, nil)

	student := uuid.NewString()
	reviewer := uuid.NewString()
	fileBytes := []byte("detached-ctx-pdf-" + uuid.NewString())
	sum := sha256.Sum256(fileBytes)
	fileHash := hex.EncodeToString(sum[:])

	intentBody, _ := json.Marshal(map[string]any{
		"subject":             "操作系统",
		"material_type":       "handout",
		"title":               "OS 讲义",
		"original_filename":   "os.pdf",
		"content_type":        "application/pdf",
		"byte_size":           len(fileBytes),
		"sha256":              fileHash,
		"attribution_mode":    "anonymous",
		"attribution_role":    "collector",
		"source_type":         "student-recall",
		"source_note":         "同校整理，无隐私。",
		"license_status":      "learning-reference",
		"no_pii_confirmed":    true,
		"copyright_confirmed": true,
	})
	resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, intentBody, "idem-det-1", now)
	env, _ := decodeEnvelope(t, resp)
	subID := env["data"].(map[string]any)["submission"].(map[string]any)["id"].(string)
	u := env["data"].(map[string]any)["upload_url"].(string)
	key := u[strings.Index(u, "submissions/pending/"):strings.Index(u, "?")]
	subStore.putObject(key, fileBytes)
	finBody, _ := json.Marshal(map[string]any{"sha256": fileHash, "byte_size": len(fileBytes)})
	finResp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", student, finBody, "idem-det-fin", now)
	if finResp.StatusCode != http.StatusOK {
		t.Fatalf("finalize status = %d", finResp.StatusCode)
	}
	finResp.Body.Close()

	// Cancel the HTTP client request context mid-dispatch, then fail dispatch:
	// the detached context must remain alive and persist status=pr_failed cleanly.
	reqCtx, cancelReq := context.WithCancel(context.Background())
	dispatchDone := make(chan error, 1)
	dispatcher.onDispatch = func(ctx context.Context) error {
		cancelReq()
		time.Sleep(50 * time.Millisecond)
		if ctx.Err() != nil {
			dispatchDone <- fmt.Errorf("dispatch context was cancelled by client disconnect: %v", ctx.Err())
		} else {
			dispatchDone <- nil
		}
		return errors.New("upstream github timeout")
	}

	appBody, _ := json.Marshal(map[string]any{"version": 2})
	appPath := "/api/v1/console/submissions/" + subID + "/approve"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, server.URL+appPath, bytes.NewReader(appBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("console-gateway", serviceSecret)
	req.Header.Set("X-Service-Id", "console-gateway")
	req.Header.Set("X-Key-Id", "active")
	req.Header.Set("X-Actor-User-Id", reviewer)
	req.Header.Set("X-Permission-Code", "library.review")
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "library")
	req.Header.Set("Idempotency-Key", "idem-det-app")
	ts := strconv.FormatInt(now.UTC().Unix(), 10)
	nonce := base64.RawURLEncoding.EncodeToString([]byte(uuid.NewString()[:24]))
	bodyDigest := sha256.Sum256(appBody)
	canonical := strings.Join([]string{http.MethodPost, appPath, ts, nonce, hex.EncodeToString(bodyDigest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(serviceSecret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))

	if _, doErr := http.DefaultClient.Do(req); doErr == nil {
		t.Log("client received response before cancel propagated")
	}
	if ctxErr := <-dispatchDone; ctxErr != nil {
		t.Fatal(ctxErr)
	}

	// Poll briefly for the detached DB write to finish committing pr_failed.
	var status string
	var prErr *string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if err := pool.QueryRow(context.Background(), `SELECT status, pr_error FROM library_submissions WHERE id = $1`, subID).Scan(&status, &prErr); err == nil && status == "pr_failed" {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if status != "pr_failed" || prErr == nil || !strings.Contains(*prErr, "upstream github timeout") {
		t.Fatalf("expected detached failure write to persist pr_failed, got status=%q pr_error=%v", status, prErr)
	}
}

func TestSubmissionValidationControlCharsRuneLengthsAndSubjectPath(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, subStore, _ := newSubmissionTestEnv(t, &now, &library.SubmissionRateLimitConfig{
		UploadIntentLimit:  5,
		UploadIntentWindow: time.Hour,
		FinalizeLimit:      5,
		FinalizeWindow:     time.Hour,
	})
	student := uuid.NewString()
	reviewer := uuid.NewString()
	manager := uuid.NewString()
	fileBytes := []byte("validation-pdf-" + uuid.NewString())
	sum := sha256.Sum256(fileBytes)
	fileHash := hex.EncodeToString(sum[:])

	makeIntent := func(overrides map[string]any) []byte {
		m := map[string]any{
			"subject":             "高等数学",
			"material_type":       "handout",
			"title":               "复习讲义",
			"original_filename":   "math.pdf",
			"content_type":        "application/pdf",
			"byte_size":           len(fileBytes),
			"sha256":              fileHash,
			"attribution_mode":    "anonymous",
			"attribution_role":    "collector",
			"source_type":         "student-recall",
			"source_note":         "同校整理，无隐私。",
			"license_status":      "learning-reference",
			"no_pii_confirmed":    true,
			"copyright_confirmed": true,
		}
		for k, v := range overrides {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		return b
	}

	assertPortalErr := func(label string, overrides map[string]any, wantCode string, wantSubstr string) {
		t.Helper()
		resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, makeIntent(overrides), "idem-val-"+uuid.NewString()[:12], now)
		if resp.StatusCode != http.StatusBadRequest {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			t.Fatalf("%s: status = %d, want 400; body=%s", label, resp.StatusCode, body)
		}
		env, code := decodeEnvelope(t, resp)
		if code != wantCode {
			t.Fatalf("%s: code = %q, want %q", label, code, wantCode)
		}
		msg, _ := env["error"].(map[string]any)["message"].(string)
		if strings.Contains(msg, "控制字符") {
			t.Fatalf("%s: Portal copy must not contain jargon '控制字符', got %q", label, msg)
		}
		if wantSubstr != "" && !strings.Contains(msg, wantSubstr) {
			t.Fatalf("%s: message %q missing expected phrase %q", label, msg, wantSubstr)
		}
	}

	// Finding 14: wrong extension uses SUBMISSION_EXTENSION_NOT_ALLOWED with original message only.
	assertPortalErr("wrong-ext", map[string]any{"original_filename": "malware.exe"}, "SUBMISSION_EXTENSION_NOT_ALLOWED", "仅支持 pdf、pptx、ppt、docx、md、txt、zip 格式文件")

	// Finding 7, 12, 13, 14: bad/overlong/unsafe/control-char filenames get INVALID_REQUEST (NOT SUBMISSION_EXTENSION_NOT_ALLOWED).
	badFilenames := []string{
		"bad\x00name.pdf",
		"bad\x7fname.pdf",
		"notes..v1.pdf",
		"a:b.pdf",
		"a,b.pdf",
		"a?b.pdf",
		"a*b.pdf",
		"a<b.pdf",
		"a|b.pdf",
		`a"b.pdf`,
		"a/b.pdf",
		`a\b.pdf`,
		"复习副本.pdf",
		"未命名.pdf",
		"final_final.pdf",
		"~$temp.pdf",
		strings.Repeat("卷", 84) + ".pdf", // 256 bytes (1 CJK char over 255-byte activation limit)
	}
	for _, fn := range badFilenames {
		assertPortalErr("bad-filename:"+fn, map[string]any{"original_filename": fn}, "INVALID_REQUEST", "重命名")
	}

	// Finding 12 & 13: overlong and upstream-invalid subjects rejected at intake.
	badSubjects := []string{
		"../../.github", "高等数学/上册", `高等数学\上册`, ".hidden", "a..b", ".", "..",
		"数据结构:C语言版", "高数,上", "高数?", "高数*", "高数<1>", "高数>1", "高数|线代", `高数"1"`,
		"数学\x00分析", "数学\x1f分析", "数学\x7f分析",
		".git", ".github", "docs", "scripts", "skills", "tests", ".public-materials-export",
		strings.Repeat("数", 54), // 162 bytes (1 CJK char over 160-byte activation limit)
	}
	for _, subj := range badSubjects {
		assertPortalErr("bad-subject:"+subj, map[string]any{"subject": subj}, "INVALID_REQUEST", "课程名称")
	}

	// Finding 12: 67-char CJK title (201 bytes, 1 char over 200-byte activation limit) rejected at intake.
	assertPortalErr("overlong-title", map[string]any{"title": strings.Repeat("题", 67)}, "INVALID_REQUEST", "资料标题")

	// Finding 7 & 14: NUL/newline in content_type, source_note, display_name return 400 with clean Portal copy.
	assertPortalErr("nul-content-type", map[string]any{"content_type": "application/pdf\x00"}, "INVALID_REQUEST", "")
	assertPortalErr("nul-source-note", map[string]any{"source_note": "合法说明\x00隐藏内容"}, "INVALID_REQUEST", "不要换行")
	assertPortalErr("nl-source-note", map[string]any{"source_note": "合法说明\n第二行"}, "INVALID_REQUEST", "不要换行")
	assertPortalErr("bad-display-name", map[string]any{"attribution_mode": "named", "public_display_name": "小明\x00"}, "SUBMISSION_ATTRIBUTION_INVALID", "实名署名")

	if subStore.putPresignCalls != 0 {
		t.Fatalf("invalid inputs must not presign PUT URLs, got %d calls", subStore.putPresignCalls)
	}

	// Finding 12: longest CJK subject (53 chars = 159 B), title (66 chars = 198 B),
	// and filename (83 chars + .pdf = 253 B) succeed at intake, finalize, approve, AND ActivatePublicRelease!
	maxCJKSubject := strings.Repeat("数", 53)
	maxCJKTitle := strings.Repeat("题", 66)
	maxCJKFile := strings.Repeat("卷", 83) + ".pdf"
	okResp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, makeIntent(map[string]any{
		"subject":           maxCJKSubject,
		"title":             maxCJKTitle,
		"original_filename": maxCJKFile,
	}), "idem-max-cjk-ok-1", now)
	if okResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(okResp.Body)
		okResp.Body.Close()
		t.Fatalf("max CJK subject/title/filename status = %d, want 201; body=%s", okResp.StatusCode, body)
	}
	okEnv, _ := decodeEnvelope(t, okResp)
	subObj := okEnv["data"].(map[string]any)["submission"].(map[string]any)
	subID := subObj["id"].(string)
	if subObj["proposed_filename"] != maxCJKFile {
		t.Fatalf("proposed_filename = %q, want %q", subObj["proposed_filename"], maxCJKFile)
	}
	u := okEnv["data"].(map[string]any)["upload_url"].(string)
	key := u[strings.Index(u, "submissions/pending/"):strings.Index(u, "?")]
	subStore.putObject(key, fileBytes)
	finBody, _ := json.Marshal(map[string]any{"sha256": fileHash, "byte_size": len(fileBytes)})
	finResp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", student, finBody, "idem-max-cjk-fin", now)
	if finResp.StatusCode != http.StatusOK {
		t.Fatalf("finalize max CJK status = %d", finResp.StatusCode)
	}
	finResp.Body.Close()

	// Console approve rejects every Finding 12 over-limit (+1 CJK char) and Finding 13 invalid subject/filename + NUL review_note.
	for _, subj := range badSubjects {
		b, _ := json.Marshal(map[string]any{"version": 2, "subject": subj})
		r := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", b, "idem-app-subj-"+uuid.NewString()[:8], now)
		if r.StatusCode != http.StatusBadRequest {
			r.Body.Close()
			t.Fatalf("approve bad subject %q status = %d, want 400", subj, r.StatusCode)
		}
		r.Body.Close()
	}
	for _, fn := range badFilenames {
		b, _ := json.Marshal(map[string]any{"version": 2, "proposed_filename": fn})
		r := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", b, "idem-app-fn-"+uuid.NewString()[:8], now)
		if r.StatusCode != http.StatusBadRequest {
			r.Body.Close()
			t.Fatalf("approve bad proposed_filename %q status = %d, want 400", fn, r.StatusCode)
		}
		r.Body.Close()
	}
	overlongApproveTitle, _ := json.Marshal(map[string]any{"version": 2, "title": strings.Repeat("题", 67)})
	rt := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", overlongApproveTitle, "idem-app-bad-title", now)
	if rt.StatusCode != http.StatusBadRequest {
		t.Fatalf("approve 67-char CJK title status = %d, want 400", rt.StatusCode)
	}
	rt.Body.Close()

	badApproveNote, _ := json.Marshal(map[string]any{"version": 2, "review_note": "ok\x00bad"})
	r2 := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", badApproveNote, "idem-app-bad-note", now)
	if r2.StatusCode != http.StatusBadRequest {
		t.Fatalf("approve NUL review_note status = %d, want 400", r2.StatusCode)
	}
	r2.Body.Close()

	badRejectNote, _ := json.Marshal(map[string]any{"version": 2, "review_note": "reject\x00bad"})
	r3 := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/reject", badRejectNote, "idem-rej-bad-note", now)
	if r3.StatusCode != http.StatusBadRequest {
		t.Fatalf("reject NUL review_note status = %d, want 400", r3.StatusCode)
	}
	r3.Body.Close()

	// Approve with the exact max CJK values -> succeeds (200) AND ActivatePublicRelease accepts the resulting manifest!
	okApproveBody, _ := json.Marshal(map[string]any{
		"version":           2,
		"subject":           maxCJKSubject,
		"title":             maxCJKTitle,
		"proposed_filename": maxCJKFile,
	})
	okApproveResp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", okApproveBody, "idem-app-max-cjk-ok", now)
	if okApproveResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(okApproveResp.Body)
		okApproveResp.Body.Close()
		t.Fatalf("approve max CJK status = %d, want 200; body=%s", okApproveResp.StatusCode, body)
	}
	okApproveResp.Body.Close()

	// Build a manifest matching upstream ingest-submission.mjs with those exact max CJK values and activate it.
	maxPublicPath := maxCJKSubject + "/复习讲义/" + maxCJKFile
	maxStore := &activationStore{objects: map[string]library.DownloadObjectState{}}
	manifestBytes, _ := json.Marshal(map[string]any{
		"version":     1,
		"generatedAt": now.Format(time.RFC3339),
		"subjects": []map[string]any{{
			"name": maxCJKSubject,
			"note": "公开资料",
			"assets": []map[string]any{{
				"subject":    maxCJKSubject,
				"role":       "复习讲义",
				"title":      maxCJKTitle,
				"publicPath": maxPublicPath,
				"bytes":      len(fileBytes),
				"sha256":     fileHash,
			}},
		}},
	})
	manifestDigest := sha256Of(manifestBytes)
	sourceSHA := strings.Repeat("c", 40)
	releaseID := sourceSHA + "-" + manifestDigest[:16]
	receiptBytes, _ := json.Marshal(map[string]any{
		"version":          1,
		"release_id":       releaseID,
		"source":           map[string]any{"repository": "https://github.com/jry21223/HENU-Final-Review.git", "ref": "refs/heads/main", "sha": sourceSHA},
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("e", 64),
		"tree_sha256":      strings.Repeat("f", 64),
		"reviewed_assets":  1,
		"slides":           map[string]any{"status": "disabled", "source_slide_assets": 0},
	})
	receiptDigest := sha256Of(receiptBytes)
	objKey := "releases/" + releaseID + "/receipts/" + receiptDigest + "/objects/" + fileHash + "/" + maxPublicPath
	objVer := "version-" + fileHash[:16]
	maxStore.objects[objKey] = library.DownloadObjectState{Bytes: int64(len(fileBytes)), SHA256: fileHash, Encryption: "AES256", VersionID: objVer}
	commitBytes, _ := json.Marshal(map[string]any{
		"version":          1,
		"state":            "release_committed_not_activated",
		"release_id":       releaseID,
		"receipt_sha256":   receiptDigest,
		"manifest_sha256":  manifestDigest,
		"inventory_sha256": strings.Repeat("e", 64),
		"tree_sha256":      strings.Repeat("f", 64),
		"asset_count":      1,
		"assets":           []map[string]any{{"public_path": maxPublicPath, "sha256": fileHash, "bytes": len(fileBytes), "object_key": objKey, "object_version_id": objVer}},
	})
	maxBundle := library.PublicReleaseActivation{
		Version:           1,
		ReleaseID:         releaseID,
		ManifestJSON:      manifestBytes,
		SealedReceiptJSON: receiptBytes,
		ReleaseCommitJSON: commitBytes,
		Derived: library.PublicReleaseDerivedArtifacts{
			ReleaseID:    releaseID,
			SlidesSHA256: sha256Of([]byte("[]\n")),
			IndexSHA256:  sha256Of([]byte(fmt.Sprintf("{\n  \"version\": 1,\n  \"release_id\": %q,\n  \"assets\": []\n}\n", releaseID))),
		},
		Objects: []library.PublicReleaseObject{{PublicPath: maxPublicPath, ObjectKey: objKey, ObjectVersionID: objVer}},
	}
	if _, err := library.ActivatePublicRelease(context.Background(), pool, maxStore, maxBundle, func() time.Time { return now.Add(time.Minute) }); err != nil {
		t.Fatalf("ActivatePublicRelease failed for max CJK subject/title/filename accepted by intake+approve: %v", err)
	}

	// Console-only season fields keep rune-based limits: NUL -> 400, 41-char CJK season name -> 201!
	badSeasonBody, _ := json.Marshal(map[string]any{
		"slug":           "bad-season-1",
		"name":           "测试赛季",
		"starts_at":      now.Format(time.RFC3339),
		"ends_at":        now.Add(24 * time.Hour).Format(time.RFC3339),
		"prize_summary":  "奖品\x00说明",
		"claim_guidance": "领取指引",
		"status":         "draft",
	})
	rs1 := sendConsoleSub(t, server.URL, manager, "library.manage", http.MethodPost, "/api/v1/console/contribution-seasons", badSeasonBody, "idem-sea-bad-1", now)
	if rs1.StatusCode != http.StatusBadRequest {
		t.Fatalf("season NUL prize_summary status = %d, want 400", rs1.StatusCode)
	}
	rs1.Body.Close()

	longSeasonBody, _ := json.Marshal(map[string]any{
		"slug":           "rune-season-" + uuid.NewString()[:8],
		"name":           strings.Repeat("季", 41),
		"starts_at":      now.Format(time.RFC3339),
		"ends_at":        now.Add(24 * time.Hour).Format(time.RFC3339),
		"prize_summary":  "奖品说明",
		"claim_guidance": "领取指引",
		"status":         "draft",
	})
	rs2 := sendConsoleSub(t, server.URL, manager, "library.manage", http.MethodPost, "/api/v1/console/contribution-seasons", longSeasonBody, "idem-sea-ok-1", now)
	if rs2.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(rs2.Body)
		rs2.Body.Close()
		t.Fatalf("41-char Chinese season name status = %d, want 201; body=%s", rs2.StatusCode, body)
	}
	rs2Env, _ := decodeEnvelope(t, rs2)
	seasonID := rs2Env["data"].(map[string]any)["id"].(string)

	badPatchBody, _ := json.Marshal(map[string]any{
		"version":        1,
		"claim_guidance": "指引\x00异常",
	})
	rs3 := sendConsoleSub(t, server.URL, manager, "library.manage", http.MethodPatch, "/api/v1/console/contribution-seasons/"+seasonID, badPatchBody, "idem-sea-patch-bad", now)
	if rs3.StatusCode != http.StatusBadRequest {
		t.Fatalf("season patch NUL claim_guidance status = %d, want 400", rs3.StatusCode)
	}
	rs3.Body.Close()
}

func TestAtomicRateLimiterConcurrencyAndRedisFailClosed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, _, _, _ := newSubmissionTestEnv(t, &now, &library.SubmissionRateLimitConfig{
		UploadIntentLimit:  3,
		UploadIntentWindow: time.Hour,
		FinalizeLimit:      10,
		FinalizeWindow:     time.Hour,
	})
	student := uuid.NewString()

	const workers = 12
	var wg sync.WaitGroup
	statuses := make([]int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload := []byte(fmt.Sprintf("concurrent-file-%d-%s", idx, uuid.NewString()))
			sum := sha256.Sum256(payload)
			body, _ := json.Marshal(map[string]any{
				"subject":             "概率论",
				"material_type":       "handout",
				"title":               fmt.Sprintf("并发测试 %d", idx),
				"original_filename":   fmt.Sprintf("p%d.pdf", idx),
				"content_type":        "application/pdf",
				"byte_size":           len(payload),
				"sha256":              hex.EncodeToString(sum[:]),
				"attribution_mode":    "anonymous",
				"attribution_role":    "collector",
				"source_type":         "student-recall",
				"source_note":         "同校整理，无隐私。",
				"license_status":      "learning-reference",
				"no_pii_confirmed":    true,
				"copyright_confirmed": true,
			})
			resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, body, fmt.Sprintf("idem-conc-%d-%s", idx, uuid.NewString()[:8]), now)
			statuses[idx] = resp.StatusCode
			resp.Body.Close()
		}(i)
	}
	wg.Wait()

	created, limited := 0, 0
	for _, st := range statuses {
		switch st {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("unexpected concurrent status: %d (all=%v)", st, statuses)
		}
	}
	if created != 3 || limited != workers-3 {
		t.Fatalf("atomic rate limiter violated: created=%d limited=%d (want 3/%d)", created, limited, workers-3)
	}

	// Dead Redis must fail closed with 503 DEPENDENCY_UNAVAILABLE.
	deadServer, _, _, _ := newSubmissionTestEnvWithOptions(t, submissionTestEnvOpts{
		clock:             &now,
		redisAddrOverride: "127.0.0.1:1",
	})
	payload := []byte("dead-redis-" + uuid.NewString())
	sum := sha256.Sum256(payload)
	body, _ := json.Marshal(map[string]any{
		"subject":             "概率论",
		"material_type":       "handout",
		"title":               "Redis 宕机测试",
		"original_filename":   "down.pdf",
		"content_type":        "application/pdf",
		"byte_size":           len(payload),
		"sha256":              hex.EncodeToString(sum[:]),
		"attribution_mode":    "anonymous",
		"attribution_role":    "collector",
		"source_type":         "student-recall",
		"source_note":         "同校整理，无隐私。",
		"license_status":      "learning-reference",
		"no_pii_confirmed":    true,
		"copyright_confirmed": true,
	})
	deadResp := sendPortalSub(t, deadServer.URL, http.MethodPost, "/api/v1/submissions/upload-intents", uuid.NewString(), body, "idem-dead-redis-1", now)
	if deadResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("dead Redis status = %d, want 503", deadResp.StatusCode)
	}
	deadResp.Body.Close()
}

func TestOSSVersionPinningPreventsOverwriteAttack(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, subStore, dispatcher := newSubmissionTestEnv(t, &now, nil)

	student := uuid.NewString()
	reviewer := uuid.NewString()
	contentV1 := []byte("original-hashed-content-v1-" + uuid.NewString())
	sumV1 := sha256.Sum256(contentV1)
	hashV1 := hex.EncodeToString(sumV1[:])

	intentBody, _ := json.Marshal(map[string]any{
		"subject":             "离散数学",
		"material_type":       "handout",
		"title":               "版本锁定测试",
		"original_filename":   "discrete.pdf",
		"content_type":        "application/pdf",
		"byte_size":           len(contentV1),
		"sha256":              hashV1,
		"attribution_mode":    "anonymous",
		"attribution_role":    "collector",
		"source_type":         "student-recall",
		"source_note":         "同校整理，无隐私。",
		"license_status":      "learning-reference",
		"no_pii_confirmed":    true,
		"copyright_confirmed": true,
	})
	resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, intentBody, "idem-ver-1", now)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("intent status = %d", resp.StatusCode)
	}
	env, _ := decodeEnvelope(t, resp)
	subID := env["data"].(map[string]any)["submission"].(map[string]any)["id"].(string)
	u := env["data"].(map[string]any)["upload_url"].(string)
	key := u[strings.Index(u, "submissions/pending/"):strings.Index(u, "?")]

	// Step 1: Student uploads v1 and finalizes -> oss_version_id is pinned to v1.
	ver1 := subStore.putObject(key, contentV1)
	finBody, _ := json.Marshal(map[string]any{"sha256": hashV1, "byte_size": len(contentV1)})
	finResp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+subID+"/finalize", student, finBody, "idem-ver-fin", now)
	if finResp.StatusCode != http.StatusOK {
		t.Fatalf("finalize status = %d", finResp.StatusCode)
	}
	finResp.Body.Close()

	var storedVersion string
	if err := pool.QueryRow(context.Background(), `SELECT oss_version_id FROM library_submissions WHERE id = $1`, subID).Scan(&storedVersion); err != nil {
		t.Fatal(err)
	}
	if storedVersion != ver1 {
		t.Fatalf("stored oss_version_id = %q, want %q", storedVersion, ver1)
	}

	// Step 2: Student overwrites the same OSS key with a decoy v2 while PUT URL is still valid!
	ver2 := subStore.putObject(key, []byte("decoy-content-v2"))
	if ver2 == ver1 {
		t.Fatal("expected distinct version id for overwrite")
	}

	// Step 3: Reviewer requests download-grant -> MUST be pinned to ver1 (NOT ver2)!
	grantResp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/download-grant", nil, "", now)
	if grantResp.StatusCode != http.StatusCreated {
		t.Fatalf("review grant status = %d, want 201", grantResp.StatusCode)
	}
	grantEnv, _ := decodeEnvelope(t, grantResp)
	reviewURL := grantEnv["data"].(map[string]any)["location"].(string)
	if !strings.Contains(reviewURL, "versionId="+ver1) || strings.Contains(reviewURL, "versionId="+ver2) {
		t.Fatalf("review download URL must pin %s, got %s", ver1, reviewURL)
	}

	// Step 4: Reviewer approves and GHA fetches ingest-payload -> MUST also pin ver1!
	appBody, _ := json.Marshal(map[string]any{"version": 2})
	appResp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+subID+"/approve", appBody, "idem-ver-app", now)
	if appResp.StatusCode != http.StatusOK {
		t.Fatalf("approve status = %d", appResp.StatusCode)
	}
	appResp.Body.Close()

	ingestBody, _ := json.Marshal(map[string]any{"ingest_token": dispatcher.lastToken()})
	ingestResp := sendInternalSubCallback(t, server.URL, subID, "ingest-payload", ingestBody, testCallbackSecret, now.Unix(), "nonce_ver_pin_12345678")
	if ingestResp.StatusCode != http.StatusOK {
		t.Fatalf("ingest-payload status = %d", ingestResp.StatusCode)
	}
	ingestEnv, _ := decodeEnvelope(t, ingestResp)
	ingestURL := ingestEnv["data"].(map[string]any)["download_url"].(string)
	if !strings.Contains(ingestURL, "versionId="+ver1) || strings.Contains(ingestURL, "versionId="+ver2) {
		t.Fatalf("ingest download URL must pin %s, got %s", ver1, ingestURL)
	}
}
