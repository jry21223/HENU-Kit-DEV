package practiceai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMaxTokens         = 65536
	maxAllowedTokens         = 65536
	defaultTimeout           = 120 * time.Second
	defaultReasoningEffort   = "medium"
	maxJSONResponseBytes     = 2 << 20
	maxStreamResponseBytes   = 16 << 20
	maxStreamScannerLineSize = 256 << 10
)

type ClientConfig struct {
	BaseURL         string
	APIKey          string
	Model           string
	ReasoningEffort string
	Timeout         time.Duration
	MaxTokens       int
}

// StreamHooks receives streaming callbacks. OnReasoning is invoked only for
// diagnostic/keep-alive signals and never receives reasoning text.
type StreamHooks struct {
	OnDelta     func(delta string) error
	OnReasoning func() error
}

// CallMeta carries non-sensitive diagnostic metadata from an upstream
// completion call. It never contains prompts, answers, reasoning text,
// credentials, or raw upstream bodies.
type CallMeta struct {
	UpstreamStatus    int
	FinishReason      string
	SawReasoning      bool
	Delivered         bool
	UpstreamErrorType string
}

type Client struct {
	endpoint        string
	apiKey          string
	model           string
	reasoningEffort string
	maxTokens       int
	timeout         time.Duration
	httpClient      *http.Client
}

func NewClient(cfg ClientConfig) (*Client, error) {
	endpoint, err := resolveCompletionsEndpoint(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return nil, fmt.Errorf("practice ai api key is required")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = "deepseek-flash"
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxTokens := cfg.MaxTokens
	if maxTokens < 128 {
		maxTokens = defaultMaxTokens
	}
	if maxTokens > maxAllowedTokens {
		maxTokens = maxAllowedTokens
	}
	reasoningEffort := normalizeReasoningEffort(cfg.ReasoningEffort, model)

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true

	return &Client{
		endpoint:        endpoint,
		apiKey:          apiKey,
		model:           model,
		reasoningEffort: reasoningEffort,
		maxTokens:       maxTokens,
		timeout:         timeout,
		httpClient: &http.Client{
			Transport: transport,
			// Never follow redirects so an upstream 3xx cannot redirect the
			// server-side bearer key or pivot to internal network hosts.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Model returns the effective normalized upstream model name.
func (c *Client) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

// ReasoningEffort returns the effective normalized reasoning effort tier.
func (c *Client) ReasoningEffort() string {
	if c == nil {
		return ""
	}
	return c.reasoningEffort
}

func resolveCompletionsEndpoint(rawBase string) (string, error) {
	trimmed := strings.TrimSpace(rawBase)
	if trimmed == "" {
		return "", fmt.Errorf("practice ai base url is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("invalid practice ai base url")
	}
	path := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		u.Path = path
	case strings.HasSuffix(path, "/v1"):
		u.Path = path + "/chat/completions"
	case path == "":
		u.Path = "/v1/chat/completions"
	default:
		u.Path = path + "/chat/completions"
	}
	return u.String(), nil
}

func normalizeReasoningEffort(raw, model string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "none", "low", "medium", "high", "max":
		return strings.ToLower(strings.TrimSpace(raw))
	}
	if strings.Contains(strings.ToLower(model), "deepseek") {
		return defaultReasoningEffort
	}
	return ""
}

type openAIThinking struct {
	Type string `json:"type"`
}

type openAIChatRequest struct {
	Model           string          `json:"model"`
	Messages        []ChatMessage   `json:"messages"`
	MaxTokens       int             `json:"max_tokens"`
	Temperature     *float64        `json:"temperature,omitempty"`
	Stream          bool            `json:"stream"`
	Thinking        *openAIThinking `json:"thinking,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
}

type openAIStreamError struct {
	Type    string `json:"type"`
	Code    any    `json:"code"`
	Message string `json:"message"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *openAIStreamError `json:"error,omitempty"`
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *openAIStreamError `json:"error,omitempty"`
}

// AskJSON executes a non-streaming chat completion and returns the assistant text.
func (c *Client) AskJSON(ctx context.Context, req AskRequest) (string, error) {
	reply, _, err := c.AskJSONWithMeta(ctx, req)
	return reply, err
}

// AskJSONWithMeta executes a non-streaming chat completion and returns the
// assistant text alongside sanitized diagnostic metadata.
func (c *Client) AskJSONWithMeta(ctx context.Context, req AskRequest) (string, CallMeta, error) {
	var meta CallMeta
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.doChatRequest(reqCtx, req, false)
	if err != nil {
		return "", meta, err
	}
	defer resp.Body.Close()
	meta.UpstreamStatus = resp.StatusCode

	if err := checkUpstreamStatus(resp); err != nil {
		return "", meta, err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes))
	if err != nil {
		return "", meta, mapTransportError(reqCtx, err)
	}
	var parsed openAIChatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", meta, ErrUpstreamFailed
	}
	if err := mapStreamError(parsed.Error, &meta); err != nil {
		return "", meta, err
	}
	if len(parsed.Choices) == 0 {
		return "", meta, ErrUpstreamFailed
	}
	choice := parsed.Choices[0]
	if fr := strings.TrimSpace(choice.FinishReason); fr != "" {
		meta.FinishReason = fr
	}
	if choice.Message.ReasoningContent != "" {
		meta.SawReasoning = true
	}
	reply := strings.TrimSpace(choice.Message.Content)
	if reply == "" {
		return "", meta, ErrUpstreamFailed
	}
	meta.Delivered = true
	return reply, meta, nil
}

// AskStream executes a streaming chat completion and invokes onDelta for each
// non-empty text delta. If the upstream responds with plain JSON instead of
// SSE, it still delivers the complete text through onDelta cleanly.
func (c *Client) AskStream(ctx context.Context, req AskRequest, onDelta func(delta string) error) error {
	_, err := c.AskStreamWithMeta(ctx, req, onDelta)
	return err
}

// AskStreamWithMeta executes a streaming chat completion and returns sanitized
// diagnostic metadata alongside any error. Reasoning deltas are observed for
// diagnostics only and are never forwarded to onDelta.
func (c *Client) AskStreamWithMeta(ctx context.Context, req AskRequest, onDelta func(delta string) error) (CallMeta, error) {
	return c.AskStreamWithHooks(ctx, req, StreamHooks{OnDelta: onDelta})
}

// AskStreamWithHooks executes a streaming chat completion, invoking OnReasoning
// (without passing reasoning text) during thinking phases for SSE keep-alive
// and OnDelta for visible answer text.
func (c *Client) AskStreamWithHooks(ctx context.Context, req AskRequest, hooks StreamHooks) (CallMeta, error) {
	var meta CallMeta
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.doChatRequest(reqCtx, req, true)
	if err != nil {
		return meta, err
	}
	defer resp.Body.Close()
	meta.UpstreamStatus = resp.StatusCode

	if err := checkUpstreamStatus(resp); err != nil {
		return meta, err
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes))
		if readErr != nil {
			return meta, mapTransportError(reqCtx, readErr)
		}
		var parsed openAIChatResponse
		if json.Unmarshal(raw, &parsed) != nil {
			return meta, ErrUpstreamFailed
		}
		if err := mapStreamError(parsed.Error, &meta); err != nil {
			return meta, err
		}
		if len(parsed.Choices) == 0 {
			return meta, ErrUpstreamFailed
		}
		choice := parsed.Choices[0]
		if fr := strings.TrimSpace(choice.FinishReason); fr != "" {
			meta.FinishReason = fr
		}
		if choice.Message.ReasoningContent != "" {
			meta.SawReasoning = true
		}
		text := choice.Message.Content
		if strings.TrimSpace(text) == "" {
			return meta, ErrUpstreamFailed
		}
		meta.Delivered = true
		if hooks.OnDelta == nil {
			return meta, nil
		}
		return meta, hooks.OnDelta(text)
	}

	scanner := bufio.NewScanner(io.LimitReader(resp.Body, maxStreamResponseBytes))
	scanner.Buffer(make([]byte, 0, 16<<10), maxStreamScannerLineSize)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}
		var chunk openAIStreamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if err := mapStreamError(chunk.Error, &meta); err != nil {
			return meta, err
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		choice := chunk.Choices[0]
		if fr := strings.TrimSpace(choice.FinishReason); fr != "" {
			meta.FinishReason = fr
		}
		if choice.Delta.ReasoningContent != "" {
			meta.SawReasoning = true
			if hooks.OnReasoning != nil && !meta.Delivered {
				if err := hooks.OnReasoning(); err != nil {
					return meta, err
				}
			}
		}
		delta := choice.Delta.Content
		if delta != "" {
			meta.Delivered = true
			if hooks.OnDelta != nil {
				if err := hooks.OnDelta(delta); err != nil {
					return meta, err
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return meta, mapTransportError(reqCtx, err)
	}
	if !meta.Delivered {
		return meta, ErrUpstreamFailed
	}
	return meta, nil
}

func (c *Client) doChatRequest(ctx context.Context, req AskRequest, stream bool) (*http.Response, error) {
	// Per DeepSeek's official deepseek-flash contract, thinking mode supports
	// none/low/high/max (medium maps to high upstream) and ignores temperature /
	// presence_penalty / frequency_penalty while enabled, so omit temperature
	// whenever thinking is enabled.
	payload := openAIChatRequest{
		Model:     c.model,
		Messages:  BuildMessages(req),
		MaxTokens: c.maxTokens,
		Stream:    stream,
	}
	switch c.reasoningEffort {
	case "":
		temp := 0.3
		payload.Temperature = &temp
	case "none":
		temp := 0.3
		payload.Temperature = &temp
		payload.Thinking = &openAIThinking{Type: "disabled"}
	default:
		payload.Thinking = &openAIThinking{Type: "enabled"}
		payload.ReasoningEffort = c.reasoningEffort
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrUpstreamFailed
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, ErrUpstreamFailed
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	if stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	} else {
		httpReq.Header.Set("Accept", "application/json")
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return nil, mapTransportError(ctx, err)
	}
	return resp, nil
}

func mapStreamError(streamErr *openAIStreamError, meta *CallMeta) error {
	if streamErr == nil {
		return nil
	}
	errType := strings.TrimSpace(streamErr.Type)
	errCode := streamErrorCodeString(streamErr.Code)
	errMsg := strings.TrimSpace(streamErr.Message)
	if errType == "" && errCode == "" && errMsg == "" {
		return nil
	}
	token := errType
	if token == "" {
		token = errCode
	}
	if token != "" {
		meta.UpstreamErrorType = sanitizeErrorToken(token)
	} else {
		meta.UpstreamErrorType = "unknown"
	}
	if strings.EqualFold(errType, "rate_limit_error") || strings.EqualFold(errCode, "rate_limit_error") {
		return &RateLimitError{RetryAfterSeconds: 15}
	}
	return ErrUpstreamFailed
}

func streamErrorCodeString(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	default:
		return ""
	}
}

func sanitizeErrorToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) > 64 {
		return "redacted"
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' || ch == '-' || ch == '.' {
			continue
		}
		return "redacted"
	}
	return trimmed
}

func checkUpstreamStatus(resp *http.Response) error {
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := parseRetryAfterSeconds(resp.Header.Get("Retry-After"))
		return &RateLimitError{RetryAfterSeconds: retryAfter}
	}
	return ErrUpstreamFailed
}

func parseRetryAfterSeconds(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 15
	}
	if secs, err := strconv.Atoi(trimmed); err == nil && secs > 0 {
		if secs > 3600 {
			return 3600
		}
		return secs
	}
	return 15
}

func mapTransportError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return ErrUpstreamTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrUpstreamTimeout
	}
	return ErrUpstreamFailed
}
