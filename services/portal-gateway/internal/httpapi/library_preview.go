package httpapi

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

const libraryPreviewCSP = "default-src 'none'; frame-ancestors 'self'; form-action 'none'; base-uri 'none'"

func (h *Handler) libraryMaterialPreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if r.URL.RawQuery != "" {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "预览请求无效。")
		return
	}
	if h.libraryDownloads == nil {
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "在线预览暂时不可用，请稍后重试或直接下载原件。")
		return
	}
	grant, err := h.libraryDownloads.FetchPreviewGrant(r.Context(), chi.URLParam(r, "material_id"), requestIDOf(w, r))
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case errors.Is(err, librarydownload.ErrBadRequest), errors.Is(err, librarydownload.ErrNotFound):
			writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "资料不存在或已下架，请返回资料库重新选择。")
		case errors.Is(err, librarydownload.ErrUnsupportedFormat):
			writeError(w, r, http.StatusUnsupportedMediaType, "PREVIEW_FORMAT_UNSUPPORTED", "暂仅支持 PDF 在线多页预览，请下载原件查看。")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "在线预览暂时不可用，请稍后重试或直接下载原件。")
		}
		return
	}

	disposition := mime.FormatMediaType("inline", map[string]string{"filename": grant.FileName})
	setPreviewHeaders := func() {
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", disposition)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "private, max-age=300, no-transform")
		w.Header().Set("Content-Security-Policy", libraryPreviewCSP)
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("ETag", grant.ETag)
	}

	rangeHeader := strings.TrimSpace(r.Header.Get("Range"))
	if rangeHeader == "" {
		if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" && match == grant.ETag {
			setPreviewHeaders()
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	if r.Method == http.MethodHead {
		setPreviewHeaders()
		w.Header().Set("Content-Length", strconv.FormatInt(grant.ByteSize, 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	byteRange, err := librarydownload.ParseByteRange(rangeHeader, grant.ByteSize)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", grant.ByteSize))
		writeError(w, r, http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", "请求的分段范围无效。")
		return
	}

	stream, err := h.libraryDownloads.OpenPreviewStream(r.Context(), grant, byteRange)
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		switch {
		case errors.Is(err, librarydownload.ErrNotFound):
			writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "资料不存在或已下架，请返回资料库重新选择。")
		case errors.Is(err, librarydownload.ErrUnsupportedFormat):
			writeError(w, r, http.StatusUnsupportedMediaType, "PREVIEW_FORMAT_UNSUPPORTED", "暂仅支持 PDF 在线多页预览，请下载原件查看。")
		case errors.Is(err, librarydownload.ErrRangeNotSatisfiable):
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", grant.ByteSize))
			writeError(w, r, http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", "请求的分段范围无效。")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "在线预览暂时不可用，请稍后重试或直接下载原件。")
		}
		return
	}
	defer stream.Body.Close()

	setPreviewHeaders()
	w.Header().Set("Content-Length", strconv.FormatInt(stream.ContentLength, 10))
	if stream.StatusCode == http.StatusPartialContent && stream.ContentRange != "" {
		w.Header().Set("Content-Range", stream.ContentRange)
	}
	w.WriteHeader(stream.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(stream.Body, stream.ContentLength))
}
