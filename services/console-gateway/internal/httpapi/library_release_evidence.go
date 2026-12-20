package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	libraryapi "henukit.dev/console-gateway/internal/library"
)

func (h *Handler) listLibraryReleaseEvidence(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	limit := 0
	for key, values := range request.URL.Query() {
		if key != "limit" || len(values) != 1 {
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "查询参数无效，请检查后重试。")
			return
		}
		parsed, err := strconv.Atoi(values[0])
		if err != nil || parsed < 1 || parsed > 50 {
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "limit 参数无效，请检查后重试。")
			return
		}
		limit = parsed
	}
	data, err := h.library.ListReleaseEvidence(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, limit)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) getLibraryReleaseEvidence(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	if request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求参数无效，请检查后重试。")
		return
	}
	deliveryID := chi.URLParam(request, "delivery_id")
	if !libraryapi.ValidReleaseEvidenceDeliveryID(deliveryID) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "交付身份格式无效，请检查后重试。")
		return
	}
	data, err := h.library.GetReleaseEvidence(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, deliveryID)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}
