package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const (
	examScopesRoute                  = "/api/v1/exam-scopes"
	examScopeDetailRoute             = "/api/v1/exam-scopes/{slug}"
	examScopeSubmissionsRoute        = "/api/v1/exam-scopes/submissions"
	consoleExamScopeSubmissionsRoute = "/api/v1/console/exam-scopes/submissions"
	consoleExamScopeApproveRoute     = "/api/v1/console/exam-scopes/submissions/{submission_id}/approve"
	consoleExamScopeRejectRoute      = "/api/v1/console/exam-scopes/submissions/{submission_id}/reject"

	examScopeWallURL          = "https://henukit.cn/exam-scope"
	examScopeSubmitWindow     = 10 * time.Minute
	examScopeSubmitClientMax  = int64(10)
	examScopeSubmitGlobalMax  = int64(120)
	examScopeMaxListLimit     = 100
	examScopeDefaultListLimit = 50
	examScopeMaxArrayItems    = 30
	examScopeMaxItemRunes     = 300
)

var (
	examScopeSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,79}$`)

	examScopeAllowedStatuses = map[string]bool{
		"verified":     true,
		"needs_review": true,
		"inferred":     true,
		"updating":     true,
	}
	examScopeAllowedGrades = map[string]bool{
		"freshman":  true,
		"sophomore": true,
		"junior":    true,
		"senior":    true,
		"general":   true,
	}
	examScopeAllowedSourceTypes = map[string]bool{
		"official_notice":    true,
		"community_verified": true,
		"past_exam_inferred": true,
		"mixed_inferred":     true,
		"collecting":         true,
	}
	examScopeAllowedSubmissionStatuses = map[string]bool{
		"pending":  true,
		"approved": true,
		"rejected": true,
	}
	examScopeAllowedChannels = map[string]bool{
		"web": true,
		"mcp": true,
	}

	// Strict server-side PII patterns for exam scope submissions.
	examScopePhonePattern     = regexp.MustCompile(`(?:^|[^0-9])1[3-9][0-9]{9}(?:$|[^0-9])`)
	examScopeEmailPattern     = regexp.MustCompile(`(?i)[A-Z0-9._%+-]+\s*@\s*[A-Z0-9.-]+\.[A-Z]{2,}`)
	examScopeQQPattern        = regexp.MustCompile(`(?i)(?:QQ\s*群?|扣扣\s*群?|群号)\s*[:：#]?\s*[1-9][0-9]{4,11}`)
	examScopeWeChatIDPattern  = regexp.MustCompile(`(?i)(?:微信|wxid|wechat|v信|vx|wx)\s*(?:号|id)?\s*[:：#_ -]?\s*[a-zA-Z0-9][a-zA-Z0-9_-]{5,19}`)
	examScopeIDCardPattern    = regexp.MustCompile(`(?:^|[^0-9])[1-9][0-9]{5}(?:19|20)[0-9]{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{3}[0-9Xx](?:$|[^0-9Xx])`)
	examScopeStudentIDPattern = regexp.MustCompile(`(?:^|[^0-9])[0-9]{10}(?:$|[^0-9])`)
)

// ExamScopeQuestionType describes one exam section score item.
type ExamScopeQuestionType struct {
	Type        string `json:"type"`
	Detail      string `json:"detail"`
	Points      int    `json:"points"`
	Approximate bool   `json:"approximate,omitempty"`
	Inferred    bool   `json:"inferred,omitempty"`
	Note        string `json:"note,omitempty"`
}

// ExamScopeEvidencePaper cites one real past exam material backing an inferred scope.
type ExamScopeEvidencePaper struct {
	MaterialID   string `json:"material_id"`
	Title        string `json:"title"`
	Term         string `json:"term,omitempty"`
	PaperType    string `json:"paper_type,omitempty"`
	ScoreSummary string `json:"score_summary,omitempty"`
}

// ExamScope represents one published course exam scope entry.
type ExamScope struct {
	Slug                 string                   `json:"slug"`
	Code                 string                   `json:"code"`
	CourseName           string                   `json:"course_name"`
	Term                 string                   `json:"term"`
	TermLabel            string                   `json:"term_label"`
	College              string                   `json:"college"`
	CollegeID            string                   `json:"college_id"`
	Grade                string                   `json:"grade"`
	GradeLabel           string                   `json:"grade_label"`
	RecommendedSemester  string                   `json:"recommended_semester,omitempty"`
	Status               string                   `json:"status"`
	SourceType           string                   `json:"source_type"`
	Confidence           string                   `json:"confidence,omitempty"`
	InferenceDisclaimer  string                   `json:"inference_disclaimer,omitempty"`
	EvidencePapers       []ExamScopeEvidencePaper `json:"evidence_papers"`
	Summary              string                   `json:"summary"`
	ScoreNote            string                   `json:"score_note"`
	QuestionTypes        []ExamScopeQuestionType  `json:"question_types"`
	KeyChapters          []string                 `json:"key_chapters"`
	HighFreqPoints       []string                 `json:"high_freq_points"`
	ExcludedTopics       []string                 `json:"excluded_topics"`
	StudyTips            []string                 `json:"study_tips"`
	DiscrepancyNotes     []string                 `json:"discrepancy_notes"`
	Keywords             []string                 `json:"keywords"`
	LinkedLibrarySubject string                   `json:"linked_library_subject"`
	LinkedPracticeBank   string                   `json:"linked_practice_bank"`
	LibraryURL           string                   `json:"library_url"`
	PracticeURL          string                   `json:"practice_url"`
	UpdatedAt            time.Time                `json:"updated_at"`
	URL                  string                   `json:"url"`
	SubmitURL            string                   `json:"submit_url"`
}

// ExamScopeListSummary summarizes counts across the matched exam scopes.
type ExamScopeListSummary struct {
	Total       int `json:"total"`
	Verified    int `json:"verified"`
	NeedsReview int `json:"needs_review"`
	Inferred    int `json:"inferred"`
	Updating    int `json:"updating"`
}

// ExamScopeListResponse is returned by GET /api/v1/exam-scopes.
type ExamScopeListResponse struct {
	Total     int                  `json:"total"`
	UpdatedAt string               `json:"updated_at"`
	WallURL   string               `json:"wall_url"`
	Summary   ExamScopeListSummary `json:"summary"`
	Items     []ExamScope          `json:"items"`
}

// ExamScopeSubmissionRequest is accepted by POST /api/v1/exam-scopes/submissions.
type ExamScopeSubmissionRequest struct {
	TargetSlug        string   `json:"target_slug,omitempty"`
	CourseName        string   `json:"course_name"`
	Term              string   `json:"term"`
	College           string   `json:"college,omitempty"`
	Summary           string   `json:"summary,omitempty"`
	QuestionTypesNote string   `json:"question_types_note,omitempty"`
	KeyChapters       []string `json:"key_chapters,omitempty"`
	ExcludedTopics    []string `json:"excluded_topics,omitempty"`
	HighFreqPoints    []string `json:"high_freq_points,omitempty"`
	StudyTips         []string `json:"study_tips,omitempty"`
	DiscrepancyNotes  []string `json:"discrepancy_notes,omitempty"`
	SourceType        string   `json:"source_type,omitempty"`
	SourceNote        string   `json:"source_note,omitempty"`
	ContributorLabel  string   `json:"contributor_label,omitempty"`
	SourceChannel     string   `json:"source_channel,omitempty"`
}

// ExamScopeSubmissionPayload stores the normalized submission body in JSONB.
type ExamScopeSubmissionPayload struct {
	Summary           string   `json:"summary,omitempty"`
	QuestionTypesNote string   `json:"question_types_note,omitempty"`
	KeyChapters       []string `json:"key_chapters,omitempty"`
	ExcludedTopics    []string `json:"excluded_topics,omitempty"`
	HighFreqPoints    []string `json:"high_freq_points,omitempty"`
	StudyTips         []string `json:"study_tips,omitempty"`
	DiscrepancyNotes  []string `json:"discrepancy_notes,omitempty"`
	SourceType        string   `json:"source_type,omitempty"`
	SourceNote        string   `json:"source_note,omitempty"`
}

// ExamScopeSubmissionRecord represents a row in library_exam_scope_submissions.
type ExamScopeSubmissionRecord struct {
	SubmissionID     string                     `json:"submission_id"`
	TargetSlug       *string                    `json:"target_slug,omitempty"`
	CourseName       string                     `json:"course_name"`
	Term             string                     `json:"term"`
	College          string                     `json:"college"`
	Payload          ExamScopeSubmissionPayload `json:"payload"`
	ContributorLabel string                     `json:"contributor_label"`
	SourceChannel    string                     `json:"source_channel"`
	Status           string                     `json:"status"`
	ReviewNote       *string                    `json:"review_note,omitempty"`
	ReviewerUserID   *string                    `json:"reviewer_user_id,omitempty"`
	ReviewedAt       *time.Time                 `json:"reviewed_at,omitempty"`
	CreatedAt        time.Time                  `json:"created_at"`
	UpdatedAt        time.Time                  `json:"updated_at"`
}

type examScopeApproveRequest struct {
	Slug                 string `json:"slug,omitempty"`
	Status               string `json:"status,omitempty"`
	ReviewNote           string `json:"review_note,omitempty"`
	Summary              string `json:"summary,omitempty"`
	ScoreNote            string `json:"score_note,omitempty"`
	LinkedLibrarySubject string `json:"linked_library_subject,omitempty"`
	LinkedPracticeBank   string `json:"linked_practice_bank,omitempty"`
}

type examScopeRejectRequest struct {
	ReviewNote string `json:"review_note"`
}

const examScopeSelectColumns = `
	slug, code, course_name, term, term_label, college, college_id,
	grade, grade_label, recommended_semester, status, source_type, confidence,
	inference_disclaimer, evidence_papers,
	summary, score_note, question_types, key_chapters, high_freq_points,
	excluded_topics, study_tips, discrepancy_notes, keywords,
	linked_library_subject, linked_practice_bank, updated_at
`

const examScopeSubmissionSelectColumns = `
	submission_id, target_slug, course_name, term, college, payload,
	contributor_label, source_channel, status, review_note, reviewer_user_id,
	reviewed_at, created_at, updated_at
`

var examScopeSeedData = []struct {
	slug, code, courseName, term, termLabel, college, collegeID, status string
	grade, gradeLabel, recommendedSemester, sourceType, confidence      string
	inferenceDisclaimer                                                 string
	evidencePapers                                                      []ExamScopeEvidencePaper
	summary, scoreNote                                                  string
	questionTypes                                                       []ExamScopeQuestionType
	keyChapters, highFreqPoints, excludedTopics                         []string
	studyTips, discrepancyNotes, keywords                               []string
	linkedLibrarySubject, linkedPracticeBank                            string
	updatedAt                                                           time.Time
}{
	{
		slug: "data-structures", code: "01", courseName: "数据结构", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "verified",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上", sourceType: "community_verified",
		summary:   "百分制试卷，客观题占 40 分、算法题 10 分、综合应用大题 50 分；四道综合大题集中覆盖树与二叉树、图、查找与排序。",
		scoreNote: "总分 100 分，综合应用大题分值占比最高，建议优先攻克。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "单选", Detail: "10 题 × 2 分", Points: 20},
			{Type: "填空", Detail: "10 题 × 1 分", Points: 10},
			{Type: "判断", Detail: "10 题 × 1 分", Points: 10},
			{Type: "算法题", Detail: "2 题 × 5 分", Points: 10, Note: "具体作答形式待复核"},
			{Type: "综合应用", Detail: "4 题（12 / 12 / 13 / 13 分）", Points: 50},
		},
		keyChapters: []string{"第六章 树与二叉树", "第七章 图", "第九章 查找", "第十章 排序"},
		highFreqPoints: []string{
			"二叉树的遍历、还原与线索化、哈夫曼树构造",
			"图的深度与广度遍历、最小生成树与单源最短路径",
			"顺序/折半查找过程、二叉排序树与哈希表平均查找长度",
			"经典内排序每趟中间结果、稳定性与时间/空间复杂度对比",
		},
		excludedTopics: []string{
			"Floyd 多源最短路径（已确认不纳入本次期末考查）",
			"B-树与 B+树（课堂有讲授，已确认不纳入本次期末考查）",
		},
		studyTips: []string{
			"先练透综合应用四块核心题型，确保 50 分大题拿稳基础步骤分。",
			"复习课本经典核心算法思想，重点掌握过程推演而非死背语法细节。",
		},
		discrepancyNotes: []string{
			"两道算法题各 5 分说法一致，但考查形式存在「算法分析」「算法设计（不要求写完整代码）」「算法填空」几种转述，建议同时准备思路分析与伪代码。",
			"个别笔记曾将大题记为数组、排序、查找，与多班共识的「树 + 图 + 查找 + 排序」不一致，建议仍以后者为主线复习。",
		},
		keywords:             []string{"树", "二叉树", "图", "查找", "排序", "Floyd", "B-树", "B+树", "算法", "综合应用"},
		linkedLibrarySubject: "数据结构", linkedPracticeBank: "数据结构",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "digital-logic", code: "02", courseName: "数字逻辑", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "needs_review",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上", sourceType: "community_verified",
		summary:   "百分制试卷，客观题约占 50 分，计算分析、设计应用与论述题合计 50 分；计算题以平时课堂学过的内容为主。",
		scoreNote: "按百分卷倒推判断题约占 10 分，题量与单题分值待进一步核实。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择", Detail: "15 题 × 2 分", Points: 30},
			{Type: "填空", Detail: "5 题 × 2 分", Points: 10},
			{Type: "判断", Detail: "记「10」，未注明单题分值", Points: 10, Approximate: true, Note: "按百分制倒推约占 10 分"},
			{Type: "计算分析", Detail: "3 题", Points: 25},
			{Type: "设计应用", Detail: "题量待核", Points: 15},
			{Type: "论述", Detail: "1 题", Points: 10},
		},
		keyChapters: []string{"数制与编码转换", "逻辑代数基础与化简", "组合逻辑电路分析与设计", "触发器与时序逻辑基础"},
		highFreqPoints: []string{
			"常见进制转换、原码/反码/补码与 BCD 码计算",
			"公式法与卡诺图化简逻辑函数（含无关项）",
			"中规模组合逻辑器件（译码器、数据选择器）应用设计",
			"课堂已讲授的典型电路分析与计算例题",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"优先重做课堂计算例题与组合逻辑电路设计题。",
			"论述题建议提前梳理数字系统设计流程、组合与时序电路特点对比等主干概念。",
		},
		discrepancyNotes: []string{
			"判断题仅记录了数字 10，尚未确认具体题量。",
			"第七章时序逻辑的考查深度、消除竞争冒险的方法是否纳入以及论述题主题仍待核实。",
		},
		keywords:             []string{"卡诺图", "逻辑化简", "组合逻辑", "时序逻辑", "竞争冒险", "计算分析", "论述"},
		linkedLibrarySubject: "数字逻辑", linkedPracticeBank: "数字逻辑",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "computer-networks", code: "03", courseName: "计算机网络", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "needs_review",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上", sourceType: "mixed_inferred", confidence: "medium",
		inferenceDisclaimer: "题型分值结构根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据资料库 2 份往年 A/B 扫描原卷）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "bfb85586-44d2-52e6-a47a-2f6662fcf2ca", Title: "计算机网络_真题_试卷A卷", Term: "往年A卷（8页正卷+3页答案）", PaperType: "scanned_pdf", ScoreSummary: "单选20×2=40、填空20×1=20、简答5×6=30、综合1×10=10"},
			{MaterialID: "506ff68c-4141-53fb-a3e3-119224703e8a", Title: "计算机网络_真题_试卷B卷", Term: "往年B卷（8页正卷+3页答案）", PaperType: "scanned_pdf", ScoreSummary: "单选20×2=40、填空20×1=20、简答5×6=30、综合1×10=10"},
		},
		summary:   "暂按前五章主线安排复习，涵盖概述、物理层、数据链路层、网络层与运输层；题型分值依据资料库 2 份往年 A/B 卷推断供参考。",
		scoreNote: "题型分值依据资料库 2 份往年 A/B 卷（闭卷 120 分钟 100 分）推断，仅供参考；本学期是否删减应用层以任课教师通知为准。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "单项选择题", Detail: "20 题 × 2 分", Points: 40, Inferred: true, Note: "依据往年 A/B 卷（2/2 卷一致）推断"},
			{Type: "填空题", Detail: "20 题 × 1 分", Points: 20, Inferred: true, Note: "依据往年 A/B 卷（2/2 卷一致）推断"},
			{Type: "简答题", Detail: "5 题 × 6 分", Points: 30, Inferred: true, Note: "依据往年 A/B 卷（2/2 卷一致）推断"},
			{Type: "综合题", Detail: "1 题 × 10 分", Points: 10, Inferred: true, Note: "依据往年 A/B 卷（2/2 卷一致）推断"},
		},
		keyChapters: []string{"第 1 章 概述", "第 2 章 物理层", "第 3 章 数据链路层", "第 4 章 网络层", "第 5 章 运输层"},
		highFreqPoints: []string{
			"OSI 七层模型与 TCP/IP 体系结构、时延与带宽指标计算",
			"信道复用技术、奈氏准则与香农公式基础",
			"成帧、CRC 校验、CSMA/CD 协议与以太网交换机自学习",
			"IPv4 编址、子网划分与 CIDR 聚合、路由表转发与 ARP",
			"TCP/UDP 对比、三次握手与四次挥手、可靠传输与拥塞控制",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"按自底向上或自顶向下顺序串联五层协议栈，把子网划分与 TCP 状态机计算练熟。",
			"利用课堂阶段测验查漏补缺，同时结合历年综合题熟悉简答与计算问法。",
		},
		discrepancyNotes: []string{
			"有同学转述第四章仅考查部分内容，但尚无具体删减清单，请勿自行跳过关键协议与子网计算。",
			"「应用层不考」属于同学间讨论口径而非教师正式通知，建议仍浏览 DNS、HTTP 等核心概念。",
			"平时线上五次课堂测验适合巩固基础，不能据此判断会直接出原题。",
		},
		keywords:             []string{"计网", "物理层", "数据链路层", "网络层", "运输层", "TCP", "IP", "子网划分", "应用层"},
		linkedLibrarySubject: "计算机网络", linkedPracticeBank: "计算机网络",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "probability-statistics-a", code: "04", courseName: "概率论与数理统计 A", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "needs_review",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上 / 大二下", sourceType: "mixed_inferred", confidence: "high",
		inferenceDisclaimer: "题型分值结构根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据数学学院 2020–2026 学年 8 份公共课真题；软件学院独立命题请查看软件学院分版）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "0edadb23-5895-54fd-8fba-694c02eda097", Title: "概率论与数理统计_真题_2020-2021学年第1学期B卷", Term: "2020-2021-1（课程B·A卷）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "2ca8abab-752b-5b44-8d49-19f21c69d3db", Title: "概率论与数理统计_真题_2020-2021学年第2学期A卷", Term: "2020-2021-2（课程A·A卷）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "25bdc901-76d5-5c05-8ce4-341d4f7920ae", Title: "概率论与数理统计_真题_2023-2024学年第1学期A卷", Term: "2023-2024-1（课程B·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "b4fec879-60da-5158-9b23-4a4962eec53f", Title: "概率论与数理统计_真题_2023-2024学年第2学期A卷", Term: "2023-2024-2（课程A·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "263dcf3b-163f-54f0-aa65-ddb5f6332705", Title: "概率论与数理统计_真题_2024-2025学年第1学期A卷", Term: "2024-2025-1（课程B·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "896c1fe4-1eb4-56b9-9359-0be94d6538be", Title: "概率论与数理统计_真题_2024-2025学年第2学期A卷", Term: "2024-2025-2（课程A·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "2077527e-8ba7-5ac0-b302-d7d559d2d6c3", Title: "概率论与数理统计_真题_2025-2026学年第1学期B卷", Term: "2025-2026-1（课程B·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "e6d85655-db41-572b-9a81-59d305f49eec", Title: "概率论与数理统计_真题_2025-2026学年第2学期A卷", Term: "2025-2026-2（课程A·A卷）", PaperType: "official_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
		},
		summary:   "整体复习范围至第七章并涉及少量数理统计内容，注意不同教学班截止小节存在差异。",
		scoreNote: "题型分值依据数学学院 2020–2026 共 8 份公共课真题推断（8/8 卷均为 30+15+44+11）；软件学院独立命题为 10+10+40+40，请勿混淆。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "单项选择题", Detail: "10 题 × 3 分", Points: 30, Inferred: true, Note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断"},
			{Type: "填空题", Detail: "5 题 × 3 分", Points: 15, Inferred: true, Note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断"},
			{Type: "计算题", Detail: "4 题 × 11 分", Points: 44, Inferred: true, Note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断"},
			{Type: "证明题", Detail: "1 题 × 11 分", Points: 11, Inferred: true, Note: "依据 2020–2026 数学学院 8 份公共课真题（8/8 一致）推断"},
		},
		keyChapters: []string{"第 1 章 随机事件与概率", "第 2–3 章 随机变量及其分布", "第 4 章 随机变量的数字特征", "第 5–6 章 大数定律与样本基础", "第 7 章 参数估计（少量内容）"},
		highFreqPoints: []string{
			"条件概率、全概率公式与贝叶斯公式综合应用",
			"二项、泊松、均匀、指数与正态分布的概率计算",
			"二维随机变量联合分布、边缘分布与独立性判定",
			"数学期望、方差、协方差与相关系数计算",
			"第六章抽样分布与常见统计量基础题型",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"先牢记常见分布的分布律/密度函数及期望方差公式，减少计算卡壳。",
			"对照本教学班课堂笔记确认第七章具体截止小节，避免遗漏。",
		},
		discrepancyNotes: []string{
			"「考到 7.5」仅对应个别教学班进度，不可直接当作软件学院或其他教学班的统一截止点。",
			"是否考查需查标准正态分布表的计算题尚未最终确认。",
			"部分教学班布置的第六章课后练习（第 1、3、4、5、7、8(2)、9 题）属于平时作业，不等同于考前划题。",
		},
		keywords:             []string{"概率论", "数理统计", "第七章", "正态分布", "贝叶斯", "期望", "方差", "参数估计"},
		linkedLibrarySubject: "概率论", linkedPracticeBank: "概率论与数理统计",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "marxism-principles", code: "05", courseName: "马克思主义基本原理概论", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "verified",
		grade: "general", gradeLabel: "跨年级公共课", recommendedSemester: "跨年级公共课", sourceType: "community_verified",
		summary:   "卷面成绩占 70 分、平时成绩占 30 分；复习以第 1–4 章为主，第 6、7 章涉及少量重点原理，考场需自备涂卡铅笔。",
		scoreNote: "总评构成：卷面 70 分 + 平时 30 分；客观题含判断 10 题及单选/多选共 15 题。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "卷面客观题（判断 10 题 + 选择 15 题）", Detail: "计入 70 分卷面（单/多选各自题量待核）", Points: 55, Approximate: true, Note: "由卷面 70 分扣除 15 分论述题推算"},
			{Type: "卷面论述题", Detail: "1 题两小问，每问约 300–400 字", Points: 15},
			{Type: "平时成绩", Detail: "作业、课堂表现与考勤综合", Points: 30},
		},
		keyChapters: []string{
			"第 1–4 章 核心哲学与政治经济学原理（重点）",
			"第 6 章 社会主义的发展及其规律（少量出题）",
			"第 7 章 共产主义崇高理想及其最终实现（少量出题）",
		},
		highFreqPoints: []string{
			"区分「两个必然」（历史发展趋势）与「两个决不会」（旧形态消亡与新关系产生的条件，教材约 294 页）",
			"无产阶级历史使命、革命目的、生产资料公有制，以及按资/按劳/按需分配辨析（约 295–297 页）",
			"无产阶级政党领导、共同富裕、共产主义最高理想，以及社会主义发展道路多样性的原因（约 300–311 页）",
			"共产主义社会三个基本特征：物质财富极大丰富、社会关系高度和谐、人的自由而全面发展（约 328–334 页）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"考试务必携带 2B 涂卡铅笔与橡皮，客观题注意填涂规范。",
			"论述题两小问每问控制在 300–400 字，先亮明教材原话观点再结合材料分点展开。",
		},
		discrepancyNotes: []string{
			"选择部分共计 15 题，但单选与多选各自具体题量尚未明确。",
			"第 5 章暂未见单独说明；政治经济学部分（剩余价值、资本有机构成等）是否涉及计算题仍待确认。",
			"课堂重点整理对应部分教学班进度，具体教材页码请以个人所持教材版本核对。",
		},
		keywords:             []string{"马原", "两个必然", "两个决不会", "剩余价值", "论述题", "涂卡铅笔", "共产主义", "政治经济学"},
		linkedLibrarySubject: "马原", linkedPracticeBank: "马克思主义基本原理",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "python-development", code: "06", courseName: "Python 开发与应用", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "updating",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上", sourceType: "collecting",
		summary:       "暂未核实到本学期期末题型、编程题考查要求或具体截止章节，当前处于持续征集状态。",
		scoreNote:     "待补充本学期题型分值、是否手写代码及编程题占比，欢迎同课同学投稿。",
		questionTypes: []ExamScopeQuestionType{},
		keyChapters:   []string{"待核实本学期具体截止章节"},
		highFreqPoints: []string{
			"基础语法、流程控制与字符串切片/格式化",
			"列表、元组、字典与集合的常用方法及推导式",
			"函数定义、参数传递、作用域与常见内置函数",
			"文件读写、异常处理与基础面向对象语法",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"在明确考试范围前，建议先通过刷题保持读程序与基础语法手感。",
			"如任课老师在课堂或通知中公布范围，欢迎点击右上角「投稿范围」帮助同课同学同步。",
		},
		discrepancyNotes: []string{
			"本学期期末题型、编程题要求与截止章节均暂未核实，已有题库只能用于平时练手，不能替代本班考试范围通知。",
		},
		keywords:             []string{"Python", "编程", "列表", "字典", "函数", "文件操作", "待补充"},
		linkedLibrarySubject: "Python", linkedPracticeBank: "Python",
		updatedAt: time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "advanced-math-a1", code: "07", courseName: "高等数学 A（一）", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一上", sourceType: "past_exam_inferred", confidence: "high",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2023–2026 学年第 1 学期 4 份正式期末 A 卷，含软件类分卷）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "4492b4b4-e75e-59e6-882f-cb135cebd1f1", Title: "高等数学A（一）_真题_2023-2024学年第1学期A卷", Term: "2023-2024-1", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "8c2fd864-c4f4-53a5-905a-2c21ec781e9b", Title: "高等数学A（一）_真题_2024-2025学年第1学期A卷", Term: "2024-2025-1", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "72144c90-38c2-531f-b2ee-eac5d1bd0042", Title: "高等数学A（一）_真题_2025-2026学年第1学期A卷", Term: "2025-2026-1", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "f2b35ceb-d9f8-5909-b76f-25736657d589", Title: "高等数学A（一）_真题_2025-2026学年第1学期A卷_软件类", Term: "2025-2026-1（软件类）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
		},
		summary:   "大一上理工科核心微积分课程，闭卷 120 分钟、满分 100 分；连续 3 学年 4 份 A 卷结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11），主考一元函数微积分；软件类分卷填空额外涉及空间平面方程。",
		scoreNote: "依据 2023–2026 共 4 份期末 A 卷推断（4/4 卷一致）；2024–2025 起通用卷标注带 * 题目为两性一度题目。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "10 题 × 3 分", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "5 题 × 3 分", Points: 15, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 11 分", Points: 44, Inferred: true},
			{Type: "证明题", Detail: "1 题 × 11 分", Points: 11, Inferred: true},
		},
		keyChapters: []string{
			"第 1 章 函数、极限与连续（间断点、等价无穷小、连续定参）",
			"第 2 章 导数与微分（导数定义、参数/隐函数一二阶导数）",
			"第 3 章 微分中值定理与导数应用（罗尔/拉格朗日辅助函数、极值拐点）",
			"第 4–5 章 不定积分与定积分（换元/分部、变上限积分、反常积分）",
			"第 6 章 定积分几何应用（平面面积与旋转体体积）",
			"软件类补充：2025–2026 软件类分卷填空涉及空间平面方程",
		},
		highFreqPoints: []string{
			"未定式极限计算（洛必达/泰勒/等价无穷小，4/4 卷计算第 1 题必考）",
			"参数方程或隐函数一阶与二阶导数（4/4 卷计算第 2 题必考）",
			"不定积分与定积分计算（分部/换元/有理无理函数，4/4 卷计算第 3 题必考）",
			"定积分求平面图形面积与绕坐标轴或非坐标轴旋转体体积（4/4 卷计算第 4 题必考）",
			"区间 [0,1] 上构造辅助函数应用罗尔中值定理证明（4/4 卷压轴证明题必考）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"4 道计算题（44 分）位置极其固定：极限 → 参数/隐函数二阶导 → 积分计算 → 面积与旋转体体积，按此四块集中演练效率最高。",
			"软件类相关教学班额外巩固空间平面与直线方程基础填空题。",
		},
		discrepancyNotes: []string{
			"本范围由往年 4 份 A 卷统计推断，非本学期官方通知；具体教学班进度与难题分布以任课教师说明为准。",
			"2025–2026 软件类分卷明确适用于网络工程、软件工程、可视化方向、数智空间、工程智能软件等方向，包含空间平面方程填空题。",
		},
		keywords:             []string{"高数A一", "高等数学A", "大一上", "极限", "导数", "中值定理", "定积分", "旋转体体积", "往年推断"},
		linkedLibrarySubject: "高等数学A（一）", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "advanced-math-a2", code: "08", courseName: "高等数学 A（二）", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一下 · 往年参考", sourceType: "past_exam_inferred", confidence: "high",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2021–2025 学年第 2 学期 5 份数院正式卷与 1 份软件学院 23 级回忆版；本课通常在大一下开设）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "18b2f9f1-b9dc-5c77-b62a-f34c354f408b", Title: "高等数学A（二）_真题_2021-2022高数A（二）A卷", Term: "2021-2022-2", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "1a221cd6-169d-56e6-a340-968fdb70b57d", Title: "高等数学A（二）_真题_2021-2022高数A（二）A卷_人工智能", Term: "2021-2022-2（人工智能）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "1cdb5bec-68da-5285-972b-55397097b01c", Title: "高等数学A（二）_真题_2022-2023高数A（二）A卷", Term: "2022-2023-2", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "526f8021-fd83-5be0-989c-9696659c3e02", Title: "高等数学A（二）_真题_2023-2024高数A（二）A卷", Term: "2023-2024-2", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "e5c58b94-b0e7-5486-b291-7972d5e28061", Title: "高等数学A（二）_真题_2024-2025高数A（二）A卷", Term: "2024-2025-2", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "95fd4b2a-f2ba-5326-ab46-58009e266c29", Title: "高等数学A（二）_真题_软件学院23级真题回忆版", Term: "2023级（软件学院回忆版）", PaperType: "recall_pdf", ScoreSummary: "选择10、填空10、计算24、解答32、应用24"},
		},
		summary:   "大一下理工科多元微积分、级数与微分方程课程；数院 5 份正式卷结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11），压轴集中在高斯公式曲面积分与曲线积分路径无关；软件学院曾采用大题占 80 分的自命题结构。",
		scoreNote: "主表采用数院公共卷结构（5/5 卷一致为 30+15+44+11）；软件学院 23 级回忆版为选择 10 + 填空 10 + 计算 24 + 解答 32 + 应用 24。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "10 题 × 3 分（数院公共卷）", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "5 题 × 3 分（数院公共卷）", Points: 15, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 11 分（数院公共卷）", Points: 44, Inferred: true},
			{Type: "证明题", Detail: "1 题 × 11 分（数院公共卷）", Points: 11, Inferred: true},
		},
		keyChapters: []string{
			"空间解析几何与向量代数（直线平面关系、切平面与法线）",
			"多元函数微分法（抽象复合函数二阶偏导、隐函数求导、极值）",
			"重积分（二重积分交换次序/极坐标、三重积分球面/柱面坐标）",
			"曲线积分与曲面积分（格林公式、路径无关、高斯公式）",
			"无穷级数（正项/交错级数、幂级数收敛域与和函数/展开、傅里叶级数）",
			"常微分方程（一阶线性、二阶常系数非齐次线性微分方程）",
		},
		highFreqPoints: []string{
			"第二类曲面积分与高斯公式计算通量（5/5 数院卷大题必考，软院回忆版亦有考）",
			"幂级数收敛域、和函数或展开成幂级数（5/5 数院卷大题必考）",
			"二阶常系数非齐次线性微分方程通解（4/5 数院卷大题必考）",
			"第二类曲线积分与路径无关的证明及计算（3/5 数院卷压轴证明题，软院回忆版亦有考）",
			"多元抽象复合函数二阶偏导数或二元函数极值（4/5 数院卷大题必考）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"数院公共卷 55 分大题高度锁定：复合偏导/极值 + 幂级数 + 二阶常系数微分方程 + 高斯公式曲面积分 + 路径无关曲线积分。",
			"软件学院同学注意：23 级软院回忆版大题达 80 分，侧重空间曲线切线法平面、梯度方向导数、重积分与条件极值，务必核对本班是否考级数。",
		},
		discrepancyNotes: []string{
			"本课程通常在大一下开设，冬季学期供重修、补考及提前预习参考。",
			"人工智能分卷（2021–2022）与同期通用卷题型分值完全一致；软件学院 23 级回忆版结构差异极大，请勿混用分值预期。",
		},
		keywords:             []string{"高数A二", "高等数学A二", "大一下", "多元微积分", "高斯公式", "曲面积分", "幂级数", "微分方程", "路径无关", "往年推断"},
		linkedLibrarySubject: "高等数学A（二）", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "advanced-math-b2", code: "09", courseName: "高等数学 B（二）", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一下 · 往年参考", sourceType: "past_exam_inferred", confidence: "high",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2021–2025 学年第 2 学期连续 4 年高数 B(二) A 卷；本课通常在大一下开设）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "97a0044d-6971-54c2-92da-5d71bb78d881", Title: "高等数学A（二）_真题_2021-2022高数B（二）A卷", Term: "2021-2022-2（卷头高数B二）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "65a1a77d-186b-521b-8b3c-431370417865", Title: "高等数学A（二）_真题_2022-2023高数B（二）A卷", Term: "2022-2023-2（卷头高数B二）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "ac826b73-64eb-57bb-8305-1e65acaa3afe", Title: "高等数学A（二）_真题_2023-2024高数B（二）A卷", Term: "2023-2024-2（卷头高数B二）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "d217f759-694c-5d6a-a27e-ec149a583e47", Title: "高等数学A（二）_真题_2024-2025高数B（二）A卷", Term: "2024-2025-2（卷头高数B二）", PaperType: "official_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
		},
		summary:   "大一下微积分下册（高数 B 方向），连续 4 年结构 100% 稳定（选择 30 + 填空 15 + 计算 44 + 证明 11）；与高数 A（二）的核心差异在于考查定积分旋转体体积，且连续 4 年未出现三重积分与曲线曲面积分。",
		scoreNote: "依据 2021–2025 连续 4 学年高数 B（二）A 卷推断（4/4 卷一致）；闭卷 120 分钟，总分 100 分。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "10 题 × 3 分", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "5 题 × 3 分", Points: 15, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 11 分", Points: 44, Inferred: true},
			{Type: "证明题", Detail: "1 题 × 11 分", Points: 11, Inferred: true},
		},
		keyChapters: []string{
			"定积分及其应用（变上限积分求导、反常积分、平面面积与旋转体体积）",
			"多元函数微分学（偏导、全微分、复合/隐函数求导、二元函数极值）",
			"二重积分（交换积分次序、直角/极坐标圆环域计算）",
			"无穷级数（正项/交错级数绝对与条件收敛、幂级数收敛区间）",
			"常微分方程（一阶线性、二阶/三阶常系数线性微分方程）",
		},
		highFreqPoints: []string{
			"二元函数无条件极值求解（4/4 卷计算大题必考）",
			"二阶常系数非齐次线性微分方程通解（4/4 卷计算大题必考）",
			"定积分求旋转体体积（绕 x 轴或 y 轴，3/4 卷计算第 1 题必考）",
			"极坐标二重积分计算（圆环域/扇形域，3/4 卷计算大题必考，4/4 卷均考二重积分）",
			"交错级数绝对/条件收敛判断与幂级数收敛区间反推（4/4 卷选择题高频）",
		},
		excludedTopics: []string{
			"（往年推断·待核实）连续 4 年高数 B（二）A 卷均未出现三重积分、曲线积分、曲面积分与傅里叶级数，具体以本学期教学大纲为准。",
		},
		studyTips: []string{
			"高数 B（二）切勿照搬高数 A（二）提纲：重点稳拿「旋转体体积 + 二元极值 + 极坐标二重积分 + 二阶常系数微分方程」44 分计算题。",
			"资料库中该 4 份真题标题带有高数 A（二）前缀，但卷头实为高数 B（二），下载时按卷头核对即可。",
		},
		discrepancyNotes: []string{
			"本课程通常在大一下开设，冬季学期供重修、补考与预习参考。",
			"2022–2025 三份原卷已逐页目检确认全部题干与分值。",
		},
		keywords:             []string{"高数B二", "高等数学B二", "大一下", "旋转体体积", "二元极值", "二重积分", "微分方程", "幂级数", "往年推断"},
		linkedLibrarySubject: "高等数学B（二）", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "linear-algebra", code: "10", courseName: "线性代数（A/B）", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "general", gradeLabel: "跨年级公共课", recommendedSemester: "大一下 / 大二上（跨年级）", sourceType: "past_exam_inferred", confidence: "high",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据资料库 11 套河大期末重建稿，主表锚定 2023–2025 新版纸质 A 卷）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "dac7c64a-27c2-5ddd-a738-140192735e6b", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第01套", Term: "2024-2025-1 A卷（新版）", PaperType: "reconstructed_pdf", ScoreSummary: "单选30、填空15、计算44、证明11"},
			{MaterialID: "c4482ebe-56a5-5221-bfd2-29471ecca21f", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第02套", Term: "2023-2024-2 A卷（新版）", PaperType: "reconstructed_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "bdf47f47-48bf-5c4f-b071-d6565fba8e8a", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第03套", Term: "早期第2学期 B·A卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择15、填空15、计算60、证明10"},
			{MaterialID: "e861ae16-a455-5a55-9b88-db798a452a3e", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第04套", Term: "早期第2学期 B·A卷", PaperType: "reconstructed_pdf", ScoreSummary: "填空15、选择15、计算60、证明10"},
			{MaterialID: "4fe3669b-2444-5a40-b512-155477c23fd6", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第05套", Term: "早期第1学期 A·A卷", PaperType: "reconstructed_pdf", ScoreSummary: "填空15、选择15、计算60、证明10"},
			{MaterialID: "5d7685f2-9c56-5bc3-bf4b-e7b13e1a28cb", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第06套", Term: "早期第2学期 B卷", PaperType: "reconstructed_pdf", ScoreSummary: "填空15、选择15、计算60、证明10"},
			{MaterialID: "aac31441-dd0a-5cd7-a63b-6e111adb56a4", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第07套", Term: "软件学院第1学期 A卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择20、填空16、计算49、讨论15"},
			{MaterialID: "074a5827-0cb9-5436-b441-5e4d0d786b03", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第08套", Term: "智慧树机考 B·A卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择40、解答60"},
			{MaterialID: "b811e427-00e1-5d28-9c17-91c927e1cad5", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第09套", Term: "智慧树机考 B卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择40、解答60"},
			{MaterialID: "92bfc627-e565-5d92-a6c7-fde1b14a7a66", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第10套", Term: "智慧树机考 A卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择40、解答60"},
			{MaterialID: "9828e7c9-270e-5461-844f-b3e73ee94b99", Title: "线性代数_往年真题_河大期末试卷重建稿及参考答案_第11套", Term: "早期第1学期 A卷", PaperType: "reconstructed_pdf", ScoreSummary: "填空15、选择15、计算50、证明20"},
		},
		summary:   "公共数学核心课，闭卷 120 分钟、满分 100 分；近两年（2023–2025）数院新版纸质卷已统一为「选择 30 + 填空 15 + 计算 44 + 证明 11」，同时保留早期纸质卷、智慧树机考卷与软件学院卷 3 类历史结构差异。",
		scoreNote: "主表采用 2023–2025 新版纸质 A 卷结构（第 01、02 套均为 30+15+44+11）；其余历史版本详见下方差异提醒。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "单项选择题", Detail: "10 题 × 3 分（2023–2025 新版纸质卷）", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "5 空 × 3 分（2023–2025 新版纸质卷）", Points: 15, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 11 分（2023–2025 新版纸质卷）", Points: 44, Inferred: true},
			{Type: "证明题", Detail: "1 题 × 11 分（2023–2025 新版纸质卷）", Points: 11, Inferred: true},
		},
		keyChapters: []string{
			"第 1 章 行列式（四阶/n 阶行列式、代数余子式）",
			"第 2 章 矩阵运算（逆矩阵、伴随矩阵、矩阵方程、初等变换与秩）",
			"第 3–4 章 向量组线性相关性与线性方程组（最大无关组、含参方程组解的讨论与通解）",
			"第 5 章 相似矩阵与二次型（特征值特征向量、相似对角化、正交变换化标准形、正定性）",
		},
		highFreqPoints: []string{
			"行列式计算（4 阶或 n 阶规律行列式，11/11 套必考）",
			"含参数线性方程组解的判定（无解/唯一解/无穷多解）及通解（10/11 套大题必考）",
			"特征值与特征向量、相似对角化或正交变换化二次型为标准形（10/11 套大题必考）",
			"向量组最大线性无关组、秩与线性表示（9/11 套大题出现）",
			"两大高频证明母题：非齐次解与齐次基础解系线性无关（4/11 套复现）、向量组线性无关传递性（3/11 套复现）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"优先按 2023–2025 新版纸质卷（第 01、02 套）的 30+15+44+11 题量限时演练。",
			"证明题重点吃透「非齐次特解 + 齐次基础解系线性无关」与「线性无关向量组线性组合判别」两类高频母题。",
		},
		discrepancyNotes: []string{
			"11 套历史真题存在 4 套卷面结构：① 2023–2025 新版纸质卷（30+15+44+11）；② 早期纸质卷（15+15+60+10 或 15+15+50+20）；③ 软件学院卷（20+16+49+15）；④ 智慧树机考卷（选择 40 + 解答 60）。",
			"不同学院开课年级不同（大一下或大二上均有开设），归入跨年级公共课供对应班级检索。",
		},
		keywords:             []string{"线性代数", "线代", "行列式", "矩阵", "线性方程组", "特征值", "二次型", "最大无关组", "往年推断"},
		linkedLibrarySubject: "线性代数", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "probability-statistics-software", code: "11", courseName: "概率论与数理统计（软件学院）", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "inferred",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上", sourceType: "past_exam_inferred", confidence: "medium",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2 份软件学院独立命题期末重建稿；与数学学院公共课命题结构不同）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "a9252d96-833b-5ccc-8e20-08494a7a3d72", Title: "概率论与数理统计_真题_软件学院期末试卷（一）", Term: "软件学院往年卷（一）", PaperType: "reconstructed_pdf", ScoreSummary: "选择10、填空10、计算40、应用40（附分布表）"},
			{MaterialID: "5929d026-cbf4-516e-bc52-7199d077cee0", Title: "概率论与数理统计_真题_软件学院第二学期期末A卷", Term: "软件学院第二学期A卷", PaperType: "reconstructed_pdf", ScoreSummary: "选择10、填空10、计算40、应用40（附分布表）"},
		},
		summary:   "软件学院独立命题概率论，客观题仅占 20 分（选择 10 + 填空 10），计算题（40 分）与应用题（40 分）合计 80 分，且两份原卷文末均附标准正态、t 与 χ² 分布表。",
		scoreNote: "依据 2 份软件学院期末重建稿推断（2/2 卷一致为 10+10+40+40），与数学学院公共课（30+15+44+11）显著不同。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "5 题 × 2 分", Points: 10, Inferred: true},
			{Type: "填空题", Detail: "5 空 × 2 分", Points: 10, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 10 分", Points: 40, Inferred: true},
			{Type: "应用题", Detail: "4 题 × 10 分", Points: 40, Inferred: true},
		},
		keyChapters: []string{
			"第 1 章 随机事件与全概率/贝叶斯公式",
			"第 2–3 章 一维/二维随机变量密度、边缘密度、独立性与分布变换",
			"第 4 章 期望、方差、协方差与相关系数",
			"第 5 章 泊松定理与中心极限定理近似计算",
			"第 6–7 章 抽样分布、矩估计、最大似然估计与正态均值置信区间（查附表）",
		},
		highFreqPoints: []string{
			"二维联合密度求常数、区域概率、边缘密度、独立性与协方差/相关系数（2/2 卷计算必考）",
			"矩估计值与最大似然估计值求解（2/2 卷计算必考）",
			"全概率/贝叶斯或独立重复试验应用题（2/2 卷应用第 1 题必考）",
			"中心极限定理、泊松近似与正态总体均值区间概率/置信区间查表计算（2/2 卷大题必考 2–3 题）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"软院卷大题高达 80 分（计算 4 题 + 应用 4 题），复习时务必完整手写推演过程并熟练查正态分布表 Φ(x)。",
			"两份往年软院原卷末尾均附完整分位数表，请结合本班第七章截止小节核对置信区间考点。",
		},
		discrepancyNotes: []string{
			"两份软件学院原卷卷头学年均未拍入或被涂白，仅反映软件学院历史独立命题风格，最终题型与截止章节以任课教师通知为准。",
		},
		keywords:             []string{"概率论", "软件学院", "大二上", "应用题", "中心极限定理", "矩估计", "最大似然", "正态分布表", "往年推断"},
		linkedLibrarySubject: "概率论", linkedPracticeBank: "概率论与数理统计",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "advanced-math-c", code: "12", courseName: "高等数学 C", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一上", sourceType: "past_exam_inferred", confidence: "medium",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据 2022–2023 与 2024–2025 学年第 1 学期 2 份正式扫描 A 卷目检）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "dccfa542-8e87-5aef-8428-287cb8c836de", Title: "高等数学C_真题_2022-2023学年第1学期期末A卷", Term: "2022-2023-1", PaperType: "scanned_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
			{MaterialID: "7c5b9dd1-d340-5386-ac93-8d4db97138eb", Title: "高等数学C_真题_2024-2025学年第1学期期末A卷", Term: "2024-2025-1", PaperType: "scanned_pdf", ScoreSummary: "选择30、填空15、计算44、证明11"},
		},
		summary:   "大一上少学时单学期全覆盖微积分课程，闭卷 120 分钟、满分 100 分；2 份 A 卷结构 100% 一致（30+15+44+11），单卷同时覆盖一元微积分、二元偏导/极值/二重积分、一阶微分方程与级数敛散性。",
		scoreNote: "依据 2022–2023-1 与 2024–2025-1 两份扫描原卷逐页目检推断（2/2 卷一致）。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "10 题 × 3 分", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "5 题 × 3 分", Points: 15, Inferred: true},
			{Type: "计算题", Detail: "4 题 × 11 分", Points: 44, Inferred: true},
			{Type: "证明题", Detail: "1 题 × 11 分", Points: 11, Inferred: true},
		},
		keyChapters: []string{
			"一元函数极限、连续、间断点与无穷小比较",
			"一元导数、隐函数求导与不定/定积分（含平面面积）",
			"二元函数偏导数、全微分、极值与二重积分",
			"一阶微分方程（可分离变量、一阶线性）",
			"常数项级数敛散性（正项与交错级数绝对/条件收敛）",
		},
		highFreqPoints: []string{
			"未定式极限计算（2/2 卷计算第 1 题必考）",
			"二元函数偏导数/极值与二重积分（2/2 卷计算大题各占 1–2 题）",
			"隐函数求导与微分（两卷填空均考 e^y - xy = 0 隐函数求导/微分）",
			"交错级数绝对/条件收敛判定（2/2 卷填空第 5 题固定位置必考）",
			"一阶微分方程通解/特解与平面区域面积（2/2 卷均有覆盖）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"高数 C 单学期覆盖面广但计算深度浅于高数 A，重在把极限、基础积分、隐函数求导、二元极值/二重积分、一阶微分方程与交错级数六类常规题全部练熟。",
		},
		discrepancyNotes: []string{
			"当前资料库收录 2 份高数 C 扫描原卷（均已完成逐页目检），2024–2025 卷已出现带 * 两性一度题标注。",
		},
		keywords:             []string{"高数C", "高等数学C", "大一上", "二重积分", "隐函数", "交错级数", "一阶微分方程", "往年推断"},
		linkedLibrarySubject: "高等数学C", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "web-programming-basics", code: "13", courseName: "Web 编程基础", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一下 · 待核实", sourceType: "past_exam_inferred", confidence: "medium",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据软件学院 2022–2023 学年第 2 学期 A/B 卷两份正式卷）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "530fa3b3-ce54-5d02-a6ca-ad5c951e4154", Title: "Web编程基础_真题_Web-22真题", Term: "2022-2023-2 A卷", PaperType: "official_pdf", ScoreSummary: "单选20、填空10、判断10、阅读理解20、简述20、综合应用20"},
			{MaterialID: "d263d919-71f6-5d33-990c-2c8efd822d5f", Title: "Web编程基础_真题_Web-22B卷", Term: "2022-2023-2 B卷", PaperType: "official_pdf", ScoreSummary: "单选20、填空10、判断10、阅读理解20、简述20、综合应用20"},
		},
		summary:   "软件学院前端基础课（HTML5 + CSS3 + JavaScript/DOM），闭卷 120 分钟、满分 100 分；A/B 两卷结构 100% 一致：客观题 40 分，主观题 60 分（阅读理解 20 + 简述 20 + 综合应用 20）。",
		scoreNote: "依据软件学院 2022–2023 学年第 2 学期 A/B 卷推断（2/2 卷一致）；缺少近两学年新卷。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "单选题", Detail: "10 题 × 2 分", Points: 20, Inferred: true},
			{Type: "填空题", Detail: "5 题 × 2 分", Points: 10, Inferred: true},
			{Type: "判断题", Detail: "10 题 × 1 分", Points: 10, Inferred: true},
			{Type: "阅读理解题", Detail: "4 题 × 5 分", Points: 20, Inferred: true},
			{Type: "简述题", Detail: "4 题 × 5 分", Points: 20, Inferred: true},
			{Type: "综合应用题", Detail: "4 小问 × 5 分", Points: 20, Inferred: true},
		},
		keyChapters: []string{
			"HTML 基础标签（表格、超链接、图片、表单）与 Web 标准三要素",
			"CSS3 选择器、盒模型、浮动与清除浮动、定位与 z-index、元素居中",
			"JavaScript 基础语法（作用域、运算符、Date/Math、数组、事件）",
			"DOM 操作与交互（childNodes 与 children、e.target 与 this、定时器）",
		},
		highFreqPoints: []string{
			"综合应用大题固定拆为 HTML + CSS + JS 交互 1 + JS 交互 2 四小问（A 卷交通信号灯、B 卷轮播图，2/2 卷一致）",
			"阅读理解高频：手绘 HTML 页面效果、CSS 优先级判断颜色字号、e.target 与 this 行为差异（2/2 卷）",
			"简述题高频：盒模型组成、相对与绝对路径、结构与表现分离、鼠标/键盘事件（2/2 卷）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"综合应用题不考前端框架，重在用原生 HTML/CSS/JS 描述定时器切换与 DOM 节点增删逻辑，考前手写 2–3 个小组件即可。",
		},
		discrepancyNotes: []string{
			"样本仅覆盖 2022–2023 第 2 学期同一学年的 A/B 卷，缺少近两学年试卷；具体开课年级（大一下或大二下）待核实确认。",
		},
		keywords:             []string{"Web编程基础", "HTML", "CSS", "JavaScript", "DOM", "软件学院", "往年推断"},
		linkedLibrarySubject: "Web编程基础", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "oop-java", code: "14", courseName: "面向对象程序设计（Java）", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "inferred",
		grade: "sophomore", gradeLabel: "大二", recommendedSemester: "大二上 · 待核实", sourceType: "past_exam_inferred", confidence: "low",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份可信的软件学院 2024–2025-1 扫描原卷目检推断，置信度为低）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "e94c4c00-d661-57ec-8036-edc4ab6ebe2c", Title: "Java程序设计_真题_Java-24真题", Term: "2024-2025-1 软件学院《面向对象程序设计》A卷", PaperType: "scanned_pdf", ScoreSummary: "选择30、填空20、问答15、程序分析15、程序设计20"},
		},
		summary:   "软件学院 Java 面向对象课程（单卷低置信参考），2024–2025 第一学期 A 卷为闭卷 120 分钟、满分 100 分：选择 30 + 填空 20 + 问答 15 + 程序分析 15 + 程序设计 20。",
		scoreNote: "仅依据 1 份 2024–2025-1 软件学院扫描原卷目检推断（样本量仅 1 份，置信度为低）。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "15 题 × 2 分", Points: 30, Inferred: true},
			{Type: "填空题", Detail: "10 空 × 2 分（概念 6 空 + 代码补全 4 空）", Points: 20, Inferred: true},
			{Type: "问答题", Detail: "3 题 × 5 分", Points: 15, Inferred: true},
			{Type: "程序分析题", Detail: "3 题（5 / 4 / 6 分：改错、输出分析、UML 类图补全）", Points: 15, Inferred: true},
			{Type: "程序设计题", Detail: "1 大题 5 小问 × 4 分（类封装 + 集合 + 文件写入）", Points: 20, Inferred: true},
		},
		keyChapters: []string{
			"Java 基础语法、String（== 与 equals）、异常处理（try/catch/finally/throws）",
			"面向对象三大特性（封装、继承、多态、向上转型、方法重写、抽象类与接口）",
			"集合框架（ArrayList/HashSet/LinkedHashSet/Comparable）与多线程基础",
			"UML 类图阅读与文本文件 I/O 写入",
		},
		highFreqPoints: []string{
			"抽象类与接口区别、方法重写规则、向上转型与多态作用（2024–2025 问答题原题）",
			"Comparable 泛型接口改错与 static 成员计数输出分析（程序分析题）",
			"依据 UML 类图补全接口实现与构造器 super 调用（程序分析第 3 题）",
			"手写完整面向对象小系统：实体类封装 + Manager 集合均分与展示 + 文件写入（20 分压轴大题）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"考前务必手写演练「实体类封装 + ArrayList 集合管理 + 文本文件写入」完整流程，该大题占 20 分。",
		},
		discrepancyNotes: []string{
			"当前仅采信 1 份真实校内扫描原卷（2024–2025-1），资料库同科目其余 3 份文本模拟卷特征存疑未予采信；开课年级（大一下或大二上）待核实。",
		},
		keywords:             []string{"Java", "面向对象程序设计", "软件学院", "多态", "接口", "集合", "文件IO", "往年推断"},
		linkedLibrarySubject: "Java程序设计", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "college-physics", code: "15", courseName: "大学物理（电磁学方向）", term: "2026-winter", termLabel: "2026 冬",
		college: "公共基础课", collegeID: "public-general", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一下 / 大二上 · 待核实", sourceType: "past_exam_inferred", confidence: "low",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（依据去重后 2 份学生回忆版，仅覆盖电磁学模块，非完整原卷，置信度为低）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "fe607593-2972-59ed-b868-fac769e15223", Title: "大学物理_真题_23真题", Term: "2023级软件学院回忆版（文字版）", PaperType: "recall_pdf", ScoreSummary: "填空20、选择30、简答20、计算30（平时30%+末考70%）"},
			{MaterialID: "a2983634-c959-5a02-a082-9913ddfc42f0", Title: "大学物理_真题_2025届真题回忆整理版", Term: "2025届回忆整理版", PaperType: "recall_pdf", ScoreSummary: "填空10空、选择10题、简述≥2题、计算4题（分值未明确）"},
		},
		summary:   "大学物理电磁学方向（回忆版低置信参考）：2 份有效去重回忆版均聚焦静电场、稳恒磁场与电磁感应；23 级软件学院回忆版结构为填空 20 + 选择 30 + 简答 20 + 计算 30（平时 30%+末考 70%）。",
		scoreNote: "分值依据 23 级软件学院回忆版暂列（2025 届回忆版未明确单题分值）；仅覆盖电磁学，不适用于力学/热学/光学学期。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "填空题", Detail: "10 题 × 2 分（23 级回忆版）", Points: 20, Approximate: true, Inferred: true},
			{Type: "选择题", Detail: "10 题 × 3 分（23 级回忆版）", Points: 30, Approximate: true, Inferred: true},
			{Type: "简答题", Detail: "4 题 × 5 分（23 级回忆版）", Points: 20, Approximate: true, Inferred: true},
			{Type: "计算题", Detail: "3 题 × 10 分（23 级回忆版）", Points: 30, Approximate: true, Inferred: true},
		},
		keyChapters: []string{
			"静电场与高斯定理（点电荷/带电球体/球壳场强与电势分布、电介质极化）",
			"稳恒磁场与安培环路定理（载流导线/圆柱/长直螺线管磁场、磁力矩与洛伦兹力）",
			"电磁感应与麦克斯韦方程组基础（楞次定律、动生/感生电动势、自感系数 L、位移电流）",
		},
		highFreqPoints: []string{
			"高斯定理求球对称带电体（球体/同心导体球壳）各区域场强与电势分布（2/2 回忆版计算必考）",
			"安培环路定理求长直螺线管/无限长载流圆柱内外磁场分布（2/2 回忆版计算必考）",
			"电磁感应计算：导体棒动生电动势或螺线管自感系数 L（2/2 回忆版计算必考）",
			"概念简答：静电屏蔽（避雷针/雷雨天车内安全）、静电场与感生电场对比、位移电流与传导电流异同（2/2 回忆版）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"两份回忆版均仅覆盖电磁学模块；如本班修读大学物理（一）力学/热学/波动光学，请勿直接套用本页范围。",
		},
		discrepancyNotes: []string{
			"仅覆盖电磁学模块，缺少力学、热学、光学卷面样本；资料库中另一份 23 级扫描版与文字版内容完全相同已去重。",
			"两份均属学生回忆版（含未回忆题目），置信度为低，具体以本班课程大纲为准。",
		},
		keywords:             []string{"大学物理", "电磁学", "高斯定理", "安培环路定理", "电磁感应", "位移电流", "往年推断"},
		linkedLibrarySubject: "大学物理", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "discrete-mathematics", code: "16", courseName: "离散数学", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一下 / 大二上 · 待核实", sourceType: "past_exam_inferred", confidence: "low",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份软件学院 23 级回忆版，置信度为低）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "5b9591b2-1b3b-5ef9-9081-cd27569742a9", Title: "离散数学_真题_软件学院23级离散数学", Term: "2023级软件学院回忆版", PaperType: "recall_pdf", ScoreSummary: "选择30、判断10、计算证明30、综合应用30（平时30%+末考70%）"},
		},
		summary:   "软件学院离散数学（单卷回忆版低置信参考），23 级回忆版结构为选择 30 + 判断 10 + 计算证明 30 + 综合应用 30（平时 30%+末考 70%），覆盖数理逻辑、集合偏序、图论与树。",
		scoreNote: "仅依据软件学院 23 级回忆版（1 份样本）推断，置信度为低。",
		questionTypes: []ExamScopeQuestionType{
			{Type: "选择题", Detail: "15 题 × 2 分", Points: 30, Inferred: true},
			{Type: "判断题", Detail: "10 题 × 1 分", Points: 10, Inferred: true},
			{Type: "计算证明题", Detail: "5 题 × 6 分", Points: 30, Inferred: true},
			{Type: "综合应用题", Detail: "3 题 × 10 分", Points: 30, Inferred: true},
		},
		keyChapters: []string{
			"数理逻辑（命题与公式类型、主析取范式、自然推理应用）",
			"集合、二元关系与函数（划分、闭包、偏序集与哈斯图、单满双射）",
			"图论基础（连通性、哈密顿圈充分条件证明、最短路径、对偶图）",
			"树与二叉树（树叶计数、逆波兰表达式、最优 2 元前缀码）",
		},
		highFreqPoints: []string{
			"命题公式类型判定与逻辑推理综合应用题（23 级计算第 1 题 + 应用第 1 题）",
			"偏序集画哈斯图并求最大/最小/极大/极小元与上下确界（23 级计算第 5 题）",
			"图论与树核心大题：哈密顿圈证明、单源最短路径标号、最优 2 元前缀码构造（23 级计算第 2–4 题）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"大题（60 分）高度侧重画图与构造推演：哈斯图、最短路径过程、哈夫曼编码树与逻辑推理证明，考前务必亲手完整演练。",
		},
		discrepancyNotes: []string{
			"仅有 1 份回忆版样本，且综合应用第 2、3 题未完整回忆题干；具体开课年级（大一下或大二上）待核实。",
		},
		keywords:             []string{"离散数学", "哈斯图", "偏序集", "命题逻辑", "哈夫曼", "最短路径", "软件学院", "往年推断"},
		linkedLibrarySubject: "离散数学", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
	{
		slug: "cpp-programming-basics", code: "17", courseName: "程序设计基础（C/C++）", term: "2026-winter", termLabel: "2026 冬",
		college: "软件学院", collegeID: "software-college", status: "inferred",
		grade: "freshman", gradeLabel: "大一", recommendedSemester: "大一上", sourceType: "past_exam_inferred", confidence: "low",
		inferenceDisclaimer: "根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准（仅依据 1 份软件学院 23 级扫描回忆版，原件未标注单题与总分分值，置信度为低）。",
		evidencePapers: []ExamScopeEvidencePaper{
			{MaterialID: "84d387fe-2df6-5ff0-b653-bdee6519c849", Title: "C++程序设计_真题_软件学院23级回忆版", Term: "2023级软件学院《程序设计基础》回忆版", PaperType: "recall_pdf", ScoreSummary: "含选择(6题)、填空(4题)、运行结果(4题)、程序补全(4题)、手写代码(3题)，未标注分值"},
		},
		summary:       "软件学院大一上编程入门课（卷名《程序设计基础》，采用 C/C++ 混合语法），23 级回忆版包含选择、填空、运行结果、程序补全与手写代码 5 大题型，原件未标注单题分值。",
		scoreNote:     "23 级回忆版原件未标注单题分值与总分比例，暂不虚构分值表；具体题量分值以任课教师通知为准。",
		questionTypes: []ExamScopeQuestionType{},
		keyChapters: []string{
			"基本语法、表达式与存储类别（赋值、短路求值、三目运算、static/extern）",
			"控制结构与循环嵌套（while/do-while、break/continue、图形打印）",
			"数组与字符串（二维字符数组、字符串结束标志、原地删字符、选择排序）",
			"函数递归、结构体、指针与动态单链表（malloc 创建与尾插）及文件打开函数",
		},
		highFreqPoints: []string{
			"程序运行结果题：do-while 数值处理、while 自增条件、二维字符数组下标与结构体数组输出（23 级 4 题）",
			"程序补全题：嵌套循环打印菱形、static 静态变量求阶乘、选择排序、malloc 单链表尾插节点（23 级 4 题）",
			"手写代码题：二维数组打印杨辉三角、打印 1~n 质数（每行 5 个）、原地删除字符串指定字符（23 级 3 题）",
		},
		excludedTopics: []string{},
		studyTips: []string{
			"重点练习手写循环图形、二维数组、字符串原地处理、选择排序与基础单链表创建/尾插代码。",
			"特别注意 static 静态变量在多次函数调用中的状态保留效果以及短路求值规则。",
		},
		discrepancyNotes: []string{
			"原件为 6 页扫描回忆版且未标注各题分值，置信度为低；不同教学班是否考查类与对象请以任课教师说明为准。",
		},
		keywords:             []string{"C++", "C语言", "程序设计基础", "大一上", "软件学院", "手写代码", "单链表", "杨辉三角", "往年推断"},
		linkedLibrarySubject: "C++程序设计", linkedPracticeBank: "",
		updatedAt: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
	},
}

// SeedExamScopes idempotently inserts the initial exam scope courses.
// Existing records are never overwritten.
func SeedExamScopes(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return nil
	}
	for _, s := range examScopeSeedData {
		qTypes, _ := json.Marshal(s.questionTypes)
		keyCh, _ := json.Marshal(s.keyChapters)
		highFreq, _ := json.Marshal(s.highFreqPoints)
		excluded, _ := json.Marshal(s.excludedTopics)
		tips, _ := json.Marshal(s.studyTips)
		notes, _ := json.Marshal(s.discrepancyNotes)
		kws, _ := json.Marshal(s.keywords)
		evPapers := s.evidencePapers
		if evPapers == nil {
			evPapers = []ExamScopeEvidencePaper{}
		}
		evJSON, _ := json.Marshal(evPapers)
		grade := s.grade
		if grade == "" {
			grade = "general"
		}
		gradeLabel := s.gradeLabel
		if gradeLabel == "" {
			gradeLabel = "跨年级公共课"
		}
		sourceType := s.sourceType
		if sourceType == "" {
			sourceType = "community_verified"
		}
		_, err := pool.Exec(ctx, `
			INSERT INTO library_exam_scopes (
				slug, code, course_name, term, term_label, college, college_id, status,
				grade, grade_label, recommended_semester, source_type, confidence,
				inference_disclaimer, evidence_papers,
				summary, score_note, question_types, key_chapters, high_freq_points,
				excluded_topics, study_tips, discrepancy_notes, keywords,
				linked_library_subject, linked_practice_bank, updated_at, created_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$27)
			ON CONFLICT (slug) DO NOTHING
		`, s.slug, s.code, s.courseName, s.term, s.termLabel, s.college, s.collegeID, s.status,
			grade, gradeLabel, s.recommendedSemester, sourceType, s.confidence,
			s.inferenceDisclaimer, evJSON,
			s.summary, s.scoreNote, qTypes, keyCh, highFreq, excluded, tips, notes, kws,
			s.linkedLibrarySubject, s.linkedPracticeBank, s.updatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

// detectExamScopePII returns Chinese labels for any detected personal/contact info.
func detectExamScopePII(text string) []string {
	var hits []string
	if examScopePhonePattern.MatchString(text) {
		hits = append(hits, "手机号")
	}
	if examScopeEmailPattern.MatchString(text) {
		hits = append(hits, "邮箱")
	}
	if examScopeQQPattern.MatchString(text) {
		hits = append(hits, "QQ号或群号")
	}
	if examScopeWeChatIDPattern.MatchString(text) {
		hits = append(hits, "微信号")
	}
	if examScopeIDCardPattern.MatchString(text) {
		hits = append(hits, "身份证号")
	}
	if examScopeStudentIDPattern.MatchString(text) {
		hits = append(hits, "10位学号")
	}
	return hits
}

func appendUniqueStrings(dst []string, items ...string) []string {
	seen := make(map[string]bool, len(dst))
	out := make([]string, 0, len(dst)+len(items))
	for _, s := range dst {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, s := range items {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func cleanExamScopeSlice(raw []string, field string) ([]string, error) {
	if len(raw) > examScopeMaxArrayItems {
		return nil, fmt.Errorf("%s条目不能超过 %d 条。", field, examScopeMaxArrayItems)
	}
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if utf8.RuneCountInString(trimmed) > examScopeMaxItemRunes {
			return nil, fmt.Errorf("%s单条内容请控制在 %d 字以内。", field, examScopeMaxItemRunes)
		}
		if hits := detectExamScopePII(trimmed); len(hits) > 0 {
			return nil, fmt.Errorf("pii:%s包含疑似%s，请移除个人隐私、联系方式或学号后重新提交。", field, strings.Join(hits, "、"))
		}
		if seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out, nil
}

func checkExamScopeTextField(value, field string, maxRunes int) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", nil
	}
	if utf8.RuneCountInString(trimmed) > maxRunes {
		return "", fmt.Errorf("%s请控制在 %d 字以内。", field, maxRunes)
	}
	if hits := detectExamScopePII(trimmed); len(hits) > 0 {
		return "", fmt.Errorf("pii:%s包含疑似%s，请移除个人隐私、联系方式或学号后重新提交。", field, strings.Join(hits, "、"))
	}
	return trimmed, nil
}

var examScopeSlugToPracticeKey = map[string]string{
	"data-structures":                 "data_structures",
	"digital-logic":                   "digital_logic",
	"computer-networks":               "computer_networks",
	"probability-statistics-a":        "probability_statistics_a",
	"probability-statistics-software": "probability_statistics_a",
	"marxism-principles":              "mayuan",
	"python-development":              "python_development",
}

func buildExamScopeLinks(slug, linkedLibrarySubject, linkedPracticeBank string) (libraryURL, practiceURL string) {
	if q := strings.TrimSpace(linkedLibrarySubject); q != "" {
		libraryURL = "/library?q=" + url.QueryEscape(q)
	}
	if key := examScopeSlugToPracticeKey[slug]; key != "" {
		practiceURL = "/practice?bank=" + url.QueryEscape(key)
	} else if bank := strings.TrimSpace(linkedPracticeBank); bank != "" {
		practiceURL = "/practice?bank=" + url.QueryEscape(bank)
	}
	return libraryURL, practiceURL
}

func scanExamScope(row pgx.Row) (ExamScope, error) {
	var (
		item ExamScope
		ev   []byte
		qt   []byte
		kc   []byte
		hf   []byte
		ex   []byte
		st   []byte
		dn   []byte
		kw   []byte
	)
	err := row.Scan(
		&item.Slug, &item.Code, &item.CourseName, &item.Term, &item.TermLabel,
		&item.College, &item.CollegeID,
		&item.Grade, &item.GradeLabel, &item.RecommendedSemester,
		&item.Status, &item.SourceType, &item.Confidence,
		&item.InferenceDisclaimer, &ev,
		&item.Summary, &item.ScoreNote,
		&qt, &kc, &hf, &ex, &st, &dn, &kw,
		&item.LinkedLibrarySubject, &item.LinkedPracticeBank, &item.UpdatedAt,
	)
	if err != nil {
		return ExamScope{}, err
	}
	_ = json.Unmarshal(ev, &item.EvidencePapers)
	_ = json.Unmarshal(qt, &item.QuestionTypes)
	_ = json.Unmarshal(kc, &item.KeyChapters)
	_ = json.Unmarshal(hf, &item.HighFreqPoints)
	_ = json.Unmarshal(ex, &item.ExcludedTopics)
	_ = json.Unmarshal(st, &item.StudyTips)
	_ = json.Unmarshal(dn, &item.DiscrepancyNotes)
	_ = json.Unmarshal(kw, &item.Keywords)
	if item.EvidencePapers == nil {
		item.EvidencePapers = []ExamScopeEvidencePaper{}
	}
	if item.QuestionTypes == nil {
		item.QuestionTypes = []ExamScopeQuestionType{}
	}
	if item.KeyChapters == nil {
		item.KeyChapters = []string{}
	}
	if item.HighFreqPoints == nil {
		item.HighFreqPoints = []string{}
	}
	if item.ExcludedTopics == nil {
		item.ExcludedTopics = []string{}
	}
	if item.StudyTips == nil {
		item.StudyTips = []string{}
	}
	if item.DiscrepancyNotes == nil {
		item.DiscrepancyNotes = []string{}
	}
	if item.Keywords == nil {
		item.Keywords = []string{}
	}
	item.UpdatedAt = item.UpdatedAt.UTC()
	item.LibraryURL, item.PracticeURL = buildExamScopeLinks(item.Slug, item.LinkedLibrarySubject, item.LinkedPracticeBank)
	item.URL = examScopeWallURL + "?course=" + item.Slug
	item.SubmitURL = examScopeWallURL + "?submit=" + item.Slug
	return item, nil
}

func scanExamScopeSubmission(row pgx.Row) (ExamScopeSubmissionRecord, error) {
	var (
		rec         ExamScopeSubmissionRecord
		payloadJSON []byte
	)
	err := row.Scan(
		&rec.SubmissionID, &rec.TargetSlug, &rec.CourseName, &rec.Term, &rec.College,
		&payloadJSON, &rec.ContributorLabel, &rec.SourceChannel, &rec.Status,
		&rec.ReviewNote, &rec.ReviewerUserID, &rec.ReviewedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return ExamScopeSubmissionRecord{}, err
	}
	_ = json.Unmarshal(payloadJSON, &rec.Payload)
	rec.CreatedAt = rec.CreatedAt.UTC()
	rec.UpdatedAt = rec.UpdatedAt.UTC()
	if rec.ReviewedAt != nil {
		u := rec.ReviewedAt.UTC()
		rec.ReviewedAt = &u
	}
	return rec, nil
}

func matchesExamScopeQuery(item ExamScope, query string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if trimmed == "" {
		return true
	}
	var b strings.Builder
	for _, s := range []string{
		item.Slug, item.CourseName, item.Term, item.TermLabel,
		item.College, item.CollegeID, item.Grade, item.GradeLabel,
		item.RecommendedSemester, item.SourceType, item.InferenceDisclaimer,
		item.Summary, item.ScoreNote,
		item.LinkedLibrarySubject, item.LinkedPracticeBank,
	} {
		b.WriteString(strings.ToLower(s))
		b.WriteByte(' ')
	}
	for _, slice := range [][]string{
		item.KeyChapters, item.HighFreqPoints, item.ExcludedTopics,
		item.StudyTips, item.DiscrepancyNotes, item.Keywords,
	} {
		for _, s := range slice {
			b.WriteString(strings.ToLower(s))
			b.WriteByte(' ')
		}
	}
	for _, qt := range item.QuestionTypes {
		b.WriteString(strings.ToLower(qt.Type))
		b.WriteByte(' ')
		b.WriteString(strings.ToLower(qt.Detail))
		b.WriteByte(' ')
		b.WriteString(strings.ToLower(qt.Note))
		b.WriteByte(' ')
	}
	haystack := b.String()
	for _, token := range strings.Fields(trimmed) {
		if !strings.Contains(haystack, token) {
			return false
		}
	}
	return true
}

func (h *service) listExamScopes(w http.ResponseWriter, r *http.Request) {
	termFilter := strings.TrimSpace(r.URL.Query().Get("term"))
	collegeFilter := strings.TrimSpace(r.URL.Query().Get("college"))
	gradeFilter := strings.TrimSpace(r.URL.Query().Get("grade"))
	sourceTypeFilter := strings.TrimSpace(r.URL.Query().Get("source_type"))
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	queryFilter := strings.TrimSpace(r.URL.Query().Get("q"))
	if statusFilter != "" && !examScopeAllowedStatuses[statusFilter] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "status 必须是 verified、needs_review、inferred 或 updating 之一。")
		return
	}
	if gradeFilter != "" && !examScopeAllowedGrades[strings.ToLower(gradeFilter)] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "grade 必须是 freshman、sophomore、junior、senior 或 general 之一。")
		return
	}
	if sourceTypeFilter != "" && !examScopeAllowedSourceTypes[strings.ToLower(sourceTypeFilter)] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "source_type 参数值无效。")
		return
	}
	limit := examScopeDefaultListLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > examScopeMaxListLimit {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("limit 必须在 1 到 %d 之间。", examScopeMaxListLimit))
			return
		}
		limit = parsed
	}

	rows, err := h.database.Query(r.Context(), `
		SELECT `+examScopeSelectColumns+`
		FROM library_exam_scopes
		ORDER BY CASE WHEN code = '' THEN '99' ELSE code END ASC, updated_at DESC, slug ASC
	`)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "期末范围暂时无法加载，请稍后重试。")
		return
	}
	defer rows.Close()

	var (
		matched  = make([]ExamScope, 0)
		summary  ExamScopeListSummary
		latestAt time.Time
	)
	for rows.Next() {
		item, scanErr := scanExamScope(rows)
		if scanErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "期末范围数据读取失败，请稍后重试。")
			return
		}
		if termFilter != "" && !strings.EqualFold(item.Term, termFilter) && !strings.EqualFold(item.TermLabel, termFilter) {
			continue
		}
		if collegeFilter != "" && !strings.EqualFold(item.College, collegeFilter) && !strings.EqualFold(item.CollegeID, collegeFilter) {
			continue
		}
		if gradeFilter != "" && !strings.EqualFold(item.Grade, gradeFilter) {
			continue
		}
		if sourceTypeFilter != "" && !strings.EqualFold(item.SourceType, sourceTypeFilter) {
			continue
		}
		if statusFilter != "" && item.Status != statusFilter {
			continue
		}
		if !matchesExamScopeQuery(item, queryFilter) {
			continue
		}
		summary.Total++
		switch item.Status {
		case "verified":
			summary.Verified++
		case "needs_review":
			summary.NeedsReview++
		case "inferred":
			summary.Inferred++
		default:
			summary.Updating++
		}
		if item.UpdatedAt.After(latestAt) {
			latestAt = item.UpdatedAt
		}
		matched = append(matched, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "期末范围读取中断，请稍后重试。")
		return
	}
	total := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}
	updatedAt := ""
	if !latestAt.IsZero() {
		updatedAt = latestAt.UTC().Format(time.RFC3339)
	}
	writeData(w, r, http.StatusOK, ExamScopeListResponse{
		Total:     total,
		UpdatedAt: updatedAt,
		WallURL:   examScopeWallURL,
		Summary:   summary,
		Items:     matched,
	})
}

func (h *service) getExamScope(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if !examScopeSlugPattern.MatchString(slug) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "课程标识格式无效。")
		return
	}
	row := h.database.QueryRow(r.Context(), `
		SELECT `+examScopeSelectColumns+`
		FROM library_exam_scopes
		WHERE slug = $1
	`, slug)
	item, err := scanExamScope(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "EXAM_SCOPE_NOT_FOUND", "未找到该课程的期末范围记录。")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "期末范围暂时无法加载，请稍后重试。")
		return
	}
	writeData(w, r, http.StatusOK, item)
}

var examScopeRateLimitScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[1])
end
local ttl = redis.call('TTL', KEYS[1])
return {count, ttl}
`)

func (h *service) checkExamScopeSubmitRateLimit(ctx context.Context, clientKey string) (bool, int, error) {
	windowSeconds := int(examScopeSubmitWindow / time.Second)
	checks := []struct {
		key string
		max int64
	}{
		{key: "library:exam_scope:submit:global", max: examScopeSubmitGlobalMax},
	}
	if clientKey != "" {
		sum := sha256.Sum256([]byte(clientKey))
		checks = append(checks, struct {
			key string
			max int64
		}{
			key: "library:exam_scope:submit:client:" + hex.EncodeToString(sum[:12]),
			max: examScopeSubmitClientMax,
		})
	}
	for _, check := range checks {
		res, err := examScopeRateLimitScript.Run(ctx, h.redis, []string{check.key}, windowSeconds).Int64Slice()
		if err != nil {
			return false, 0, err
		}
		if len(res) == 2 && res[0] > check.max {
			retryAfter := int(res[1])
			if retryAfter < 1 {
				retryAfter = windowSeconds
			}
			return false, retryAfter, nil
		}
	}
	return true, 0, nil
}

func (h *service) createExamScopeSubmission(w http.ResponseWriter, r *http.Request) {
	var req ExamScopeSubmissionRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}

	courseName, err := checkExamScopeTextField(req.CourseName, "课程名称", 40)
	if err == nil && utf8.RuneCountInString(courseName) < 2 {
		err = errors.New("请填写 2–40 字的课程名称。")
	}
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}

	term, err := checkExamScopeTextField(req.Term, "学期", 64)
	if err == nil && term == "" {
		err = errors.New("请选择或填写学期。")
	}
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}

	college, err := checkExamScopeTextField(req.College, "学院名称", 64)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	if college == "" {
		college = "其他学院"
	}

	targetSlug := strings.TrimSpace(req.TargetSlug)
	if targetSlug != "" && !examScopeSlugPattern.MatchString(targetSlug) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "target_slug 格式无效，仅允许小写字母、数字与连字符。")
		return
	}

	channel := strings.ToLower(strings.TrimSpace(req.SourceChannel))
	if channel == "" {
		channel = "web"
	}
	if !examScopeAllowedChannels[channel] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "source_channel 必须是 web 或 mcp。")
		return
	}

	summary, err := checkExamScopeTextField(req.Summary, "复习范围正文", 2000)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	questionTypesNote, err := checkExamScopeTextField(req.QuestionTypesNote, "题型与分值说明", 1000)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	sourceType, err := checkExamScopeTextField(req.SourceType, "来源类型", 64)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	sourceNote, err := checkExamScopeTextField(req.SourceNote, "信息来源说明", 1000)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	contributorLabel, err := checkExamScopeTextField(req.ContributorLabel, "公开署名", 40)
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	if contributorLabel == "" {
		contributorLabel = "匿名同学"
	}

	keyChapters, err := cleanExamScopeSlice(req.KeyChapters, "重点章节")
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	excludedTopics, err := cleanExamScopeSlice(req.ExcludedTopics, "不考项")
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	highFreqPoints, err := cleanExamScopeSlice(req.HighFreqPoints, "高频考点")
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	studyTips, err := cleanExamScopeSlice(req.StudyTips, "备考建议")
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}
	discrepancyNotes, err := cleanExamScopeSlice(req.DiscrepancyNotes, "差异提醒")
	if err != nil {
		writeExamScopeValidationError(w, r, err)
		return
	}

	totalContent := utf8.RuneCountInString(summary) +
		utf8.RuneCountInString(questionTypesNote) +
		utf8.RuneCountInString(sourceNote)
	for _, list := range [][]string{keyChapters, excludedTopics, highFreqPoints, studyTips, discrepancyNotes} {
		for _, item := range list {
			totalContent += utf8.RuneCountInString(item)
		}
	}
	if totalContent < 4 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请至少补充一条有效的复习范围、题型分值、重点章节或不考提示。")
		return
	}

	clientKey := strings.TrimSpace(r.Header.Get("X-Submit-Client-Key"))
	if clientKey == "" {
		clientKey = channel + ":default"
	}
	allowed, retryAfter, rlErr := h.checkExamScopeSubmitRateLimit(r.Context(), clientKey)
	if rlErr != nil {
		log.Printf("exam scope rate limit error: %v", rlErr)
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "投稿服务暂时不可用，请稍后重试。")
		return
	}
	if !allowed {
		w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
		writeError(w, r, http.StatusTooManyRequests, "EXAM_SCOPE_RATE_LIMITED", "提交过于频繁，请稍后再试。")
		return
	}

	payload := ExamScopeSubmissionPayload{
		Summary:           summary,
		QuestionTypesNote: questionTypesNote,
		KeyChapters:       keyChapters,
		ExcludedTopics:    excludedTopics,
		HighFreqPoints:    highFreqPoints,
		StudyTips:         studyTips,
		DiscrepancyNotes:  discrepancyNotes,
		SourceType:        sourceType,
		SourceNote:        sourceNote,
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "投稿内容序列化失败，请稍后重试。")
		return
	}

	submissionID := uuid.New()
	now := h.now().UTC()
	var targetSlugPtr *string
	if targetSlug != "" {
		targetSlugPtr = &targetSlug
	}
	_, err = h.database.Exec(r.Context(), `
		INSERT INTO library_exam_scope_submissions (
			submission_id, target_slug, course_name, term, college,
			payload, contributor_label, source_channel, status, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'pending',$9,$9)
	`, submissionID, targetSlugPtr, courseName, term, college, payloadJSON, contributorLabel, channel, now)
	if err != nil {
		log.Printf("insert exam scope submission failed: %v", err)
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "投稿保存失败，请稍后重试。")
		return
	}

	writeData(w, r, http.StatusCreated, map[string]any{
		"submission_id": submissionID.String(),
		"status":        "pending",
		"submitted_at":  now.Format(time.RFC3339),
		"wall_url":      examScopeWallURL,
		"message":       "已收到你的考试范围投稿，当前处于待人工核实状态，核实通过后将上墙公示。",
	})
}

func writeExamScopeValidationError(w http.ResponseWriter, r *http.Request, err error) {
	msg := err.Error()
	if strings.HasPrefix(msg, "pii:") {
		writeError(w, r, http.StatusBadRequest, "EXAM_SCOPE_PII_DETECTED", strings.TrimPrefix(msg, "pii:"))
		return
	}
	writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", msg)
}

func (h *service) listConsoleExamScopeSubmissions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	if statusFilter != "" && !examScopeAllowedSubmissionStatuses[statusFilter] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "status filter is invalid")
		return
	}
	limit := 50
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 200 {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "limit must be between 1 and 200")
			return
		}
		limit = parsed
	}
	var (
		rows pgx.Rows
		err  error
	)
	if statusFilter != "" {
		rows, err = h.database.Query(r.Context(), `
			SELECT `+examScopeSubmissionSelectColumns+`
			FROM library_exam_scope_submissions
			WHERE status = $1
			ORDER BY created_at DESC
			LIMIT $2
		`, statusFilter, limit)
	} else {
		rows, err = h.database.Query(r.Context(), `
			SELECT `+examScopeSubmissionSelectColumns+`
			FROM library_exam_scope_submissions
			ORDER BY created_at DESC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to list exam scope submissions")
		return
	}
	defer rows.Close()
	list := make([]ExamScopeSubmissionRecord, 0)
	for rows.Next() {
		rec, scanErr := scanExamScopeSubmission(rows)
		if scanErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to scan exam scope submission")
			return
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to iterate exam scope submissions")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"submissions": list})
}

func (h *service) approveConsoleExamScopeSubmission(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	reviewerID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor context is invalid")
		return
	}
	subID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "submission_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission_id is invalid")
		return
	}
	var req examScopeApproveRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	if req.Status != "" && !examScopeAllowedStatuses[req.Status] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "status is invalid")
		return
	}
	reviewNote := strings.TrimSpace(req.ReviewNote)
	if utf8.RuneCountInString(reviewNote) > 1000 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "review_note is too long")
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to start transaction")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	sub, err := scanExamScopeSubmission(tx.QueryRow(r.Context(), `
		SELECT `+examScopeSubmissionSelectColumns+`
		FROM library_exam_scope_submissions
		WHERE submission_id = $1
		FOR UPDATE
	`, subID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "EXAM_SCOPE_SUBMISSION_NOT_FOUND", "exam scope submission not found")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to load submission")
		return
	}
	if sub.Status != "pending" {
		writeError(w, r, http.StatusConflict, "EXAM_SCOPE_SUBMISSION_INVALID_STATE", "only pending submissions can be approved")
		return
	}

	slug := strings.TrimSpace(req.Slug)
	if slug == "" && sub.TargetSlug != nil {
		slug = strings.TrimSpace(*sub.TargetSlug)
	}
	if slug == "" {
		slug = "course-" + strings.ReplaceAll(subID.String(), "-", "")[:12]
	}
	if !examScopeSlugPattern.MatchString(slug) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "slug format is invalid")
		return
	}

	targetStatus := req.Status
	if targetStatus == "" {
		targetStatus = "verified"
	}
	now := h.now().UTC()

	var existing ExamScope
	existingFound := true
	existing, err = scanExamScope(tx.QueryRow(r.Context(), `
		SELECT `+examScopeSelectColumns+`
		FROM library_exam_scopes
		WHERE slug = $1
		FOR UPDATE
	`, slug))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			existingFound = false
		} else {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to load target exam scope")
			return
		}
	}

	var updated ExamScope
	if existingFound {
		summary := existing.Summary
		if s := strings.TrimSpace(req.Summary); s != "" {
			summary = s
		} else if s := strings.TrimSpace(sub.Payload.Summary); s != "" {
			summary = s
		}
		scoreNote := existing.ScoreNote
		if s := strings.TrimSpace(req.ScoreNote); s != "" {
			scoreNote = s
		} else if s := strings.TrimSpace(sub.Payload.QuestionTypesNote); s != "" {
			scoreNote = s
		}
		linkedLib := existing.LinkedLibrarySubject
		if s := strings.TrimSpace(req.LinkedLibrarySubject); s != "" {
			linkedLib = s
		}
		linkedPrac := existing.LinkedPracticeBank
		if s := strings.TrimSpace(req.LinkedPracticeBank); s != "" {
			linkedPrac = s
		}
		keyCh := appendUniqueStrings(existing.KeyChapters, sub.Payload.KeyChapters...)
		highFreq := appendUniqueStrings(existing.HighFreqPoints, sub.Payload.HighFreqPoints...)
		excluded := appendUniqueStrings(existing.ExcludedTopics, sub.Payload.ExcludedTopics...)
		tips := appendUniqueStrings(existing.StudyTips, sub.Payload.StudyTips...)
		notes := appendUniqueStrings(existing.DiscrepancyNotes, sub.Payload.DiscrepancyNotes...)
		qtJSON, _ := json.Marshal(existing.QuestionTypes)
		kcJSON, _ := json.Marshal(keyCh)
		hfJSON, _ := json.Marshal(highFreq)
		exJSON, _ := json.Marshal(excluded)
		stJSON, _ := json.Marshal(tips)
		dnJSON, _ := json.Marshal(notes)
		kwJSON, _ := json.Marshal(existing.Keywords)
		nextSourceType := existing.SourceType
		if targetStatus == "verified" && (nextSourceType == "past_exam_inferred" || nextSourceType == "collecting") {
			nextSourceType = "community_verified"
		}
		updated, err = scanExamScope(tx.QueryRow(r.Context(), `
			UPDATE library_exam_scopes
			SET status = $2, source_type = $3, summary = $4, score_note = $5, question_types = $6,
			    key_chapters = $7, high_freq_points = $8, excluded_topics = $9,
			    study_tips = $10, discrepancy_notes = $11, keywords = $12,
			    linked_library_subject = $13, linked_practice_bank = $14, updated_at = $15
			WHERE slug = $1
			RETURNING `+examScopeSelectColumns,
			slug, targetStatus, nextSourceType, summary, scoreNote, qtJSON,
			kcJSON, hfJSON, exJSON, stJSON, dnJSON, kwJSON,
			linkedLib, linkedPrac, now))
	} else {
		summary := strings.TrimSpace(req.Summary)
		if summary == "" {
			summary = strings.TrimSpace(sub.Payload.Summary)
		}
		scoreNote := strings.TrimSpace(req.ScoreNote)
		if scoreNote == "" {
			scoreNote = strings.TrimSpace(sub.Payload.QuestionTypesNote)
		}
		collegeID := "other-colleges"
		if sub.College == "软件学院" {
			collegeID = "software-college"
		} else if sub.College == "公共基础课" {
			collegeID = "public-general"
		}
		termLabel := sub.Term
		if sub.Term == "2026-winter" {
			termLabel = "2026 冬"
		}
		linkedLib := strings.TrimSpace(req.LinkedLibrarySubject)
		if linkedLib == "" {
			linkedLib = sub.CourseName
		}
		linkedPrac := strings.TrimSpace(req.LinkedPracticeBank)
		qtJSON := []byte("[]")
		kcJSON, _ := json.Marshal(appendUniqueStrings(nil, sub.Payload.KeyChapters...))
		hfJSON, _ := json.Marshal(appendUniqueStrings(nil, sub.Payload.HighFreqPoints...))
		exJSON, _ := json.Marshal(appendUniqueStrings(nil, sub.Payload.ExcludedTopics...))
		stJSON, _ := json.Marshal(appendUniqueStrings(nil, sub.Payload.StudyTips...))
		dnJSON, _ := json.Marshal(appendUniqueStrings(nil, sub.Payload.DiscrepancyNotes...))
		kwJSON := []byte("[]")
		updated, err = scanExamScope(tx.QueryRow(r.Context(), `
			INSERT INTO library_exam_scopes (
				slug, code, course_name, term, term_label, college, college_id, status,
				summary, score_note, question_types, key_chapters, high_freq_points,
				excluded_topics, study_tips, discrepancy_notes, keywords,
				linked_library_subject, linked_practice_bank, updated_at, created_at
			) VALUES ($1,'',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$19)
			RETURNING `+examScopeSelectColumns,
			slug, sub.CourseName, sub.Term, termLabel, sub.College, collegeID, targetStatus,
			summary, scoreNote, qtJSON, kcJSON, hfJSON, exJSON, stJSON, dnJSON, kwJSON,
			linkedLib, linkedPrac, now))
	}
	if err != nil {
		log.Printf("upsert exam scope on approve failed: %v", err)
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to apply exam scope update")
		return
	}

	var notePtr *string
	if reviewNote != "" {
		notePtr = &reviewNote
	}
	approvedSub, err := scanExamScopeSubmission(tx.QueryRow(r.Context(), `
		UPDATE library_exam_scope_submissions
		SET status = 'approved', target_slug = $2, review_note = $3,
		    reviewer_user_id = $4, reviewed_at = $5, updated_at = $5
		WHERE submission_id = $1
		RETURNING `+examScopeSubmissionSelectColumns,
		subID, slug, notePtr, reviewerID, now))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to update submission status")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit approval")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{
		"submission": approvedSub,
		"exam_scope": updated,
	})
}

func (h *service) rejectConsoleExamScopeSubmission(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.require(w, r, "library.review")
	if !ok {
		return
	}
	reviewerID, err := uuid.Parse(caller.userID)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor context is invalid")
		return
	}
	subID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "submission_id")))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "submission_id is invalid")
		return
	}
	var req examScopeRejectRequest
	if _, ok := decode(w, r, &req); !ok {
		return
	}
	reason := strings.TrimSpace(req.ReviewNote)
	if reason == "" || utf8.RuneCountInString(reason) > 1000 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "review_note is required (1..1000 chars)")
		return
	}

	tx, err := h.database.Begin(r.Context())
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to start transaction")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var currentStatus string
	err = tx.QueryRow(r.Context(), `
		SELECT status FROM library_exam_scope_submissions WHERE submission_id = $1 FOR UPDATE
	`, subID).Scan(&currentStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, r, http.StatusNotFound, "EXAM_SCOPE_SUBMISSION_NOT_FOUND", "exam scope submission not found")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to load submission")
		return
	}
	if currentStatus != "pending" {
		writeError(w, r, http.StatusConflict, "EXAM_SCOPE_SUBMISSION_INVALID_STATE", "only pending submissions can be rejected")
		return
	}

	now := h.now().UTC()
	rejectedSub, err := scanExamScopeSubmission(tx.QueryRow(r.Context(), `
		UPDATE library_exam_scope_submissions
		SET status = 'rejected', review_note = $2, reviewer_user_id = $3,
		    reviewed_at = $4, updated_at = $4
		WHERE submission_id = $1
		RETURNING `+examScopeSubmissionSelectColumns,
		subID, reason, reviewerID, now))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to reject submission")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "failed to commit rejection")
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"submission": rejectedSub})
}
