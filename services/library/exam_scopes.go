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
		"updating":     true,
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
	Note        string `json:"note,omitempty"`
}

// ExamScope represents one published course exam scope entry.
type ExamScope struct {
	Slug                 string                  `json:"slug"`
	Code                 string                  `json:"code"`
	CourseName           string                  `json:"course_name"`
	Term                 string                  `json:"term"`
	TermLabel            string                  `json:"term_label"`
	College              string                  `json:"college"`
	CollegeID            string                  `json:"college_id"`
	Status               string                  `json:"status"`
	Summary              string                  `json:"summary"`
	ScoreNote            string                  `json:"score_note"`
	QuestionTypes        []ExamScopeQuestionType `json:"question_types"`
	KeyChapters          []string                `json:"key_chapters"`
	HighFreqPoints       []string                `json:"high_freq_points"`
	ExcludedTopics       []string                `json:"excluded_topics"`
	StudyTips            []string                `json:"study_tips"`
	DiscrepancyNotes     []string                `json:"discrepancy_notes"`
	Keywords             []string                `json:"keywords"`
	LinkedLibrarySubject string                  `json:"linked_library_subject"`
	LinkedPracticeBank   string                  `json:"linked_practice_bank"`
	LibraryURL           string                  `json:"library_url"`
	PracticeURL          string                  `json:"practice_url"`
	UpdatedAt            time.Time               `json:"updated_at"`
	URL                  string                  `json:"url"`
	SubmitURL            string                  `json:"submit_url"`
}

// ExamScopeListSummary summarizes counts across the matched exam scopes.
type ExamScopeListSummary struct {
	Total       int `json:"total"`
	Verified    int `json:"verified"`
	NeedsReview int `json:"needs_review"`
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
	slug, code, course_name, term, term_label, college, college_id, status,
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
		summary:       "暂按前五章主线安排复习，涵盖概述、物理层、数据链路层、网络层与运输层；暂未收录完整分值结构。",
		scoreNote:     "暂未核实本学期题型分值明细，建议先按前五章建立知识框架。",
		questionTypes: []ExamScopeQuestionType{},
		keyChapters:   []string{"第 1 章 概述", "第 2 章 物理层", "第 3 章 数据链路层", "第 4 章 网络层", "第 5 章 运输层"},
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
		summary:       "整体复习范围至第七章并涉及少量数理统计内容，注意不同教学班截止小节存在差异。",
		scoreNote:     "暂未收录全院统一题型分值表，复习难度显著低于考研压轴题，重在常规计算。",
		questionTypes: []ExamScopeQuestionType{},
		keyChapters:   []string{"第 1 章 随机事件与概率", "第 2–3 章 随机变量及其分布", "第 4 章 随机变量的数字特征", "第 5–6 章 大数定律与样本基础", "第 7 章 参数估计（少量内容）"},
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
}

// SeedExamScopes idempotently inserts the initial 6 exam scope courses.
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
		_, err := pool.Exec(ctx, `
			INSERT INTO library_exam_scopes (
				slug, code, course_name, term, term_label, college, college_id, status,
				summary, score_note, question_types, key_chapters, high_freq_points,
				excluded_topics, study_tips, discrepancy_notes, keywords,
				linked_library_subject, linked_practice_bank, updated_at, created_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$20)
			ON CONFLICT (slug) DO NOTHING
		`, s.slug, s.code, s.courseName, s.term, s.termLabel, s.college, s.collegeID, s.status,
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
	"data-structures":          "data_structures",
	"digital-logic":            "digital_logic",
	"computer-networks":        "computer_networks",
	"probability-statistics-a": "probability_statistics_a",
	"marxism-principles":       "mayuan",
	"python-development":       "python_development",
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
		&item.College, &item.CollegeID, &item.Status, &item.Summary, &item.ScoreNote,
		&qt, &kc, &hf, &ex, &st, &dn, &kw,
		&item.LinkedLibrarySubject, &item.LinkedPracticeBank, &item.UpdatedAt,
	)
	if err != nil {
		return ExamScope{}, err
	}
	_ = json.Unmarshal(qt, &item.QuestionTypes)
	_ = json.Unmarshal(kc, &item.KeyChapters)
	_ = json.Unmarshal(hf, &item.HighFreqPoints)
	_ = json.Unmarshal(ex, &item.ExcludedTopics)
	_ = json.Unmarshal(st, &item.StudyTips)
	_ = json.Unmarshal(dn, &item.DiscrepancyNotes)
	_ = json.Unmarshal(kw, &item.Keywords)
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
		item.College, item.CollegeID, item.Summary, item.ScoreNote,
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
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	queryFilter := strings.TrimSpace(r.URL.Query().Get("q"))
	if statusFilter != "" && !examScopeAllowedStatuses[statusFilter] {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "status 必须是 verified、needs_review 或 updating 之一。")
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
		updated, err = scanExamScope(tx.QueryRow(r.Context(), `
			UPDATE library_exam_scopes
			SET status = $2, summary = $3, score_note = $4, question_types = $5,
			    key_chapters = $6, high_freq_points = $7, excluded_topics = $8,
			    study_tips = $9, discrepancy_notes = $10, keywords = $11,
			    linked_library_subject = $12, linked_practice_bank = $13, updated_at = $14
			WHERE slug = $1
			RETURNING `+examScopeSelectColumns,
			slug, targetStatus, summary, scoreNote, qtJSON,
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
