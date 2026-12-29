package quizcraft

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	defaultFeedbackBoardLimit    = 20
	maxFeedbackBoardLimit        = 30
	feedbackBoardCacheTTL        = 45 * time.Second
	feedbackBoardCacheMaxEntries = 128
	feedbackBoardFallbackSummary = "已核验并处理"
	feedbackBoardFallbackChapter = "综合章节"
	feedbackBoardMaxSummaryRunes = 72
	feedbackBoardMaxChapterRunes = 64
)

var (
	feedbackBoardURLPattern = regexp.MustCompile(`(?i)(https?://|ftp://|www\.|\b[a-z0-9-]+\.(com|cn|net|org|io|me|top|xyz|vip|cc|tv|gg|edu)\b|t\.me/|b23\.tv/)`)
	feedbackBoardEmailRe    = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	feedbackBoardLongDigits = regexp.MustCompile(`\d{7,}`)
	feedbackBoardSQLiRe     = regexp.MustCompile(`(?i)('\s*or\s*'|"\s*or\s*"|\bor\s+1\s*=\s*1\b|\bunion\s+select\b|\bdrop\s+table\b|\bdelete\s+from\b|\binsert\s+into\b|\bselect\s+.+\s+from\b|information_schema|sleep\s*\(|benchmark\s*\(|--|/\*|\*/|;\s*drop\b)`)
	feedbackBoardJSProbeRe  = regexp.MustCompile(`(?i)(javascript:|vbscript:|data:text|onerror\s*=|onload\s*=|onclick\s*=|eval\s*\(|alert\s*\(|document\.cookie|window\.location)`)
	feedbackBoardNoiseRe    = regexp.MustCompile(`(?i)^(test|testing|demo|asdf|qwer|aaa+|111+|测试|测试一下|试试|路过|打卡|无|暂无|none|null|n/a|ok|好的?)$`)
)

var feedbackBoardBlockedKeywords = []string{
	"qq",
	"微信",
	"wechat",
	"微信号",
	"手机号",
	"电话号",
	"联系我",
	"私聊",
	"加群",
	"群号",
	"q群",
	"v信",
	"wx",
	"vx",
	"代做",
	"代考",
	"代写",
	"刷课",
	"兼职",
	"扫码",
	"闲鱼",
	"淘宝",
	"拼多多",
	"telegram",
	"tg群",
	"公众号",
	"引流",
	"广告",
}

type feedbackBoardQuery struct {
	bankID *uuid.UUID
	status string
	limit  int
}

type feedbackBoardSummary struct {
	TotalActive int64  `json:"total_active"`
	Pending     int64  `json:"pending"`
	InProgress  int64  `json:"in_progress"`
	Blocked     int64  `json:"blocked"`
	Resolved    int64  `json:"resolved"`
	BankCount   int    `json:"bank_count"`
	UpdatedAt   string `json:"updated_at"`
}

type feedbackBoardBankItem struct {
	BankID         uuid.UUID `json:"bank_id"`
	BankKey        string    `json:"bank_key"`
	BankName       string    `json:"bank_name"`
	Total          int64     `json:"total"`
	Pending        int64     `json:"pending"`
	InProgress     int64     `json:"in_progress"`
	Blocked        int64     `json:"blocked"`
	Resolved       int64     `json:"resolved"`
	LastResolvedAt *string   `json:"last_resolved_at,omitempty"`
}

type feedbackBoardCategoryItem struct {
	Category string `json:"category"`
	Label    string `json:"label"`
	Count    int64  `json:"count"`
	Resolved int64  `json:"resolved"`
	Pending  int64  `json:"pending"`
}

type feedbackBoardRecentResolvedItem struct {
	ID            string    `json:"id"`
	BankID        uuid.UUID `json:"bank_id"`
	BankKey       string    `json:"bank_key"`
	BankName      string    `json:"bank_name"`
	ChapterName   string    `json:"chapter_name"`
	Category      string    `json:"category"`
	CategoryLabel string    `json:"category_label"`
	Status        string    `json:"status"`
	UpdatedAt     string    `json:"updated_at"`
	Summary       string    `json:"summary"`
}

type feedbackBoardPayload struct {
	BankID         *uuid.UUID                        `json:"bank_id,omitempty"`
	Summary        feedbackBoardSummary              `json:"summary"`
	ByBank         []feedbackBoardBankItem           `json:"by_bank"`
	ByCategory     []feedbackBoardCategoryItem       `json:"by_category"`
	RecentResolved []feedbackBoardRecentResolvedItem `json:"recent_resolved"`
}

type feedbackBoardCacheEntry struct {
	payload   feedbackBoardPayload
	expiresAt time.Time
}

type feedbackBoardCache struct {
	mu      sync.RWMutex
	entries map[string]feedbackBoardCacheEntry
}

func newFeedbackBoardCache() *feedbackBoardCache {
	return &feedbackBoardCache{
		entries: make(map[string]feedbackBoardCacheEntry),
	}
}

func (c *feedbackBoardCache) get(key string, now time.Time) (feedbackBoardPayload, bool) {
	if c == nil {
		return feedbackBoardPayload{}, false
	}
	c.mu.RLock()
	entry, ok := c.entries[key]
	c.mu.RUnlock()
	if !ok || !now.Before(entry.expiresAt) {
		return feedbackBoardPayload{}, false
	}
	return entry.payload, true
}

func (c *feedbackBoardCache) set(key string, payload feedbackBoardPayload, now time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= feedbackBoardCacheMaxEntries {
		for k, v := range c.entries {
			if !now.Before(v.expiresAt) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= feedbackBoardCacheMaxEntries {
			c.entries = make(map[string]feedbackBoardCacheEntry)
		}
	}
	c.entries[key] = feedbackBoardCacheEntry{
		payload:   payload,
		expiresAt: now.Add(feedbackBoardCacheTTL),
	}
}

func parseFeedbackBoardQuery(request *http.Request) (feedbackBoardQuery, bool) {
	values := request.URL.Query()
	query := feedbackBoardQuery{
		status: "all",
		limit:  defaultFeedbackBoardLimit,
	}

	if rawBankID := strings.TrimSpace(values.Get("bank_id")); rawBankID != "" {
		parsed, err := uuid.Parse(rawBankID)
		if err != nil || parsed == uuid.Nil {
			return feedbackBoardQuery{}, false
		}
		query.bankID = &parsed
	}

	if rawStatus := strings.TrimSpace(values.Get("status")); rawStatus != "" {
		switch rawStatus {
		case "all", "resolved", "pending", "in_progress", "blocked":
			query.status = rawStatus
		default:
			// Explicitly reject "archived" and any unknown status value.
			return feedbackBoardQuery{}, false
		}
	}

	if rawLimit := strings.TrimSpace(values.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > maxFeedbackBoardLimit {
			return feedbackBoardQuery{}, false
		}
		query.limit = parsed
	}

	return query, true
}

func (q feedbackBoardQuery) cacheKey() string {
	bankKey := "all"
	if q.bankID != nil {
		bankKey = q.bankID.String()
	}
	return fmt.Sprintf("bank=%s&status=%s&limit=%d", bankKey, q.status, q.limit)
}

func feedbackCategoryChineseLabel(category string) string {
	switch category {
	case "wrong_answer":
		return "答案有误"
	case "explanation_issue":
		return "修改 / 补充解析"
	case "question_issue":
		return "题干 / 选项有误"
	case "media_or_formula":
		return "缺图 / 公式异常"
	case "ambiguous":
		return "表述歧义"
	case "typo":
		return "错别字"
	case "outdated":
		return "内容过时"
	default:
		return "其他 / 内容过时"
	}
}

func formatPublicFeedbackID(id uuid.UUID) string {
	raw := strings.ReplaceAll(id.String(), "-", "")
	if len(raw) < 8 {
		return "FB-00000000"
	}
	return "FB-" + strings.ToUpper(raw[:8])
}

func collapseWhitespace(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	prevSpace := false
	for _, r := range input {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func hasUnsafeControlChars(input string) bool {
	for _, r := range input {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func hasTemplateOrMarkupChars(input string) bool {
	return strings.ContainsAny(input, "<>") ||
		strings.Contains(input, "{{") ||
		strings.Contains(input, "}}") ||
		strings.Contains(input, "${") ||
		strings.Contains(input, "<%") ||
		strings.Contains(input, "%>")
}

func truncateRunes(input string, maxRunes int) string {
	runes := []rune(input)
	if len(runes) <= maxRunes {
		return input
	}
	if maxRunes <= 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

// sanitizeFeedbackBoardSummary strictly converts a resolved feedback's detail
// text into a safe, plain-text public summary. Any suspicious markup,
// template/SQLi/XSS probe, URL, contact info, long digit sequence, or noise
// collapses to the fixed fallback copy "已核验并处理".
func sanitizeFeedbackBoardSummary(raw string) string {
	if hasUnsafeControlChars(raw) {
		return feedbackBoardFallbackSummary
	}
	normalized := collapseWhitespace(raw)
	if normalized == "" {
		return feedbackBoardFallbackSummary
	}
	runes := []rune(normalized)
	if len(runes) < 2 {
		return feedbackBoardFallbackSummary
	}
	if hasTemplateOrMarkupChars(normalized) {
		return feedbackBoardFallbackSummary
	}
	if feedbackBoardURLPattern.MatchString(normalized) ||
		feedbackBoardEmailRe.MatchString(normalized) ||
		feedbackBoardLongDigits.MatchString(normalized) ||
		feedbackBoardSQLiRe.MatchString(normalized) ||
		feedbackBoardJSProbeRe.MatchString(normalized) ||
		feedbackBoardNoiseRe.MatchString(normalized) {
		return feedbackBoardFallbackSummary
	}
	lower := strings.ToLower(normalized)
	for _, kw := range feedbackBoardBlockedKeywords {
		if strings.Contains(lower, kw) {
			return feedbackBoardFallbackSummary
		}
	}
	hasReadableLetter := false
	for _, r := range runes {
		if unicode.IsLetter(r) || unicode.Is(unicode.Han, r) {
			hasReadableLetter = true
			break
		}
	}
	if !hasReadableLetter {
		return feedbackBoardFallbackSummary
	}
	return truncateRunes(normalized, feedbackBoardMaxSummaryRunes)
}

func sanitizeFeedbackBoardChapter(raw string) string {
	if hasUnsafeControlChars(raw) {
		return feedbackBoardFallbackChapter
	}
	normalized := collapseWhitespace(raw)
	if normalized == "" || hasTemplateOrMarkupChars(normalized) {
		return feedbackBoardFallbackChapter
	}
	return truncateRunes(normalized, feedbackBoardMaxChapterRunes)
}

func (service *practiceHTTP) publicFeedbackBoard(writer http.ResponseWriter, request *http.Request) {
	query, ok := parseFeedbackBoardQuery(request)
	if !ok {
		writeError(writer, http.StatusBadRequest, "invalid_feedback_board_query", "feedback board query parameters are invalid")
		return
	}

	now := service.now().UTC()
	cacheKey := query.cacheKey()
	if cached, hit := service.feedbackBoardCache.get(cacheKey, now); hit {
		encoded, _ := json.Marshal(responseEnvelope{RequestID: requestID(), Data: cached})
		writeRawJSON(writer, http.StatusOK, encoded)
		return
	}

	payload, err := service.loadPublicFeedbackBoard(request.Context(), query, now)
	if err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft feedback board is temporarily unavailable")
		return
	}

	service.feedbackBoardCache.set(cacheKey, payload, now)
	encoded, _ := json.Marshal(responseEnvelope{RequestID: requestID(), Data: payload})
	writeRawJSON(writer, http.StatusOK, encoded)
}

const latestFeedbackStatusLateralSQL = `
		JOIN LATERAL (
			SELECT status, occurred_at
			FROM quizcraft_feedback_status_facts
			WHERE feedback_id = f.id
			ORDER BY CASE WHEN source = 'operations_inbox' THEN 1 ELSE 0 END DESC,
			         source_version DESC NULLS LAST,
			         recorded_at DESC,
			         occurred_at DESC,
			         id DESC
			LIMIT 1
		) s ON true`

func (service *practiceHTTP) loadPublicFeedbackBoard(ctx context.Context, query feedbackBoardQuery, now time.Time) (feedbackBoardPayload, error) {
	var bankFilter any
	if query.bankID != nil {
		bankFilter = *query.bankID
	}

	// 1. Per-bank active aggregates (strictly excludes archived; selects no PII or detail).
	bankRows, err := service.database.Query(ctx, `
		SELECT
			b.id,
			b.bank_key,
			b.name,
			COUNT(*) FILTER (WHERE s.status = 'pending') AS pending_count,
			COUNT(*) FILTER (WHERE s.status = 'in_progress') AS in_progress_count,
			COUNT(*) FILTER (WHERE s.status = 'blocked') AS blocked_count,
			COUNT(*) FILTER (WHERE s.status = 'resolved') AS resolved_count,
			MAX(s.occurred_at) FILTER (WHERE s.status = 'resolved') AS last_resolved_at
		FROM quizcraft_feedbacks f
		JOIN quizcraft_banks b ON b.id = f.bank_id`+latestFeedbackStatusLateralSQL+`
		WHERE s.status IN ('pending', 'in_progress', 'blocked', 'resolved')
		GROUP BY b.id, b.bank_key, b.name
		ORDER BY
			COUNT(*) DESC,
			COUNT(*) FILTER (WHERE s.status = 'resolved') DESC,
			COUNT(*) FILTER (WHERE s.status = 'pending') DESC,
			MAX(s.occurred_at) FILTER (WHERE s.status = 'resolved') DESC NULLS LAST,
			b.name ASC`)
	if err != nil {
		return feedbackBoardPayload{}, err
	}
	defer bankRows.Close()

	byBank := make([]feedbackBoardBankItem, 0)
	summary := feedbackBoardSummary{
		UpdatedAt: now.Format(time.RFC3339),
	}
	for bankRows.Next() {
		var (
			item           feedbackBoardBankItem
			lastResolvedAt pgtype.Timestamptz
		)
		if err := bankRows.Scan(
			&item.BankID,
			&item.BankKey,
			&item.BankName,
			&item.Pending,
			&item.InProgress,
			&item.Blocked,
			&item.Resolved,
			&lastResolvedAt,
		); err != nil {
			return feedbackBoardPayload{}, err
		}
		item.Total = item.Pending + item.InProgress + item.Blocked + item.Resolved
		if lastResolvedAt.Valid {
			formatted := lastResolvedAt.Time.UTC().Format(time.RFC3339)
			item.LastResolvedAt = &formatted
		}
		byBank = append(byBank, item)
		if query.bankID == nil || item.BankID == *query.bankID {
			summary.Pending += item.Pending
			summary.InProgress += item.InProgress
			summary.Blocked += item.Blocked
			summary.Resolved += item.Resolved
			summary.TotalActive += item.Total
		}
	}
	if err := bankRows.Err(); err != nil {
		return feedbackBoardPayload{}, err
	}
	summary.BankCount = len(byBank)

	// 2. Per-category counts (excludes archived; scoped to bank_id if provided).
	categoryRows, err := service.database.Query(ctx, `
		SELECT
			f.category,
			COUNT(*) AS total_count,
			COUNT(*) FILTER (WHERE s.status = 'resolved') AS resolved_count,
			COUNT(*) FILTER (WHERE s.status IN ('pending', 'in_progress', 'blocked')) AS pending_count
		FROM quizcraft_feedbacks f`+latestFeedbackStatusLateralSQL+`
		WHERE s.status IN ('pending', 'in_progress', 'blocked', 'resolved')
		  AND ($1::uuid IS NULL OR f.bank_id = $1::uuid)
		GROUP BY f.category
		ORDER BY COUNT(*) DESC, f.category ASC`, bankFilter)
	if err != nil {
		return feedbackBoardPayload{}, err
	}
	defer categoryRows.Close()

	byCategory := make([]feedbackBoardCategoryItem, 0)
	for categoryRows.Next() {
		var item feedbackBoardCategoryItem
		if err := categoryRows.Scan(&item.Category, &item.Count, &item.Resolved, &item.Pending); err != nil {
			return feedbackBoardPayload{}, err
		}
		item.Label = feedbackCategoryChineseLabel(item.Category)
		byCategory = append(byCategory, item)
	}
	if err := categoryRows.Err(); err != nil {
		return feedbackBoardPayload{}, err
	}

	// 3. Recent resolved entries ONLY. Never query or return free-text detail
	// for pending, in_progress, blocked, or archived records.
	recentResolved := make([]feedbackBoardRecentResolvedItem, 0)
	if query.status == "all" || query.status == "resolved" {
		recentRows, err := service.database.Query(ctx, `
			SELECT
				f.id,
				b.id,
				b.bank_key,
				b.name,
				qv.chapter_name,
				f.category,
				s.occurred_at,
				f.detail
			FROM quizcraft_feedbacks f
			JOIN quizcraft_banks b ON b.id = f.bank_id
			JOIN quizcraft_question_versions qv
			  ON qv.bank_id = f.bank_id
			 AND qv.question_id = f.question_id
			 AND qv.id = f.question_version_id`+latestFeedbackStatusLateralSQL+`
			WHERE s.status = 'resolved'
			  AND ($1::uuid IS NULL OR f.bank_id = $1::uuid)
			ORDER BY s.occurred_at DESC, f.id DESC
			LIMIT $2`, bankFilter, query.limit)
		if err != nil {
			return feedbackBoardPayload{}, err
		}
		defer recentRows.Close()

		for recentRows.Next() {
			var (
				feedbackID  uuid.UUID
				bankID      uuid.UUID
				bankKey     string
				bankName    string
				chapterName string
				category    string
				occurredAt  time.Time
				detail      string
			)
			if err := recentRows.Scan(
				&feedbackID,
				&bankID,
				&bankKey,
				&bankName,
				&chapterName,
				&category,
				&occurredAt,
				&detail,
			); err != nil {
				return feedbackBoardPayload{}, err
			}
			recentResolved = append(recentResolved, feedbackBoardRecentResolvedItem{
				ID:            formatPublicFeedbackID(feedbackID),
				BankID:        bankID,
				BankKey:       bankKey,
				BankName:      bankName,
				ChapterName:   sanitizeFeedbackBoardChapter(chapterName),
				Category:      category,
				CategoryLabel: feedbackCategoryChineseLabel(category),
				Status:        "resolved",
				UpdatedAt:     occurredAt.UTC().Format(time.RFC3339),
				Summary:       sanitizeFeedbackBoardSummary(detail),
			})
		}
		if err := recentRows.Err(); err != nil {
			return feedbackBoardPayload{}, err
		}
	}

	return feedbackBoardPayload{
		BankID:         query.bankID,
		Summary:        summary,
		ByBank:         byBank,
		ByCategory:     byCategory,
		RecentResolved: recentResolved,
	}, nil
}
