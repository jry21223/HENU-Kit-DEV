package quizcraft

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type nodePrecheckContextKey struct{}

func validateNodePrecheckConfig(config PracticeHTTPConfig) error {
	if (config.NodePrecheckClientID == "") != (len(config.NodePrecheckKeys) == 0) || (config.NodePrecheckEnabled && len(config.NodePrecheckKeys) == 0) {
		return errors.New("invalid configuration: restricted-node precheck requires a dedicated client and key ring")
	}
	if config.NodePrecheckClientID != "" && (config.NodePrecheckClientID == config.ConsoleManagementClientID ||
		config.NodePrecheckClientID == config.SummaryClientID ||
		config.NodePrecheckClientID == config.CatalogClientID ||
		config.NodePrecheckClientID == config.PortalCommandClientID) {
		return errors.New("invalid configuration: restricted-node precheck client must be separate from other service clients")
	}
	for id, secret := range config.NodePrecheckKeys {
		if id == "" || len(secret) < 32 ||
			secret == string(config.AuthHMACSecret) ||
			secret == string(config.CutoverEvidenceSecret) ||
			secret == config.PlatformClientSecret ||
			secret == string(config.SessionEncryptionKey) {
			return errors.New("invalid configuration: restricted-node precheck key ring is invalid or shared")
		}
		for _, ring := range []map[string]string{config.ConsoleManagementKeys, config.SummaryKeys, config.CatalogKeys, config.PortalCommandKeys} {
			for _, other := range ring {
				if hmac.Equal([]byte(secret), []byte(other)) {
					return errors.New("invalid configuration: restricted-node precheck keys must not be shared")
				}
			}
		}
	}
	return nil
}

func (service *practiceHTTP) registerNodePrecheck(router chi.Router) {
	node := router.With(service.authenticateNodePrecheck)
	node.Post("/api/v1/node/precheck/tasks/{task_id}/claim", service.nodePrecheckClaim)
	node.Post("/api/v1/node/precheck/tasks/{task_id}/renew", service.nodePrecheckRenew)
	node.Get("/api/v1/node/precheck/objects/{object_ref}", service.nodePrecheckReadObject)
	node.Post("/api/v1/node/precheck/tasks/{task_id}/result", service.nodePrecheckSubmitResult)
	node.Post("/api/v1/node/precheck/tasks/{task_id}/isolate", service.nodePrecheckIsolate)
}

func (service *practiceHTTP) authenticateNodePrecheck(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reject := func() {
			writeError(w, http.StatusUnauthorized, "invalid_node_auth", "restricted-node authentication is invalid")
		}
		client, provided, basic := r.BasicAuth()
		key, known := service.nodePrecheckKeys[r.Header.Get("X-Key-Id")]
		if !basic || !known || client != service.nodePrecheckClientID || client != r.Header.Get("X-Service-Id") || !hmac.Equal([]byte(provided), []byte(key)) {
			reject()
			return
		}
		nodeUUID, err := uuid.Parse(r.Header.Get("X-Node-Id"))
		if err != nil || nodeUUID == uuid.Nil || nodeUUID.String() != r.Header.Get("X-Node-Id") {
			reject()
			return
		}
		ts, err := strconv.ParseInt(r.Header.Get("X-Timestamp"), 10, 64)
		if err != nil || absInt64(service.now().Unix()-ts) > 300 {
			reject()
			return
		}
		nonce := r.Header.Get("X-Nonce")
		decoded, err := base64.RawURLEncoding.DecodeString(nonce)
		if err != nil || len(decoded) != 24 {
			reject()
			return
		}
		const maxNodeBody = DefaultNodePrecheckMaxReportBytes + 65536
		body, err := io.ReadAll(io.LimitReader(r.Body, maxNodeBody+1))
		if err != nil || len(body) > maxNodeBody {
			writeError(w, http.StatusRequestEntityTooLarge, "report_too_large", "node precheck request body exceeds limit")
			return
		}
		if r.Method == http.MethodGet && len(body) != 0 {
			reject()
			return
		}
		objectGrant := r.Header.Get("X-Object-Grant")
		expectedSig := signNodePrecheckRequest(key, r.Method, r.URL.RequestURI(), r.Header.Get("X-Timestamp"), nonce, body, nodeUUID.String(), objectGrant)
		if !hmac.Equal([]byte(r.Header.Get("X-Signature")), []byte(expectedSig)) {
			reject()
			return
		}
		accepted, err := service.recordNodePrecheckNonce(r.Context(), client, r.Header.Get("X-Key-Id"), nonce)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "authorization_unavailable", "node replay protection is unavailable")
			return
		}
		if !accepted {
			writeError(w, http.StatusConflict, "service_replay", "node nonce was already used")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), nodePrecheckContextKey{}, nodeUUID.String())))
	})
}

func (service *practiceHTTP) recordNodePrecheckNonce(ctx context.Context, client, keyID, nonce string) (bool, error) {
	if service.nodePrecheckNonceRecorder != nil {
		return service.nodePrecheckNonceRecorder(ctx, client, keyID, nonce)
	}
	if service.database == nil {
		return false, errors.New("database unavailable for replay protection")
	}
	result, err := service.database.Exec(ctx, `INSERT INTO quizcraft_service_nonces(client_id,key_id,nonce) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, client, keyID, nonce)
	if err != nil {
		return false, err
	}
	if result.RowsAffected() != 1 {
		return false, nil
	}
	_, _ = service.database.Exec(ctx, `DELETE FROM quizcraft_service_nonces WHERE received_at < now()-interval '10 minutes'`)
	return true, nil
}

func (service *practiceHTTP) nodePrecheckClaim(writer http.ResponseWriter, request *http.Request) {
	nodeID, _ := request.Context().Value(nodePrecheckContextKey{}).(string)
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	var input struct {
		WorkerID string `json:"worker_id"`
	}
	if err := decodeStrictJSONBody(request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "claim body is invalid")
		return
	}
	claim, err := service.nodePrecheck.ClaimTask(request.Context(), taskID, nodeID, input.WorkerID)
	if err != nil {
		writeNodePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: claim})
}

func (service *practiceHTTP) nodePrecheckRenew(writer http.ResponseWriter, request *http.Request) {
	nodeID, _ := request.Context().Value(nodePrecheckContextKey{}).(string)
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	var input struct {
		WorkerID        string `json:"worker_id"`
		Attempt         int64  `json:"attempt"`
		RouteGeneration int64  `json:"route_generation"`
	}
	if err := decodeStrictJSONBody(request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "renew body is invalid")
		return
	}
	renewed, err := service.nodePrecheck.RenewLease(request.Context(), taskID, nodeID, input.WorkerID, input.Attempt, input.RouteGeneration)
	if err != nil {
		writeNodePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: renewed})
}

func (service *practiceHTTP) nodePrecheckReadObject(writer http.ResponseWriter, request *http.Request) {
	nodeID, _ := request.Context().Value(nodePrecheckContextKey{}).(string)
	objectRef := chi.URLParam(request, "object_ref")
	grantToken := request.Header.Get("X-Object-Grant")
	if objectRef == "" || grantToken == "" {
		writeError(writer, http.StatusForbidden, "object_denied", "restricted object grant is required")
		return
	}
	payload, payloadSHA, err := service.nodePrecheck.ReadObjectWithGrant(request.Context(), nodeID, objectRef, grantToken)
	if err != nil {
		writeNodePrecheckError(writer, err)
		return
	}
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	writer.Header().Set("X-Payload-SHA256", payloadSHA)
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(payload)
}

func (service *practiceHTTP) nodePrecheckSubmitResult(writer http.ResponseWriter, request *http.Request) {
	nodeID, _ := request.Context().Value(nodePrecheckContextKey{}).(string)
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	var submission NodePrecheckResultSubmission
	dec := json.NewDecoder(request.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&submission); err != nil || ensureJSONEOF(dec) != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "result submission body is invalid")
		return
	}
	view, err := service.nodePrecheck.SubmitResult(request.Context(), taskID, nodeID, submission)
	if err != nil {
		writeNodePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: view})
}

func (service *practiceHTTP) nodePrecheckIsolate(writer http.ResponseWriter, request *http.Request) {
	nodeID, _ := request.Context().Value(nodePrecheckContextKey{}).(string)
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	var input struct {
		WorkerID        string `json:"worker_id"`
		Attempt         int64  `json:"attempt"`
		RouteGeneration int64  `json:"route_generation"`
		ReasonCode      string `json:"reason_code"`
	}
	if err := decodeStrictJSONBody(request, &input); err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_request", "isolate body is invalid")
		return
	}
	view, err := service.nodePrecheck.IsolateTask(request.Context(), taskID, nodeID, input.WorkerID, input.Attempt, input.RouteGeneration, input.ReasonCode)
	if err != nil {
		writeNodePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: view})
}

func writeNodePrecheckError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNodePrecheckInvalidInput):
		writeError(writer, http.StatusBadRequest, "invalid_request", "node precheck request is invalid")
	case errors.Is(err, ErrNodeRevoked):
		writeError(writer, http.StatusForbidden, "node_revoked", "restricted node is revoked")
	case errors.Is(err, ErrNodePrecheckNodeIneligible):
		writeError(writer, http.StatusForbidden, "node_ineligible", "restricted node is not eligible for precheck")
	case errors.Is(err, ErrNodePrecheckObjectDenied):
		writeError(writer, http.StatusForbidden, "object_denied", "restricted object grant is denied or expired")
	case errors.Is(err, ErrNodePrecheckTaskNotFound):
		writeError(writer, http.StatusNotFound, "task_not_found", "precheck task was not found")
	case errors.Is(err, ErrNodePrecheckRouteRevoked):
		writeError(writer, http.StatusConflict, "route_revoked", "precheck route generation was revoked")
	case errors.Is(err, ErrNodePrecheckLeaseHeld):
		writeError(writer, http.StatusConflict, "lease_held", "precheck task lease is held by another worker")
	case errors.Is(err, ErrNodePrecheckStaleAttempt):
		writeError(writer, http.StatusConflict, "stale_attempt", "precheck lease attempt is stale or expired")
	case errors.Is(err, ErrNodePrecheckTaskCompleted):
		writeError(writer, http.StatusConflict, "task_completed", "precheck task is already completed")
	case errors.Is(err, ErrNodePrecheckConflictingResult):
		writeError(writer, http.StatusConflict, "conflicting_result", "duplicate submission conflicts with committed report")
	case errors.Is(err, ErrNodePrecheckReportTooLarge):
		writeError(writer, http.StatusRequestEntityTooLarge, "report_too_large", "precheck report exceeds maximum allowed size")
	case errors.Is(err, ErrNodePrecheckInputSubstituted):
		writeError(writer, http.StatusUnprocessableEntity, "input_substituted", "precheck payload or source digest mismatch")
	case errors.Is(err, ErrNodePrecheckRulesChanged):
		writeError(writer, http.StatusUnprocessableEntity, "rules_changed", "precheck rules version mismatch")
	case errors.Is(err, ErrNodePrecheckTamperedReport):
		writeError(writer, http.StatusUnprocessableEntity, "tampered_report", "precheck report failed read-only integrity checks")
	default:
		writeError(writer, http.StatusServiceUnavailable, "precheck_unavailable", "restricted-node precheck is temporarily unavailable")
	}
}
