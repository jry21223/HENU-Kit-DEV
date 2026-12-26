// Package mcp implements the read-only HENU-Kit Library Streamable HTTP MCP
// server (Issue #676 / ADR-0033 / ADR-0031 Download-Only). It exposes only
// read-only public catalog search, material metadata/download links, subject
// counts, and contributor leaderboard queries.
package mcp

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"henukit.dev/library-mcp/internal/libraryclient"
)

const (
	defaultSearchLimit = 10
	maxSearchLimit     = 50
)

var validMaterialTypes = []string{"handout", "exam", "slides", "exercise", "answer", "note", "textbook"}

var materialTypeLabels = map[string]string{
	"handout":  "复习讲义",
	"exam":     "往年真题",
	"slides":   "课件",
	"exercise": "题库练习",
	"answer":   "答案解析",
	"note":     "笔记总结",
	"textbook": "电子版教材",
}

// Handler is the Library MCP HTTP handler.
type Handler struct {
	client         *libraryclient.Client
	mcpServer      *mcpsdk.Server
	accessToken    string
	publicReadOnly bool
	limiter        *ipRateLimiter
	httpHandler    http.Handler
}

// Options configures the Library MCP server handler.
type Options struct {
	Client         *libraryclient.Client
	AccessToken    string
	PublicReadOnly bool
	RateLimitRPM   int
}

type ipRateLimiter struct {
	mu      sync.Mutex
	rpm     int
	windows map[string][]time.Time
}

func newIPRateLimiter(rpm int) *ipRateLimiter {
	if rpm <= 0 {
		rpm = 60
	}
	return &ipRateLimiter{rpm: rpm, windows: make(map[string][]time.Time)}
}

func (l *ipRateLimiter) allow(key string, now time.Time) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-time.Minute)
	if len(l.windows) >= 10000 {
		for k, times := range l.windows {
			if len(times) == 0 || !times[len(times)-1].After(cutoff) {
				delete(l.windows, k)
			}
		}
		if _, exists := l.windows[key]; !exists && len(l.windows) >= 10000 {
			return false, 60
		}
	}
	times := l.windows[key]
	keep := times[:0]
	for _, ts := range times {
		if ts.After(cutoff) {
			keep = append(keep, ts)
		}
	}
	if len(keep) >= l.rpm {
		l.windows[key] = keep
		wait := int(math.Ceil(keep[0].Add(time.Minute).Sub(now).Seconds()))
		if wait < 1 {
			wait = 1
		}
		return false, wait
	}
	l.windows[key] = append(keep, now)
	return true, 0
}

func clientRateLimitKey(r *http.Request) string {
	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		return realIP
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// NewHandler constructs the read-only Library MCP server and Streamable HTTP
// handler. It fails closed when the client is missing, or when PublicReadOnly
// is false and the MCP access token is missing.
func NewHandler(options Options) (*Handler, error) {
	if options.Client == nil {
		return nil, errors.New("library client is required")
	}
	token := strings.TrimSpace(options.AccessToken)
	if !options.PublicReadOnly && token == "" {
		return nil, errors.New("LIBRARY_MCP_ACCESS_TOKEN is required (fail closed)")
	}
	handler := &Handler{
		client:         options.Client,
		accessToken:    token,
		publicReadOnly: options.PublicReadOnly,
	}
	if options.PublicReadOnly {
		handler.limiter = newIPRateLimiter(options.RateLimitRPM)
	}
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "henukit-library", Version: "1.0.0"}, &mcpsdk.ServerOptions{
		Instructions: "河南大学公开课程资料库与期末范围墙 MCP（资料库提供只读检索与下载链接，不提供在线全文预览）。" +
			"推荐复习闭环：当用户说「带我复习某门课」时，1) 先调用 exam_scope_get（不确定 slug/课程名时先调 exam_scope_list）获取考纲题型、key_chapters（重点章节）与 excluded_topics（已确认不考减负项）；" +
			"2) 用返回的 linked_library_subject 调用 search_library_materials 检索对应往年真题（exam）、复习讲义（handout）、课件（slides）与笔记，并主动避开 excluded_topics；" +
			"3) 结合真题与讲义为用户梳理复习重点，并附上完整链接（https://henukit.cn + practice_url 直达对应科目刷题，https://henukit.cn + library_url 查阅筛选资料）引导进入刷题或讲错题。" +
			"检索时可直接传 subject（支持常见课程简称如高数/大物/计网，以及全半角括号）或 query；不确定精确科目名时可先调用 list_library_subjects。" +
			"备考推荐优先关注 handout（复习讲义/题型）和 exam（往年真题），slides（课件）与 textbook（电子版教材）通常体积较大，仅作查漏补缺参考。" +
			"向用户展示链接时，请提供 download_page_url（网页详情页）或 download_api_url（直接下载），并提醒含「回忆版」「待复核」「外部索引」的资料注意核实来源。" +
			"同时提供受控投稿工具 exam_scope_submit（仅写入待人工审核队列，自动拦截隐私信息）。",
	})
	handler.mcpServer = server
	if err := handler.registerTools(server); err != nil {
		return nil, err
	}
	handler.httpHandler = mcpsdk.NewStreamableHTTPHandler(func(*http.Request) *mcpsdk.Server {
		return server
	}, nil)
	return handler, nil
}

// Handler returns an HTTP handler exposing unauthenticated GET /healthz and
// Streamable HTTP /mcp (Bearer-authenticated by default, or rate-limited
// anonymous read-only when PublicReadOnly is enabled).
type mcpContextKey string

const callerKeyContextKey mcpContextKey = "mcp-caller-key"

func (h *Handler) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}` + "\n"))
	})
	mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callerKey := clientRateLimitKey(r)
		r = r.WithContext(context.WithValue(r.Context(), callerKeyContextKey, callerKey))
		if h.publicReadOnly {
			if ok, retryAfter := h.limiter.allow(callerKey, time.Now()); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
				return
			}
			h.httpHandler.ServeHTTP(w, r)
			return
		}
		if h.accessToken == "" {
			http.Error(w, "MCP server is not configured", http.StatusServiceUnavailable)
			return
		}
		if !validBearer(r.Header.Get("Authorization"), h.accessToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.httpHandler.ServeHTTP(w, r)
	}))
	return mux
}

func validBearer(header, expected string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return len(token) == len(expected) && subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

func boolPtr(v bool) *bool          { return &v }
func float64Ptr(v float64) *float64 { return &v }

func readOnlyAnnotations(title string) *mcpsdk.ToolAnnotations {
	return &mcpsdk.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    true,
		IdempotentHint:  true,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
}

func schemaFor[T any](mutate func(*jsonschema.Schema)) (*jsonschema.Schema, error) {
	s, err := jsonschema.For[T](nil)
	if err != nil {
		return nil, err
	}
	if mutate != nil {
		mutate(s)
	}
	return s, nil
}

func (h *Handler) registerTools(server *mcpsdk.Server) error {
	searchSchema, err := schemaFor[searchMaterialsInput](func(s *jsonschema.Schema) {
		if prop, ok := s.Properties["material_type"]; ok {
			prop.Enum = []any{"handout", "exam", "slides", "exercise", "answer", "note", "textbook"}
		}
		if prop, ok := s.Properties["sort"]; ok {
			prop.Enum = []any{"relevance", "downloads", "title"}
		}
		if prop, ok := s.Properties["limit"]; ok {
			prop.Types = nil
			prop.Type = "integer"
			prop.Minimum = float64Ptr(1)
			prop.Maximum = float64Ptr(maxSearchLimit)
		}
	})
	if err != nil {
		return fmt.Errorf("build search schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "search_library_materials",
		Description: "按关键词、科目或资料类型检索当前公开资料库（仅限只读元数据与下载链接，不提供在线全文预览）。复习某门课时建议先调 exam_scope_get 获取考纲范围与已确认不考项，再用其返回的 linked_library_subject 传给 subject 检索真题（exam）与讲义（handout），并避开 excluded_topics。支持全半角与常见课程简称（如高数/大物/计网）匹配；默认按相关性与备考优先级排序，也支持 downloads/title 排序，最多返回 50 条。",
		Annotations: readOnlyAnnotations("检索公开资料"),
		InputSchema: searchSchema,
	}, h.searchMaterials)

	getSchema, err := schemaFor[getMaterialInput](func(s *jsonschema.Schema) {
		if prop, ok := s.Properties["material_id"]; ok {
			prop.Format = "uuid"
		}
	})
	if err != nil {
		return fmt.Errorf("build get material schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "get_library_material",
		Description: "按 material_id（UUID）获取单条公开资料的完整元数据、贡献者署名（若公开）及 Portal 下载链接（遵循仅下载原则，无在线全文预览）。",
		Annotations: readOnlyAnnotations("获取公开资料详情"),
		InputSchema: getSchema,
	}, h.getMaterial)

	subjectsSchema, err := schemaFor[listSubjectsInput](nil)
	if err != nil {
		return fmt.Errorf("build subjects schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "list_library_subjects",
		Description: "汇总当前公开资料库中的全部科目名称与资料数量，可选附带按 material_type 分类明细，并返回整体类型统计与发布版本。",
		Annotations: readOnlyAnnotations("列出资料库科目汇总"),
		InputSchema: subjectsSchema,
	}, h.listSubjects)

	leaderboardSchema, err := schemaFor[getLeaderboardInput](func(s *jsonschema.Schema) {
		if prop, ok := s.Properties["scope"]; ok {
			prop.Enum = []any{"season", "all_time"}
		}
		if prop, ok := s.Properties["limit"]; ok {
			prop.Types = nil
			prop.Type = "integer"
			prop.Minimum = float64Ptr(1)
			prop.Maximum = float64Ptr(maxSearchLimit)
		}
	})
	if err != nil {
		return fmt.Errorf("build leaderboard schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "get_library_leaderboard",
		Description: "查询公开资料贡献历史总榜与贡献者致谢名单，保留匿名代号。",
		Annotations: readOnlyAnnotations("查询资料贡献榜"),
		InputSchema: leaderboardSchema,
	}, h.getLeaderboard)

	if err := h.registerExamScopeTools(server); err != nil {
		return err
	}

	return nil
}

type searchMaterialsInput struct {
	Query        string `json:"query,omitempty" jsonschema:"搜索关键词（可选，支持空格分词、常见课程简称及资料类型词，不区分大小写与全半角，匹配标题、科目、知识点标签、资料简介、文件名、类型或贡献者署名）"`
	Subject      string `json:"subject,omitempty" jsonschema:"科目筛选（可选，支持不区分大小写/全半角及常见课程简称包含匹配）"`
	MaterialType string `json:"material_type,omitempty" jsonschema:"资料类型筛选（可选）：handout|exam|slides|exercise|answer|note|textbook"`
	Sort         string `json:"sort,omitempty" jsonschema:"排序方式（可选，默认 relevance）：relevance（相关度与讲义/真题优先）|downloads|title"`
	Limit        *int   `json:"limit,omitempty" jsonschema:"返回条数上限（可选，1-50，默认 10）"`
}

type materialResult struct {
	ID                string                             `json:"id"`
	Title             string                             `json:"title"`
	Subject           string                             `json:"subject"`
	Type              string                             `json:"type"`
	Role              string                             `json:"role"`
	FileName          string                             `json:"file_name"`
	FileFormat        string                             `json:"file_format,omitempty"`
	FileSize          int64                              `json:"file_size"`
	Downloads         int64                              `json:"downloads"`
	DownloadAvailable bool                               `json:"download_available"`
	Intro             string                             `json:"intro,omitempty"`
	Tags              []string                           `json:"tags,omitempty"`
	Attribution       *libraryclient.MaterialAttribution `json:"attribution,omitempty"`
	CoverURL          string                             `json:"cover_url,omitempty" jsonschema:"资料首页封面的公开 HTTPS 地址，无封面时省略"`
	DownloadPageURL   string                             `json:"download_page_url"`
	DownloadAPIURL    string                             `json:"download_api_url"`
}

type searchMaterialsOutput struct {
	ReleaseID         *string          `json:"release_id"`
	TotalMatches      int              `json:"total_matches"`
	ReturnedCount     int              `json:"returned_count"`
	DownloadOnly      bool             `json:"download_only"`
	MatchedTypeCounts map[string]int64 `json:"matched_type_counts,omitempty"`
	Materials         []materialResult `json:"materials"`
}

type getMaterialInput struct {
	MaterialID string `json:"material_id" jsonschema:"公开资料 UUID"`
}

type getMaterialOutput struct {
	ReleaseID    *string        `json:"release_id"`
	DownloadOnly bool           `json:"download_only"`
	Material     materialResult `json:"material"`
}

type listSubjectsInput struct {
	IncludeTypeBreakdown bool `json:"include_type_breakdown,omitempty" jsonschema:"是否按 material_type 返回每个科目的分布统计（可选，默认 false）"`
}

type subjectSummary struct {
	Subject string           `json:"subject"`
	Count   int              `json:"count"`
	ByType  map[string]int64 `json:"by_type,omitempty"`
}

type listSubjectsOutput struct {
	ReleaseID     *string          `json:"release_id"`
	MaterialCount int64            `json:"material_count"`
	TypeCounts    map[string]int64 `json:"type_counts"`
	SubjectCount  int              `json:"subject_count"`
	Subjects      []subjectSummary `json:"subjects"`
	AsOf          string           `json:"as_of"`
}

type getLeaderboardInput struct {
	Scope string `json:"scope,omitempty" jsonschema:"可省略，查询历史总榜与贡献者致谢"`
	Limit *int   `json:"limit,omitempty" jsonschema:"返回排名条数上限（可选，1-50，默认 10）"`
}

type getLeaderboardOutput struct {
	Season                     *libraryclient.ContributionSeason         `json:"season"`
	SeasonRankings             []libraryclient.LeaderboardEntry          `json:"season_rankings,omitempty"`
	AllTimeRankings            []libraryclient.LeaderboardEntry          `json:"all_time_rankings,omitempty"`
	HistoricalAcknowledgements []libraryclient.HistoricalAcknowledgement `json:"historical_acknowledgements"`
	AsOf                       string                                    `json:"as_of"`
}

func (h *Handler) searchMaterials(ctx context.Context, _ *mcpsdk.CallToolRequest, input searchMaterialsInput) (*mcpsdk.CallToolResult, searchMaterialsOutput, error) {
	materialType := strings.ToLower(strings.TrimSpace(input.MaterialType))
	if materialType != "" && !slices.Contains(validMaterialTypes, materialType) {
		return nil, searchMaterialsOutput{}, errors.New("material_type 必须是 handout|exam|slides|exercise|answer|note|textbook 之一")
	}
	sortBy := strings.ToLower(strings.TrimSpace(input.Sort))
	if sortBy == "" {
		sortBy = "relevance"
	}
	if sortBy != "relevance" && sortBy != "downloads" && sortBy != "title" {
		return nil, searchMaterialsOutput{}, errors.New("sort 必须是 relevance|downloads|title 之一")
	}
	limit, err := parseLimit(input.Limit)
	if err != nil {
		return nil, searchMaterialsOutput{}, err
	}

	catalog, err := h.client.Catalog(ctx)
	if err != nil {
		return nil, searchMaterialsOutput{}, upstreamMessage(err)
	}

	subjectVariants := expandNormalizedVariants(normalizeSearchText(input.Subject))
	tokens := tokenizeQuery(input.Query)

	type scoredMaterial struct {
		material libraryclient.PublicMaterial
		score    int
		priority int
	}
	matches := make([]scoredMaterial, 0, len(catalog.Materials))
	matchedTypeCounts := make(map[string]int64)
	for _, m := range catalog.Materials {
		if materialType != "" && strings.ToLower(m.Type) != materialType {
			continue
		}
		if !matchesSubjectFilter(m.Subject, subjectVariants) {
			continue
		}
		score, ok := matchScore(m, tokens)
		if !ok {
			continue
		}
		if typeKey := strings.ToLower(strings.TrimSpace(m.Type)); typeKey != "" {
			matchedTypeCounts[typeKey]++
		}
		matches = append(matches, scoredMaterial{
			material: m,
			score:    score,
			priority: studyPriority(m),
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		switch sortBy {
		case "downloads":
			if a.material.Downloads != b.material.Downloads {
				return a.material.Downloads > b.material.Downloads
			}
		case "title":
			if a.material.Title != b.material.Title {
				return a.material.Title < b.material.Title
			}
		default: // relevance
			if a.score != b.score {
				return a.score > b.score
			}
			if a.priority != b.priority {
				return a.priority > b.priority
			}
			if a.material.Downloads != b.material.Downloads {
				return a.material.Downloads > b.material.Downloads
			}
		}
		if a.material.Title != b.material.Title {
			return a.material.Title < b.material.Title
		}
		return a.material.ID < b.material.ID
	})

	totalMatches := len(matches)
	if len(matches) > limit {
		matches = matches[:limit]
	}

	results := make([]materialResult, 0, len(matches))
	var lines []string
	for idx, entry := range matches {
		item := toMaterialResult(h.client, entry.material)
		results = append(results, item)
		metaParts := []string{formatMaterialTypeLabel(item.Type)}
		if item.FileFormat != "" {
			metaParts = append(metaParts, strings.ToUpper(item.FileFormat))
		}
		metaParts = append(metaParts, formatFileSize(item.FileSize))
		entryLines := []string{
			fmt.Sprintf("%d. [%s] %s（%s，下载 %d 次）", idx+1, item.Subject, item.Title, strings.Join(metaParts, " · "), item.Downloads),
		}
		if item.Intro != "" {
			entryLines = append(entryLines, fmt.Sprintf("   简介: %s", item.Intro))
		}
		if len(item.Tags) > 0 {
			entryLines = append(entryLines, fmt.Sprintf("   标签: %s", strings.Join(item.Tags, "、")))
		}
		entryLines = append(entryLines,
			fmt.Sprintf("   页面: %s", item.DownloadPageURL),
			fmt.Sprintf("   下载链接: %s", item.DownloadAPIURL),
		)
		lines = append(lines, strings.Join(entryLines, "\n"))
	}

	out := searchMaterialsOutput{
		ReleaseID:         catalog.ReleaseID,
		TotalMatches:      totalMatches,
		ReturnedCount:     len(results),
		DownloadOnly:      true,
		MatchedTypeCounts: nonEmptyTypeCounts(matchedTypeCounts),
		Materials:         results,
	}

	var summary string
	if len(lines) == 0 {
		summary = "未找到符合条件的公开资料。"
	} else {
		header := fmt.Sprintf("共匹配 %d 份公开资料（返回 %d 份；", totalMatches, len(results))
		if totalMatches > len(results) {
			if dist := formatMatchedTypeSummary(matchedTypeCounts); dist != "" {
				header += "全部匹配分布：" + dist + "；"
			}
		}
		header += "仅支持下载阅读，不提供在线全文预览）："
		summary = header + "\n" + strings.Join(lines, "\n")
	}
	return textResult(summary), out, nil
}

func (h *Handler) getMaterial(ctx context.Context, _ *mcpsdk.CallToolRequest, input getMaterialInput) (*mcpsdk.CallToolResult, getMaterialOutput, error) {
	trimmedID := strings.TrimSpace(input.MaterialID)
	parsedID, err := uuid.Parse(trimmedID)
	if err != nil || !isCanonicalUUID(trimmedID) {
		return nil, getMaterialOutput{}, errors.New("material_id 必须是标准 36 位 UUID")
	}
	catalog, err := h.client.Catalog(ctx)
	if err != nil {
		return nil, getMaterialOutput{}, upstreamMessage(err)
	}

	wantID := parsedID.String()
	for _, m := range catalog.Materials {
		idParsed, parseErr := uuid.Parse(strings.TrimSpace(m.ID))
		matched := (parseErr == nil && idParsed.String() == wantID) || strings.EqualFold(strings.TrimSpace(m.ID), wantID)
		if !matched {
			continue
		}
		item := toMaterialResult(h.client, m)
		out := getMaterialOutput{
			ReleaseID:    catalog.ReleaseID,
			DownloadOnly: true,
			Material:     item,
		}
		detailLines := []string{
			"公开资料详情（仅支持下载，不提供在线全文预览）：",
			fmt.Sprintf("标题：%s", item.Title),
			fmt.Sprintf("科目：%s", item.Subject),
			fmt.Sprintf("类型：%s", formatMaterialTypeLabel(item.Type)),
			fmt.Sprintf("文件名：%s（%s，下载 %d 次）", item.FileName, formatFileSize(item.FileSize), item.Downloads),
		}
		detailLines = append(detailLines, formatAttributionLines(item.Attribution)...)
		if item.Intro != "" {
			detailLines = append(detailLines, fmt.Sprintf("简介：%s", item.Intro))
		}
		if len(item.Tags) > 0 {
			detailLines = append(detailLines, fmt.Sprintf("知识点标签：%s", strings.Join(item.Tags, "、")))
		}
		detailLines = append(detailLines,
			fmt.Sprintf("详情页：%s", item.DownloadPageURL),
			fmt.Sprintf("下载链接：%s", item.DownloadAPIURL),
		)
		return textResult(strings.Join(detailLines, "\n")), out, nil
	}

	return nil, getMaterialOutput{}, fmt.Errorf("未找到公开资料（material_id=%s），该资料可能未发布或已从当前发布版本移除。", wantID)
}

func (h *Handler) listSubjects(ctx context.Context, _ *mcpsdk.CallToolRequest, input listSubjectsInput) (*mcpsdk.CallToolResult, listSubjectsOutput, error) {
	catalog, err := h.client.Catalog(ctx)
	if err != nil {
		return nil, listSubjectsOutput{}, upstreamMessage(err)
	}

	typeCounts := make(map[string]int64, len(validMaterialTypes))
	for _, materialType := range validMaterialTypes {
		typeCounts[materialType] = 0
	}

	type agg struct {
		count  int
		byType map[string]int64
	}
	bySubject := make(map[string]*agg)
	for _, m := range catalog.Materials {
		typeKey := strings.ToLower(strings.TrimSpace(m.Type))
		if typeKey != "" {
			typeCounts[typeKey]++
		}
		subj := strings.TrimSpace(m.Subject)
		if subj == "" {
			subj = "未分类"
		}
		entry := bySubject[subj]
		if entry == nil {
			entry = &agg{}
			if input.IncludeTypeBreakdown {
				entry.byType = make(map[string]int64)
			}
			bySubject[subj] = entry
		}
		entry.count++
		if input.IncludeTypeBreakdown {
			if typeKey != "" {
				entry.byType[typeKey]++
			} else {
				entry.byType[m.Type]++
			}
		}
	}

	subjects := make([]subjectSummary, 0, len(bySubject))
	for name, entry := range bySubject {
		subjects = append(subjects, subjectSummary{
			Subject: name,
			Count:   entry.count,
			ByType:  entry.byType,
		})
	}
	sort.Slice(subjects, func(i, j int) bool {
		if subjects[i].Count != subjects[j].Count {
			return subjects[i].Count > subjects[j].Count
		}
		return subjects[i].Subject < subjects[j].Subject
	})

	materialCount := int64(len(catalog.Materials))
	out := listSubjectsOutput{
		ReleaseID:     catalog.ReleaseID,
		MaterialCount: materialCount,
		TypeCounts:    typeCounts,
		SubjectCount:  len(subjects),
		Subjects:      subjects,
		AsOf:          catalog.AsOf,
	}

	lines := make([]string, 0, len(subjects))
	for _, s := range subjects {
		lines = append(lines, fmt.Sprintf("- %s：%d 份", s.Subject, s.Count))
	}
	summary := fmt.Sprintf("当前公开资料库共 %d 个科目、总计 %d 份资料：", len(subjects), materialCount)
	if len(lines) > 0 {
		summary += "\n" + strings.Join(lines, "\n")
	}
	return textResult(summary), out, nil
}

func (h *Handler) getLeaderboard(ctx context.Context, _ *mcpsdk.CallToolRequest, input getLeaderboardInput) (*mcpsdk.CallToolResult, getLeaderboardOutput, error) {
	scope := strings.ToLower(strings.TrimSpace(input.Scope))
	if scope != "" && scope != "season" && scope != "all_time" {
		return nil, getLeaderboardOutput{}, errors.New("请省略 scope 或使用 all_time")
	}
	limit, err := parseLimit(input.Limit)
	if err != nil {
		return nil, getLeaderboardOutput{}, err
	}

	lb, err := h.client.Leaderboard(ctx)
	if err != nil {
		return nil, getLeaderboardOutput{}, upstreamMessage(err)
	}

	out := getLeaderboardOutput{
		Season:                     lb.Season,
		HistoricalAcknowledgements: lb.HistoricalAcknowledgements,
		AsOf:                       lb.AsOf,
	}
	if scope == "" || scope == "season" {
		out.SeasonRankings = truncateRankings(lb.SeasonRankings, limit)
	}
	if scope == "" || scope == "all_time" {
		out.AllTimeRankings = truncateRankings(lb.AllTimeRankings, limit)
	}

	// Keep legacy scope filtering in structured results only.
	parts := []string{
		formatRankingSection("历史总榜", truncateRankings(lb.AllTimeRankings, limit)),
		fmt.Sprintf("贡献者致谢：共 %d 位", len(lb.HistoricalAcknowledgements)),
	}
	return textResult(strings.Join(parts, "\n")), out, nil
}

func parseLimit(raw *int) (int, error) {
	if raw == nil {
		return defaultSearchLimit, nil
	}
	if *raw < 1 || *raw > maxSearchLimit {
		return 0, fmt.Errorf("limit 必须在 1 到 %d 之间", maxSearchLimit)
	}
	return *raw, nil
}

func nonEmptyTypeCounts(counts map[string]int64) map[string]int64 {
	if len(counts) == 0 {
		return nil
	}
	return counts
}

func formatMatchedTypeSummary(counts map[string]int64) string {
	var parts []string
	for _, t := range validMaterialTypes {
		if n := counts[t]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", formatMaterialTypeLabel(t), n))
		}
	}
	return strings.Join(parts, "、")
}

func toMaterialResult(client *libraryclient.Client, m libraryclient.PublicMaterial) materialResult {
	var tags []string
	if len(m.Tags) > 0 {
		tags = slices.Clone(m.Tags)
	}
	return materialResult{
		ID:                m.ID,
		Title:             m.Title,
		Subject:           m.Subject,
		Type:              m.Type,
		Role:              m.Role,
		FileName:          m.FileName,
		FileFormat:        extractFileFormat(m.FileName),
		FileSize:          m.FileSize,
		Downloads:         m.Downloads,
		DownloadAvailable: m.DownloadAvailable,
		Intro:             m.Intro,
		Tags:              tags,
		Attribution:       m.Attribution,
		CoverURL:          client.CoverURL(m),
		DownloadPageURL:   client.DownloadPageURL(m.ID),
		DownloadAPIURL:    client.DownloadAPIURL(m.ID),
	}
}

func truncateRankings(entries []libraryclient.LeaderboardEntry, limit int) []libraryclient.LeaderboardEntry {
	if len(entries) <= limit {
		return entries
	}
	return entries[:limit]
}

func formatRankingSection(label string, entries []libraryclient.LeaderboardEntry) string {
	if len(entries) == 0 {
		return label + "：暂无记录"
	}
	lines := make([]string, 0, len(entries)+1)
	lines = append(lines, label+"：")
	for _, e := range entries {
		lines = append(lines, fmt.Sprintf("  #%d %s（贡献 %d 份）", e.Rank, e.DisplayName, e.Count))
	}
	return strings.Join(lines, "\n")
}

func isCanonicalUUID(raw string) bool {
	return len(raw) == 36 && raw[8] == '-' && raw[13] == '-' && raw[18] == '-' && raw[23] == '-'
}

func formatMaterialTypeLabel(raw string) string {
	if label, ok := materialTypeLabels[strings.ToLower(strings.TrimSpace(raw))]; ok {
		return label
	}
	return raw
}

func formatFileSize(size int64) string {
	if size >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(size)/1024/1024)
	}
	if size >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	if size < 0 {
		size = 0
	}
	return fmt.Sprintf("%d B", size)
}

func formatAttributionLines(attr *libraryclient.MaterialAttribution) []string {
	if attr == nil {
		return nil
	}
	var lines []string
	if len(attr.Authors) > 0 {
		lines = append(lines, fmt.Sprintf("原创署名：%s", strings.Join(attr.Authors, "、")))
	}
	if len(attr.Collectors) > 0 {
		lines = append(lines, fmt.Sprintf("整理贡献：%s", strings.Join(attr.Collectors, "、")))
	}
	return lines
}

func upstreamMessage(err error) error {
	var upstream *libraryclient.UpstreamError
	if errors.As(err, &upstream) {
		log.Printf("library upstream error: status=%d code=%q request_id=%q err=%v",
			upstream.StatusCode, upstream.Code, upstream.RequestID, err)
		return errors.New("资料库暂时不可用，请稍后再试。")
	}
	if errors.Is(err, libraryclient.ErrInvalidResponse) {
		log.Printf("library invalid response: err=%v", err)
		return errors.New("资料库返回的数据异常，请稍后再试。")
	}
	log.Printf("library request failed: err=%v", err)
	return errors.New("资料库暂时不可用，请稍后再试。")
}

func textResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{
		Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}},
	}
}
