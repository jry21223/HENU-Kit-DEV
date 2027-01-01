package platformcore

import (
	"bytes"
	"context"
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

	"henukit.dev/console-gateway/internal/clientutil"
	"henukit.dev/console-gateway/internal/serviceauth"
)

var (
	ErrUnauthorized         = errors.New("platform core rejected session")
	ErrForbidden            = errors.New("platform core denied access")
	ErrConflict             = errors.New("platform core conflict")
	ErrNotFound             = errors.New("platform core resource not found")
	ErrInvalid              = errors.New("platform core rejected request")
	ErrRateLimited          = errors.New("platform core rate limited request")
	ErrAuthorizationUnknown = errors.New("platform core authentication result is not verified")
)

type Client struct {
	baseURL, clientID string
	signer            *serviceauth.Signer
	httpClient        *http.Client
}

type PlatformOperationPages struct {
	Accounts, Sessions, Inbox, Audit int
	SnapshotAt                       time.Time
	AccountsCursor, SessionsCursor   string
	InboxCursor, AuditCursor         string
}

func DefaultPlatformOperationPages() PlatformOperationPages {
	return PlatformOperationPages{Accounts: 1, Sessions: 1, Inbox: 1, Audit: 1}
}

func (pages PlatformOperationPages) Valid() bool {
	needsSnapshot := false
	for _, page := range []int{pages.Accounts, pages.Sessions, pages.Inbox, pages.Audit} {
		if page < 1 {
			return false
		}
		needsSnapshot = needsSnapshot || page > 1
	}
	for _, cursor := range []string{pages.AccountsCursor, pages.SessionsCursor, pages.InboxCursor, pages.AuditCursor} {
		if len(cursor) > 512 {
			return false
		}
		needsSnapshot = needsSnapshot || cursor != ""
	}
	if (pages.Accounts > 1) != (pages.AccountsCursor != "") || (pages.Sessions > 1) != (pages.SessionsCursor != "") || (pages.Inbox > 1) != (pages.InboxCursor != "") || (pages.Audit > 1) != (pages.AuditCursor != "") {
		return false
	}
	if needsSnapshot && pages.SnapshotAt.IsZero() {
		return false
	}
	return pages.SnapshotAt.IsZero() || !pages.SnapshotAt.After(time.Now().UTC().Add(time.Minute))
}

func (c *Client) PlatformOperations(ctx context.Context, exchangeToken string, pages PlatformOperationPages) (json.RawMessage, error) {
	if !pages.Valid() {
		return nil, ErrInvalid
	}
	query := url.Values{}
	query.Set("accounts_page", strconv.Itoa(pages.Accounts))
	query.Set("sessions_page", strconv.Itoa(pages.Sessions))
	query.Set("inbox_page", strconv.Itoa(pages.Inbox))
	query.Set("audit_page", strconv.Itoa(pages.Audit))
	for name, cursor := range map[string]string{"accounts_cursor": pages.AccountsCursor, "sessions_cursor": pages.SessionsCursor, "inbox_cursor": pages.InboxCursor, "audit_cursor": pages.AuditCursor} {
		if cursor != "" {
			query.Set(name, cursor)
		}
	}
	if !pages.SnapshotAt.IsZero() {
		query.Set("snapshot_at", pages.SnapshotAt.UTC().Format(time.RFC3339Nano))
	}
	return c.operationRequest(ctx, http.MethodGet, "/api/v1/platform-operations?"+query.Encode(), exchangeToken, "", nil)
}

func (c *Client) SearchPlatformOperationAccounts(ctx context.Context, exchangeToken string, body []byte) (json.RawMessage, error) {
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/accounts/search", exchangeToken, "", body)
}

func (c *Client) RevokeSession(ctx context.Context, exchangeToken, sessionID, idempotencyKey string, body []byte) (json.RawMessage, error) {
	if _, err := uuid.Parse(sessionID); err != nil {
		return nil, ErrInvalid
	}
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/sessions/"+sessionID+"/revocations", exchangeToken, idempotencyKey, body)
}

func (c *Client) UpdateAccess(ctx context.Context, exchangeToken, userID, idempotencyKey string, body []byte) (json.RawMessage, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return nil, ErrInvalid
	}
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/users/"+userID+"/access-updates", exchangeToken, idempotencyKey, body)
}

func (c *Client) ControlWorker(ctx context.Context, exchangeToken, workerID, idempotencyKey string, body []byte) (json.RawMessage, error) {
	if _, err := uuid.Parse(workerID); err != nil {
		return nil, ErrInvalid
	}
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/workers/"+workerID+"/controls", exchangeToken, idempotencyKey, body)
}

func (c *Client) OperationStatus(ctx context.Context, exchangeToken, operation, idempotencyKey string) (json.RawMessage, error) {
	if operation != "session_revoke" && operation != "access_update" && operation != "worker_control" {
		return nil, ErrInvalid
	}
	return c.operationRequest(ctx, http.MethodGet, "/api/v1/platform-operations/operations/"+operation, exchangeToken, idempotencyKey, nil)
}

// AccountLookup resolves one exact full email to the owning Platform account.
// The email travels only inside the request body and returned owner identity;
// it cannot appear in a URL, query string, or gateway log line.
func (c *Client) AccountLookup(ctx context.Context, exchangeToken string, body []byte) (json.RawMessage, error) {
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/account-lookups", exchangeToken, "", body)
}

func (c *Client) UserIdentities(ctx context.Context, exchangeToken, permission string, userIDs []string) (json.RawMessage, error) {
	if len(userIDs) == 0 || len(userIDs) > 100 || (permission != "account.tickets.read" && permission != "account.tickets.reply" && permission != "account.tickets.transition" && permission != "account.orders.read" && permission != "account.membership.write") {
		return nil, ErrInvalid
	}
	seen := make(map[string]struct{}, len(userIDs))
	for _, userID := range userIDs {
		if _, err := uuid.Parse(userID); err != nil {
			return nil, ErrInvalid
		}
		if _, exists := seen[userID]; exists {
			return nil, ErrInvalid
		}
		seen[userID] = struct{}{}
	}
	body, err := json.Marshal(map[string]any{"user_ids": userIDs, "permission_code": permission})
	if err != nil {
		return nil, err
	}
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/console-user-identities/resolutions", exchangeToken, "", body)
}

func (c *Client) MembershipAccounts(ctx context.Context, exchangeToken string, body []byte) (json.RawMessage, error) {
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/membership-accounts/search", exchangeToken, "", body)
}

func (c *Client) Roles(ctx context.Context, exchangeToken string) (json.RawMessage, error) {
	return c.operationRequest(ctx, http.MethodGet, "/api/v1/platform-operations/roles", exchangeToken, "", nil)
}

func (c *Client) UpdateInbox(ctx context.Context, exchangeToken, itemID, key string, body []byte) (json.RawMessage, error) {
	return c.operationRequest(ctx, http.MethodPost, "/api/v1/platform-operations/inbox/"+url.PathEscape(itemID)+"/updates", exchangeToken, key, body)
}

func (c *Client) operationRequest(ctx context.Context, method, path, exchangeToken, idempotencyKey string, body []byte) (json.RawMessage, error) {
	request, err := c.signedRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-Session-Exchange-Token", exchangeToken)
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := sessionResponseError(response); err != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		return nil, err
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&envelope); err != nil || len(envelope.Data) == 0 {
		return nil, errors.New("invalid platform core operations response")
	}
	return envelope.Data, nil
}

type Exchange struct {
	UserID        string
	ExchangeToken string
	ExpiresAt     time.Time
}

func New(baseURL, clientID, clientSecret, keyID string, client *http.Client) (*Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" || clientID == "" || clientSecret == "" || keyID == "" {
		return nil, errors.New("invalid platform core client configuration")
	}
	loopback := clientutil.IsTrustedLoopbackHTTP(parsed, "platform-core")
	if parsed.Scheme != "https" && !loopback {
		return nil, errors.New("platform core URL must use HTTPS outside loopback development")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	} else if client.Timeout <= 0 {
		bounded := *client
		bounded.Timeout = 5 * time.Second
		client = &bounded
	}
	signer, err := serviceauth.New(clientID, clientSecret, keyID)
	if err != nil {
		return nil, errors.New("invalid platform core client configuration")
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), clientID: clientID, signer: signer, httpClient: client}, nil
}

func (c *Client) ExchangeCode(ctx context.Context, code, redirectURI, verifier, idempotencyKey string) (Exchange, error) {
	body, _ := json.Marshal(map[string]string{"grant_type": "authorization_code", "code": code, "redirect_uri": redirectURI, "client_id": c.clientID, "code_verifier": verifier})
	request, err := c.signedRequest(ctx, http.MethodPost, "/api/v1/oauth/token", body)
	if err != nil {
		return Exchange{}, err
	}
	request.Header.Set("Idempotency-Key", idempotencyKey)
	response, err := c.httpClient.Do(request)
	if err != nil {
		return Exchange{}, err
	}
	defer response.Body.Close()
	if err := responseError(response); err != nil {
		return Exchange{}, err
	}
	var envelope struct {
		Data struct {
			User struct {
				// Platform Core serialises the subject as `user_id`
				// (contract.PlatformUser); `id` decodes to the empty string and
				// fails the UUID check below, which surfaces as
				// DEPENDENCY_UNAVAILABLE on every Console sign-in.
				UserID string `json:"user_id"`
			} `json:"user"`
			SessionExchangeToken string    `json:"session_exchange_token"`
			ExpiresAt            time.Time `json:"expires_at"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope); err != nil || len(envelope.Data.SessionExchangeToken) < 32 || envelope.Data.ExpiresAt.IsZero() {
		return Exchange{}, errors.New("invalid platform core exchange response")
	}
	if _, userErr := uuid.Parse(envelope.Data.User.UserID); userErr != nil {
		return Exchange{}, errors.New("invalid platform core exchange response")
	}
	return Exchange{UserID: envelope.Data.User.UserID, ExchangeToken: envelope.Data.SessionExchangeToken, ExpiresAt: envelope.Data.ExpiresAt}, nil
}

func (c *Client) CheckOverview(ctx context.Context, exchangeToken string) error {
	return c.checkPermission(ctx, exchangeToken, "console.overview.read", map[string]string{"kind": "platform"})
}

func (c *Client) CheckPlatformOperations(ctx context.Context, exchangeToken string) error {
	return c.checkPermission(ctx, exchangeToken, "platform.operations.read", map[string]string{"kind": "platform"})
}

func (c *Client) CheckPlatformOperationsWrite(ctx context.Context, exchangeToken string) error {
	return c.checkPermission(ctx, exchangeToken, "platform.operations.write", map[string]string{"kind": "platform"})
}

func (c *Client) CheckNotice(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "notice.read", "notice.manage", "notice.review", "notice.distribute":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "notice"})
}

func (c *Client) CheckLibrary(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "library.read", "library.manage", "library.review":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "library"})
}

func (c *Client) CheckFood(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "food.read", "food.review", "food.anomaly", "food.tier_adjust":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "food"})
}

// CheckAccount authorizes the bounded Account Portfolio operator capabilities.
// It intentionally does not create a blanket Account Portfolio permission
// check for points or payment state.
func (c *Client) CheckAccount(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "account.membership.write", "account.points.adjust", "account.tickets.read", "account.tickets.reply", "account.tickets.transition", "account.orders.read", "account.orders.close", "account.orders.refund":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "account-portfolio"})
}

func (c *Client) checkPermission(ctx context.Context, exchangeToken, permissionCode string, scope map[string]string) error {
	body, _ := json.Marshal(map[string]any{"session_exchange_token": exchangeToken, "permission_code": permissionCode, "scope": scope})
	request, err := c.signedRequest(ctx, http.MethodPost, "/api/v1/authorization/check", body)
	if err != nil {
		return err
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		_ = response.Body.Close()
	}()
	return sessionResponseError(response)
}

func (c *Client) signedRequest(ctx context.Context, method, path string, body []byte) (*http.Request, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if err := c.signer.Sign(request, body); err != nil {
		return nil, err
	}
	return request, nil
}

// Signed Core APIs must distinguish a verified invalid exchange Session from
// service credentials/signature errors and old Core's ambiguous 401 response.
// OAuth code exchange retains its separate responseError mapping.
func sessionResponseError(response *http.Response) error {
	if response.StatusCode != http.StatusUnauthorized {
		return responseError(response)
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&envelope); err == nil && envelope.Error.Code == "SESSION_INVALID" {
		return ErrUnauthorized
	}
	return ErrAuthorizationUnknown
}

func responseError(response *http.Response) error {
	switch response.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusConflict:
		return ErrConflict
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusBadRequest:
		return ErrInvalid
	case http.StatusTooManyRequests:
		return ErrRateLimited
	default:
		return fmt.Errorf("platform core returned %d", response.StatusCode)
	}
}

// CheckQuizcraft binds the Console exchange Session to the exact management capability.
func (c *Client) CheckQuizcraft(ctx context.Context, token, permission, bank string) error {
	switch permission {
	case "quizcraft.workshop.read", "quizcraft.workshop.write", "quizcraft.workshop.publish":
	default:
		return ErrInvalid
	}
	scope := map[string]string{"kind": "product", "product_code": "quizcraft"}
	if bank != "" {
		if id, err := uuid.Parse(bank); err != nil || id == uuid.Nil || id.String() != bank {
			return ErrInvalid
		}
		scope = map[string]string{"kind": "resource", "product_code": "quizcraft", "resource_type": "bank", "resource_id": bank}
	}
	return c.checkPermission(ctx, token, permission, scope)
}

type ServiceTokenDecision struct {
	TokenID              string
	TokenName            string
	OperatorLabel        string
	ActorUserID          string
	Product              string
	Scopes               []string
	EffectivePermissions []string
	ExpiresAt            time.Time
	CheckedAt            time.Time
}

// VerifyServiceToken verifies a platform-wide scoped service token (hkst_...)
// with Platform Core for one owning product and requested permission/scope.
// An empty permission performs product-scoped whoami introspection.
func (c *Client) VerifyServiceToken(ctx context.Context, token, product, permission string, scope map[string]string) (ServiceTokenDecision, error) {
	if !strings.HasPrefix(token, "hkst_") || len(token) < 40 || len(token) > 128 || strings.ContainsAny(token, " \t\r\n") {
		return ServiceTokenDecision{}, ErrUnauthorized
	}
	if product == "" || len(scope) == 0 {
		return ServiceTokenDecision{}, ErrInvalid
	}
	payload := map[string]any{
		"token":   token,
		"product": product,
		"scope":   scope,
	}
	if permission != "" {
		payload["permission_code"] = permission
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ServiceTokenDecision{}, err
	}
	request, err := c.signedRequest(ctx, http.MethodPost, "/api/v1/service-tokens/verify", body)
	if err != nil {
		return ServiceTokenDecision{}, err
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return ServiceTokenDecision{}, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
		_ = response.Body.Close()
	}()
	if response.StatusCode == http.StatusUnauthorized {
		var envelope struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if decodeErr := json.NewDecoder(io.LimitReader(response.Body, 16<<10)).Decode(&envelope); decodeErr == nil && envelope.Error.Code == "SERVICE_TOKEN_INVALID" {
			return ServiceTokenDecision{}, ErrUnauthorized
		}
		return ServiceTokenDecision{}, ErrAuthorizationUnknown
	}
	if err := responseError(response); err != nil {
		return ServiceTokenDecision{}, err
	}
	var envelope struct {
		Data struct {
			Allowed              bool      `json:"allowed"`
			TokenID              string    `json:"token_id"`
			TokenName            string    `json:"token_name"`
			OperatorLabel        string    `json:"operator_label"`
			ActorUserID          string    `json:"actor_user_id"`
			Product              string    `json:"product"`
			Scopes               []string  `json:"scopes"`
			EffectivePermissions []string  `json:"effective_permissions"`
			ExpiresAt            time.Time `json:"expires_at"`
			CheckedAt            time.Time `json:"checked_at"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope); err != nil || !envelope.Data.Allowed {
		return ServiceTokenDecision{}, errors.New("invalid platform core service token verification response")
	}
	if _, err := uuid.Parse(envelope.Data.ActorUserID); err != nil {
		return ServiceTokenDecision{}, errors.New("invalid platform core service token actor")
	}
	if _, err := uuid.Parse(envelope.Data.TokenID); err != nil || envelope.Data.TokenName == "" || envelope.Data.OperatorLabel == "" || envelope.Data.Product != product || envelope.Data.ExpiresAt.IsZero() {
		return ServiceTokenDecision{}, errors.New("invalid platform core service token metadata")
	}
	return ServiceTokenDecision{
		TokenID:              envelope.Data.TokenID,
		TokenName:            envelope.Data.TokenName,
		OperatorLabel:        envelope.Data.OperatorLabel,
		ActorUserID:          envelope.Data.ActorUserID,
		Product:              envelope.Data.Product,
		Scopes:               envelope.Data.Scopes,
		EffectivePermissions: envelope.Data.EffectivePermissions,
		ExpiresAt:            envelope.Data.ExpiresAt,
		CheckedAt:            envelope.Data.CheckedAt,
	}, nil
}

func (c *Client) CheckCareer(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "career.read", "career.manage":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "career"})
}

func (c *Client) CheckCampus(ctx context.Context, exchangeToken, permissionCode string) error {
	switch permissionCode {
	case "campus.read", "campus.moderate":
	default:
		return ErrInvalid
	}
	return c.checkPermission(ctx, exchangeToken, permissionCode, map[string]string{"kind": "product", "product_code": "campus"})
}
