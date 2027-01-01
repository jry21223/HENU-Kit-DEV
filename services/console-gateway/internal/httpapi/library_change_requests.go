package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	libraryapi "henukit.dev/console-gateway/internal/library"
)

func (h *Handler) dryRunLibraryMaterialChangeRequest(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.review")
	if !ok {
		return
	}
	body, ok := readConsoleLibraryJSONBody(writer, request)
	if !ok {
		return
	}
	data, err := h.library.DryRunMaterialChangeRequest(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}

func (h *Handler) confirmLibraryMaterialChangeRequest(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.review")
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
	data, err := h.library.ConfirmMaterialChangeRequest(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, key, body)
	h.writeLibrarySubmissionResult(writer, request, http.StatusCreated, data, err)
}

func (h *Handler) getLibraryMaterialChangeRequest(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	requestIDValue := chi.URLParam(request, "request_id")
	if !libraryapi.ValidCanonicalUUID(requestIDValue) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求编号格式无效，请刷新后重试。")
		return
	}
	data, err := h.library.GetMaterialChangeRequest(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, requestIDValue)
	h.writeLibrarySubmissionResult(writer, request, http.StatusOK, data, err)
}
