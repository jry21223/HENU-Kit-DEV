package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"henukit.dev/platform-core/internal/contract"
	"henukit.dev/platform-core/internal/identity"
	"henukit.dev/platform-core/internal/servicetoken"
)

type verifyServiceTokenRequest struct {
	Token          string                      `json:"token"`
	Product        string                      `json:"product,omitempty"`
	PermissionCode string                      `json:"permission_code,omitempty"`
	Scope          contract.AuthorizationScope `json:"scope"`
}

type verifyServiceTokenResponse struct {
	Allowed              bool     `json:"allowed"`
	TokenID              string   `json:"token_id"`
	TokenName            string   `json:"token_name"`
	OperatorLabel        string   `json:"operator_label"`
	ActorUserID          string   `json:"actor_user_id"`
	Product              string   `json:"product"`
	Scopes               []string `json:"scopes"`
	EffectivePermissions []string `json:"effective_permissions"`
	ExpiresAt            string   `json:"expires_at"`
	CheckedAt            string   `json:"checked_at"`
}

func (h *Handler) verifyPlatformServiceToken(writer http.ResponseWriter, request *http.Request) {
	audit := auditFrom(request.Context())
	audit.serviceID, audit.keyID = request.Header.Get(contract.ServiceIDHeader), request.Header.Get(contract.KeyIDHeader)
	timestamp, nonce, signature := request.Header.Get(contract.TimestampHeader), request.Header.Get(contract.NonceHeader), request.Header.Get(contract.SignatureHeader)
	if audit.serviceID == "" || audit.keyID == "" || timestamp == "" || nonce == "" || signature == "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token verification headers are invalid")
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 16<<10)
	rawBody, err := io.ReadAll(request.Body)
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token verification request is invalid")
		return
	}
	var body verifyServiceTokenRequest
	decoder := json.NewDecoder(bytes.NewReader(rawBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token verification request is invalid")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token verification request is invalid")
		return
	}
	clientID, clientSecret, ok := request.BasicAuth()
	if !ok || clientID != audit.serviceID {
		writeError(writer, request, http.StatusUnauthorized, "CLIENT_AUTH_FAILED", "client authentication failed")
		return
	}
	bodyHash := sha256.Sum256(rawBody)
	pathAndQuery := request.URL.EscapedPath()
	if request.URL.RawQuery != "" {
		pathAndQuery += "?" + request.URL.RawQuery
	}
	if err := h.flow.AuthenticateServiceRequest(request.Context(), identity.ServiceRequestCredentials{
		HTTPMethod:     request.Method,
		ClientID:       audit.serviceID,
		ClientSecret:   clientSecret,
		KeyID:          audit.keyID,
		Timestamp:      timestamp,
		Nonce:          nonce,
		Signature:      signature,
		BodyHash:       bodyHash[:],
		PathAndQuery:   pathAndQuery,
		NonceNamespace: "service_token",
	}); err != nil {
		if errors.Is(err, identity.ErrUnauthorized) {
			h.writeFlowError(writer, request, identity.ErrServiceAuthentication)
			return
		}
		h.writeFlowError(writer, request, err)
		return
	}

	product := strings.TrimSpace(body.Product)
	scopeProduct := optionalString(body.Scope.ProductCode)
	if product == "" {
		product = scopeProduct
	} else if scopeProduct != "" && scopeProduct != product {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token product does not match requested scope")
		return
	}

	decision, err := servicetoken.Verify(request.Context(), h.database, servicetoken.VerifyInput{
		Token:          body.Token,
		Product:        product,
		PermissionCode: body.PermissionCode,
		ScopeKind:      body.Scope.Kind,
		ResourceType:   optionalString(body.Scope.ResourceType),
		ResourceID:     optionalString(body.Scope.ResourceID),
		ServiceID:      audit.serviceID,
		RequestID:      audit.requestID,
	})
	if err != nil {
		switch {
		case errors.Is(err, servicetoken.ErrTokenInvalid):
			writeError(writer, request, http.StatusUnauthorized, "SERVICE_TOKEN_INVALID", "platform service token is invalid, expired, or revoked")
		case errors.Is(err, servicetoken.ErrForbidden):
			writeError(writer, request, http.StatusForbidden, "PERMISSION_DENIED", "platform service token permission or scope is not granted")
		case errors.Is(err, servicetoken.ErrInvalid):
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "service token verification request is invalid")
		default:
			h.writeFlowError(writer, request, err)
		}
		return
	}

	audit.subjectUserID = maskSubject(decision.ActorUserID)
	writeSuccess(writer, request, http.StatusOK, verifyServiceTokenResponse{
		Allowed:              true,
		TokenID:              decision.TokenID,
		TokenName:            decision.TokenName,
		OperatorLabel:        decision.OperatorLabel,
		ActorUserID:          decision.ActorUserID,
		Product:              decision.Product,
		Scopes:               decision.Scopes,
		EffectivePermissions: decision.EffectivePermissions,
		ExpiresAt:            decision.ExpiresAt.Format("2006-01-02T15:04:05.999999999Z07:00"),
		CheckedAt:            decision.CheckedAt.Format("2006-01-02T15:04:05.999999999Z07:00"),
	})
}
