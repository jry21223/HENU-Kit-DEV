package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/redis/go-redis/v9"
)

const (
	publicLeaderboardRoute               = "/api/v1/public-leaderboard"
	submissionUploadIntentsRoute         = "/api/v1/submissions/upload-intents"
	submissionFinalizeRoute              = "/api/v1/submissions/{id}/finalize"
	submissionMineRoute                  = "/api/v1/submissions/mine"
	submissionWithdrawRoute              = "/api/v1/submissions/{id}/withdraw"
	consoleSubmissionsRoute              = "/api/v1/console/submissions"
	consoleSubmissionDetailRoute         = "/api/v1/console/submissions/{id}"
	consoleSubmissionDownloadGrantRoute  = "/api/v1/console/submissions/{id}/download-grant"
	consoleSubmissionApproveRoute        = "/api/v1/console/submissions/{id}/approve"
	consoleSubmissionRejectRoute         = "/api/v1/console/submissions/{id}/reject"
	consoleSubmissionRetryPRRoute        = "/api/v1/console/submissions/{id}/retry-pr"
	consoleContributionSeasonsRoute      = "/api/v1/console/contribution-seasons"
	consoleContributionSeasonUpdateRoute = "/api/v1/console/contribution-seasons/{id}"
	internalSubmissionIngestPayloadRoute = "/api/v1/internal/submissions/{id}/ingest-payload"
	internalSubmissionPRCallbackRoute    = "/api/v1/internal/submissions/{id}/pr-callback"

	maxSubmissionBytes = int64(100_000_000)
	ingestTokenTTL     = 15 * time.Minute
)

var (
	submissionExtensionPattern = regexp.MustCompile(`\.([pP][dD][fF]|[pP][pP][tT][xX]?|[dD][oO][cC][xX]|[mM][dD]|[tT][xX][tT]|[zZ][iI][pP])$`)
	seasonSlugPattern          = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)
	submissionNoncePattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	submissionSigPattern       = regexp.MustCompile(`^sha256=[0-9a-f]{64}$`)

	contactEmailPattern     = regexp.MustCompile(`(?i)[A-Z0-9._%+-]+\s*@\s*[A-Z0-9.-]+\.[A-Z]{2,}`)
	contactPhonePattern     = regexp.MustCompile(`(?:^|[^0-9])1[3-9][0-9]{9}(?:$|[^0-9])`)
	contactQQPattern        = regexp.MustCompile(`(?i)qq\s*[:：]?\s*[1-9][0-9]{4,11}`)
	contactWeChatPattern    = regexp.MustCompile(`微信\s*[:：]?`)
	contactStudentIDPattern = regexp.MustCompile(`(?:^|[^0-9])[0-9]{10,12}(?:$|[^0-9])`)
	contactKeywordPattern   = regexp.MustCompile(`联系方式|联系邮箱|联系电话|手机号|二维码|学号`)
)

var materialTypeToPublishableRole = map[string]string{
	"handout":  "复习讲义",
	"exam":     "往年真题",
	"slides":   "课件",
	"exercise": "题库练习",
	"answer":   "答案解析",
	"note":     "笔记总结",
	"textbook": "电子版教材",
}

var allowedSubmissionSourceTypes = map[string]bool{
	"teacher-courseware": true,
	"teacher-handout":    true,
	"course-group":       true,
	"student-recall":     true,
	"community-note":     true,
	"personal-note":      true,
	"doc-converted":      true,
	"other":              true,
}

var allowedSubmissionLicenseStatuses = map[string]bool{
	"learning-reference":        true,
	"public-review-only":        true,
	"authorized-redistribution": true,
}

var allowedSubmissionReviewStatuses = map[string]bool{
	"basic-reviewed": true,
	"verified":       true,
}

var allowedSubmissionStatuses = map[string]bool{
	"uploading":      true,
	"pending_review": true,
	"pr_creating":    true,
	"pr_open":        true,
	"published":      true,
	"rejected":       true,
	"withdrawn":      true,
	"pr_failed":      true,
}

var reservedSubmissionSubjects = map[string]bool{
	".git":                     true,
	".github":                  true,
	"docs":                     true,
	"scripts":                  true,
	"skills":                   true,
	"tests":                    true,
	".public-materials-export": true,
}

type MaterialAttribution struct {
	Authors    []string `json:"authors,omitempty"`
	Collectors []string `json:"collectors,omitempty"`
}

func (a MaterialAttribution) Empty() bool {
	return len(a.Authors) == 0 && len(a.Collectors) == 0
}

type SubmissionRateLimitConfig struct {
	UploadIntentLimit  int
	UploadIntentWindow time.Duration
	FinalizeLimit      int
	FinalizeWindow     time.Duration
}

func defaultSubmissionRateLimits() SubmissionRateLimitConfig {
	return SubmissionRateLimitConfig{
		UploadIntentLimit:  20,
		UploadIntentWindow: time.Hour,
		FinalizeLimit:      30,
		FinalizeWindow:     time.Hour,
	}
}

type LibrarySubmission struct {
	ID                  string     `json:"id"`
	Status              string     `json:"status"`
	Subject             string     `json:"subject"`
	MaterialType        string     `json:"material_type"`
	Title               string     `json:"title"`
	ProposedFilename    string     `json:"proposed_filename"`
	OriginalFilename    string     `json:"original_filename"`
	Year                string     `json:"year,omitempty"`
	College             string     `json:"college,omitempty"`
	ByteSize            int64      `json:"byte_size"`
	SHA256              string     `json:"sha256"`
	AttributionMode     string     `json:"attribution_mode"`
	AttributionRole     string     `json:"attribution_role"`
	PublicDisplayName   string     `json:"public_display_name"`
	SourceType          string     `json:"source_type"`
	SourceNote          string     `json:"source_note"`
	LicenseStatus       string     `json:"license_status"`
	NoPIIConfirmed      bool       `json:"no_pii_confirmed"`
	CopyrightConfirmed  bool       `json:"copyright_confirmed"`
	ReviewNote          *string    `json:"review_note"`
	ReviewedAt          *time.Time `json:"reviewed_at"`
	GitHubPRNumber      *int       `json:"github_pr_number"`
	GitHubPRURL         *string    `json:"github_pr_url"`
	PublishedMaterialID *string    `json:"published_material_id"`
	PublishedAt         *time.Time `json:"published_at"`
	SeasonID            *string    `json:"season_id"`
	Version             int        `json:"version"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

type ConsoleLibrarySubmission struct {
	ID                  string     `json:"id"`
	SubmitterUserID     string     `json:"submitter_user_id"`
	Status              string     `json:"status"`
	Subject             string     `json:"subject"`
	MaterialType        string     `json:"material_type"`
	Title               string     `json:"title"`
	ProposedFilename    string     `json:"proposed_filename"`
	OriginalFilename    string     `json:"original_filename"`
	ContentType         string     `json:"content_type"`
	Year                string     `json:"year,omitempty"`
	College             string     `json:"college,omitempty"`
	ByteSize            int64      `json:"byte_size"`
	SHA256              string     `json:"sha256"`
	OSSObjectKey        string     `json:"oss_object_key"`
	AttributionMode     string     `json:"attribution_mode"`
	AttributionRole     string     `json:"attribution_role"`
	PublicDisplayName   string     `json:"public_display_name"`
	SourceType          string     `json:"source_type"`
	SourceNote          string     `json:"source_note"`
	LicenseStatus       string     `json:"license_status"`
	ReviewStatus        *string    `json:"review_status"`
	NoPIIConfirmed      bool       `json:"no_pii_confirmed"`
	CopyrightConfirmed  bool       `json:"copyright_confirmed"`
	ReviewerUserID      *string    `json:"reviewer_user_id"`
	ReviewNote          *string    `json:"review_note"`
	ReviewedAt          *time.Time `json:"reviewed_at"`
	GitHubPRNumber      *int       `json:"github_pr_number"`
	GitHubPRURL         *string    `json:"github_pr_url"`
	GitHubBranch        *string    `json:"github_branch"`
	PRError             *string    `json:"pr_error"`
	PublishedReleaseID  *string    `json:"published_release_id"`
	PublishedMaterialID *string    `json:"published_material_id"`
	PublishedAt         *time.Time `json:"published_at"`
	SeasonID            *string    `json:"season_id"`
	Version             int        `json:"version"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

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

type submissionRow struct {
	ConsoleLibrarySubmission
	OSSVersionID          *string
	IngestTokenHash       *string
	IngestTokenExpiresAt  *time.Time
	IngestTokenConsumedAt *time.Time
}

func (s submissionRow) toPortal() LibrarySubmission {
	return LibrarySubmission{
		ID:                  s.ID,
		Status:              s.Status,
		Subject:             s.Subject,
		MaterialType:        s.MaterialType,
		Title:               s.Title,
		ProposedFilename:    s.ProposedFilename,
		OriginalFilename:    s.OriginalFilename,
		Year:                s.Year,
		College:             s.College,
		ByteSize:            s.ByteSize,
		SHA256:              s.SHA256,
		AttributionMode:     s.AttributionMode,
		AttributionRole:     s.AttributionRole,
		PublicDisplayName:   s.PublicDisplayName,
		SourceType:          s.SourceType,
		SourceNote:          s.SourceNote,
		LicenseStatus:       s.LicenseStatus,
		NoPIIConfirmed:      s.NoPIIConfirmed,
		CopyrightConfirmed:  s.CopyrightConfirmed,
		ReviewNote:          s.ReviewNote,
		ReviewedAt:          s.ReviewedAt,
		GitHubPRNumber:      s.GitHubPRNumber,
		GitHubPRURL:         s.GitHubPRURL,
		PublishedMaterialID: s.PublishedMaterialID,
		PublishedAt:         s.PublishedAt,
		SeasonID:            s.SeasonID,
		Version:             s.Version,
		CreatedAt:           s.CreatedAt,
		UpdatedAt:           s.UpdatedAt,
	}
}

const submissionSelectColumns = `
	id::text, submitter_user_id::text, status, subject, material_type, title,
	proposed_filename, original_filename, content_type, year, college, byte_size,
	sha256, oss_object_key, oss_version_id, attribution_mode, attribution_role, public_display_name,
	source_type, source_note, license_status, review_status, no_pii_confirmed,
	copyright_confirmed, reviewer_user_id::text, review_note, reviewed_at,
	github_pr_number, github_pr_url, github_branch, pr_error, published_release_id,
	published_material_id::text, published_at, season_id::text, version, created_at, updated_at,
	ingest_token_hash, ingest_token_expires_at, ingest_token_consumed_at
`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanSubmissionRow(scanner rowScanner) (submissionRow, error) {
	var row submissionRow
	err := scanner.Scan(
		&row.ID, &row.SubmitterUserID, &row.Status, &row.Subject, &row.MaterialType, &row.Title,
		&row.ProposedFilename, &row.OriginalFilename, &row.ContentType, &row.Year, &row.College, &row.ByteSize,
		&row.SHA256, &row.OSSObjectKey, &row.OSSVersionID, &row.AttributionMode, &row.AttributionRole, &row.PublicDisplayName,
		&row.SourceType, &row.SourceNote, &row.LicenseStatus, &row.ReviewStatus, &row.NoPIIConfirmed,
		&row.CopyrightConfirmed, &row.ReviewerUserID, &row.ReviewNote, &row.ReviewedAt,
		&row.GitHubPRNumber, &row.GitHubPRURL, &row.GitHubBranch, &row.PRError, &row.PublishedReleaseID,
		&row.PublishedMaterialID, &row.PublishedAt, &row.SeasonID, &row.Version, &row.CreatedAt, &row.UpdatedAt,
		&row.IngestTokenHash, &row.IngestTokenExpiresAt, &row.IngestTokenConsumedAt,
	)
	return row, err
}

func hasControlOrInvalidUTF8(value string) bool {
	if !utf8.ValidString(value) {
		return true
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// safeSubmissionText validates non-empty submission/season strings by character
// (rune) count rather than UTF-8 byte length, matching OpenAPI maxLength and
// PostgreSQL char_length while rejecting NUL and control characters.
func safeSubmissionText(value string, maxRunes int) bool {
	if value == "" || strings.TrimSpace(value) != value || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	return !hasControlOrInvalidUTF8(value)
}

// safeSubmissionNote validates note/summary strings by rune count while
// rejecting NUL and control characters so invalid text returns 400 instead of 503.
func safeSubmissionNote(value string, maxRunes int, allowEmpty bool) bool {
	if value == "" {
		return allowEmpty
	}
	if strings.TrimSpace(value) != value || utf8.RuneCountInString(value) > maxRunes {
		return false
	}
	return !hasControlOrInvalidUTF8(value)
}

// safeSubmissionSubject enforces both ActivatePublicRelease's manifest byte
// limit (safeText <= 160 bytes) and upstream scripts/ingest-submission.mjs
// validateNaming rules (no unsafe characters, no leading '.', no '..', and no
// reserved repository directory names).
func safeSubmissionSubject(value string) bool {
	if !safeSubmissionText(value, 160) || !safeText(value, 160) {
		return false
	}
	if strings.HasPrefix(value, ".") || strings.Contains(value, "..") || unsafeDownloadFileNamePattern.MatchString(value) {
		return false
	}
	if reservedSubmissionSubjects[strings.ToLower(value)] {
		return false
	}
	return true
}

// safeSubmissionTitle enforces both the contract rune limit (<= 255) and
// ActivatePublicRelease's exact manifest title validators: full title <= 255
// bytes and extension-stripped presentation title <= 200 bytes (non-empty).
func safeSubmissionTitle(value string) bool {
	if !safeSubmissionText(value, 255) || !safeText(value, 255) {
		return false
	}
	stripped := strings.TrimSuffix(value, path.Ext(value))
	return safeText(stripped, 200)
}

// safeSubmissionFileName enforces ActivatePublicRelease's safeDownloadFileName
// (<= 255 bytes, no leading '.', no unsafe chars, no temporary-name patterns)
// plus upstream validateNaming's rejection of '..' anywhere in the filename.
func safeSubmissionFileName(value string) bool {
	if !safeSubmissionText(value, 255) || !safeDownloadFileName(value) || strings.Contains(value, "..") {
		return false
	}
	return true
}

func validateSubmissionManifestPath(subject, materialType, proposedFilename string) bool {
	role, ok := materialTypeToPublishableRole[materialType]
	if !ok {
		return false
	}
	return safePublicPath(subject + "/" + role + "/" + proposedFilename)
}

func containsContactDetails(value string) bool {
	return contactEmailPattern.MatchString(value) ||
		contactPhonePattern.MatchString(value) ||
		contactQQPattern.MatchString(value) ||
		contactWeChatPattern.MatchString(value) ||
		contactStudentIDPattern.MatchString(value) ||
		contactKeywordPattern.MatchString(value)
}

func deriveProposedFilename(subject, materialType, originalFilename string) (string, string) {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(originalFilename)))
	base := strings.TrimSpace(originalFilename)
	if safeSubmissionFileName(base) && submissionExtensionPattern.MatchString(base) {
		return base, safeStagingFileName(base, ext)
	}
	cleanSubject := strings.TrimSpace(subject)
	role := materialTypeToPublishableRole[materialType]
	fallback := fmt.Sprintf("%s_%s%s", cleanSubject, role, ext)
	if !safeSubmissionFileName(fallback) {
		fallback = "material" + ext
	}
	return fallback, safeStagingFileName(fallback, ext)
}

func safeStagingFileName(filename, ext string) string {
	name := strings.TrimSpace(path.Base(filename))
	if safeSubmissionFileName(name) && len(name) <= 180 {
		return name
	}
	return "upload" + ext
}

func requirePortalActor(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	raw := strings.TrimSpace(r.Header.Get("X-Actor-User-Id"))
	userID, err := uuid.Parse(raw)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "authenticated actor user id is required")
		return uuid.Nil, false
	}
	return userID, true
}

func requireIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if utf8.RuneCountInString(key) < 8 || !safeSubmissionText(key, 200) {
		writeError(w, r, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "Idempotency-Key is required")
		return "", false
	}
	return key, true
}

// slidingWindowRateLimitScript atomically prunes expired entries, checks the
// limit, and records the new timestamped member in a single Redis eval so
// concurrent requests cannot race past the quota. Uses millisecond timestamps
// which stay exact within IEEE-754 double / Lua 5.1 number precision.
var slidingWindowRateLimitScript = redis.NewScript(`
local key = KEYS[1]
local window_start = tonumber(ARGV[1])
local now_ms = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local member = ARGV[4]
local expire_sec = tonumber(ARGV[5])

redis.call('ZREMRANGEBYSCORE', key, '-inf', window_start)
local count = redis.call('ZCARD', key)
if count >= limit then
  local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
  local oldest_score = "0"
  if oldest[2] then
    oldest_score = tostring(oldest[2])
  end
  return {0, oldest_score}
end
redis.call('ZADD', key, now_ms, member)
redis.call('EXPIRE', key, expire_sec)
return {1, "0"}
`)

func (h *service) checkSubmissionRateLimit(w http.ResponseWriter, r *http.Request, userID uuid.UUID, operation string, limit int, window time.Duration) bool {
	if limit <= 0 || window <= 0 {
		return true
	}
	now := h.now().UTC()
	nowMs := now.UnixMilli()
	windowStartMs := now.Add(-window).UnixMilli()
	expireSec := int64((window + time.Minute).Seconds())
	if expireSec < 1 {
		expireSec = 60
	}
	key := fmt.Sprintf("library:ratelimit:%s:%s", operation, userID.String())
	member := fmt.Sprintf("%d:%s", nowMs, uuid.NewString())

	rawRes, err := slidingWindowRateLimitScript.Run(
		r.Context(),
		h.redis,
		[]string{key},
		windowStartMs,
		nowMs,
		limit,
		member,
		expireSec,
	).Result()
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "rate limit store is unavailable")
		return false
	}
	resSlice, ok := rawRes.([]any)
	if !ok || len(resSlice) < 2 {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "rate limit store is unavailable")
		return false
	}
	allowed, _ := resSlice[0].(int64)
	if allowed == 0 {
		retryAfter := int(window.Seconds())
		if oldestStr, ok := resSlice[1].(string); ok {
			if oldestMs, parseErr := strconv.ParseInt(strings.SplitN(oldestStr, ".", 2)[0], 10, 64); parseErr == nil && oldestMs > 0 {
				oldest := time.UnixMilli(oldestMs).UTC()
				if rem := int(oldest.Add(window).Sub(now).Seconds()) + 1; rem > 0 && rem < retryAfter {
					retryAfter = rem
				}
			}
		}
		if retryAfter < 1 {
			retryAfter = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, r, http.StatusTooManyRequests, "SUBMISSION_RATE_LIMITED", "请求过于频繁，请稍后再试")
		return false
	}
	return true
}

func (h *service) lookupSubmissionIdempotency(w http.ResponseWriter, r *http.Request, scope string, actorID uuid.UUID, method, route, key, reqHash string) (replayed bool, ok bool) {
	var existingHash string
	var statusCode int
	var respData []byte
	err := h.database.QueryRow(r.Context(), `
		SELECT request_hash, status_code, response_data
		FROM library_submission_idempotency
		WHERE scope = $1 AND actor_user_id = $2 AND method = $3 AND normalized_route = $4 AND idempotency_key = $5 AND expires_at > $6
	`, scope, actorID, method, route, key, h.now().UTC()).Scan(&existingHash, &statusCode, &respData)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, true
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "idempotency store is unavailable")
		return false, false
	}
	if existingHash != reqHash {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key was already used with a different payload")
		return false, false
	}
	var decoded any
	if err := json.Unmarshal(respData, &decoded); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "stored idempotency response is invalid")
		return false, false
	}
	writeData(w, r, statusCode, decoded)
	return true, true
}

func saveSubmissionIdempotencyTx(ctx context.Context, tx pgx.Tx, scope string, actorID uuid.UUID, method, route, key, reqHash string, statusCode int, data any, now time.Time) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO library_submission_idempotency
			(scope, actor_user_id, method, normalized_route, idempotency_key, request_hash, status_code, response_data, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10)
		ON CONFLICT (scope, actor_user_id, method, normalized_route, idempotency_key)
		DO UPDATE SET
			request_hash = EXCLUDED.request_hash,
			status_code = EXCLUDED.status_code,
			response_data = EXCLUDED.response_data,
			created_at = EXCLUDED.created_at,
			expires_at = EXCLUDED.expires_at
		WHERE library_submission_idempotency.expires_at <= $9
	`, scope, actorID, method, route, key, reqHash, statusCode, string(raw), now, now.Add(24*time.Hour))
	return err
}

func (h *service) checkDuplicateSHA256Tx(ctx context.Context, tx pgx.Tx, digest string, excludeSubmissionID *uuid.UUID) (bool, error) {
	var inCatalog bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM library_public_material_snapshots m
			JOIN library_public_releases r ON r.release_id = m.release_id
			WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
			  AND m.status = 'published' AND m.access_level = 'public_free'
			  AND m.sha256 = $1
		)
	`, digest).Scan(&inCatalog); err != nil {
		return false, err
	}
	if inCatalog {
		return true, nil
	}
	var inSubmissions bool
	if excludeSubmissionID != nil {
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM library_submissions
				WHERE sha256 = $1 AND status IN ('pending_review', 'pr_creating', 'pr_open', 'pr_failed', 'published') AND id <> $2
			)
		`, digest, *excludeSubmissionID).Scan(&inSubmissions); err != nil {
			return false, err
		}
	} else {
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM library_submissions
				WHERE sha256 = $1 AND status IN ('pending_review', 'pr_creating', 'pr_open', 'pr_failed', 'published')
			)
		`, digest).Scan(&inSubmissions); err != nil {
			return false, err
		}
	}
	return inSubmissions, nil
}

type uploadIntentRequest struct {
	Subject            string `json:"subject"`
	MaterialType       string `json:"material_type"`
	Title              string `json:"title"`
	OriginalFilename   string `json:"original_filename"`
	ContentType        string `json:"content_type"`
	ByteSize           int64  `json:"byte_size"`
	SHA256             string `json:"sha256"`
	Year               string `json:"year"`
	College            string `json:"college"`
	AttributionMode    string `json:"attribution_mode"`
	AttributionRole    string `json:"attribution_role"`
	PublicDisplayName  string `json:"public_display_name"`
	SourceType         string `json:"source_type"`
	SourceNote         string `json:"source_note"`
	LicenseStatus      string `json:"license_status"`
	NoPIIConfirmed     bool   `json:"no_pii_confirmed"`
	CopyrightConfirmed bool   `json:"copyright_confirmed"`
}

func (h *service) createSubmissionUploadIntent(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requirePortalActor(w, r)
	if !ok {
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	var req uploadIntentRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "portal", actorID, http.MethodPost, submissionUploadIntentsRoute, idemKey, reqHash); !ok || replayed {
		return
	}

	// Validate inputs before consuming rate-limit quota or presigning OSS URLs.
	if req.ByteSize < 1 || req.ByteSize > maxSubmissionBytes {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_FILE_TOO_LARGE", "单个投稿文件大小须在 1 字节至 100,000,000 字节（100 MB）之间")
		return
	}
	origName := strings.TrimSpace(req.OriginalFilename)
	if origName == "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请填写文件名后再上传")
		return
	}
	if hasControlOrInvalidUTF8(origName) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "文件名过长、包含不支持的字符或为临时文件名，请重命名后再上传")
		return
	}
	if !submissionExtensionPattern.MatchString(origName) {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_EXTENSION_NOT_ALLOWED", "仅支持 pdf、pptx、ppt、docx、md、txt、zip 格式文件")
		return
	}
	if !safeSubmissionFileName(origName) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "文件名过长、包含不支持的字符或为临时文件名，请重命名后再上传")
		return
	}
	req.Subject = strings.TrimSpace(req.Subject)
	req.Title = strings.TrimSpace(req.Title)
	req.ContentType = strings.TrimSpace(req.ContentType)
	req.Year = strings.TrimSpace(req.Year)
	req.College = strings.TrimSpace(req.College)
	req.SourceNote = strings.TrimSpace(req.SourceNote)
	req.SHA256 = strings.ToLower(strings.TrimSpace(req.SHA256))

	if _, validType := materialTypeToPublishableRole[req.MaterialType]; !validType {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料类型不受支持")
		return
	}
	if !safeSubmissionSubject(req.Subject) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "课程名称过长、包含不支持的字符或不可用，请精简并修改后再提交")
		return
	}
	if !safeSubmissionTitle(req.Title) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料标题过长或包含不支持的字符，请精简并修改后再提交")
		return
	}
	if !safeSubmissionText(req.ContentType, 160) || !digestPattern.MatchString(req.SHA256) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "文件类型或校验信息不合法，请重新选择文件后再提交")
		return
	}
	if (req.Year != "" && !safeSubmissionText(req.Year, 64)) || (req.College != "" && !safeSubmissionText(req.College, 120)) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "年份或学院字段不合法")
		return
	}
	if !allowedSubmissionSourceTypes[req.SourceType] || !allowedSubmissionLicenseStatuses[req.LicenseStatus] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料来源类型或授权边界不合法")
		return
	}
	if !safeSubmissionNote(req.SourceNote, 1000, false) || containsContactDetails(req.SourceNote) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请填写 1–1000 字的有效来源说明，不要换行，也不要包含个人联系方式")
		return
	}
	if !req.NoPIIConfirmed || !req.CopyrightConfirmed {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "须确认资料不含个人隐私且符合公开分享边界")
		return
	}
	if (req.AttributionMode != "named" && req.AttributionMode != "anonymous") || (req.AttributionRole != "collector" && req.AttributionRole != "author") {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_ATTRIBUTION_INVALID", "署名模式或角色不合法")
		return
	}
	displayName := ""
	if req.AttributionMode == "named" {
		displayName = strings.TrimSpace(req.PublicDisplayName)
		if !safeSubmissionText(displayName, 64) || containsContactDetails(displayName) {
			writeError(w, r, http.StatusBadRequest, "SUBMISSION_ATTRIBUTION_INVALID", "实名署名须为 1–64 个字符，且不得包含邮箱、手机号、QQ、微信号或学号")
			return
		}
	}

	proposedName, safeKeyFile := deriveProposedFilename(req.Subject, req.MaterialType, origName)
	if !safeSubmissionFileName(proposedName) || !validateSubmissionManifestPath(req.Subject, req.MaterialType, proposedName) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "课程名称或文件名过长，请精简后再提交")
		return
	}

	if !h.checkSubmissionRateLimit(w, r, actorID, "upload-intents", h.rateLimits.UploadIntentLimit, h.rateLimits.UploadIntentWindow) {
		return
	}
	if h.submissionStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "submission object store is not configured")
		return
	}

	subID := uuid.New()
	ossKey := submissionPendingPrefix + subID.String() + "/" + safeKeyFile
	if !validSubmissionObjectKey(ossKey) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "无法生成安全暂存路径")
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	dup, err := h.checkDuplicateSHA256Tx(r.Context(), tx, req.SHA256, nil)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to check duplicate material")
		return
	}
	if dup {
		writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "该文件已存在于资料库或审核队列中，无需重复投稿")
		return
	}

	signed, err := h.submissionStore.PresignSubmissionPut(r.Context(), ossKey, req.ContentType, submissionUploadPresignTTL)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to presign upload URL")
		return
	}

	now := h.now().UTC()
	row, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		INSERT INTO library_submissions (
			id, submitter_user_id, status, subject, material_type, title,
			proposed_filename, original_filename, content_type, year, college,
			byte_size, sha256, oss_object_key, attribution_mode, attribution_role,
			public_display_name, source_type, source_note, license_status,
			no_pii_confirmed, copyright_confirmed, version, created_at, updated_at
		) VALUES (
			$1, $2, 'uploading', $3, $4, $5,
			$6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15,
			$16, $17, $18, $19,
			true, true, 1, $20, $20
		) RETURNING `+submissionSelectColumns,
		subID, actorID, req.Subject, req.MaterialType, req.Title,
		proposedName, origName, req.ContentType, req.Year, req.College,
		req.ByteSize, req.SHA256, ossKey, req.AttributionMode, req.AttributionRole,
		displayName, req.SourceType, req.SourceNote, req.LicenseStatus, now,
	))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to persist submission")
		return
	}

	resp := map[string]any{
		"submission":     row.toPortal(),
		"upload_url":     signed.URL,
		"upload_method":  http.MethodPut,
		"upload_headers": signed.Headers,
		"expires_at":     signed.ExpiresAt.UTC().Format(time.RFC3339),
	}
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "portal", actorID, http.MethodPost, submissionUploadIntentsRoute, idemKey, reqHash, http.StatusCreated, resp, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit upload intent")
		return
	}
	writeData(w, r, http.StatusCreated, resp)
}

type finalizeSubmissionRequest struct {
	SHA256   string `json:"sha256"`
	ByteSize int64  `json:"byte_size"`
}

func (h *service) finalizeSubmission(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requirePortalActor(w, r)
	if !ok {
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req finalizeSubmissionRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/submissions/" + subID.String() + "/finalize"

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "portal", actorID, http.MethodPost, routeKey, idemKey, reqHash); !ok || replayed {
		return
	}
	req.SHA256 = strings.ToLower(strings.TrimSpace(req.SHA256))
	if req.ByteSize < 1 || req.ByteSize > maxSubmissionBytes {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_FILE_TOO_LARGE", "文件大小超出 100,000,000 字节上限")
		return
	}
	if !digestPattern.MatchString(req.SHA256) {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_DIGEST_MISMATCH", "文件 SHA-256 摘要格式无效")
		return
	}
	if !h.checkSubmissionRateLimit(w, r, actorID, "finalize", h.rateLimits.FinalizeLimit, h.rateLimits.FinalizeWindow) {
		return
	}
	if h.submissionStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "submission object store is not configured")
		return
	}

	// Read submission before touching OSS so we never hold a DB lock while streaming up to 100 MB.
	existing, err := scanSubmissionRow(h.database.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1
	`, subID))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && existing.SubmitterUserID != actorID.String()) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "未找到对应的投稿记录")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to load submission")
		return
	}
	if existing.Status != "uploading" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "当前投稿状态不可执行提交确认")
		return
	}
	if req.ByteSize != existing.ByteSize || req.SHA256 != existing.SHA256 {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_DIGEST_MISMATCH", "提交的文件大小或 SHA-256 与上传意图不一致")
		return
	}

	// Step 1: HeadObject fail-fast on existence and Content-Length.
	head, found, err := h.submissionStore.HeadSubmissionObject(r.Context(), existing.OSSObjectKey, "")
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to verify staged object")
		return
	}
	if !found {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_OBJECT_NOT_FOUND", "暂存文件尚未上传完成，请重新上传后再提交")
		return
	}
	if head.ContentLength < 1 || head.ContentLength > maxSubmissionBytes {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_FILE_TOO_LARGE", "实际上传文件大小超出 100,000,000 字节上限")
		return
	}
	if head.ContentLength != existing.ByteSize {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_DIGEST_MISMATCH", "实际上传文件大小与声明不一致")
		return
	}

	// Step 2: Stream GetObject directly into sha256.New() bounded at maxSubmissionBytes+1 (zero disk buffering)
	// and pin the exact OSS VersionId of the hashed object version so later overwrites cannot alter review/ingest.
	bodyStream, versionID, streamFound, err := h.submissionStore.OpenSubmissionObject(r.Context(), existing.OSSObjectKey)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to read staged object for digest verification")
		return
	}
	if !streamFound {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_OBJECT_NOT_FOUND", "暂存文件不存在，请重新上传后再提交")
		return
	}
	hasher := sha256.New()
	streamedBytes, copyErr := io.Copy(hasher, io.LimitReader(bodyStream, maxSubmissionBytes+1))
	_ = bodyStream.Close()
	if copyErr != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to stream staged object digest")
		return
	}
	if !safeObjectVersionID(versionID) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "staged object version id is unavailable")
		return
	}
	if streamedBytes > maxSubmissionBytes {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_FILE_TOO_LARGE", "实际上传文件大小超出 100,000,000 字节上限")
		return
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if streamedBytes != existing.ByteSize || actualSHA != existing.SHA256 {
		writeError(w, r, http.StatusBadRequest, "SUBMISSION_DIGEST_MISMATCH", "暂存文件内容校验失败，请重新上传")
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	locked, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1 AND submitter_user_id = $2 FOR UPDATE
	`, subID, actorID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "未找到对应的投稿记录")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to lock submission")
		return
	}
	if locked.Status != "uploading" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "当前投稿状态不可执行提交确认")
		return
	}

	dup, err := h.checkDuplicateSHA256Tx(r.Context(), tx, locked.SHA256, &subID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to check duplicate material")
		return
	}
	if dup {
		writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "该文件已存在于资料库或审核队列中")
		return
	}

	now := h.now().UTC()
	updated, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		UPDATE library_submissions
		SET status = 'pending_review', oss_version_id = $3, version = version + 1, updated_at = $2
		WHERE id = $1 AND status = 'uploading'
		RETURNING `+submissionSelectColumns,
		subID, now, versionID,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, r, http.StatusConflict, "SUBMISSION_DUPLICATE_MATERIAL", "该文件已存在于审核队列中")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to finalize submission")
		return
	}
	portalView := updated.toPortal()
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "portal", actorID, http.MethodPost, routeKey, idemKey, reqHash, http.StatusOK, portalView, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit finalize")
		return
	}
	writeData(w, r, http.StatusOK, portalView)
}

func (h *service) listMySubmissions(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requirePortalActor(w, r)
	if !ok {
		return
	}
	rows, err := h.database.Query(r.Context(), `
		SELECT `+submissionSelectColumns+`
		FROM library_submissions
		WHERE submitter_user_id = $1
		ORDER BY created_at DESC
		LIMIT 200
	`, actorID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to list submissions")
		return
	}
	defer rows.Close()
	submissions := make([]LibrarySubmission, 0)
	for rows.Next() {
		row, scanErr := scanSubmissionRow(rows)
		if scanErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to scan submission")
			return
		}
		submissions = append(submissions, row.toPortal())
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to iterate submissions")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"submissions": submissions})
}

type withdrawSubmissionRequest struct {
	Version int `json:"version"`
}

func (h *service) withdrawSubmission(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requirePortalActor(w, r)
	if !ok {
		return
	}
	idemKey, ok := requireIdempotencyKey(w, r)
	if !ok {
		return
	}
	subID, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission id is invalid")
		return
	}
	var req withdrawSubmissionRequest
	rawBody, ok := decode(w, r, &req)
	if !ok {
		return
	}
	if req.Version < 1 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "version must be >= 1")
		return
	}
	sum := sha256.Sum256(rawBody)
	reqHash := hex.EncodeToString(sum[:])
	routeKey := "/api/v1/submissions/" + subID.String() + "/withdraw"

	if replayed, ok := h.lookupSubmissionIdempotency(w, r, "portal", actorID, http.MethodPost, routeKey, idemKey, reqHash); !ok || replayed {
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "database is unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	locked, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		SELECT `+submissionSelectColumns+` FROM library_submissions WHERE id = $1 AND submitter_user_id = $2 FOR UPDATE
	`, subID, actorID))
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusNotFound, "SUBMISSION_NOT_FOUND", "未找到对应的投稿记录")
		return
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to lock submission")
		return
	}
	if locked.Version != req.Version {
		writeError(w, r, http.StatusConflict, "SUBMISSION_VERSION_CONFLICT", "投稿版本已变化，请刷新后重试")
		return
	}
	if locked.Status != "uploading" && locked.Status != "pending_review" {
		writeError(w, r, http.StatusConflict, "SUBMISSION_INVALID_STATE", "当前投稿状态不支持撤回")
		return
	}

	now := h.now().UTC()
	updated, err := scanSubmissionRow(tx.QueryRow(r.Context(), `
		UPDATE library_submissions
		SET status = 'withdrawn', version = version + 1, updated_at = $2
		WHERE id = $1
		RETURNING `+submissionSelectColumns,
		subID, now,
	))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to withdraw submission")
		return
	}
	portalView := updated.toPortal()
	if err := saveSubmissionIdempotencyTx(r.Context(), tx, "portal", actorID, http.MethodPost, routeKey, idemKey, reqHash, http.StatusOK, portalView, now); err != nil {
		writeError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "Idempotency-Key conflict")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit withdraw")
		return
	}
	writeData(w, r, http.StatusOK, portalView)
}
