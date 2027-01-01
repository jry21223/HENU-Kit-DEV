package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	defaultConsoleMaterialsLimit      = 20
	maxConsoleMaterialsLimit          = 50
	consoleMaterialCursorVersion      = 1
	maxConsoleMaterialCursorLength    = 512
	materialCursorVersionConflictCode = "MATERIAL_CURSOR_VERSION_CONFLICT"
)

type consoleMaterialSnapshot struct {
	MaterialID    uuid.UUID
	ReleaseID     string
	ReceiptSHA256 string
	Revision      string
	SHA256        string
	Status        string
	AccessLevel   string
	FileName      string
	ByteSize      int64
	ObjectKey     string
}

type consoleMaterialCapabilities struct {
	Preview  bool `json:"preview"`
	Download bool `json:"download"`
}

type consoleMaterialProjection struct {
	MaterialID   string                      `json:"material_id"`
	ReleaseID    string                      `json:"release_id"`
	Revision     string                      `json:"revision"`
	SHA256       string                      `json:"sha256"`
	Status       string                      `json:"status"`
	AccessLevel  string                      `json:"access_level"`
	Capabilities consoleMaterialCapabilities `json:"capabilities"`
}

type consoleMaterialPage struct {
	Materials  []consoleMaterialProjection `json:"materials"`
	ReleaseID  *string                     `json:"release_id"`
	NextCursor *string                     `json:"next_cursor"`
	CheckedAt  time.Time                   `json:"checked_at"`
}

type consoleMaterialCursor struct {
	Version        int    `json:"v"`
	ReleaseID      string `json:"r"`
	LastMaterialID string `json:"m"`
}

func (h *service) listConsoleMaterials(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	limit, cursor, err := h.parseConsoleMaterialsQuery(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	ctx := r.Context()
	tx, err := h.database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var releaseID string
	err = tx.QueryRow(ctx, `
		SELECT release_id
		FROM library_public_releases
		WHERE state='active' AND activation_digest IS NOT NULL
		ORDER BY activated_at DESC
		LIMIT 1`).Scan(&releaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
		return
	}
	if cursor != nil && cursor.ReleaseID != releaseID {
		writeError(w, r, http.StatusConflict, materialCursorVersionConflictCode, "active material release changed; restart pagination")
		return
	}

	items := make([]consoleMaterialSnapshot, 0, limit+1)
	if releaseID != "" {
		args := []any{releaseID, limit + 1}
		where := "m.release_id=$1"
		if cursor != nil {
			where += " AND m.material_id > $3"
			args = append(args, uuid.MustParse(cursor.LastMaterialID))
		}
		rows, queryErr := tx.Query(ctx, `
			SELECT m.material_id,m.release_id,r.receipt_sha256,m.object_version_id,m.sha256,m.status,m.access_level,m.file_name,m.byte_size,m.object_key
			FROM library_public_material_snapshots m
			JOIN library_public_releases r ON r.release_id=m.release_id
			WHERE `+where+`
			ORDER BY m.material_id
			LIMIT $2`, args...)
		if queryErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
			return
		}
		for rows.Next() {
			var item consoleMaterialSnapshot
			if scanErr := rows.Scan(&item.MaterialID, &item.ReleaseID, &item.ReceiptSHA256, &item.Revision, &item.SHA256, &item.Status, &item.AccessLevel, &item.FileName, &item.ByteSize, &item.ObjectKey); scanErr != nil {
				rows.Close()
				writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
				return
			}
			items = append(items, item)
		}
		if rowsErr := rows.Err(); rowsErr != nil {
			rows.Close()
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
			return
		}
		rows.Close()
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
		return
	}

	hasMore := len(items) > limit
	if hasMore {
		items = items[:limit]
	}
	materials := make([]consoleMaterialProjection, 0, len(items))
	for _, item := range items {
		preview, download := consoleMaterialMetadataCapabilities(item)
		materials = append(materials, consoleMaterialProjection{
			MaterialID: item.MaterialID.String(), ReleaseID: item.ReleaseID, Revision: item.Revision,
			SHA256: item.SHA256, Status: item.Status, AccessLevel: item.AccessLevel,
			Capabilities: consoleMaterialCapabilities{Preview: preview, Download: download},
		})
	}

	var releaseValue *string
	if releaseID != "" {
		releaseValue = &releaseID
	}
	var nextCursor *string
	if hasMore && len(items) > 0 {
		encoded, encodeErr := h.encodeConsoleMaterialCursor(consoleMaterialCursor{Version: consoleMaterialCursorVersion, ReleaseID: releaseID, LastMaterialID: items[len(items)-1].MaterialID.String()})
		if encodeErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "materials projection is temporarily unavailable")
			return
		}
		nextCursor = &encoded
	}
	writeData(w, r, http.StatusOK, consoleMaterialPage{Materials: materials, ReleaseID: releaseValue, NextCursor: nextCursor, CheckedAt: h.now().UTC()})
}

func (h *service) getConsoleMaterialAccessStatus(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "access-status does not accept query parameters")
		return
	}
	materialID, err := uuid.Parse(chi.URLParam(r, "material_id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "material_id is invalid")
		return
	}
	item, found, err := h.lookupActiveConsoleMaterial(r.Context(), materialID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "material access status is temporarily unavailable")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_FOUND", "material is not in the active release")
		return
	}
	preview, download := h.consoleMaterialCapabilities(r.Context(), item)
	writeData(w, r, http.StatusOK, consoleMaterialProjection{
		MaterialID: item.MaterialID.String(), ReleaseID: item.ReleaseID, Revision: item.Revision,
		SHA256: item.SHA256, Status: item.Status, AccessLevel: item.AccessLevel,
		Capabilities: consoleMaterialCapabilities{Preview: preview, Download: download},
	})
}

func (h *service) lookupActiveConsoleMaterial(ctx context.Context, materialID uuid.UUID) (consoleMaterialSnapshot, bool, error) {
	var item consoleMaterialSnapshot
	err := h.database.QueryRow(ctx, `
		SELECT m.material_id,m.release_id,r.receipt_sha256,m.object_version_id,m.sha256,m.status,m.access_level,m.file_name,m.byte_size,m.object_key
		FROM library_public_material_snapshots m
		JOIN library_public_releases r ON r.release_id=m.release_id
		WHERE r.state='active' AND r.activation_digest IS NOT NULL AND m.material_id=$1
		ORDER BY r.activated_at DESC
		LIMIT 1`, materialID).Scan(&item.MaterialID, &item.ReleaseID, &item.ReceiptSHA256, &item.Revision, &item.SHA256, &item.Status, &item.AccessLevel, &item.FileName, &item.ByteSize, &item.ObjectKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return consoleMaterialSnapshot{}, false, nil
	}
	if err != nil {
		return consoleMaterialSnapshot{}, false, err
	}
	return item, true, nil
}

// consoleMaterialMetadataCapabilities derives list capabilities from the immutable
// active snapshot only. List pagination must not issue one OSS Head request per
// row, while access-status retains the stronger single-material verification.
func consoleMaterialMetadataCapabilities(item consoleMaterialSnapshot) (preview, download bool) {
	if item.Status != "published" || item.AccessLevel != "public_free" || !safeObjectVersionID(item.Revision) || !validSnapshotObjectKey(publicMaterialSnapshot{
		MaterialID: item.MaterialID, ReleaseID: item.ReleaseID, ReceiptSHA256: item.ReceiptSHA256, FileName: item.FileName,
		ObjectKey: item.ObjectKey, ObjectVersionID: item.Revision, SHA256: item.SHA256, ByteSize: item.ByteSize,
	}) {
		return false, false
	}
	return isPreviewablePDFFileName(item.FileName) && item.ByteSize > 0 && item.ByteSize <= maxPreviewFileBytes, true
}

func (h *service) consoleMaterialCapabilities(ctx context.Context, item consoleMaterialSnapshot) (preview, download bool) {
	if item.Status != "published" || item.AccessLevel != "public_free" || h.downloadStore == nil || !validSnapshotObjectKey(publicMaterialSnapshot{
		MaterialID: item.MaterialID, ReleaseID: item.ReleaseID, ReceiptSHA256: item.ReceiptSHA256, FileName: item.FileName,
		ObjectKey: item.ObjectKey, ObjectVersionID: item.Revision, SHA256: item.SHA256, ByteSize: item.ByteSize,
	}) {
		return false, false
	}
	state, found, err := h.downloadStore.Head(ctx, item.ObjectKey, item.Revision)
	if err != nil || !found || state.Bytes != item.ByteSize || state.SHA256 != item.SHA256 || state.Encryption != "AES256" || state.VersionID != item.Revision {
		return false, false
	}
	if err := h.downloadStore.AnonymousDenied(ctx, item.ObjectKey, item.Revision); err != nil {
		return false, false
	}
	download = true
	preview = isPreviewablePDFFileName(item.FileName) && item.ByteSize > 0 && item.ByteSize <= maxPreviewFileBytes
	return preview, download
}

func (h *service) parseConsoleMaterialsQuery(r *http.Request) (int, *consoleMaterialCursor, error) {
	limit := defaultConsoleMaterialsLimit
	var cursor *consoleMaterialCursor
	for key, values := range r.URL.Query() {
		if (key != "limit" && key != "cursor") || len(values) != 1 {
			return 0, nil, errors.New("invalid materials pagination query")
		}
		switch key {
		case "limit":
			parsed, err := strconv.Atoi(values[0])
			if err != nil || parsed < 1 || parsed > maxConsoleMaterialsLimit {
				return 0, nil, errors.New("limit must be between 1 and 50")
			}
			limit = parsed
		case "cursor":
			decoded, err := decodeConsoleMaterialCursor(values[0], h.keys)
			if err != nil {
				return 0, nil, errors.New("cursor is invalid")
			}
			cursor = &decoded
		}
	}
	return limit, cursor, nil
}

func (h *service) encodeConsoleMaterialCursor(cursor consoleMaterialCursor) (string, error) {
	if cursor.Version != consoleMaterialCursorVersion || !releaseIDPattern.MatchString(cursor.ReleaseID) || !canonicalMaterialUUID(cursor.LastMaterialID) {
		return "", errors.New("invalid material cursor")
	}
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	signature := hmac.New(sha256.New, cursorKey(h.keys))
	_, _ = signature.Write(payload)
	encoded := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature.Sum(nil))
	if len(encoded) > maxConsoleMaterialCursorLength {
		return "", errors.New("material cursor too long")
	}
	return encoded, nil
}

func decodeConsoleMaterialCursor(value string, keys map[string]string) (consoleMaterialCursor, error) {
	if len(value) == 0 || len(value) > maxConsoleMaterialCursorLength {
		return consoleMaterialCursor{}, errors.New("invalid material cursor")
	}
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return consoleMaterialCursor{}, errors.New("invalid material cursor")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return consoleMaterialCursor{}, errors.New("invalid material cursor")
	}
	supplied, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(supplied) != sha256.Size {
		return consoleMaterialCursor{}, errors.New("invalid material cursor")
	}
	if len(keys) > 0 {
		valid := false
		for _, secret := range keys {
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write(payload)
			if hmac.Equal(supplied, mac.Sum(nil)) {
				valid = true
				break
			}
		}
		if !valid {
			return consoleMaterialCursor{}, errors.New("invalid material cursor")
		}
	}
	var cursor consoleMaterialCursor
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil || cursor.Version != consoleMaterialCursorVersion || !releaseIDPattern.MatchString(cursor.ReleaseID) || !canonicalMaterialUUID(cursor.LastMaterialID) {
		return consoleMaterialCursor{}, errors.New("invalid material cursor")
	}
	return cursor, nil
}

func cursorKey(keys map[string]string) []byte {
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil
	}
	return []byte(keys[ids[0]])
}

func canonicalMaterialUUID(value string) bool {
	parsed, err := uuid.Parse(value)
	return err == nil && strings.ToLower(parsed.String()) == value
}
