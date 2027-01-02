package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"henukit.dev/portal-gateway/internal/henubotmcp"
)

const (
	maxElectricityCatalogItems = 500
	maxElectricityCandidates   = 6
)

var (
	electricityCatalogIDRegex = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	electricityCatalogLevels  = map[string]struct{}{
		"campus":   {},
		"building": {},
		"floor":    {},
		"room":     {},
	}
	electricityMeterKinds = map[string]string{
		"lighting": "照明表",
		"aircon":   "空调表",
		"unknown":  "表型待确认",
	}
)

type mcpElectricityMeter struct {
	Meter string `json:"meter"`
	Label string `json:"label"`
}

type mcpElectricitySummary struct {
	ProviderConfigured bool                  `json:"provider_configured"`
	AccountBound       bool                  `json:"account_bound"`
	Bound              bool                  `json:"bound"`
	Campus             string                `json:"campus,omitempty"`
	Building           string                `json:"building,omitempty"`
	Floor              string                `json:"floor,omitempty"`
	Room               string                `json:"room,omitempty"`
	DormLabel          string                `json:"dorm_label,omitempty"`
	Meters             []mcpElectricityMeter `json:"meters,omitempty"`
	BoundAt            string                `json:"bound_at,omitempty"`
}

type mcpElectricityCatalogItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type mcpElectricityCatalogResponse struct {
	Level    string                      `json:"level"`
	Items    []mcpElectricityCatalogItem `json:"items"`
	CachedAt string                      `json:"cached_at,omitempty"`
}

type mcpElectricityBindInput struct {
	AreaID  string `json:"area_id"`
	BuildID string `json:"build_id"`
	LevelID string `json:"level_id"`
	Room    string `json:"room"`
}

type mcpElectricityCandidate struct {
	Campus   string `json:"campus"`
	Building string `json:"building"`
	Floor    string `json:"floor,omitempty"`
	Room     string `json:"room"`
}

type electricityErrorSpec struct {
	HTTPStatus int
	Retryable  bool
	Message    string
	ActionHint string
}

type electricityErrorResponse struct {
	Error      string                    `json:"error"`
	ErrorCode  string                    `json:"error_code"`
	Message    string                    `json:"message"`
	ActionHint string                    `json:"action_hint"`
	Retryable  bool                      `json:"retryable"`
	RequestID  string                    `json:"request_id"`
	HTTPStatus int                       `json:"http_status"`
	Candidates []mcpElectricityCandidate `json:"candidates,omitempty"`
}

// Closed-set error catalog for dormitory electricity binding.
// Never pass upstream free-text messages, URLs, HTML, credentials, or roomverify values to browsers.
var electricityErrorCatalog = map[string]electricityErrorSpec{
	"INVALID_REQUEST": {
		HTTPStatus: http.StatusBadRequest,
		Retryable:  false,
		Message:    "请检查校区、楼栋、楼层和房号选择后重试。",
		ActionHint: "请按顺序重新选择校区、楼栋、楼层和房间后再提交。",
	},
	"ACCOUNT_UNBOUND": {
		HTTPStatus: http.StatusConflict,
		Retryable:  false,
		Message:    "请先完成校园账号绑定，再绑定宿舍电表。",
		ActionHint: "请先在上方“校园账号绑定”完成绑定，再回来选择宿舍。",
	},
	"ELECTRICITY_ROOM_AMBIGUOUS": {
		HTTPStatus: http.StatusConflict,
		Retryable:  false,
		Message:    "该房号对应多个楼层或表项，请补充楼层后重试。",
		ActionHint: "请参考下列候选项核对楼层后重新选择。",
	},
	"ELECTRICITY_ROOM_NOT_FOUND": {
		HTTPStatus: http.StatusUnprocessableEntity,
		Retryable:  false,
		Message:    "房间目录中未找到对应宿舍，请重新选择。",
		ActionHint: "请刷新楼层与房间列表后重新选择。",
	},
	"ELECTRICITY_METER_TYPE_UNKNOWN": {
		HTTPStatus: http.StatusUnprocessableEntity,
		Retryable:  false,
		Message:    "该楼栋暂无法区分空调表与照明表，本次绑定未完成。",
		ActionHint: "请核对楼栋或去掉表型选项后按单表重新绑定。",
	},
	"ELECTRICITY_VERIFY_FAILED": {
		HTTPStatus: http.StatusUnprocessableEntity,
		Retryable:  true,
		Message:    "暂未能确认该宿舍电表可用，请核对房号或稍后重试。",
		ActionHint: "请确认所选房间正确后重试一次；若仍失败请稍后再试。",
	},
	"RATE_LIMITED": {
		HTTPStatus: http.StatusTooManyRequests,
		Retryable:  true,
		Message:    "操作过于频繁，请等待片刻后再试。",
		ActionHint: "请稍等一会儿再重新查询或绑定。",
	},
	"ELECTRICITY_BUSY": {
		HTTPStatus: http.StatusTooManyRequests,
		Retryable:  true,
		Message:    "电表查询通道正忙，请稍后重试。",
		ActionHint: "当前查询较多，请等待几秒后重试。",
	},
	"ELECTRICITY_NOT_CONFIGURED": {
		HTTPStatus: http.StatusServiceUnavailable,
		Retryable:  false,
		Message:    "宿舍电表查询暂未开通，不影响其他校园功能。",
		ActionHint: "待电表查询开通后即可在此处绑定宿舍。",
	},
	"ELECTRICITY_SESSION_EXPIRED": {
		HTTPStatus: http.StatusServiceUnavailable,
		Retryable:  true,
		Message:    "电表查询通道正在维护，无需重新绑定校园账号。",
		ActionHint: "你的校园账号绑定不受影响，请稍后再回来重试。",
	},
	"ELECTRICITY_ACCESS_DENIED": {
		HTTPStatus: http.StatusServiceUnavailable,
		Retryable:  true,
		Message:    "电表查询平台暂未开放选房或查询额度已受限，请稍后再试。",
		ActionHint: "无需重新绑定校园账号，请稍等片刻后重试。",
	},
	"GATEWAY_UPSTREAM_UNAVAILABLE": {
		HTTPStatus: http.StatusServiceUnavailable,
		Retryable:  true,
		Message:    "宿舍电表服务暂时不可用，请稍后重试。",
		ActionHint: "请稍后刷新页面或重新尝试；校园账号和其他功能可正常使用。",
	},
}

func cleanElectricityText(value string, maxRunes int) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || !utf8.ValidString(trimmed) || utf8.RuneCountInString(trimmed) > maxRunes {
		return ""
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			return ""
		}
	}
	return trimmed
}

func sanitizeElectricitySummary(raw mcpElectricitySummary) mcpElectricitySummary {
	out := mcpElectricitySummary{
		ProviderConfigured: raw.ProviderConfigured,
		AccountBound:       raw.AccountBound,
		Bound:              raw.ProviderConfigured && raw.AccountBound && raw.Bound,
	}
	if !out.Bound {
		return out
	}
	out.Campus = cleanElectricityText(raw.Campus, 64)
	out.Building = cleanElectricityText(raw.Building, 96)
	out.Floor = cleanElectricityText(raw.Floor, 32)
	out.Room = cleanElectricityText(raw.Room, 64)
	out.DormLabel = cleanElectricityText(raw.DormLabel, 160)
	out.BoundAt = cleanElectricityText(raw.BoundAt, 64)
	if len(raw.Meters) > 0 {
		meters := make([]mcpElectricityMeter, 0, min(len(raw.Meters), 2))
		for _, m := range raw.Meters {
			defaultLabel, ok := electricityMeterKinds[m.Meter]
			if !ok {
				continue
			}
			label := cleanElectricityText(m.Label, 24)
			if label == "" {
				label = defaultLabel
			}
			meters = append(meters, mcpElectricityMeter{Meter: m.Meter, Label: label})
			if len(meters) == 2 {
				break
			}
		}
		out.Meters = meters
	}
	return out
}

func sanitizeElectricityCatalog(wantLevel string, raw mcpElectricityCatalogResponse) (mcpElectricityCatalogResponse, bool) {
	if _, ok := electricityCatalogLevels[wantLevel]; !ok {
		return mcpElectricityCatalogResponse{}, false
	}
	if raw.Level != "" && raw.Level != wantLevel {
		return mcpElectricityCatalogResponse{}, false
	}
	items := make([]mcpElectricityCatalogItem, 0, min(len(raw.Items), maxElectricityCatalogItems))
	for _, item := range raw.Items {
		id := strings.TrimSpace(item.ID)
		name := cleanElectricityText(item.Name, 96)
		if !electricityCatalogIDRegex.MatchString(id) || name == "" {
			continue
		}
		items = append(items, mcpElectricityCatalogItem{ID: id, Name: name})
		if len(items) == maxElectricityCatalogItems {
			break
		}
	}
	return mcpElectricityCatalogResponse{
		Level:    wantLevel,
		Items:    items,
		CachedAt: cleanElectricityText(raw.CachedAt, 64),
	}, true
}

func sanitizeElectricityCandidates(raw []mcpElectricityCandidate) []mcpElectricityCandidate {
	if len(raw) == 0 {
		return nil
	}
	out := make([]mcpElectricityCandidate, 0, min(len(raw), maxElectricityCandidates))
	for _, item := range raw {
		campus := cleanElectricityText(item.Campus, 64)
		building := cleanElectricityText(item.Building, 96)
		room := cleanElectricityText(item.Room, 64)
		if campus == "" || building == "" || room == "" {
			continue
		}
		out = append(out, mcpElectricityCandidate{
			Campus:   campus,
			Building: building,
			Floor:    cleanElectricityText(item.Floor, 32),
			Room:     room,
		})
		if len(out) == maxElectricityCandidates {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func writeElectricityError(w http.ResponseWriter, r *http.Request, status int, raw []byte) {
	// Never let an internal auth failure (401/403) look like a Portal session expiry.
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
	default:
		if status < 500 || status >= 600 {
			status, raw = http.StatusServiceUnavailable, nil
		}
	}

	var env struct {
		Error json.RawMessage `json:"error"`
		Code  string          `json:"code"`
		// Support flat error_code as well.
		ErrorCode  string                    `json:"error_code"`
		Candidates []mcpElectricityCandidate `json:"candidates"`
	}
	var nested struct {
		Code       string                    `json:"code"`
		ErrorCode  string                    `json:"error_code"`
		Candidates []mcpElectricityCandidate `json:"candidates"`
	}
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

	candidate := firstTrimmed(nested.Code, nested.ErrorCode, env.Code, env.ErrorCode, flatError)
	code := "GATEWAY_UPSTREAM_UNAVAILABLE"
	switch {
	case candidate != "":
		if _, ok := electricityErrorCatalog[candidate]; ok {
			code = candidate
		} else if status == http.StatusTooManyRequests {
			code = "RATE_LIMITED"
		} else if status == http.StatusNotFound {
			code = "ELECTRICITY_NOT_CONFIGURED"
		} else if status == http.StatusBadRequest {
			code = "INVALID_REQUEST"
		}
	case status == http.StatusTooManyRequests:
		code = "RATE_LIMITED"
	case status == http.StatusNotFound:
		// Pre-PR-1 henubot has no /internal/portal/electricity/* routes.
		code = "ELECTRICITY_NOT_CONFIGURED"
	case status == http.StatusBadRequest:
		code = "INVALID_REQUEST"
	}

	spec := electricityErrorCatalog[code]
	outStatus := spec.HTTPStatus
	if status == http.StatusTooManyRequests && code == "ELECTRICITY_BUSY" {
		outStatus = http.StatusTooManyRequests
	} else if status == http.StatusServiceUnavailable && code == "ELECTRICITY_BUSY" {
		outStatus = http.StatusServiceUnavailable
	} else if status == http.StatusNotFound && code == "ELECTRICITY_ROOM_NOT_FOUND" {
		outStatus = http.StatusNotFound
	}

	resp := electricityErrorResponse{
		Error:      code,
		ErrorCode:  code,
		Message:    spec.Message,
		ActionHint: spec.ActionHint,
		Retryable:  spec.Retryable,
		RequestID:  requestIDOf(w, r),
		HTTPStatus: outStatus,
	}
	if code == "ELECTRICITY_ROOM_AMBIGUOUS" && parsed {
		if len(nested.Candidates) > 0 {
			resp.Candidates = sanitizeElectricityCandidates(nested.Candidates)
		} else {
			resp.Candidates = sanitizeElectricityCandidates(env.Candidates)
		}
	}
	writeJSON(w, outStatus, resp)
}

func (h *Handler) mcpElectricityGet(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.mcpActor(w, r)
	if !ok {
		return
	}
	if h.mcp == nil {
		writeJSON(w, http.StatusOK, mcpElectricitySummary{
			ProviderConfigured: false,
			AccountBound:       false,
			Bound:              false,
		})
		return
	}
	status, raw, err := h.mcp.Do(r.Context(), http.MethodGet, henubotmcp.ElectricityPath, actor, nil)
	if err != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	if status == http.StatusNotFound {
		// Smooth degradation when PR 1 routes are not yet deployed on henubot.
		writeJSON(w, http.StatusOK, mcpElectricitySummary{
			ProviderConfigured: false,
			AccountBound:       false,
			Bound:              false,
		})
		return
	}
	if status != http.StatusOK {
		writeElectricityError(w, r, status, raw)
		return
	}
	var payload mcpElectricitySummary
	if json.Unmarshal(raw, &payload) != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	writeJSON(w, http.StatusOK, sanitizeElectricitySummary(payload))
}

func buildElectricityCatalogQuery(query url.Values) (string, string, bool) {
	for key, values := range query {
		if len(values) != 1 {
			return "", "", false
		}
		switch key {
		case "level", "area_id", "build_id", "level_id":
		default:
			return "", "", false
		}
	}
	level := strings.TrimSpace(query.Get("level"))
	if _, ok := electricityCatalogLevels[level]; !ok {
		return "", "", false
	}
	areaID := strings.TrimSpace(query.Get("area_id"))
	buildID := strings.TrimSpace(query.Get("build_id"))
	levelID := strings.TrimSpace(query.Get("level_id"))

	validID := func(v string) bool { return electricityCatalogIDRegex.MatchString(v) }
	out := url.Values{}
	out.Set("level", level)

	switch level {
	case "campus":
		if areaID != "" || buildID != "" || levelID != "" {
			return "", "", false
		}
	case "building":
		if !validID(areaID) || buildID != "" || levelID != "" {
			return "", "", false
		}
		out.Set("area_id", areaID)
	case "floor":
		if !validID(areaID) || !validID(buildID) || levelID != "" {
			return "", "", false
		}
		out.Set("area_id", areaID)
		out.Set("build_id", buildID)
	case "room":
		if !validID(areaID) || !validID(buildID) || !validID(levelID) {
			return "", "", false
		}
		out.Set("area_id", areaID)
		out.Set("build_id", buildID)
		out.Set("level_id", levelID)
	}
	return level, out.Encode(), true
}

func (h *Handler) mcpElectricityCatalog(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.mcpActor(w, r)
	if !ok {
		return
	}
	level, encoded, valid := buildElectricityCatalogQuery(r.URL.Query())
	if !valid {
		writeElectricityError(w, r, http.StatusBadRequest, []byte(`{"error":"INVALID_REQUEST"}`))
		return
	}
	if h.mcp == nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, []byte(`{"error":"ELECTRICITY_NOT_CONFIGURED"}`))
		return
	}
	status, raw, err := h.mcp.Do(r.Context(), http.MethodGet, henubotmcp.ElectricityCatalogPath+"?"+encoded, actor, nil)
	if err != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	if status != http.StatusOK {
		writeElectricityError(w, r, status, raw)
		return
	}
	var payload mcpElectricityCatalogResponse
	if json.Unmarshal(raw, &payload) != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	clean, ok := sanitizeElectricityCatalog(level, payload)
	if !ok {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	writeJSON(w, http.StatusOK, clean)
}

func parseElectricityBindBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || !utf8.Valid(raw) {
		return nil, false
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var input mcpElectricityBindInput
	if decoder.Decode(&input) != nil {
		return nil, false
	}
	if decoder.Decode(new(any)) != io.EOF {
		return nil, false
	}
	input.AreaID = strings.TrimSpace(input.AreaID)
	input.BuildID = strings.TrimSpace(input.BuildID)
	input.LevelID = strings.TrimSpace(input.LevelID)
	input.Room = cleanElectricityText(input.Room, 64)
	if !electricityCatalogIDRegex.MatchString(input.AreaID) ||
		!electricityCatalogIDRegex.MatchString(input.BuildID) ||
		!electricityCatalogIDRegex.MatchString(input.LevelID) ||
		input.Room == "" {
		return nil, false
	}
	encoded, err := json.Marshal(input)
	return encoded, err == nil
}

func (h *Handler) mcpElectricityBind(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.mcpActor(w, r)
	if !ok {
		return
	}
	body, valid := parseElectricityBindBody(w, r)
	if !valid {
		writeElectricityError(w, r, http.StatusBadRequest, []byte(`{"error":"INVALID_REQUEST"}`))
		return
	}
	if h.mcp == nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, []byte(`{"error":"ELECTRICITY_NOT_CONFIGURED"}`))
		return
	}
	status, raw, err := h.mcp.Do(r.Context(), http.MethodPost, henubotmcp.ElectricityBindPath, actor, body)
	if err != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	if status != http.StatusOK {
		writeElectricityError(w, r, status, raw)
		return
	}
	var result struct {
		Electricity *mcpElectricitySummary `json:"electricity"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Electricity == nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Electricity mcpElectricitySummary `json:"electricity"`
		Message     string                `json:"message"`
	}{
		Electricity: sanitizeElectricitySummary(*result.Electricity),
		Message:     "宿舍电表已绑定。",
	})
}

func (h *Handler) mcpElectricityUnbind(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.mcpActor(w, r)
	if !ok {
		return
	}
	rawBody, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil || !utf8.Valid(rawBody) {
		writeElectricityError(w, r, http.StatusBadRequest, []byte(`{"error":"INVALID_REQUEST"}`))
		return
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		trimmed = []byte(`{}`)
	}
	if trimmed[0] != '{' {
		writeElectricityError(w, r, http.StatusBadRequest, []byte(`{"error":"INVALID_REQUEST"}`))
		return
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var empty struct{}
	if decoder.Decode(&empty) != nil || decoder.Decode(new(any)) != io.EOF {
		writeElectricityError(w, r, http.StatusBadRequest, []byte(`{"error":"INVALID_REQUEST"}`))
		return
	}
	if h.mcp == nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, []byte(`{"error":"ELECTRICITY_NOT_CONFIGURED"}`))
		return
	}
	status, raw, err := h.mcp.Do(r.Context(), http.MethodPost, henubotmcp.ElectricityUnbindPath, actor, []byte(`{}`))
	if err != nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	if status != http.StatusOK {
		writeElectricityError(w, r, status, raw)
		return
	}
	var result struct {
		Electricity *mcpElectricitySummary `json:"electricity"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Electricity == nil {
		writeElectricityError(w, r, http.StatusServiceUnavailable, nil)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Electricity mcpElectricitySummary `json:"electricity"`
	}{
		Electricity: sanitizeElectricitySummary(*result.Electricity),
	})
}
