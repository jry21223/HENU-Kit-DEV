package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	accountportfolioapi "henukit.dev/console-gateway/internal/accountportfolio"
	"henukit.dev/console-gateway/internal/contract"
	foodapi "henukit.dev/console-gateway/internal/food"
	libraryapi "henukit.dev/console-gateway/internal/library"
	noticeapi "henukit.dev/console-gateway/internal/notice"
	"henukit.dev/console-gateway/internal/platformcore"
	"henukit.dev/console-gateway/internal/session"
)

type fakePlatform struct {
	mu                      sync.Mutex
	exchangeCalls           int
	checkCalls              int
	checkErr                error
	platformWriteErr        error
	verifier, redirect      string
	idempotencyKey          string
	exchange                platformcore.Exchange
	operations              json.RawMessage
	operationResult         json.RawMessage
	operationToken          string
	operationPages          platformcore.PlatformOperationPages
	accountSearchBody       []byte
	accountSearch           json.RawMessage
	accountSearchErr        error
	operationKey            string
	libraryPermissions      []string
	noticePermissions       []string
	foodPermissions         []string
	accountPermissions      []string
	accountErrors           map[string]error
	accountLookupBody       []byte
	accountLookup           json.RawMessage
	accountLookupErr        error
	accountLookupCalls      int
	identityErr             error
	identityCalls           int
	identityPermission      string
	identityUserIDs         []string
	missingIdentityID       string
	membershipAccountsBody  []byte
	membershipAccounts      json.RawMessage
	membershipAccountsErr   error
	membershipAccountsCalls int
}

type fakeOverview struct{}

type fakeNotice struct {
	actor, key       string
	snapshot, result json.RawMessage
}

type fakeLibrary struct {
	actor, key        string
	workspace, result json.RawMessage
}

type fakeFood struct {
	actor, key, campus string
	workspace, result  json.RawMessage
}

type fakeAccountPortfolio struct {
	mu                                                   sync.Mutex
	actor, key, membershipUserID                         string
	queue, detail, result, membership, points            json.RawMessage
	replyBody, transitionBody, grantBody, revokeBody     []byte
	pointAdjustmentBody                                  []byte
	err                                                  error
	memberships                                          map[string]json.RawMessage
	membershipErrors                                     map[string]error
	membershipHang                                       bool
	replyCalls, grantCalls, revokeCalls, membershipCalls int
	pointAdjustmentCalls                                 int
	orderID, refundID                                    string
	order                                                json.RawMessage
	orderCommandBody                                     []byte
	closeOrderCalls, refundOrderCalls, refundReadCalls   int
}

func (f *fakeAccountPortfolio) Tickets(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	return f.queue, f.err
}
func (f *fakeAccountPortfolio) Operation(_ context.Context, actor, _, key string) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, f.err
}
func (f *fakeAccountPortfolio) Ticket(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.detail, f.err
}
func (f *fakeAccountPortfolio) Reply(_ context.Context, actor, _, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.key, f.replyBody, f.replyCalls = actor, key, append([]byte(nil), body...), f.replyCalls+1
	return f.result, f.err
}
func (f *fakeAccountPortfolio) Transition(_ context.Context, actor, _, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.key, f.transitionBody = actor, key, append([]byte(nil), body...)
	return f.result, f.err
}
func (f *fakeAccountPortfolio) Membership(ctx context.Context, actor, userID string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.actor, f.membershipUserID, f.membershipCalls = actor, userID, f.membershipCalls+1
	if f.membershipHang {
		f.mu.Unlock()
		<-ctx.Done()
		f.mu.Lock()
		return nil, ctx.Err()
	}
	if err, ok := f.membershipErrors[userID]; ok {
		return nil, err
	}
	if membership, ok := f.memberships[userID]; ok {
		return membership, nil
	}
	return f.membership, f.err
}
func (f *fakeAccountPortfolio) Grant(_ context.Context, actor, userID, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.membershipUserID, f.key, f.grantBody, f.grantCalls = actor, userID, key, append([]byte(nil), body...), f.grantCalls+1
	return f.membership, f.err
}
func (f *fakeAccountPortfolio) Revoke(_ context.Context, actor, userID, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.membershipUserID, f.key, f.revokeBody, f.revokeCalls = actor, userID, key, append([]byte(nil), body...), f.revokeCalls+1
	return f.membership, f.err
}
func (f *fakeAccountPortfolio) Adjust(_ context.Context, actor, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.key, f.pointAdjustmentBody, f.pointAdjustmentCalls = actor, key, append([]byte(nil), body...), f.pointAdjustmentCalls+1
	return f.points, f.err
}
func (f *fakeAccountPortfolio) CloseMembershipOrder(_ context.Context, actor, orderID, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.orderID, f.key, f.orderCommandBody, f.closeOrderCalls = actor, orderID, key, append([]byte(nil), body...), f.closeOrderCalls+1
	return f.order, f.err
}
func (f *fakeAccountPortfolio) RefundMembershipOrder(_ context.Context, actor, orderID, key string, body []byte) (json.RawMessage, error) {
	f.actor, f.orderID, f.key, f.orderCommandBody, f.refundOrderCalls = actor, orderID, key, append([]byte(nil), body...), f.refundOrderCalls+1
	return f.order, f.err
}
func (f *fakeAccountPortfolio) Points(_ context.Context, actor, userID string, _ url.Values) (json.RawMessage, error) {
	f.actor, f.membershipUserID = actor, userID
	if len(f.points) > 0 {
		return f.points, f.err
	}
	return json.RawMessage(`{"balance":0,"entries":[]}`), f.err
}
func (f *fakeAccountPortfolio) Memberships(_ context.Context, _ string, _ url.Values) (json.RawMessage, error) {
	return nil, f.err
}

func (f *fakeAccountPortfolio) MembershipOrders(_ context.Context, actor string, _ url.Values) (json.RawMessage, error) {
	f.actor = actor
	if len(f.order) > 0 {
		return f.order, f.err
	}
	return json.RawMessage(`{"orders":[]}`), f.err
}
func (f *fakeAccountPortfolio) MembershipOrderRefund(_ context.Context, actor, orderID, refundID string) (json.RawMessage, error) {
	f.actor, f.orderID, f.refundID, f.refundReadCalls = actor, orderID, refundID, f.refundReadCalls+1
	return f.order, f.err
}

func (f *fakeFood) Workspace(_ context.Context, actor, campus string) (json.RawMessage, error) {
	f.actor, f.campus = actor, campus
	return f.workspace, nil
}
func (f *fakeFood) Command(_ context.Context, actor, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeFood) Operation(_ context.Context, actor, _, key string) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}

func (f *fakeLibrary) Readiness(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	return json.RawMessage(`{"management":"not_ready","reason":"management_migration_pending","capabilities":{"workspace":false,"commands":false,"operation_results":false},"checked_at":"2026-11-07T18:00:00Z"}`), nil
}

func (f *fakeLibrary) Workspace(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	return f.workspace, nil
}
func (f *fakeLibrary) Command(_ context.Context, actor, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) Operation(_ context.Context, actor, _, key string) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) ListSubmissions(_ context.Context, actor, _ string, _ int) (json.RawMessage, error) {
	f.actor = actor
	return json.RawMessage(`{"submissions":[]}`), nil
}
func (f *fakeLibrary) GetSubmission(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) CreateSubmissionDownloadGrant(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) ApproveSubmission(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) RejectSubmission(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) RetrySubmissionPR(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) ListContributionSeasons(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	return json.RawMessage(`{"seasons":[]}`), nil
}
func (f *fakeLibrary) CreateContributionSeason(_ context.Context, actor, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) UpdateContributionSeason(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) ListMaterials(_ context.Context, actor string, _ int, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.workspace, nil
}
func (f *fakeLibrary) GetMaterialAccessStatus(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.workspace, nil
}
func (f *fakeLibrary) DryRunMaterialChangeRequest(_ context.Context, actor string, _ []byte) (json.RawMessage, error) {
	f.actor = actor
	if len(f.result) > 0 {
		return f.result, nil
	}
	return json.RawMessage(`{}`), nil
}
func (f *fakeLibrary) ConfirmMaterialChangeRequest(_ context.Context, actor, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	if len(f.result) > 0 {
		return f.result, nil
	}
	return json.RawMessage(`{}`), nil
}
func (f *fakeLibrary) GetMaterialChangeRequest(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	if len(f.result) > 0 {
		return f.result, nil
	}
	return json.RawMessage(`{}`), nil
}
func (f *fakeLibrary) Audit(_ context.Context, actor string, _ int, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) ListReleaseEvidence(_ context.Context, actor string, _ int) (json.RawMessage, error) {
	f.actor = actor
	return json.RawMessage(`{"read_only":true,"non_blocking":true,"projection_status":"missing","projection_note":"","checked_at":"2026-12-20T12:00:00Z","versions":{"app_version":"unknown","materials_tool_version":"unknown","active_materials_release_id":""},"deliveries":[]}`), nil
}
func (f *fakeLibrary) GetReleaseEvidence(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) ListCoverTasks(_ context.Context, actor, _ string, _ int) (json.RawMessage, error) {
	f.actor = actor
	return json.RawMessage(`{"checked_at":"2026-12-20T12:00:00Z","counts":{"total":0,"undispatched":0,"running":0,"lease_expired":0,"quarantined":0,"outcome_unknown":0,"completed":0,"skipped":0},"tasks":[]}`), nil
}
func (f *fakeLibrary) GetCoverTask(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) RetryCoverTask(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) GetCoverTaskRetryOperation(_ context.Context, actor, key string) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeLibrary) DryRunReleaseChangeRequest(_ context.Context, actor string, _ []byte) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}
func (f *fakeLibrary) ConfirmReleaseChangeRequest(_ context.Context, actor, key string, _ []byte) (json.RawMessage, int, error) {
	f.actor, f.key = actor, key
	return f.result, http.StatusCreated, nil
}
func (f *fakeLibrary) GetReleaseChangeRequest(_ context.Context, actor, _ string) (json.RawMessage, error) {
	f.actor = actor
	return f.result, nil
}

func (f *fakeNotice) Snapshot(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	return f.snapshot, nil
}
func (f *fakeNotice) Sources(_ context.Context, actor string) (json.RawMessage, error) {
	f.actor = actor
	if len(f.result) > 0 {
		return f.result, nil
	}
	return json.RawMessage(`{"sources":[]}`), nil
}
func (f *fakeNotice) CreateSource(_ context.Context, actor, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeNotice) CreateVersion(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeNotice) Review(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeNotice) Distribute(_ context.Context, actor, _, key string, _ []byte) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}
func (f *fakeNotice) Operation(_ context.Context, actor, _, key string) (json.RawMessage, error) {
	f.actor, f.key = actor, key
	return f.result, nil
}

func (fakeOverview) Fetch(_ context.Context, _ string) contract.ConsoleOverview {
	modules := make([]contract.ConsoleModuleSummary, 0, 6)
	for _, id := range []string{"portal", "platform", "notice", "library", "quizcraft", "food"} {
		modules = append(modules, contract.ConsoleModuleSummary{ID: id, Status: "unavailable", Metrics: []contract.ConsoleModuleMetric{}, StatusMessage: "摘要暂不可用", RequestID: "req_" + id})
	}
	return contract.ConsoleOverview{Modules: modules, GeneratedAt: time.Now()}
}

func (fake *fakePlatform) ExchangeCode(_ context.Context, _, redirect, verifier, idempotencyKey string) (platformcore.Exchange, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.exchangeCalls++
	fake.redirect, fake.verifier, fake.idempotencyKey = redirect, verifier, idempotencyKey
	return fake.exchange, nil
}

func (fake *fakePlatform) CheckOverview(_ context.Context, token string) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.checkCalls++
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	return fake.checkErr
}

func (fake *fakePlatform) CheckPlatformOperations(_ context.Context, token string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	return fake.checkErr
}

func (fake *fakePlatform) CheckPlatformOperationsWrite(_ context.Context, token string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	if fake.platformWriteErr != nil {
		return fake.platformWriteErr
	}
	return fake.checkErr
}

func (fake *fakePlatform) UserIdentities(_ context.Context, token, permission string, userIDs []string) (json.RawMessage, error) {
	if token != fake.exchange.ExchangeToken {
		return nil, platformcore.ErrUnauthorized
	}
	fake.identityCalls++
	fake.identityPermission = permission
	fake.identityUserIDs = append([]string(nil), userIDs...)
	if fake.identityErr != nil {
		return nil, fake.identityErr
	}
	identities := make([]map[string]any, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID == fake.missingIdentityID {
			continue
		}
		identities = append(identities, map[string]any{"id": userID, "display_name": "测试用户", "email": "student@henu.edu.cn", "status": "active"})
	}
	payload, _ := json.Marshal(map[string]any{"identities": identities})
	return payload, nil
}

func (fake *fakePlatform) CheckNotice(_ context.Context, token, permission string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	fake.noticePermissions = append(fake.noticePermissions, permission)
	return fake.checkErr
}

func (fake *fakePlatform) CheckLibrary(_ context.Context, token, permission string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	fake.libraryPermissions = append(fake.libraryPermissions, permission)
	return fake.checkErr
}

func (fake *fakePlatform) CheckFood(_ context.Context, token, permission string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	fake.foodPermissions = append(fake.foodPermissions, permission)
	return fake.checkErr
}

func (fake *fakePlatform) CheckAccount(_ context.Context, token, permission string) error {
	if token != fake.exchange.ExchangeToken {
		return platformcore.ErrUnauthorized
	}
	fake.accountPermissions = append(fake.accountPermissions, permission)
	if err, ok := fake.accountErrors[permission]; ok {
		return err
	}
	return fake.checkErr
}

func (fake *fakePlatform) PlatformOperations(_ context.Context, token string, pages platformcore.PlatformOperationPages) (json.RawMessage, error) {
	fake.operationToken, fake.operationPages = token, pages
	return fake.operations, fake.checkErr
}

func (fake *fakePlatform) Roles(_ context.Context, token string) (json.RawMessage, error) {
	if token != fake.exchange.ExchangeToken {
		return nil, platformcore.ErrUnauthorized
	}
	return json.RawMessage(`{"roles":[{"code":"platform-operator","display_name":"平台总控管理员","permissions":["platform.operations.read","platform.operations.write"]}]}`), fake.checkErr
}

func (fake *fakePlatform) UpdateInbox(_ context.Context, token, _, _ string, _ []byte) (json.RawMessage, error) {
	fake.operationToken = token
	if token != fake.exchange.ExchangeToken {
		return nil, platformcore.ErrUnauthorized
	}
	return json.RawMessage(`{"id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1","status":"in_progress","version":2}`), fake.checkErr
}

func (fake *fakePlatform) SearchPlatformOperationAccounts(_ context.Context, token string, body []byte) (json.RawMessage, error) {
	fake.operationToken = token
	fake.accountSearchBody = append([]byte(nil), body...)
	return fake.accountSearch, fake.accountSearchErr
}

func (fake *fakePlatform) AccountLookup(_ context.Context, token string, body []byte) (json.RawMessage, error) {
	fake.operationToken = token
	fake.accountLookupBody = append([]byte(nil), body...)
	fake.accountLookupCalls++
	return fake.accountLookup, fake.accountLookupErr
}

func (fake *fakePlatform) MembershipAccounts(_ context.Context, token string, body []byte) (json.RawMessage, error) {
	fake.operationToken = token
	fake.membershipAccountsBody = append([]byte(nil), body...)
	fake.membershipAccountsCalls++
	return fake.membershipAccounts, fake.membershipAccountsErr
}

func TestAccountMembershipListCombinesBoundedPlatformIdentitiesWithOwnerEntitlements(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	firstUserID := "33333333-3333-4333-8333-333333333333"
	secondUserID := "44444444-4444-4444-8444-444444444444"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{
		exchange:           platformcore.Exchange{ExchangeToken: token},
		membershipAccounts: json.RawMessage(`{"accounts":[{"id":"` + firstUserID + `","display_name":"张同学","email":"zhang@henu.edu.cn","status":"active"},{"id":"` + secondUserID + `","email":"long-email-address@henu.edu.cn","status":"active"}],"next_page":2}`),
	}
	owner := &fakeAccountPortfolio{
		memberships:      map[string]json.RawMessage{firstUserID: json.RawMessage(`{"membership":{"plan":"lifetime","lifetime":true,"version":3}}`)},
		membershipErrors: map[string]error{secondUserID: accountportfolioapi.ErrNotFound},
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/search", strings.NewReader(`{"query":"张","page":1}`))
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("membership list = %d: %s, want 200", response.StatusCode, payload)
	}
	var envelope struct {
		Data struct {
			Accounts []struct {
				ID          string          `json:"id"`
				DisplayName *string         `json:"display_name"`
				Email       string          `json:"email"`
				Membership  json.RawMessage `json:"membership"`
			} `json:"accounts"`
			NextPage *int `json:"next_page"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Data.Accounts) != 2 || envelope.Data.NextPage == nil || *envelope.Data.NextPage != 2 {
		t.Fatalf("membership list payload = %s", payload)
	}
	if envelope.Data.Accounts[0].Email != "zhang@henu.edu.cn" || !strings.Contains(string(envelope.Data.Accounts[0].Membership), `"version":3`) {
		t.Fatalf("initialized membership account = %+v", envelope.Data.Accounts[0])
	}
	if envelope.Data.Accounts[1].DisplayName != nil || string(envelope.Data.Accounts[1].Membership) != "null" {
		t.Fatalf("legacy/uninitialized account = %+v", envelope.Data.Accounts[1])
	}
	var forwardedSearch map[string]any
	_ = json.Unmarshal(platform.membershipAccountsBody, &forwardedSearch)
	if forwardedSearch["query"] != "张" || forwardedSearch["page"] != float64(1) || platform.membershipAccountsCalls != 1 || owner.membershipCalls != 2 {
		t.Fatalf("owner calls platform body/calls=%s/%d membership=%d", platform.membershipAccountsBody, platform.membershipAccountsCalls, owner.membershipCalls)
	}
	if strings.Join(platform.accountPermissions, ",") != "account.membership.write" || owner.actor != operatorID {
		t.Fatalf("membership list permission/actor=%v/%s", platform.accountPermissions, owner.actor)
	}
}

func TestAccountMembershipListTimesOutWhenOwnerHangs(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{
		exchange:           platformcore.Exchange{ExchangeToken: token},
		membershipAccounts: json.RawMessage(`{"accounts":[{"id":"33333333-3333-4333-8333-333333333333","display_name":"张同学","email":"zhang@henu.edu.cn","status":"active"}],"next_page":null}`),
	}
	owner := &fakeAccountPortfolio{membershipHang: true}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/search", strings.NewReader(`{"query":"","page":1}`))
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	request.Header.Set("Content-Type", "application/json")
	started := time.Now()
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusServiceUnavailable || time.Since(started) > 5*time.Second {
		t.Fatalf("hung membership owner status/elapsed=%d/%s, want bounded 503", response.StatusCode, time.Since(started))
	}
}

func (fake *fakePlatform) RevokeSession(_ context.Context, token, _, key string, _ []byte) (json.RawMessage, error) {
	fake.operationToken, fake.operationKey = token, key
	return fake.operationResult, fake.checkErr
}

func (fake *fakePlatform) UpdateAccess(_ context.Context, token, _, key string, _ []byte) (json.RawMessage, error) {
	fake.operationToken, fake.operationKey = token, key
	return fake.operationResult, fake.checkErr
}

func (fake *fakePlatform) ControlWorker(_ context.Context, token, _, key string, body []byte) (json.RawMessage, error) {
	fake.operationToken, fake.operationKey = token, key
	fake.accountSearchBody = append([]byte(nil), body...)
	return fake.operationResult, fake.checkErr
}

func (fake *fakePlatform) OperationStatus(_ context.Context, token, _, key string) (json.RawMessage, error) {
	fake.operationToken, fake.operationKey = token, key
	return fake.operationResult, fake.checkErr
}

func TestPlatformOperationsUsesServerSessionAndForwardsIdempotency(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	fake := &fakePlatform{
		exchange:        platformcore.Exchange{ExchangeToken: "exchange_token_with_at_least_32_characters"},
		operations:      json.RawMessage(`{"accounts":[],"sessions":[],"mail":{"pending":0,"processing":0,"retry_due":0,"accepted":0,"delivered":0,"failed":0,"dead_letters":0},"inbox_items":[],"audit":[],"pagination":{"accounts":{"page":2,"next_page":3,"next_cursor":"accounts-next"},"sessions":{"page":4,"next_page":null,"next_cursor":null},"inbox_items":{"page":5,"next_page":6,"next_cursor":"inbox-next"},"audit":{"page":7,"next_page":8,"next_cursor":"audit-next"}},"dependencies":{"postgres":"ready","redis":"ready"},"generated_at":"2026-07-19T00:00:00Z"}`),
		operationResult: json.RawMessage(`{"operation":"session_revoke","status":"succeeded","resource_id":"171f1c6f-7b10-4c92-91a2-b39bf5af5302"}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: fake.exchange.ExchangeToken, ExpiresAt: time.Now().Add(time.Minute)})

	snapshotAt := time.Date(2026, 7, 19, 0, 0, 0, 0, time.UTC)
	read, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations?accounts_page=2&accounts_cursor=accounts-current&sessions_page=4&sessions_cursor=sessions-current&inbox_page=5&inbox_cursor=inbox-current&audit_page=7&audit_cursor=audit-current&snapshot_at="+url.QueryEscape(snapshotAt.Format(time.RFC3339Nano)), nil)
	read.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	readResponse, err := server.Client().Do(read)
	if err != nil {
		t.Fatal(err)
	}
	readPayload, _ := io.ReadAll(readResponse.Body)
	readResponse.Body.Close()
	if readResponse.StatusCode != http.StatusOK || strings.Contains(string(readPayload), fake.exchange.ExchangeToken) || fake.operationToken != fake.exchange.ExchangeToken {
		t.Fatalf("operations read = %d %s token-forwarded=%t", readResponse.StatusCode, readPayload, fake.operationToken == fake.exchange.ExchangeToken)
	}
	if fake.operationPages != (platformcore.PlatformOperationPages{Accounts: 2, Sessions: 4, Inbox: 5, Audit: 7, SnapshotAt: snapshotAt, AccountsCursor: "accounts-current", SessionsCursor: "sessions-current", InboxCursor: "inbox-current", AuditCursor: "audit-current"}) {
		t.Fatalf("operations pages = %+v", fake.operationPages)
	}
	invalidPage, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations?accounts_page=2", nil)
	invalidPage.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	invalidResponse, err := server.Client().Do(invalidPage)
	if err != nil {
		t.Fatal(err)
	}
	invalidResponse.Body.Close()
	if invalidResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("operations page without snapshot = %d, want 400", invalidResponse.StatusCode)
	}
	oversizedPage, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations?accounts_page=2&accounts_cursor="+strings.Repeat("x", 513)+"&snapshot_at="+url.QueryEscape(snapshotAt.Format(time.RFC3339Nano)), nil)
	oversizedPage.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	oversizedResponse, err := server.Client().Do(oversizedPage)
	if err != nil {
		t.Fatal(err)
	}
	oversizedResponse.Body.Close()
	if oversizedResponse.StatusCode != http.StatusBadRequest {
		t.Fatalf("oversized operations cursor = %d, want 400", oversizedResponse.StatusCode)
	}
	fake.checkErr = platformcore.ErrRateLimited
	rateLimited, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations", nil)
	rateLimited.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	rateLimitedResponse, err := server.Client().Do(rateLimited)
	if err != nil {
		t.Fatal(err)
	}
	rateLimitedResponse.Body.Close()
	if rateLimitedResponse.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate-limited operations read = %d, want 429", rateLimitedResponse.StatusCode)
	}
	fake.checkErr = nil

	revoke, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/sessions/171f1c6f-7b10-4c92-91a2-b39bf5af5302/revocations", strings.NewReader(`{"expected_active":true}`))
	revoke.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	revoke.Header.Set("Idempotency-Key", "idem_console_operation")
	revokeResponse, err := server.Client().Do(revoke)
	if err != nil {
		t.Fatal(err)
	}
	revokeResponse.Body.Close()
	if revokeResponse.StatusCode != http.StatusOK || fake.operationKey != "idem_console_operation" {
		t.Fatalf("operations write = %d key=%q", revokeResponse.StatusCode, fake.operationKey)
	}
}

func TestPlatformOperationsPreservesPersistedNodeSnapshotFields(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	fake := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: token},
		operations: json.RawMessage(`{
			"accounts":[],
			"sessions":[],
			"mail":{"pending":0,"processing":0,"retry_due":0,"accepted":0,"delivered":0,"failed":0,"dead_letters":0},
			"inbox_items":[],
			"nodes":[
				{
					"id":"11111111-1111-4111-8111-111111111111",
					"name":"wsl-home",
					"status":"online",
					"version":"1.2.0",
					"source":"wsl-private",
					"last_heartbeat_at":"2026-12-20T00:10:00Z",
					"source_at":"2026-12-20T00:09:59Z",
					"desired_state":"running",
					"processes":[
						{
							"id":"22222222-2222-4222-8222-222222222222",
							"name":"cover-worker",
							"status":"online",
							"capability":"cover.render",
							"version":"1.2.0",
							"slots_used":1,
							"slots_total":2,
							"last_heartbeat_at":"2026-12-20T00:10:00Z",
							"source_at":"2026-12-20T00:09:59Z",
							"desired_state":"running"
						}
					]
				},
				{
					"id":"33333333-3333-4333-8333-333333333333",
					"name":"wsl-revoked",
					"status":"unknown",
					"version":"1.1.0",
					"source":"wsl-private",
					"last_heartbeat_at":"2026-12-20T00:00:00Z",
					"source_at":"2026-12-20T00:00:00Z",
					"desired_state":"revoked",
					"processes":[
						{
							"id":"44444444-4444-4444-8444-444444444444",
							"name":"quiz-precheck",
							"status":"unknown",
							"capability":"quizcraft.precheck",
							"version":"1.1.0",
							"slots_used":0,
							"slots_total":1,
							"last_heartbeat_at":"2026-12-20T00:00:00Z",
							"source_at":"2026-12-20T00:00:00Z",
							"desired_state":"revoked"
						}
					]
				}
			],
			"audit":[],
			"pagination":{"accounts":{"page":1,"next_page":null,"next_cursor":null},"sessions":{"page":1,"next_page":null,"next_cursor":null},"inbox_items":{"page":1,"next_page":null,"next_cursor":null},"audit":{"page":1,"next_page":null,"next_cursor":null}},
			"dependencies":{"postgres":"ready","redis":"ready"},
			"generated_at":"2026-12-20T00:10:01Z"
		}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /api/v1/operations = %d: %s", resp.StatusCode, body)
	}
	var envelope struct {
		Data contract.PlatformOperationsSnapshot `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(envelope.Data.Nodes) != 2 {
		t.Fatalf("nodes len = %d, want 2", len(envelope.Data.Nodes))
	}
	first := envelope.Data.Nodes[0]
	if first.Status != "online" || first.Version != "1.2.0" || first.Source != "wsl-private" || first.LastHeartbeatAt == nil || first.SourceAt == nil || len(first.Processes) != 1 || first.Processes[0].Capability != "cover.render" || first.Processes[0].SlotsUsed != 1 || first.Processes[0].SlotsTotal != 2 {
		t.Fatalf("first node mismatch: %+v", first)
	}
	second := envelope.Data.Nodes[1]
	if second.Status != "unknown" || second.DesiredState != "revoked" || len(second.Processes) != 1 || second.Processes[0].Status != "unknown" || second.Processes[0].DesiredState != "revoked" {
		t.Fatalf("second node mismatch: %+v", second)
	}
}

func TestPlatformWorkerControlEnforcesOriginPermissionValidationAndIdempotency(t *testing.T) {
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = redisClient.Close() })
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	workerID := "22222222-2222-4222-8222-222222222222"
	fake := &fakePlatform{
		exchange:        platformcore.Exchange{ExchangeToken: token},
		operationResult: json.RawMessage(`{"operation":"worker_control","status":"succeeded","resource_id":"22222222-2222-4222-8222-222222222222","resource_version":2}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	controlURL := server.URL + "/api/v1/operations/workers/" + workerID + "/controls"

	send := func(method, targetURL, origin, key, body string) *http.Response {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, targetURL, reader)
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	// 1. Missing Origin -> 403 ORIGIN_DENIED.
	r := send(http.MethodPost, controlURL, "", "idem_worker_origin_1", `{"action":"pause","expected_revision":1,"reason":"maintenance"}`)
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("missing origin status = %d, want 403", r.StatusCode)
	}

	// 2. Permission denied (read-only or revoked operator) -> 403 on control AND result lookup.
	fake.platformWriteErr = platformcore.ErrForbidden
	r = send(http.MethodPost, controlURL, server.URL, "idem_worker_denied_1", `{"action":"pause","expected_revision":1,"reason":"maintenance"}`)
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("denied write status = %d, want 403", r.StatusCode)
	}
	r = send(http.MethodGet, server.URL+"/api/v1/operations/results/worker_control", "", "idem_worker_denied_1", "")
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("denied operation status lookup = %d, want 403", r.StatusCode)
	}
	fake.platformWriteErr = nil

	// 3. Reject arbitrary control action, blank reason, and bad expected_revision -> 400.
	for _, badBody := range []string{
		`{"action":"shell","expected_revision":1,"reason":"arbitrary"}`,
		`{"action":"pause","expected_revision":1,"reason":"   "}`,
		`{"action":"resume","expected_revision":0,"reason":"stale"}`,
		`{"action":"pause","expected_revision":1,"reason":"ok","extra":"disallowed"}`,
	} {
		r = send(http.MethodPost, controlURL, server.URL, "idem_worker_bad_req", badBody)
		r.Body.Close()
		if r.StatusCode != http.StatusBadRequest {
			t.Fatalf("bad body %s status = %d, want 400", badBody, r.StatusCode)
		}
	}

	// 4. Valid pause/drain/resume forwards Idempotency-Key & payload cleanly -> 200.
	for _, action := range []string{"pause", "drain", "resume"} {
		key := "idem_worker_" + action + "_1234"
		body := `{"action":"` + action + `","expected_revision":1,"reason":"planned switch"}`
		r = send(http.MethodPost, controlURL, server.URL, key, body)
		respBody, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || fake.operationKey != key || !strings.Contains(string(respBody), `"worker_control"`) {
			t.Fatalf("action=%s status=%d key=%q body=%s", action, r.StatusCode, fake.operationKey, respBody)
		}
	}

	// 5. Conflict from Platform Core (stale revision / revoked node) propagates as 409.
	fake.checkErr = platformcore.ErrConflict
	r = send(http.MethodPost, controlURL, server.URL, "idem_worker_conflict_1", `{"action":"resume","expected_revision":1,"reason":"revoked node"}`)
	r.Body.Close()
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409", r.StatusCode)
	}
	fake.checkErr = nil

	// 6. Query original worker_control key -> 200.
	r = send(http.MethodGet, server.URL+"/api/v1/operations/results/worker_control", "", "idem_worker_pause_1234", "")
	respBody, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != http.StatusOK || fake.operationKey != "idem_worker_pause_1234" || !strings.Contains(string(respBody), `"succeeded"`) {
		t.Fatalf("operation status = %d key=%q body=%s", r.StatusCode, fake.operationKey, respBody)
	}
}

func TestPlatformOperationsPreservesWorkerDrainRevisionAndOfflineFields(t *testing.T) {
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = redisClient.Close() })
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	fake := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: token},
		operations: json.RawMessage(`{
			"accounts":[],
			"sessions":[],
			"mail":{"pending":0,"processing":0,"retry_due":0,"accepted":0,"delivered":0,"failed":0,"dead_letters":0},
			"inbox_items":[],
			"nodes":[
				{
					"id":"11111111-1111-4111-8111-111111111111",
					"name":"wsl-home",
					"status":"no_capacity",
					"version":"1.2.0",
					"source":"wsl-private",
					"last_heartbeat_at":"2026-12-20T00:10:00Z",
					"source_at":"2026-12-20T00:09:59Z",
					"desired_state":"running",
					"processes":[
						{
							"id":"22222222-2222-4222-8222-222222222222",
							"name":"cover-worker",
							"status":"draining",
							"capability":"cover.render",
							"version":"1.2.0",
							"slots_used":1,
							"slots_total":2,
							"active_leases":1,
							"last_heartbeat_at":"2026-12-20T00:10:00Z",
							"source_at":"2026-12-20T00:09:59Z",
							"desired_state":"draining",
							"revision":3,
							"desired_state_reason":"host maintenance",
							"desired_state_updated_at":"2026-12-20T00:09:50Z"
						}
					]
				}
			],
			"audit":[],
			"pagination":{"accounts":{"page":1,"next_page":null,"next_cursor":null},"sessions":{"page":1,"next_page":null,"next_cursor":null},"inbox_items":{"page":1,"next_page":null,"next_cursor":null},"audit":{"page":1,"next_page":null,"next_cursor":null}},
			"dependencies":{"postgres":"ready","redis":"ready"},
			"generated_at":"2026-12-20T00:10:01Z"
		}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/operations", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /api/v1/operations = %d: %s", resp.StatusCode, body)
	}
	var envelope struct {
		Data contract.PlatformOperationsSnapshot `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if len(envelope.Data.Nodes) != 1 || len(envelope.Data.Nodes[0].Processes) != 1 {
		t.Fatalf("unexpected nodes snapshot: %+v", envelope.Data.Nodes)
	}
	proc := envelope.Data.Nodes[0].Processes[0]
	if proc.Status != "draining" || proc.DesiredState != "draining" || proc.Revision == nil || *proc.Revision != 3 || proc.ActiveLeases == nil || *proc.ActiveLeases != 1 || proc.DesiredStateReason == nil || *proc.DesiredStateReason != "host maintenance" || proc.DesiredStateUpdatedAt == nil {
		t.Fatalf("worker process drain fields lost: %+v", proc)
	}
}

func TestPlatformOperationsAccountSearchKeepsIdentityTextInBody(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	snapshotAt := time.Date(2026, 7, 19, 0, 0, 0, 0, time.UTC)
	platform := &fakePlatform{
		exchange:      platformcore.Exchange{ExchangeToken: token},
		accountSearch: json.RawMessage(`{"accounts":[{"id":"33333333-3333-4333-8333-333333333333","display_name":"目标账户","email":"target.operator@henu.edu.cn","email_verified":true,"status":"active","authorization_revision":1,"created_at":"2026-07-19T00:00:00Z","grants":[]}],"next_page":null,"next_cursor":null}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	request, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/accounts/search", strings.NewReader(`{"query":"target.operator@henu.edu.cn","page":1,"snapshot_at":"2026-07-19T00:00:00Z"}`))
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || !strings.Contains(string(payload), "目标账户") {
		t.Fatalf("account search = %d: %s", response.StatusCode, payload)
	}
	var forwarded contract.PlatformOperationsAccountSearchRequest
	decodeErr := json.Unmarshal(platform.accountSearchBody, &forwarded)
	if strings.Contains(request.URL.RawQuery, "target.operator") || decodeErr != nil || forwarded.Query != "target.operator@henu.edu.cn" || forwarded.Page != 1 || !forwarded.SnapshotAt.Equal(snapshotAt) || platform.operationToken != token {
		t.Fatalf("account search leaked or changed identity: url=%q body=%s token=%t", request.URL.String(), platform.accountSearchBody, platform.operationToken == token)
	}
	platform.accountSearchErr = platformcore.ErrRateLimited
	retry, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/accounts/search", strings.NewReader(`{"query":"target.operator@henu.edu.cn","page":1,"snapshot_at":"2026-07-19T00:00:00Z"}`))
	retry.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	retry.Header.Set("Content-Type", "application/json")
	retryResponse, err := server.Client().Do(retry)
	if err != nil {
		t.Fatal(err)
	}
	retryResponse.Body.Close()
	if retryResponse.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("rate-limited account search = %d, want 429", retryResponse.StatusCode)
	}
}

func TestNoticeForwardingUsesServerActorAndPreservesIdempotency(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	userID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeNotice{snapshot: json.RawMessage(`{"items":[{"id":"471f1c6f-7b10-4c92-91a2-b39bf5af5302","source":{"id":"571f1c6f-7b10-4c92-91a2-b39bf5af5302","code":"academic","name":"教务处"},"version":1,"title":"补考通知","body":"正文","source_url":"https://jwc.henu.edu.cn/notice/1","content_hash":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","state":"distributed","revision":2,"created_at":"2026-07-19T00:00:00Z","distribution_count":1,"distribution_attempt_count":3,"distribution_status":"failed"}],"generated_at":"2026-07-19T00:00:00Z"}`), result: json.RawMessage(`{"state":"approved","revision":2}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, owner, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	read, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/notices", nil)
	read.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(read)
	if err != nil {
		t.Fatal(err)
	}
	var noticeEnvelope struct {
		Data contract.NoticeSnapshot `json:"data"`
	}
	decodeErr := json.NewDecoder(response.Body).Decode(&noticeEnvelope)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != userID || decodeErr != nil {
		t.Fatalf("Notice read status/actor/decode=%d/%s/%v", response.StatusCode, owner.actor, decodeErr)
	}
	if len(noticeEnvelope.Data.Items) != 1 || noticeEnvelope.Data.Items[0].DistributionStatus == nil || *noticeEnvelope.Data.Items[0].DistributionStatus != "failed" || noticeEnvelope.Data.Items[0].DistributionAttemptCount == nil || *noticeEnvelope.Data.Items[0].DistributionAttemptCount != 3 {
		t.Fatalf("Notice distribution retry fields lost: %+v", noticeEnvelope.Data.Items)
	}
	review, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/notices/versions/471f1c6f-7b10-4c92-91a2-b39bf5af5302/reviews", strings.NewReader(`{"decision":"approved","expected_revision":1}`))
	review.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	review.Header.Set("Content-Type", "application/json")
	review.Header.Set("Idempotency-Key", "idem_notice_review_test")
	response, err = server.Client().Do(review)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.key != "idem_notice_review_test" {
		t.Fatalf("Notice review status/key=%d/%s", response.StatusCode, owner.key)
	}
	operation, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/notices/operations/review", nil)
	operation.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	operation.Header.Set("Idempotency-Key", "idem_notice_review_test")
	response, err = server.Client().Do(operation)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || platform.noticePermissions[len(platform.noticePermissions)-1] != "notice.review" {
		t.Fatalf("Notice operation status/permission=%d/%v", response.StatusCode, platform.noticePermissions)
	}
	invalid, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/notices/operations/not-real", nil)
	invalid.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	invalid.Header.Set("Idempotency-Key", "idem_notice_invalid_test")
	response, err = server.Client().Do(invalid)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid Notice operation status=%d, want 400", response.StatusCode)
	}
}

func TestLibraryForwardingUsesServerActorAndPreservesIdempotency(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	userID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeLibrary{workspace: json.RawMessage(`{"status":"partial","status_message":"one source unavailable","degraded":true,"courses":[],"materials":[],"downloads":[],"submissions":[],"corrections":[],"generated_at":"2026-07-19T00:00:00Z"}`), result: json.RawMessage(`{"operation":"submission_approve","resource_id":"22222222-2222-4222-8222-222222222222","state":"succeeded"}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	read, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/library", nil)
	read.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(read)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != userID {
		t.Fatalf("Library read status/actor=%d/%s", response.StatusCode, owner.actor)
	}

	command, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/library/commands", strings.NewReader(`{"kind":"submission_approve","resource_id":"22222222-2222-4222-8222-222222222222","expected_version":"2026-07-19T00:00:00Z","payload":{"reviewReason":"checked"}}`))
	command.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	command.Header.Set("Content-Type", "application/json")
	command.Header.Set("Idempotency-Key", "idem_library_gateway")
	response, err = server.Client().Do(command)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.key != "idem_library_gateway" {
		t.Fatalf("Library command status/key=%d/%s", response.StatusCode, owner.key)
	}

	operation, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/library/operations/submission_approve", nil)
	operation.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	operation.Header.Set("Idempotency-Key", "idem_library_gateway")
	response, err = server.Client().Do(operation)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || platform.libraryPermissions[len(platform.libraryPermissions)-1] != "library.review" {
		t.Fatalf("Library operation status/permission=%d/%v", response.StatusCode, platform.libraryPermissions)
	}
}

func TestFoodForwardingUsesExactPermissionActorAndIdempotency(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	userID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeFood{workspace: json.RawMessage(`{"status":"ok","status_message":"Food 数据正常","stale":false,"as_of":"2026-07-20T00:00:00Z","submissions":[],"anomaly_tickets":[],"tier_adjustments":[],"posts":[]}`), result: json.RawMessage(`{"operation":"anomaly_resolve","resource_id":"22222222-2222-4222-8222-222222222222","state":"succeeded","version":2}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	read, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/food?campus=minglun", nil)
	read.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(read)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != userID || owner.campus != "minglun" {
		t.Fatalf("Food read status/actor/campus=%d/%s/%s", response.StatusCode, owner.actor, owner.campus)
	}
	command, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/food/commands", strings.NewReader(`{"kind":"anomaly_resolve","resource_id":"22222222-2222-4222-8222-222222222222","expected_version":1,"payload":{"note":"已核验"}}`))
	command.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	command.Header.Set("Content-Type", "application/json")
	command.Header.Set("Idempotency-Key", "idem_food_gateway")
	response, err = server.Client().Do(command)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.key != "idem_food_gateway" || platform.foodPermissions[len(platform.foodPermissions)-1] != "food.anomaly" {
		t.Fatalf("Food command status/key/permissions=%d/%s/%v", response.StatusCode, owner.key, platform.foodPermissions)
	}
	operation, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/food/operations/anomaly_resolve", nil)
	operation.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	operation.Header.Set("Idempotency-Key", "idem_food_gateway")
	response, err = server.Client().Do(operation)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || platform.foodPermissions[len(platform.foodPermissions)-1] != "food.anomaly" {
		t.Fatalf("Food lookup status/permission=%d/%v", response.StatusCode, platform.foodPermissions)
	}
}

func TestAccountTicketForwardingUsesExactPermissionAndServerSessionOperator(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	userID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{
		queue:  json.RawMessage(`{"tickets":[{"id":"22222222-2222-4222-8222-222222222222","reference":"HKT-22222222-2222-4222-8222-222222222222","user_id":"171f1c6f-7b10-4c92-91a2-b39bf5af5302","title":"Need help","category":"account","status":"open","version":1,"created_at":"2026-07-28T00:00:00Z","updated_at":"2026-07-28T00:00:00Z"}]}`),
		detail: json.RawMessage(`{"ticket":{"id":"22222222-2222-4222-8222-222222222222","reference":"HKT-22222222-2222-4222-8222-222222222222","user_id":"171f1c6f-7b10-4c92-91a2-b39bf5af5302","title":"Need help","category":"account","status":"open","version":1,"created_at":"2026-07-28T00:00:00Z","updated_at":"2026-07-28T00:00:00Z"},"messages":[{"body":"diagnostic metadata","metadata":{"user_id":"nested-diagnostic-id"}}],"events":[]}`),
		result: json.RawMessage(`{"ticket":{"id":"22222222-2222-4222-8222-222222222222","reference":"HKT-22222222-2222-4222-8222-222222222222","user_id":"171f1c6f-7b10-4c92-91a2-b39bf5af5302","title":"Need help","category":"account","status":"open","version":1,"created_at":"2026-07-28T00:00:00Z","updated_at":"2026-07-28T00:00:00Z"}}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	queue, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/account/tickets", nil)
	queue.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	queue.Header.Set("X-Actor-User-Id", "33333333-3333-4333-8333-333333333333")
	response, err := server.Client().Do(queue)
	if err != nil {
		t.Fatal(err)
	}
	queuePayload, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != userID {
		t.Fatalf("Account ticket queue status/actor=%d/%s", response.StatusCode, owner.actor)
	}
	if !strings.Contains(string(queuePayload), `"display_name":"测试用户"`) || !strings.Contains(string(queuePayload), `"email":"student@henu.edu.cn"`) || strings.Contains(string(queuePayload), `"user_id"`) {
		t.Fatalf("Account ticket queue did not replace the owner resource id with Platform Core identity: %s", queuePayload)
	}

	detail, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/account/tickets/22222222-2222-4222-8222-222222222222", nil)
	detail.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err = server.Client().Do(detail)
	if err != nil {
		t.Fatal(err)
	}
	detailPayload, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("Account ticket detail = %d", response.StatusCode)
	}
	if !strings.Contains(string(detailPayload), `"user_id":"nested-diagnostic-id"`) || strings.Contains(string(detailPayload), `"user_id":"`+userID+`"`) {
		t.Fatalf("Account ticket detail must replace only the explicit ticket owner identity: %s", detailPayload)
	}

	replyRaw := "{\n  \"body\": \"We are investigating.\", \"expected_version\": 1\n}"
	reply, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/tickets/22222222-2222-4222-8222-222222222222/replies", strings.NewReader(replyRaw))
	reply.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	reply.Header.Set("Content-Type", "application/json")
	reply.Header.Set("Idempotency-Key", "idem_account_reply")
	response, err = server.Client().Do(reply)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.key != "idem_account_reply" || string(owner.replyBody) != replyRaw {
		t.Fatalf("Account ticket reply status/key/body=%d/%q/%q", response.StatusCode, owner.key, owner.replyBody)
	}

	transition, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/tickets/22222222-2222-4222-8222-222222222222/transitions", strings.NewReader(`{"status":"resolved","expected_version":1}`))
	transition.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	transition.Header.Set("Content-Type", "application/json")
	transition.Header.Set("Idempotency-Key", "idem_account_transition")
	response, err = server.Client().Do(transition)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.key != "idem_account_transition" || string(owner.transitionBody) != `{"status":"resolved","expected_version":1}` {
		t.Fatalf("Account ticket transition status/key/body=%d/%q/%q", response.StatusCode, owner.key, owner.transitionBody)
	}
	wantPermissions := []string{"account.tickets.read", "account.tickets.read", "account.tickets.reply", "account.tickets.transition"}
	if strings.Join(platform.accountPermissions, ",") != strings.Join(wantPermissions, ",") {
		t.Fatalf("Account permission checks=%v, want %v", platform.accountPermissions, wantPermissions)
	}
	platform.identityErr = platformcore.ErrUnauthorized
	expired, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/account/tickets", nil)
	expired.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err = server.Client().Do(expired)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired identity lookup status=%d, want 401", response.StatusCode)
	}
}

func TestAccountTicketQueueBatchesOneHundredIdentitiesAndKeepsMissingNeutral(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	missingID := "10000000-0000-4000-8000-000000000099"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}, missingIdentityID: missingID}
	tickets := make([]map[string]any, 0, 100)
	for index := 0; index < 100; index++ {
		tickets = append(tickets, map[string]any{
			"id": fmt.Sprintf("20000000-0000-4000-8000-%012d", index), "reference": fmt.Sprintf("HKT-20000000-0000-4000-8000-%012d", index),
			"user_id": fmt.Sprintf("10000000-0000-4000-8000-%012d", index), "title": "Need help", "category": "account", "status": "open", "version": 1,
			"created_at": "2026-07-28T00:00:00Z", "updated_at": "2026-07-28T00:00:00Z",
		})
	}
	queue, _ := json.Marshal(map[string]any{"tickets": tickets})
	owner := &fakeAccountPortfolio{queue: queue}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/account/tickets", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || platform.identityCalls != 1 || platform.identityPermission != "account.tickets.read" || len(platform.identityUserIDs) != 100 {
		t.Fatalf("ticket identity batch status/calls/permission/ids=%d/%d/%s/%d: %s", response.StatusCode, platform.identityCalls, platform.identityPermission, len(platform.identityUserIDs), payload)
	}
	if strings.Contains(string(payload), `"user_id"`) {
		t.Fatalf("browser queue leaked owner resource ids: %s", payload)
	}
	var envelope struct {
		Data struct {
			Tickets []map[string]any `json:"tickets"`
		} `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil || len(envelope.Data.Tickets) != 100 {
		t.Fatalf("decode 100-ticket queue: err=%v body=%s", err, payload)
	}
	missing := envelope.Data.Tickets[99]
	if _, ok := missing["display_name"]; ok {
		t.Fatalf("Gateway manufactured a missing display name: %+v", missing)
	}
	if _, ok := missing["email"]; ok {
		t.Fatalf("Gateway manufactured a missing email: %+v", missing)
	}
}

func TestAccountTicketGatewayRejectsInvalidKeyAndMapsOwnerConflictWithoutSuccess(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{err: accountportfolioapi.ErrConflict}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	invalid, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/tickets/22222222-2222-4222-8222-222222222222/replies", strings.NewReader(`{"body":"reply","expected_version":1}`))
	invalid.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	invalid.Header.Set("Idempotency-Key", "invalid key")
	response, err := server.Client().Do(invalid)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest || owner.replyCalls != 0 {
		t.Fatalf("invalid Account idempotency = %d calls=%d, want 400 before owner call", response.StatusCode, owner.replyCalls)
	}

	conflict, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/tickets/22222222-2222-4222-8222-222222222222/replies", strings.NewReader(`{"body":"reply","expected_version":1}`))
	conflict.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	conflict.Header.Set("Idempotency-Key", "idem_account_conflict")
	response, err = server.Client().Do(conflict)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict || owner.replyCalls != 1 {
		t.Fatalf("conflicting Account reply = %d calls=%d, want 409 and one owner call", response.StatusCode, owner.replyCalls)
	}
}

func TestAccountMembershipForwardingUsesExactPermissionAndVerifiedServerSessionOperator(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	targetUserID := "33333333-3333-4333-8333-333333333333"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{membership: json.RawMessage(`{"membership":{"plan":"free","lifetime":false,"version":1}}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	lookup, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/account/memberships/"+targetUserID, nil)
	lookup.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	lookup.Header.Set("X-Actor-User-Id", "44444444-4444-4444-8444-444444444444")
	response, err := server.Client().Do(lookup)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != operatorID || owner.membershipUserID != targetUserID || owner.membershipCalls != 1 {
		t.Fatalf("membership lookup status/actor/target/calls=%d/%s/%s/%d", response.StatusCode, owner.actor, owner.membershipUserID, owner.membershipCalls)
	}

	grantRaw := "{\n  \"reason\": \"Verified support entitlement.\", \"expected_version\": 1\n}"
	grant, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/"+targetUserID+"/grants", strings.NewReader(grantRaw))
	grant.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	grant.Header.Set("Content-Type", "application/json")
	grant.Header.Set("Idempotency-Key", "idem_membership_grant")
	grant.Header.Set("X-Actor-User-Id", "44444444-4444-4444-8444-444444444444")
	response, err = server.Client().Do(grant)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != operatorID || owner.membershipUserID != targetUserID || owner.key != "idem_membership_grant" || string(owner.grantBody) != grantRaw || owner.grantCalls != 1 {
		t.Fatalf("membership grant status/actor/target/key/body/calls=%d/%s/%s/%q/%q/%d", response.StatusCode, owner.actor, owner.membershipUserID, owner.key, owner.grantBody, owner.grantCalls)
	}

	malicious, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/"+targetUserID+"/grants", strings.NewReader(`{"reason":"spoof","expected_version":1,"actor_user_id":"44444444-4444-4444-8444-444444444444"}`))
	malicious.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	malicious.Header.Set("Content-Type", "application/json")
	malicious.Header.Set("Idempotency-Key", "idem_membership_spoof")
	response, err = server.Client().Do(malicious)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest || owner.grantCalls != 1 {
		t.Fatalf("browser-chosen membership actor status/calls=%d/%d, want 400 and no owner call", response.StatusCode, owner.grantCalls)
	}

	revokeRaw := `{"reason":"Membership correction","expected_version":2}`
	revoke, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/"+targetUserID+"/revocations", strings.NewReader(revokeRaw))
	revoke.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	revoke.Header.Set("Content-Type", "application/json")
	revoke.Header.Set("Idempotency-Key", "idem_membership_revoke")
	response, err = server.Client().Do(revoke)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != operatorID || owner.membershipUserID != targetUserID || owner.key != "idem_membership_revoke" || string(owner.revokeBody) != revokeRaw || owner.revokeCalls != 1 {
		t.Fatalf("membership revoke status/actor/target/key/body/calls=%d/%s/%s/%q/%q/%d", response.StatusCode, owner.actor, owner.membershipUserID, owner.key, owner.revokeBody, owner.revokeCalls)
	}

	owner.err = accountportfolioapi.ErrConflict
	conflict, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/memberships/"+targetUserID+"/grants", strings.NewReader(`{"reason":"stale retry","expected_version":1}`))
	conflict.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	conflict.Header.Set("Content-Type", "application/json")
	conflict.Header.Set("Idempotency-Key", "idem_membership_conflict")
	response, err = server.Client().Do(conflict)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict || owner.grantCalls != 2 {
		t.Fatalf("conflicting membership grant status/calls=%d/%d, want 409 and one owner call", response.StatusCode, owner.grantCalls)
	}

	wantPermissions := []string{"account.membership.write", "account.membership.write", "account.membership.write", "account.membership.write"}
	if strings.Join(platform.accountPermissions, ",") != strings.Join(wantPermissions, ",") {
		t.Fatalf("membership permission checks=%v, want %v", platform.accountPermissions, wantPermissions)
	}
}

func TestAccountPointAdjustmentUsesExactPermissionAndVerifiedServerSessionOperator(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{points: json.RawMessage(`{"balance":120,"entry":{"id":"55555555-5555-4555-8555-555555555555","amount":120,"reason":"Verified support correction.","created_at":"2026-07-28T00:00:00Z"}}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	raw := "{\n  \"user_id\": \"33333333-3333-4333-8333-333333333333\", \"amount\": 120, \"reason\": \"Verified support correction.\"\n}"
	adjustment, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/points/adjustments", strings.NewReader(raw))
	adjustment.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	adjustment.Header.Set("Content-Type", "application/json")
	adjustment.Header.Set("Idempotency-Key", "idem_account_points_adjust")
	adjustment.Header.Set("X-Actor-User-Id", "44444444-4444-4444-8444-444444444444")
	response, err := server.Client().Do(adjustment)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || owner.actor != operatorID || owner.key != "idem_account_points_adjust" || string(owner.pointAdjustmentBody) != raw || owner.pointAdjustmentCalls != 1 {
		t.Fatalf("point adjustment status/actor/key/body/calls=%d/%s/%q/%q/%d", response.StatusCode, owner.actor, owner.key, owner.pointAdjustmentBody, owner.pointAdjustmentCalls)
	}
	if strings.Join(platform.accountPermissions, ",") != "account.points.adjust" {
		t.Fatalf("point adjustment permission checks=%v, want exact account.points.adjust", platform.accountPermissions)
	}

	malicious, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/points/adjustments", strings.NewReader(`{"user_id":"33333333-3333-4333-8333-333333333333","amount":120,"reason":"spoof","operator_user_id":"44444444-4444-4444-8444-444444444444"}`))
	malicious.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	malicious.Header.Set("Content-Type", "application/json")
	malicious.Header.Set("Idempotency-Key", "idem_account_points_spoof")
	response, err = server.Client().Do(malicious)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest || owner.pointAdjustmentCalls != 1 {
		t.Fatalf("browser-chosen point operator status/calls=%d/%d, want 400 and no owner call", response.StatusCode, owner.pointAdjustmentCalls)
	}

	owner.err = accountportfolioapi.ErrConflict
	conflict, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/points/adjustments", strings.NewReader(`{"user_id":"33333333-3333-4333-8333-333333333333","amount":-1,"reason":"stale retry"}`))
	conflict.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	conflict.Header.Set("Content-Type", "application/json")
	conflict.Header.Set("Idempotency-Key", "idem_account_points_conflict")
	response, err = server.Client().Do(conflict)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusConflict || owner.pointAdjustmentCalls != 2 {
		t.Fatalf("conflicting point adjustment status/calls=%d/%d, want 409 and one owner call", response.StatusCode, owner.pointAdjustmentCalls)
	}
	if strings.Join(platform.accountPermissions, ",") != "account.points.adjust,account.points.adjust" {
		t.Fatalf("point adjustment permission history=%v, want two verified checks", platform.accountPermissions)
	}

}

func TestAccountPointAdjustmentRejectsUnsafeAmountsBeforeAuthorizationOrForwarding(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	for _, rejected := range []struct {
		name string
		body string
	}{
		{name: "zero", body: `{"user_id":"33333333-3333-4333-8333-333333333333","amount":0,"reason":"Zero must not be forwarded."}`},
		{name: "positive beyond JavaScript-safe range", body: `{"user_id":"33333333-3333-4333-8333-333333333333","amount":9007199254740992,"reason":"Unsafe positive must not be forwarded."}`},
		{name: "negative beyond JavaScript-safe range", body: `{"user_id":"33333333-3333-4333-8333-333333333333","amount":-9007199254740992,"reason":"Unsafe negative must not be forwarded."}`},
		{name: "fractional", body: `{"user_id":"33333333-3333-4333-8333-333333333333","amount":1.5,"reason":"Fractional value must not be forwarded."}`},
	} {
		t.Run(rejected.name, func(t *testing.T) {
			request, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/account/points/adjustments", strings.NewReader(rejected.body))
			if err != nil {
				t.Fatal(err)
			}
			request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Idempotency-Key", "idem_account_points_invalid_"+strings.ReplaceAll(rejected.name, " ", "_"))
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s status = %d, want 400", rejected.name, response.StatusCode)
			}
		})
	}
	if owner.pointAdjustmentCalls != 0 || len(platform.accountPermissions) != 0 {
		t.Fatalf("invalid point commands forwarded/capability-checked = %d/%v, want 0/no checks", owner.pointAdjustmentCalls, platform.accountPermissions)
	}
}

func TestConsoleSessionAdvertisesMembershipPermissionOnlyAfterVerifiedCheck(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: token},
		accountErrors: map[string]error{
			"account.points.adjust":      platformcore.ErrForbidden,
			"account.tickets.read":       platformcore.ErrForbidden,
			"account.tickets.reply":      platformcore.ErrForbidden,
			"account.tickets.transition": platformcore.ErrForbidden,
		},
	}
	owner := &fakeAccountPortfolio{}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope struct {
		Data contract.ConsoleSession `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("Console membership Session response=%d err=%v", response.StatusCode, err)
	}
	permissions := strings.Join(envelope.Data.AccessContext.Permissions, ",")
	if !strings.Contains(permissions, "account.membership.write") {
		t.Fatalf("Console Session omitted verified membership permission: %v", envelope.Data.AccessContext.Permissions)
	}
	if strings.Contains(permissions, "account.points.adjust") || strings.Contains(permissions, "account.tickets.read") || strings.Contains(permissions, "account.tickets.reply") || strings.Contains(permissions, "account.tickets.transition") {
		t.Fatalf("Console Session advertised unverified account permissions: %v", envelope.Data.AccessContext.Permissions)
	}
}

func TestConsoleSessionAdvertisesPointAdjustmentPermissionOnlyAfterVerifiedCheck(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{
		exchange: platformcore.Exchange{ExchangeToken: token},
		accountErrors: map[string]error{
			"account.membership.write":   platformcore.ErrForbidden,
			"account.tickets.read":       platformcore.ErrForbidden,
			"account.tickets.reply":      platformcore.ErrForbidden,
			"account.tickets.transition": platformcore.ErrForbidden,
		},
	}
	owner := &fakeAccountPortfolio{}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope struct {
		Data contract.ConsoleSession `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("Console point Session response=%d err=%v", response.StatusCode, err)
	}
	permissions := strings.Join(envelope.Data.AccessContext.Permissions, ",")
	if !strings.Contains(permissions, "account.points.adjust") {
		t.Fatalf("Console Session omitted verified point adjustment permission: %v", envelope.Data.AccessContext.Permissions)
	}
	if strings.Contains(permissions, "account.membership.write") || strings.Contains(permissions, "account.tickets.read") || strings.Contains(permissions, "account.tickets.reply") || strings.Contains(permissions, "account.tickets.transition") {
		t.Fatalf("Console Session advertised unverified account permissions: %v", envelope.Data.AccessContext.Permissions)
	}
}

func TestConsoleSessionAdvertisesPlatformWritePermissionOnlyAfterVerifiedCheck(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	readSession := func() contract.ConsoleSession {
		t.Helper()
		request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var envelope struct {
			Data contract.ConsoleSession `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("Console platform Session response=%d err=%v", response.StatusCode, err)
		}
		return envelope.Data
	}

	permissions := strings.Join(readSession().AccessContext.Permissions, ",")
	if !strings.Contains(permissions, "platform.operations.write") {
		t.Fatalf("Console Session omitted verified Platform Operations write permission: %s", permissions)
	}

	platform.platformWriteErr = platformcore.ErrForbidden
	permissions = strings.Join(readSession().AccessContext.Permissions, ",")
	if strings.Contains(permissions, "platform.operations.write") {
		t.Fatalf("Console Session advertised unverified Platform Operations write permission: %s", permissions)
	}
}

func TestConsoleSessionAdvertisesOnlyVerifiedAccountTicketPermissions(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	owner := &fakeAccountPortfolio{}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, owner)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var envelope struct {
		Data contract.ConsoleSession `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("Console account Session response=%d err=%v", response.StatusCode, err)
	}
	permissions := strings.Join(envelope.Data.AccessContext.Permissions, ",")
	for _, permission := range []string{"account.tickets.read", "account.tickets.reply", "account.tickets.transition"} {
		if !strings.Contains(permissions, permission) {
			t.Fatalf("Console Session omitted verified Account permission %q: %v", permission, envelope.Data.AccessContext.Permissions)
		}
	}
	accountScope := false
	for _, scope := range envelope.Data.AccessContext.Scopes {
		if scope.Kind == "product" && scope.ProductCode != nil && *scope.ProductCode == "account-portfolio" {
			accountScope = true
		}
	}
	if !accountScope {
		t.Fatalf("Console Session omitted Account Portfolio Scope: %+v", envelope.Data.AccessContext.Scopes)
	}
}

func TestRequestContextReplacesContractInvalidRequestID(t *testing.T) {
	handler := (&Handler{}).requestContext(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusNoContent)
		if requestID(request) != writer.Header().Get("X-Request-Id") {
			t.Error("request context and response header use different request IDs")
		}
	}))
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	request.Header.Set("X-Request-Id", "req_invalid value!")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	requestID := response.Header().Get("X-Request-Id")
	if requestID == "req_invalid value!" || len(requestID) > 100 || !regexp.MustCompile(`^req_[A-Za-z0-9_-]+$`).MatchString(requestID) {
		t.Fatalf("invalid replacement request ID %q", requestID)
	}
}

func TestConsoleAuthorizationCodeFlowUsesPublicAccountCenterAndConformsToContract(t *testing.T) {
	redisClient := testRedis(t)
	codec, err := session.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakePlatform{exchange: platformcore.Exchange{
		UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: "exchange_token_with_at_least_32_characters", ExpiresAt: time.Now().Add(5 * time.Minute),
	}}
	handler, err := New("https://henukit.cn/account-auth", "console-gateway", "https://henukit.cn/console-api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	client := server.Client()
	client.Jar, _ = cookiejar.New(nil)
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }

	login, err := client.Get(server.URL + "/api/v1/auth/login?return_to=%2Foperations%3Ftab%3Dinbox")
	if err != nil {
		t.Fatal(err)
	}
	defer login.Body.Close()
	if login.StatusCode != http.StatusFound {
		t.Fatalf("login = %d, want 302", login.StatusCode)
	}
	if login.Header.Get("Cache-Control") != "no-store" || login.Header.Get("Referrer-Policy") != "no-referrer" || login.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security headers: %v", login.Header)
	}
	var flowCookie *http.Cookie
	for _, cookie := range login.Cookies() {
		if cookie.Name == oauthFlowCookie {
			flowCookie = cookie
		}
	}
	if flowCookie == nil || !flowCookie.HttpOnly || !flowCookie.Secure || flowCookie.SameSite != http.SameSiteLaxMode || flowCookie.Path != "/" || flowCookie.MaxAge != int(stateTTL.Seconds()) {
		t.Fatalf("invalid browser-bound OAuth cookie: %+v", login.Cookies())
	}
	authorize, err := url.Parse(login.Header.Get("Location"))
	if err != nil || authorize.Host != "henukit.cn" || authorize.Path != "/account-auth/api/v1/oauth/authorize" || authorize.Query().Get("redirect_uri") != "https://henukit.cn/console-api/v1/auth/callback" || authorize.Query().Get("code_challenge_method") != "S256" || len(authorize.Query().Get("code_challenge")) != 43 {
		t.Fatalf("invalid authorize redirect: %s (%v)", login.Header.Get("Location"), err)
	}
	state := authorize.Query().Get("state")
	attackerCallbackClient := &http.Client{Transport: client.Transport, CheckRedirect: client.CheckRedirect}
	unbound, err := attackerCallbackClient.Get(server.URL + "/api/v1/auth/callback?code=authorization_code_123456&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatal(err)
	}
	unbound.Body.Close()
	if unbound.StatusCode != http.StatusBadRequest || fake.exchangeCalls != 0 {
		t.Fatalf("unbound callback = %d with %d exchanges", unbound.StatusCode, fake.exchangeCalls)
	}
	wrongState, err := client.Get(server.URL + "/api/v1/auth/callback?code=authorization_code_123456&state=wrong_browser_bound_state_123456789012")
	if err != nil {
		t.Fatal(err)
	}
	wrongState.Body.Close()
	if wrongState.StatusCode != http.StatusBadRequest || fake.exchangeCalls != 0 {
		t.Fatalf("wrong bound state = %d with %d exchanges", wrongState.StatusCode, fake.exchangeCalls)
	}
	callback, err := client.Get(server.URL + "/api/v1/auth/callback?code=authorization_code_123456&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatal(err)
	}
	defer callback.Body.Close()
	if callback.StatusCode != http.StatusFound || callback.Header.Get("Location") != "/operations?tab=inbox" {
		t.Fatalf("callback = %d %q", callback.StatusCode, callback.Header.Get("Location"))
	}
	var sessionValue *http.Cookie
	for _, cookie := range callback.Cookies() {
		if cookie.Name == sessionCookie {
			sessionValue = cookie
		}
	}
	if sessionValue == nil || !sessionValue.HttpOnly || !sessionValue.Secure || sessionValue.SameSite != http.SameSiteLaxMode || sessionValue.Path != "/" {
		t.Fatalf("invalid Console Session cookie: %+v", callback.Cookies())
	}
	if fake.exchangeCalls != 1 || fake.redirect != "https://henukit.cn/console-api/v1/auth/callback" || len(fake.verifier) != 43 || !strings.HasPrefix(fake.idempotencyKey, "idem_console_") {
		t.Fatalf("unexpected exchange call: %+v", fake)
	}

	replay, _ := client.Get(server.URL + "/api/v1/auth/callback?code=authorization_code_123456&state=" + url.QueryEscape(state))
	replay.Body.Close()
	if replay.StatusCode != http.StatusBadRequest || fake.exchangeCalls != 1 {
		t.Fatalf("replayed callback = %d with %d exchanges", replay.StatusCode, fake.exchangeCalls)
	}

	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(sessionValue)
	sessionResponse, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer sessionResponse.Body.Close()
	payload, _ := io.ReadAll(sessionResponse.Body)
	if sessionResponse.StatusCode != http.StatusOK || strings.Contains(string(payload), fake.exchange.ExchangeToken) {
		t.Fatalf("session response = %d %s", sessionResponse.StatusCode, payload)
	}
	var envelope struct {
		Data contract.ConsoleSession `json:"data"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil || envelope.Data.User.ID != fake.exchange.UserID || len(envelope.Data.AccessContext.Permissions) != 7 || len(envelope.Data.AccessContext.Scopes) != 2 || envelope.Data.AccessContext.Scopes[0].Kind != "platform" || envelope.Data.AccessContext.Scopes[1].ProductCode == nil || *envelope.Data.AccessContext.Scopes[1].ProductCode != "notice" {
		t.Fatalf("invalid access context: %s (%v)", payload, err)
	}
	overviewRequest, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/overview", nil)
	overviewRequest.AddCookie(sessionValue)
	overviewResponse, err := client.Do(overviewRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer overviewResponse.Body.Close()
	var overviewEnvelope struct {
		Data contract.ConsoleOverview `json:"data"`
	}
	if err := json.NewDecoder(overviewResponse.Body).Decode(&overviewEnvelope); err != nil || overviewResponse.StatusCode != http.StatusOK || len(overviewEnvelope.Data.Modules) != 6 {
		t.Fatalf("overview conformance = %d %+v (%v)", overviewResponse.StatusCode, overviewEnvelope.Data, err)
	}
}

func TestConsoleRejectsPrivateDockerAccountCenterURL(t *testing.T) {
	codec, err := session.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	redisClient := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1"})
	t.Cleanup(func() { _ = redisClient.Close() })
	for _, accountCenterURL := range []string{"http://platform-core:8081", "https://platform-core:8081/account-auth", "https://platform-core.:8081/account-auth"} {
		handler, err := New(accountCenterURL, "console-gateway", "https://henukit.cn/console-api/v1/auth/callback", &fakePlatform{}, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		if err == nil || handler != nil {
			t.Fatalf("New(%q) = %v, %v; want private Docker Account Center URL rejected", accountCenterURL, handler, err)
		}
	}
}

func TestConsoleSessionDefaultsToDenyAndClearsRevokedSession(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	fake := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: "exchange_token_with_at_least_32_characters"}, checkErr: platformcore.ErrForbidden}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: fake.exchange.ExchangeToken, ExpiresAt: time.Now().Add(time.Minute)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, _ := server.Client().Do(request)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("default deny = %d, want 403", response.StatusCode)
	}

	fake.checkErr = platformcore.ErrUnauthorized
	request, _ = http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, _ = server.Client().Do(request)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || len(response.Cookies()) != 1 || response.Cookies()[0].MaxAge != -1 {
		t.Fatalf("revoked session = %d cookies=%+v", response.StatusCode, response.Cookies())
	}
}

func TestConsoleRejectsOpenRedirectAndExpiredCookieBeforePlatformCall(t *testing.T) {
	if !validReturnTo("/search?q=10:30") {
		t.Fatal("same-origin URI-reference with colon should be accepted")
	}
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	fake := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: "exchange_token_with_at_least_32_characters"}}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", fake, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	response, _ := server.Client().Get(server.URL + "/api/v1/auth/login?return_to=https%3A%2F%2Fevil.example")
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("open redirect = %d, want 400", response.StatusCode)
	}
	response, _ = server.Client().Get(server.URL + "/api/v1/auth/login?return_to=%2F%5C%5Cevil.example")
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("backslash open redirect = %d, want 400", response.StatusCode)
	}
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: fake.exchange.ExchangeToken, ExpiresAt: time.Now().Add(-time.Second)})
	request, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/session", nil)
	request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	response, _ = server.Client().Do(request)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || fake.checkCalls != 0 {
		t.Fatalf("expired cookie = %d with %d platform checks", response.StatusCode, fake.checkCalls)
	}
}

func testRedis(t *testing.T) *redis.Client {
	t.Helper()
	address := os.Getenv("CONSOLE_GATEWAY_TEST_REDIS_ADDR")
	if address == "" {
		t.Skip("CONSOLE_GATEWAY_TEST_REDIS_ADDR is required")
	}
	client := redis.NewClient(&redis.Options{
		Addr: address,
		DB:   1, // Keep package-level cleanup separate from overview tests.
	})
	if err := client.FlushDB(context.Background()).Err(); err != nil {
		t.Fatalf("flush Redis: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// gateway.go declares each owner client as a concrete *T that stays nil when
// the matching *_API_URL environment variable is empty, then passes that
// variable across an interface boundary (either directly, for notice, or
// through the ownerClients ...any slot, for library/food/account). A nil
// concrete pointer boxed into an interface produces a non-nil interface value
// (type=*T, value=nil): `client == nil` never fires, and calling a method on
// it panics on a nil receiver. Every other test in this file passes a literal
// `nil`, which sidesteps the box entirely and cannot reproduce this — this
// test mirrors gateway.go's real construction path with the real client
// types so it actually exercises the boxing.
func TestUnconfiguredOwnerClientsReturnUnavailableInsteadOfPanicking(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	userID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}

	var noticeClient *noticeapi.Client
	var libraryClient *libraryapi.Client
	var foodClient *foodapi.Client

	handler, err := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, noticeClient, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), libraryClient, foodClient)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: userID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	for _, path := range []string{"/api/v1/notices", "/api/v1/library", "/api/v1/food"} {
		request, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatalf("%s: request failed instead of receiving a graceful response: %v", path, err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("%s status=%d body=%s, want 503 DEPENDENCY_UNAVAILABLE", path, response.StatusCode, body)
		}
	}
}

func TestAccountLookupForwardsEmailOnlyInBodyAndReturnsResolvedAccount(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	operatorID := "171f1c6f-7b10-4c92-91a2-b39bf5af5302"
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{
		exchange:      platformcore.Exchange{ExchangeToken: token},
		accountLookup: json.RawMessage(`{"request_id":"req_lookup","account":{"id":"33333333-3333-4333-8333-333333333333","display_name":"张同学","status":"active"}}`),
	}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, nil)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: operatorID, ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	const email = "student@stu.henu.edu.cn"
	lookup, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/account-lookups", strings.NewReader(`{"email":"`+email+`"}`))
	lookup.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	lookup.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(lookup)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), "张同学") || !strings.Contains(string(body), "33333333-3333-4333-8333-333333333333") {
		t.Fatalf("lookup status=%d body=%s", response.StatusCode, body)
	}
	if string(platform.accountLookupBody) != `{"email":"`+email+`"}` || platform.accountLookupCalls != 1 || platform.operationToken != token {
		t.Fatalf("forwarded body=%q calls=%d token=%q", platform.accountLookupBody, platform.accountLookupCalls, platform.operationToken)
	}
}

func TestAccountLookupReturnsNullAccountWithTheSameEnvelope(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}, accountLookup: json.RawMessage(`{"request_id":"req_lookup_miss","account":null}`)}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, nil)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	lookup, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/account-lookups", strings.NewReader(`{"email":"absent@stu.henu.edu.cn"}`))
	lookup.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	lookup.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(lookup)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(body), `"account":null`) {
		t.Fatalf("miss status=%d body=%s, want 200 with account null", response.StatusCode, body)
	}
}

func TestAccountLookupRejectsInvalidEmailsBeforeForwarding(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, nil)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	for _, email := range []string{"", "not-an-email", "missing@domain", "spaces in@stu.henu.edu.cn", strings.Repeat("a@", 200)} {
		lookup, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/account-lookups", strings.NewReader(`{"email":"`+email+`"}`))
		lookup.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
		lookup.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(lookup)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusBadRequest {
			t.Fatalf("email %q status=%d, want 400", email, response.StatusCode)
		}
	}
	if platform.accountLookupCalls != 0 {
		t.Fatalf("invalid emails reached Platform Core %d times", platform.accountLookupCalls)
	}
}

func TestAccountLookupMapsPlatformCoreDenialsWithoutAConfusingMiss(t *testing.T) {
	redisClient := testRedis(t)
	codec, _ := session.New([]byte("0123456789abcdef0123456789abcdef"))
	token := "exchange_token_with_at_least_32_characters"
	platform := &fakePlatform{exchange: platformcore.Exchange{ExchangeToken: token}, accountLookupErr: platformcore.ErrForbidden}
	handler, _ := New("https://account.henukit.test", "console-gateway", "https://console.henukit.test/api/v1/auth/callback", platform, nil, fakeOverview{}, redisClient, codec, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil, nil, nil)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	encoded, _ := codec.Encode(session.Value{UserID: "171f1c6f-7b10-4c92-91a2-b39bf5af5302", ExchangeToken: token, ExpiresAt: time.Now().Add(time.Minute)})

	lookup, _ := http.NewRequest(http.MethodPost, server.URL+"/api/v1/operations/account-lookups", strings.NewReader(`{"email":"student@stu.henu.edu.cn"}`))
	lookup.AddCookie(&http.Cookie{Name: sessionCookie, Value: encoded})
	lookup.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(lookup)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusForbidden || strings.Contains(string(body), "null") && strings.Contains(string(body), "account") {
		t.Fatalf("denied lookup status=%d body=%s, want 403 and no null-account miss", response.StatusCode, body)
	}
}
