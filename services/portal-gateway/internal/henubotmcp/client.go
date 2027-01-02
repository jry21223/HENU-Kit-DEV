// Package henubotmcp signs Portal Gateway requests to HenuBot's internal Portal API.
package henubotmcp

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	CampusBindPath         = "/internal/portal/campus-account/bind"
	ElectricityPath        = "/internal/portal/electricity"
	ElectricityCatalogPath = "/internal/portal/electricity/catalog"
	ElectricityBindPath    = "/internal/portal/electricity/bind"
	ElectricityUnbindPath  = "/internal/portal/electricity/unbind"
	maxResponseBytes       = 1 << 20
)

type Actor struct {
	UserID      string
	DisplayName string
}

type Client struct {
	baseURL string
	secret  []byte
	http    *http.Client
}

func NewClient(baseURL, secret string) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || (u.Path != "" && u.EscapedPath() != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("HENUBOT_PORTAL_MCP_URL must be an HTTP(S) origin")
	}
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("HENUBOT_PORTAL_MCP_SECRET is empty")
	}
	return &Client{
		baseURL: strings.TrimSuffix(u.String(), "/"),
		secret:  []byte(secret),
		http: &http.Client{
			Timeout: 20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("HenuBot Portal API redirects are refused")
			},
		},
	}, nil
}

func requestTimeout(path string) time.Duration {
	if path == CampusBindPath || path == ElectricityBindPath {
		return 20 * time.Second
	}
	if path == ElectricityCatalogPath || strings.HasPrefix(path, ElectricityCatalogPath+"?") {
		return 15 * time.Second
	}
	return 8 * time.Second
}

// Do sends a signed request to an internal route chosen by the Gateway.
func (c *Client) Do(ctx context.Context, method, path string, actor Actor, body []byte) (int, []byte, error) {
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, requestTimeout(path))
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, errors.New("could not build HenuBot Portal API request")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	var randomNonce [24]byte
	if _, err := rand.Read(randomNonce[:]); err != nil {
		return 0, nil, errors.New("could not generate HenuBot Portal API nonce")
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := base64.RawURLEncoding.EncodeToString(randomNonce[:])
	name := base64.RawURLEncoding.EncodeToString([]byte(actor.DisplayName))
	digest := sha256.Sum256(body)
	canonical := strings.Join([]string{req.Method, req.URL.RequestURI(), timestamp, nonce, actor.UserID, name, hex.EncodeToString(digest[:])}, "\n")
	mac := hmac.New(sha256.New, c.secret)
	_, _ = io.WriteString(mac, canonical)
	req.Header.Set("X-Kit-Timestamp", timestamp)
	req.Header.Set("X-Kit-Nonce", nonce)
	req.Header.Set("X-Kit-User-Id", actor.UserID)
	req.Header.Set("X-Kit-Display-Name", name)
	req.Header.Set("X-Kit-Signature", hex.EncodeToString(mac.Sum(nil)))

	response, err := c.http.Do(req)
	if err != nil {
		return 0, nil, errors.New("HenuBot Portal API request failed")
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || len(raw) > maxResponseBytes {
		return 0, nil, errors.New("could not read bounded HenuBot Portal API response")
	}
	return response.StatusCode, raw, nil
}

// AssistantToken exchanges the verified session actor once per chat request.
// An unavailable or invalid personal grant leaves public chat usable.
func (c *Client) AssistantToken(ctx context.Context, actor Actor) string {
	if actor.UserID == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	status, raw, err := c.Do(ctx, http.MethodPost, "/internal/portal/assistant-token", actor, []byte("{}"))
	if err != nil || status != http.StatusCreated {
		return ""
	}
	var grant struct {
		Token     string    `json:"access_token"`
		Type      string    `json:"token_type"`
		UserID    string    `json:"user_id"`
		Scopes    []string  `json:"scopes"`
		ExpiresIn int       `json:"expires_in"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if json.Unmarshal(raw, &grant) != nil || grant.Type != "Bearer" || grant.UserID != actor.UserID ||
		len(grant.Scopes) != 1 || grant.Scopes[0] != "campus:read" || grant.ExpiresIn != 120 {
		return ""
	}
	// Allow five seconds of positive clock skew on the absolute expiry.
	remaining := time.Until(grant.ExpiresAt)
	if remaining <= 0 || remaining > 120*time.Second+5*time.Second || len(grant.Token) > 128 {
		return ""
	}
	// Reject whitespace and control bytes before constructing an HTTP header.
	for _, ch := range grant.Token {
		if ch < '!' || ch > '~' {
			return ""
		}
	}
	return grant.Token
}
