package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"henukit.dev/console-gateway/internal/contract"
	"henukit.dev/console-gateway/internal/platformcore"
	quizcraftapi "henukit.dev/console-gateway/internal/quizcraft"
)

type quizcraftAuthorizer interface {
	CheckQuizcraft(context.Context, string, string, string) error
}

type quizcraftClient interface {
	Request(context.Context, string, string, string, string, string, string, []byte) (int, []byte, error)
}

type quizcraftAuditClient interface {
	RequestWithTokenAudit(context.Context, string, string, string, string, string, string, []byte, *quizcraftapi.TokenAudit) (int, []byte, error)
}

type workshopWhoamiToken struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	OperatorLabel string `json:"operator_label"`
}

type workshopWhoamiUser struct {
	ID string `json:"id"`
}

type workshopWhoamiResponse struct {
	AuthType    string                  `json:"auth_type"`
	User        workshopWhoamiUser      `json:"user"`
	Token       *workshopWhoamiToken    `json:"token,omitempty"`
	Permissions []string                `json:"permissions"`
	Scopes      []contract.ConsoleScope `json:"scopes"`
	ExpiresAt   time.Time               `json:"expires_at"`
}

func quizcraftScope(bank string) map[string]string {
	if bank != "" {
		return map[string]string{
			"kind":          "resource",
			"product_code":  "quizcraft",
			"resource_type": "bank",
			"resource_id":   bank,
		}
	}
	return map[string]string{"kind": "product", "product_code": "quizcraft"}
}

func (h *Handler) quizcraftWhoami(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, r, http.StatusNotFound, "NOT_FOUND", "未找到此操作")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(body) > 0 {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "题库请求内容无效，请检查后重试")
		return
	}
	if bearer, hasBearer := serviceTokenBearerFromContext(r.Context()); hasBearer {
		decision, ok := h.verifyOptInServiceToken(w, r, bearer, "quizcraft", "", quizcraftScope(""))
		if !ok {
			return
		}
		product := "quizcraft"
		writeJSON(w, r, http.StatusOK, workshopWhoamiResponse{
			AuthType: "service_token",
			User:     workshopWhoamiUser{ID: decision.ActorUserID},
			Token: &workshopWhoamiToken{
				ID:            decision.TokenID,
				Name:          decision.TokenName,
				OperatorLabel: decision.OperatorLabel,
			},
			Permissions: decision.EffectivePermissions,
			Scopes:      []contract.ConsoleScope{{Kind: "product", ProductCode: &product}},
			ExpiresAt:   decision.ExpiresAt,
		})
		return
	}

	value, ok := h.readSession(w, r)
	if !ok {
		return
	}
	authorizer, ok := h.platform.(quizcraftAuthorizer)
	if !ok {
		h.writePlatformError(w, r, platformcore.ErrForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sessionVerificationTimeout)
	defer cancel()
	readErr := authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.read", "")
	writeErr := authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.write", "")
	publishErr := authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.publish", "")
	for _, checkErr := range []error{readErr, writeErr, publishErr} {
		if errors.Is(checkErr, platformcore.ErrUnauthorized) {
			h.clearSession(w)
			h.writePlatformError(w, r, platformcore.ErrUnauthorized)
			return
		}
	}
	for _, checkErr := range []error{readErr, writeErr, publishErr} {
		if checkErr != nil && !errors.Is(checkErr, platformcore.ErrForbidden) {
			h.unavailable(w, r, checkErr)
			return
		}
	}
	perms := make([]string, 0, 3)
	if readErr == nil {
		perms = append(perms, "quizcraft.workshop.read")
	}
	if writeErr == nil {
		perms = append(perms, "quizcraft.workshop.write")
	}
	if publishErr == nil {
		perms = append(perms, "quizcraft.workshop.publish")
	}
	if len(perms) == 0 {
		h.writePlatformError(w, r, platformcore.ErrForbidden)
		return
	}
	product := "quizcraft"
	writeJSON(w, r, http.StatusOK, workshopWhoamiResponse{
		AuthType:    "console_session",
		User:        workshopWhoamiUser{ID: value.UserID},
		Permissions: perms,
		Scopes:      []contract.ConsoleScope{{Kind: "product", ProductCode: &product}},
		ExpiresAt:   value.ExpiresAt,
	})
}

func (h *Handler) quizcraftManagement(w http.ResponseWriter, r *http.Request) {
	if isUnconfigured(h.quizcraft) {
		writeError(w, r, 404, "NOT_FOUND", "此功能暂未开放")
		return
	}
	path := "/" + chi.URLParam(r, "*")
	if path == "/whoami" {
		h.quizcraftWhoami(w, r)
		return
	}

	bearer, hasBearer := serviceTokenBearerFromContext(r.Context())
	var actorUserID string
	var sessionExchangeToken string
	var tokenAudit *quizcraftapi.TokenAudit

	if !hasBearer {
		value, ok := h.readSession(w, r)
		if !ok {
			return
		}
		actorUserID = value.UserID
		sessionExchangeToken = value.ExchangeToken
	}

	permission, bank, valid := quizcraftapi.Match(r.Method, path)
	if !valid {
		writeError(w, r, 404, "NOT_FOUND", "未找到此操作")
		return
	}
	readOnly := permission == "quizcraft.workshop.read"
	if r.Method != "GET" {
		if !hasBearer && !sameOriginAllowed(r) {
			writeError(w, r, 403, "ORIGIN_DENIED", "请求来源无效，请从控制台重新提交")
			return
		}
		if strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]) != "application/json" {
			writeError(w, r, 400, "INVALID_REQUEST", "请使用有效的题库请求内容")
			return
		}
		if !readOnly {
			if n := len(r.Header.Get("Idempotency-Key")); n < 16 || n > 160 {
				writeError(w, r, 400, "INVALID_IDEMPOTENCY_KEY", "请求标识无效，请重新提交")
				return
			}
		}
	}

	if hasBearer {
		decision, ok := h.verifyOptInServiceToken(w, r, bearer, "quizcraft", permission, quizcraftScope(bank))
		if !ok {
			return
		}
		actorUserID = decision.ActorUserID
		tokenAudit = &quizcraftapi.TokenAudit{
			TokenID:       decision.TokenID,
			TokenName:     decision.TokenName,
			OperatorLabel: decision.OperatorLabel,
		}
	} else {
		authorizer, ok := h.platform.(quizcraftAuthorizer)
		if !ok {
			h.writePlatformError(w, r, platformcore.ErrForbidden)
			return
		}
		if err := authorizer.CheckQuizcraft(r.Context(), sessionExchangeToken, permission, bank); err != nil {
			h.writePlatformError(w, r, err)
			return
		}
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, (2<<20)+1))
	if err != nil || len(body) > 2<<20 {
		writeError(w, r, 413, "REQUEST_TOO_LARGE", "请求内容过大，请联系管理员处理后重试")
		return
	}
	if (r.Method == "GET" && len(body) > 0) || (r.Method != "GET" && !json.Valid(body)) {
		writeError(w, r, 400, "INVALID_REQUEST", "题库请求内容无效，请检查后重试")
		return
	}

	var status int
	var raw []byte
	if tokenAudit != nil {
		auditClient, ok := h.quizcraft.(quizcraftAuditClient)
		if !ok {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "题库服务暂时不可用，请稍后重试")
			return
		}
		status, raw, err = auditClient.RequestWithTokenAudit(r.Context(), r.Method, path, actorUserID, permission, bank, r.Header.Get("Idempotency-Key"), body, tokenAudit)
	} else {
		status, raw, err = h.quizcraft.Request(r.Context(), r.Method, path, actorUserID, permission, bank, r.Header.Get("Idempotency-Key"), body)
	}
	if err != nil {
		h.logger.Error("quizcraft_management_unavailable", "request_id", requestID(r), "error", err)
		writeError(w, r, 503, "DEPENDENCY_UNAVAILABLE", "题库服务暂时不可用，请稍后重试")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
