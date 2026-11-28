package librarydownload

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPublicMaterialTypesMatchCanonicalPublishedManifestRoles(t *testing.T) {
	base := PublicMaterial{
		ID:                "11111111-1111-4111-8111-111111111111",
		Subject:           "软件工程",
		Title:             "公开资料",
		Role:              "复习讲义",
		FileName:          "软件工程_复习讲义_公开资料.pdf",
		FileSize:          1,
		DownloadAvailable: true,
	}
	for _, materialType := range []string{"handout", "exam", "slides", "exercise", "answer", "note", "textbook"} {
		material := base
		material.Type = materialType
		if !validPublicMaterial(material) {
			t.Fatalf("canonical material type %q was rejected", materialType)
		}
	}
	for _, materialType := range []string{"mock", "path", "lab", "courseware", "electronic_textbook", ""} {
		material := base
		material.Type = materialType
		if validPublicMaterial(material) {
			t.Fatalf("unsupported material type %q was accepted", materialType)
		}
	}
}

func TestPublicMaterialAttributionValidation(t *testing.T) {
	base := PublicMaterial{
		ID:                "11111111-1111-4111-8111-111111111111",
		Type:              "note",
		Subject:           "软件工程",
		Title:             "公开资料",
		Role:              "笔记总结",
		FileName:          "软件工程_笔记总结_公开资料.pdf",
		FileSize:          1,
		DownloadAvailable: true,
	}

	validCases := []*MaterialAttribution{
		nil,
		{},
		{Authors: []string{"河大同学"}, Collectors: []string{"学习小组"}},
		{Authors: makeFilledSlice("作者", 20), Collectors: makeFilledSlice(strings.Repeat("名", 80), 20)},
	}
	for idx, attr := range validCases {
		m := base
		m.Attribution = attr
		if !validPublicMaterial(m) {
			t.Fatalf("valid attribution case %d was rejected: %#v", idx, attr)
		}
	}

	invalidCases := []*MaterialAttribution{
		{Authors: makeFilledSlice("作者", 21)},
		{Collectors: makeFilledSlice("收集", 21)},
		{Authors: []string{""}},
		{Authors: []string{" 带空格"}},
		{Collectors: []string{"带空格 "}},
		{Authors: []string{strings.Repeat("a", 81)}},
		{Collectors: []string{strings.Repeat("名", 81)}},
		{Authors: []string{"含换行\n名字"}},
		{Collectors: []string{"含控制\x00字符"}},
	}
	for idx, attr := range invalidCases {
		m := base
		m.Attribution = attr
		if validPublicMaterial(m) {
			t.Fatalf("invalid attribution case %d was accepted: %#v", idx, attr)
		}
	}
}

func makeFilledSlice(val string, n int) []string {
	out := make([]string, n)
	for i := range n {
		out[i] = val
	}
	return out
}

func TestSubmissionClientUsesFiveLineCanonicalSignatureAndFinalizeTimeout(t *testing.T) {
	const secret = "library-download-gateway-secret-at-least-32-bytes"
	const actorID = "11111111-1111-4111-8111-111111111111"
	const submissionID = "22222222-2222-4222-8222-222222222222"

	verifyFiveLine := func(t *testing.T, r *http.Request) []byte {
		t.Helper()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		sum := sha256.Sum256(body)
		canonical := strings.Join([]string{
			r.Method,
			r.URL.RequestURI(),
			r.Header.Get("X-Timestamp"),
			r.Header.Get("X-Nonce"),
			hex.EncodeToString(sum[:]),
		}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(canonical))
		wantSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if gotSig := r.Header.Get("X-Signature"); gotSig != wantSig {
			t.Fatalf("signature mismatch on %s %s: got %q want 5-line %q", r.Method, r.URL.RequestURI(), gotSig, wantSig)
		}
		return body
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		verifyFiveLine(t, r)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/public-leaderboard":
			if got := r.Header.Get("X-Actor-User-Id"); got != actorID {
				t.Fatalf("leaderboard X-Actor-User-Id = %q, want %q", got, actorID)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"season": nil}, "request_id": "req_lb"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/submissions/"+submissionID+"/finalize":
			// Exceed the client's short default timeout (50ms) to prove finalize bumps it.
			time.Sleep(120 * time.Millisecond)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": submissionID, "status": "pending_review"}, "request_id": "req_fin"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/submissions/upload-intents":
			w.Header().Set("Retry-After", "42")
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":      map[string]string{"code": "SUBMISSION_RATE_LIMITED", "message": "请求过于频繁，请稍后再试"},
				"request_id": "req_rl",
			})
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.RequestURI())
		}
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "portal-gateway-library-download", secret, "key-1")
	if err != nil {
		t.Fatal(err)
	}
	client.httpClient.Timeout = 50 * time.Millisecond

	if _, err := client.Leaderboard(context.Background(), actorID, "req_test_lb"); err != nil {
		t.Fatalf("Leaderboard: %v", err)
	}
	if _, err := client.FinalizeSubmission(context.Background(), actorID, submissionID, "req_test_fin", "idem-finalize-1234", []byte(`{"sha256":"`+strings.Repeat("a", 64)+`","byte_size":10}`)); err != nil {
		t.Fatalf("FinalizeSubmission should use extended timeout: %v", err)
	}
	_, err = client.CreateSubmissionUploadIntent(context.Background(), actorID, "req_test_rl", "idem-upload-1234", []byte(`{"subject":"高数"}`))
	var upstream *UpstreamError
	if !errors.As(err, &upstream) || upstream.StatusCode != http.StatusTooManyRequests || upstream.Code != "SUBMISSION_RATE_LIMITED" || upstream.RetryAfter != "42" {
		t.Fatalf("expected 429 UpstreamError with Retry-After=42, got %#v (%v)", upstream, err)
	}
}
