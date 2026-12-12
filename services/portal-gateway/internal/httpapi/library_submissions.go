package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

const maxLibrarySubmissionBodyBytes = 64 << 10

var errLibrarySubmissionBodyTooLarge = errors.New("library submission body exceeds gateway cap")

func (h *Handler) libraryLeaderboard(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "贡献排行榜暂时无法加载，请稍后重试。")
		return
	}
	actorUserID := ""
	if value, err := h.readSession(r); err == nil && librarydownload.ValidCanonicalUUID(value.UserID) {
		actorUserID = value.UserID
	}
	data, err := h.libraryDownloads.Leaderboard(r.Context(), actorUserID, requestIDOf(w, r))
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "贡献排行榜暂时无法加载，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) createLibrarySubmissionUploadIntent(w http.ResponseWriter, r *http.Request) {
	setLibrarySubmissionResponseHeaders(w)
	actorUserID, ok := h.requireLibrarySubmissionActor(w, r)
	if !ok {
		return
	}
	idempotencyKey, ok := requireLibrarySubmissionIdempotencyKey(w, r)
	if !ok {
		return
	}
	raw, ok := readLibrarySubmissionJSONBody(w, r)
	if !ok {
		return
	}
	data, err := h.libraryDownloads.CreateSubmissionUploadIntent(r.Context(), actorUserID, requestIDOf(w, r), idempotencyKey, raw)
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "资料投稿服务暂时不可用，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) finalizeLibrarySubmission(w http.ResponseWriter, r *http.Request) {
	setLibrarySubmissionResponseHeaders(w)
	actorUserID, ok := h.requireLibrarySubmissionActor(w, r)
	if !ok {
		return
	}
	submissionID := chi.URLParam(r, "id")
	if !librarydownload.ValidCanonicalUUID(submissionID) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新页面后重试。")
		return
	}
	idempotencyKey, ok := requireLibrarySubmissionIdempotencyKey(w, r)
	if !ok {
		return
	}
	raw, ok := readLibrarySubmissionJSONBody(w, r)
	if !ok {
		return
	}
	data, err := h.libraryDownloads.FinalizeSubmission(r.Context(), actorUserID, submissionID, requestIDOf(w, r), idempotencyKey, raw)
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "资料投稿服务暂时不可用，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) listMyLibrarySubmissions(w http.ResponseWriter, r *http.Request) {
	setLibrarySubmissionResponseHeaders(w)
	actorUserID, ok := h.requireLibrarySubmissionActor(w, r)
	if !ok {
		return
	}
	data, err := h.libraryDownloads.ListMySubmissions(r.Context(), actorUserID, requestIDOf(w, r))
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "资料投稿记录暂时无法加载，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) withdrawLibrarySubmission(w http.ResponseWriter, r *http.Request) {
	setLibrarySubmissionResponseHeaders(w)
	actorUserID, ok := h.requireLibrarySubmissionActor(w, r)
	if !ok {
		return
	}
	submissionID := chi.URLParam(r, "id")
	if !librarydownload.ValidCanonicalUUID(submissionID) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新页面后重试。")
		return
	}
	idempotencyKey, ok := requireLibrarySubmissionIdempotencyKey(w, r)
	if !ok {
		return
	}
	raw, ok := readLibrarySubmissionJSONBody(w, r)
	if !ok {
		return
	}
	data, err := h.libraryDownloads.WithdrawSubmission(r.Context(), actorUserID, submissionID, requestIDOf(w, r), idempotencyKey, raw)
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "资料投稿服务暂时不可用，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) libraryNotFound(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	writeError(w, r, http.StatusNotFound, "NOT_FOUND", "请求的资料库接口不存在。")
}

func setLibrarySubmissionResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func (h *Handler) requireLibrarySubmissionActor(w http.ResponseWriter, r *http.Request) (string, bool) {
	value, err := h.readSession(r)
	if err != nil || !librarydownload.ValidCanonicalUUID(value.UserID) {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return "", false
	}
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料投稿服务暂时不可用，请稍后重试。")
		return "", false
	}
	if _, present := r.Header[http.CanonicalHeaderKey(companionHeader)]; present && !h.validCompanion(r, value) {
		writeError(w, r, http.StatusForbidden, "COMPANION_EXPIRED", "账号或投稿授权已变化，请重新打开投稿页并确认。")
		return "", false
	}
	return value.UserID, true
}

func requireLibrarySubmissionIdempotencyKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !librarydownload.ValidIdempotencyKey(key) {
		writeError(w, r, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求缺少有效的幂等标识，请刷新页面后重试。")
		return "", false
	}
	return key, true
}

func readLibrarySubmissionJSONBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := readBoundedJSONObject(r, maxLibrarySubmissionBodyBytes)
	if err != nil {
		if errors.Is(err, errLibrarySubmissionBodyTooLarge) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "请求内容过大，请检查表单内容后重试。")
			return nil, false
		}
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容格式无效，请检查后重试。")
		return nil, false
	}
	return raw, true
}

func readBoundedJSONObject(r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil {
		return nil, errors.New("request body is required")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, errors.New("failed to read request body")
	}
	if int64(len(raw)) > limit {
		return nil, errLibrarySubmissionBodyTooLarge
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("request body must be a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	var obj map[string]json.RawMessage
	if err := decoder.Decode(&obj); err != nil {
		return nil, errors.New("invalid JSON object")
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing JSON")
	}
	return raw, nil
}

func (h *Handler) writeLibrarySubmissionFailure(w http.ResponseWriter, r *http.Request, err error, unavailableMessage string) {
	var upstream *librarydownload.UpstreamError
	switch {
	case errors.As(err, &upstream):
		if upstream.StatusCode == http.StatusTooManyRequests && upstream.RetryAfter != "" {
			w.Header().Set("Retry-After", upstream.RetryAfter)
		}
		code := upstream.Code
		message := upstream.Message
		if code == "" {
			switch upstream.StatusCode {
			case http.StatusBadRequest:
				code = "INVALID_REQUEST"
			case http.StatusNotFound:
				code = "SUBMISSION_NOT_FOUND"
			case http.StatusConflict:
				code = "SUBMISSION_CONFLICT"
			case http.StatusTooManyRequests:
				code = "SUBMISSION_RATE_LIMITED"
			}
		}
		if message == "" {
			switch upstream.StatusCode {
			case http.StatusBadRequest:
				message = "请求内容无效，请检查后重试。"
			case http.StatusNotFound:
				message = "未找到对应的投稿记录。"
			case http.StatusConflict:
				message = "投稿状态或版本已更新，请刷新后重试。"
			case http.StatusTooManyRequests:
				message = "请求过于频繁，请稍后再试。"
			}
		}
		writeError(w, r, upstream.StatusCode, code, message)
	case errors.Is(err, librarydownload.ErrInvalid):
		writeError(w, r, http.StatusBadGateway, "LIBRARY_INVALID_RESPONSE", unavailableMessage)
	case errors.Is(err, librarydownload.ErrBadRequest):
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效，请检查后重试。")
	default:
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", unavailableMessage)
	}
}
