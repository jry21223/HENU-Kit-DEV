package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"henukit.dev/console-gateway/internal/platformcore"
)

const serviceTokenPrefix = "hkst_"

type serviceTokenVerifier interface {
	VerifyServiceToken(context.Context, string, string, string, map[string]string) (platformcore.ServiceTokenDecision, error)
}

type serviceTokenBearerContextKey struct{}

var errInvalidServiceTokenBearer = errors.New("invalid service token bearer")

func extractServiceTokenBearer(r *http.Request) (token string, present bool, err error) {
	values := r.Header.Values("Authorization")
	if len(values) == 0 {
		return "", false, nil
	}
	if len(values) != 1 {
		return "", true, errInvalidServiceTokenBearer
	}
	// Reject ambiguous dual credentials (Bearer token + Console session cookie).
	if _, cookieErr := r.Cookie(sessionCookie); cookieErr == nil {
		return "", true, errInvalidServiceTokenBearer
	}
	raw := values[0]
	if !strings.HasPrefix(raw, "Bearer ") {
		return "", true, errInvalidServiceTokenBearer
	}
	candidate := strings.TrimPrefix(raw, "Bearer ")
	if !strings.HasPrefix(candidate, serviceTokenPrefix) || len(candidate) < 40 || len(candidate) > 128 || strings.ContainsAny(candidate, " \t\r\n") {
		return "", true, errInvalidServiceTokenBearer
	}
	return candidate, true, nil
}

// optInServiceTokenBearer is a reusable route-level opt-in middleware that
// parses Authorization: Bearer hkst_... credentials, rejects dual Cookie+Bearer
// requests, enforces cross-origin Origin rejection on non-GET requests, and
// stores the extracted token in context for downstream handlers. Routes that do
// not explicitly opt into this middleware continue to require Console Session
// cookies exclusively.
func (h *Handler) optInServiceTokenBearer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bearer, hasBearer, bearerErr := extractServiceTokenBearer(r)
		if !hasBearer {
			next.ServeHTTP(w, r)
			return
		}
		if bearerErr != nil {
			writeError(w, r, http.StatusUnauthorized, "SERVICE_TOKEN_INVALID", "平台运维令牌无效、已过期或已吊销")
			return
		}
		if r.Method != http.MethodGet && r.Header.Get("Origin") != "" && !sameOriginAllowed(r) {
			writeError(w, r, http.StatusForbidden, "ORIGIN_DENIED", "请求来源无效，请从控制台重新提交")
			return
		}
		ctx := context.WithValue(r.Context(), serviceTokenBearerContextKey{}, bearer)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func serviceTokenBearerFromContext(ctx context.Context) (string, bool) {
	token, ok := ctx.Value(serviceTokenBearerContextKey{}).(string)
	return token, ok && token != ""
}

func (h *Handler) writeServiceTokenError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, platformcore.ErrUnauthorized) {
		writeError(w, r, http.StatusUnauthorized, "SERVICE_TOKEN_INVALID", "平台运维令牌无效、已过期或已吊销")
		return
	}
	h.writePlatformError(w, r, err)
}

func (h *Handler) verifyOptInServiceToken(w http.ResponseWriter, r *http.Request, bearer, product, permission string, scope map[string]string) (platformcore.ServiceTokenDecision, bool) {
	verifier, ok := h.platform.(serviceTokenVerifier)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "SERVICE_TOKEN_INVALID", "平台运维令牌验证未启用")
		return platformcore.ServiceTokenDecision{}, false
	}
	decision, err := verifier.VerifyServiceToken(r.Context(), bearer, product, permission, scope)
	if err != nil {
		h.writeServiceTokenError(w, r, err)
		return platformcore.ServiceTokenDecision{}, false
	}
	return decision, true
}
