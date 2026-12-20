package library

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const publicMaterialCoverGrantRoute = "/api/v1/public-materials/{material_id}/cover-grant"

func (h *service) publicMaterialCoverGrant(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(body) != 0 || r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "cover grant accepts only a material id")
		return
	}
	materialID, err := uuid.Parse(r.PathValue("material_id"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "COVER_NOT_AVAILABLE", "material cover is unavailable")
		return
	}

	var (
		coverURL string
		found    bool
	)
	if h.coverTasks != nil {
		coverURL, found, err = h.coverTasks.LookupActiveMaterialCover(r.Context(), materialID)
	} else {
		err = h.database.QueryRow(r.Context(), `
			SELECT COALESCE(c.cover_url, '')
			FROM library_public_material_snapshots m
			JOIN library_public_releases r ON r.release_id = m.release_id
			LEFT JOIN library_material_covers c ON c.sha256 = m.sha256
			WHERE r.state = 'active' AND r.activation_digest IS NOT NULL
			  AND m.material_id = $1 AND m.status = 'published' AND m.access_level = 'public_free'`,
			materialID,
		).Scan(&coverURL)
		if errors.Is(err, pgx.ErrNoRows) {
			err = nil
			found = false
		} else if err == nil {
			found = true
		}
	}
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover grant is temporarily unavailable")
		return
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "COVER_NOT_AVAILABLE", "material cover is unavailable")
		return
	}

	coverKey, ok := extractSafeOSSCoverKey(coverURL)
	if !ok {
		writeError(w, r, http.StatusNotFound, "COVER_NOT_AVAILABLE", "material cover is unavailable")
		return
	}

	issuedAt := h.now().UTC()
	signed, err := h.downloadStore.PresignGet(r.Context(), coverKey, "", "", downloadGrantTTL)
	if err != nil || !validCoverSignedURL(signed, issuedAt, coverKey) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "cover grant is temporarily unavailable")
		return
	}

	writeData(w, r, http.StatusOK, map[string]any{
		"method":     http.MethodGet,
		"location":   signed.URL,
		"expires_at": signed.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

func extractSafeOSSCoverKey(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 512 {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme != "https" || parsed.Host != publicOSSHost || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	key := strings.TrimPrefix(parsed.Path, "/")
	return validateCoverObjectKey(key)
}

func validateCoverObjectKey(key string) (string, bool) {
	if !strings.HasPrefix(key, "covers/") || strings.Contains(key, "..") || strings.Contains(key, "\\") || strings.Contains(key, "\x00") {
		return "", false
	}
	if strings.Contains(key, "releases/") || strings.Contains(key, "staging/") {
		return "", false
	}
	cleaned := path.Clean(key)
	if cleaned != key || !strings.HasPrefix(cleaned, "covers/") || len(cleaned) <= len("covers/") {
		return "", false
	}
	ext := strings.ToLower(path.Ext(cleaned))
	switch ext {
	case ".webp", ".png", ".jpg", ".jpeg":
		return cleaned, true
	default:
		return "", false
	}
}

func validCoverSignedURL(signed SignedDownload, issuedAt time.Time, coverKey string) bool {
	if _, ok := validateCoverObjectKey(coverKey); !ok {
		return false
	}
	parsed, err := url.Parse(signed.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host != publicOSSHost || parsed.User != nil || parsed.Fragment != "" || parsed.Path != "/"+coverKey {
		return false
	}
	expiry, ok := coverExpiry(parsed.RawQuery, issuedAt)
	return ok && expiry.Equal(signed.ExpiresAt.UTC().Truncate(time.Second))
}

func staticGrantsEnabled() bool {
	return os.Getenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED") == "1"
}

// Keep the Library and Portal Gateway cover grant boundaries identical.
func coverExpiry(raw string, now time.Time) (time.Time, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return time.Time{}, false
	}
	for _, values := range q {
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return time.Time{}, false
		}
	}
	if q.Has("response-cache-control") {
		if q.Get("response-cache-control") != "private, no-store" {
			return time.Time{}, false
		}
		q.Del("response-cache-control")
	}
	var expiry time.Time
	if q.Has("OSSAccessKeyId") {
		if !staticGrantsEnabled() || len(q) != 3 || !q.Has("Signature") {
			return time.Time{}, false
		}
		seconds, err := strconv.ParseInt(q.Get("Expires"), 10, 64)
		if err != nil {
			return time.Time{}, false
		}
		expiry = time.Unix(seconds, 0)
	} else {
		if !q.Has("x-oss-security-token") && !staticGrantsEnabled() {
			return time.Time{}, false
		}
		q.Del("x-oss-security-token")
		if len(q) != 5 || !q.Has("x-oss-signature") || !q.Has("x-oss-credential") || q.Get("x-oss-signature-version") != "OSS4-HMAC-SHA256" {
			return time.Time{}, false
		}
		signedAt, err := time.Parse("20060102T150405Z", q.Get("x-oss-date"))
		if err != nil || signedAt.After(now.Add(5*time.Second)) {
			return time.Time{}, false
		}
		ttl, err := strconv.Atoi(q.Get("x-oss-expires"))
		if err != nil || ttl < 1 || ttl > 60 {
			return time.Time{}, false
		}
		expiry = signedAt.Add(time.Duration(ttl) * time.Second)
	}
	return expiry, expiry.After(now) && !expiry.After(now.Add(time.Minute))
}
