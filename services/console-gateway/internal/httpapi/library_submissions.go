package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	libraryapi "henukit.dev/console-gateway/internal/library"
)

const maxConsoleLibraryBodyBytes = 64 << 10

var allowedConsoleSubmissionStatuses = map[string]bool{
	"uploading":      true,
	"pending_review": true,
	"pr_creating":    true,
	"pr_open":        true,
	"published":      true,
	"rejected":       true,
	"withdrawn":      true,
	"pr_failed":      true,
}

var errConsoleLibraryBodyTooLarge = errors.New("console library request body exceeds limit")

func (h *Handler) listLibrarySubmissions(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	statusFilter, limit, valid := parseLibrarySubmissionListQuery(request)
	if !valid {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿筛选参数无效，请检查后重试。")
		return
	}
	data, err := h.library.ListSubmissions(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, statusFilter, limit)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) getLibrarySubmission(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	submissionID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(submissionID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新后重试。")
		return
	}
	data, err := h.library.GetSubmission(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, submissionID)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) createLibrarySubmissionDownloadGrant(writer http.ResponseWriter, request *http.Request) {
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("Referrer-Policy", "no-referrer")
	writer.Header().Set("X-Content-Type-Options", "nosniff")
	value, ok := h.authorizeLibrary(writer, request, "library.review")
	if !ok {
		return
	}
	submissionID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(submissionID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新后重试。")
		return
	}
	if request.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(request.Body, maxConsoleLibraryBodyBytes+1))
		if err != nil {
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无法读取，请重试。")
			return
		}
		if len(raw) > maxConsoleLibraryBodyBytes {
			writeError(writer, request, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "请求内容过大，请检查后重试。")
			return
		}
	}
	data, err := h.library.CreateSubmissionDownloadGrant(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, submissionID)
	h.writeLibrarySubmissionResult(writer, request, http.StatusCreated, data, err)
}

func (h *Handler) approveLibrarySubmission(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.review")
	if !ok {
		return
	}
	submissionID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(submissionID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新后重试。")
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.ApproveSubmission(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, submissionID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) rejectLibrarySubmission(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.review")
	if !ok {
		return
	}
	submissionID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(submissionID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新后重试。")
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.RejectSubmission(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, submissionID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) retryLibrarySubmissionPR(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.review")
	if !ok {
		return
	}
	submissionID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(submissionID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "投稿编号格式无效，请刷新后重试。")
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.RetrySubmissionPR(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, submissionID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) listLibraryContributionSeasons(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	data, err := h.library.ListContributionSeasons(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) createLibraryContributionSeason(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.manage")
	if !ok {
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.CreateContributionSeason(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusCreated, data, err)
}

func (h *Handler) updateLibraryContributionSeason(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.manage")
	if !ok {
		return
	}
	seasonID := chi.URLParam(request, "id")
	if !libraryapi.ValidCanonicalUUID(seasonID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "赛季编号格式无效，请刷新后重试。")
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.UpdateContributionSeason(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, seasonID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func parseLibrarySubmissionListQuery(request *http.Request) (string, int, bool) {
	query := request.URL.Query()
	for key := range query {
		if key != "status" && key != "limit" {
			return "", 0, false
		}
	}
	if len(query["status"]) > 1 || len(query["limit"]) > 1 {
		return "", 0, false
	}
	var statusFilter string
	if values, exists := query["status"]; exists {
		raw := values[0]
		if raw == "" || strings.TrimSpace(raw) != raw || !allowedConsoleSubmissionStatuses[raw] {
			return "", 0, false
		}
		statusFilter = raw
	}
	var limit int
	if values, exists := query["limit"]; exists {
		raw := values[0]
		if raw == "" || strings.TrimSpace(raw) != raw || strings.HasPrefix(raw, "+") {
			return "", 0, false
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			return "", 0, false
		}
		limit = parsed
	}
	return statusFilter, limit, true
}

func requireConsoleLibraryIdempotencyKey(writer http.ResponseWriter, request *http.Request) (string, bool) {
	key := strings.TrimSpace(request.Header.Get("Idempotency-Key"))
	if !accountIdempotencyKeyPattern.MatchString(key) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求缺少有效的幂等标识，请刷新后重试。")
		return "", false
	}
	return key, true
}

func readConsoleLibraryJSONBody(writer http.ResponseWriter, request *http.Request) ([]byte, bool) {
	body, err := readConsoleBoundedJSONObject(request, maxConsoleLibraryBodyBytes)
	if err != nil {
		if errors.Is(err, errConsoleLibraryBodyTooLarge) {
			writeError(writer, request, http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "请求内容过大，请精简后重试。")
			return nil, false
		}
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容格式无效，请检查后重试。")
		return nil, false
	}
	return body, true
}

func readConsoleBoundedJSONObject(request *http.Request, limit int64) ([]byte, error) {
	if request.Body == nil {
		return nil, errors.New("request body is required")
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, limit+1))
	if err != nil {
		return nil, errors.New("failed to read request body")
	}
	if int64(len(raw)) > limit {
		return nil, errConsoleLibraryBodyTooLarge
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

func (h *Handler) writeLibrarySubmissionResult(writer http.ResponseWriter, request *http.Request, successStatus int, data json.RawMessage, err error) {
	if err == nil {
		writeJSON(writer, request, successStatus, data)
		return
	}
	var upstream *libraryapi.UpstreamError
	switch {
	case errors.As(err, &upstream):
		code := upstream.Code
		message := upstream.Message
		if code == "" {
			switch upstream.StatusCode {
			case http.StatusBadRequest:
				code = "INVALID_REQUEST"
			case http.StatusNotFound:
				code = "SUBMISSION_NOT_FOUND"
			case http.StatusConflict:
				code = "LIBRARY_CONFLICT"
			case http.StatusUnprocessableEntity:
				code = "UNPROCESSABLE_ENTITY"
			}
		}
		if message == "" {
			switch upstream.StatusCode {
			case http.StatusBadRequest:
				message = "请求内容无效，请检查后重试。"
			case http.StatusNotFound:
				message = "未找到对应的记录，请刷新后重试。"
			case http.StatusConflict:
				message = "内容版本或状态已更新，请刷新后重试。"
			case http.StatusUnprocessableEntity:
				message = "当前记录不满足处理条件，请核查后重试。"
			}
		}
		writeError(writer, request, upstream.StatusCode, code, message)
	case errors.Is(err, libraryapi.ErrUnauthorized):
		// Core already verified the browser actor; owner service authentication
		// failure does not prove that the browser Session expired.
		h.logger.Error("console_gateway_library_dependency_error", "request_id", requestID(request), "error", err)
		writeError(writer, request, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库服务暂时不可用，请稍后重试。")
	case errors.Is(err, libraryapi.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "暂无操作权限，请联系管理员")
	case errors.Is(err, libraryapi.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效，请检查后重试。")
	default:
		h.logger.Error("console_gateway_library_dependency_error", "request_id", requestID(request), "error", err)
		writeError(writer, request, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库服务暂时不可用，请稍后重试。")
	}
}
