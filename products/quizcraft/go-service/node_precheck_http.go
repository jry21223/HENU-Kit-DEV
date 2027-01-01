package quizcraft

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type nodePrecheckFallbackRequest struct {
	Reason string `json:"reason"`
}

func (service *practiceHTTP) listWorkshopPrecheckTasks(writer http.ResponseWriter, request *http.Request) {
	bankID, ok := service.workshopPrecheckBankRead(writer, request)
	if !ok {
		return
	}
	tasks := []NodePrecheckTaskView{}
	if service.nodePrecheck != nil {
		tasks = service.nodePrecheck.ListTasks(bankID)
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: tasks})
}

func (service *practiceHTTP) createWorkshopPrecheckTask(writer http.ResponseWriter, request *http.Request) {
	bankID, err := uuid.Parse(chi.URLParam(request, "bank_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_bank_id", "bank_id must be a UUID")
		return
	}
	actor, _, ok := service.workshopActor(writer, request, NodePrecheckPermission, &bankID, false)
	if !ok {
		return
	}
	if actor.userID == nil {
		writeError(writer, http.StatusUnauthorized, "authentication_required", "sign in to use isolated precheck")
		return
	}
	var input importWorkshopVersionRequest
	if _, err := decodeBody(request, &input); err != nil || input.ExpectedVersion == nil || *input.ExpectedVersion < 0 || !sha256Pattern.MatchString(input.SourceSHA256) || len(input.Questions) == 0 {
		writeError(writer, http.StatusBadRequest, "invalid_request", "Workshop isolated precheck body is invalid")
		return
	}
	var bankKey, name string
	if err := service.database.QueryRow(request.Context(), `SELECT bank_key,name FROM quizcraft_banks WHERE id=$1`, bankID).Scan(&bankKey, &name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(writer, http.StatusNotFound, "bank_not_found", "Workshop bank was not found")
		} else {
			writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft Workshop is temporarily unavailable")
		}
		return
	}
	if service.nodePrecheck == nil {
		writeError(writer, http.StatusForbidden, "node_precheck_disabled", "isolated node precheck is disabled")
		return
	}
	documentQuestions := make([]map[string]any, 0, len(input.Questions))
	for _, question := range input.Questions {
		documentQuestions = append(documentQuestions, map[string]any{
			"id":         question.SourceQuestionID,
			"type":       question.Type,
			"chapter_id": question.ChapterID,
			"chapter":    question.Chapter,
			"content":    question.Content,
			"options":    question.Options,
			"answer":     question.Answer,
			"analysis":   question.Analysis,
		})
	}
	source, _ := json.Marshal(map[string]any{
		"meta":      map[string]any{"name": name, "version": "workshop"},
		"questions": documentQuestions,
	})
	view, _, enqueueErr := service.nodePrecheck.EnqueueTask(request.Context(), EnqueuePrecheckTaskInput{
		BankID:       bankID,
		BankKey:      bankKey,
		ActorUserID:  *actor.userID,
		Permission:   NodePrecheckPermission,
		SourceSHA256: input.SourceSHA256,
		Payload:      source,
	})
	if enqueueErr != nil {
		writeConsolePrecheckError(writer, enqueueErr)
		return
	}
	writeJSON(writer, http.StatusAccepted, responseEnvelope{RequestID: requestID(), Data: view})
}

func (service *practiceHTTP) getWorkshopPrecheckTask(writer http.ResponseWriter, request *http.Request) {
	bankID, ok := service.workshopPrecheckBankRead(writer, request)
	if !ok {
		return
	}
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	if service.nodePrecheck == nil {
		writeError(writer, http.StatusNotFound, "task_not_found", "precheck task was not found")
		return
	}
	view, err := service.nodePrecheck.GetTask(bankID, taskID)
	if err != nil {
		writeConsolePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: view})
}

func (service *practiceHTTP) fallbackWorkshopPrecheckTask(writer http.ResponseWriter, request *http.Request) {
	bankID, ok := service.workshopPrecheckBankRead(writer, request)
	if !ok {
		return
	}
	taskID, err := uuid.Parse(chi.URLParam(request, "task_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_task_id", "task_id must be a UUID")
		return
	}
	var input nodePrecheckFallbackRequest
	if err := decodeStrictJSONBody(request, &input); err != nil || len([]rune(strings.TrimSpace(input.Reason))) > 200 {
		writeError(writer, http.StatusBadRequest, "invalid_request", "fallback request body is invalid")
		return
	}
	if service.nodePrecheck == nil {
		writeError(writer, http.StatusNotFound, "task_not_found", "precheck task was not found")
		return
	}
	view, err := service.nodePrecheck.FallbackToCloud(request.Context(), bankID, taskID, strings.TrimSpace(input.Reason))
	if err != nil {
		writeConsolePrecheckError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, responseEnvelope{RequestID: requestID(), Data: view})
}

func (service *practiceHTTP) workshopPrecheckBankRead(writer http.ResponseWriter, request *http.Request) (uuid.UUID, bool) {
	bankID, err := uuid.Parse(chi.URLParam(request, "bank_id"))
	if err != nil {
		writeError(writer, http.StatusBadRequest, "invalid_bank_id", "bank_id must be a UUID")
		return uuid.Nil, false
	}
	if _, _, ok := service.workshopActor(writer, request, NodePrecheckPermission, &bankID, false); !ok {
		return uuid.Nil, false
	}
	var exists bool
	if err := service.database.QueryRow(request.Context(), `SELECT EXISTS(SELECT 1 FROM quizcraft_banks WHERE id=$1)`, bankID).Scan(&exists); err != nil {
		writeError(writer, http.StatusServiceUnavailable, "database_unavailable", "QuizCraft Workshop is temporarily unavailable")
		return uuid.Nil, false
	}
	if !exists {
		writeError(writer, http.StatusNotFound, "bank_not_found", "Workshop bank was not found")
		return uuid.Nil, false
	}
	return bankID, true
}

func decodeStrictJSONBody(request *http.Request, target any) error {
	raw, err := decodeBody(request, target)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	return ensureJSONEOF(dec)
}

func writeConsolePrecheckError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNodePrecheckDisabled):
		writeError(writer, http.StatusForbidden, "node_precheck_disabled", "isolated node precheck is disabled")
	case errors.Is(err, ErrRealBankOutOfCloudDenied):
		writeError(writer, http.StatusForbidden, "real_bank_out_of_cloud_denied", "real or non-allowlisted bank cannot leave cloud")
	case errors.Is(err, ErrNodePrecheckPermissionDenied):
		writeError(writer, http.StatusForbidden, "scope_denied", "precheck task requires quizcraft.workshop.read permission")
	case errors.Is(err, ErrPrecheckInputTooLarge):
		writeError(writer, http.StatusRequestEntityTooLarge, "body_too_large", "precheck payload exceeds maximum supported size")
	case errors.Is(err, ErrNodePrecheckInvalidInput):
		writeError(writer, http.StatusBadRequest, "invalid_request", "precheck task request is invalid")
	case errors.Is(err, ErrNodePrecheckTaskNotFound):
		writeError(writer, http.StatusNotFound, "task_not_found", "precheck task was not found")
	case errors.Is(err, ErrNodePrecheckTaskCompleted):
		writeError(writer, http.StatusConflict, "task_completed", "precheck task is already completed")
	case errors.Is(err, ErrNodePrecheckObjectExpired):
		writeError(writer, http.StatusConflict, "object_expired", "ephemeral precheck payload expired; re-run cloud precheck directly")
	default:
		writeError(writer, http.StatusServiceUnavailable, "precheck_unavailable", "QuizCraft precheck is temporarily unavailable")
	}
}
