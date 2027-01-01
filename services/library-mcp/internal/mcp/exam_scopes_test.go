package mcp_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"henukit.dev/library-mcp/internal/libraryclient"
	mcp "henukit.dev/library-mcp/internal/mcp"
)

func TestExamScopeMCPTools(t *testing.T) {
	var submittedChannel string
	var submittedClientKey string
	var lastListQuery string

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !validDownloadSignature(r, body) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"code":"INVALID_SERVICE_AUTH","message":"bad sig"},"request_id":"req_bad"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/exam-scopes":
			lastListQuery = r.URL.RawQuery
			_, _ = w.Write([]byte(`{
				"data":{
					"total":2,
					"updated_at":"2026-12-24T00:00:00Z",
					"wall_url":"https://henukit.cn/exam-scope",
					"items":[
						{
							"slug":"data-structures",
							"course_name":"数据结构",
							"term":"2026-winter",
							"college":"软件学院",
							"status":"verified",
							"summary":"综合应用占 50 分",
							"score_note":"百分制",
							"question_types":[{"type":"单选","detail":"10 题 × 2 分","points":20}],
							"key_chapters":["第六章 树与二叉树"],
							"excluded_topics":["Floyd"],
							"high_freq_points":["二叉树遍历"],
							"study_tips":["先练大题"],
							"discrepancy_notes":["算法题形式待复核"],
							"keywords":["树","图"],
							"linked_library_subject":"数据结构",
							"linked_practice_bank":"数据结构",
							"updated_at":"2026-12-24T00:00:00Z",
							"url":"https://henukit.cn/exam-scope?course=data-structures",
							"submit_url":"https://henukit.cn/exam-scope?submit=data-structures"
						},
						{
							"slug":"computer-networks",
							"course_name":"计算机网络",
							"term":"2026-winter",
							"college":"软件学院",
							"status":"needs_review",
							"summary":"暂按前五章复习",
							"question_types":[],
							"key_chapters":["第 1 章 概述"],
							"excluded_topics":[],
							"high_freq_points":["TCP 三次握手"],
							"study_tips":["梳理五层协议栈"],
							"discrepancy_notes":["应用层待确认"],
							"keywords":["计网"],
							"linked_library_subject":"计算机网络",
							"linked_practice_bank":"计算机网络",
							"updated_at":"2026-12-24T00:00:00Z",
							"url":"https://henukit.cn/exam-scope?course=computer-networks",
							"submit_url":"https://henukit.cn/exam-scope?submit=computer-networks"
						},
						{
							"slug":"advanced-math-a1",
							"course_name":"高等数学 A（一）",
							"term":"2026-winter",
							"college":"公共基础课",
							"grade":"freshman",
							"grade_label":"大一",
							"recommended_semester":"大一上",
							"status":"inferred",
							"source_type":"past_exam_inferred",
							"confidence":"high",
							"inference_disclaimer":"根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准",
							"evidence_papers":[{"material_id":"4492b4b4-e75e-59e6-882f-cb135cebd1f1","title":"高等数学A（一）_真题_2023-2024学年第1学期A卷","term":"2023-2024-1"}],
							"summary":"一元微积分核心课程",
							"question_types":[{"type":"选择题","detail":"10 题 × 3 分","points":30,"inferred":true}],
							"key_chapters":["第 1 章 极限"],
							"excluded_topics":[],
							"high_freq_points":["未定式极限"],
							"study_tips":["重点练计算题"],
							"discrepancy_notes":["软件类含空间平面"],
							"keywords":["高数A一"],
							"linked_library_subject":"高等数学A（一）",
							"linked_practice_bank":"",
							"updated_at":"2026-12-29T00:00:00Z",
							"url":"https://henukit.cn/exam-scope?course=advanced-math-a1",
							"submit_url":"https://henukit.cn/exam-scope?submit=advanced-math-a1"
						}
					]
				},
				"request_id":"req_list"
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/exam-scopes/advanced-math-a1":
			_, _ = w.Write([]byte(`{
				"data":{
					"slug":"advanced-math-a1",
					"course_name":"高等数学 A（一）",
					"term":"2026-winter",
					"college":"公共基础课",
					"grade":"freshman",
					"grade_label":"大一",
					"recommended_semester":"大一上",
					"status":"inferred",
					"source_type":"past_exam_inferred",
					"confidence":"high",
					"inference_disclaimer":"根据往年真题分析推断 · 仅供参考 / 以教务系统与任课教师最新通知为准",
					"evidence_papers":[{"material_id":"4492b4b4-e75e-59e6-882f-cb135cebd1f1","title":"高等数学A（一）_真题_2023-2024学年第1学期A卷","term":"2023-2024-1"}],
					"summary":"一元微积分核心课程",
					"question_types":[{"type":"选择题","detail":"10 题 × 3 分","points":30,"inferred":true}],
					"key_chapters":["第 1 章 极限"],
					"excluded_topics":[],
					"high_freq_points":["未定式极限"],
					"study_tips":["重点练计算题"],
					"discrepancy_notes":["软件类含空间平面"],
					"linked_library_subject":"高等数学A（一）",
					"linked_practice_bank":"",
					"updated_at":"2026-12-29T00:00:00Z",
					"url":"https://henukit.cn/exam-scope?course=advanced-math-a1",
					"submit_url":"https://henukit.cn/exam-scope?submit=advanced-math-a1"
				},
				"request_id":"req_get_inferred"
			}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/exam-scopes/data-structures":
			_, _ = w.Write([]byte(`{
				"data":{
					"slug":"data-structures",
					"course_name":"数据结构",
					"term":"2026-winter",
					"college":"软件学院",
					"status":"verified",
					"summary":"综合应用占 50 分",
					"score_note":"百分制",
					"question_types":[{"type":"单选","detail":"10 题 × 2 分","points":20}],
					"key_chapters":["第六章 树与二叉树"],
					"excluded_topics":["Floyd"],
					"high_freq_points":["二叉树遍历"],
					"study_tips":["先练大题"],
					"discrepancy_notes":["算法题形式待复核"],
					"linked_library_subject":"数据结构",
					"linked_practice_bank":"数据结构",
					"updated_at":"2026-12-24T00:00:00Z",
					"url":"https://henukit.cn/exam-scope?course=data-structures",
					"submit_url":"https://henukit.cn/exam-scope?submit=data-structures"
				},
				"request_id":"req_get"
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/exam-scopes/submissions":
			submittedClientKey = r.Header.Get("X-Submit-Client-Key")
			var req map[string]any
			_ = json.Unmarshal(body, &req)
			submittedChannel, _ = req["source_channel"].(string)
			if s, _ := req["summary"].(string); strings.Contains(s, "13812345678") {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":"EXAM_SCOPE_PII_DETECTED","message":"提交内容包含疑似手机号，请移除个人隐私、联系方式或学号后重新提交。"},"request_id":"req_pii"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{
				"data":{
					"submission_id":"99999999-9999-4999-8999-999999999999",
					"status":"pending",
					"submitted_at":"2026-12-26T06:30:00Z",
					"wall_url":"https://henukit.cn/exam-scope",
					"message":"已收到你的考试范围投稿，当前处于待人工核实状态。"
				},
				"request_id":"req_sub"
			}`))
		default:
			t.Fatalf("unexpected upstream request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer upstream.Close()

	client, err := libraryclient.NewClient(upstream.URL, testPublicBase, testClientID, testSecret, testKeyID, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := mcp.NewHandler(mcp.Options{
		Client:         client,
		AccessToken:    testAccessToken,
		PublicReadOnly: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler.Handler())
	t.Cleanup(srv.Close)

	session := connectMCPClient(t, srv.URL)
	t.Cleanup(func() { _ = session.Close() })

	// 1. exam_scope_list (with grade, source_type, and status=inferred)
	listRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "exam_scope_list",
		Arguments: map[string]any{"q": "Floyd", "status": "inferred", "grade": "freshman", "source_type": "past_exam_inferred", "limit": 5},
	})
	if err != nil || listRes.IsError {
		t.Fatalf("exam_scope_list failed: err=%v res=%+v", err, listRes)
	}
	if !strings.Contains(lastListQuery, "status=inferred") ||
		!strings.Contains(lastListQuery, "grade=freshman") ||
		!strings.Contains(lastListQuery, "source_type=past_exam_inferred") ||
		!strings.Contains(lastListQuery, "q=Floyd") {
		t.Fatalf("unexpected list query: %q", lastListQuery)
	}
	listJSON, _ := json.Marshal(listRes.StructuredContent)
	if !strings.Contains(string(listJSON), `"wall_url":"https://henukit.cn/exam-scope"`) ||
		!strings.Contains(string(listJSON), `"practice_url":"/practice?bank=data_structures"`) ||
		!strings.Contains(string(listJSON), `"grade":"freshman"`) ||
		!strings.Contains(string(listJSON), `"source_type":"past_exam_inferred"`) ||
		!strings.Contains(string(listJSON), `"inference_disclaimer"`) ||
		!strings.Contains(string(listJSON), `"4492b4b4-e75e-59e6-882f-cb135cebd1f1"`) ||
		!strings.Contains(string(listJSON), `"library_url":"/library?q=`) {
		t.Fatalf("unexpected list output: %s", listJSON)
	}

	// 1b. exam_scope_get on inferred course exposes disclaimer and evidence papers in text & JSON
	getInferred, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "exam_scope_get",
		Arguments: map[string]any{"slug": "advanced-math-a1"},
	})
	if err != nil || getInferred.IsError {
		t.Fatalf("exam_scope_get inferred failed: err=%v res=%+v", err, getInferred)
	}
	inferredText := resultText(getInferred)
	if !strings.Contains(inferredText, "往年真题推断声明") || !strings.Contains(inferredText, "仅供参考") || !strings.Contains(inferredText, "推断依据") {
		t.Fatalf("expected inferred disclaimer and evidence in text result, got: %q", inferredText)
	}

	// 2. exam_scope_get by slug
	getBySlug, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "exam_scope_get",
		Arguments: map[string]any{"slug": "data-structures"},
	})
	if err != nil || getBySlug.IsError {
		t.Fatalf("exam_scope_get slug failed: err=%v res=%+v", err, getBySlug)
	}
	getSlugJSON, _ := json.Marshal(getBySlug.StructuredContent)
	if !strings.Contains(string(getSlugJSON), `"submit_url":"https://henukit.cn/exam-scope?submit=data-structures"`) ||
		!strings.Contains(string(getSlugJSON), `"practice_url":"/practice?bank=data_structures"`) ||
		!strings.Contains(string(getSlugJSON), `"library_url":"/library?q=`) {
		t.Fatalf("unexpected get slug output: %s", getSlugJSON)
	}

	// 3. exam_scope_get by Chinese alias (计网 -> 计算机网络)
	getByAlias, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name:      "exam_scope_get",
		Arguments: map[string]any{"course_name": "计网"},
	})
	if err != nil || getByAlias.IsError {
		t.Fatalf("exam_scope_get alias failed: err=%v res=%+v", err, getByAlias)
	}
	aliasJSON, _ := json.Marshal(getByAlias.StructuredContent)
	if !strings.Contains(string(aliasJSON), `"slug":"computer-networks"`) {
		t.Fatalf("unexpected get alias output: %s", aliasJSON)
	}

	// 4. exam_scope_submit valid -> pending with source_channel=mcp
	subRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "exam_scope_submit",
		Arguments: map[string]any{
			"course_name":       "操作系统",
			"term":              "2026-winter",
			"summary":           "进程调度与虚拟内存章节重点复习",
			"key_chapters":      []string{"第 3 章 进程调度"},
			"contributor_label": "Hermes测试",
		},
	})
	if err != nil || subRes.IsError {
		t.Fatalf("exam_scope_submit failed: err=%v res=%+v", err, subRes)
	}
	if submittedChannel != "mcp" {
		t.Fatalf("source_channel = %q, want mcp", submittedChannel)
	}
	if !strings.HasPrefix(submittedClientKey, "mcp:") {
		t.Fatalf("client key = %q, want mcp: prefix", submittedClientKey)
	}
	subJSON, _ := json.Marshal(subRes.StructuredContent)
	if !strings.Contains(string(subJSON), `"status":"pending"`) {
		t.Fatalf("unexpected submit output: %s", subJSON)
	}

	// 5. exam_scope_submit with PII -> error returned, clearly reporting phone issue
	piiRes, err := session.CallTool(context.Background(), &mcpsdk.CallToolParams{
		Name: "exam_scope_submit",
		Arguments: map[string]any{
			"course_name": "操作系统",
			"term":        "2026-winter",
			"summary":     "联系 13812345678",
		},
	})
	if err == nil && (piiRes == nil || !piiRes.IsError) {
		t.Fatalf("expected PII rejection error, got res=%+v", piiRes)
	}
	errText := ""
	if piiRes != nil {
		errText = resultText(piiRes)
	}
	if err != nil {
		errText += err.Error()
	}
	if !strings.Contains(errText, "手机号") {
		t.Fatalf("expected PII phone message, got %q", errText)
	}
}
