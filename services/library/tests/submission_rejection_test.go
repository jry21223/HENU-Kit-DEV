package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRejectFailedSubmissionAllowsSameFileToBeResubmitted(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, store, dispatcher := newSubmissionTestEnv(t, &now, nil)
	ctx := context.Background()
	student, approver, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString()
	content := []byte("%PDF-1.4\n" + uuid.NewString())
	digest := sha256Of(content)
	intentBody, err := json.Marshal(map[string]any{
		"subject": "数据结构", "material_type": "note", "title": "数据结构复习笔记",
		"original_filename": "notes.pdf", "content_type": "application/pdf",
		"byte_size": len(content), "sha256": digest,
		"attribution_mode": "anonymous", "attribution_role": "author",
		"source_type": "personal-note", "source_note": "个人整理",
		"license_status": "learning-reference", "no_pii_confirmed": true, "copyright_confirmed": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	finalizeBody := []byte(fmt.Sprintf(`{"sha256":%q,"byte_size":%d}`, digest, len(content)))

	expectResponse := func(resp *http.Response, wantStatus int, wantCode string) map[string]any {
		t.Helper()
		env, code := decodeEnvelope(t, resp)
		if resp.StatusCode != wantStatus || code != wantCode {
			t.Fatalf("%s %s: got %d %q (%v), want %d %q", resp.Request.Method, resp.Request.URL.Path,
				resp.StatusCode, code, env, wantStatus, wantCode)
		}
		return env
	}
	upload := func(key string) string {
		t.Helper()
		resp := sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, intentBody, key, now)
		data := expectResponse(resp, http.StatusCreated, "")["data"].(map[string]any)
		id := data["submission"].(map[string]any)["id"].(string)
		store.putObject("submissions/pending/"+id+"/notes.pdf", content)
		resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/"+id+"/finalize", student, finalizeBody, "finalize-"+key, now)
		finalized := expectResponse(resp, http.StatusOK, "")["data"].(map[string]any)
		if finalized["status"] != "pending_review" {
			t.Fatalf("finalized status = %v, want pending_review", finalized["status"])
		}
		return id
	}

	id := upload("upload-original")
	route := "/api/v1/console/submissions/" + id
	dispatcher.err = errors.New("github unavailable")
	resp := sendConsoleSub(t, server.URL, approver, "library.review", http.MethodPost, route+"/approve", []byte(`{"version":2}`), "approve-original", now)
	failed := expectResponse(resp, http.StatusOK, "")["data"].(map[string]any)
	if failed["status"] != "pr_failed" || failed["pr_error"] != "github unavailable" {
		t.Fatalf("approve result = %v, want pr_failed with dispatch error", failed)
	}
	version := int(failed["version"].(float64))

	resp = sendPortalSub(t, server.URL, http.MethodPost, "/api/v1/submissions/upload-intents", student, intentBody, "upload-duplicate", now)
	expectResponse(resp, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL")

	const reason = "请核对资料的公开授权"
	reject := func(permission string, version int, key string) *http.Response {
		t.Helper()
		body := []byte(fmt.Sprintf(`{"version":%d,"review_note":%q}`, version, reason))
		return sendConsoleSub(t, server.URL, reviewer, permission, http.MethodPost, route+"/reject", body, key, now)
	}
	expectResponse(reject("library.read", version, "reject-readonly"), http.StatusForbidden, "PERMISSION_DENIED")
	expectResponse(reject("library.review", version-1, "reject-stale"), http.StatusConflict, "SUBMISSION_VERSION_CONFLICT")

	// Model an earlier approval whose workflow fetched the ingest payload before failing.
	if _, err := pool.Exec(ctx, `
		UPDATE library_submissions
		SET ingest_token_consumed_at = $2, reviewed_at = $2, updated_at = $2
		WHERE id = $1
	`, id, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}

	for _, attempt := range []string{"first", "replay"} {
		rejected := expectResponse(reject("library.review", version, "reject-original"), http.StatusOK, "")["data"].(map[string]any)
		if rejected["status"] != "rejected" || rejected["version"] != float64(version+1) ||
			rejected["review_note"] != reason || rejected["pr_error"] != failed["pr_error"] ||
			rejected["reviewer_user_id"] != reviewer || rejected["reviewed_at"] != now.Format(time.RFC3339) ||
			rejected["updated_at"] != now.Format(time.RFC3339) {
			t.Fatalf("%s rejection response = %v", attempt, rejected)
		}
	}
	var tokenCleared bool
	if err := pool.QueryRow(ctx, `
		SELECT ingest_token_hash IS NULL AND ingest_token_expires_at IS NULL AND ingest_token_consumed_at IS NULL
		FROM library_submissions WHERE id = $1
	`, id).Scan(&tokenCleared); err != nil {
		t.Fatal(err)
	}
	if !tokenCleared {
		t.Fatal("rejected submission retained ingest token state")
	}

	var notificationTitle, notificationBody string
	if err := pool.QueryRow(ctx, `
		SELECT title, body FROM library_notification_outbox
		WHERE source_event_id = $1 AND user_id = $2 AND kind = 'submission_rejected' AND action_href = '/library'
	`, "library:submission:"+id+":rejected", student).Scan(&notificationTitle, &notificationBody); err != nil {
		t.Fatal(err)
	}
	if notificationTitle != "资料投稿已关闭" || !strings.Contains(notificationBody, reason) ||
		!strings.Contains(notificationBody, "未能完成入库") || !strings.Contains(notificationBody, "重新投稿") {
		t.Fatalf("unexpected submitter notification: %q (%q)", notificationTitle, notificationBody)
	}

	nextID := upload("upload-after-rejection")
	if nextID == id {
		t.Fatal("expected a new submission for the same file")
	}

	for _, status := range []string{"uploading", "pr_creating", "pr_open", "published", "rejected", "withdrawn"} {
		t.Run(status, func(t *testing.T) {
			if _, err := pool.Exec(ctx, `UPDATE library_submissions SET status = $2 WHERE id = $1`, nextID, status); err != nil {
				t.Fatal(err)
			}
			resp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost, "/api/v1/console/submissions/"+nextID+"/reject",
				[]byte(`{"version":2,"review_note":"请重新核对"}`), "reject-"+status, now)
			expectResponse(resp, http.StatusConflict, "SUBMISSION_INVALID_STATE")
		})
	}
}

func TestSubmissionRejectionNotificationPunctuation(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	server, pool, _, _ := newSubmissionTestEnv(t, &now, nil)
	student, reviewer := uuid.NewString(), uuid.NewString()
	const pendingBody = "您投稿的《复习笔记》未通过审核：请核对授权。修改后可在资料库重新投稿。"
	const failedBody = "您投稿的《复习笔记》未能完成入库，审核员已关闭这次投稿。原因：请核对授权。您可以在资料库重新投稿。"

	for _, tc := range []struct {
		name, status, reason, wantBody string
	}{
		{"pending_with_punctuation", "pending_review", "请核对授权。", pendingBody},
		{"pending_without_punctuation", "pending_review", "请核对授权", pendingBody},
		{"failed_with_punctuation", "pr_failed", "请核对授权？　;!。", failedBody},
		{"failed_without_punctuation", "pr_failed", "请核对授权", failedBody},
		{"pending_punctuation_only", "pending_review", "。。。", "您投稿的《复习笔记》未通过审核：审核员未提供具体说明。修改后可在资料库重新投稿。"},
		{"failed_punctuation_only", "pr_failed", "。。。", "您投稿的《复习笔记》未能完成入库，审核员已关闭这次投稿。原因：审核员未提供具体说明。您可以在资料库重新投稿。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.NewString()
			_, err := pool.Exec(context.Background(), `
				INSERT INTO library_submissions (
					id, submitter_user_id, status, subject, material_type, title,
					proposed_filename, original_filename, content_type, byte_size, sha256,
					oss_object_key, attribution_mode, attribution_role, source_type,
					source_note, license_status, no_pii_confirmed, copyright_confirmed
				) VALUES (
					$1, $2, $3, '数据结构', 'note', '复习笔记',
					'notes.pdf', 'notes.pdf', 'application/pdf', 1024, $4,
					$5, 'anonymous', 'author', 'personal-note', '个人整理',
					'learning-reference', true, true
				)
			`, id, student, tc.status, sha256Of([]byte(id)), "submissions/pending/"+id+"/notes.pdf")
			if err != nil {
				t.Fatal(err)
			}

			body := []byte(fmt.Sprintf(`{"version":1,"review_note":%q}`, tc.reason))
			resp := sendConsoleSub(t, server.URL, reviewer, "library.review", http.MethodPost,
				"/api/v1/console/submissions/"+id+"/reject", body, "reject-"+tc.name, now)
			env, code := decodeEnvelope(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("reject status = %d, code = %q", resp.StatusCode, code)
			}
			if note := env["data"].(map[string]any)["review_note"]; note != tc.reason {
				t.Fatalf("saved review note = %q, want %q", note, tc.reason)
			}

			var notification string
			if err := pool.QueryRow(context.Background(), `
				SELECT body FROM library_notification_outbox WHERE source_event_id = $1
			`, "library:submission:"+id+":rejected").Scan(&notification); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(notification, "。。") || notification != tc.wantBody {
				t.Fatalf("notification = %q, want %q", notification, tc.wantBody)
			}
		})
	}
}
