package accountportfolio

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const nonceTTL = 5 * time.Minute

func (h *service) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientID, secret, ok := verifyServiceClient(r, h.clientKeys)
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "INVALID_SERVICE_AUTH", "service credentials are invalid")
			return
		}
		userID := r.Header.Get("X-Actor-User-Id")
		if uuid.Validate(userID) != nil {
			writeError(w, r, http.StatusUnauthorized, "INVALID_ACTOR", "actor context is invalid")
			return
		}

		timestamp, nonce, ok := h.verifyTimestampAndNonce(r)
		if !ok {
			if _, err := strconv.ParseInt(r.Header.Get("X-Timestamp"), 10, 64); err != nil || !h.validTimestamp(r.Header.Get("X-Timestamp")) {
				writeError(w, r, http.StatusUnauthorized, "INVALID_SERVICE_AUTH", "service timestamp is invalid")
			} else {
				writeError(w, r, http.StatusUnauthorized, "INVALID_SERVICE_AUTH", "service nonce is invalid")
			}
			return
		}

		body, err := readBoundedBody(w, r)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is too large")
			return
		}
		if !verifySignature(secret, r.Header.Get("X-Signature"), r.Method, r.URL.RequestURI(), timestamp, nonce, body, userID) {
			writeError(w, r, http.StatusUnauthorized, "INVALID_SERVICE_AUTH", "service signature is invalid")
			return
		}

		replayed, err := h.consumeNonce(r.Context(), clientID, nonce)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "nonce store is unavailable")
			return
		}
		if replayed {
			writeError(w, r, http.StatusConflict, "REPLAY_DETECTED", "service nonce was already used")
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), actorKey, actor{userID: userID, clientID: clientID})))
	})
}

// authenticateInternalNotify enforces the isolated 5-line actorless HMAC-SHA256
// boundary for peer-service notification ingestion (ADR-0061 §6 & §7).
func (h *service) authenticateInternalNotify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.internalNotifyClientID == "" || len(h.internalNotifyKeys) == 0 {
			writeError(w, r, http.StatusUnauthorized, "INTERNAL_NOTIFY_UNAUTHORIZED", "internal notification credentials are invalid")
			return
		}
		clientID, secret, ok := verifyServiceClient(r, map[string]map[string]string{
			h.internalNotifyClientID: h.internalNotifyKeys,
		})
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "INTERNAL_NOTIFY_UNAUTHORIZED", "internal notification credentials are invalid")
			return
		}
		timestamp, nonce, ok := h.verifyTimestampAndNonce(r)
		if !ok {
			writeError(w, r, http.StatusUnauthorized, "INTERNAL_NOTIFY_UNAUTHORIZED", "internal notification signature context is invalid")
			return
		}
		body, err := readBoundedBody(w, r)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "request body is too large")
			return
		}
		if !verifySignature(secret, r.Header.Get("X-Signature"), r.Method, r.URL.RequestURI(), timestamp, nonce, body) {
			writeError(w, r, http.StatusUnauthorized, "INTERNAL_NOTIFY_UNAUTHORIZED", "internal notification signature is invalid")
			return
		}
		replayed, err := h.consumeNonce(r.Context(), clientID, nonce)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "nonce store is unavailable")
			return
		}
		if replayed {
			writeError(w, r, http.StatusUnauthorized, "INTERNAL_NOTIFY_UNAUTHORIZED", "internal notification nonce was already used")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func verifyServiceClient(r *http.Request, keyring map[string]map[string]string) (string, string, bool) {
	clientID, basicSecret, basic := r.BasicAuth()
	keys, clientKnown := keyring[clientID]
	secret, keyKnown := keys[r.Header.Get("X-Key-Id")]
	if !basic || !clientKnown || r.Header.Get("X-Service-Id") != clientID || !keyKnown || !hmac.Equal([]byte(secret), []byte(basicSecret)) {
		return "", "", false
	}
	return clientID, secret, true
}

func (h *service) validTimestamp(raw string) bool {
	timestamp, err := strconv.ParseInt(raw, 10, 64)
	return err == nil && abs(h.now().Unix()-timestamp) <= int64(nonceTTL/time.Second)
}

func (h *service) verifyTimestampAndNonce(r *http.Request) (string, string, bool) {
	rawTS := r.Header.Get("X-Timestamp")
	if !h.validTimestamp(rawTS) {
		return "", "", false
	}
	nonce := r.Header.Get("X-Nonce")
	decoded, err := base64.RawURLEncoding.DecodeString(nonce)
	if err != nil || len(decoded) != 24 || base64.RawURLEncoding.EncodeToString(decoded) != nonce {
		return "", "", false
	}
	return rawTS, nonce, true
}

func readBoundedBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 512<<10))
	if err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func verifySignature(secret, provided, method, requestURI, timestamp, nonce string, body []byte, trailingLines ...string) bool {
	digest := sha256.Sum256(body)
	lines := make([]string, 0, 5+len(trailingLines))
	lines = append(lines, method, requestURI, timestamp, nonce, hex.EncodeToString(digest[:]))
	lines = append(lines, trailingLines...)
	canonical := strings.Join(lines, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(provided), []byte(expected))
}

func (h *service) consumeNonce(ctx context.Context, clientID, nonce string) (bool, error) {
	if _, err := h.database.Exec(ctx, `DELETE FROM account_portfolio_service_nonces WHERE expires_at <= $1`, h.now().UTC()); err != nil {
		return false, err
	}
	result, err := h.database.Exec(ctx, `
		INSERT INTO account_portfolio_service_nonces(client_id, nonce, expires_at)
		VALUES($1, $2, $3)
		ON CONFLICT (client_id, nonce) DO NOTHING
	`, clientID, nonce, h.now().UTC().Add(nonceTTL))
	if err != nil {
		return false, err
	}
	return result.RowsAffected() != 1, nil
}

func abs(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
