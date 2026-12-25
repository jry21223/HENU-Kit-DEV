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

type ClientConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	Timeout   time.Duration
	MaxTokens int
}

type Client struct {
	endpoint   string
	apiKey     string
	model      string
	maxTokens  int
	timeout    time.Duration
	httpClient *http.Client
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
		timeout = 28 * time.Second
	}
	maxTokens := cfg.MaxTokens
	if maxTokens < 128 {
		maxTokens = 900
	}
	if maxTokens > 2048 {
		maxTokens = 2048
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true

	return &Client{
		endpoint:  endpoint,
		apiKey:    apiKey,
		model:     model,
		maxTokens: maxTokens,
		timeout:   timeout,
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

type openAIChatRequest struct {
	Model       string        `json:"model"`
	Messages    []ChatMessage `json:"messages"`
	MaxTokens   int           `json:"max_tokens"`
	Temperature float64       `json:"temperature"`
	Stream      bool          `json:"stream"`
}

type openAIChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
}

// AskJSON executes a non-streaming chat completion and returns the assistant text.
func (c *Client) AskJSON(ctx context.Context, req AskRequest) (string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.doChatRequest(reqCtx, req, false)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if err := checkUpstreamStatus(resp); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", mapTransportError(reqCtx, err)
	}
	var parsed openAIChatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", ErrUpstreamFailed
	}
	reply := strings.TrimSpace(parsed.Choices[0].Message.Content)
	if reply == "" {
		return "", ErrUpstreamFailed
	}
	return reply, nil
}

// AskStream executes a streaming chat completion and invokes onDelta for each
// non-empty text delta. If the upstream responds with plain JSON instead of
// SSE, it still delivers the complete text through onDelta cleanly.
func (c *Client) AskStream(ctx context.Context, req AskRequest, onDelta func(delta string) error) error {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	resp, err := c.doChatRequest(reqCtx, req, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if err := checkUpstreamStatus(resp); err != nil {
		return err
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/json") {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		if readErr != nil {
			return mapTransportError(reqCtx, readErr)
		}
		var parsed openAIChatResponse
		if json.Unmarshal(raw, &parsed) != nil || len(parsed.Choices) == 0 {
			return ErrUpstreamFailed
		}
		text := parsed.Choices[0].Message.Content
		if strings.TrimSpace(text) == "" {
			return ErrUpstreamFailed
		}
		return onDelta(text)
	}

	scanner := bufio.NewScanner(io.LimitReader(resp.Body, 2<<20))
	scanner.Buffer(make([]byte, 0, 16<<10), 256<<10)
	delivered := false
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
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta.Content
		if delta != "" {
			delivered = true
			if err := onDelta(delta); err != nil {
				return err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return mapTransportError(reqCtx, err)
	}
	if !delivered {
		return ErrUpstreamFailed
	}
	return nil
}

func (c *Client) doChatRequest(ctx context.Context, req AskRequest, stream bool) (*http.Response, error) {
	bodyBytes, err := json.Marshal(openAIChatRequest{
		Model:       c.model,
		Messages:    BuildMessages(req),
		MaxTokens:   c.maxTokens,
		Temperature: 0.3,
		Stream:      stream,
	})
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
