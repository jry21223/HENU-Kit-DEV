package library

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// WorkflowDispatcher triggers upstream GitHub Actions submission ingestion
// passing only canonical submission_id and one-time ingest_token.
type WorkflowDispatcher interface {
	DispatchSubmissionIngest(ctx context.Context, submissionID, ingestToken string) error
}

type GitHubWorkflowDispatcherConfig struct {
	APIBase      string
	Repo         string
	WorkflowFile string
	Ref          string
	Token        string
	HTTPClient   *http.Client
}

type GitHubWorkflowDispatcher struct {
	apiBase      string
	repo         string
	workflowFile string
	ref          string
	token        string
	httpClient   *http.Client
}

func NewGitHubWorkflowDispatcher(cfg GitHubWorkflowDispatcherConfig) *GitHubWorkflowDispatcher {
	apiBase := strings.TrimRight(strings.TrimSpace(cfg.APIBase), "/")
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	repo := strings.TrimSpace(cfg.Repo)
	if repo == "" {
		repo = "jry21223/HENU-Final-Review"
	}
	workflowFile := strings.TrimSpace(cfg.WorkflowFile)
	if workflowFile == "" {
		workflowFile = "ingest-submission.yml"
	}
	ref := strings.TrimSpace(cfg.Ref)
	if ref == "" {
		ref = "main"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &GitHubWorkflowDispatcher{
		apiBase:      apiBase,
		repo:         repo,
		workflowFile: workflowFile,
		ref:          ref,
		token:        strings.TrimSpace(cfg.Token),
		httpClient:   client,
	}
}

func (d *GitHubWorkflowDispatcher) DispatchSubmissionIngest(ctx context.Context, submissionID, ingestToken string) error {
	if d == nil || d.token == "" {
		return errors.New("github workflow dispatch is not configured")
	}
	endpoint := fmt.Sprintf("%s/repos/%s/actions/workflows/%s/dispatches", d.apiBase, d.repo, d.workflowFile)
	payload, err := json.Marshal(map[string]any{
		"ref": d.ref,
		"inputs": map[string]string{
			"submission_id": submissionID,
			"ingest_token":  ingestToken,
		},
	})
	if err != nil {
		return errors.New("failed to encode workflow dispatch payload")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("failed to build workflow dispatch request")
	}
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return errors.New("workflow dispatch request failed")
	}
	defer resp.Body.Close()
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("workflow dispatch returned HTTP %d", resp.StatusCode)
	}
	return nil
}
