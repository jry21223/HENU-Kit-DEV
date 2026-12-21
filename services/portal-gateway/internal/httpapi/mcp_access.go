package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"henukit.dev/portal-gateway/internal/henubotmcp"
	"henukit.dev/portal-gateway/internal/practice"
)

const (
	mcpPublicInfoPath = "/internal/portal/public-info"
	mcpMePath         = "/internal/portal/me"
	mcpUnbindPath     = "/internal/portal/campus-account/unbind"
	mcpTokensPath     = "/internal/portal/tokens"
	mcpRevokePath     = "/internal/portal/tokens/{token_id}/revoke"
)

var mcpTokenID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type mcpPublicLinks struct {
	LibraryURL string `json:"library_mcp_url"`
	KBURL      string `json:"kb_mcp_url"`
}

type mcpTool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type mcpPublicInfo struct {
	PublicURL          string    `json:"public_mcp_url"`
	PersonalURL        string    `json:"personal_mcp_url"`
	PublicTools        []mcpTool `json:"public_tools"`
	PersonalReadTools  []mcpTool `json:"personal_read_tools"`
	PersonalWriteTools []mcpTool `json:"personal_write_tools"`
}

type mcpCampusState struct {
	Bound    bool   `json:"bound"`
	Degraded bool   `json:"degraded"`
	Warning  string `json:"warning"`
}

type mcpToken struct {
	ID            string   `json:"token_id"`
	Label         string   `json:"label"`
	Prefix        string   `json:"token_prefix"`
	Scopes        []string `json:"scopes"`
	CreatedAt     string   `json:"created_at"`
	ExpiresAt     *string  `json:"expires_at"`
	LastUsedAt    *string  `json:"last_used_at"`
	RevokedAt     *string  `json:"revoked_at"`
	RevokedReason *string  `json:"revoked_reason"`
}

type mcpCall struct {
	ID            int     `json:"id"`
	TokenID       string  `json:"token_id"`
	TokenPrefix   string  `json:"token_prefix"`
	ToolName      string  `json:"tool_name"`
	RequiredScope string  `json:"required_scope"`
	OK            bool    `json:"ok"`
	ErrorCode     *string `json:"error_code"`
	LatencyMS     int     `json:"latency_ms"`
	CreatedAt     string  `json:"created_at"`
}

type mcpMe struct {
	User struct {
		ID          string `json:"user_id"`
		DisplayName string `json:"display_name"`
	} `json:"user"`
	CampusAccount *mcpCampusState `json:"campus_account"`
	Tokens        []mcpToken      `json:"tokens"`
	RecentCalls   []mcpCall       `json:"recent_calls"`
}

type mcpAvailability struct {
	Configured bool `json:"configured"`
	mcpPublicLinks
}

func (h *Handler) mcpAccess(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.mcpActor(w, r)
	if !ok {
		return
	}
	availability := mcpAvailability{Configured: h.mcp != nil, mcpPublicLinks: h.mcpPublicLinks}
	if !availability.Configured {
		writeJSON(w, http.StatusOK, availability)
		return
	}

	var public mcpPublicInfo
	var me mcpMe
	var publicOK, meOK bool
	var requests sync.WaitGroup
	requests.Go(func() {
		status, raw, err := h.mcp.Do(r.Context(), http.MethodGet, mcpPublicInfoPath, henubotmcp.Actor{}, nil)
		publicOK = err == nil && status == http.StatusOK && json.Unmarshal(raw, &public) == nil && public.PublicURL != "" && public.PersonalURL != ""
	})
	requests.Go(func() {
		status, raw, err := h.mcp.Do(r.Context(), http.MethodGet, mcpMePath, actor, nil)
		meOK = err == nil && status == http.StatusOK && json.Unmarshal(raw, &me) == nil && strings.EqualFold(me.User.ID, actor.UserID) && me.CampusAccount != nil
	})
	requests.Wait()
	if !publicOK || !meOK {
		mcpUnavailable(w, r)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		mcpAvailability
		mcpPublicInfo
		mcpMe
	}{availability, public, me})
}

func (h *Handler) mcpActor(w http.ResponseWriter, r *http.Request) (henubotmcp.Actor, bool) {
	setPrivateResponseHeaders(w)
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.Method == http.MethodPost && !h.sameOriginJSON(r) {
		writeError(w, r, http.StatusForbidden, "ORIGIN_REJECTED", "请在 HENU KIT 网站内重试")
		return henubotmcp.Actor{}, false
	}
	return h.mcpSessionActor(w, r)
}

func (h *Handler) sameOriginJSON(r *http.Request) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	site := r.Header.Get("Sec-Fetch-Site")
	return h.portalOrigin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == h.portalOrigin &&
		len(r.Header.Values("Sec-Fetch-Site")) <= 1 && (site == "" || site == "same-origin") &&
		len(r.Header.Values("Content-Type")) == 1 && err == nil && media == "application/json"
}

func (h *Handler) mcpSessionActor(w http.ResponseWriter, r *http.Request) (henubotmcp.Actor, bool) {
	value, err := h.readSession(r)
	if err != nil || !practice.ValidUUID(value.UserID) || strings.TrimSpace(value.UserID) != value.UserID || value.UserID == "00000000-0000-0000-0000-000000000000" {
		writeError(w, r, http.StatusUnauthorized, "LOGIN_REQUIRED", "请先登录 HENU KIT")
		return henubotmcp.Actor{}, false
	}
	return henubotmcp.Actor{UserID: value.UserID, DisplayName: value.DisplayName}, true
}

type mcpBindInput struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type mcpTokenInput struct {
	Label   string   `json:"label"`
	Scopes  []string `json:"scopes"`
	TTLDays int      `json:"ttl_days"`
}

func mcpCommandBody(w http.ResponseWriter, r *http.Request, path string) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || !utf8.Valid(raw) {
		return nil, false
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 && (path == mcpUnbindPath || path == mcpRevokePath) {
		raw = []byte(`{}`)
	}
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input any
	switch path {
	case henubotmcp.CampusBindPath:
		var bind mcpBindInput
		if decoder.Decode(&bind) != nil || !mcpTextLength(strings.TrimSpace(bind.Username), 128) || !mcpTextLength(bind.Password, 1024) {
			return nil, false
		}
		input = bind
	case mcpTokensPath:
		var token mcpTokenInput
		if decoder.Decode(&token) != nil || !mcpTextLength(strings.TrimSpace(token.Label), 80) || (token.TTLDays != 0 && (token.TTLDays < 1 || token.TTLDays > 90)) || !mcpValidScopes(token.Scopes) {
			return nil, false
		}
		input = token
	default:
		var empty struct{}
		if decoder.Decode(&empty) != nil {
			return nil, false
		}
		input = empty
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, false
	}
	body, err := json.Marshal(input)
	return body, err == nil
}

func mcpTextLength(text string, limit int) bool {
	return text != "" && utf8.RuneCountInString(text) <= limit
}

func mcpValidScopes(scopes []string) bool {
	if len(scopes) < 1 || len(scopes) > 2 || (len(scopes) == 2 && scopes[0] == scopes[1]) {
		return false
	}
	for _, scope := range scopes {
		if scope != "campus:read" && scope != "campus:write" {
			return false
		}
	}
	return true
}

func (h *Handler) mcpCommand(command string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.mcpActor(w, r)
		if !ok {
			return
		}
		if h.mcp == nil {
			mcpUnavailable(w, r)
			return
		}
		path := command
		if command == mcpRevokePath {
			id := chi.URLParam(r, "token_id")
			if !mcpTokenID.MatchString(id) {
				writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "令牌编号无效，请刷新页面后重试")
				return
			}
			path = mcpTokensPath + "/" + id + "/revoke"
		}
		body, ok := mcpCommandBody(w, r, command)
		if !ok {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请检查填写内容后重试")
			return
		}
		status, raw, err := h.mcp.Do(r.Context(), http.MethodPost, path, actor, body)
		if err != nil {
			mcpUnavailable(w, r)
			return
		}
		writeMCPCommandResult(w, r, command, status, raw)
	}
}

func writeMCPCommandResult(w http.ResponseWriter, r *http.Request, command string, status int, raw []byte) {
	if status == http.StatusTooManyRequests {
		writeError(w, r, status, "MCP_COMMAND_REJECTED", "操作过于频繁，请稍后重试")
		return
	}
	if status == http.StatusBadRequest || status == http.StatusConflict {
		message := "操作未完成，请刷新页面后重试"
		switch command {
		case henubotmcp.CampusBindPath:
			message = "绑定未完成，请核对学号和校园账号密码后重试"
		case mcpTokensPath:
			message = "令牌创建未完成，请检查填写内容或吊销不再使用的令牌后重试"
		}
		writeError(w, r, status, "MCP_COMMAND_REJECTED", message)
		return
	}
	if command == mcpRevokePath && status == http.StatusNotFound {
		writeError(w, r, status, "NOT_FOUND", "令牌不存在，请刷新页面")
		return
	}
	// Explicit response shapes keep owner-only fields out of the browser;
	// plaintext is included solely in the successful token creation response.
	switch command {
	case mcpTokensPath:
		var result struct {
			Token     mcpToken `json:"token"`
			Plaintext string   `json:"plaintext_token"`
		}
		if status == http.StatusCreated && json.Unmarshal(raw, &result) == nil && mcpTokenID.MatchString(result.Token.ID) && strings.HasPrefix(result.Plaintext, "hb_pat_") {
			writeJSON(w, status, result)
			return
		}
	case mcpRevokePath:
		var result struct {
			Revoked bool     `json:"revoked"`
			Token   mcpToken `json:"token"`
		}
		if status == http.StatusOK && json.Unmarshal(raw, &result) == nil && result.Revoked && result.Token.ID == chi.URLParam(r, "token_id") {
			writeJSON(w, status, result)
			return
		}
	default:
		var result struct {
			CampusAccount *mcpCampusState `json:"campus_account"`
		}
		if status == http.StatusOK && json.Unmarshal(raw, &result) == nil && result.CampusAccount != nil {
			writeJSON(w, status, result)
			return
		}
	}
	mcpUnavailable(w, r)
}

func mcpUnavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusServiceUnavailable, "MCP_SERVICE_UNAVAILABLE", "MCP 接入服务暂时不可用，请稍后重试")
}
