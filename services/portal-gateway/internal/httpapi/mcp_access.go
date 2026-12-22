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
			mcpCommandUnavailable(w, r, command)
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
			mcpCommandUnavailable(w, r, command)
			return
		}
		writeMCPCommandResult(w, r, command, status, raw)
	}
}

// Only stable codes cross the trust boundary. Never copy upstream messages or details.
var campusBindMessages = map[string]string{
	"RATE_LIMITED":                 "操作过于频繁，请稍后再试。",
	"BIND_INVALID_INPUT":           "请填写有效的学号和校园账号密码。",
	"STORE_READ_FAILED":            "无法读取已有绑定，请稍后重试。",
	"IDS_LOGIN_FAILED":             "统一认证未完成，请稍后重试。",
	"IDS_PROTOCOL_ERROR":           "无法识别统一认证登录页，请联系维护人员。",
	"IDS_REDIRECT_FAILED":          "统一认证跳转异常，请联系维护人员。",
	"IDS_CAPTCHA_REQUIRED":         "统一认证需要验证码，请先在学校登录页完成验证。",
	"IDS_MFA_REQUIRED":             "统一认证需要二次验证，请先在学校登录页完成验证。",
	"IDS_INVALID_CREDENTIALS":      "学号或密码不正确，请核对学校统一认证的账号和密码后重试。",
	"IDS_ACCOUNT_LOCKED":           "校园账号已锁定，请先联系学校解锁。",
	"IDS_RATE_LIMITED":             "统一认证尝试过于频繁，请稍后再试。",
	"IDS_ACCESS_DENIED":            "统一认证拒绝访问，请联系学校确认访问限制。",
	"IDS_UPSTREAM_TIMEOUT":         "统一认证响应超时，请稍后查看绑定状态。",
	"IDS_UPSTREAM_UNAVAILABLE":     "统一认证暂时无法连接，请稍后再试。",
	"IDS_TLS_ERROR":                "无法验证统一认证的安全连接，请联系维护人员。",
	"IDS_RESULT_UNKNOWN":           "无法确认统一认证提交结果，请稍后查看绑定状态。",
	"JW_LOGIN_FAILED":              "教务登录未完成，请稍后重试。",
	"JW_PROTOCOL_ERROR":            "无法识别教务登录页面或参数，请联系维护人员。",
	"JW_CAPTCHA_REQUIRED":          "教务登录需要验证码，请先在教务系统完成验证。",
	"JW_INVALID_CREDENTIALS":       "教务系统提示账号或密码错误，请核对后重试。",
	"JW_UPSTREAM_TIMEOUT":          "教务系统响应超时，请稍后查看绑定状态。",
	"JW_UPSTREAM_UNAVAILABLE":      "教务系统暂时不可用，请稍后再试。",
	"JW_TLS_ERROR":                 "无法验证教务系统的安全连接，请联系维护人员。",
	"JW_REDIRECT_FAILED":           "未能完成教务系统登录跳转，请稍后重试。",
	"JW_RESULT_UNKNOWN":            "无法确认教务登录结果，请稍后查看绑定状态。",
	"JW_SESSION_INVALID":           "未能确认本人的教务登录状态，请重新登录。",
	"STORE_CONFLICT":               "绑定状态已变化，请刷新页面后重试。",
	"STORE_WRITE_FAILED":           "校园账号绑定保存失败，请稍后重试。",
	"STORE_VERIFY_FAILED":          "未能确认绑定是否已保存，请刷新页面查看绑定状态。",
	"BIND_FAILED":                  "校园账号绑定未完成，请稍后重试。若仍失败，请附上错误码反馈。",
	"GATEWAY_UPSTREAM_UNAVAILABLE": "校园账号绑定服务暂时不可用，请稍后刷新页面查看绑定状态。",
}

func mcpCommandUnavailable(w http.ResponseWriter, r *http.Request, command string) {
	if command == henubotmcp.CampusBindPath {
		writeCampusBindError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	mcpUnavailable(w, r)
}

func writeCampusBindError(w http.ResponseWriter, r *http.Request, status int, raw []byte) {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	// An internal auth error must not trigger a Portal login redirect.
	switch status {
	case http.StatusBadRequest, http.StatusConflict, http.StatusTooManyRequests, http.StatusUnprocessableEntity:
	default:
		if status < 500 || status >= 600 {
			status, raw = http.StatusServiceUnavailable, nil
		}
	}
	code := "BIND_FAILED"
	switch {
	case status == http.StatusTooManyRequests:
		code = "RATE_LIMITED"
	case json.Unmarshal(raw, &envelope) == nil && campusBindMessages[envelope.Error.Code] != "":
		code = envelope.Error.Code
	case status >= 500:
		code = "GATEWAY_UPSTREAM_UNAVAILABLE"
	}
	writeError(w, r, status, code, campusBindMessages[code])
}

func writeMCPCommandResult(w http.ResponseWriter, r *http.Request, command string, status int, raw []byte) {
	if command == henubotmcp.CampusBindPath && status != http.StatusOK {
		writeCampusBindError(w, r, status, raw)
		return
	}
	if status == http.StatusTooManyRequests {
		writeError(w, r, status, "MCP_COMMAND_REJECTED", "操作过于频繁，请稍后重试")
		return
	}
	if status == http.StatusBadRequest || status == http.StatusConflict {
		message := "操作未完成，请刷新页面后重试"
		if command == mcpTokensPath {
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
	mcpCommandUnavailable(w, r, command)
}

func mcpUnavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusServiceUnavailable, "MCP_SERVICE_UNAVAILABLE", "MCP 接入服务暂时不可用，请稍后重试")
}
