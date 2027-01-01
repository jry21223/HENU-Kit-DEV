package practice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"henukit.dev/portal-gateway/internal/serviceauth"
)

//go:generate go run ../../cmd/quizcraftcontractgen -contract ../../../../packages/api-contracts/openapi/quizcraft.yaml -output contract_generated.go

const (
	PortalReadPermission  = "portal.practice.read"
	CatalogReadPermission = PortalReadPermission
	// AnonymousCatalogActor makes guest catalog reads explicit while preserving
	// Portal Gateway's product-request actor-header invariant.
	AnonymousCatalogActor = "anonymous"
)

var (
	ErrPortalReadUnauthorized = errors.New("QuizCraft Portal read rejected service authentication")
	ErrPortalReadForbidden    = errors.New("QuizCraft Portal read denied the requested permission")
	ErrPortalReadUnavailable  = errors.New("QuizCraft Portal read is unavailable")
	ErrInvalidPortalRead      = errors.New("QuizCraft returned an invalid Portal read response")

	ErrCatalogUnauthorized = ErrPortalReadUnauthorized
	ErrCatalogForbidden    = ErrPortalReadForbidden
	ErrCatalogUnavailable  = ErrPortalReadUnavailable
	ErrInvalidCatalog      = ErrInvalidPortalRead

	ErrRankingUnauthorized = ErrPortalReadUnauthorized
	ErrRankingForbidden    = ErrPortalReadForbidden
	ErrRankingUnavailable  = ErrPortalReadUnavailable
	ErrInvalidRanking      = ErrInvalidPortalRead

	ErrStatsUnauthorized  = errors.New("QuizCraft statistics actor is invalid")
	ErrStatsUnavailable   = errors.New("QuizCraft statistics are unavailable")
	ErrInvalidStats       = errors.New("QuizCraft returned invalid personal statistics")
	ErrDifficultyNotFound = errors.New("QuizCraft bank difficulty was not found")
)

// Client is an internal, read-only client for QuizCraft catalog and ranking
// facts. The Portal Gateway routes for it are registered unconditionally
// (ADR-0036); the client itself is only constructed when the matching
// PORTAL_ENABLE_QUIZCRAFT_* gate is on, so an unconfigured deployment fails
// closed at the handler instead of exposing a mock or legacy fallback.
type Client struct {
	baseURL    string
	httpClient *http.Client
	signer     *serviceauth.Signer
}

// NewClient creates an internal-only Portal read client with explicit service
// credentials. Browser clients never receive this configuration.
func NewClient(baseURL, clientID, clientSecret, keyID string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || clientID == "" || len(clientSecret) < 32 || keyID == "" {
		return nil, errors.New("invalid QuizCraft Portal read client configuration")
	}
	return &Client{
		baseURL:    strings.TrimRight(parsed.String(), "/"),
		httpClient: &http.Client{Timeout: 10 * time.Second},
		signer:     serviceauth.NewSigner(clientID, clientSecret, keyID),
	}, nil
}

// Banks reads the Core's public published catalog. A catalog has no
// user-specific result, and the legacy read signature does not bind an actor
// header, so its API deliberately accepts no actor argument. This makes every
// catalog read explicitly anonymous instead of depending on each caller to
// avoid attaching an unauthenticated browser identity.
//
// A genuine empty data array is successful; absent or null data is invalid,
// never a mock fallback.
func (c *Client) Banks(ctx context.Context, requestID string) (BankListEnvelope, error) {
	resp, err := c.portalRead(ctx, AnonymousCatalogActor, requestID, ListPracticeBanksPath)
	if err != nil {
		return BankListEnvelope{}, err
	}
	defer resp.Body.Close()

	var raw struct {
		RequestID string          `json:"request_id"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&raw); err != nil {
		return BankListEnvelope{}, fmt.Errorf("catalog decode: %w", ErrInvalidCatalog)
	}
	if strings.TrimSpace(raw.RequestID) == "" || len(raw.Data) == 0 || string(raw.Data) == "null" {
		return BankListEnvelope{}, ErrInvalidCatalog
	}
	var result BankListEnvelope
	if err := json.Unmarshal(raw.Data, &result.Data); err != nil || result.Data == nil {
		return BankListEnvelope{}, ErrInvalidCatalog
	}
	result.RequestID = raw.RequestID
	if err := validateCatalog(result); err != nil {
		return BankListEnvelope{}, err
	}
	return result, nil
}

// OverallRanking returns a true empty page when Core has no scored attempts;
// it never turns that state into browser-owned example rankings.
func (c *Client) OverallRanking(ctx context.Context, actorUserID, requestID string, period RankingPeriod) (RankingEnvelope, error) {
	normalized, err := normalizeRankingPeriod(period)
	if err != nil {
		return RankingEnvelope{}, err
	}
	return c.ranking(ctx, actorUserID, requestID, OverallRankingPath, "overall", "", normalized)
}

// BankRanking returns one bank's public ranking with the same service-auth
// boundary as the overall view.
func (c *Client) BankRanking(ctx context.Context, actorUserID, requestID, bankID string, period RankingPeriod) (RankingEnvelope, error) {
	if strings.TrimSpace(bankID) == "" {
		return RankingEnvelope{}, ErrInvalidRanking
	}
	normalized, err := normalizeRankingPeriod(period)
	if err != nil {
		return RankingEnvelope{}, err
	}
	path := strings.Replace(BankRankingPath, "{bank_id}", url.PathEscape(bankID), 1)
	return c.ranking(ctx, actorUserID, requestID, path, "bank", bankID, normalized)
}

func (c *Client) ranking(ctx context.Context, actorUserID, requestID, path, scope, bankID string, period RankingPeriod) (RankingEnvelope, error) {
	// Old Core ignores this opt-in. New Core omits accuracy for strict old gateways.
	values := url.Values{"period": {string(period)}, "include_accuracy": {"true"}}
	path += "?" + values.Encode()
	resp, err := c.portalRead(ctx, actorUserID, requestID, path)
	if err != nil {
		return RankingEnvelope{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return RankingEnvelope{}, fmt.Errorf("ranking read: %w", ErrInvalidRanking)
	}
	// The internal ranking contract carries a nullable user_id. The shadow
	// decode keeps user_id as raw JSON so the validator can tell a present
	// null (guest learner) from an absent field (old-contract Core response),
	// which is a contract violation, not a guest.
	var shadow rankingShadowEnvelope
	shadowDecoder := json.NewDecoder(bytes.NewReader(body))
	shadowDecoder.DisallowUnknownFields()
	if err := shadowDecoder.Decode(&shadow); err != nil {
		return RankingEnvelope{}, fmt.Errorf("ranking decode: %w", ErrInvalidRanking)
	}
	if err := shadowDecoder.Decode(&struct{}{}); err != io.EOF {
		return RankingEnvelope{}, fmt.Errorf("ranking decode: %w", ErrInvalidRanking)
	}
	var result RankingEnvelope
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return RankingEnvelope{}, fmt.Errorf("ranking decode: %w", ErrInvalidRanking)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return RankingEnvelope{}, fmt.Errorf("ranking decode: %w", ErrInvalidRanking)
	}
	if err := validateRanking(result, shadow, scope, bankID, period); err != nil {
		return RankingEnvelope{}, err
	}
	return result, nil
}

// rankingShadowEnvelope mirrors the internal ranking contract (quizcraft.yaml
// RankingPage) with entries decoded into raw JSON so user_id presence can be
// validated independently of the typed *string decode.
type rankingShadowEnvelope struct {
	RequestID string            `json:"request_id"`
	Data      rankingShadowPage `json:"data"`
}

type rankingShadowPage struct {
	Scope   string               `json:"scope"`
	BankID  string               `json:"bank_id,omitempty"`
	Period  RankingPeriod        `json:"period"`
	Metric  string               `json:"metric"`
	Entries []rankingShadowEntry `json:"entries"`
}

type rankingShadowEntry struct {
	Rank               int64           `json:"rank"`
	UserID             json.RawMessage `json:"user_id"`
	GuestKey           json.RawMessage `json:"guest_key"`
	CorrectAnswerCount int64           `json:"correct_answer_count"`
	Accuracy           json.RawMessage `json:"accuracy"`
}

func (c *Client) portalRead(ctx context.Context, actorUserID, requestID, path string) (*http.Response, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || strings.TrimSpace(requestID) == "" {
		return nil, ErrPortalReadUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, ErrPortalReadUnavailable
	}
	actorUserID = strings.TrimSpace(actorUserID)
	if actorUserID == "" {
		actorUserID = AnonymousCatalogActor
	}
	req.Header.Set("X-Actor-User-Id", actorUserID)
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("X-Permission-Code", PortalReadPermission)
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "quizcraft")
	if err := c.signer.Sign(req); err != nil {
		return nil, fmt.Errorf("portal read sign: %w", ErrPortalReadUnavailable)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("portal read request: %w", ErrPortalReadUnavailable)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp, nil
	case http.StatusUnauthorized:
		_ = resp.Body.Close()
		return nil, ErrPortalReadUnauthorized
	case http.StatusForbidden:
		_ = resp.Body.Close()
		return nil, ErrPortalReadForbidden
	default:
		_ = resp.Body.Close()
		return nil, fmt.Errorf("portal read status %d: %w", resp.StatusCode, ErrPortalReadUnavailable)
	}
}

func validateCatalog(result BankListEnvelope) error {
	for _, bank := range result.Data {
		if bank.BankID == "" || bank.BankVersionID == "" || bank.BankKey == "" || bank.Name == "" || len(bank.ContentSHA256) != 64 || bank.QuestionCount < 0 || bank.Chapters == nil {
			return ErrInvalidCatalog
		}
		for _, chapter := range bank.Chapters {
			if chapter.ID == "" || chapter.Name == "" {
				return ErrInvalidCatalog
			}
		}
		if bank.ObjectiveDifficulty != nil && !validObjectiveDifficulty(*bank.ObjectiveDifficulty) {
			return ErrInvalidCatalog
		}
		if bank.CommunityDifficulty != nil && !validCommunityDifficulty(*bank.CommunityDifficulty) {
			return ErrInvalidCatalog
		}
	}
	return nil
}

// PublicBankDifficulty reads one published bank's public difficulty aggregates
// without attaching any browser session identity.
func (c *Client) PublicBankDifficulty(ctx context.Context, requestID, bankID string) (BankDifficultyEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || strings.TrimSpace(requestID) == "" || !validUUID(bankID) {
		return BankDifficultyEnvelope{}, ErrPortalReadUnavailable
	}
	path := strings.Replace(GetBankDifficultyPath, "{bank_id}", url.PathEscape(bankID), 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return BankDifficultyEnvelope{}, ErrPortalReadUnavailable
	}
	req.Header.Set("X-Actor-User-Id", AnonymousCatalogActor)
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("X-Permission-Code", PortalReadPermission)
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "quizcraft")
	if err := c.signer.Sign(req); err != nil {
		return BankDifficultyEnvelope{}, fmt.Errorf("bank difficulty sign: %w", ErrPortalReadUnavailable)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return BankDifficultyEnvelope{}, fmt.Errorf("bank difficulty request: %w", ErrPortalReadUnavailable)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return BankDifficultyEnvelope{}, ErrDifficultyNotFound
	case http.StatusUnauthorized:
		return BankDifficultyEnvelope{}, ErrPortalReadUnauthorized
	case http.StatusForbidden:
		return BankDifficultyEnvelope{}, ErrPortalReadForbidden
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return BankDifficultyEnvelope{}, fmt.Errorf("bank difficulty status %d: %w", resp.StatusCode, ErrPortalReadUnavailable)
	}
	return decodeBankDifficultyResponse(resp.Body, bankID)
}

// PortalBankDifficulty reads one published bank's difficulty aggregates plus
// the signed-in actor's rating eligibility and current rating.
func (c *Client) PortalBankDifficulty(ctx context.Context, actorUserID, requestID, bankID string) (BankDifficultyEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" || !validUUID(bankID) {
		return BankDifficultyEnvelope{}, ErrStatsUnauthorized
	}
	path := strings.Replace(GetPortalBankDifficultyPath, "{bank_id}", url.PathEscape(bankID), 1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return BankDifficultyEnvelope{}, ErrStatsUnavailable
	}
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("X-Permission-Code", PortalReadPermission)
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "quizcraft")
	if err := c.signer.SignWithActor(req, actorUserID); err != nil {
		return BankDifficultyEnvelope{}, fmt.Errorf("portal bank difficulty sign: %w", ErrStatsUnavailable)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return BankDifficultyEnvelope{}, fmt.Errorf("portal bank difficulty request: %w", ErrStatsUnavailable)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return BankDifficultyEnvelope{}, ErrDifficultyNotFound
	case http.StatusUnauthorized, http.StatusForbidden:
		return BankDifficultyEnvelope{}, fmt.Errorf("portal bank difficulty auth: %w", ErrStatsUnavailable)
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return BankDifficultyEnvelope{}, fmt.Errorf("portal bank difficulty status %d: %w", resp.StatusCode, ErrStatsUnavailable)
	}
	return decodeBankDifficultyResponse(resp.Body, bankID)
}

func decodeBankDifficultyResponse(body io.Reader, expectedBankID string) (BankDifficultyEnvelope, error) {
	var result BankDifficultyEnvelope
	decoder := json.NewDecoder(io.LimitReader(body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return BankDifficultyEnvelope{}, fmt.Errorf("bank difficulty decode: %w", ErrInvalidPortalRead)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return BankDifficultyEnvelope{}, fmt.Errorf("bank difficulty trailing decode: %w", ErrInvalidPortalRead)
	}
	if err := validateBankDifficulty(result, expectedBankID); err != nil {
		return BankDifficultyEnvelope{}, err
	}
	return result, nil
}

func validateBankDifficulty(result BankDifficultyEnvelope, expectedBankID string) error {
	detail := result.Data
	if strings.TrimSpace(result.RequestID) == "" ||
		!validUUID(detail.BankID) ||
		(expectedBankID != "" && detail.BankID != expectedBankID) ||
		!validObjectiveDifficulty(detail.ObjectiveDifficulty) ||
		!validCommunityDifficulty(detail.CommunityDifficulty) ||
		detail.AnsweredCount < 0 ||
		detail.RequiredCount < 1 ||
		detail.CompletedSessionCount < 0 ||
		detail.RequiredSessions < 1 {
		return ErrInvalidPortalRead
	}
	if detail.MyRating != nil && (*detail.MyRating < 1 || *detail.MyRating > 3) {
		return ErrInvalidPortalRead
	}
	if detail.MyRatingUpdatedAt != nil {
		if detail.MyRating == nil {
			return ErrInvalidPortalRead
		}
		if _, err := time.Parse(time.RFC3339Nano, *detail.MyRatingUpdatedAt); err != nil {
			return ErrInvalidPortalRead
		}
	}
	return nil
}

func validDifficultyLevel(level string) bool {
	return level == "easy" || level == "medium" || level == "hard" || level == "insufficient_data"
}

func validObjectiveDifficulty(value ObjectiveDifficulty) bool {
	if !validDifficultyLevel(value.Level) || value.SampleCount < 0 {
		return false
	}
	if value.CorrectRate != nil && (*value.CorrectRate < 0 || *value.CorrectRate > 1) {
		return false
	}
	if value.Level == "insufficient_data" && value.CorrectRate != nil {
		return false
	}
	if value.Level != "insufficient_data" && value.CorrectRate == nil {
		return false
	}
	return true
}

func validCommunityDifficulty(value CommunityDifficulty) bool {
	if !validDifficultyLevel(value.SummaryLevel) || value.RatingCount < 0 || value.Distribution.Easy < 0 || value.Distribution.Medium < 0 || value.Distribution.Hard < 0 {
		return false
	}
	if value.Distribution.Easy+value.Distribution.Medium+value.Distribution.Hard != value.RatingCount {
		return false
	}
	if value.RatingCount == 0 && value.AverageScore != nil {
		return false
	}
	if value.RatingCount > 0 && (value.AverageScore == nil || *value.AverageScore < 1 || *value.AverageScore > 3) {
		return false
	}
	return true
}

// PersonalStats reads one signed-in Portal user's fact-derived Practice
// statistics. Empty totals and an empty mastery list are valid success states;
// no legacy or mock-shaped response is ever accepted as a fallback.
func (c *Client) PersonalStats(ctx context.Context, actorUserID, requestID string) (PersonalPracticeStatsEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || strings.TrimSpace(requestID) == "" {
		return PersonalPracticeStatsEnvelope{}, ErrStatsUnavailable
	}
	actorUserID = strings.TrimSpace(actorUserID)
	if !validUUID(actorUserID) {
		return PersonalPracticeStatsEnvelope{}, ErrStatsUnauthorized
	}
	resp, err := c.actorBoundRead(ctx, GetPersonalPracticeStatsPath, actorUserID, requestID, PortalReadPermission)
	if err != nil {
		return PersonalPracticeStatsEnvelope{}, err
	}
	defer resp.Body.Close()

	var raw struct {
		RequestID string          `json:"request_id"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&raw); err != nil {
		return PersonalPracticeStatsEnvelope{}, fmt.Errorf("stats decode: %w", ErrInvalidStats)
	}
	if strings.TrimSpace(raw.RequestID) == "" || len(raw.Data) == 0 || string(raw.Data) == "null" {
		return PersonalPracticeStatsEnvelope{}, ErrInvalidStats
	}
	var result PersonalPracticeStatsEnvelope
	if err := json.Unmarshal(raw.Data, &result.Data); err != nil {
		return PersonalPracticeStatsEnvelope{}, ErrInvalidStats
	}
	result.RequestID = raw.RequestID
	if err := validatePersonalStats(result); err != nil {
		return PersonalPracticeStatsEnvelope{}, err
	}
	return result, nil
}

// FeedbackStatus reads one signed-in user's persisted correction processing
// status. Like PersonalStats it is actor-bound: Core rejects the read unless
// the actor UUID is the sixth HMAC canonical line, so a feedback id from
// another account is indistinguishable from a missing one.
func (c *Client) FeedbackStatus(ctx context.Context, actorUserID, requestID, feedbackID string) (FeedbackStatusEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" || !validUUID(feedbackID) {
		return FeedbackStatusEnvelope{}, ErrStatsUnauthorized
	}
	path := strings.Replace(GetPortalPracticeFeedbackStatusPath, "{feedback_id}", url.PathEscape(feedbackID), 1)
	resp, err := c.actorBoundRead(ctx, path, actorUserID, requestID, PortalReadPermission)
	if err != nil {
		return FeedbackStatusEnvelope{}, err
	}
	defer resp.Body.Close()

	var result FeedbackStatusEnvelope
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return FeedbackStatusEnvelope{}, fmt.Errorf("feedback status decode: %w", ErrInvalidStats)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return FeedbackStatusEnvelope{}, fmt.Errorf("feedback status decode: %w", ErrInvalidStats)
	}
	if err := validateFeedbackStatus(result, feedbackID); err != nil {
		return FeedbackStatusEnvelope{}, err
	}
	return result, nil
}

// FavoritesOverview reads the signed-in user's per-bank favorite folders
// through the six-part actor-bound read contract.
func (c *Client) FavoritesOverview(ctx context.Context, actorUserID, requestID string) (FavoritesOverviewEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" {
		return FavoritesOverviewEnvelope{}, ErrStatsUnauthorized
	}
	resp, err := c.actorBoundRead(ctx, GetPortalFavoritesOverviewPath, actorUserID, requestID, PortalReadPermission)
	if err != nil {
		return FavoritesOverviewEnvelope{}, err
	}
	defer resp.Body.Close()
	var result FavoritesOverviewEnvelope
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return FavoritesOverviewEnvelope{}, fmt.Errorf("favorites overview decode: %w", ErrInvalidStats)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return FavoritesOverviewEnvelope{}, fmt.Errorf("favorites overview decode: %w", ErrInvalidStats)
	}
	if strings.TrimSpace(result.RequestID) == "" {
		return FavoritesOverviewEnvelope{}, fmt.Errorf("favorites overview request id: %w", ErrInvalidStats)
	}
	for _, folder := range result.Data {
		if !validUUID(folder.BankID) || strings.TrimSpace(folder.BankName) == "" || folder.AvailableCount < 0 || folder.UnavailableCount < 0 {
			return FavoritesOverviewEnvelope{}, fmt.Errorf("favorites overview folder: %w", ErrInvalidStats)
		}
	}
	return result, nil
}

// FavoriteList reads one bank's favorite references for the signed-in actor.
func (c *Client) FavoriteList(ctx context.Context, actorUserID, requestID, bankID string) (FavoriteListEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" || !validUUID(bankID) {
		return FavoriteListEnvelope{}, ErrStatsUnauthorized
	}
	path := strings.Replace(ListPortalFavoriteQuestionsPath, "{bank_id}", url.PathEscape(bankID), 1)
	resp, err := c.actorBoundRead(ctx, path, actorUserID, requestID, PortalReadPermission)
	if err != nil {
		return FavoriteListEnvelope{}, err
	}
	defer resp.Body.Close()
	var result FavoriteListEnvelope
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return FavoriteListEnvelope{}, fmt.Errorf("favorites list decode: %w", ErrInvalidStats)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return FavoriteListEnvelope{}, fmt.Errorf("favorites list decode: %w", ErrInvalidStats)
	}
	if strings.TrimSpace(result.RequestID) == "" {
		return FavoriteListEnvelope{}, fmt.Errorf("favorites list request id: %w", ErrInvalidStats)
	}
	for _, item := range result.Data {
		if !validUUID(item.BankID) || item.BankID != bankID || !validUUID(item.QuestionID) {
			return FavoriteListEnvelope{}, fmt.Errorf("favorites list item: %w", ErrInvalidStats)
		}
		if item.QuestionVersionID != "" && !validUUID(item.QuestionVersionID) {
			return FavoriteListEnvelope{}, fmt.Errorf("favorites list item version: %w", ErrInvalidStats)
		}
	}
	return result, nil
}

// actorBoundRead performs the six-part actor-bound signed GET shared by every
// signed-in practice read (personal stats, feedback status, favorites). The
// actor UUID is the sixth HMAC canonical line, so Core rejects a request
// unless it is a valid UUID. Returns the response with the body still open;
// the caller decodes and validates the typed envelope.
func (c *Client) actorBoundRead(ctx context.Context, path, actorUserID, requestID, permissionCode string) (*http.Response, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" {
		return nil, ErrStatsUnauthorized
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, ErrStatsUnavailable
	}
	req.Header.Set("X-Request-Id", requestID)
	req.Header.Set("X-Permission-Code", permissionCode)
	req.Header.Set("X-Scope-Kind", "product")
	req.Header.Set("X-Product-Code", "quizcraft")
	if err := c.signer.SignWithActor(req, actorUserID); err != nil {
		return nil, fmt.Errorf("portal actor read %s sign: %w", path, ErrStatsUnavailable)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("portal actor read %s request: %w", path, ErrStatsUnavailable)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp, nil
	case http.StatusUnauthorized, http.StatusForbidden:
		_ = resp.Body.Close()
		// Portal Gateway has already authenticated the browser. A Core
		// 401/403 here is an internal service-auth failure,
		// never evidence that the browser should be asked to sign in again.
		return nil, fmt.Errorf("portal actor read %s service authentication: %w", path, ErrStatsUnavailable)
	default:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		return nil, fmt.Errorf("portal actor read %s status %d: %w", path, resp.StatusCode, ErrStatsUnavailable)
	}
}

func validateFeedbackStatus(result FeedbackStatusEnvelope, expectedFeedbackID string) error {
	status := result.Data
	if strings.TrimSpace(result.RequestID) == "" || !validUUID(status.FeedbackID) || status.FeedbackID != expectedFeedbackID || !validUUID(status.BankID) || !validUUID(status.QuestionID) || !validUUID(status.QuestionVersionID) || !validFeedbackCategory(status.Category) || !validFeedbackStatus(status.Status) || strings.TrimSpace(status.CreatedAt) == "" || strings.TrimSpace(status.UpdatedAt) == "" {
		return ErrInvalidStats
	}
	return nil
}

func validFeedbackCategory(value string) bool {
	switch value {
	case "wrong_answer", "explanation_issue", "question_issue", "media_or_formula", "ambiguous", "typo", "outdated", "other":
		return true
	default:
		return false
	}
}

func validFeedbackStatus(value string) bool {
	switch value {
	case "pending", "in_progress", "blocked", "resolved", "archived":
		return true
	default:
		return false
	}
}

func validatePersonalStats(result PersonalPracticeStatsEnvelope) error {
	stats := result.Data
	if strings.TrimSpace(result.RequestID) == "" || stats.TotalAnswers < 0 || stats.CorrectAnswers < 0 || stats.CorrectAnswers > stats.TotalAnswers || stats.Accuracy < 0 || stats.Accuracy > 100 || stats.Accuracy != roundedPercent(stats.CorrectAnswers, stats.TotalAnswers) || stats.StreakDays < 0 || stats.Mastery == nil {
		return ErrInvalidStats
	}
	seenBanks := make(map[string]struct{}, len(stats.Mastery))
	for _, subject := range stats.Mastery {
		if !validUUID(subject.BankID) || strings.TrimSpace(subject.Label) == "" || subject.Value < 0 || subject.Value > 100 || subject.TotalQuestions < 0 || subject.CorrectQuestions < 0 || subject.CorrectQuestions > subject.TotalQuestions || subject.Value != roundedPercent(subject.CorrectQuestions, subject.TotalQuestions) {
			return ErrInvalidStats
		}
		if _, exists := seenBanks[subject.BankID]; exists {
			return ErrInvalidStats
		}
		seenBanks[subject.BankID] = struct{}{}
	}
	return nil
}

func roundedPercent(numerator, denominator int64) int {
	if numerator <= 0 || denominator <= 0 {
		return 0
	}
	value := (numerator*100 + denominator/2) / denominator
	if value > 100 {
		return 100
	}
	return int(value)
}

func validUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !(char >= '0' && char <= '9') && !(char >= 'a' && char <= 'f') && !(char >= 'A' && char <= 'F') {
			return false
		}
	}
	return true
}

func normalizeRankingPeriod(period RankingPeriod) (RankingPeriod, error) {
	if period == "" {
		return RankingPeriodWeekly, nil
	}
	if period != RankingPeriodWeekly && period != RankingPeriodLifetime {
		return "", ErrInvalidRanking
	}
	return period, nil
}

// validateRanking validates the internal ranking contract (ADR-0038): every
// entry must carry user_id and guest_key fields (present but nullable — a
// missing field is an old-contract Core response, never a guest), non-null
// user ids must be unique valid uuids, guest entries (user_id null) must carry
// a non-empty guest_key (their stable anonymous identity key) that is also
// unique, signed-in entries must carry guest_key null, ranks are
// non-decreasing, and correct-answer counts are monotone non-increasing.
// nickname/system_avatar are no longer part of the internal contract: the
// Gateway derives them and must never trust or forward an upstream label.
func validateRanking(result RankingEnvelope, shadow rankingShadowEnvelope, expectedScope, expectedBankID string, expectedPeriod RankingPeriod) error {
	if strings.TrimSpace(result.RequestID) == "" ||
		result.Data.Scope != expectedScope ||
		result.Data.Period != expectedPeriod ||
		result.Data.Metric != "correct_answer_count" ||
		result.Data.Entries == nil ||
		len(result.Data.Entries) > 100 ||
		len(shadow.Data.Entries) != len(result.Data.Entries) {
		return ErrInvalidRanking
	}
	if expectedScope == "bank" && result.Data.BankID != expectedBankID {
		return ErrInvalidRanking
	}
	if expectedScope == "overall" && result.Data.BankID != "" {
		return ErrInvalidRanking
	}
	previousRank := int64(0)
	previousCount := int64(-1)
	seenUserIDs := make(map[string]struct{}, len(result.Data.Entries))
	seenGuestKeys := make(map[string]struct{}, len(result.Data.Entries))
	for index, entry := range result.Data.Entries {
		shadowEntry := shadow.Data.Entries[index]
		if len(shadowEntry.Accuracy) > 0 && (entry.Accuracy == nil || *entry.Accuracy < 0 || *entry.Accuracy > 100) {
			return ErrInvalidRanking
		}
		if entry.Rank < 1 || entry.Rank < previousRank || len(shadowEntry.UserID) == 0 || len(shadowEntry.GuestKey) == 0 || entry.CorrectAnswerCount < 0 || previousCount >= 0 && entry.CorrectAnswerCount > previousCount {
			return ErrInvalidRanking
		}
		userIDNull := string(shadowEntry.UserID) == "null"
		guestKeyNull := string(shadowEntry.GuestKey) == "null"
		if userIDNull {
			// Guest learner: no user_id and a non-empty, unique guest_key
			// (the stable anonymous identity used to derive 游客x).
			if entry.UserID != nil || guestKeyNull || entry.GuestKey == nil || strings.TrimSpace(*entry.GuestKey) == "" {
				return ErrInvalidRanking
			}
			if _, exists := seenGuestKeys[*entry.GuestKey]; exists {
				return ErrInvalidRanking
			}
			seenGuestKeys[*entry.GuestKey] = struct{}{}
		} else {
			if entry.UserID == nil || !validUUID(*entry.UserID) {
				return ErrInvalidRanking
			}
			// Signed-in learner: guest_key must be present but null.
			if !guestKeyNull || entry.GuestKey != nil {
				return ErrInvalidRanking
			}
			if _, exists := seenUserIDs[*entry.UserID]; exists {
				return ErrInvalidRanking
			}
			seenUserIDs[*entry.UserID] = struct{}{}
		}
		previousRank = entry.Rank
		previousCount = entry.CorrectAnswerCount
	}
	return nil
}
