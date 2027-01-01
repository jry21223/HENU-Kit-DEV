package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	accountportfolioapi "henukit.dev/console-gateway/internal/accountportfolio"
	"henukit.dev/console-gateway/internal/contract"
	foodapi "henukit.dev/console-gateway/internal/food"
	libraryapi "henukit.dev/console-gateway/internal/library"
	noticeapi "henukit.dev/console-gateway/internal/notice"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

const (
	sessionCookie              = "__Host-henukit_console_session"
	oauthFlowCookie            = "__Host-henukit_console_oauth"
	stateTTL                   = 5 * time.Minute
	sessionVerificationTimeout = 3 * time.Second
	maxPublicPointValue        = int64(9_007_199_254_740_991)
	membershipAggregateTimeout = 3 * time.Second
)

type platformClient interface {
	ExchangeCode(context.Context, string, string, string, string) (platformcore.Exchange, error)
	CheckOverview(context.Context, string) error
	CheckPlatformOperations(context.Context, string) error
	CheckPlatformOperationsWrite(context.Context, string) error
	PlatformOperations(context.Context, string, platformcore.PlatformOperationPages) (json.RawMessage, error)
	Roles(context.Context, string) (json.RawMessage, error)
	UpdateInbox(context.Context, string, string, string, []byte) (json.RawMessage, error)
	SearchPlatformOperationAccounts(context.Context, string, []byte) (json.RawMessage, error)
	RevokeSession(context.Context, string, string, string, []byte) (json.RawMessage, error)
	UpdateAccess(context.Context, string, string, string, []byte) (json.RawMessage, error)
	ControlWorker(context.Context, string, string, string, []byte) (json.RawMessage, error)
	OperationStatus(context.Context, string, string, string) (json.RawMessage, error)
	AccountLookup(context.Context, string, []byte) (json.RawMessage, error)
	UserIdentities(context.Context, string, string, []string) (json.RawMessage, error)
	MembershipAccounts(context.Context, string, []byte) (json.RawMessage, error)
	CheckNotice(context.Context, string, string) error
	CheckLibrary(context.Context, string, string) error
	CheckFood(context.Context, string, string) error
	CheckAccount(context.Context, string, string) error
}

type noticeClient interface {
	Snapshot(context.Context, string) (json.RawMessage, error)
	Sources(context.Context, string) (json.RawMessage, error)
	CreateSource(context.Context, string, string, []byte) (json.RawMessage, error)
	CreateVersion(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Review(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Distribute(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Operation(context.Context, string, string, string) (json.RawMessage, error)
}

type libraryClient interface {
	Readiness(context.Context, string) (json.RawMessage, error)
	Workspace(context.Context, string) (json.RawMessage, error)
	Command(context.Context, string, string, []byte) (json.RawMessage, error)
	Operation(context.Context, string, string, string) (json.RawMessage, error)
	ListSubmissions(context.Context, string, string, int) (json.RawMessage, error)
	GetSubmission(context.Context, string, string) (json.RawMessage, error)
	CreateSubmissionDownloadGrant(context.Context, string, string) (json.RawMessage, error)
	ApproveSubmission(context.Context, string, string, string, []byte) (json.RawMessage, error)
	RejectSubmission(context.Context, string, string, string, []byte) (json.RawMessage, error)
	RetrySubmissionPR(context.Context, string, string, string, []byte) (json.RawMessage, error)
	ListContributionSeasons(context.Context, string) (json.RawMessage, error)
	CreateContributionSeason(context.Context, string, string, []byte) (json.RawMessage, error)
	UpdateContributionSeason(context.Context, string, string, string, []byte) (json.RawMessage, error)
	ListMaterials(context.Context, string, int, string) (json.RawMessage, error)
	GetMaterialAccessStatus(context.Context, string, string) (json.RawMessage, error)
	Audit(context.Context, string, int, string) (json.RawMessage, error)
	DryRunMaterialChangeRequest(context.Context, string, []byte) (json.RawMessage, error)
	ConfirmMaterialChangeRequest(context.Context, string, string, []byte) (json.RawMessage, error)
	GetMaterialChangeRequest(context.Context, string, string) (json.RawMessage, error)
	DryRunReleaseChangeRequest(context.Context, string, []byte) (json.RawMessage, error)
	ConfirmReleaseChangeRequest(context.Context, string, string, []byte) (json.RawMessage, int, error)
	GetReleaseChangeRequest(context.Context, string, string) (json.RawMessage, error)
	ListReleaseEvidence(context.Context, string, int) (json.RawMessage, error)
	GetReleaseEvidence(context.Context, string, string) (json.RawMessage, error)
	ListCoverTasks(context.Context, string, string, int) (json.RawMessage, error)
	GetCoverTask(context.Context, string, string) (json.RawMessage, error)
	RetryCoverTask(context.Context, string, string, string, []byte) (json.RawMessage, error)
	GetCoverTaskRetryOperation(context.Context, string, string) (json.RawMessage, error)
}

type foodClient interface {
	Workspace(context.Context, string, string) (json.RawMessage, error)
	Command(context.Context, string, string, []byte) (json.RawMessage, error)
	Operation(context.Context, string, string, string) (json.RawMessage, error)
}

type accountPortfolioClient interface {
	Operation(context.Context, string, string, string) (json.RawMessage, error)
	Membership(context.Context, string, string) (json.RawMessage, error)
	Points(context.Context, string, string, url.Values) (json.RawMessage, error)
	Memberships(context.Context, string, url.Values) (json.RawMessage, error)
	MembershipOrders(context.Context, string, url.Values) (json.RawMessage, error)
	Grant(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Revoke(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Adjust(context.Context, string, string, []byte) (json.RawMessage, error)
	Tickets(context.Context, string) (json.RawMessage, error)
	Ticket(context.Context, string, string) (json.RawMessage, error)
	Reply(context.Context, string, string, string, []byte) (json.RawMessage, error)
	Transition(context.Context, string, string, string, []byte) (json.RawMessage, error)
	CloseMembershipOrder(context.Context, string, string, string, []byte) (json.RawMessage, error)
	RefundMembershipOrder(context.Context, string, string, string, []byte) (json.RawMessage, error)
	MembershipOrderRefund(context.Context, string, string, string) (json.RawMessage, error)
}

type accountMembershipMutation uint8

const (
	accountMembershipGrant accountMembershipMutation = iota
	accountMembershipRevocation
)

type accountResultMessages struct {
	notFoundCode    string
	notFoundMessage string
	conflictCode    string
	conflictMessage string
	invalidMessage  string
}

var (
	accountTicketResultMessages = accountResultMessages{
		notFoundCode:    "ACCOUNT_TICKET_NOT_FOUND",
		notFoundMessage: "未找到该工单，请刷新后重试",
		conflictCode:    "ACCOUNT_TICKET_CONFLICT",
		conflictMessage: "工单内容有更新，请刷新后重试",
		invalidMessage:  "工单请求内容无效，请检查后重试",
	}
	accountMembershipResultMessages = accountResultMessages{
		notFoundCode:    "ACCOUNT_MEMBERSHIP_NOT_FOUND",
		notFoundMessage: "该用户还未开通会员账户，无法发放权益",
		conflictCode:    "ACCOUNT_MEMBERSHIP_CONFLICT",
		conflictMessage: "会员账户内容有更新，请刷新后重试",
		invalidMessage:  "会员操作内容无效，请检查后重试",
	}
	accountPointResultMessages = accountResultMessages{
		notFoundCode:    "ACCOUNT_POINTS_NOT_FOUND",
		notFoundMessage: "未找到该积分账户，请刷新后重试",
		conflictCode:    "ACCOUNT_POINTS_CONFLICT",
		conflictMessage: "积分账户有更新，请刷新后重试",
		invalidMessage:  "积分调整内容无效，请检查后重试",
	}
	accountOrderResultMessages = accountResultMessages{
		notFoundCode:    "ACCOUNT_ORDER_NOT_FOUND",
		notFoundMessage: "未找到该订单，请刷新后重试",
		conflictCode:    "ACCOUNT_ORDER_CONFLICT",
		conflictMessage: "订单内容有更新，请刷新后重试",
		invalidMessage:  "订单操作内容无效，请检查后重试",
	}
)

type overviewClient interface {
	Fetch(context.Context, string) contract.ConsoleOverview
}

type Handler struct {
	quizcraft                             quizcraftClient
	career                                careerClient
	campus                                campusClient
	platformOrigin, clientID, redirectURI string
	platform                              platformClient
	notice                                noticeClient
	library                               libraryClient
	food                                  foodClient
	account                               accountPortfolioClient
	overview                              overviewClient
	redis                                 *redis.Client
	codec                                 *session.Codec
	logger                                *slog.Logger
	now                                   func() time.Time
}

type flowState struct {
	Verifier string `json:"verifier"`
	ReturnTo string `json:"return_to"`
}

func New(platformOrigin, clientID, redirectURI string, platform platformClient, notice noticeClient, overview overviewClient, redisClient *redis.Client, codec *session.Codec, logger *slog.Logger, ownerClients ...any) (http.Handler, error) {
	origin, err := url.Parse(platformOrigin)
	redirect, redirectErr := url.Parse(redirectURI)
	originHost := ""
	if origin != nil {
		originHost = strings.TrimRight(origin.Hostname(), ".")
	}
	originOK := err == nil && origin.Host != "" && origin.User == nil && origin.RawQuery == "" && origin.Fragment == "" && !strings.EqualFold(originHost, "platform-core") && (origin.Scheme == "https" || originHost == "localhost" || originHost == "127.0.0.1")
	redirectOK := redirectErr == nil && redirect.Host != "" && (redirect.Scheme == "https" || redirect.Hostname() == "localhost" || redirect.Hostname() == "127.0.0.1")
	if !originOK || !redirectOK || clientID == "" || platform == nil || overview == nil || redisClient == nil || codec == nil {
		return nil, errors.New("invalid console gateway handler configuration")
	}
	if logger == nil {
		logger = slog.Default()
	}
	var library libraryClient
	var food foodClient
	var account accountPortfolioClient
	if len(ownerClients) > 0 && ownerClients[0] != nil {
		library, _ = ownerClients[0].(libraryClient)
	}
	if len(ownerClients) > 1 && ownerClients[1] != nil {
		food, _ = ownerClients[1].(foodClient)
	}
	if len(ownerClients) > 2 && ownerClients[2] != nil {
		account, _ = ownerClients[2].(accountPortfolioClient)
	}
	handler := &Handler{platformOrigin: strings.TrimRight(platformOrigin, "/"), clientID: clientID, redirectURI: redirectURI, platform: platform, notice: notice, library: library, food: food, account: account, overview: overview, redis: redisClient, codec: codec, logger: logger, now: time.Now}
	if len(ownerClients) > 3 {
		handler.quizcraft, _ = ownerClients[3].(quizcraftClient)
	}
	if len(ownerClients) > 4 {
		handler.career, _ = ownerClients[4].(careerClient)
	}
	if len(ownerClients) > 5 {
		handler.campus, _ = ownerClients[5].(campusClient)
	}
	router := chi.NewRouter()
	router.Use(handler.requestContext)
	router.Use(securityHeaders)
	// Service Token Bearer authentication is strictly opt-in per route group.
	// In this rollout, only QuizCraft Workshop routes opt in; every other
	// Console route continues to accept Console Session cookies exclusively.
	router.With(handler.optInServiceTokenBearer).Handle("/api/v1/quizcraft/workshop/*", http.HandlerFunc(handler.quizcraftManagement))
	router.Get(contract.HealthRoute, handler.health)
	router.Get(contract.LoginRoute, handler.login)
	router.Get(contract.CallbackRoute, handler.callback)
	router.Get(contract.SessionRoute, handler.getSession)
	router.Get(contract.OverviewRoute, handler.getOverview)
	router.Get(contract.OperationsRoute, handler.getPlatformOperations)
	router.Get(contract.OperationsRoute+"/roles", handler.listRoles)
	router.Post(contract.OperationsRoute+"/inbox/{item_id}/updates", handler.updateInbox)
	router.Post(contract.AccountSearchRoute, handler.searchPlatformOperationAccounts)
	router.Post(contract.RevokeSessionRoute, handler.revokePlatformSession)
	router.Post(contract.UpdateAccessRoute, handler.updatePlatformAccess)
	router.Post(contract.ControlWorkerRoute, handler.controlPlatformWorker)
	router.Get(contract.OperationStatusRoute, handler.getPlatformOperationStatus)
	router.Post(contract.AccountLookupRoute, handler.lookupAccount)
	router.Get(contract.NoticeSnapshotRoute, handler.getNotices)
	router.Post(contract.NoticeSourceRoute, handler.createNoticeSource)
	router.Get(contract.NoticeSourceRoute, handler.listSources)
	router.Post(contract.NoticeVersionRoute, handler.createNoticeVersion)
	router.Post(contract.NoticeReviewRoute, handler.reviewNoticeVersion)
	router.Post(contract.NoticeDistributionRoute, handler.distributeNoticeVersion)
	router.Get(contract.NoticeOperationRoute, handler.getNoticeOperation)
	router.Get(contract.LibraryReadinessRoute, handler.getLibraryReadiness)
	router.Get(contract.LibraryWorkspaceRoute, handler.getLibraryWorkspace)
	router.Post(contract.LibraryCommandRoute, handler.executeLibraryCommand)
	router.Get(contract.LibraryOperationRoute, handler.getLibraryOperation)
	router.Get("/api/v1/library/submissions", handler.listLibrarySubmissions)
	router.Get("/api/v1/library/submissions/{id}", handler.getLibrarySubmission)
	router.Post("/api/v1/library/submissions/{id}/download-grant", handler.createLibrarySubmissionDownloadGrant)
	router.Post("/api/v1/library/submissions/{id}/approve", handler.approveLibrarySubmission)
	router.Post("/api/v1/library/submissions/{id}/reject", handler.rejectLibrarySubmission)
	router.Post("/api/v1/library/submissions/{id}/retry-pr", handler.retryLibrarySubmissionPR)
	router.Get("/api/v1/library/contribution-seasons", handler.listLibraryContributionSeasons)
	router.Post("/api/v1/library/contribution-seasons", handler.createLibraryContributionSeason)
	router.Patch("/api/v1/library/contribution-seasons/{id}", handler.updateLibraryContributionSeason)
	router.Get(contract.LibraryMaterialsRoute, handler.listLibraryMaterials)
	router.Get(contract.LibraryMaterialAccessStatusRoute, handler.getLibraryMaterialAccessStatus)
	router.Get(contract.LibraryAuditRoute, handler.getLibraryAudit)
	router.Post("/api/v1/library/material-change-requests/dry-run", handler.dryRunLibraryMaterialChangeRequest)
	router.Post("/api/v1/library/material-change-requests", handler.confirmLibraryMaterialChangeRequest)
	router.Get("/api/v1/library/material-change-requests/{request_id}", handler.getLibraryMaterialChangeRequest)
	router.Post("/api/v1/library/release-change-requests/dry-run", handler.dryRunLibraryReleaseChangeRequest)
	router.Post("/api/v1/library/release-change-requests", handler.confirmLibraryReleaseChangeRequest)
	router.Get("/api/v1/library/release-change-requests/{request_id}", handler.getLibraryReleaseChangeRequest)
	router.Get("/api/v1/library/release-evidence", handler.listLibraryReleaseEvidence)
	router.Get("/api/v1/library/release-evidence/{delivery_id}", handler.getLibraryReleaseEvidence)
	router.Get("/api/v1/library/cover-tasks", handler.listLibraryCoverTasks)
	router.Get("/api/v1/library/cover-tasks/operations/retry", handler.getLibraryCoverTaskRetryOperation)
	router.Get("/api/v1/library/cover-tasks/{task_id}", handler.getLibraryCoverTask)
	router.Post("/api/v1/library/cover-tasks/{task_id}/retry", handler.retryLibraryCoverTask)
	router.Get(contract.FoodFactsRoute, handler.getFoodFacts)
	router.Get(contract.FoodWorkspaceRoute, handler.getFoodWorkspace)
	router.Post(contract.FoodCommandRoute, handler.executeFoodCommand)
	router.Get(contract.FoodOperationRoute, handler.getFoodOperation)
	router.Get(contract.FoodOperationOutcomeRoute, handler.getFoodOperationOutcome)
	router.Get(contract.AccountMembershipRoute, handler.getAccountMembership)
	router.Get("/api/v1/account/points/{user_id}", handler.getAccountPoints)
	router.Get("/api/v1/account/memberships", handler.listMemberships)
	router.Get("/api/v1/account/membership-orders", handler.listMembershipOrders)
	router.Post(contract.SearchAccountMembershipsRoute, handler.searchAccountMemberships)
	router.Post(contract.AccountMembershipGrantsRoute, handler.grantAccountMembership)
	router.Post(contract.AccountMembershipRevocationsRoute, handler.revokeAccountMembership)
	router.Post(contract.AccountPointAdjustmentsRoute, handler.adjustAccountPoints)
	router.Get(contract.AccountTicketFactsRoute, handler.getAccountTicketFacts)
	router.Get(contract.AccountTicketsRoute, handler.getAccountTickets)
	router.Get(contract.AccountOperationRoute, handler.getAccountOperation)
	router.Get(contract.AccountTicketRoute, handler.getAccountTicket)
	router.Post(contract.AccountTicketRepliesRoute, handler.replyAccountTicket)
	router.Post(contract.AccountTicketTransitionsRoute, handler.transitionAccountTicket)
	router.Post(contract.AccountMembershipOrderClosuresRoute, handler.closeAccountMembershipOrder)
	router.Post(contract.AccountMembershipOrderRefundsRoute, handler.refundAccountMembershipOrder)
	router.Get(contract.AccountMembershipOrderRefundRoute, handler.getAccountMembershipOrderRefund)
	router.Get("/api/v1/career/workspace", handler.getCareerWorkspace)
	router.Post("/api/v1/career/searches/{search_id}/retry-digest", handler.retryCareerDigest)
	router.Get("/api/v1/campus/workspace", handler.getCampusWorkspace)
	router.Post("/api/v1/campus/items/{id}/moderate", handler.moderateCampusItem)
	router.Post("/api/v1/campus/messages/{id}/moderate", handler.moderateCampusMessage)
	router.Post(contract.LogoutRoute, handler.logout)
	return router, nil
}

func foodPermission(operation string) (string, bool) {
	switch {
	case operation == "submission_approve" || operation == "submission_reject" || operation == "submission_edit" || operation == "post_edit":
		return "food.review", true
	case operation == "anomaly_resolve" || operation == "anomaly_dismiss":
		return "food.anomaly", true
	case operation == "tier_adjustment_confirm" || operation == "tier_adjustment_reject":
		return "food.tier_adjust", true
	default:
		return "", false
	}
}

func (h *Handler) getFoodWorkspace(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeFood(writer, request, "food.read")
	if !ok {
		return
	}
	data, err := h.food.Workspace(foodapi.WithRequestID(request.Context(), requestID(request)), value.UserID, request.URL.Query().Get("campus"))
	h.writeFoodResult(writer, request, data, err)
}

func (h *Handler) executeFoodCommand(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Kind            string          `json:"kind"`
		ResourceID      string          `json:"resource_id"`
		ExpectedVersion int             `json:"expected_version"`
		Payload         json.RawMessage `json:"payload"`
	}
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	permission, valid := foodPermission(input.Kind)
	if !valid {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作内容无效，请检查填写后重试")
		return
	}
	value, ok := h.authorizeFood(writer, request, permission)
	if !ok {
		return
	}
	data, err := h.food.Command(foodapi.WithRequestID(request.Context(), requestID(request)), value.UserID, request.Header.Get("Idempotency-Key"), body)
	h.writeFoodResult(writer, request, data, err)
}

func (h *Handler) getFoodOperation(writer http.ResponseWriter, request *http.Request) {
	h.readFoodOperation(writer, request, false)
}

func (h *Handler) getFoodOperationOutcome(writer http.ResponseWriter, request *http.Request) {
	h.readFoodOperation(writer, request, true)
}

func (h *Handler) readFoodOperation(writer http.ResponseWriter, request *http.Request, includeStoredFailure bool) {
	operation, key := chi.URLParam(request, "operation"), request.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return
	}
	permission, valid := foodPermission(operation)
	if !valid {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作内容无效，请检查填写后重试")
		return
	}
	value, ok := h.authorizeFood(writer, request, permission)
	if !ok {
		return
	}
	ctx := foodapi.WithRequestID(request.Context(), requestID(request))
	if includeStoredFailure {
		ctx = foodapi.WithOperationOutcome(ctx)
	}
	data, err := h.food.Operation(ctx, value.UserID, operation, key)
	h.writeFoodResult(writer, request, data, err)
}

func (h *Handler) authorizeFood(writer http.ResponseWriter, request *http.Request, permission string) (session.Value, bool) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return session.Value{}, false
	}
	if isUnconfigured(h.food) {
		h.unavailable(writer, request, errors.New("food API is not configured"))
		return session.Value{}, false
	}
	if err := h.platform.CheckFood(request.Context(), value.ExchangeToken, permission); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return session.Value{}, false
	}
	return value, true
}

func (h *Handler) writeFoodResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	if err == nil {
		writeJSON(writer, request, http.StatusOK, data)
		return
	}
	switch {
	case errors.Is(err, foodapi.ErrUnauthorized):
		// Core already verified the browser actor; owner service authentication
		// failure does not prove that the browser Session expired.
		h.unavailable(writer, request, err)
	case errors.Is(err, foodapi.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "暂无操作权限，请联系管理员")
	case errors.Is(err, foodapi.ErrConflict):
		writeError(writer, request, http.StatusConflict, "FOOD_CONFLICT", "内容有更新，请刷新后重试")
	case errors.Is(err, foodapi.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作内容无效，请检查填写后重试")
	default:
		h.unavailable(writer, request, err)
	}
}

func (h *Handler) getAccountTickets(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeAccount(writer, request, "account.tickets.read")
	if !ok {
		return
	}
	data, err := h.account.Tickets(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID)
	if err == nil {
		data, err = h.enrichTicketIdentities(request.Context(), value.ExchangeToken, "account.tickets.read", ticketQueueEnvelope, data)
	}
	h.writeAccountResult(writer, request, data, err)
}

func (h *Handler) getAccountOperation(writer http.ResponseWriter, request *http.Request) {
	operation := chi.URLParam(request, "operation")
	permission := map[string]string{
		"membership_grant": "account.membership.write", "membership_revoke": "account.membership.write",
		"point_adjustment": "account.points.adjust", "ticket_reply": "account.tickets.reply", "ticket_transition": "account.tickets.transition",
	}[operation]
	key := chi.URLParam(request, "idempotency_key")
	if permission == "" || !accountIdempotencyKeyPattern.MatchString(key) || request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作结果查询内容无效")
		return
	}
	value, ok := h.authorizeAccount(writer, request, permission)
	if !ok {
		return
	}
	data, err := h.account.Operation(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, operation, key)
	if err == nil && (operation == "ticket_reply" || operation == "ticket_transition") {
		var outcome struct {
			Operation string          `json:"operation"`
			Status    string          `json:"status"`
			Result    json.RawMessage `json:"result,omitempty"`
		}
		if err = json.Unmarshal(data, &outcome); err == nil && outcome.Status == "succeeded" {
			outcome.Result, err = h.enrichTicketIdentities(request.Context(), value.ExchangeToken, permission, ticketCommandEnvelope, outcome.Result)
			if err == nil {
				data, err = json.Marshal(outcome)
			}
		}
	}
	h.writeAccountResult(writer, request, data, err)
}

func (h *Handler) getAccountMembership(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeAccount(writer, request, "account.membership.write")
	if !ok {
		return
	}
	data, err := h.account.Membership(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "user_id"))
	h.writeAccountMembershipResult(writer, request, data, err)
}

type membershipAccountIdentityPage struct {
	Accounts []struct {
		ID          string  `json:"id"`
		DisplayName *string `json:"display_name"`
		Email       string  `json:"email"`
		Status      string  `json:"status"`
	} `json:"accounts"`
	NextPage *int `json:"next_page"`
}

type membershipAccountSummary struct {
	ID          string          `json:"id"`
	DisplayName *string         `json:"display_name,omitempty"`
	Email       string          `json:"email"`
	Status      string          `json:"status"`
	Membership  json.RawMessage `json:"membership"`
}

func (h *Handler) searchAccountMemberships(writer http.ResponseWriter, request *http.Request) {
	var input contract.ConsoleMembershipAccountSearchRequest
	body, ok := decodeReadInput(writer, request, &input)
	if !ok {
		return
	}
	if len([]rune(input.Query)) > 100 || input.Page < 1 || input.Page > 10_000 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "会员账户搜索内容无效，请检查后重试")
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.membership.write")
	if !ok {
		return
	}
	rawPage, err := h.platform.MembershipAccounts(request.Context(), value.ExchangeToken, body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	var identities membershipAccountIdentityPage
	if json.Unmarshal(rawPage, &identities) != nil || len(identities.Accounts) > 20 || (identities.NextPage != nil && (*identities.NextPage < 2 || *identities.NextPage > 10_000)) {
		h.unavailable(writer, request, errors.New("invalid Platform membership account page"))
		return
	}
	for _, identity := range identities.Accounts {
		address, parseErr := mail.ParseAddress(identity.Email)
		if _, idErr := uuid.Parse(identity.ID); idErr != nil || parseErr != nil || address.Address != identity.Email || (identity.Status != "active" && identity.Status != "suspended" && identity.Status != "deleted") || (identity.DisplayName != nil && len([]rune(*identity.DisplayName)) > 80) {
			h.unavailable(writer, request, errors.New("invalid Platform membership account identity"))
			return
		}
	}
	ctx, cancel := context.WithTimeout(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), membershipAggregateTimeout)
	defer cancel()
	accounts := make([]membershipAccountSummary, len(identities.Accounts))
	var wait sync.WaitGroup
	var errorLock sync.Mutex
	var firstErr error
	for index, identity := range identities.Accounts {
		index, identity := index, identity
		wait.Add(1)
		go func() {
			defer wait.Done()
			membershipRaw, membershipErr := h.account.Membership(ctx, value.UserID, identity.ID)
			if errors.Is(membershipErr, accountportfolioapi.ErrNotFound) {
				membershipRaw = nil
				membershipErr = nil
			}
			if membershipErr == nil && membershipRaw != nil {
				membershipRaw, membershipErr = accountportfolioapi.ValidatedMembership(membershipRaw)
			}
			if membershipErr != nil {
				errorLock.Lock()
				if firstErr == nil {
					firstErr = membershipErr
					cancel()
				}
				errorLock.Unlock()
				return
			}
			accounts[index] = membershipAccountSummary{ID: identity.ID, DisplayName: identity.DisplayName, Email: identity.Email, Status: identity.Status, Membership: membershipRaw}
		}()
	}
	done := make(chan struct{})
	go func() {
		wait.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		h.unavailable(writer, request, errors.New("account portfolio membership aggregation timed out"))
		return
	}
	if firstErr != nil {
		h.writeAccountMembershipResult(writer, request, nil, firstErr)
		return
	}
	writeJSON(writer, request, http.StatusOK, map[string]any{"accounts": accounts, "next_page": identities.NextPage})
}

func decodeReadInput(writer http.ResponseWriter, request *http.Request, target any) ([]byte, bool) {
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效，请检查后重试")
		return nil, false
	}
	body, err := json.Marshal(target)
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容无效，请检查后重试")
		return nil, false
	}
	return body, true
}

func (h *Handler) grantAccountMembership(writer http.ResponseWriter, request *http.Request) {
	h.mutateAccountMembership(writer, request, accountMembershipGrant)
}

func (h *Handler) revokeAccountMembership(writer http.ResponseWriter, request *http.Request) {
	h.mutateAccountMembership(writer, request, accountMembershipRevocation)
}

func (h *Handler) mutateAccountMembership(writer http.ResponseWriter, request *http.Request, mutation accountMembershipMutation) {
	var input contract.ConsoleMembershipMutationRequest
	body, ok := decodeAccountCommand(writer, request, &input)
	if !ok {
		return
	}
	invalidMessage := "Account membership grant is invalid"
	if mutation == accountMembershipRevocation {
		invalidMessage = "Account membership revocation is invalid"
	}
	if strings.TrimSpace(input.Reason) == "" || len([]rune(input.Reason)) > 1000 || input.ExpectedVersion < 1 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", invalidMessage)
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.membership.write")
	if !ok {
		return
	}
	ctx := accountportfolioapi.WithRequestID(request.Context(), requestID(request))
	operatorID := value.UserID
	targetID := chi.URLParam(request, "user_id")
	idempotencyKey := request.Header.Get("Idempotency-Key")
	var data json.RawMessage
	var err error
	if mutation == accountMembershipGrant {
		data, err = h.account.Grant(ctx, operatorID, targetID, idempotencyKey, body)
	} else {
		data, err = h.account.Revoke(ctx, operatorID, targetID, idempotencyKey, body)
	}
	h.writeAccountMembershipResult(writer, request, data, err)
}

func (h *Handler) adjustAccountPoints(writer http.ResponseWriter, request *http.Request) {
	var input contract.ConsolePointAdjustmentRequest
	body, ok := decodeAccountCommand(writer, request, &input)
	if !ok {
		return
	}
	if uuid.Validate(input.UserID) != nil || input.Amount < -maxPublicPointValue || input.Amount > maxPublicPointValue || input.Amount == 0 || strings.TrimSpace(input.Reason) == "" || len([]rune(input.Reason)) > 1000 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "积分调整内容无效，请检查后重试")
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.points.adjust")
	if !ok {
		return
	}
	data, err := h.account.Adjust(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, request.Header.Get("Idempotency-Key"), body)
	h.writeAccountPointResult(writer, request, data, err)
}

// Membership order operator commands. The order is addressed only by its
// Account Portfolio id, so the private merchant order number never reaches a
// browser, and the refunded amount is never carried in the request: the owner
// derives it from the verified payment fact.

func (h *Handler) closeAccountMembershipOrder(writer http.ResponseWriter, request *http.Request) {
	body, ok := decodeAccountMembershipOrderCommand(writer, request)
	if !ok {
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.orders.close")
	if !ok {
		return
	}
	data, err := h.account.CloseMembershipOrder(
		accountportfolioapi.WithRequestID(request.Context(), requestID(request)),
		value.UserID, chi.URLParam(request, "order_id"), request.Header.Get("Idempotency-Key"), body,
	)
	h.writeAccountOwnerResult(writer, request, data, err, accountOrderResultMessages)
}

func (h *Handler) refundAccountMembershipOrder(writer http.ResponseWriter, request *http.Request) {
	body, ok := decodeAccountMembershipOrderCommand(writer, request)
	if !ok {
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.orders.refund")
	if !ok {
		return
	}
	data, err := h.account.RefundMembershipOrder(
		accountportfolioapi.WithRequestID(request.Context(), requestID(request)),
		value.UserID, chi.URLParam(request, "order_id"), request.Header.Get("Idempotency-Key"), body,
	)
	if err == nil {
		// A refund may still be settling at the provider, so the Console reports
		// accepted rather than claiming the refund completed.
		writeJSON(writer, request, http.StatusAccepted, data)
		return
	}
	h.writeAccountOwnerResult(writer, request, data, err, accountOrderResultMessages)
}

func (h *Handler) getAccountMembershipOrderRefund(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeAccount(writer, request, "account.orders.read")
	if !ok {
		return
	}
	data, err := h.account.MembershipOrderRefund(
		accountportfolioapi.WithRequestID(request.Context(), requestID(request)),
		value.UserID, chi.URLParam(request, "order_id"), chi.URLParam(request, "refund_id"),
	)
	h.writeAccountOwnerResult(writer, request, data, err, accountOrderResultMessages)
}

func decodeAccountMembershipOrderCommand(writer http.ResponseWriter, request *http.Request) ([]byte, bool) {
	var input contract.ConsoleMembershipOrderCommandRequest
	body, ok := decodeAccountCommand(writer, request, &input)
	if !ok {
		return nil, false
	}
	if strings.TrimSpace(input.Reason) == "" || len([]rune(input.Reason)) > 1000 || input.ExpectedVersion < 1 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "订单操作内容无效，请检查后重试")
		return nil, false
	}
	return body, true
}

func (h *Handler) getAccountTicket(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeAccount(writer, request, "account.tickets.read")
	if !ok {
		return
	}
	data, err := h.account.Ticket(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "ticket_id"))
	if err == nil {
		data, err = h.enrichTicketIdentities(request.Context(), value.ExchangeToken, "account.tickets.read", ticketDetailEnvelope, data)
	}
	h.writeAccountResult(writer, request, data, err)
}

func (h *Handler) replyAccountTicket(writer http.ResponseWriter, request *http.Request) {
	var input contract.ConsoleOperatorReplyRequest
	body, ok := decodeAccountCommand(writer, request, &input)
	if !ok {
		return
	}
	if strings.TrimSpace(input.Body) == "" || len([]rune(input.Body)) > 5000 || input.ExpectedVersion < 1 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "回复内容无效，请检查填写后重试")
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.tickets.reply")
	if !ok {
		return
	}
	data, err := h.account.Reply(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "ticket_id"), request.Header.Get("Idempotency-Key"), body)
	if err == nil {
		data, err = h.enrichTicketIdentities(request.Context(), value.ExchangeToken, "account.tickets.reply", ticketCommandEnvelope, data)
	}
	h.writeAccountResult(writer, request, data, err)
}

func (h *Handler) transitionAccountTicket(writer http.ResponseWriter, request *http.Request) {
	var input contract.ConsoleTicketTransitionRequest
	body, ok := decodeAccountCommand(writer, request, &input)
	if !ok {
		return
	}
	if input.ExpectedVersion < 1 || (input.Status != "in_progress" && input.Status != "resolved") {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "工单状态操作无效，请检查后重试")
		return
	}
	value, ok := h.authorizeAccount(writer, request, "account.tickets.transition")
	if !ok {
		return
	}
	data, err := h.account.Transition(accountportfolioapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "ticket_id"), request.Header.Get("Idempotency-Key"), body)
	if err == nil {
		data, err = h.enrichTicketIdentities(request.Context(), value.ExchangeToken, "account.tickets.transition", ticketCommandEnvelope, data)
	}
	h.writeAccountResult(writer, request, data, err)
}

type ticketEnvelopeKind uint8

const (
	ticketQueueEnvelope ticketEnvelopeKind = iota
	ticketDetailEnvelope
	ticketCommandEnvelope
)

type ticketQueueIdentityEnvelope struct {
	Tickets []map[string]any `json:"tickets"`
}

type ticketDetailIdentityEnvelope struct {
	Ticket   map[string]any  `json:"ticket"`
	Messages json.RawMessage `json:"messages"`
	Events   json.RawMessage `json:"events"`
}

type ticketCommandIdentityEnvelope struct {
	Ticket map[string]any `json:"ticket"`
}

func (h *Handler) enrichTicketIdentities(ctx context.Context, exchangeToken, permission string, kind ticketEnvelopeKind, data json.RawMessage) (json.RawMessage, error) {
	var tickets []map[string]any
	var queue ticketQueueIdentityEnvelope
	var detail ticketDetailIdentityEnvelope
	var command ticketCommandIdentityEnvelope
	switch kind {
	case ticketQueueEnvelope:
		if err := json.Unmarshal(data, &queue); err != nil {
			return nil, err
		}
		tickets = queue.Tickets
	case ticketDetailEnvelope:
		if err := json.Unmarshal(data, &detail); err != nil {
			return nil, err
		}
		tickets = []map[string]any{detail.Ticket}
	case ticketCommandEnvelope:
		if err := json.Unmarshal(data, &command); err != nil {
			return nil, err
		}
		tickets = []map[string]any{command.Ticket}
	default:
		return nil, errors.New("unsupported ticket envelope")
	}
	userIDs := make([]string, 0, len(tickets))
	seen := map[string]struct{}{}
	for _, ticket := range tickets {
		if rawID, ok := ticket["user_id"].(string); ok {
			if _, exists := seen[rawID]; !exists {
				seen[rawID] = struct{}{}
				userIDs = append(userIDs, rawID)
			}
		}
	}
	if len(userIDs) == 0 {
		return data, nil
	}
	raw, err := h.platform.UserIdentities(ctx, exchangeToken, permission, userIDs)
	if err != nil {
		return nil, err
	}
	var result struct {
		Identities []map[string]any `json:"identities"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	identities := make(map[string]map[string]any, len(result.Identities))
	for _, identity := range result.Identities {
		if id, ok := identity["id"].(string); ok {
			identities[id] = identity
		}
	}
	for _, ticket := range tickets {
		rawID, ok := ticket["user_id"].(string)
		if !ok {
			continue
		}
		if identity := identities[rawID]; identity != nil {
			if name, ok := identity["display_name"].(string); ok && strings.TrimSpace(name) != "" {
				ticket["display_name"] = name
			}
			if email, ok := identity["email"].(string); ok && strings.TrimSpace(email) != "" {
				ticket["email"] = email
			}
		}
		delete(ticket, "user_id")
	}
	switch kind {
	case ticketQueueEnvelope:
		queue.Tickets = tickets
		return json.Marshal(queue)
	case ticketDetailEnvelope:
		detail.Ticket = tickets[0]
		return json.Marshal(detail)
	case ticketCommandEnvelope:
		command.Ticket = tickets[0]
		return json.Marshal(command)
	default:
		return nil, errors.New("unsupported ticket envelope")
	}
}

func (h *Handler) authorizeAccount(writer http.ResponseWriter, request *http.Request, permission string) (session.Value, bool) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return session.Value{}, false
	}
	if isUnconfigured(h.account) {
		h.unavailable(writer, request, errors.New("account portfolio API is not configured"))
		return session.Value{}, false
	}
	if err := h.platform.CheckAccount(request.Context(), value.ExchangeToken, permission); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return session.Value{}, false
	}
	return value, true
}

func (h *Handler) writeAccountResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	h.writeAccountOwnerResult(writer, request, data, err, accountTicketResultMessages)
}

func (h *Handler) writeAccountMembershipResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	h.writeAccountOwnerResult(writer, request, data, err, accountMembershipResultMessages)
}

func (h *Handler) writeAccountPointResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	h.writeAccountOwnerResult(writer, request, data, err, accountPointResultMessages)
}

func (h *Handler) writeAccountOwnerResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error, messages accountResultMessages) {
	if err == nil {
		writeJSON(writer, request, http.StatusOK, data)
		return
	}
	switch {
	case errors.Is(err, accountportfolioapi.ErrUnauthorized):
		h.unavailable(writer, request, err)
	case errors.Is(err, platformcore.ErrUnauthorized):
		h.handlePlatformSessionError(writer, request, err)
	case errors.Is(err, accountportfolioapi.ErrForbidden), errors.Is(err, platformcore.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "暂无操作权限，请联系管理员")
	case errors.Is(err, accountportfolioapi.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, messages.notFoundCode, messages.notFoundMessage)
	case errors.Is(err, accountportfolioapi.ErrConflict):
		writeError(writer, request, http.StatusConflict, messages.conflictCode, messages.conflictMessage)
	case errors.Is(err, accountportfolioapi.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", messages.invalidMessage)
	default:
		h.unavailable(writer, request, err)
	}
}

func (h *Handler) getLibraryReadiness(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	data, err := h.library.Readiness(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID)
	h.writeLibraryResult(writer, request, data, err)
}

func (h *Handler) getLibraryWorkspace(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeLibrary(writer, request, "library.read")
	if !ok {
		return
	}
	data, err := h.library.Workspace(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID)
	h.writeLibraryResult(writer, request, data, err)
}

func (h *Handler) executeLibraryCommand(writer http.ResponseWriter, request *http.Request) {
	var input struct {
		Kind            string          `json:"kind"`
		ResourceID      string          `json:"resource_id,omitempty"`
		ExpectedVersion string          `json:"expected_version,omitempty"`
		Payload         json.RawMessage `json:"payload"`
	}
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	permission := "library.manage"
	if strings.HasPrefix(input.Kind, "submission_") || strings.HasPrefix(input.Kind, "correction_") {
		permission = "library.review"
	}
	value, ok := h.authorizeLibrary(writer, request, permission)
	if !ok {
		return
	}
	data, err := h.library.Command(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, request.Header.Get("Idempotency-Key"), body)
	h.writeLibraryResult(writer, request, data, err)
}

func (h *Handler) getLibraryOperation(writer http.ResponseWriter, request *http.Request) {
	operation := chi.URLParam(request, "operation")
	permission := "library.manage"
	if strings.HasPrefix(operation, "submission_") || strings.HasPrefix(operation, "correction_") {
		permission = "library.review"
	}
	value, ok := h.authorizeLibrary(writer, request, permission)
	if !ok {
		return
	}
	key := request.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return
	}
	data, err := h.library.Operation(libraryapi.WithRequestID(request.Context(), requestID(request)), value.UserID, operation, key)
	h.writeLibraryResult(writer, request, data, err)
}

func (h *Handler) authorizeLibrary(writer http.ResponseWriter, request *http.Request, permission string) (session.Value, bool) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return session.Value{}, false
	}
	if isUnconfigured(h.library) {
		h.unavailable(writer, request, errors.New("library API is not configured"))
		return session.Value{}, false
	}
	if err := h.platform.CheckLibrary(request.Context(), value.ExchangeToken, permission); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return session.Value{}, false
	}
	return value, true
}

func (h *Handler) writeLibraryResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	if err == nil {
		writeJSON(writer, request, http.StatusOK, data)
		return
	}
	switch {
	case errors.Is(err, libraryapi.ErrUnauthorized):
		// Core already verified the browser actor; owner service authentication
		// failure does not prove that the browser Session expired.
		h.unavailable(writer, request, err)
	case errors.Is(err, libraryapi.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "Library permission or Scope is missing")
	case errors.Is(err, libraryapi.ErrConflict):
		writeError(writer, request, http.StatusConflict, "LIBRARY_CONFLICT", "Library version or idempotency history conflicts")
	case errors.Is(err, libraryapi.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "Library request is invalid")
	default:
		h.unavailable(writer, request, err)
	}
}

func (h *Handler) getNotices(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeNotice(writer, request, "notice.read")
	if !ok {
		return
	}
	data, err := h.notice.Snapshot(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID)
	h.writeNoticeResult(writer, request, data, err)
}

func (h *Handler) createNoticeSource(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeNotice(writer, request, "notice.manage")
	if !ok {
		return
	}
	var input map[string]any
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.notice.CreateSource(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID, request.Header.Get("Idempotency-Key"), body)
	h.writeNoticeResult(writer, request, data, err)
}

func (h *Handler) createNoticeVersion(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeNotice(writer, request, "notice.manage")
	if !ok {
		return
	}
	var input map[string]any
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.notice.CreateVersion(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "source_id"), request.Header.Get("Idempotency-Key"), body)
	h.writeNoticeResult(writer, request, data, err)
}

func (h *Handler) reviewNoticeVersion(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeNotice(writer, request, "notice.review")
	if !ok {
		return
	}
	var input map[string]any
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.notice.Review(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "version_id"), request.Header.Get("Idempotency-Key"), body)
	h.writeNoticeResult(writer, request, data, err)
}

func (h *Handler) distributeNoticeVersion(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.authorizeNotice(writer, request, "notice.distribute")
	if !ok {
		return
	}
	var input map[string]any
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.notice.Distribute(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID, chi.URLParam(request, "version_id"), request.Header.Get("Idempotency-Key"), body)
	h.writeNoticeResult(writer, request, data, err)
}

func (h *Handler) getNoticeOperation(writer http.ResponseWriter, request *http.Request) {
	operation := chi.URLParam(request, "operation")
	permission, ok := noticeOperationPermission(operation)
	if !ok {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作类型无效，请刷新后重试")
		return
	}
	value, ok := h.authorizeNotice(writer, request, permission)
	if !ok {
		return
	}
	key := request.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return
	}
	data, err := h.notice.Operation(noticeapi.WithRequestID(request.Context(), requestID(request)), value.UserID, operation, key)
	h.writeNoticeResult(writer, request, data, err)
}

func noticeOperationPermission(operation string) (string, bool) {
	switch operation {
	case "source_create", "version_create":
		return "notice.manage", true
	case "review":
		return "notice.review", true
	case "distribution":
		return "notice.distribute", true
	default:
		return "", false
	}
}

func (h *Handler) authorizeNotice(writer http.ResponseWriter, request *http.Request, permission string) (session.Value, bool) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return session.Value{}, false
	}
	if err := h.platform.CheckNotice(request.Context(), value.ExchangeToken, permission); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return session.Value{}, false
	}
	if isUnconfigured(h.notice) {
		writeError(writer, request, http.StatusServiceUnavailable, "NOTICE_NOT_CONFIGURED", "通知工作台尚未接入，请联系管理员完成接入")
		return session.Value{}, false
	}
	return value, true
}

func (h *Handler) writeNoticeResult(writer http.ResponseWriter, request *http.Request, data json.RawMessage, err error) {
	if err == nil {
		writeJSON(writer, request, http.StatusOK, data)
		return
	}
	switch {
	case errors.Is(err, noticeapi.ErrUnauthorized):
		// Core already verified the browser actor; owner service authentication
		// failure does not prove that the browser Session expired.
		h.unavailable(writer, request, err)
	case errors.Is(err, noticeapi.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "暂无操作权限，请联系管理员")
	case errors.Is(err, noticeapi.ErrConflict):
		writeError(writer, request, http.StatusConflict, "NOTICE_CONFLICT", "内容有更新，请刷新后重试")
	case errors.Is(err, noticeapi.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "NOTICE_NOT_FOUND", "内容不存在或已下架")
	case errors.Is(err, noticeapi.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作内容无效，请检查填写后重试")
	default:
		h.unavailable(writer, request, err)
	}
}

func (h *Handler) getPlatformOperations(writer http.ResponseWriter, request *http.Request) {
	pages, ok := consolePlatformOperationPages(request)
	if !ok {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "分页参数无效，请刷新后重试")
		return
	}
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	data, err := h.platform.PlatformOperations(request.Context(), value.ExchangeToken, pages)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	var snapshot contract.PlatformOperationsSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		h.unavailable(writer, request, err)
		return
	}
	permissions := []string{"platform.operations.read"}
	if err := h.platform.CheckPlatformOperationsWrite(request.Context(), value.ExchangeToken); err == nil {
		permissions = append(permissions, "platform.operations.write")
	} else if !errors.Is(err, platformcore.ErrForbidden) {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	snapshot.AccessContext = contract.ConsoleAccessContext{Permissions: permissions, Scopes: []contract.ConsoleScope{{Kind: "platform"}}, VerifiedAt: h.now().UTC()}
	writeJSON(writer, request, http.StatusOK, snapshot)
}

func (h *Handler) searchPlatformOperationAccounts(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	var input contract.PlatformOperationsAccountSearchRequest
	body, ok := decodePlatformAccountSearch(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.platform.SearchPlatformOperationAccounts(request.Context(), value.ExchangeToken, body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

func decodePlatformAccountSearch(writer http.ResponseWriter, request *http.Request, target *contract.PlatformOperationsAccountSearchRequest) ([]byte, bool) {
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	cursor := ""
	decodeErr := decoder.Decode(target)
	if decodeErr == nil && target.Cursor != nil {
		cursor = *target.Cursor
	}
	if decodeErr != nil || len([]rune(strings.TrimSpace(target.Query))) < 2 || len([]rune(target.Query)) > 100 || target.Page < 1 || target.SnapshotAt.IsZero() || len(cursor) > 512 || (target.Page > 1) != (cursor != "") || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请输入有效的账户搜索条件")
		return nil, false
	}
	body, err := json.Marshal(target)
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请输入有效的账户搜索条件")
		return nil, false
	}
	return body, true
}

func consolePlatformOperationPages(request *http.Request) (platformcore.PlatformOperationPages, bool) {
	pages := platformcore.DefaultPlatformOperationPages()
	values := request.URL.Query()
	allowed := map[string]*int{
		"accounts_page": &pages.Accounts,
		"sessions_page": &pages.Sessions,
		"inbox_page":    &pages.Inbox,
		"audit_page":    &pages.Audit,
	}
	cursors := map[string]*string{
		"accounts_cursor": &pages.AccountsCursor,
		"sessions_cursor": &pages.SessionsCursor,
		"inbox_cursor":    &pages.InboxCursor,
		"audit_cursor":    &pages.AuditCursor,
	}
	for name, entries := range values {
		if name == "snapshot_at" {
			if len(entries) != 1 {
				return platformcore.PlatformOperationPages{}, false
			}
			parsed, err := time.Parse(time.RFC3339Nano, entries[0])
			if err != nil {
				return platformcore.PlatformOperationPages{}, false
			}
			pages.SnapshotAt = parsed
			continue
		}
		if target, exists := cursors[name]; exists {
			if len(entries) != 1 || entries[0] == "" || len(entries[0]) > 512 {
				return platformcore.PlatformOperationPages{}, false
			}
			*target = entries[0]
			continue
		}
		target, exists := allowed[name]
		if !exists || len(entries) != 1 {
			return platformcore.PlatformOperationPages{}, false
		}
		parsed, err := strconv.Atoi(entries[0])
		if err != nil {
			return platformcore.PlatformOperationPages{}, false
		}
		*target = parsed
	}
	return pages, pages.Valid()
}

func (h *Handler) revokePlatformSession(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	var input contract.RevokePlatformSessionRequest
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok || !input.ExpectedActive {
		if ok {
			writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请先停用当前内容，再执行此操作")
		}
		return
	}
	data, err := h.platform.RevokeSession(request.Context(), value.ExchangeToken, chi.URLParam(request, "session_id"), request.Header.Get("Idempotency-Key"), body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

func (h *Handler) updatePlatformAccess(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	var input contract.UpdatePlatformAccessRequest
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.platform.UpdateAccess(request.Context(), value.ExchangeToken, chi.URLParam(request, "user_id"), request.Header.Get("Idempotency-Key"), body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

func (h *Handler) controlPlatformWorker(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	if !sameOriginAllowed(request) {
		writeError(writer, request, http.StatusForbidden, "ORIGIN_DENIED", "请求来源无效，请从控制台重新提交")
		return
	}
	if err := h.platform.CheckPlatformOperationsWrite(request.Context(), value.ExchangeToken); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	workerID, err := uuid.Parse(chi.URLParam(request, "worker_id"))
	if err != nil || request.URL.RawQuery != "" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "目标 Worker 标识无效，请刷新后重试")
		return
	}
	var input contract.ControlPlatformWorkerRequest
	body, ok := decodeOperationInput(writer, request, &input)
	if !ok {
		return
	}
	trimmedReason := strings.TrimSpace(input.Reason)
	if (input.Action != "pause" && input.Action != "drain" && input.Action != "resume") || input.ExpectedRevision < 1 || trimmedReason == "" || utf8.RuneCountInString(trimmedReason) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "Worker 控制参数无效，请填写操作原因并选择受支持的动作")
		return
	}
	data, err := h.platform.ControlWorker(request.Context(), value.ExchangeToken, workerID.String(), request.Header.Get("Idempotency-Key"), body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

func (h *Handler) getPlatformOperationStatus(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	if err := h.platform.CheckPlatformOperationsWrite(request.Context(), value.ExchangeToken); err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	operation := chi.URLParam(request, "operation")
	if operation != "session_revoke" && operation != "access_update" && operation != "worker_control" {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容不完整，请检查后重试")
		return
	}
	key := request.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return
	}
	data, err := h.platform.OperationStatus(request.Context(), value.ExchangeToken, operation, key)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

// lookupAccount resolves one exact full email to the owning Platform account.
// The email stays inside the request body: it never enters a URL, query
// string, or gateway log line, and Platform Core never echoes it back. An
// unknown email resolves to a null account in the same envelope rather than a
// distinct error, so the browser cannot confuse a miss with an outage.
func (h *Handler) lookupAccount(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	var input contract.ConsoleAccountLookupRequest
	body, ok := decodeLookupInput(writer, request, &input)
	if !ok {
		return
	}
	data, err := h.platform.AccountLookup(request.Context(), value.ExchangeToken, body)
	if err != nil {
		h.handlePlatformSessionError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, data)
}

func decodeOperationInput(writer http.ResponseWriter, request *http.Request, target any) ([]byte, bool) {
	key := request.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 200 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return nil, false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容不完整，请检查后重试")
		return nil, false
	}
	body, err := json.Marshal(target)
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容不完整，请检查后重试")
		return nil, false
	}
	return body, true
}

// decodeLookupInput reads the email lookup body without an idempotency key: a
// lookup is read-only at Platform Core, so retrying it is always safe.
func decodeLookupInput(writer http.ResponseWriter, request *http.Request, target *contract.ConsoleAccountLookupRequest) ([]byte, bool) {
	decoder := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF || !validLookupEmail(target.Email) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请输入完整的邮箱地址")
		return nil, false
	}
	body, err := json.Marshal(target)
	if err != nil {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请输入完整的邮箱地址")
		return nil, false
	}
	return body, true
}

var lookupEmailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// validLookupEmail accepts only a complete mailbox address. Platform Core
// performs the authoritative normalization; this check only keeps obviously
// invalid input away from the owner boundary.
func validLookupEmail(value string) bool {
	return len(value) >= 5 && len(value) <= 320 && lookupEmailPattern.MatchString(value)
}

func decodeAccountCommand(writer http.ResponseWriter, request *http.Request, target any) ([]byte, bool) {
	key := request.Header.Get("Idempotency-Key")
	if !accountIdempotencyKeyPattern.MatchString(key) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_IDEMPOTENCY_KEY", "请求内容不完整，请检查后重试")
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, 64<<10))
	if err != nil || len(body) == 0 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容不完整，请检查后重试")
		return nil, false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "请求内容不完整，请检查后重试")
		return nil, false
	}
	return body, true
}

func (h *Handler) handlePlatformSessionError(writer http.ResponseWriter, request *http.Request, err error) {
	if errors.Is(err, platformcore.ErrUnauthorized) {
		h.clearSession(writer)
	}
	h.writePlatformError(writer, request, err)
}

func (h *Handler) getOverview(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	if err := h.platform.CheckOverview(request.Context(), value.ExchangeToken); err != nil {
		if errors.Is(err, platformcore.ErrUnauthorized) {
			h.clearSession(writer)
		}
		h.writePlatformError(writer, request, err)
		return
	}
	writeJSON(writer, request, http.StatusOK, h.overview.Fetch(request.Context(), requestID(request)))
}

func (h *Handler) requestContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requestID := request.Header.Get("X-Request-Id")
		if len(requestID) > 100 || !requestIDPattern.MatchString(requestID) {
			requestID = "req_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		writer.Header().Set("X-Request-Id", requestID)
		next.ServeHTTP(writer, request.WithContext(context.WithValue(request.Context(), requestIDKey{}, requestID)))
	})
}

type requestIDKey struct{}

var requestIDPattern = regexp.MustCompile(`^req_[A-Za-z0-9_-]+$`)
var accountIdempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{8,200}$`)

func (h *Handler) health(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, request, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) login(writer http.ResponseWriter, request *http.Request) {
	returnTo := request.URL.Query().Get("return_to")
	if returnTo == "" {
		returnTo = "/"
	}
	if !validReturnTo(returnTo) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_RETURN_TO", "跳转地址无效，请重新发起登录")
		return
	}
	state, err := randomToken(32)
	if err != nil {
		h.unavailable(writer, request, err)
		return
	}
	verifier, err := randomToken(32)
	if err != nil {
		h.unavailable(writer, request, err)
		return
	}
	browserNonce, err := randomToken(32)
	if err != nil {
		h.unavailable(writer, request, err)
		return
	}
	payload, _ := json.Marshal(flowState{Verifier: verifier, ReturnTo: returnTo})
	stateHash := sha256.Sum256([]byte(state))
	browserHash := sha256.Sum256([]byte(browserNonce))
	stored, err := h.redis.SetNX(request.Context(), oauthStateKey(stateHash, browserHash), payload, stateTTL).Result()
	if err != nil || !stored {
		if err == nil {
			err = errors.New("oauth state collision")
		}
		h.unavailable(writer, request, err)
		return
	}
	http.SetCookie(writer, &http.Cookie{Name: oauthFlowCookie, Value: browserNonce, Path: "/", MaxAge: int(stateTTL.Seconds()), Expires: h.now().Add(stateTTL), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"response_type": {"code"}, "client_id": {h.clientID}, "redirect_uri": {h.redirectURI}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	http.Redirect(writer, request, h.platformOrigin+"/api/v1/oauth/authorize?"+query.Encode(), http.StatusFound)
}

func (h *Handler) callback(writer http.ResponseWriter, request *http.Request) {
	code, state := request.URL.Query().Get("code"), request.URL.Query().Get("state")
	if len(code) < 16 || len(state) < 32 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_CALLBACK", "登录未成功，请重新登录")
		return
	}
	flowCookie, cookieErr := request.Cookie(oauthFlowCookie)
	if cookieErr != nil || len(flowCookie.Value) != 43 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_OAUTH_STATE", "登录未成功，请重新登录")
		return
	}
	stateHash := sha256.Sum256([]byte(state))
	browserHash := sha256.Sum256([]byte(flowCookie.Value))
	payload, err := h.redis.GetDel(request.Context(), oauthStateKey(stateHash, browserHash)).Bytes()
	if errors.Is(err, redis.Nil) {
		writeError(writer, request, http.StatusBadRequest, "INVALID_OAUTH_STATE", "登录未成功，请重新登录")
		return
	}
	if err != nil {
		h.unavailable(writer, request, err)
		return
	}
	h.clearOAuthFlow(writer)
	var flow flowState
	if err := json.Unmarshal(payload, &flow); err != nil || !validReturnTo(flow.ReturnTo) || len(flow.Verifier) != 43 {
		writeError(writer, request, http.StatusBadRequest, "INVALID_OAUTH_STATE", "登录未成功，请重新登录")
		return
	}
	exchange, err := h.platform.ExchangeCode(request.Context(), code, h.redirectURI, flow.Verifier, "idem_console_"+hex.EncodeToString(stateHash[:16]))
	if err != nil {
		h.writeOAuthPlatformError(writer, request, err)
		return
	}
	encoded, err := h.codec.Encode(session.Value{UserID: exchange.UserID, ExchangeToken: exchange.ExchangeToken, ExpiresAt: exchange.ExpiresAt})
	if err != nil {
		h.unavailable(writer, request, err)
		return
	}
	maxAge := int(exchange.ExpiresAt.Sub(h.now()).Seconds())
	if maxAge < 1 {
		writeError(writer, request, http.StatusUnauthorized, "SESSION_EXPIRED", "登录已过期，请重新登录")
		return
	}
	http.SetCookie(writer, &http.Cookie{Name: sessionCookie, Value: encoded, Path: "/", MaxAge: maxAge, Expires: exchange.ExpiresAt, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(writer, request, flow.ReturnTo, http.StatusFound)
}

func (h *Handler) getSession(writer http.ResponseWriter, request *http.Request) {
	value, ok := h.readSession(writer, request)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(request.Context(), sessionVerificationTimeout)
	defer cancel()
	overviewErr := h.platform.CheckOverview(ctx, value.ExchangeToken)
	operationsErr := h.platform.CheckPlatformOperations(ctx, value.ExchangeToken)
	operationsWriteErr := h.platform.CheckPlatformOperationsWrite(ctx, value.ExchangeToken)
	noticeErr := h.platform.CheckNotice(ctx, value.ExchangeToken, "notice.read")
	noticeManageErr := h.platform.CheckNotice(ctx, value.ExchangeToken, "notice.manage")
	noticeReviewErr := h.platform.CheckNotice(ctx, value.ExchangeToken, "notice.review")
	noticeDistributeErr := h.platform.CheckNotice(ctx, value.ExchangeToken, "notice.distribute")
	libraryReadErr, libraryManageErr, libraryReviewErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if h.library != nil {
		libraryReadErr = h.platform.CheckLibrary(ctx, value.ExchangeToken, "library.read")
		libraryManageErr = h.platform.CheckLibrary(ctx, value.ExchangeToken, "library.manage")
		libraryReviewErr = h.platform.CheckLibrary(ctx, value.ExchangeToken, "library.review")
	}
	foodReadErr, foodReviewErr, foodAnomalyErr, foodTierErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if h.food != nil {
		foodReadErr = h.platform.CheckFood(ctx, value.ExchangeToken, "food.read")
		foodReviewErr = h.platform.CheckFood(ctx, value.ExchangeToken, "food.review")
		foodAnomalyErr = h.platform.CheckFood(ctx, value.ExchangeToken, "food.anomaly")
		foodTierErr = h.platform.CheckFood(ctx, value.ExchangeToken, "food.tier_adjust")
	}
	accountMembershipErr, accountPointsAdjustErr, accountReadErr, accountReplyErr, accountTransitionErr, accountOrdersReadErr, accountOrdersCloseErr, accountOrdersRefundErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if h.account != nil {
		accountMembershipErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.membership.write")
		accountPointsAdjustErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.points.adjust")
		accountReadErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.tickets.read")
		accountReplyErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.tickets.reply")
		accountTransitionErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.tickets.transition")
		accountOrdersReadErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.orders.read")
		accountOrdersCloseErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.orders.close")
		accountOrdersRefundErr = h.platform.CheckAccount(ctx, value.ExchangeToken, "account.orders.refund")
	}
	quizcraftReadErr, quizcraftWriteErr, quizcraftPublishErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if !isUnconfigured(h.quizcraft) {
		if authorizer, ok := h.platform.(quizcraftAuthorizer); ok {
			quizcraftReadErr = authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.read", "")
			quizcraftWriteErr = authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.write", "")
			quizcraftPublishErr = authorizer.CheckQuizcraft(ctx, value.ExchangeToken, "quizcraft.workshop.publish", "")
		}
	}
	careerReadErr, careerManageErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if !isUnconfigured(h.career) {
		if authorizer, ok := h.platform.(careerAuthorizer); ok {
			careerReadErr = authorizer.CheckCareer(ctx, value.ExchangeToken, "career.read")
			careerManageErr = authorizer.CheckCareer(ctx, value.ExchangeToken, "career.manage")
		}
	}
	campusReadErr, campusModerateErr := error(platformcore.ErrForbidden), error(platformcore.ErrForbidden)
	if !isUnconfigured(h.campus) {
		if authorizer, ok := h.platform.(campusAuthorizer); ok {
			campusReadErr = authorizer.CheckCampus(ctx, value.ExchangeToken, "campus.read")
			campusModerateErr = authorizer.CheckCampus(ctx, value.ExchangeToken, "campus.moderate")
		}
	}
	allSessionChecks := []error{
		overviewErr, operationsErr, operationsWriteErr,
		noticeErr, noticeManageErr, noticeReviewErr, noticeDistributeErr,
		libraryReadErr, libraryManageErr, libraryReviewErr,
		foodReadErr, foodReviewErr, foodAnomalyErr, foodTierErr,
		accountMembershipErr, accountPointsAdjustErr, accountReadErr, accountReplyErr, accountTransitionErr,
		accountOrdersReadErr, accountOrdersCloseErr, accountOrdersRefundErr,
		quizcraftReadErr, quizcraftWriteErr, quizcraftPublishErr,
		careerReadErr, careerManageErr,
		campusReadErr, campusModerateErr,
	}
	for _, err := range allSessionChecks {
		if errors.Is(err, platformcore.ErrUnauthorized) {
			h.clearSession(writer)
			h.writePlatformError(writer, request, platformcore.ErrUnauthorized)
			return
		}
	}
	// A Core outage is not a denial. Do not advertise a complete verified
	// access context when any configured capability could not be checked.
	for _, err := range allSessionChecks {
		if err != nil && !errors.Is(err, platformcore.ErrForbidden) {
			h.unavailable(writer, request, err)
			return
		}
	}
	permissions := make([]string, 0, 2)
	if overviewErr == nil {
		permissions = append(permissions, "console.overview.read")
	}
	if operationsErr == nil {
		permissions = append(permissions, "platform.operations.read")
	}
	if operationsWriteErr == nil {
		permissions = append(permissions, "platform.operations.write")
	}
	if noticeErr == nil {
		permissions = append(permissions, "notice.read")
	}
	if noticeManageErr == nil {
		permissions = append(permissions, "notice.manage")
	}
	if noticeReviewErr == nil {
		permissions = append(permissions, "notice.review")
	}
	if noticeDistributeErr == nil {
		permissions = append(permissions, "notice.distribute")
	}
	if libraryReadErr == nil {
		permissions = append(permissions, "library.read")
	}
	if libraryManageErr == nil {
		permissions = append(permissions, "library.manage")
	}
	if libraryReviewErr == nil {
		permissions = append(permissions, "library.review")
	}
	if foodReadErr == nil {
		permissions = append(permissions, "food.read")
	}
	if foodReviewErr == nil {
		permissions = append(permissions, "food.review")
	}
	if foodAnomalyErr == nil {
		permissions = append(permissions, "food.anomaly")
	}
	if foodTierErr == nil {
		permissions = append(permissions, "food.tier_adjust")
	}
	if accountMembershipErr == nil {
		permissions = append(permissions, "account.membership.write")
	}
	if accountPointsAdjustErr == nil {
		permissions = append(permissions, "account.points.adjust")
	}
	if accountReadErr == nil {
		permissions = append(permissions, "account.tickets.read")
	}
	if accountReplyErr == nil {
		permissions = append(permissions, "account.tickets.reply")
	}
	if accountTransitionErr == nil {
		permissions = append(permissions, "account.tickets.transition")
	}
	if accountOrdersReadErr == nil {
		permissions = append(permissions, "account.orders.read")
	}
	if accountOrdersCloseErr == nil {
		permissions = append(permissions, "account.orders.close")
	}
	if accountOrdersRefundErr == nil {
		permissions = append(permissions, "account.orders.refund")
	}
	if quizcraftReadErr == nil {
		permissions = append(permissions, "quizcraft.workshop.read")
	}
	if quizcraftWriteErr == nil {
		permissions = append(permissions, "quizcraft.workshop.write")
	}
	if quizcraftPublishErr == nil {
		permissions = append(permissions, "quizcraft.workshop.publish")
	}
	if careerReadErr == nil {
		permissions = append(permissions, "career.read")
	}
	if careerManageErr == nil {
		permissions = append(permissions, "career.manage")
	}
	if campusReadErr == nil {
		permissions = append(permissions, "campus.read")
	}
	if campusModerateErr == nil {
		permissions = append(permissions, "campus.moderate")
	}
	if len(permissions) == 0 {
		err := overviewErr
		if errors.Is(err, platformcore.ErrForbidden) {
			err = operationsErr
		}
		if errors.Is(err, platformcore.ErrUnauthorized) {
			h.clearSession(writer)
		}
		h.writePlatformError(writer, request, err)
		return
	}
	response := contract.ConsoleSession{
		AccessContext: contract.ConsoleAccessContext{
			Permissions: permissions, Scopes: []contract.ConsoleScope{{Kind: "platform"}}, VerifiedAt: h.now().UTC(),
		},
		ExpiresAt: value.ExpiresAt,
	}
	if noticeErr == nil {
		noticeProduct := "notice"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &noticeProduct})
	}
	if libraryReadErr == nil {
		libraryProduct := "library"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &libraryProduct})
	}
	if foodReadErr == nil {
		foodProduct := "food"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &foodProduct})
	}
	if accountMembershipErr == nil || accountPointsAdjustErr == nil || accountReadErr == nil || accountReplyErr == nil || accountTransitionErr == nil || accountOrdersReadErr == nil || accountOrdersCloseErr == nil || accountOrdersRefundErr == nil {
		accountProduct := "account-portfolio"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &accountProduct})
	}
	if quizcraftReadErr == nil || quizcraftWriteErr == nil || quizcraftPublishErr == nil {
		quizcraftProduct := "quizcraft"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &quizcraftProduct})
	}
	if careerReadErr == nil || careerManageErr == nil {
		careerProduct := "career"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &careerProduct})
	}
	if campusReadErr == nil || campusModerateErr == nil {
		campusProduct := "campus"
		response.AccessContext.Scopes = append(response.AccessContext.Scopes, contract.ConsoleScope{Kind: "product", ProductCode: &campusProduct})
	}
	response.User.ID = value.UserID
	writeJSON(writer, request, http.StatusOK, response)
}

func (h *Handler) logout(writer http.ResponseWriter, _ *http.Request) {
	h.clearSession(writer)
	writer.WriteHeader(http.StatusNoContent)
}

func (h *Handler) readSession(writer http.ResponseWriter, request *http.Request) (session.Value, bool) {
	cookie, err := request.Cookie(sessionCookie)
	if err != nil {
		writeError(writer, request, http.StatusUnauthorized, "CONSOLE_SESSION_REQUIRED", "请先登录")
		return session.Value{}, false
	}
	value, err := h.codec.Decode(cookie.Value)
	if err != nil || !h.now().Before(value.ExpiresAt) {
		h.clearSession(writer)
		writeError(writer, request, http.StatusUnauthorized, "CONSOLE_SESSION_EXPIRED", "登录已过期，请重新登录")
		return session.Value{}, false
	}
	return value, true
}

func (h *Handler) clearSession(writer http.ResponseWriter) {
	http.SetCookie(writer, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(1, 0), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (h *Handler) clearOAuthFlow(writer http.ResponseWriter) {
	http.SetCookie(writer, &http.Cookie{Name: oauthFlowCookie, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(1, 0), HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func oauthStateKey(stateHash, browserHash [sha256.Size]byte) string {
	return "console:oauth-state:" + hex.EncodeToString(stateHash[:]) + ":" + hex.EncodeToString(browserHash[:])
}

func (h *Handler) writePlatformError(writer http.ResponseWriter, request *http.Request, err error) {
	switch {
	case errors.Is(err, platformcore.ErrUnauthorized):
		writeError(writer, request, http.StatusUnauthorized, "CONSOLE_SESSION_EXPIRED", "登录已过期，请重新登录")
	case errors.Is(err, platformcore.ErrForbidden):
		writeError(writer, request, http.StatusForbidden, "ACCESS_DENIED", "暂无操作权限，请联系管理员")
	case errors.Is(err, platformcore.ErrConflict):
		writeError(writer, request, http.StatusConflict, "PLATFORM_OPERATION_CONFLICT", "内容有更新，请刷新后重试")
	case errors.Is(err, platformcore.ErrNotFound):
		writeError(writer, request, http.StatusNotFound, "PLATFORM_RESOURCE_NOT_FOUND", "内容不存在或已下架")
	case errors.Is(err, platformcore.ErrInvalid):
		writeError(writer, request, http.StatusBadRequest, "INVALID_REQUEST", "操作内容无效，请检查填写后重试")
	case errors.Is(err, platformcore.ErrRateLimited):
		writeError(writer, request, http.StatusTooManyRequests, "RATE_LIMITED", "请求过于频繁，请稍后重试")
	default:
		h.unavailable(writer, request, err)
	}
}

func (h *Handler) writeOAuthPlatformError(writer http.ResponseWriter, request *http.Request, err error) {
	if errors.Is(err, platformcore.ErrConflict) {
		writeError(writer, request, http.StatusConflict, "AUTHORIZATION_CONFLICT", "登录未成功，请重新登录")
		return
	}
	h.writePlatformError(writer, request, err)
}

// isUnconfigured reports whether an owner client interface holds nothing
// usable to call. `gateway.go` constructs each client conditionally as a
// concrete *T that stays nil when the matching API URL is unset, then passes
// that variable into an interface-typed parameter or the `ownerClients ...any`
// slot. A nil *T boxed into an interface produces a non-nil interface value
// (type=*T, value=nil), so a plain `client == nil` check never fires and the
// method call below panics on a nil receiver. Only reflection sees through
// that box.
func isUnconfigured(client any) bool {
	if client == nil {
		return true
	}
	value := reflect.ValueOf(client)
	switch value.Kind() {
	case reflect.Ptr, reflect.Map, reflect.Chan, reflect.Func, reflect.Slice, reflect.Interface:
		return value.IsNil()
	default:
		return false
	}
}

func (h *Handler) unavailable(writer http.ResponseWriter, request *http.Request, err error) {
	h.logger.Error("console_gateway_dependency_error", "request_id", requestID(request), "error", err)
	writeError(writer, request, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "登录服务暂时不可用，请稍后再试")
}

func validReturnTo(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && strings.HasPrefix(value, "/") && !strings.HasPrefix(value, "//") && !strings.ContainsAny(value, "\\\r\n") && !parsed.IsAbs() && parsed.Host == ""
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(writer, request)
	})
}

func randomToken(size int) (string, error) {
	buffer := make([]byte, size)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buffer), nil
}

func requestID(request *http.Request) string {
	value, _ := request.Context().Value(requestIDKey{}).(string)
	return value
}

func writeJSON(writer http.ResponseWriter, request *http.Request, status int, data any) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(map[string]any{"data": data, "request_id": requestID(request)})
}

func writeError(writer http.ResponseWriter, request *http.Request, status int, code, message string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}, "request_id": requestID(request)})
}
