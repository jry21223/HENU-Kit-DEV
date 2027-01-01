package library

import (
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	publicMaterialPreviewGrantRoute       = "/api/v1/public-materials/{material_id}/preview-grant"
	maxPreviewFileBytes             int64 = 100_000_000 // Matches ADR-0061 100 MB ceiling
)

func (h *service) publicMaterialPreviewGrant(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(body) != 0 || r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "preview grant accepts only a material id")
		return
	}
	materialID, err := uuid.Parse(r.PathValue("material_id"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "public material is unavailable")
		return
	}
	if h.downloadStore == nil {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	snapshot, found, err := h.activePublicMaterial(r.Context(), materialID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "public material is unavailable")
		return
	}
	disposition, ok := inlinePDFDisposition(snapshot.FileName)
	if !ok {
		writeError(w, r, http.StatusUnsupportedMediaType, "PREVIEW_FORMAT_UNSUPPORTED", "only PDF materials support online preview")
		return
	}
	if snapshot.ByteSize <= 0 || snapshot.ByteSize > maxPreviewFileBytes || !validSnapshotObjectKey(snapshot) {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	state, objectFound, err := h.downloadStore.Head(r.Context(), snapshot.ObjectKey, snapshot.ObjectVersionID)
	if err != nil || !objectFound || state.Bytes != snapshot.ByteSize || state.SHA256 != snapshot.SHA256 || state.Encryption != "AES256" || state.VersionID != snapshot.ObjectVersionID {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	if err := h.downloadStore.AnonymousDenied(r.Context(), snapshot.ObjectKey, snapshot.ObjectVersionID); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	issuedAt := h.now().UTC()
	signed, err := h.downloadStore.PresignGet(r.Context(), snapshot.ObjectKey, snapshot.ObjectVersionID, disposition, downloadGrantTTL)
	expiresAt, valid := validateSignedDownload(signed, issuedAt, snapshot, disposition)
	if err != nil || !valid {
		writeError(w, r, http.StatusServiceUnavailable, "PREVIEW_TEMPORARILY_UNAVAILABLE", "preview grant is temporarily unavailable")
		return
	}
	// Online preview never records a Download Start event.
	writeData(w, r, http.StatusOK, map[string]any{
		"method":       http.MethodGet,
		"location":     signed.URL,
		"expires_at":   expiresAt.Format(time.RFC3339),
		"file_name":    snapshot.FileName,
		"content_type": "application/pdf",
		"byte_size":    snapshot.ByteSize,
		"sha256":       snapshot.SHA256,
	})
}

func isPreviewablePDFFileName(fileName string) bool {
	if !safeDownloadFileName(fileName) {
		return false
	}
	return strings.EqualFold(path.Ext(fileName), ".pdf")
}

func inlinePDFDisposition(fileName string) (string, bool) {
	if !isPreviewablePDFFileName(fileName) {
		return "", false
	}
	return mime.FormatMediaType("inline", map[string]string{"filename": fileName}), true
}
