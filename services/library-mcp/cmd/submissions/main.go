// Command submissions is a local stdio MCP server. It never opens a file,
// handles an account cookie or follows a storage URL.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const portal = "https://henukit.cn"
const page = "/api/v1/library/submissions/companion"

type item struct {
	Batch string `json:"batch" jsonschema:"预检返回的批次摘要"`
	Index int    `json:"index" jsonschema:"从 1 开始的文件序号"`
}

type command struct {
	item
	Action  string `json:"action"`
	Request string `json:"request"`
}

// Only this projection crosses the MCP boundary. Never forward upstream text.
type result struct {
	State        string `json:"state"`
	Batch        string `json:"batch,omitempty"`
	Count        int    `json:"count,omitempty"`
	SubmissionID string `json:"submission_id,omitempty"`
}

type bridge struct {
	host, secret string
	open         func(string) error
	mu           sync.Mutex
	lastPoll     time.Time
	busy         bool
	pending      *command
	answer       chan result
}

func newBridge(host string, open func(string) error) *bridge {
	return &bridge{host: host, secret: rand.Text(), open: open}
}

var digest = regexp.MustCompile("^[a-f0-9]{64}$")
var uuidPattern = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")

func (b *bridge) server() *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "henukit-library-submissions", Version: "1.0.0"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "preflight_library_submissions", Description: "在本机打开资料投稿页，或检查当前批次。由本人选择清单和文件、核对并确认。"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, result, error) {
		return b.call(ctx, "preflight", item{})
	})
	for action, tool := range map[string]*mcp.Tool{
		"submit": {Name: "submit_library_material", Description: "仅提交已由本人在网页确认的指定批次内单份资料，进入待审核队列。"},
		"status": {Name: "get_library_submission_status", Description: "从本人投稿记录核对本批次指定文件状态。", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
	} {
		mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in item) (*mcp.CallToolResult, result, error) {
			return b.call(ctx, action, in)
		})
	}
	return s
}

func (b *bridge) call(ctx context.Context, action string, in item) (*mcp.CallToolResult, result, error) {
	if action != "preflight" && (!digest.MatchString(in.Batch) || in.Index < 1 || in.Index > 20) {
		return nil, result{}, errors.New("请使用预检返回的批次摘要和有效序号。")
	}
	b.mu.Lock()
	if b.busy {
		b.mu.Unlock()
		return nil, result{}, errors.New("正在处理上一条请求，请稍后重试。")
	}
	b.busy = true
	defer func() { b.mu.Lock(); b.busy = false; b.pending = nil; b.answer = nil; b.mu.Unlock() }()
	if time.Since(b.lastPoll) > 15*time.Second {
		if action != "preflight" {
			b.mu.Unlock()
			return nil, result{}, errors.New("请先打开投稿预检并完成授权。")
		}
		b.secret = rand.Text()
		target := portal + page + "#" + strings.TrimPrefix(b.host, "127.0.0.1:") + "." + b.secret
		b.mu.Unlock()
		if b.open(target) != nil {
			return nil, result{}, errors.New("请在本机重新预检，保持投稿页面打开。")
		}
		return nil, result{State: "browser_opened"}, nil
	}
	ch := make(chan result, 1)
	b.pending = &command{in, action, rand.Text()}
	b.answer = ch
	b.mu.Unlock()
	select {
	case out := <-ch:
		// Accepted success replies carry a validated batch. Error replies never do.
		switch {
		case out.Batch != "":
			return nil, out, nil
		case out.State == "submission_unavailable":
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "submission_unavailable · 投稿服务暂不可用。请核对本人记录，若已有授权则点击「停止授权并清空本批」，关闭本页并在服务恢复后重新预检。"}}}, result{}, nil
		default:
			return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: out.State + " · 请查看投稿页面提示，核对本人记录后再操作。"}}}, result{}, nil
		}
	case <-ctx.Done():
	// Up to four 65s Portal calls and a 60s PUT, plus hashing and polling.
	case <-time.After(6 * time.Minute):
	}
	return nil, result{}, errors.New("操作结果未知，请先回读本人投稿状态。")
}

func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != b.host || r.Header.Get("Origin") != portal || r.URL.RequestURI() != "/exchange" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", portal)
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Methods", "POST")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var reply struct {
		Request string `json:"request"`
		result
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&reply) != nil || dec.Decode(new(any)) != io.EOF {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+b.secret)) != 1 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	b.lastPoll = time.Now()
	if reply.Request != "" && b.pending != nil && reply.Request == b.pending.Request {
		if !reply.result.valid(*b.pending) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if reply.State == "session_expired" {
			b.lastPoll = time.Time{}
			b.secret = rand.Text()
		}
		b.answer <- reply.result
		b.pending = nil
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(b.pending)
}

func (r result) valid(c command) bool {
	if r.SubmissionID != "" && !uuidPattern.MatchString(r.SubmissionID) {
		return false
	}
	switch r.State {
	case "confirmed", "preview":
		return c.Action == "preflight" && digest.MatchString(r.Batch) && r.Count >= 1 && r.Count <= 20
	case "pending_review", "uploading", "published", "withdrawn", "rejected", "pr_creating", "pr_open", "pr_failed":
		return r.Batch == c.Batch && r.SubmissionID != "" && (c.Action == "status" || (c.Action == "submit" && r.State == "pending_review"))
	case "submission_unavailable", "not_ready", "not_confirmed", "batch_changed", "upload_failed", "upload_expired", "digest_mismatch", "duplicate", "rate_limited", "session_expired", "not_found", "failed", "expired":
		return r.Batch == "" && r.Count == 0 && r.SubmissionID == ""
	}
	return false
}

func main() {
	if os.Getenv("LIBRARY_MCP_SUBMISSIONS_ENABLED") != "1" {
		os.Exit(1)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	defer listener.Close()
	b := newBridge(listener.Addr().String(), func(target string) error {
		// Keep the ephemeral pairing value out of process arguments.
		// The target is built solely from constants, a local port and rand.Text().
		cmd := exec.Command("/usr/bin/osascript", "-")
		cmd.Stdin = strings.NewReader("open location " + strconv.Quote(target) + "\n")
		return cmd.Run()
	})
	srv := &http.Server{Handler: b, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	defer srv.Close()
	go srv.Serve(listener)
	_ = b.server().Run(context.Background(), &mcp.StdioTransport{})
}
