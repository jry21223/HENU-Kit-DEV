package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	libraryapi "henukit.dev/console-gateway/internal/library"
)

var allowedCoverTaskOperationalStatuses = map[string]bool{
	"undispatched":    true,
	"running":         true,
	"lease_expired":   true,
	"quarantined":     true,
	"outcome_unknown": true,
	"completed":       true,
	"skipped":         true,
}

func (h *Handler) listLibraryCoverTasks(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	statusFilter, limit, valid := parseLibraryCoverTaskListQuery(request)
	if !valid {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "封面任务筛选参数无效，请检查后重试。")
		return
	}
	data, err := h.library.ListCoverTasks(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, statusFilter, limit)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) getLibraryCoverTask(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	taskID := chi.URLParam(request, "task_id")
	if !libraryapi.ValidCanonicalUUID(taskID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "任务编号格式无效，请刷新后重试。")
		return
	}
	data, err := h.library.GetCoverTask(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, taskID)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) retryLibraryCoverTask(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.manage")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	taskID := chi.URLParam(request, "task_id")
	if !libraryapi.ValidCanonicalUUID(taskID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "任务编号格式无效，请刷新后重试。")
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
	var payload struct {
		ExpectedVersion int    `json:"expected_version"`
		Reason          string `json:"reason"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil || dec.Decode(&struct{}{}) != io.EOF {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "重试请求格式无效，请检查版本号与原因。")
		return
	}
	trimmedReason := strings.TrimSpace(payload.Reason)
	if payload.ExpectedVersion < 1 || trimmedReason == "" || utf8.RuneCountInString(trimmedReason) > 500 || hasDisallowedControlChars(trimmedReason) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "重试命令必须包含有效版本号与 1-500 字以内的操作原因。")
		return
	}
	data, err := h.library.RetryCoverTask(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, taskID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) getLibraryCoverTaskRetryOperation(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.manage")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	key, ok := requireConsoleLibraryIdempotencyKey(writer, request)
	if !ok {
		return
	}
	data, err := h.library.GetCoverTaskRetryOperation(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, key)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func parseLibraryCoverTaskListQuery(request *http.Request) (string, int, bool) {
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
		if raw == "" || strings.TrimSpace(raw) != raw || !allowedCoverTaskOperationalStatuses[raw] {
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
		if err != nil || parsed < 1 || parsed > 100 {
			return "", 0, false
		}
		limit = parsed
	}
	return statusFilter, limit, true
}

func hasDisallowedControlChars(value string) bool {
	for _, r := range value {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}
