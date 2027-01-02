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

var (
	mcpTokenID               = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	campusBindRequestIDRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{3,119}$`)
)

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
	CampusAccount *mcpCampusState        `json:"campus_account"`
	Electricity   *mcpElectricitySummary `json:"electricity,omitempty"`
	Tokens        []mcpToken             `json:"tokens"`
	RecentCalls   []mcpCall              `json:"recent_calls"`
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
	var electricity *mcpElectricitySummary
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
	requests.Go(func() {
		status, raw, err := h.mcp.Do(r.Context(), http.MethodGet, henubotmcp.ElectricityPath, actor, nil)
		if err == nil && status == http.StatusOK {
			var parsed mcpElectricitySummary
			if json.Unmarshal(raw, &parsed) == nil {
				clean := sanitizeElectricitySummary(parsed)
				electricity = &clean
			}
		} else if err == nil && status == http.StatusNotFound {
			electricity = &mcpElectricitySummary{ProviderConfigured: false, AccountBound: false, Bound: false}
		}
	})
	requests.Wait()
	if !publicOK || !meOK {
		mcpUnavailable(w, r)
		return
	}
	if me.Electricity != nil {
		clean := sanitizeElectricitySummary(*me.Electricity)
		me.Electricity = &clean
	} else if electricity != nil {
		me.Electricity = electricity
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

type campusBindErrorSpec struct {
	DefaultStage  string
	DefaultReason string
	Retryable     bool
	Message       string
	ActionHint    string
}

type campusBindErrorResponse struct {
	Error          string `json:"error"`
	ErrorCode      string `json:"error_code"`
	Message        string `json:"message"`
	ActionHint     string `json:"action_hint"`
	Stage          string `json:"stage"`
	Reason         string `json:"reason"`
	DetailCode     string `json:"detail_code"`
	Retryable      bool   `json:"retryable"`
	RequestID      string `json:"request_id"`
	ReqID          string `json:"req_id,omitempty"`
	HTTPStatus     int    `json:"http_status"`
	RedirectReason string `json:"redirect_reason,omitempty"`
	FromHost       string `json:"from_host,omitempty"`
	ToHost         string `json:"to_host,omitempty"`
}

// Only closed-set contract codes and enums cross the trust boundary.
// Never copy upstream free-text messages, URLs, HTML, or PII.
var campusBindCatalog = map[string]campusBindErrorSpec{
	"RATE_LIMITED": {
		DefaultStage:  "request",
		DefaultReason: "rate_limited",
		Retryable:     true,
		Message:       "绑定尝试过于频繁，请稍后再试。",
		ActionHint:    "请等待片刻后再重新提交，避免短时间内连续尝试触发限流。",
	},
	"BIND_INVALID_INPUT": {
		DefaultStage:  "request",
		DefaultReason: "invalid_input",
		Retryable:     false,
		Message:       "请填写有效的学号和校园账号密码。",
		ActionHint:    "请检查学号和密码是否填写完整，并确认前后不含多余空格。",
	},
	"STORE_READ_FAILED": {
		DefaultStage:  "store_read",
		DefaultReason: "store_read_failed",
		Retryable:     true,
		Message:       "无法读取已有绑定记录，请稍后重试。",
		ActionHint:    "这是系统临时存储异常，请稍等片刻后重试；若反复出现请携带排查编号联系维护人员。",
	},
	"IDS_REDIRECT_FAILED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "redirect_blocked",
		Retryable:     true,
		Message:       "统一认证阶段出现未预期的跳转，已出于安全原因中止绑定。",
		ActionHint:    "请先在浏览器打开河大统一认证（ids.henu.edu.cn）检查是否存在弹窗、改密或安全提示；若正常可登录，请将排查编号反馈给维护人员。",
	},
	"IDS_LOGIN_FAILED": {
		DefaultStage:  "ids_login",
		DefaultReason: "unknown",
		Retryable:     true,
		Message:       "统一认证未能完成登录，请稍后重试。",
		ActionHint:    "请先确认能在浏览器正常打开并登录 ids.henu.edu.cn；如持续失败请携带排查编号联系维护人员。",
	},
	"IDS_PROTOCOL_ERROR": {
		DefaultStage:  "ids_form",
		DefaultReason: "form_changed",
		Retryable:     false,
		Message:       "未能识别统一认证登录表单或加密参数，学校页面可能已调整。",
		ActionHint:    "请将排查编号反馈给维护人员，以便适配最新的学校统一认证页面。",
	},
	"IDS_CAPTCHA_REQUIRED": {
		DefaultStage:  "ids_form",
		DefaultReason: "captcha_required",
		Retryable:     false,
		Message:       "统一认证当前需要图形或滑动验证码，暂无法自动完成登录。",
		ActionHint:    "请先在浏览器打开河大统一认证（ids.henu.edu.cn）完成一次正常登录，再返回此处重新绑定。",
	},
	"IDS_MFA_REQUIRED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "additional_verification_required",
		Retryable:     false,
		Message:       "统一认证需要额外身份验证（如二次认证、短信或扫码核验），暂无法自动完成。",
		ActionHint:    "请先在浏览器打开河大统一认证（ids.henu.edu.cn）完成安全验证，再返回此处重新绑定。",
	},
	"IDS_PASSWORD_CHANGE_REQUIRED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "password_change_required",
		Retryable:     false,
		Message:       "统一认证要求先修改密码（如弱密码、初始密码或密码已过期），暂无法自动绑定。",
		ActionHint:    "请先在浏览器打开河大统一认证（ids.henu.edu.cn）按提示完成密码修改，再使用新密码返回此处绑定。",
	},
	"IDS_SECURITY_ACTION_REQUIRED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "security_action_required",
		Retryable:     false,
		Message:       "统一认证跳转到了账号安全处理页面（如账号激活、安全中心或信息补全），暂无法自动完成。",
		ActionHint:    "请先在浏览器打开河大统一认证（ids.henu.edu.cn）按页面提示完成处理，再返回此处重新绑定。",
	},
	"IDS_INVALID_CREDENTIALS": {
		DefaultStage:  "ids_submit",
		DefaultReason: "invalid_credentials",
		Retryable:     false,
		Message:       "统一认证提示学号或密码错误，请核对后重试。",
		ActionHint:    "请确认输入的是河南大学统一身份认证（ids.henu.edu.cn）的学号与密码并注意大小写；若忘记密码请先在学校页面找回。",
	},
	"IDS_ACCOUNT_LOCKED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "account_locked",
		Retryable:     false,
		Message:       "校园账号已被锁定、冻结或禁用，暂无法完成绑定。",
		ActionHint:    "请等待自动解锁或前往河南大学统一认证（ids.henu.edu.cn）/联系学校信息化部门解除限制后再试。",
	},
	"IDS_RATE_LIMITED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "rate_limited",
		Retryable:     true,
		Message:       "学校统一认证提示操作过于频繁，请稍后再试。",
		ActionHint:    "请等待 1 至 3 分钟后再重试，避免短时间反复提交触发验证码或账号锁定。",
	},
	"IDS_ACCESS_DENIED": {
		DefaultStage:  "ids_submit",
		DefaultReason: "access_denied",
		Retryable:     true,
		Message:       "学校统一认证拒绝了本次访问请求。",
		ActionHint:    "请先确认能在浏览器正常登录 ids.henu.edu.cn 并核对学号密码；若持续出现请携带排查编号联系维护人员。",
	},
	"IDS_UPSTREAM_TIMEOUT": {
		DefaultStage:  "ids_submit",
		DefaultReason: "timeout",
		Retryable:     true,
		Message:       "连接学校统一认证响应超时，暂未拿到登录结果。",
		ActionHint:    "学校认证服务当前响应较慢，请稍等片刻后刷新绑定状态或重新尝试。",
	},
	"IDS_UPSTREAM_UNAVAILABLE": {
		DefaultStage:  "ids_login",
		DefaultReason: "upstream_unavailable",
		Retryable:     true,
		Message:       "学校统一认证服务暂时无法连接或正在维护。",
		ActionHint:    "请先确认 ids.henu.edu.cn 是否正在维护或网络拥堵，稍后再重新尝试绑定。",
	},
	"IDS_TLS_ERROR": {
		DefaultStage:  "ids_login",
		DefaultReason: "tls_error",
		Retryable:     true,
		Message:       "无法验证学校统一认证的安全连接证书，已中止登录。",
		ActionHint:    "请稍后重试；若持续出现请将排查编号反馈给维护人员检查学校证书状态。",
	},
	"IDS_RESULT_UNKNOWN": {
		DefaultStage:  "ids_submit",
		DefaultReason: "auth_state_unknown",
		Retryable:     true,
		Message:       "已提交统一认证请求，但无法确认本次登录结果。",
		ActionHint:    "请先刷新页面确认当前绑定状态；如未生效，请稍等片刻后重试一次。",
	},
	"JW_LOGIN_FAILED": {
		DefaultStage:  "jw_login",
		DefaultReason: "unknown",
		Retryable:     true,
		Message:       "教务系统登录未完成，请稍后重试。",
		ActionHint:    "请先确认能在浏览器正常访问教务系统（xk.henu.edu.cn），如仍失败请携带排查编号联系维护人员。",
	},
	"JW_PROTOCOL_ERROR": {
		DefaultStage:  "jw_parameters",
		DefaultReason: "protocol_error",
		Retryable:     false,
		Message:       "未能识别教务系统登录页面或动态加密参数。",
		ActionHint:    "教务系统页面可能已调整，请将排查编号反馈给维护人员。",
	},
	"JW_CAPTCHA_REQUIRED": {
		DefaultStage:  "jw_submit",
		DefaultReason: "captcha_required",
		Retryable:     false,
		Message:       "教务系统当前需要验证码，暂无法自动登录。",
		ActionHint:    "请先在浏览器打开教务系统（xk.henu.edu.cn）完成一次登录，再返回此处重试。",
	},
	"JW_INVALID_CREDENTIALS": {
		DefaultStage:  "jw_submit",
		DefaultReason: "invalid_credentials",
		Retryable:     false,
		Message:       "教务系统提示学号或密码错误，请核对后重试。",
		ActionHint:    "请核对学号与教务密码后重试，注意区分统一认证密码与教务独立密码。",
	},
	"JW_ACCOUNT_LOCKED": {
		DefaultStage:  "jw_submit",
		DefaultReason: "account_locked",
		Retryable:     false,
		Message:       "教务系统提示账号已锁定、冻结或禁用，暂无法完成绑定。",
		ActionHint:    "请先联系学校或教务处解除账号锁定，待可正常登录后再试。",
	},
	"JW_RATE_LIMITED": {
		DefaultStage:  "jw_submit",
		DefaultReason: "rate_limited",
		Retryable:     true,
		Message:       "教务系统提示操作过于频繁，请稍后再试。",
		ActionHint:    "请等待 1 至 3 分钟后再重新尝试绑定。",
	},
	"JW_ACCESS_DENIED": {
		DefaultStage:  "jw_submit",
		DefaultReason: "access_denied",
		Retryable:     true,
		Message:       "教务系统拒绝了本次访问请求。",
		ActionHint:    "请先确认能在浏览器正常进入 xk.henu.edu.cn，如持续失败请携带排查编号联系维护人员。",
	},
	"JW_UPSTREAM_TIMEOUT": {
		DefaultStage:  "jw_verify",
		DefaultReason: "timeout",
		Retryable:     true,
		Message:       "教务系统响应超时，暂未确认教务登录状态。",
		ActionHint:    "教务系统当前可能较拥堵，请稍后刷新查看绑定状态或重新尝试。",
	},
	"JW_UPSTREAM_UNAVAILABLE": {
		DefaultStage:  "jw_verify",
		DefaultReason: "upstream_unavailable",
		Retryable:     true,
		Message:       "教务系统（xk.henu.edu.cn）暂时不可用或正在维护。",
		ActionHint:    "请先确认教务系统是否正在维护或处于选课/查分高峰，稍后再重新尝试绑定。",
	},
	"JW_TLS_ERROR": {
		DefaultStage:  "jw_verify",
		DefaultReason: "tls_error",
		Retryable:     true,
		Message:       "无法验证教务系统的安全连接证书，已中止绑定。",
		ActionHint:    "请稍后重试；若持续出现请将排查编号反馈给维护人员。",
	},
	"JW_REDIRECT_FAILED": {
		DefaultStage:  "jw_redirect",
		DefaultReason: "redirect_blocked",
		Retryable:     true,
		Message:       "统一认证已通过，但跳转回教务系统（xk.henu.edu.cn）时未完成。",
		ActionHint:    "请稍后重试；若教务系统正值高峰或维护，可先在浏览器确认能否进入 xk.henu.edu.cn，必要时携带排查编号反馈给维护人员。",
	},
	"JW_RESULT_UNKNOWN": {
		DefaultStage:  "jw_submit",
		DefaultReason: "auth_state_unknown",
		Retryable:     true,
		Message:       "教务登录请求已提交，但暂时无法确认结果。",
		ActionHint:    "请稍后刷新页面查看绑定状态，如未生效再重试一次。",
	},
	"JW_SESSION_INVALID": {
		DefaultStage:  "jw_verify",
		DefaultReason: "session_invalid",
		Retryable:     true,
		Message:       "登录流程已返回，但未能核对本人的教务系统登录状态。",
		ActionHint:    "请先在浏览器通过河大统一认证进入教务系统（xk.henu.edu.cn）确认可正常访问，再返回此处重新绑定。",
	},
	"STORE_CONFLICT": {
		DefaultStage:  "store_write",
		DefaultReason: "account_changed",
		Retryable:     true,
		Message:       "绑定状态刚刚发生变化，本次保存未覆盖最新记录。",
		ActionHint:    "请刷新页面确认当前绑定状态后再试。",
	},
	"STORE_WRITE_FAILED": {
		DefaultStage:  "store_write",
		DefaultReason: "store_write_failed",
		Retryable:     true,
		Message:       "校园账号验证已通过，但保存绑定记录时失败。",
		ActionHint:    "请稍后重新点击绑定；若多次失败请携带排查编号联系维护人员。",
	},
	"STORE_VERIFY_FAILED": {
		DefaultStage:  "store_verify",
		DefaultReason: "store_verify_failed",
		Retryable:     true,
		Message:       "绑定记录已保存，但未能确认最新绑定状态。",
		ActionHint:    "请直接刷新页面确认是否已显示为“已绑定”，无需重复多次提交。",
	},
	"BIND_FAILED": {
		DefaultStage:  "unknown",
		DefaultReason: "unknown",
		Retryable:     true,
		Message:       "校园账号绑定未完成，请稍后重试。",
		ActionHint:    "请稍后再试；若反复出现，请携带排查编号联系维护人员排查。",
	},
	"GATEWAY_UPSTREAM_UNAVAILABLE": {
		DefaultStage:  "unknown",
		DefaultReason: "upstream_unavailable",
		Retryable:     true,
		Message:       "校园账号绑定服务暂时不可用，请稍后刷新页面查看绑定状态。",
		ActionHint:    "请稍等片刻后刷新页面或重新尝试；若持续不可用，请携带排查编号联系维护人员。",
	},
}

var campusBindStages = map[string]struct{}{
	"ids_form":      {},
	"ids_login":     {},
	"ids_submit":    {},
	"jw_login":      {},
	"jw_parameters": {},
	"jw_redirect":   {},
	"jw_submit":     {},
	"jw_verify":     {},
	"request":       {},
	"store_read":    {},
	"store_verify":  {},
	"store_write":   {},
	"unknown":       {},
}

var campusBindDetailReasons = map[string]struct{}{
	"access_denied":                    {},
	"account_changed":                  {},
	"account_locked":                   {},
	"additional_verification_required": {},
	"auth_state_unknown":               {},
	"captcha_required":                 {},
	"connection_error":                 {},
	"form_changed":                     {},
	"host_not_allowed":                 {},
	"invalid_credentials":              {},
	"invalid_input":                    {},
	"invalid_url":                      {},
	"method_replay":                    {},
	"missing_location":                 {},
	"password_change_required":         {},
	"port_not_allowed":                 {},
	"protocol_error":                   {},
	"rate_limited":                     {},
	"redirect_blocked":                 {},
	"redirect_loop":                    {},
	"scheme_not_allowed":               {},
	"security_action_required":         {},
	"session_invalid":                  {},
	"store_read_failed":                {},
	"store_verify_failed":              {},
	"store_write_failed":               {},
	"timeout":                          {},
	"tls_error":                        {},
	"too_many_redirects":               {},
	"unknown":                          {},
	"upstream_unavailable":             {},
	"userinfo_not_allowed":             {},
}

var campusBindRedirectReasons = map[string]struct{}{
	"host_not_allowed":     {},
	"invalid_url":          {},
	"method_replay":        {},
	"missing_location":     {},
	"port_not_allowed":     {},
	"redirect_loop":        {},
	"scheme_not_allowed":   {},
	"too_many_redirects":   {},
	"userinfo_not_allowed": {},
}

var campusBindHostLabels = map[string]struct{}{
	"external":   {},
	"henu_other": {},
	"ids":        {},
	"unknown":    {},
	"xk":         {},
	"yzsfz":      {},
	"zwyy":       {},
}

type upstreamBindFields struct {
	Code           string `json:"code"`
	ErrorCode      string `json:"error_code"`
	Stage          string `json:"stage"`
	Reason         string `json:"reason"`
	DetailCode     string `json:"detail_code"`
	Retryable      *bool  `json:"retryable"`
	RequestID      string `json:"request_id"`
	ReqID          string `json:"req_id"`
	HTTPStatus     *int   `json:"http_status"`
	RedirectReason string `json:"redirect_reason"`
	FromHost       string `json:"from_host"`
	ToHost         string `json:"to_host"`
}

func firstAllowed(allowlist map[string]struct{}, fallback string, candidates ...string) string {
	for _, value := range candidates {
		value = strings.TrimSpace(value)
		if _, ok := allowlist[value]; ok {
			return value
		}
	}
	return fallback
}

func isSafeBindRequestID(value string) bool {
	value = strings.TrimSpace(value)
	if !campusBindRequestIDRegex.MatchString(value) {
		return false
	}
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') {
			return true
		}
	}
	return false
}

func firstSafeRequestID(fallback string, candidates ...string) string {
	for _, value := range candidates {
		value = strings.TrimSpace(value)
		if isSafeBindRequestID(value) {
			return value
		}
	}
	return fallback
}

func firstValidHTTPStatus(fallback int, candidates ...*int) int {
	for _, value := range candidates {
		if value != nil && *value >= 100 && *value <= 599 {
			return *value
		}
	}
	return fallback
}

func firstBool(fallback bool, candidates ...*bool) bool {
	for _, value := range candidates {
		if value != nil {
			return *value
		}
	}
	return fallback
}

func firstTrimmed(candidates ...string) string {
	for _, value := range candidates {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func mcpCommandUnavailable(w http.ResponseWriter, r *http.Request, command string) {
	if command == henubotmcp.CampusBindPath {
		writeCampusBindError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	mcpUnavailable(w, r)
}

func writeCampusBindError(w http.ResponseWriter, r *http.Request, status int, raw []byte) {
	// An internal auth error must not trigger a Portal login redirect.
	switch status {
	case http.StatusBadRequest, http.StatusConflict, http.StatusTooManyRequests, http.StatusUnprocessableEntity:
	default:
		if status < 500 || status >= 600 {
			status, raw = http.StatusServiceUnavailable, nil
		}
	}

	var env struct {
		Error json.RawMessage `json:"error"`
		upstreamBindFields
	}
	var nested upstreamBindFields
	var flatError string
	parsed := len(raw) > 0 && json.Unmarshal(raw, &env) == nil
	if parsed && len(env.Error) > 0 {
		trimmed := bytes.TrimSpace(env.Error)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			_ = json.Unmarshal(trimmed, &nested)
		} else if len(trimmed) > 0 && trimmed[0] == '"' {
			_ = json.Unmarshal(trimmed, &flatError)
		}
	}

	candidate := firstTrimmed(nested.Code, nested.ErrorCode, env.ErrorCode, flatError)
	code := "BIND_FAILED"
	matchedUpstream := false
	switch {
	case status == http.StatusTooManyRequests:
		code = "RATE_LIMITED"
		matchedUpstream = parsed && (candidate == "" || candidate == "RATE_LIMITED")
	case parsed && candidate != "" && candidate != "GATEWAY_UPSTREAM_UNAVAILABLE":
		if _, ok := campusBindCatalog[candidate]; ok {
			code = candidate
			matchedUpstream = true
		} else if status >= 500 {
			code = "GATEWAY_UPSTREAM_UNAVAILABLE"
		}
	case status >= 500:
		code = "GATEWAY_UPSTREAM_UNAVAILABLE"
	}

	spec := campusBindCatalog[code]
	gatewayReqID := requestIDOf(w, r)
	resp := campusBindErrorResponse{
		Error:      code,
		ErrorCode:  code,
		Message:    spec.Message,
		ActionHint: spec.ActionHint,
		Stage:      spec.DefaultStage,
		Reason:     spec.DefaultReason,
		DetailCode: spec.DefaultReason,
		Retryable:  spec.Retryable,
		RequestID:  gatewayReqID,
		ReqID:      gatewayReqID,
		HTTPStatus: status,
	}

	if matchedUpstream {
		resp.Stage = firstAllowed(campusBindStages, spec.DefaultStage, nested.Stage, env.Stage)
		resp.Reason = firstAllowed(campusBindDetailReasons, spec.DefaultReason, nested.Reason, env.Reason)
		resp.DetailCode = firstAllowed(campusBindDetailReasons, resp.Reason, nested.DetailCode, env.DetailCode)
		resp.Retryable = firstBool(spec.Retryable, nested.Retryable, env.Retryable)
		resp.HTTPStatus = firstValidHTTPStatus(status, nested.HTTPStatus, env.HTTPStatus)
		resolvedReqID := firstSafeRequestID(gatewayReqID, nested.RequestID, nested.ReqID, env.RequestID, env.ReqID)
		resp.RequestID = resolvedReqID
		resp.ReqID = resolvedReqID
		resp.RedirectReason = firstAllowed(campusBindRedirectReasons, "", nested.RedirectReason, env.RedirectReason)
		resp.FromHost = firstAllowed(campusBindHostLabels, "", nested.FromHost, env.FromHost)
		resp.ToHost = firstAllowed(campusBindHostLabels, "", nested.ToHost, env.ToHost)
	}

	writeJSON(w, status, resp)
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
