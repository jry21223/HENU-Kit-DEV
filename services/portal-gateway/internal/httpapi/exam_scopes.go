package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

func (h *Handler) listExamScopes(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "期末范围暂时无法加载，请稍后重试。")
		return
	}
	forward := url.Values{}
	for _, key := range []string{"term", "college", "grade", "source_type", "status", "q", "limit"} {
		if val := strings.TrimSpace(r.URL.Query().Get(key)); val != "" {
			forward.Set(key, val)
		}
	}
	data, err := h.libraryDownloads.ListExamScopes(r.Context(), forward, requestIDOf(w, r))
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "期末范围暂时无法加载，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) getExamScope(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "期末范围暂时无法加载，请稍后重试。")
		return
	}
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if !librarydownload.ValidExamScopeSlug(slug) {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "课程标识格式无效。")
		return
	}
	data, err := h.libraryDownloads.GetExamScope(r.Context(), slug, requestIDOf(w, r))
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "期末范围暂时无法加载，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) createExamScopeSubmission(w http.ResponseWriter, r *http.Request) {
	setLibrarySubmissionResponseHeaders(w)
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "期末范围投稿服务暂时不可用，请稍后重试。")
		return
	}
	raw, ok := readLibrarySubmissionJSONBody(w, r)
	if !ok {
		return
	}
	// Force source_channel="web" server-side so browsers cannot spoof MCP provenance.
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容格式无效，请检查后重试。")
		return
	}
	payload["source_channel"] = "web"
	sanitized, err := json.Marshal(payload)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "请求内容格式无效，请检查后重试。")
		return
	}
	clientIP := h.clientIP(r)
	sum := sha256.Sum256([]byte("web:" + clientIP))
	clientKey := "web:" + hex.EncodeToString(sum[:12])
	data, err := h.libraryDownloads.CreateExamScopeSubmission(r.Context(), requestIDOf(w, r), clientKey, sanitized)
	if err != nil {
		h.writeLibrarySubmissionFailure(w, r, err, "期末范围投稿服务暂时不可用，请稍后重试。")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}
