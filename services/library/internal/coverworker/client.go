package coverworker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	ErrNodeRevoked      = errors.New("worker node has been revoked")
	ErrNodeIneligible   = errors.New("worker node is not currently eligible")
	ErrRouteNotActive   = errors.New("cover route is not active")
	ErrSourceTooLarge   = errors.New("source object exceeds max allowed bytes")
	ErrUnexpectedStatus = errors.New("unexpected HTTP response status")
)

type SourceGrant struct {
	Method          string `json:"method"`
	Location        string `json:"location"`
	ExpiresAt       string `json:"expires_at"`
	ObjectVersionID string `json:"object_version_id"`
	ByteSize        int64  `json:"byte_size"`
}

type StagingUpload struct {
	ObjectKey string            `json:"object_key"`
	Method    string            `json:"method"`
	Location  string            `json:"location"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt string            `json:"expires_at"`
}

type ClaimedTask struct {
	TaskID          string        `json:"task_id"`
	Attempt         int           `json:"attempt"`
	LeaseToken      string        `json:"lease_token"`
	LeaseUntil      string        `json:"lease_until"`
	RouteGeneration int           `json:"route_generation"`
	SourceSHA256    string        `json:"source_sha256"`
	RenderVersion   string        `json:"render_version"`
	SourceGrant     SourceGrant   `json:"source_grant"`
	StagingUpload   StagingUpload `json:"staging_upload"`
}

type CommitRequest struct {
	NodeID                 string `json:"node_id"`
	Attempt                int    `json:"attempt"`
	LeaseToken             string `json:"lease_token"`
	RouteGeneration        int    `json:"route_generation"`
	Outcome                string `json:"outcome"`
	SourceSHA256           string `json:"source_sha256"`
	StagingObjectKey       string `json:"staging_object_key,omitempty"`
	StagingObjectVersionID string `json:"staging_object_version_id,omitempty"`
	CoverSHA256            string `json:"cover_sha256,omitempty"`
	Reason                 string `json:"reason,omitempty"`
}

type CommitReceipt struct {
	TaskID           string `json:"task_id"`
	MaterialID       string `json:"material_id"`
	ReleaseID        string `json:"release_id"`
	SourceSHA256     string `json:"source_sha256"`
	RenderVersion    string `json:"render_version"`
	Status           string `json:"status"`
	Attempt          int    `json:"attempt"`
	OutcomeReason    string `json:"outcome_reason,omitempty"`
	CoverSHA256      string `json:"cover_sha256,omitempty"`
	CoverBytes       int    `json:"cover_bytes,omitempty"`
	CoverWidth       int    `json:"cover_width,omitempty"`
	CoverHeight      int    `json:"cover_height,omitempty"`
	IdempotentReplay bool   `json:"idempotent_replay"`
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Client handles authenticated internal calls to Platform Core, Library, and
// short-lived presigned OSS grants without ever following redirects.
type Client struct {
	cfg           Config
	controlClient *http.Client
	objectClient  *http.Client
	now           func() time.Time
}

func noRedirectPolicy(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

func NewClient(cfg Config, controlClient, objectClient *http.Client, now func() time.Time) *Client {
	if controlClient == nil {
		controlClient = &http.Client{Timeout: 15 * time.Second, CheckRedirect: noRedirectPolicy}
	} else {
		cloned := *controlClient
		cloned.CheckRedirect = noRedirectPolicy
		controlClient = &cloned
	}
	if objectClient == nil {
		objectClient = &http.Client{Timeout: 60 * time.Second, CheckRedirect: noRedirectPolicy}
	} else {
		cloned := *objectClient
		cloned.CheckRedirect = noRedirectPolicy
		objectClient = &cloned
	}
	if now == nil {
		now = time.Now
	}
	return &Client{
		cfg:           cfg,
		controlClient: controlClient,
		objectClient:  objectClient,
		now:           now,
	}
}

func (c *Client) SendHeartbeat(ctx context.Context, slotsUsed int) error {
	if slotsUsed < 0 {
		slotsUsed = 0
	}
	if slotsUsed > c.cfg.SlotsTotal {
		slotsUsed = c.cfg.SlotsTotal
	}
	payload := map[string]any{
		"name":      c.cfg.NodeName,
		"version":   c.cfg.Version,
		"source":    c.cfg.Source,
		"source_at": c.now().UTC().Format(time.RFC3339),
		"process": map[string]any{
			"id":          c.cfg.ProcessID,
			"name":        c.cfg.ProcessName,
			"capability":  CapabilityCoverRender,
			"version":     c.cfg.Version,
			"slots_used":  slotsUsed,
			"slots_total": c.cfg.SlotsTotal,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	endpoint := c.cfg.PlatformCoreURL + "/api/v1/internal/platform-nodes/" + url.PathEscape(c.cfg.NodeID) + "/heartbeat"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.cfg.HeartbeatToken)

	resp, err := c.controlClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode == http.StatusAccepted {
		return nil
	}
	if resp.StatusCode == http.StatusConflict {
		return ErrNodeRevoked
	}
	return fmt.Errorf("%w: heartbeat status=%d code=%s", ErrUnexpectedStatus, resp.StatusCode, extractErrorCode(body))
}

func (c *Client) ClaimNext(ctx context.Context) (*ClaimedTask, error) {
	resp, body, err := c.doSignedLibraryJSON(ctx, http.MethodPost, "/api/v1/internal/cover-tasks/claim-next", map[string]any{
		"node_id":       c.cfg.NodeID,
		"lease_seconds": c.cfg.LeaseSeconds,
	})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, classifyLibraryError(resp.StatusCode, body)
	}
	var envelope struct {
		Data ClaimedTask `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode claim response: %w", err)
	}
	if envelope.Data.TaskID == "" || envelope.Data.LeaseToken == "" || envelope.Data.SourceGrant.Location == "" || envelope.Data.StagingUpload.Location == "" {
		return nil, errors.New("claim response is missing required fields")
	}
	return &envelope.Data, nil
}

func (c *Client) RenewLease(ctx context.Context, taskID string, attempt int, leaseToken string) error {
	path := "/api/v1/internal/cover-tasks/" + url.PathEscape(taskID) + "/renew"
	resp, body, err := c.doSignedLibraryJSON(ctx, http.MethodPost, path, map[string]any{
		"node_id":       c.cfg.NodeID,
		"attempt":       attempt,
		"lease_token":   leaseToken,
		"lease_seconds": c.cfg.LeaseSeconds,
	})
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	return classifyLibraryError(resp.StatusCode, body)
}

func (c *Client) Commit(ctx context.Context, taskID string, reqBody CommitRequest) (*CommitReceipt, error) {
	reqBody.NodeID = c.cfg.NodeID
	path := "/api/v1/internal/cover-tasks/" + url.PathEscape(taskID) + "/commit"
	resp, body, err := c.doSignedLibraryJSON(ctx, http.MethodPost, path, reqBody)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, classifyLibraryError(resp.StatusCode, body)
	}
	var envelope struct {
		Data CommitReceipt `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode commit response: %w", err)
	}
	return &envelope.Data, nil
}

func (c *Client) DownloadSource(ctx context.Context, grant SourceGrant, destPath string) (string, int64, error) {
	if grant.Method != http.MethodGet || grant.Location == "" {
		return "", 0, errors.New("source grant is invalid")
	}
	if grant.ByteSize > c.cfg.MaxSourceBytes {
		return "", 0, ErrSourceTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, grant.Location, nil)
	if err != nil {
		return "", 0, err
	}
	resp, err := c.objectClient.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, fmt.Errorf("%w: source download status=%d", ErrUnexpectedStatus, resp.StatusCode)
	}

	out, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = out.Close() }()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, c.cfg.MaxSourceBytes+1)
	written, err := io.Copy(io.MultiWriter(out, hasher), limited)
	if err != nil {
		return "", 0, err
	}
	if written > c.cfg.MaxSourceBytes {
		return "", 0, ErrSourceTooLarge
	}
	if err := out.Close(); err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hasher.Sum(nil)), written, nil
}

func (c *Client) UploadStaging(ctx context.Context, upload StagingUpload, webpBytes []byte) (string, error) {
	if upload.Method != http.MethodPut || upload.Location == "" {
		return "", errors.New("staging upload grant is invalid")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, upload.Location, bytes.NewReader(webpBytes))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(webpBytes))
	for k, v := range upload.Headers {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
			req.Header.Set(k, v)
		}
	}
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "image/webp")
	}
	resp, err := c.objectClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent {
		return "", fmt.Errorf("%w: staging upload status=%d", ErrUnexpectedStatus, resp.StatusCode)
	}
	return strings.TrimSpace(resp.Header.Get("x-oss-version-id")), nil
}

func (c *Client) doSignedLibraryJSON(ctx context.Context, method, path string, payload any) (*http.Response, []byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, err
	}
	var nonceBytes [24]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		return nil, nil, err
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes[:])
	timestamp := strconv.FormatInt(c.now().UTC().Unix(), 10)
	digest := sha256.Sum256(raw)

	req, err := http.NewRequestWithContext(ctx, method, c.cfg.LibraryURL+path, bytes.NewReader(raw))
	if err != nil {
		return nil, nil, err
	}
	canonical := strings.Join([]string{method, req.URL.RequestURI(), timestamp, nonce, hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(c.cfg.Secret))
	_, _ = mac.Write([]byte(canonical))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	req.SetBasicAuth(c.cfg.ClientID, c.cfg.Secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Service-Id", c.cfg.ClientID)
	req.Header.Set("X-Key-Id", c.cfg.KeyID)
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", signature)
	req.Header.Set("X-Node-Id", c.cfg.NodeID)

	resp, err := c.controlClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, nil, err
	}
	return resp, body, nil
}

func extractErrorCode(body []byte) string {
	var env errorEnvelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Code != "" {
		return env.Error.Code
	}
	return "UNKNOWN"
}

func classifyLibraryError(status int, body []byte) error {
	code := extractErrorCode(body)
	switch code {
	case "NODE_REVOKED":
		return ErrNodeRevoked
	case "NODE_INELIGIBLE":
		return ErrNodeIneligible
	case "COVER_ROUTE_DRAINING", "COVER_ROUTE_OFFLINE", "COVER_ROUTE_NOT_ACTIVE":
		return ErrRouteNotActive
	default:
		return fmt.Errorf("%w: library status=%d code=%s", ErrUnexpectedStatus, status, code)
	}
}
