package quizcraft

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
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// HTTPNodePrecheckClient calls the signed QuizCraft restricted-node precheck HTTP boundary.
type HTTPNodePrecheckClient struct {
	BaseURL    string
	ClientID   string
	KeyID      string
	Secret     string
	HTTPClient *http.Client
	Now        func() time.Time
}

func (c *HTTPNodePrecheckClient) ClaimTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string) (NodePrecheckClaim, error) {
	body, err := json.Marshal(map[string]string{"worker_id": workerID})
	if err != nil {
		return NodePrecheckClaim{}, err
	}
	var env struct {
		Data NodePrecheckClaim `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/node/precheck/tasks/"+taskID.String()+"/claim", nodeID, "", body, &env); err != nil {
		return NodePrecheckClaim{}, err
	}
	return env.Data, nil
}

func (c *HTTPNodePrecheckClient) RenewLease(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64) (NodePrecheckLeaseRenewal, error) {
	body, err := json.Marshal(map[string]any{
		"worker_id":        workerID,
		"attempt":          attempt,
		"route_generation": routeGeneration,
	})
	if err != nil {
		return NodePrecheckLeaseRenewal{}, err
	}
	var env struct {
		Data NodePrecheckLeaseRenewal `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/node/precheck/tasks/"+taskID.String()+"/renew", nodeID, "", body, &env); err != nil {
		return NodePrecheckLeaseRenewal{}, err
	}
	return env.Data, nil
}

func (c *HTTPNodePrecheckClient) ReadObject(ctx context.Context, nodeID, objectRef, grantToken string) ([]byte, string, error) {
	req, err := c.signedRequest(ctx, http.MethodGet, "/api/v1/node/precheck/objects/"+url.PathEscape(objectRef), nodeID, grantToken, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := c.httpClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", decodeNodePrecheckHTTPError(res)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, DefaultPrecheckMaxInputBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) > DefaultPrecheckMaxInputBytes {
		return nil, "", ErrPrecheckInputTooLarge
	}
	return raw, res.Header.Get("X-Payload-SHA256"), nil
}

func (c *HTTPNodePrecheckClient) SubmitResult(ctx context.Context, taskID uuid.UUID, nodeID string, submission NodePrecheckResultSubmission) (NodePrecheckTaskView, error) {
	body, err := json.Marshal(submission)
	if err != nil {
		return NodePrecheckTaskView{}, err
	}
	var env struct {
		Data NodePrecheckTaskView `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/node/precheck/tasks/"+taskID.String()+"/result", nodeID, "", body, &env); err != nil {
		return NodePrecheckTaskView{}, err
	}
	return env.Data, nil
}

func (c *HTTPNodePrecheckClient) IsolateTask(ctx context.Context, taskID uuid.UUID, nodeID, workerID string, attempt, routeGeneration int64, reasonCode string) (NodePrecheckTaskView, error) {
	body, err := json.Marshal(map[string]any{
		"worker_id":        workerID,
		"attempt":          attempt,
		"route_generation": routeGeneration,
		"reason_code":      reasonCode,
	})
	if err != nil {
		return NodePrecheckTaskView{}, err
	}
	var env struct {
		Data NodePrecheckTaskView `json:"data"`
	}
	if err := c.doJSON(ctx, http.MethodPost, "/api/v1/node/precheck/tasks/"+taskID.String()+"/isolate", nodeID, "", body, &env); err != nil {
		return NodePrecheckTaskView{}, err
	}
	return env.Data, nil
}

func (c *HTTPNodePrecheckClient) doJSON(ctx context.Context, method, path, nodeID, objectGrant string, body []byte, target any) error {
	req, err := c.signedRequest(ctx, method, path, nodeID, objectGrant, body)
	if err != nil {
		return err
	}
	res, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return decodeNodePrecheckHTTPError(res)
	}
	return json.NewDecoder(io.LimitReader(res.Body, DefaultNodePrecheckMaxReportBytes+65536)).Decode(target)
}

func (c *HTTPNodePrecheckClient) signedRequest(ctx context.Context, method, path, nodeID, objectGrant string, body []byte) (*http.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	nonceBytes := make([]byte, 24)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, err
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	now := c.Now
	if now == nil {
		now = time.Now
	}
	ts := strconv.FormatInt(now().Unix(), 10)
	sig := signNodePrecheckRequest(c.Secret, method, req.URL.RequestURI(), ts, nonce, body, nodeID, objectGrant)
	req.SetBasicAuth(c.ClientID, c.Secret)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Service-Id", c.ClientID)
	req.Header.Set("X-Key-Id", c.KeyID)
	req.Header.Set("X-Node-Id", nodeID)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", sig)
	if objectGrant != "" {
		req.Header.Set("X-Object-Grant", objectGrant)
	}
	return req, nil
}

func (c *HTTPNodePrecheckClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: 5 * time.Second}
}

func signNodePrecheckRequest(secret, method, requestURI, timestamp, nonce string, body []byte, nodeID, objectGrant string) string {
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{
		method,
		requestURI,
		timestamp,
		nonce,
		hex.EncodeToString(digest[:]),
		nodeID,
		objectGrant,
	}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func decodeNodePrecheckHTTPError(res *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 16<<10))
	var env errorEnvelope
	if json.Unmarshal(raw, &env) == nil && env.Error.Code != "" {
		switch env.Error.Code {
		case "node_revoked":
			return ErrNodeRevoked
		case "node_ineligible":
			return ErrNodePrecheckNodeIneligible
		case "route_revoked":
			return ErrNodePrecheckRouteRevoked
		case "lease_held":
			return ErrNodePrecheckLeaseHeld
		case "stale_attempt":
			return ErrNodePrecheckStaleAttempt
		case "object_denied":
			return ErrNodePrecheckObjectDenied
		case "input_substituted":
			return ErrNodePrecheckInputSubstituted
		case "rules_changed":
			return ErrNodePrecheckRulesChanged
		case "tampered_report":
			return ErrNodePrecheckTamperedReport
		case "conflicting_result":
			return ErrNodePrecheckConflictingResult
		case "report_too_large":
			return ErrNodePrecheckReportTooLarge
		case "task_not_found":
			return ErrNodePrecheckTaskNotFound
		case "task_completed":
			return ErrNodePrecheckTaskCompleted
		}
		return fmt.Errorf("node precheck HTTP %d (%s): %s", res.StatusCode, env.Error.Code, env.Error.Message)
	}
	return errors.New("node precheck HTTP " + strconv.Itoa(res.StatusCode))
}
