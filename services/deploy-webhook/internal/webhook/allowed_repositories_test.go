package webhook

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

const transferConfig = "jry21223/HENU-Kit-DEV, example-org/HENU-Kit-DEV"

func pushPayload(repository string) map[string]any {
	return map[string]any{
		"ref":        "refs/heads/main",
		"before":     strings.Repeat("1", 40),
		"after":      strings.Repeat("2", 40),
		"repository": map[string]any{"full_name": repository},
	}
}

func TestHandlerAcceptsEveryConfiguredRepositoryDuringTransfer(t *testing.T) {
	for _, repository := range []string{"jry21223/HENU-Kit-DEV", "example-org/HENU-Kit-DEV"} {
		queue := &fakeQueue{}
		handler, err := New(Config{Path: "/webhooks/github", Repository: transferConfig, Branch: "main", Secret: testSecret, MaxBodyBytes: 1024 * 1024}, queue, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		response := deliver(t, handler, "push", "transfer-"+strings.ReplaceAll(repository, "/", "-"), pushPayload(repository), true)
		if response.Code != http.StatusAccepted || len(queue.events) != 1 || queue.events[0].Repository != repository {
			t.Fatalf("%s: status=%d events=%v body=%s", repository, response.Code, queue.events, response.Body)
		}
	}
}

func TestHandlerStillIgnoresUnlistedRepository(t *testing.T) {
	queue := &fakeQueue{}
	handler, err := New(Config{Path: "/webhooks/github", Repository: transferConfig, Branch: "main", Secret: testSecret, MaxBodyBytes: 1024 * 1024}, queue, nil)
	if err != nil {
		t.Fatal(err)
	}
	response := deliver(t, handler, "push", "transfer-other", pushPayload("someone/HENU-Kit-DEV"), true)
	if response.Code != http.StatusAccepted || len(queue.events) != 0 {
		t.Fatalf("status=%d events=%v", response.Code, queue.events)
	}
}

func TestActionsHandlerAcceptsNewOwnerButNotMixedRepositories(t *testing.T) {
	queue := &fakeQueue{}
	handler, err := NewActions(Config{Path: "/webhooks/github", Repository: transferConfig, Branch: "main", Secret: testSecret, MaxBodyBytes: 1024 * 1024}, queue, nil)
	if err != nil {
		t.Fatal(err)
	}
	moved := actionsPayload()
	moved["repository"] = map[string]any{"full_name": "example-org/HENU-Kit-DEV"}
	moved["workflow_run"].(map[string]any)["repository"] = map[string]any{"full_name": "example-org/HENU-Kit-DEV"}
	if response := deliver(t, handler, "workflow_run", "actions-moved", moved, true); response.Code != http.StatusAccepted || len(queue.events) != 1 {
		t.Fatalf("moved: status=%d events=%v body=%s", response.Code, queue.events, response.Body)
	}
	mixed := actionsPayload()
	mixed["workflow_run"].(map[string]any)["repository"] = map[string]any{"full_name": "example-org/HENU-Kit-DEV"}
	if response := deliver(t, handler, "workflow_run", "actions-mixed", mixed, true); response.Code != http.StatusAccepted || len(queue.events) != 1 {
		t.Fatalf("mixed: status=%d events=%v", response.Code, queue.events)
	}
}

func TestNewRejectsMalformedRepositoryList(t *testing.T) {
	for _, value := range []string{"", ",", "jry21223/HENU-Kit-DEV,", "jry21223/HENU-Kit-DEV,owner-only", "a/b/c"} {
		if _, err := New(Config{Path: "/webhooks/github", Repository: value, Branch: "main", Secret: testSecret, MaxBodyBytes: 1024}, &fakeQueue{}, nil); err == nil {
			t.Fatalf("repository list %q accepted", value)
		}
	}
}
