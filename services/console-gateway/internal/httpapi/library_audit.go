package httpapi

import (
	"net/http"
	"strconv"

	libraryapi "henukit.dev/console-gateway/internal/library"
)

func (h *Handler) getLibraryAudit(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	limit := 0
	cursor := ""
	for key, values := range request.URL.Query() {
		if (key != "limit" && key != "cursor") || len(values) != 1 {
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "审计分页参数无效，请检查后重试。")
			return
		}
		switch key {
		case "limit":
			parsed, err := strconv.Atoi(values[0])
			if err != nil || parsed < 1 || parsed > 50 {
				writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "limit 参数无效，请检查后重试。")
				return
			}
			limit = parsed
		case "cursor":
			if values[0] == "" || len(values[0]) > 512 {
				writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "cursor 参数无效，请从第一页重新加载审计记录。")
				return
			}
			cursor = values[0]
		}
	}
	data, err := h.library.Audit(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, limit, cursor)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}
