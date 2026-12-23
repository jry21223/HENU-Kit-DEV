// Package libraryclient is library-mcp's read-only HTTP client for the Library
// service's signed download endpoints (/api/v1/public-materials,
// /api/v1/public-materials/type-counts, and /api/v1/public-leaderboard).
package libraryclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"henukit.dev/library-mcp/internal/signing"
)

const (
	defaultPublicBaseURL = "https://henukit.cn"
	defaultCacheTTL      = 30 * time.Second
	defaultFetchTimeout  = 15 * time.Second

	publicMaterialsPath  = "/api/v1/public-materials"
	publicTypeCountsPath = "/api/v1/public-materials/type-counts"
	publicLeaderboard    = "/api/v1/public-leaderboard"

	maxCatalogBodyBytes = 4 << 20
	maxSmallBodyBytes   = 1 << 20
)

// UpstreamError preserves a non-2xx Library API error response.
type UpstreamError struct {
	StatusCode int
	Code       string
	Message    string
	RequestID  string
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("Library responded %d %s: %s", e.StatusCode, e.Code, e.Message)
}

// ErrUnavailable wraps transport-level failures calling Library.
var ErrUnavailable = errors.New("Library service is unavailable")

// ErrInvalidResponse wraps malformed or oversized responses from Library.
var ErrInvalidResponse = errors.New("Library returned an invalid response")

// MaterialAttribution carries optional contributor names when exposed on the catalog.
type MaterialAttribution struct {
	Authors    []string `json:"authors,omitempty"`
	Collectors []string `json:"collectors,omitempty"`
}

// PublicMaterial represents one public-free material row from the active release.
type PublicMaterial struct {
	ID                string               `json:"id"`
	Type              string               `json:"type"`
	Subject           string               `json:"subject"`
	Title             string               `json:"title"`
	Role              string               `json:"role"`
	FileName          string               `json:"file_name"`
	FileSize          int64                `json:"file_size"`
	Downloads         int64                `json:"downloads"`
	DownloadAvailable bool                 `json:"download_available"`
	CoverURL          string               `json:"cover_url,omitempty"`
	Intro             string               `json:"intro,omitempty"`
	Tags              []string             `json:"tags,omitempty"`
	Attribution       *MaterialAttribution `json:"attribution,omitempty"`
}

// Catalog represents GET /api/v1/public-materials response data.
type Catalog struct {
	ReleaseID      *string          `json:"release_id"`
	Materials      []PublicMaterial `json:"materials"`
	MaterialCount  int64            `json:"material_count"`
	DownloadStarts int64            `json:"download_starts"`
	CountingSince  *string          `json:"counting_since"`
	AsOf           string           `json:"as_of"`
}

// TypeCounts represents GET /api/v1/public-materials/type-counts response data.
type TypeCounts struct {
	ReleaseID     *string          `json:"release_id"`
	MaterialCount int64            `json:"material_count"`
	TypeCounts    map[string]int64 `json:"type_counts"`
	AsOf          string           `json:"as_of"`
}

// ContributionSeason describes the active seasonal contributor competition.
type ContributionSeason struct {
	ID            string    `json:"id"`
	Slug          string    `json:"slug"`
	Name          string    `json:"name"`
	StartsAt      time.Time `json:"starts_at"`
	EndsAt        time.Time `json:"ends_at"`
	PrizeSummary  string    `json:"prize_summary"`
	ClaimGuidance string    `json:"claim_guidance"`
	Status        string    `json:"status"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// LeaderboardEntry describes one ranked contributor row.
type LeaderboardEntry struct {
	Rank           int       `json:"rank"`
	DisplayName    string    `json:"display_name"`
	IsAnonymous    bool      `json:"is_anonymous"`
	Count          int       `json:"count"`
	LastCreditedAt time.Time `json:"last_credited_at"`
}

// HistoricalAcknowledgement describes one legacy contributor credit.
type HistoricalAcknowledgement struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Count int    `json:"count"`
}

// Leaderboard represents GET /api/v1/public-leaderboard response data.
type Leaderboard struct {
	Season                     *ContributionSeason         `json:"season"`
	SeasonRankings             []LeaderboardEntry          `json:"season_rankings"`
	MyRank                     *LeaderboardEntry           `json:"my_rank,omitempty"`
	AllTimeRankings            []LeaderboardEntry          `json:"all_time_rankings"`
	HistoricalAcknowledgements []HistoricalAcknowledgement `json:"historical_acknowledgements"`
	AsOf                       string                      `json:"as_of"`
}

type cacheSlot[T any] struct {
	mu        sync.Mutex
	group     singleflight.Group
	hasValue  bool
	expiresAt time.Time
	value     T
}

// Client queries services/library using its download-service HMAC ring.
type Client struct {
	baseURL         string
	publicBaseURL   string
	httpClient      *http.Client
	signer          *signing.Signer
	cacheTTL        time.Duration
	fetchTimeout    time.Duration
	now             func() time.Time
	catalogCache    cacheSlot[Catalog]
	typeCountsCache cacheSlot[TypeCounts]
}

// NewClient validates upstream base URL, public Portal URL, and download-service
// credentials (failing closed on short or placeholder secrets).
func NewClient(baseURL, publicBaseURL, clientID, secret, keyID string, cacheTTL time.Duration) (*Client, error) {
	cleanBase, err := validateHTTPURL(baseURL, false)
	if err != nil {
		return nil, errors.New("invalid Library client URL")
	}
	if strings.TrimSpace(publicBaseURL) == "" {
		publicBaseURL = defaultPublicBaseURL
	}
	cleanPublicBase, err := validateHTTPURL(publicBaseURL, false)
	if err != nil {
		return nil, errors.New("invalid Library public base URL")
	}
	if strings.TrimSpace(clientID) == "" || secret == "" || strings.TrimSpace(keyID) == "" {
		return nil, errors.New("Library download credential is incomplete")
	}
	if len(secret) < 32 || isPlaceholderSecret(secret) {
		return nil, errors.New("Library download credential secret is not deployment-safe")
	}
	if cacheTTL <= 0 {
		cacheTTL = defaultCacheTTL
	}
	return &Client{
		baseURL:       cleanBase,
		publicBaseURL: cleanPublicBase,
		httpClient:    &http.Client{Timeout: defaultFetchTimeout},
		signer:        signing.NewSigner(strings.TrimSpace(clientID), secret, strings.TrimSpace(keyID)),
		cacheTTL:      cacheTTL,
		fetchTimeout:  defaultFetchTimeout,
		now:           time.Now,
	}, nil
}

func validateHTTPURL(raw string, _ bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("invalid URL")
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

func isPlaceholderSecret(secret string) bool {
	value := strings.ToLower(strings.TrimSpace(secret))
	return strings.HasPrefix(value, "replace-") ||
		strings.HasPrefix(value, "change-me") ||
		strings.HasPrefix(value, "example-") ||
		strings.Contains(value, "placeholder")
}

// DownloadPageURL builds the Portal web link for inspecting/downloading a material.
func (c *Client) DownloadPageURL(materialID string) string {
	return c.publicBaseURL + "/library/item/" + url.PathEscape(materialID)
}

// CoverURL returns only a Portal URL. The signed catalog can contain a
// storage location, which must never be forwarded to tool callers.
func (c *Client) CoverURL(m PublicMaterial) string {
	source := strings.TrimSpace(m.CoverURL)
	if source == "" || len(source) > 512 || len(m.ID) != 36 || uuid.Validate(m.ID) != nil {
		return ""
	}
	base, err := url.Parse(c.publicBaseURL)
	if err != nil || base.Scheme != "https" || (base.Hostname() != "henukit.cn" && !strings.HasSuffix(base.Hostname(), ".henukit.cn")) {
		return ""
	}
	route := "/api/v1/library/materials/" + m.ID + "/cover"
	if source != route && source != c.publicBaseURL+route && !isStoredCover(source) {
		return ""
	}
	return c.publicBaseURL + route
}

// Match Library's cover grant rules (services/library/covers.go). Other
// locations cannot be assumed to work through the public cover endpoint.
func isStoredCover(source string) bool {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" || u.Host != "henukit.oss-cn-beijing.aliyuncs.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	key := strings.TrimPrefix(u.Path, "/")
	if !strings.HasPrefix(key, "covers/") || path.Clean(key) != key || strings.Contains(key, "..") ||
		strings.ContainsAny(key, "\\\x00") || strings.Contains(key, "staging/") || strings.Contains(key, "releases/") {
		return false
	}
	switch strings.ToLower(path.Ext(key)) {
	case ".webp", ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

// DownloadAPIURL builds the Portal Gateway download endpoint URL for a material.
func (c *Client) DownloadAPIURL(materialID string) string {
	return c.publicBaseURL + "/api/v1/library/materials/" + url.PathEscape(materialID) + "/download"
}

// Catalog returns the active public material catalog, cached in memory for cacheTTL.
func (c *Client) Catalog(ctx context.Context) (Catalog, error) {
	return getOrFetch(ctx, &c.catalogCache, c.cacheTTL, c.fetchTimeout, c.now, func(fetchCtx context.Context) (Catalog, error) {
		var out Catalog
		err := getSignedJSON(fetchCtx, c, publicMaterialsPath, maxCatalogBodyBytes, &out)
		return out, err
	})
}

// TypeCounts returns the active public catalog material counts by type, cached for cacheTTL.
func (c *Client) TypeCounts(ctx context.Context) (TypeCounts, error) {
	return getOrFetch(ctx, &c.typeCountsCache, c.cacheTTL, c.fetchTimeout, c.now, func(fetchCtx context.Context) (TypeCounts, error) {
		var out TypeCounts
		err := getSignedJSON(fetchCtx, c, publicTypeCountsPath, maxSmallBodyBytes, &out)
		return out, err
	})
}

// Leaderboard fetches seasonal and all-time contributor rankings directly from Library.
func (c *Client) Leaderboard(ctx context.Context) (Leaderboard, error) {
	var out Leaderboard
	err := getSignedJSON(ctx, c, publicLeaderboard, maxSmallBodyBytes, &out)
	return out, err
}

func getOrFetch[T any](
	ctx context.Context,
	slot *cacheSlot[T],
	ttl time.Duration,
	fetchTimeout time.Duration,
	nowFn func() time.Time,
	fetch func(context.Context) (T, error),
) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	slot.mu.Lock()
	if slot.hasValue && nowFn().Before(slot.expiresAt) {
		val := slot.value
		slot.mu.Unlock()
		return val, nil
	}
	slot.mu.Unlock()

	if fetchTimeout <= 0 {
		fetchTimeout = defaultFetchTimeout
	}

	ch := slot.group.DoChan("fetch", func() (any, error) {
		slot.mu.Lock()
		if slot.hasValue && nowFn().Before(slot.expiresAt) {
			val := slot.value
			slot.mu.Unlock()
			return val, nil
		}
		slot.mu.Unlock()

		fetchCtx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
		defer cancel()

		val, err := fetch(fetchCtx)
		if err != nil {
			return nil, err
		}

		slot.mu.Lock()
		slot.value = val
		slot.expiresAt = nowFn().Add(ttl)
		slot.hasValue = true
		slot.mu.Unlock()
		return val, nil
	})

	select {
	case <-ctx.Done():
		var zero T
		return zero, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
	case res := <-ch:
		if res.Err != nil {
			var zero T
			return zero, res.Err
		}
		return res.Val.(T), nil
	}
}

func getSignedJSON[T any](ctx context.Context, c *Client, path string, limit int64, dst *T) error {
	if c == nil || c.baseURL == "" || c.signer == nil {
		return ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	reqID := "req_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	request.Header.Set("X-Request-Id", reqID)
	if err := c.signer.Sign(request); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("%w: response exceeds size limit", ErrInvalidResponse)
	}
	respReqID := strings.TrimSpace(response.Header.Get("X-Request-Id"))
	if respReqID == "" {
		respReqID = reqID
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return parseUpstreamError(response.StatusCode, respReqID, raw)
	}
	var envelope struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	trimmedData := bytes.TrimSpace(envelope.Data)
	if len(trimmedData) == 0 || bytes.Equal(trimmedData, []byte("null")) {
		return fmt.Errorf("%w: missing or null data payload", ErrInvalidResponse)
	}
	if err := json.Unmarshal(trimmedData, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	return nil
}

func parseUpstreamError(status int, headerReqID string, raw []byte) error {
	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && (envelope.Error.Code != "" || envelope.Error.Message != "") {
		reqID := strings.TrimSpace(envelope.RequestID)
		if reqID == "" {
			reqID = strings.TrimSpace(headerReqID)
		}
		return &UpstreamError{
			StatusCode: status,
			Code:       envelope.Error.Code,
			Message:    envelope.Error.Message,
			RequestID:  reqID,
		}
	}
	return &UpstreamError{
		StatusCode: status,
		Code:       fmt.Sprintf("HTTP_%d", status),
		Message:    http.StatusText(status),
		RequestID:  strings.TrimSpace(headerReqID),
	}
}
