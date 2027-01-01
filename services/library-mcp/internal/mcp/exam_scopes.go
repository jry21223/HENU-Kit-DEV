package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"henukit.dev/library-mcp/internal/libraryclient"
)

const (
	examScopeWallDefaultURL = "https://henukit.cn/exam-scope"
	defaultExamScopeLimit   = 20
	maxExamScopeLimit       = 50
)

var validExamScopeStatuses = []string{"verified", "needs_review", "inferred", "updating"}

var validExamScopeGrades = []string{"freshman", "sophomore", "junior", "senior", "general"}

var validExamScopeSourceTypes = []string{
	"official_notice",
	"community_verified",
	"past_exam_inferred",
	"mixed_inferred",
	"collecting",
}

var examScopeStatusLabels = map[string]string{
	"verified":     "已核实",
	"needs_review": "待复核",
	"inferred":     "往年真题推断",
	"updating":     "持续补充中",
}

type examScopeListInput struct {
	Q          string `json:"q,omitempty" jsonschema:"搜索关键词（可选，匹配课程名、章节、高频考点或不考项）"`
	Term       string `json:"term,omitempty" jsonschema:"学期筛选（可选，如 2026-winter 或 2026 冬）"`
	College    string `json:"college,omitempty" jsonschema:"学院或归属筛选（可选，如 软件学院 或 公共基础课）"`
	Grade      string `json:"grade,omitempty" jsonschema:"年级筛选（可选）：freshman|sophomore|junior|senior|general"`
	SourceType string `json:"source_type,omitempty" jsonschema:"来源类型筛选（可选）：official_notice|community_verified|past_exam_inferred|mixed_inferred|collecting"`
	Status     string `json:"status,omitempty" jsonschema:"核实状态筛选（可选）：verified|needs_review|inferred|updating"`
	Limit      *int   `json:"limit,omitempty" jsonschema:"返回条数上限（可选，1-50，默认 20）"`
}

type examScopeListItem struct {
	Slug                 string                                 `json:"slug"`
	CourseName           string                                 `json:"course_name"`
	Term                 string                                 `json:"term"`
	College              string                                 `json:"college"`
	Grade                string                                 `json:"grade,omitempty"`
	GradeLabel           string                                 `json:"grade_label,omitempty"`
	RecommendedSemester  string                                 `json:"recommended_semester,omitempty"`
	Status               string                                 `json:"status"`
	SourceType           string                                 `json:"source_type,omitempty"`
	Confidence           string                                 `json:"confidence,omitempty"`
	InferenceDisclaimer  string                                 `json:"inference_disclaimer,omitempty"`
	EvidencePapers       []libraryclient.ExamScopeEvidencePaper `json:"evidence_papers"`
	Summary              string                                 `json:"summary"`
	KeyChapters          []string                               `json:"key_chapters"`
	ExcludedTopics       []string                               `json:"excluded_topics"`
	QuestionTypes        []libraryclient.ExamScopeQuestionType  `json:"question_types"`
	LinkedLibrarySubject string                                 `json:"linked_library_subject"`
	LinkedPracticeBank   string                                 `json:"linked_practice_bank"`
	LibraryURL           string                                 `json:"library_url"`
	PracticeURL          string                                 `json:"practice_url"`
	UpdatedAt            string                                 `json:"updated_at"`
	URL                  string                                 `json:"url"`
}

type examScopeListOutput struct {
	Total     int                 `json:"total"`
	UpdatedAt string              `json:"updated_at"`
	WallURL   string              `json:"wall_url"`
	Items     []examScopeListItem `json:"items"`
}

type examScopeGetInput struct {
	Slug       string `json:"slug,omitempty" jsonschema:"课程 slug（可选，与 course_name 至少填一），如 data-structures"`
	CourseName string `json:"course_name,omitempty" jsonschema:"课程名称或常见简称（可选，与 slug 至少填一），如 数据结构 / 计网 / 马原 / 概率论"`
}

type examScopeGetOutput struct {
	Slug                 string                                 `json:"slug"`
	CourseName           string                                 `json:"course_name"`
	Term                 string                                 `json:"term"`
	College              string                                 `json:"college"`
	Grade                string                                 `json:"grade,omitempty"`
	GradeLabel           string                                 `json:"grade_label,omitempty"`
	RecommendedSemester  string                                 `json:"recommended_semester,omitempty"`
	Status               string                                 `json:"status"`
	SourceType           string                                 `json:"source_type,omitempty"`
	Confidence           string                                 `json:"confidence,omitempty"`
	InferenceDisclaimer  string                                 `json:"inference_disclaimer,omitempty"`
	EvidencePapers       []libraryclient.ExamScopeEvidencePaper `json:"evidence_papers"`
	Summary              string                                 `json:"summary"`
	ScoreNote            string                                 `json:"score_note,omitempty"`
	QuestionTypes        []libraryclient.ExamScopeQuestionType  `json:"question_types"`
	KeyChapters          []string                               `json:"key_chapters"`
	ExcludedTopics       []string                               `json:"excluded_topics"`
	HighFreqPoints       []string                               `json:"high_freq_points"`
	StudyTips            []string                               `json:"study_tips"`
	DiscrepancyNotes     []string                               `json:"discrepancy_notes"`
	LinkedLibrarySubject string                                 `json:"linked_library_subject"`
	LinkedPracticeBank   string                                 `json:"linked_practice_bank"`
	LibraryURL           string                                 `json:"library_url"`
	PracticeURL          string                                 `json:"practice_url"`
	UpdatedAt            string                                 `json:"updated_at"`
	URL                  string                                 `json:"url"`
	SubmitURL            string                                 `json:"submit_url"`
}

type examScopeSubmitInput struct {
	CourseName        string   `json:"course_name" jsonschema:"课程名称（必填，2-40 字）"`
	Term              string   `json:"term" jsonschema:"学期（必填，如 2026-winter 或 2026 冬）"`
	College           string   `json:"college,omitempty" jsonschema:"学院或归属（可选，如 软件学院）"`
	TargetSlug        string   `json:"target_slug,omitempty" jsonschema:"要补充的目标课程 slug（可选）"`
	Summary           string   `json:"summary,omitempty" jsonschema:"考试范围摘要或总体说明（可选）"`
	QuestionTypesNote string   `json:"question_types_note,omitempty" jsonschema:"题型与分值说明（可选）"`
	KeyChapters       []string `json:"key_chapters,omitempty" jsonschema:"重点章节列表（可选）"`
	ExcludedTopics    []string `json:"excluded_topics,omitempty" jsonschema:"已确认不考或减负项列表（可选）"`
	StudyTips         []string `json:"study_tips,omitempty" jsonschema:"备考建议列表（可选）"`
	SourceNote        string   `json:"source_note,omitempty" jsonschema:"信息来源说明（可选，请勿含姓名/电话/群号等隐私）"`
	ContributorLabel  string   `json:"contributor_label,omitempty" jsonschema:"公开署名昵称（可选，留空为匿名同学）"`
}

type examScopeSubmitOutput struct {
	SubmissionID string `json:"submission_id"`
	Status       string `json:"status"`
	Message      string `json:"message"`
	WallURL      string `json:"wall_url"`
}

func submitAnnotations(title string) *mcpsdk.ToolAnnotations {
	return &mcpsdk.ToolAnnotations{
		Title:           title,
		ReadOnlyHint:    false,
		IdempotentHint:  false,
		DestructiveHint: boolPtr(false),
		OpenWorldHint:   boolPtr(false),
	}
}

func (h *Handler) registerExamScopeTools(server *mcpsdk.Server) error {
	listSchema, err := schemaFor[examScopeListInput](func(s *jsonschema.Schema) {
		if prop, ok := s.Properties["status"]; ok {
			prop.Enum = []any{"verified", "needs_review", "inferred", "updating"}
		}
		if prop, ok := s.Properties["grade"]; ok {
			prop.Enum = []any{"freshman", "sophomore", "junior", "senior", "general"}
		}
		if prop, ok := s.Properties["source_type"]; ok {
			prop.Enum = []any{"official_notice", "community_verified", "past_exam_inferred", "mixed_inferred", "collecting"}
		}
		if prop, ok := s.Properties["limit"]; ok {
			prop.Types = nil
			prop.Type = "integer"
			prop.Minimum = float64Ptr(1)
			prop.Maximum = float64Ptr(maxExamScopeLimit)
		}
	})
	if err != nil {
		return fmt.Errorf("build exam_scope_list schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "exam_scope_list",
		Description: "查询河南大学学生共建「期末范围墙」课程列表，支持按关键词、学期、学院、年级（grade）、来源类型（source_type）与核实状态（含 inferred 往年真题推断）筛选。转述 status=inferred 或 source_type=past_exam_inferred/mixed_inferred 课程时，必须明确向用户说明系根据往年真题推断且仅供参考，切勿表述为官方通知。",
		Annotations: readOnlyAnnotations("查询期末范围列表"),
		InputSchema: listSchema,
	}, h.examScopeList)

	getSchema, err := schemaFor[examScopeGetInput](nil)
	if err != nil {
		return fmt.Errorf("build exam_scope_get schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "exam_scope_get",
		Description: "复习某门课的首选入口：获取单门课程的完整期末考试范围（含年级归属、题型分值、key_chapters 重点章节、excluded_topics 已确认不考项、高频考点、备考建议、差异提醒、source_type/confidence/inference_disclaimer/evidence_papers 溯源证据，以及资料库/题库直达链接）。若课程含 inference_disclaimer 或 source_type 为往年真题推断，回复用户时必须明确披露「根据往年真题分析推断 · 仅供参考」。支持按 slug 或课程简称精确/模糊匹配。",
		Annotations: readOnlyAnnotations("获取课程期末范围详情"),
		InputSchema: getSchema,
	}, h.examScopeGet)

	submitSchema, err := schemaFor[examScopeSubmitInput](nil)
	if err != nil {
		return fmt.Errorf("build exam_scope_submit schema: %w", err)
	}
	mcpsdk.AddTool(server, &mcpsdk.Tool{
		Name:        "exam_scope_submit",
		Description: "向「期末范围墙」提交新课程范围或补充信息（进入 pending 待人工审核队列，绝不直接公开上墙）。服务端自动拦截手机号/邮箱/QQ号/微信号/身份证号/10位学号等隐私。",
		Annotations: submitAnnotations("投稿期末范围（待审核）"),
		InputSchema: submitSchema,
	}, h.examScopeSubmit)

	return nil
}

func (h *Handler) examScopeList(ctx context.Context, _ *mcpsdk.CallToolRequest, input examScopeListInput) (*mcpsdk.CallToolResult, examScopeListOutput, error) {
	status := strings.TrimSpace(input.Status)
	if status != "" && !slices.Contains(validExamScopeStatuses, status) {
		return nil, examScopeListOutput{}, errors.New("status 必须是 verified、needs_review、inferred 或 updating 之一")
	}
	grade := strings.ToLower(strings.TrimSpace(input.Grade))
	if grade != "" && !slices.Contains(validExamScopeGrades, grade) {
		return nil, examScopeListOutput{}, errors.New("grade 必须是 freshman、sophomore、junior、senior 或 general 之一")
	}
	sourceType := strings.ToLower(strings.TrimSpace(input.SourceType))
	if sourceType != "" && !slices.Contains(validExamScopeSourceTypes, sourceType) {
		return nil, examScopeListOutput{}, errors.New("source_type 参数值无效")
	}
	limit := defaultExamScopeLimit
	if input.Limit != nil {
		if *input.Limit < 1 || *input.Limit > maxExamScopeLimit {
			return nil, examScopeListOutput{}, fmt.Errorf("limit 必须在 1 到 %d 之间", maxExamScopeLimit)
		}
		limit = *input.Limit
	}
	q := url.Values{}
	if v := strings.TrimSpace(input.Q); v != "" {
		q.Set("q", v)
	}
	if v := strings.TrimSpace(input.Term); v != "" {
		q.Set("term", v)
	}
	if v := strings.TrimSpace(input.College); v != "" {
		q.Set("college", v)
	}
	if grade != "" {
		q.Set("grade", grade)
	}
	if sourceType != "" {
		q.Set("source_type", sourceType)
	}
	if status != "" {
		q.Set("status", status)
	}
	q.Set("limit", strconv.Itoa(limit))

	list, err := h.client.ListExamScopes(ctx, q)
	if err != nil {
		return nil, examScopeListOutput{}, upstreamMessage(err)
	}
	wallURL := list.WallURL
	if wallURL == "" {
		wallURL = examScopeWallDefaultURL
	}
	items := make([]examScopeListItem, 0, len(list.Items))
	lines := make([]string, 0, len(list.Items))
	for i, raw := range list.Items {
		item := toExamScopeListItem(raw, wallURL)
		items = append(items, item)
		label := examScopeStatusLabels[item.Status]
		if label == "" {
			label = item.Status
		}
		gradeText := item.RecommendedSemester
		if gradeText == "" {
			gradeText = item.GradeLabel
		}
		metaParts := []string{item.College}
		if gradeText != "" {
			metaParts = append(metaParts, gradeText)
		}
		metaParts = append(metaParts, item.Term, label)
		line := fmt.Sprintf("%d. %s（%s）\n   %s", i+1, item.CourseName, strings.Join(metaParts, " · "), item.Summary)
		if item.InferenceDisclaimer != "" {
			line += "\n   推断提示：" + item.InferenceDisclaimer
		}
		line += "\n   详情：" + item.URL
		lines = append(lines, line)
	}
	out := examScopeListOutput{
		Total:     list.Total,
		UpdatedAt: list.UpdatedAt,
		WallURL:   wallURL,
		Items:     items,
	}
	var text string
	if len(lines) == 0 {
		text = "未找到符合条件的期末范围记录，可前往 " + wallURL + " 投稿补充。"
	} else {
		text = fmt.Sprintf("期末范围墙共匹配 %d 门课程（返回 %d 门，页面：%s）：\n%s", list.Total, len(items), wallURL, strings.Join(lines, "\n"))
	}
	return textResult(text), out, nil
}

func (h *Handler) examScopeGet(ctx context.Context, _ *mcpsdk.CallToolRequest, input examScopeGetInput) (*mcpsdk.CallToolResult, examScopeGetOutput, error) {
	slug := strings.TrimSpace(input.Slug)
	courseName := strings.TrimSpace(input.CourseName)
	if slug == "" && courseName == "" {
		return nil, examScopeGetOutput{}, errors.New("请至少提供 slug 或 course_name 之一")
	}

	var matched libraryclient.ExamScope
	if slug != "" {
		item, err := h.client.GetExamScope(ctx, slug)
		if err != nil {
			var upstream *libraryclient.UpstreamError
			if errors.As(err, &upstream) && upstream.StatusCode == 404 {
				return nil, examScopeGetOutput{}, fmt.Errorf("未找到 slug=%s 的期末范围记录。", slug)
			}
			return nil, examScopeGetOutput{}, upstreamMessage(err)
		}
		matched = item
	} else {
		list, err := h.client.ListExamScopes(ctx, url.Values{"limit": {"50"}})
		if err != nil {
			return nil, examScopeGetOutput{}, upstreamMessage(err)
		}
		found, ok := matchExamScopeByName(list.Items, courseName)
		if !ok {
			return nil, examScopeGetOutput{}, fmt.Errorf("未找到与「%s」匹配的课程范围，可先调用 exam_scope_list 查看已收录课程或用 exam_scope_submit 投稿补充。", courseName)
		}
		matched = found
	}

	wallURL := h.client.ExamScopeWallURL()
	out := toExamScopeGetOutput(matched, wallURL)
	label := examScopeStatusLabels[out.Status]
	if label == "" {
		label = out.Status
	}
	headerMeta := []string{out.College}
	if out.RecommendedSemester != "" {
		headerMeta = append(headerMeta, out.RecommendedSemester)
	} else if out.GradeLabel != "" {
		headerMeta = append(headerMeta, out.GradeLabel)
	}
	headerMeta = append(headerMeta, out.Term, label)
	parts := []string{
		fmt.Sprintf("【%s】期末范围（%s）", out.CourseName, strings.Join(headerMeta, " · ")),
	}
	if out.InferenceDisclaimer != "" {
		parts = append(parts, "【往年真题推断声明】"+out.InferenceDisclaimer)
	}
	parts = append(parts, out.Summary)
	if len(out.EvidencePapers) > 0 {
		evLines := make([]string, 0, len(out.EvidencePapers))
		for _, ev := range out.EvidencePapers {
			evLines = append(evLines, fmt.Sprintf("  - %s（%s）", ev.Title, ev.Term))
		}
		parts = append(parts, fmt.Sprintf("推断依据（%d 份往年真题）：\n%s", len(out.EvidencePapers), strings.Join(evLines, "\n")))
	}
	if len(out.QuestionTypes) > 0 {
		qLines := make([]string, 0, len(out.QuestionTypes))
		for _, qt := range out.QuestionTypes {
			qLines = append(qLines, fmt.Sprintf("  - %s：%s（%d 分）", qt.Type, qt.Detail, qt.Points))
		}
		parts = append(parts, "题型与分值：\n"+strings.Join(qLines, "\n"))
	}
	if len(out.KeyChapters) > 0 {
		parts = append(parts, "重点章节："+strings.Join(out.KeyChapters, "；"))
	}
	if len(out.ExcludedTopics) > 0 {
		parts = append(parts, "已确认不考："+strings.Join(out.ExcludedTopics, "；"))
	}
	if len(out.DiscrepancyNotes) > 0 {
		parts = append(parts, "待复核提醒："+strings.Join(out.DiscrepancyNotes, "；"))
	}
	parts = append(parts, fmt.Sprintf("范围页：%s\n补充投稿：%s", out.URL, out.SubmitURL))
	return textResult(strings.Join(parts, "\n")), out, nil
}

func (h *Handler) examScopeSubmit(ctx context.Context, _ *mcpsdk.CallToolRequest, input examScopeSubmitInput) (*mcpsdk.CallToolResult, examScopeSubmitOutput, error) {
	if strings.TrimSpace(input.CourseName) == "" || strings.TrimSpace(input.Term) == "" {
		return nil, examScopeSubmitOutput{}, errors.New("course_name 和 term 为必填项")
	}
	req := libraryclient.ExamScopeSubmissionRequest{
		TargetSlug:        strings.TrimSpace(input.TargetSlug),
		CourseName:        strings.TrimSpace(input.CourseName),
		Term:              strings.TrimSpace(input.Term),
		College:           strings.TrimSpace(input.College),
		Summary:           strings.TrimSpace(input.Summary),
		QuestionTypesNote: strings.TrimSpace(input.QuestionTypesNote),
		KeyChapters:       input.KeyChapters,
		ExcludedTopics:    input.ExcludedTopics,
		StudyTips:         input.StudyTips,
		SourceNote:        strings.TrimSpace(input.SourceNote),
		ContributorLabel:  strings.TrimSpace(input.ContributorLabel),
		SourceChannel:     "mcp",
	}
	callerKey, _ := ctx.Value(callerKeyContextKey).(string)
	if callerKey == "" {
		callerKey = "default"
	}
	receipt, err := h.client.SubmitExamScope(ctx, req, "mcp:"+callerKey)
	if err != nil {
		var upstream *libraryclient.UpstreamError
		if errors.As(err, &upstream) {
			if upstream.StatusCode == 400 && upstream.Message != "" {
				return nil, examScopeSubmitOutput{}, errors.New(upstream.Message)
			}
			if upstream.StatusCode == 429 {
				return nil, examScopeSubmitOutput{}, errors.New("提交过于频繁，请稍后再试。")
			}
		}
		return nil, examScopeSubmitOutput{}, upstreamMessage(err)
	}
	wallURL := receipt.WallURL
	if wallURL == "" {
		wallURL = examScopeWallDefaultURL
	}
	msg := receipt.Message
	if msg == "" {
		msg = "已收到你的考试范围投稿，当前处于待人工核实状态，核实通过后将上墙公示。"
	}
	out := examScopeSubmitOutput{
		SubmissionID: receipt.SubmissionID,
		Status:       "pending",
		Message:      msg,
		WallURL:      wallURL,
	}
	text := fmt.Sprintf("投稿已进入待审核队列。\n提交编号：%s\n状态：pending（人工核实后才会公开上墙）\n说明：%s\n范围墙：%s", out.SubmissionID, out.Message, out.WallURL)
	return textResult(text), out, nil
}

var slugToPracticeBankKey = map[string]string{
	"data-structures":                 "data_structures",
	"digital-logic":                   "digital_logic",
	"computer-networks":               "computer_networks",
	"probability-statistics-a":        "probability_statistics_a",
	"probability-statistics-software": "probability_statistics_a",
	"marxism-principles":              "mayuan",
	"python-development":              "python_development",
}

func safeRelativePath(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "//") || strings.ContainsAny(trimmed, "\r\n\\") {
		return ""
	}
	return trimmed
}

func resolveExamScopeLinks(raw libraryclient.ExamScope) (libraryURL, practiceURL string) {
	libraryURL = safeRelativePath(raw.LibraryURL)
	if libraryURL == "" && strings.TrimSpace(raw.LinkedLibrarySubject) != "" {
		libraryURL = "/library?q=" + url.QueryEscape(strings.TrimSpace(raw.LinkedLibrarySubject))
	}
	practiceURL = safeRelativePath(raw.PracticeURL)
	if practiceURL == "" {
		if key := slugToPracticeBankKey[raw.Slug]; key != "" {
			practiceURL = "/practice?bank=" + url.QueryEscape(key)
		} else if bank := strings.TrimSpace(raw.LinkedPracticeBank); bank != "" {
			practiceURL = "/practice?bank=" + url.QueryEscape(bank)
		}
	}
	return libraryURL, practiceURL
}

func toExamScopeListItem(raw libraryclient.ExamScope, wallURL string) examScopeListItem {
	itemURL := raw.URL
	if itemURL == "" {
		itemURL = wallURL + "?course=" + url.QueryEscape(raw.Slug)
	}
	libraryURL, practiceURL := resolveExamScopeLinks(raw)
	return examScopeListItem{
		Slug:                 raw.Slug,
		CourseName:           raw.CourseName,
		Term:                 raw.Term,
		College:              raw.College,
		Grade:                raw.Grade,
		GradeLabel:           raw.GradeLabel,
		RecommendedSemester:  raw.RecommendedSemester,
		Status:               raw.Status,
		SourceType:           raw.SourceType,
		Confidence:           raw.Confidence,
		InferenceDisclaimer:  raw.InferenceDisclaimer,
		EvidencePapers:       nonNilEvidenceSlice(raw.EvidencePapers),
		Summary:              raw.Summary,
		KeyChapters:          nonNilSlice(raw.KeyChapters),
		ExcludedTopics:       nonNilSlice(raw.ExcludedTopics),
		QuestionTypes:        nonNilQTSlice(raw.QuestionTypes),
		LinkedLibrarySubject: raw.LinkedLibrarySubject,
		LinkedPracticeBank:   raw.LinkedPracticeBank,
		LibraryURL:           libraryURL,
		PracticeURL:          practiceURL,
		UpdatedAt:            raw.UpdatedAt,
		URL:                  itemURL,
	}
}

func toExamScopeGetOutput(raw libraryclient.ExamScope, wallURL string) examScopeGetOutput {
	itemURL := raw.URL
	if itemURL == "" {
		itemURL = wallURL + "?course=" + url.QueryEscape(raw.Slug)
	}
	submitURL := raw.SubmitURL
	if submitURL == "" {
		submitURL = wallURL + "?submit=" + url.QueryEscape(raw.Slug)
	}
	libraryURL, practiceURL := resolveExamScopeLinks(raw)
	return examScopeGetOutput{
		Slug:                 raw.Slug,
		CourseName:           raw.CourseName,
		Term:                 raw.Term,
		College:              raw.College,
		Grade:                raw.Grade,
		GradeLabel:           raw.GradeLabel,
		RecommendedSemester:  raw.RecommendedSemester,
		Status:               raw.Status,
		SourceType:           raw.SourceType,
		Confidence:           raw.Confidence,
		InferenceDisclaimer:  raw.InferenceDisclaimer,
		EvidencePapers:       nonNilEvidenceSlice(raw.EvidencePapers),
		Summary:              raw.Summary,
		ScoreNote:            raw.ScoreNote,
		QuestionTypes:        nonNilQTSlice(raw.QuestionTypes),
		KeyChapters:          nonNilSlice(raw.KeyChapters),
		ExcludedTopics:       nonNilSlice(raw.ExcludedTopics),
		HighFreqPoints:       nonNilSlice(raw.HighFreqPoints),
		StudyTips:            nonNilSlice(raw.StudyTips),
		DiscrepancyNotes:     nonNilSlice(raw.DiscrepancyNotes),
		LinkedLibrarySubject: raw.LinkedLibrarySubject,
		LinkedPracticeBank:   raw.LinkedPracticeBank,
		LibraryURL:           libraryURL,
		PracticeURL:          practiceURL,
		UpdatedAt:            raw.UpdatedAt,
		URL:                  itemURL,
		SubmitURL:            submitURL,
	}
}

func matchExamScopeByName(items []libraryclient.ExamScope, query string) (libraryclient.ExamScope, bool) {
	normQuery := normalizeSearchText(query)
	if normQuery == "" {
		return libraryclient.ExamScope{}, false
	}
	variants := expandNormalizedVariants(normQuery)
	// Exact name or slug match first.
	for _, item := range items {
		normName := normalizeSearchText(item.CourseName)
		normSlug := normalizeSearchText(item.Slug)
		for _, v := range variants {
			if normName == v || normSlug == v {
				return item, true
			}
		}
	}
	// Keyword or substring match second.
	for _, item := range items {
		normName := normalizeSearchText(item.CourseName)
		for _, v := range variants {
			if strings.Contains(normName, v) || strings.Contains(v, normName) {
				return item, true
			}
			for _, kw := range item.Keywords {
				if normalizeSearchText(kw) == v {
					return item, true
				}
			}
		}
	}
	return libraryclient.ExamScope{}, false
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

func nonNilQTSlice(in []libraryclient.ExamScopeQuestionType) []libraryclient.ExamScopeQuestionType {
	if in == nil {
		return []libraryclient.ExamScopeQuestionType{}
	}
	return in
}

func nonNilEvidenceSlice(in []libraryclient.ExamScopeEvidencePaper) []libraryclient.ExamScopeEvidencePaper {
	if in == nil {
		return []libraryclient.ExamScopeEvidencePaper{}
	}
	return in
}
