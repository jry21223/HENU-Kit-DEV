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
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"henukit.dev/portal-gateway/internal/accountportfolio"
	"henukit.dev/portal-gateway/internal/campus"
	"henukit.dev/portal-gateway/internal/career"
	"henukit.dev/portal-gateway/internal/config"
	"henukit.dev/portal-gateway/internal/contract"
	"henukit.dev/portal-gateway/internal/foodposts"
	"henukit.dev/portal-gateway/internal/henubotmcp"
	"henukit.dev/portal-gateway/internal/librarydownload"
	"henukit.dev/portal-gateway/internal/platformcore"
	"henukit.dev/portal-gateway/internal/practice"
	"henukit.dev/portal-gateway/internal/practiceai"
	"henukit.dev/portal-gateway/internal/session"
)

// Handler is the Portal Gateway HTTP handler.
type Handler struct {
	status             *statusMonitor
	sessionCodec       *session.Codec
	platform           *platformcore.Client
	displayNames       *practice.DisplayNamesResolver
	quizCraft          *practice.Client
	portalAPI          *http.Client
	portalAPIURL       string
	libraryCompanion   bool
	libraryDownloads   *librarydownload.Client
	accountPortfolio   *accountportfolio.Client
	assistantURL       string
	assistantKey       string
	practiceAI         *practiceai.Client
	practiceAILimiter  *practiceai.Limiter
	practiceAICache    *practiceai.PresetCache
	mcp                *henubotmcp.Client
	mcpPublicLinks     mcpPublicLinks
	foodPosts          *foodposts.Client
	career             *career.Client
	campus             *campus.Client
	campusUploadSlots  chan struct{}
	practiceCommands   *practice.CommandClient
	quizCraftCatalog   *practice.Client
	redis              *redis.Client
	portalOrigin       string
	platformCoreURL    string
	publicPlatformURL  string
	clientID           string
	redirectURI        string
	localOAuthCookie   string
	localSessionCookie string
	trustedProxies     []*net.IPNet
}

var (
	accountIdempotencyKeyPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)
	portalRequestIDPattern       = regexp.MustCompile(`^req_[A-Za-z0-9_-]{1,116}$`)
)

// oauthFlowTTL is the OAuth flow window shared by the Redis state and the
// oauth cookie MaxAge. The flow must survive the full email-code login: a
// signed-out browser lands on Platform Core's own login page after authorize,
// then the user reads the code from mail and enters it. A 5-minute window made
// the callback fail with missing oauth cookie for slow users; 30 minutes
// covers the verification code TTL plus reading mail while staying short
// enough to keep replay exposure bounded. The consumed marker written by a
// successful callback lives for the same window so replays stay classifiable.
const oauthFlowTTL = 30 * time.Minute

// New creates a Handler from config.
func New(cfg config.Config, rdb *redis.Client) (*Handler, error) {
	codec, err := session.NewCodec(cfg.SessionKey)
	if err != nil {
		return nil, fmt.Errorf("session.NewCodec: %w", err)
	}
	trustedProxies := make([]*net.IPNet, 0, len(cfg.TrustedProxyCIDRs))
	for _, value := range cfg.TrustedProxyCIDRs {
		_, network, err := net.ParseCIDR(value)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q", value)
		}
		trustedProxies = append(trustedProxies, network)
	}
	var portfolio *accountportfolio.Client
	if strings.TrimSpace(cfg.AccountPortfolioURL) != "" {
		portfolio, err = accountportfolio.NewClient(
			cfg.AccountPortfolioURL,
			cfg.AccountPortfolioAuth.ClientID,
			cfg.AccountPortfolioAuth.ClientSecret,
			cfg.AccountPortfolioAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("accountportfolio.NewClient: %w", err)
		}
	}
	var libraryDownloads *librarydownload.Client
	if strings.TrimSpace(cfg.LibraryDownloadURL) != "" {
		libraryDownloads, err = librarydownload.NewClient(
			cfg.LibraryDownloadURL,
			cfg.LibraryDownloadAuth.ClientID,
			cfg.LibraryDownloadAuth.ClientSecret,
			cfg.LibraryDownloadAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("librarydownload.NewClient: %w", err)
		}
	}
	var mcp *henubotmcp.Client
	if strings.TrimSpace(cfg.HenuBotPortalMCPURL) != "" && strings.TrimSpace(cfg.HenuBotPortalMCPSecret) != "" {
		mcp, err = henubotmcp.NewClient(cfg.HenuBotPortalMCPURL, cfg.HenuBotPortalMCPSecret)
		if err != nil {
			return nil, fmt.Errorf("henubotmcp.NewClient: %w", err)
		}
	}
	var foodPosts *foodposts.Client
	if strings.TrimSpace(cfg.FoodPostsURL) != "" {
		foodPosts, err = foodposts.NewClient(
			cfg.FoodPostsURL,
			cfg.FoodPostCreateAuth.ClientID, cfg.FoodPostCreateAuth.ClientSecret, cfg.FoodPostCreateAuth.KeyID,
			cfg.FoodPostReadAuth.ClientID, cfg.FoodPostReadAuth.ClientSecret, cfg.FoodPostReadAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("foodposts.NewClient: %w", err)
		}
	}
	var careerClient *career.Client
	if strings.TrimSpace(cfg.CareerURL) != "" {
		careerClient, err = career.NewClient(
			cfg.CareerURL,
			cfg.CareerAuth.ClientID, cfg.CareerAuth.ClientSecret, cfg.CareerAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("career.NewClient: %w", err)
		}
	}
	var campusClient *campus.Client
	if strings.TrimSpace(cfg.CampusPortalAuth.ClientID) != "" &&
		strings.TrimSpace(cfg.CampusPortalAuth.KeyID) != "" && len(cfg.CampusPortalAuth.ClientSecret) >= 16 {
		campusClient, err = campus.NewClient(
			cfg.PortalAPIURL,
			cfg.CampusPortalAuth.ClientID, cfg.CampusPortalAuth.ClientSecret, cfg.CampusPortalAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("campus.NewClient: %w", err)
		}
	}
	var practiceCommands *practice.CommandClient
	if cfg.PracticeCommandsEnabled {
		practiceCommands, err = practice.NewCommandClient(
			cfg.PracticeURL,
			cfg.PracticeCommandAuth.ClientID,
			cfg.PracticeCommandAuth.ClientSecret,
			cfg.PracticeCommandAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("practice.NewCommandClient: %w", err)
		}
	}
	var quizCraftCatalog *practice.Client
	if cfg.QuizCraftCatalogEnabled {
		quizCraftCatalog, err = practice.NewClient(
			cfg.PracticeURL,
			cfg.PracticeAuth.ClientID,
			cfg.PracticeAuth.ClientSecret,
			cfg.PracticeAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("practice.NewClient catalog: %w", err)
		}
	}
	var quizCraft *practice.Client
	if cfg.QuizCraftV2ReadsEnabled {
		quizCraft, err = practice.NewClient(
			cfg.QuizCraftCoreURL,
			cfg.QuizCraftCoreAuth.ClientID,
			cfg.QuizCraftCoreAuth.ClientSecret,
			cfg.QuizCraftCoreAuth.KeyID,
		)
		if err != nil {
			return nil, fmt.Errorf("QuizCraft V2 read client: %w", err)
		}
	}
	platform := platformcore.NewClient(cfg.PlatformCoreURL, cfg.PortalRedirectURI, cfg.PlatformClientID, cfg.PlatformSecret, cfg.PlatformKeyID)
	// The ranking nickname synthesis resolves display names through Platform
	// Core's read-only boundary with a process-internal TTL cache and
	// singleflight (ADR-0038); a Platform Core outage degrades ranking
	// nicknames to 游客x instead of failing the read.
	displayNames := practice.NewDisplayNamesResolver(func(ctx context.Context, requestID string, userIDs []string) (map[string]string, error) {
		return platform.DisplayNames(ctx, userIDs, requestID)
	})
	var practiceAIClient *practiceai.Client
	if cfg.PracticeAI.Enabled {
		client, err := practiceai.NewClient(practiceai.ClientConfig{
			BaseURL:         cfg.PracticeAI.BaseURL,
			APIKey:          cfg.PracticeAI.APIKey,
			Model:           cfg.PracticeAI.Model,
			ReasoningEffort: cfg.PracticeAI.ReasoningEffort,
			Timeout:         time.Duration(cfg.PracticeAI.TimeoutSeconds) * time.Second,
			MaxTokens:       cfg.PracticeAI.MaxTokens,
		})
		if err != nil {
			log.Printf("practice ask-ai disabled: invalid upstream configuration")
		} else {
			practiceAIClient = client
		}
	}
	practiceAILimiter := practiceai.NewLimiter(rdb, practiceai.QuotaConfig{
		UserRPM:        cfg.PracticeAI.UserRPM,
		UserDailyLimit: cfg.PracticeAI.UserDailyLimit,
		AnonRPM:        cfg.PracticeAI.AnonRPM,
		AnonDailyLimit: cfg.PracticeAI.AnonDailyLimit,
		IPRPM:          cfg.PracticeAI.IPRPM,
		IPDailyLimit:   cfg.PracticeAI.IPDailyLimit,
	})
	var practiceAICache *practiceai.PresetCache
	if cfg.PracticeAI.CacheEnabled && rdb != nil {
		practiceAICache = practiceai.NewPresetCache(rdb, practiceai.PresetCacheConfig{
			PromptVersion: cfg.PracticeAI.PromptVersion,
			TTL:           time.Duration(cfg.PracticeAI.CacheTTLDays) * 24 * time.Hour,
		})
	}
	return &Handler{
		status:             newStatusMonitor(cfg),
		sessionCodec:       codec,
		platform:           platform,
		displayNames:       displayNames,
		quizCraft:          quizCraft,
		portalAPI:          &http.Client{Timeout: 10 * time.Second},
		portalAPIURL:       cfg.PortalAPIURL,
		libraryCompanion:   cfg.LibraryCompanionEnabled,
		libraryDownloads:   libraryDownloads,
		accountPortfolio:   portfolio,
		mcp:                mcp,
		mcpPublicLinks:     mcpPublicLinks{LibraryURL: cfg.LibraryMCPPublicURL, KBURL: cfg.KBMCPPublicURL},
		foodPosts:          foodPosts,
		career:             careerClient,
		campus:             campusClient,
		campusUploadSlots:  make(chan struct{}, 1),
		practiceCommands:   practiceCommands,
		quizCraftCatalog:   quizCraftCatalog,
		redis:              rdb,
		assistantURL:       cfg.AssistantUpstreamURL,
		assistantKey:       cfg.AssistantGatewayKey,
		practiceAI:         practiceAIClient,
		practiceAILimiter:  practiceAILimiter,
		practiceAICache:    practiceAICache,
		portalOrigin:       cfg.PortalOrigin,
		platformCoreURL:    cfg.PlatformCoreURL,
		publicPlatformURL:  firstNonEmpty(cfg.PlatformCorePublicURL, cfg.PlatformCoreURL),
		clientID:           cfg.PlatformClientID,
		redirectURI:        cfg.PortalRedirectURI,
		localOAuthCookie:   firstNonEmpty(cfg.LocalOAuthCookieName, "henukit_portal_oauth_local"),
		localSessionCookie: firstNonEmpty(cfg.LocalSessionCookieName, "henukit_portal_session_local"),
		trustedProxies:     trustedProxies,
	}, nil
}

// Router builds the chi router with all Portal Gateway routes.
func (h *Handler) Router() chi.Router {
	r := chi.NewRouter()
	r.Use(requestID)

	r.Get("/api/v1/healthz", h.healthz)
	r.Get("/api/v1/status", h.publicStatus)
	r.Get("/api/v1/auth/login", h.login)
	r.Get("/api/v1/auth/callback", h.callback)
	r.Get("/api/v1/session", h.getSession)
	r.Post("/api/v1/session/logout", h.logout)
	for _, action := range []string{"authorize", "status", "unlink"} {
		r.Post("/api/v1/account/qq-binding/"+action, h.qqBinding)
	}
	r.Post("/api/v1/assistant/chat", h.assistantChat)
	r.Post("/api/v1/assistant/quiz/submit", h.assistantQuizSubmit)
	r.Get("/api/v1/account/mcp", h.mcpAccess)
	r.Post("/api/v1/account/mcp/campus-account/bind", h.mcpCommand(henubotmcp.CampusBindPath))
	r.Post("/api/v1/account/mcp/campus-account/unbind", h.mcpCommand(mcpUnbindPath))
	r.Get("/api/v1/account/mcp/electricity", h.mcpElectricityGet)
	r.Get("/api/v1/account/mcp/electricity/catalog", h.mcpElectricityCatalog)
	r.Post("/api/v1/account/mcp/electricity/bind", h.mcpElectricityBind)
	r.Post("/api/v1/account/mcp/electricity/unbind", h.mcpElectricityUnbind)
	r.Post("/api/v1/account/mcp/tokens", h.mcpCommand(mcpTokensPath))
	r.Post("/api/v1/account/mcp/tokens/{token_id}/revoke", h.mcpCommand(mcpRevokePath))
	r.Get("/api/v1/account/summary", h.accountSummary)
	r.Get("/api/v1/account/points", h.accountPoints)
	r.Get("/api/v1/account/membership", h.accountMembership)
	r.Get("/api/v1/account/notifications", h.accountNotifications)
	r.Post("/api/v1/account/notifications/{notification_id}/read", h.accountNotificationRead)
	r.Get("/api/v1/account/tickets", h.accountTickets)
	r.Post("/api/v1/account/tickets", h.accountTicketCreate)
	r.Get("/api/v1/account/tickets/{ticket_id}", h.accountTicket)
	r.Post("/api/v1/account/tickets/{ticket_id}/follow-ups", h.accountTicketFollowUp)
	r.Get("/api/v1/account/membership-orders", h.accountMembershipOrders)
	r.Post("/api/v1/account/membership-orders", h.accountMembershipOrderCreate)
	// QuizCraft V2 read routes are registered unconditionally (ADR-0036). The
	// PORTAL_ENABLE_QUIZCRAFT_* flags no longer decide whether a route exists —
	// they decide whether the matching read client exists. Each handler fails
	// closed on its own when its client is nil: public reads (catalog,
	// rankings) answer an honest 404 and actor-bound reads (stats, favorites,
	// feedback status) answer an honest 503, never a legacy portal-api or mock
	// fallback.
	r.HandleFunc("/api/v1/practice/training", h.trainingNotFound)
	r.HandleFunc("/api/v1/practice/training/*", h.trainingNotFound)
	r.Get("/api/v1/practice/training/catalog", h.training)
	r.Get("/api/v1/practice/training/review-items", h.training)
	r.Post("/api/v1/practice/training/sessions", h.training)
	r.Get("/api/v1/practice/training/sessions/{session_id}", h.training)
	r.Post("/api/v1/practice/training/sessions/{session_id}/answers", h.training)
	r.Post("/api/v1/practice/training/sessions/{session_id}/hints", h.training)
	r.Get("/api/v1/practice/training/sessions/{session_id}/review", h.training)
	r.Post("/api/v1/practice/training/sessions/{session_id}/reveals", h.training)
	r.Get("/api/v1/practice/catalog", h.getQuizCraftCatalog)
	r.Get("/api/v1/practice/feedback-board", h.getQuizCraftFeedbackBoard)
	r.Get("/api/v1/practice/banks/{bank_id}/difficulty", h.getQuizCraftBankDifficulty)
	r.Put("/api/v1/practice/banks/{bank_id}/difficulty-rating", h.upsertQuizCraftBankDifficultyRating)
	r.Get(practice.OverallRankingPath, h.getQuizCraftOverallRanking)
	r.Get(practice.BankRankingPath, h.getQuizCraftBankRanking)

	// This is the sole browser-visible QuizCraft write boundary. It is not a
	// generic proxy and stays unavailable until the explicit #166 cutover gate
	// has provisioned independent command credentials on both services.
	r.Post("/api/v1/practice/sessions", h.createPracticeSession)
	r.Post("/api/v1/practice/sessions/{session_id}/answers", h.submitPracticeAnswer)
	r.Post("/api/v1/practice/ask-ai", h.practiceAskAI)
	// Corrections are the one user-created QuizCraft command after sessions and
	// answers. Like them it is an explicit signed command, never a wildcard
	// proxy write; unlike them it is signed-in-only. The status read is the
	// matching actor-bound read and must never fall back to the generic proxy.
	r.Post("/api/v1/practice/feedback", h.createPracticeFeedback)
	r.Get("/api/v1/practice/feedback/{feedback_id}/status", h.getPracticeFeedbackStatus)
	// Favorites are signed-in learning state: writes are explicit signed
	// commands, reads are actor-bound like personal stats.
	r.Get("/api/v1/practice/favorites", h.favoritesOverview)
	r.Get("/api/v1/practice/banks/{bank_id}/favorites", h.favoritesList)
	r.Get("/api/v1/practice/review-questions", h.practiceReviewQuestions)
	r.Put("/api/v1/practice/banks/{bank_id}/favorites/{question_id}", h.favoriteQuestion)
	r.Delete("/api/v1/practice/banks/{bank_id}/favorites/{question_id}", h.unfavoriteQuestion)
	r.Post("/api/v1/practice/banks/{bank_id}/favorites/practice-sessions", h.createFavoritesSession)

	// The owner-backed download command must shadow the public-data wildcard.
	// Browser callers select only a material ID, never a storage key or URL.
	r.Get(contract.LibraryDownloadRoute, h.libraryDownload)
	r.Get("/api/v1/library/materials/{material_id}/cover", h.libraryMaterialCover)
	r.Get("/api/v1/library/materials/{material_id}/preview", h.libraryMaterialPreview)
	r.Head("/api/v1/library/materials/{material_id}/preview", h.libraryMaterialPreview)
	// The complete owner snapshot shadows Portal API's legacy mock catalog. It
	// carries no browser filters so the global facts remain filter-independent.
	r.Get("/api/v1/library/materials", h.libraryCatalog)
	r.Get("/api/v1/library/material-counts", h.libraryMaterialCounts)
	r.Get("/api/v1/library/materials/{material_id}", h.libraryMaterial)
	r.Get("/api/v1/library/leaderboard", h.libraryLeaderboard)
	r.Get("/api/v1/exam-scopes", h.listExamScopes)
	r.Post("/api/v1/exam-scopes/submissions", h.createExamScopeSubmission)
	r.Get("/api/v1/exam-scopes/{slug}", h.getExamScope)
	r.Route("/api/v1/library/submissions", func(sub chi.Router) {
		sub.Get("/companion", h.libraryCompanionPage)
		sub.Post("/upload-intents", h.createLibrarySubmissionUploadIntent)
		sub.Get("/mine", h.listMyLibrarySubmissions)
		sub.Post("/{id}/finalize", h.finalizeLibrarySubmission)
		sub.Post("/{id}/withdraw", h.withdrawLibrarySubmission)
		sub.HandleFunc("/*", h.libraryNotFound)
		sub.HandleFunc("/", h.libraryNotFound)
	})
	// Internal GHA ingestion/callback routes are handled directly by Nginx -> Library
	// and must never fall through to portal-api.
	r.HandleFunc("/api/v1/library/internal", h.libraryNotFound)
	r.HandleFunc("/api/v1/library/internal/*", h.libraryNotFound)

	// Product data — proxy to portal-api (public, no auth required)
	r.Get("/api/v1/library/*", h.proxyToPortalAPI)
	// The Food Post boundary shadows the legacy food wildcard: public reads and
	// the signed-in create command go to the Food service with independent
	// credentials and never fall back to the Portal API proxy. The exact routes
	// are registered before the wildcard, and /posts/mine before /posts/{post_id}.
	r.Post("/api/v1/food/posts", h.createFoodPost)
	r.Put("/api/v1/food/posts/{post_id}", h.updateFoodPost)
	r.Get("/api/v1/food/posts/{post_id}/edit", h.authorFoodPost)
	r.Get("/api/v1/food/posts", h.listFoodPosts)
	r.Get("/api/v1/food/posts/mine", h.myFoodPosts)
	r.Get("/api/v1/food/posts/{post_id}", h.foodPostDetail)
	r.Get("/api/v1/food/posts/{post_id}/images/{position}", h.foodPostImage)
	r.Get("/api/v1/food/venues", h.foodVenues)
	r.Get("/api/v1/food/*", h.proxyToPortalAPI)
	// The Career boundary shadows any future legacy career wildcard: exact
	// actor-bound routes to the Career service, gated on Account Portfolio
	// lifetime membership. Never proxied to the Portal API.
	r.Post("/api/v1/career/searches", h.createCareerSearch)
	r.Get("/api/v1/career/searches", h.listCareerSearches)
	r.Get("/api/v1/career/searches/{search_id}", h.careerSearchStatus)
	r.Get("/api/v1/career/profile", h.getCareerProfile)
	r.Put("/api/v1/career/profile", h.updateCareerProfile)
	r.Post("/api/v1/career/profile/suifications", h.createCareerSuification)
	r.Post("/api/v1/career/profile/extractions", h.createCareerExtraction)
	r.Get("/api/v1/career/profile/extractions/{extraction_id}", h.careerExtractionStatus)
	// This private V2 route is never proxied to legacy Portal API data. Before
	// #166 enables the V2 client it returns an honest unavailable response.
	r.Get("/api/v1/practice/stats", h.personalPracticeStats)
	// Legacy practice read endpoints removed by ADR-0036 no longer proxy to
	// portal-api and have no mock/legacy fallback: the Portal UI has migrated
	// to the V2 catalog (/api/v1/practice/catalog) and the Core ranking
	// contract (/api/v1/rankings/*). These exact routes fail closed with an
	// honest 404 plus a migration hint so a stale client never receives a
	// fabricated success response.
	r.Get("/api/v1/practice/banks", h.practiceLegacyGone)
	r.Get("/api/v1/practice/schools", h.practiceLegacyGone)
	r.Get("/api/v1/practice/lists/{list_id}", h.practiceLegacyGone)
	r.Get("/api/v1/practice/leaderboard", h.practiceLegacyGone)
	r.Get("/api/v1/practice/*", h.proxyToPortalAPI)
	// Exact authenticated Campus workflow & private Contact Book routes shadow the public GET wildcard.
	r.Get("/api/v1/campus/contact-book", h.campusGetContactBook)
	r.Put("/api/v1/campus/contact-book", h.campusPutContactBook)
	r.Post("/api/v1/campus/items", h.campusCreateItem)
	r.Get("/api/v1/campus/items/{id}/images/{position}", h.proxyToPortalAPI)
	r.Post("/api/v1/campus/items/{id}/messages", h.campusCreateMessage)
	r.Get("/api/v1/campus/items/{id}/exchanges", h.campusListExchanges)
	r.Post("/api/v1/campus/items/{id}/exchanges", h.campusRequestExchange)
	r.Post("/api/v1/campus/items/{id}/exchanges/{exchange_id}/respond", h.campusRespondExchange)
	r.Post("/api/v1/campus/items/{id}/complete", h.campusCompleteItem)
	r.Get("/api/v1/campus/*", h.proxyToPortalAPI)
	r.Get("/api/v1/notices", h.proxyToPortalAPI)

	return r
}

type browserLibraryMaterial struct {
	ID                string                               `json:"id"`
	Type              string                               `json:"type"`
	Subject           string                               `json:"subject"`
	Title             string                               `json:"title"`
	Author            string                               `json:"author"`
	Intro             string                               `json:"intro"`
	Tags              []string                             `json:"tags,omitempty"`
	TOC               []string                             `json:"toc"`
	Pages             [][]string                           `json:"pages"`
	Price             int64                                `json:"price"`
	PreviewPages      int64                                `json:"previewPages"`
	Downloads         int64                                `json:"downloads"`
	DownloadAvailable bool                                 `json:"downloadAvailable"`
	FileSize          int64                                `json:"fileSize"`
	FileFormat        string                               `json:"fileFormat,omitempty"`
	CoverURL          string                               `json:"coverUrl,omitempty"`
	Attribution       *librarydownload.MaterialAttribution `json:"attribution,omitempty"`
}

func (h *Handler) libraryCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料库筛选请在页面内完成。")
		return
	}
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	catalog, err := h.libraryDownloads.Catalog(r.Context(), requestIDOf(w, r))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	materials := make([]browserLibraryMaterial, 0, len(catalog.Materials))
	for _, material := range catalog.Materials {
		materials = append(materials, toBrowserLibraryMaterial(material))
	}
	releaseID := any(nil)
	if catalog.ReleaseID != nil {
		releaseID = *catalog.ReleaseID
	}
	countingSince := any(nil)
	if catalog.CountingSince != nil {
		countingSince = catalog.CountingSince.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"materials": materials,
		"statistics": map[string]any{
			"releaseId": releaseID, "materialCount": catalog.MaterialCount,
			"downloadStarts": catalog.DownloadStarts,
			"countingSince":  countingSince,
			"asOf":           catalog.AsOf.UTC().Format(time.RFC3339),
		},
		"request_id": requestIDOf(w, r),
	})
}

// libraryMaterialCounts serves the home page's per-type totals (#555) without
// the catalog. Like the catalog it takes no browser filter and fails closed.
func (h *Handler) libraryMaterialCounts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料库筛选请在页面内完成。")
		return
	}
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	counts, err := h.libraryDownloads.TypeCounts(r.Context(), requestIDOf(w, r))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	releaseID := any(nil)
	if counts.ReleaseID != nil {
		releaseID = *counts.ReleaseID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts": map[string]any{
			"releaseId": releaseID, "materialCount": counts.MaterialCount,
			"byType": counts.ByType,
			"asOf":   counts.AsOf.UTC().Format(time.RFC3339),
		},
		"request_id": requestIDOf(w, r),
	})
}

func (h *Handler) libraryMaterial(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "资料请求无效，请返回资料库重新选择。")
		return
	}
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	catalog, err := h.libraryDownloads.Catalog(r.Context(), requestIDOf(w, r))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "LIBRARY_TEMPORARILY_UNAVAILABLE", "资料库暂时无法加载，请稍后重试。")
		return
	}
	id := chi.URLParam(r, "material_id")
	for _, material := range catalog.Materials {
		if material.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"material": toBrowserLibraryMaterial(material), "request_id": requestIDOf(w, r)})
			return
		}
	}
	writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "资料不存在或已下架，请返回资料库重新选择。")
}

func toBrowserLibraryMaterial(material librarydownload.PublicMaterial) browserLibraryMaterial {
	var attribution *librarydownload.MaterialAttribution
	if material.Attribution != nil && !material.Attribution.Empty() {
		attribution = &librarydownload.MaterialAttribution{
			Authors:    slices.Clone(material.Attribution.Authors),
			Collectors: slices.Clone(material.Attribution.Collectors),
		}
	}
	var tags []string
	if len(material.Tags) > 0 {
		tags = slices.Clone(material.Tags)
	}
	return browserLibraryMaterial{
		ID: material.ID, Type: material.Type, Subject: material.Subject, Title: material.Title,
		Author: "资料库收录", Intro: material.Intro, Tags: tags, TOC: []string{}, Pages: [][]string{}, Price: 0,
		PreviewPages: 0, Downloads: material.Downloads, DownloadAvailable: material.DownloadAvailable,
		FileSize: material.FileSize, FileFormat: extractFileFormat(material.FileName),
		CoverURL: browserCoverURL(material.ID, material.CoverURL), Attribution: attribution,
	}
}

func browserCoverURL(materialID, rawCoverURL string) string {
	trimmed := strings.TrimSpace(rawCoverURL)
	if trimmed == "" || len(trimmed) > 512 {
		return ""
	}
	if strings.HasPrefix(trimmed, "https://"+librarydownload.PublicOSSHost+"/covers/") || strings.HasPrefix(trimmed, "covers/") {
		return "/api/v1/library/materials/" + materialID + "/cover"
	}
	if strings.HasPrefix(trimmed, "https://") {
		return trimmed
	}
	return ""
}

func extractFileFormat(fileName string) string {
	trimmed := strings.TrimSpace(fileName)
	dot := strings.LastIndex(trimmed, ".")
	if dot <= 0 || dot == len(trimmed)-1 {
		return ""
	}
	ext := strings.ToLower(trimmed[dot+1:])
	if len(ext) > 12 {
		return ""
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ""
		}
	}
	return ext
}

func (h *Handler) libraryDownload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "DOWNLOAD_TEMPORARILY_UNAVAILABLE", "暂时无法生成下载链接，请稍后重试。")
		return
	}
	grant, err := h.libraryDownloads.Start(r.Context(), chi.URLParam(r, "material_id"), requestIDOf(w, r))
	if err != nil {
		switch {
		case errors.Is(err, librarydownload.ErrBadRequest):
			writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "资料不存在或已下架，请返回资料库重新选择。")
		case errors.Is(err, librarydownload.ErrNotFound):
			writeError(w, r, http.StatusNotFound, "MATERIAL_NOT_AVAILABLE", "资料不存在或已下架，请返回资料库重新选择。")
		case errors.Is(err, librarydownload.ErrInvalid):
			writeError(w, r, http.StatusServiceUnavailable, "DOWNLOAD_TEMPORARILY_UNAVAILABLE", "暂时无法生成下载链接，请稍后重试。")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "DOWNLOAD_TEMPORARILY_UNAVAILABLE", "暂时无法生成下载链接，请稍后重试。")
		}
		return
	}
	w.Header().Set("Location", grant.Location)
	w.WriteHeader(http.StatusSeeOther)
}

func (h *Handler) libraryMaterialCover(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawQuery != "" {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "封面请求无效。")
		return
	}
	if h.libraryDownloads == nil {
		writeError(w, r, http.StatusServiceUnavailable, "COVER_TEMPORARILY_UNAVAILABLE", "封面暂时无法加载，请稍后重试。")
		return
	}
	image, err := h.libraryDownloads.FetchCover(r.Context(), chi.URLParam(r, "material_id"), requestIDOf(w, r))
	if err != nil {
		switch {
		case errors.Is(err, librarydownload.ErrBadRequest), errors.Is(err, librarydownload.ErrNotFound):
			writeError(w, r, http.StatusNotFound, "COVER_NOT_AVAILABLE", "该资料暂无可用封面。")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "COVER_TEMPORARILY_UNAVAILABLE", "封面暂时无法加载，请稍后重试。")
		}
		return
	}
	w.Header().Set("Content-Type", image.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "public, max-age=3600, stale-while-revalidate=86400")
	w.Header().Set("ETag", image.ETag)
	if match := strings.TrimSpace(r.Header.Get("If-None-Match")); match != "" && match == image.ETag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(image.Bytes)
}

// --- Middleware ---

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-Id"))
		if !portalRequestIDPattern.MatchString(id) {
			id = "req_" + strings.ReplaceAll(uuid(), "-", "")
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r)
	})
}

// --- Handlers ---

func (h *Handler) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	returnTo := r.URL.Query().Get("return_to")
	if returnTo == "" || returnTo[0] != '/' {
		returnTo = "/"
	}

	state := randomBytes(32)
	// RFC 7636: code_verifier is a high-entropy string; code_challenge is
	// BASE64URL(SHA256(ASCII(code_verifier))). Hash the same string we store
	// and later send as code_verifier — never the raw pre-encoding bytes.
	verifier := base64.RawURLEncoding.EncodeToString(randomBytes(32))
	browserNonce := randomBytes(32)

	stateHash := sha256Hex(state)
	browserHash := sha256Hex(browserNonce)

	payload, _ := json.Marshal(map[string]string{
		"verifier":  verifier,
		"return_to": returnTo,
	})
	// The OAuth flow must survive the full email-code login: a signed-out
	// browser lands on Platform Core's own login page after authorize, then
	// the user reads the code from mail and enters it. A 5-minute window made
	// the callback fail with missing oauth cookie for slow users; 30 minutes
	// covers the verification code TTL plus reading mail while staying short
	// enough to keep replay exposure bounded.
	key := fmt.Sprintf("portal:oauth-state:%s:%s", stateHash, browserHash)
	if err := h.redis.Set(r.Context(), key, payload, oauthFlowTTL).Err(); err != nil {
		// Redis holds single-use OAuth state and PKCE replay protection; fail
		// closed before redirecting or setting cookies when coordination is down.
		log.Printf("portal-gateway oauth state write failed request_id=%s", requestIDOf(w, r))
		setPrivateResponseHeaders(w)
		writeError(w, r, http.StatusServiceUnavailable, "STATE_UNAVAILABLE", "登录暂时不可用，请稍后再试")
		return
	}

	cookies := h.browserCookies(r)
	http.SetCookie(w, &http.Cookie{
		Name:     cookies.oauth,
		Value:    base64.RawURLEncoding.EncodeToString(browserNonce),
		Path:     "/",
		HttpOnly: true,
		Secure:   cookies.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(oauthFlowTTL.Seconds()),
	})

	codeChallenge := s256Challenge(verifier)

	redirectURL := fmt.Sprintf(
		"%s/api/v1/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s&state=%s&code_challenge=%s&code_challenge_method=S256",
		firstNonEmpty(h.publicPlatformURL, h.platformCoreURL), h.clientID, url.QueryEscape(h.redirectURI),
		base64.RawURLEncoding.EncodeToString(state), codeChallenge,
	)

	http.Redirect(w, r, redirectURL, http.StatusFound)
}

func (h *Handler) callback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		h.failCallbackToLogin(w, r, "missing_code_or_state")
		return
	}

	cookies := h.browserCookies(r)
	cookie, err := r.Cookie(cookies.oauth)
	if err != nil {
		h.failCallbackToLogin(w, r, "missing_oauth_cookie")
		return
	}
	browserNonce, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		h.failCallbackToLogin(w, r, "invalid_oauth_cookie")
		return
	}
	stateBytes, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(stateBytes) != 32 {
		h.failCallbackToLogin(w, r, "invalid_state")
		return
	}

	stateHash := sha256Hex(stateBytes)
	browserHash := sha256Hex(browserNonce)
	key := fmt.Sprintf("portal:oauth-state:%s:%s", stateHash, browserHash)

	data, err := h.redis.GetDel(r.Context(), key).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			// Redis going down is a dependency failure, not an expired or replayed
			// flow: fail closed with the honest service error.
			log.Printf("portal-gateway oauth state lookup failed request_id=%s", requestIDOf(w, r))
			writeError(w, r, http.StatusServiceUnavailable, "STATE_UNAVAILABLE", "登录暂时不可用，请稍后再试")
			return
		}
		// The single-use state is gone. A successful callback leaves a consumed
		// marker behind, so a miss with a marker present is a replay; a miss
		// without one is an expired flow window. This is what lets production
		// logs answer "slow email login" vs "back-button replay".
		markerKey := fmt.Sprintf("portal:oauth-consumed:%s", stateHash)
		if _, markerErr := h.redis.Get(r.Context(), markerKey).Result(); markerErr == nil {
			h.failCallbackToLogin(w, r, "replayed_callback")
			return
		}
		h.failCallbackToLogin(w, r, "expired_state")
		return
	}

	var stored map[string]string
	if err := json.Unmarshal(data, &stored); err != nil {
		h.failCallbackToLogin(w, r, "corrupt_state")
		return
	}

	// Best-effort consumed marker: a later replay of this state (back-button,
	// double navigation) classifies as replayed_callback instead of masking as
	// expired_state. Failure to write only degrades the classification.
	h.redis.Set(r.Context(), fmt.Sprintf("portal:oauth-consumed:%s", stateHash), "1", oauthFlowTTL)

	http.SetCookie(w, &http.Cookie{
		Name: cookies.oauth, Value: "", Path: "/",
		HttpOnly: true, Secure: cookies.secure, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0),
	})

	idempotencyKey := hex.EncodeToString(stateBytes[:16])
	result, err := h.platform.ExchangeCode(r.Context(), code, stored["verifier"], idempotencyKey)
	if err != nil {
		code := "exchange_error"
		status := http.StatusInternalServerError
		if err == platformcore.ErrUnauthorized {
			code = "exchange failed"
			status = http.StatusUnauthorized
		}
		// Redacted: never log code, verifier, cookies, email, or secrets.
		log.Printf("portal-gateway oauth exchange failed request_id=%s category=%s", requestIDOf(w, r), code)
		writeError(w, r, status, code, "登录没有成功，请重新登录；如果反复失败请稍后再试")
		return
	}

	encoded, err := h.sessionCodec.Encode(session.Value{
		ActiveVerified: h.libraryCompanion && result.ActiveVerified,
		UserID:         result.UserID, DisplayName: result.DisplayName,
		ExchangeToken: result.SessionExchangeToken, ExpiresAt: result.ExpiresAt,
	})
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "session encode error", "登录没有成功，请重新登录；如果反复失败请稍后再试")
		return
	}

	maxAge := int(time.Until(result.ExpiresAt).Seconds())
	http.SetCookie(w, &http.Cookie{
		Name: cookies.session, Value: encoded, Path: "/",
		HttpOnly: true, Secure: cookies.secure, SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	})

	returnTo := stored["return_to"]
	if returnTo == "" {
		returnTo = "/"
	}
	http.Redirect(w, r, h.portalOrigin+returnTo, http.StatusFound)
}

// failCallbackToLogin redirects a failed or replayed OAuth callback back into
// the login entry so the browser recovers through a fresh flow instead of a
// raw JSON error page. The category is logged (redacted, with the request id)
// so production failures can be classified as flow-expiry vs callback-replay.
func (h *Handler) failCallbackToLogin(w http.ResponseWriter, r *http.Request, category string) {
	log.Printf("portal-gateway oauth callback failed request_id=%s category=%s", requestIDOf(w, r), category)
	// Relative Location keeps the browser on its current host and scheme; the
	// login entry defaults return_to to "/" and issues a fresh flow.
	http.Redirect(w, r, "/api/v1/auth/login?return_to="+url.QueryEscape("/"), http.StatusFound)
}

func (h *Handler) getSession(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	v, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录"})
		return
	}
	var displayName *string
	if v.DisplayName != "" {
		displayName = &v.DisplayName
	}
	writeJSON(w, http.StatusOK, contract.PortalSession{
		UserID: v.UserID, DisplayName: displayName, ExpiresAt: v.ExpiresAt,
	})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	cookies := h.browserCookies(r)
	http.SetCookie(w, &http.Cookie{
		Name: cookies.session, Value: "", Path: "/",
		HttpOnly: true, Secure: cookies.secure, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0),
	})
	writeJSON(w, http.StatusOK, map[string]string{"status": "signed_out"})
}

type accountRead func(context.Context, string, string) (json.RawMessage, error)
type accountCommand func(context.Context, string, string, string, []byte) (json.RawMessage, error)

type pointsPage struct {
	cursor string
	limit  int
}

func accountPointsPage(r *http.Request) (pointsPage, error) {
	query := r.URL.Query()
	for key := range query {
		if key != "cursor" && key != "limit" {
			return pointsPage{}, errors.New("unknown point page query")
		}
	}
	if len(query["cursor"]) > 1 || len(query["limit"]) > 1 {
		return pointsPage{}, errors.New("duplicate point page query")
	}
	page := pointsPage{limit: 20}
	if values, exists := query["cursor"]; exists {
		page.cursor = values[0]
		if page.cursor == "" || len(page.cursor) > 512 || strings.TrimSpace(page.cursor) != page.cursor {
			return pointsPage{}, errors.New("invalid point cursor")
		}
	}
	if values, exists := query["limit"]; exists {
		if values[0] == "" || strings.TrimSpace(values[0]) != values[0] {
			return pointsPage{}, errors.New("invalid point page limit")
		}
		limit, err := strconv.Atoi(values[0])
		if err != nil || limit < 1 || limit > 50 {
			return pointsPage{}, errors.New("invalid point page limit")
		}
		page.limit = limit
	}
	return page, nil
}

func (h *Handler) accountSummary(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.Summary(ctx, actorUserID, requestID)
	})
}

func (h *Handler) accountPoints(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		page, err := accountPointsPage(r)
		if err != nil {
			return nil, accountportfolio.ErrBadRequest
		}
		return h.accountPortfolio.PointsPage(ctx, actorUserID, requestID, page.cursor, page.limit)
	})
}

func (h *Handler) accountMembership(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.Membership(ctx, actorUserID, requestID)
	})
}

func (h *Handler) accountNotifications(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.Notifications(ctx, actorUserID, requestID)
	})
}

func (h *Handler) accountTickets(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.Tickets(ctx, actorUserID, requestID)
	})
}

func (h *Handler) accountTicket(w http.ResponseWriter, r *http.Request) {
	ticketID := chi.URLParam(r, "ticket_id")
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.Ticket(ctx, actorUserID, requestID, ticketID)
	})
}

func (h *Handler) accountTicketCreate(w http.ResponseWriter, r *http.Request) {
	h.accountCommand(w, r, http.StatusCreated, true, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.accountPortfolio.CreateTicket(ctx, actorUserID, requestID, idempotencyKey, raw)
	})
}

func (h *Handler) accountTicketFollowUp(w http.ResponseWriter, r *http.Request) {
	ticketID := chi.URLParam(r, "ticket_id")
	h.accountCommand(w, r, http.StatusOK, true, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.accountPortfolio.FollowUp(ctx, actorUserID, requestID, ticketID, idempotencyKey, raw)
	})
}

func (h *Handler) accountNotificationRead(w http.ResponseWriter, r *http.Request) {
	notificationID := chi.URLParam(r, "notification_id")
	h.accountCommand(w, r, http.StatusOK, false, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.accountPortfolio.MarkNotificationRead(ctx, actorUserID, requestID, notificationID, idempotencyKey)
	})
}

func (h *Handler) accountMembershipOrders(w http.ResponseWriter, r *http.Request) {
	h.accountRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.accountPortfolio.MembershipOrders(ctx, actorUserID, requestID)
	})
}

// accountMembershipOrderCreate is the ADR-0019 write exception. It forwards
// only a user creating their own order; close, refund, and every other order
// command stay on the separately authenticated Console path.
func (h *Handler) accountMembershipOrderCreate(w http.ResponseWriter, r *http.Request) {
	h.accountCommand(w, r, http.StatusCreated, true, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.accountPortfolio.CreateMembershipOrder(ctx, actorUserID, requestID, idempotencyKey, raw)
	})
}

func (h *Handler) accountRead(w http.ResponseWriter, r *http.Request, read accountRead) {
	// Account facts are private and must not be stored by a browser or
	// intermediary while the Portal Session remains active.
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	if h.accountPortfolio == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "account_portfolio_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		return
	}
	data, err := read(r.Context(), value.UserID, requestIDOf(w, r))
	if err != nil {
		h.writeAccountFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) accountCommand(w http.ResponseWriter, r *http.Request, successStatus int, bodyRequired bool, command accountCommand) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	if h.accountPortfolio == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "account_portfolio_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !validAccountIdempotencyKey(idempotencyKey) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "account_idempotency_key_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	var raw []byte
	if bodyRequired {
		raw, err = readAccountCommandBody(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "account_command_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
			return
		}
	}
	data, err := command(r.Context(), value.UserID, requestIDOf(w, r), idempotencyKey, raw)
	if err != nil {
		h.writeAccountFailure(w, r, err)
		return
	}
	writeJSON(w, successStatus, struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}{Data: data, RequestID: requestIDOf(w, r)})
}

func (h *Handler) writeAccountFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, accountportfolio.ErrBadRequest):
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "account_command_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, accountportfolio.ErrUnauthorized):
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
	case errors.Is(err, accountportfolio.ErrNotFound):
		writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{Error: "account_resource_not_found", Message: "内容不存在或已下架", RequestID: requestIDOf(w, r)})
	case errors.Is(err, accountportfolio.ErrConflict):
		writeJSON(w, http.StatusConflict, contract.ErrorEnvelope{Error: "account_command_conflict", Message: "操作内容有更新，请刷新后重试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, accountportfolio.ErrInvalid):
		writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "account_portfolio_invalid_response", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
	case errors.Is(err, accountportfolio.ErrPaymentProviderUnavailable):
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "membership_payment_unavailable", Message: "支付服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
	default:
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "account_portfolio_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
	}
}

func readAccountCommandBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, fmt.Errorf("request body is required")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
	if err != nil || len(raw) == 0 || len(raw) > 64<<10 {
		return nil, fmt.Errorf("request body is invalid")
	}
	return raw, nil
}

func validAccountIdempotencyKey(value string) bool {
	return len(value) >= 8 && len(value) <= 200 && accountIdempotencyKeyPattern.MatchString(value)
}

type practiceCommand func(context.Context, string, string, string, []byte, *http.Cookie) (practice.CommandResult, error)

func (h *Handler) createPracticeSession(w http.ResponseWriter, r *http.Request) {
	h.practiceCommand(w, r, http.StatusCreated, true, true, "登录已过期，请重新登录", func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte, anonymousCookie *http.Cookie) (practice.CommandResult, error) {
		return h.practiceCommands.CreateSession(ctx, actorUserID, requestID, idempotencyKey, raw, anonymousCookie)
	})
}

func (h *Handler) submitPracticeAnswer(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")
	h.practiceCommand(w, r, http.StatusOK, true, true, "登录已过期，请重新登录", func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte, anonymousCookie *http.Cookie) (practice.CommandResult, error) {
		return h.practiceCommands.SubmitAnswer(ctx, sessionID, actorUserID, requestID, idempotencyKey, raw, anonymousCookie)
	})
}

// createPracticeFeedback is the signed-in-only correction command. Unlike
// sessions and answers it never downgrades to a guest actor: a correction has
// no durable anonymous identity, and the ticket requires an explicit login
// path instead of a silent anonymous write.
func (h *Handler) createPracticeFeedback(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.practiceCommands == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_commands_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		return
	}
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "请先登录后再提交纠错", RequestID: requestIDOf(w, r)})
		return
	}
	if !validPortalActorID(value.UserID) {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !practice.ValidIdempotencyKey(idempotencyKey) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_idempotency_key_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	raw, err := readGatewayPracticeCommandBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_command_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	result, err := h.practiceCommands.CreateFeedback(r.Context(), value.UserID, requestIDOf(w, r), idempotencyKey, raw, coreAnonymousCookie(r))
	if err != nil {
		h.writePracticeCommandFailure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_, _ = w.Write(result.Raw)
}

// practiceCommand turns a browser command into exactly one signed Core
// command. It intentionally does not proxy headers, cookies, actor identity,
// or mock data. An invalid Portal Session is a 401; an absent Portal Session
// is a genuine guest request when guestAllowed, otherwise also a 401.
// readBody=false skips raw-body validation for body-less commands.
func (h *Handler) practiceCommand(w http.ResponseWriter, r *http.Request, successStatus int, guestAllowed, readBody bool, unauthorizedMessage string, command practiceCommand) {
	setPrivateResponseHeaders(w)
	if h.practiceCommands == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_commands_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
		return
	}
	actorUserID, anonymousCookie, status, err := h.practiceCommandActor(r, guestAllowed)
	if err != nil {
		writeJSON(w, status, contract.ErrorEnvelope{Error: "not authenticated", Message: unauthorizedMessage, RequestID: requestIDOf(w, r)})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !practice.ValidIdempotencyKey(idempotencyKey) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_idempotency_key_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	var raw []byte
	if readBody {
		raw, err = readGatewayPracticeCommandBody(r)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_command_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
			return
		}
	}
	result, err := command(r.Context(), actorUserID, requestIDOf(w, r), idempotencyKey, raw, anonymousCookie)
	if err != nil {
		h.writePracticeCommandFailure(w, r, err)
		return
	}
	if result.AnonymousCookie != nil {
		// CommandClient accepted this only after checking every browser-visible
		// attribute. Do not append any other upstream Set-Cookie header.
		http.SetCookie(w, result.AnonymousCookie)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(successStatus)
	_, _ = w.Write(result.Raw)
}

func (h *Handler) writePracticeCommandFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, practice.ErrPracticeCommandBadRequest):
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "practice_command_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, practice.ErrPracticeCommandForbidden):
		writeJSON(w, http.StatusForbidden, contract.ErrorEnvelope{Error: "practice_session_forbidden", Message: "暂无练习权限。如有疑问，请到账户中心提交工单。", RequestID: requestIDOf(w, r)})
	case errors.Is(err, practice.ErrPracticeCommandNotFound):
		writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{Error: "practice_session_not_found", Message: "练习记录不存在，请刷新后重试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, practice.ErrPracticeCommandNoUnanswered):
		writeJSON(w, http.StatusConflict, contract.ErrorEnvelope{Error: "no_unanswered_questions", Message: "当前范围的题你都刷完啦，可以切回随机重刷或去错题复习。", RequestID: requestIDOf(w, r)})
	case errors.Is(err, practice.ErrPracticeCommandConflict):
		writeJSON(w, http.StatusConflict, contract.ErrorEnvelope{Error: "practice_command_conflict", Message: "操作内容有更新，请刷新后重试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, practice.ErrPracticeCommandInvalid):
		writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "practice_command_invalid_response", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
	default:
		// Authentication failures are a deployment/configuration fault between
		// Gateway and Core, not a browser authentication state.
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "practice_commands_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
	}
}

// validPortalActorID enforces the canonical unpadded, non-nil UUID actor
// policy shared by Portal Practice commands (ADR-0018) and self-service reads
// (ADR-0052).
func validPortalActorID(userID string) bool {
	return practice.ValidUUID(userID) && strings.TrimSpace(userID) == userID && userID != "00000000-0000-0000-0000-000000000000"
}

// practiceCommandActor resolves the actor for a browser practice command. A
// valid Portal Session cookie yields the signed-in actor; an invalid one is a
// 401. An absent cookie is a genuine guest request when guestAllowed,
// otherwise also a 401 (signed-in-only commands like favorites).
func (h *Handler) practiceCommandActor(r *http.Request, guestAllowed bool) (string, *http.Cookie, int, error) {
	if _, err := r.Cookie(h.browserCookies(r).session); err == nil {
		value, sessionErr := h.readSession(r)
		if sessionErr != nil || !validPortalActorID(value.UserID) {
			return "", nil, http.StatusUnauthorized, errors.New("invalid Portal Session")
		}
		return value.UserID, coreAnonymousCookie(r), 0, nil
	} else if !errors.Is(err, http.ErrNoCookie) {
		return "", nil, http.StatusUnauthorized, errors.New("invalid Portal Session")
	}
	if !guestAllowed {
		return "", nil, http.StatusUnauthorized, errors.New("Portal Session required")
	}
	return "", coreAnonymousCookie(r), 0, nil
}

func coreAnonymousCookie(r *http.Request) *http.Cookie {
	cookie, err := r.Cookie("quizcraft_anonymous")
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil
	}
	return &http.Cookie{Name: "quizcraft_anonymous", Value: cookie.Value}
}

func readGatewayPracticeCommandBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, errors.New("practice command body is required")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
	if err != nil || len(raw) == 0 || len(raw) > 2<<20 {
		return nil, errors.New("practice command body is invalid")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var value any
	if err := decoder.Decode(&value); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("practice command body is not one JSON value")
	}
	return raw, nil
}

// practiceSelfServiceReadActor authenticates reads of the user's own learning
// data under ADR-0052. The actor is never selected by browser headers, query
// parameters, or the anonymous Practice cookie. Core still verifies the actor
// bound to the independent read credential before accessing owner data.
func (h *Handler) practiceSelfServiceReadActor(r *http.Request) (string, error) {
	value, err := h.readSession(r)
	if err != nil {
		return "", err
	}
	if !validPortalActorID(value.UserID) {
		return "", errors.New("invalid Portal Session actor")
	}
	return value.UserID, nil
}

// personalPracticeStats returns only the signed-in user's Core-derived
// statistics. It intentionally has no mock or Portal API success fallback.
func (h *Handler) personalPracticeStats(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.quizCraft == nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice statistics are not enabled", "学习统计暂时不可用，请稍后再试")
		return
	}
	actorUserID, err := h.practiceSelfServiceReadActor(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	stats, err := h.quizCraft.PersonalStats(r.Context(), actorUserID, requestIDOf(w, r))
	if err != nil {
		switch {
		case errors.Is(err, practice.ErrStatsUnauthorized):
			writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		default:
			writeError(w, r, http.StatusServiceUnavailable, "practice statistics are temporarily unavailable", "学习统计暂时不可用，请稍后再试")
		}
		return
	}
	mastery := make([]contract.MasterySubject, 0, len(stats.Data.Mastery))
	for _, subject := range stats.Data.Mastery {
		mastery = append(mastery, contract.MasterySubject{
			BankID: subject.BankID, Label: subject.Label, Value: subject.Value,
			TotalQuestions: subject.TotalQuestions, CorrectQuestions: subject.CorrectQuestions,
		})
	}
	writeJSON(w, http.StatusOK, contract.PersonalPracticeStatsEnvelope{
		RequestID: stats.RequestID,
		Data: contract.PersonalPracticeStats{
			TotalAnswers: stats.Data.TotalAnswers, CorrectAnswers: stats.Data.CorrectAnswers,
			Accuracy: stats.Data.Accuracy, StreakDays: stats.Data.StreakDays, Mastery: mastery,
		},
	})
}

// practiceLegacyGone answers the practice read endpoints portal-api used to
// own (banks/schools/lists/leaderboard). ADR-0036 routes every Portal
// practice read to the QuizCraft Core contract instead; a stale caller gets
// an honest 404 with a migration hint, never a mock or legacy fallback.
func (h *Handler) practiceLegacyGone(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusNotFound, contract.ErrorEnvelope{
		Error:     "not found",
		Message:   "页面版本已过期，请刷新页面后重试。",
		RequestID: requestIDOf(w, r),
	})
}

// getPracticeFeedbackStatus reads one signed-in user's persisted correction
// status. It uses ADR-0052's self-service Portal Session boundary (like
// personalPracticeStats, favoritesRead, and practiceReviewQuestions) because
// learners only read their own actor-bound feedback records and do not hold
// operator RBAC permissions in Platform Core.
func (h *Handler) getPracticeFeedbackStatus(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.quizCraft == nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice feedback status is not enabled", "反馈状态暂时不可用，请稍后再试")
		return
	}
	feedbackID := chi.URLParam(r, "feedback_id")
	actorUserID, err := h.practiceSelfServiceReadActor(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	status, err := h.quizCraft.FeedbackStatus(r.Context(), actorUserID, requestIDOf(w, r), feedbackID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice feedback status is temporarily unavailable", "反馈状态暂时不可用，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// favoritesRead runs the shared actor-bound favorites read skeleton: private
// response headers, service gate, verified Portal Session actor, then the typed
// owner read. ADR-0052 uses the same self-service policy as favorite writes;
// this is not an operator RBAC read.
func (h *Handler) favoritesRead(w http.ResponseWriter, r *http.Request, read func(userID, requestID string) (any, error)) {
	setPrivateResponseHeaders(w)
	if h.quizCraft == nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice favorites are not enabled", "收藏暂时不可用，请稍后再试")
		return
	}
	actorUserID, err := h.practiceSelfServiceReadActor(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	envelope, err := read(actorUserID, requestIDOf(w, r))
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice favorites are temporarily unavailable", "收藏暂时不可用，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, envelope)
}

// favoritesOverview lists the signed-in user's per-bank favorite folders.
func (h *Handler) favoritesOverview(w http.ResponseWriter, r *http.Request) {
	h.favoritesRead(w, r, func(userID, requestID string) (any, error) {
		return h.quizCraft.FavoritesOverview(r.Context(), userID, requestID)
	})
}

// favoritesList reads one bank's favorite references for the signed-in user.
func (h *Handler) favoritesList(w http.ResponseWriter, r *http.Request) {
	bankID := chi.URLParam(r, "bank_id")
	h.favoritesRead(w, r, func(userID, requestID string) (any, error) {
		return h.quizCraft.FavoriteList(r.Context(), userID, requestID, bankID)
	})
}

// practiceReviewQuestions reads one paginated page of the signed-in user's
// wrong or favorited questions (with stems, options, answers, and analyses)
// for review and export under ADR-0052's self-service session boundary.
func (h *Handler) practiceReviewQuestions(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	if h.quizCraft == nil {
		writeError(w, r, http.StatusServiceUnavailable, "practice review questions are not enabled", "错题与收藏导出暂不可用，请稍后再试")
		return
	}
	actorUserID, err := h.practiceSelfServiceReadActor(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	query := r.URL.Query()
	source := strings.TrimSpace(query.Get("source"))
	bankID := strings.TrimSpace(query.Get("bank_id"))
	limit := 50
	if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
		parsedLimit, parseErr := strconv.Atoi(rawLimit)
		if parseErr != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_review_query", "查询参数无效，请刷新页面后重试")
			return
		}
		limit = parsedLimit
	}
	offset := 0
	if rawOffset := strings.TrimSpace(query.Get("offset")); rawOffset != "" {
		parsedOffset, parseErr := strconv.Atoi(rawOffset)
		if parseErr != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_review_query", "查询参数无效，请刷新页面后重试")
			return
		}
		offset = parsedOffset
	}
	envelope, err := h.quizCraft.ReviewQuestions(r.Context(), actorUserID, requestIDOf(w, r), source, bankID, limit, offset)
	if err != nil {
		if errors.Is(err, practice.ErrInvalidReviewQuery) {
			writeError(w, r, http.StatusBadRequest, "invalid_review_query", "查询参数无效，请刷新页面后重试")
			return
		}
		writeError(w, r, http.StatusServiceUnavailable, "practice review questions are temporarily unavailable", "错题与收藏内容暂时加载不出来，请稍后再试")
		return
	}
	writeJSON(w, http.StatusOK, envelope)
}

// favoriteQuestion and unfavoriteQuestion are signed-in-only favorites writes.
// Like corrections they never downgrade to a guest actor.
func (h *Handler) favoriteQuestion(w http.ResponseWriter, r *http.Request) {
	h.favoritesCommand(w, r, http.StatusOK, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte, anonymousCookie *http.Cookie) (practice.CommandResult, error) {
		return h.practiceCommands.FavoriteQuestion(ctx, chi.URLParam(r, "bank_id"), chi.URLParam(r, "question_id"), actorUserID, requestID, idempotencyKey, anonymousCookie)
	})
}

func (h *Handler) unfavoriteQuestion(w http.ResponseWriter, r *http.Request) {
	h.favoritesCommand(w, r, http.StatusOK, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte, anonymousCookie *http.Cookie) (practice.CommandResult, error) {
		return h.practiceCommands.UnfavoriteQuestion(ctx, chi.URLParam(r, "bank_id"), chi.URLParam(r, "question_id"), actorUserID, requestID, idempotencyKey, anonymousCookie)
	})
}

// createFavoritesSession starts practice from one bank's available favorites.
func (h *Handler) createFavoritesSession(w http.ResponseWriter, r *http.Request) {
	h.favoritesCommand(w, r, http.StatusCreated, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte, anonymousCookie *http.Cookie) (practice.CommandResult, error) {
		return h.practiceCommands.CreateFavoritesSession(ctx, chi.URLParam(r, "bank_id"), actorUserID, requestID, idempotencyKey, anonymousCookie)
	})
}

// favoritesCommand is the signed-in-only favorites write path: it shares the
// practiceCommand skeleton but never downgrades to a guest actor and carries
// no raw browser body. PUT/DELETE mutations answer 200; the POST session
// creation answers 201 like createPracticeSession.
func (h *Handler) favoritesCommand(w http.ResponseWriter, r *http.Request, successStatus int, command practiceCommand) {
	h.practiceCommand(w, r, successStatus, false, false, "请先登录后再操作收藏", command)
}

// --- Food Posts ---

// createFoodPost forwards a signed-in actor's create command. The actor and
// display-name snapshot come exclusively from the verified Portal Session; a
// missing session is a 401, never an anonymous downgrade. The browser body is
// re-signed byte-for-byte with the independent create credential.
func (h *Handler) createFoodPost(w http.ResponseWriter, r *http.Request) {
	h.saveFoodPost(w, r, false)
}

func (h *Handler) updateFoodPost(w http.ResponseWriter, r *http.Request) {
	h.saveFoodPost(w, r, true)
}

func (h *Handler) saveFoodPost(w http.ResponseWriter, r *http.Request, update bool) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	if h.foodPosts == nil {
		writeError(w, r, http.StatusServiceUnavailable, "food_posts_unavailable", foodPostCreateUnavailable)
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !foodposts.ValidIdempotencyKey(idempotencyKey) {
		writeError(w, r, http.StatusBadRequest, "food_post_idempotency_key_invalid", "请求内容不完整，请检查后重试")
		return
	}
	raw, err := readFoodPostBody(r)
	if err != nil {
		if errors.Is(err, errFoodPostBodyTooLarge) {
			writeError(w, r, http.StatusRequestEntityTooLarge, "food_post_body_too_large", "投稿内容过大，请减少或压缩图片后重试")
			return
		}
		writeError(w, r, http.StatusBadRequest, "food_post_invalid", "请求内容不完整，请检查后重试")
		return
	}
	var data json.RawMessage
	if update {
		data, err = h.foodPosts.UpdatePost(r.Context(), chi.URLParam(r, "post_id"), value.UserID, value.DisplayName, requestIDOf(w, r), idempotencyKey, raw)
	} else {
		data, err = h.foodPosts.CreatePost(r.Context(), value.UserID, value.DisplayName, requestIDOf(w, r), idempotencyKey, raw)
	}
	if err != nil {
		h.writeFoodPostsFailure(w, r, err, foodPostCreateUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (h *Handler) listFoodPosts(w http.ResponseWriter, r *http.Request) {
	h.foodPostsRead(w, r, func(ctx context.Context, requestID string) (json.RawMessage, error) {
		return h.foodPosts.ListPosts(ctx, requestID, r.URL.RawQuery)
	})
}

func (h *Handler) myFoodPosts(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	h.foodPostsRead(w, r, func(ctx context.Context, requestID string) (json.RawMessage, error) {
		return h.foodPosts.MyPosts(ctx, value.UserID, requestID)
	})
}

func (h *Handler) authorFoodPost(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeError(w, r, http.StatusUnauthorized, "not authenticated", "登录已过期，请重新登录")
		return
	}
	h.foodPostsRead(w, r, func(ctx context.Context, requestID string) (json.RawMessage, error) {
		return h.foodPosts.AuthorPost(ctx, chi.URLParam(r, "post_id"), value.UserID, requestID)
	})
}

func (h *Handler) foodPostDetail(w http.ResponseWriter, r *http.Request) {
	h.foodPostsRead(w, r, func(ctx context.Context, requestID string) (json.RawMessage, error) {
		return h.foodPosts.Post(ctx, requestID, chi.URLParam(r, "post_id"))
	})
}

// foodPostImage relays one stored photo's bytes and cache headers. Food's 404
// and error body pass through unchanged, like every other Food Post read.
func (h *Handler) foodPostImage(w http.ResponseWriter, r *http.Request) {
	if h.foodPosts == nil {
		writeError(w, r, http.StatusServiceUnavailable, "food_posts_unavailable", foodPostsReadUnavailable)
		return
	}
	image, err := h.foodPosts.PostImage(r.Context(), requestIDOf(w, r), chi.URLParam(r, "post_id"), chi.URLParam(r, "position"), r.URL.RawQuery)
	if err != nil {
		h.writeFoodPostsFailure(w, r, err, foodPostsReadUnavailable)
		return
	}
	if image.ContentType != "" {
		w.Header().Set("Content-Type", image.ContentType)
	}
	if image.ETag != "" {
		w.Header().Set("ETag", image.ETag)
	}
	if image.CacheControl != "" {
		w.Header().Set("Cache-Control", image.CacheControl)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(image.Bytes)
}

func (h *Handler) foodVenues(w http.ResponseWriter, r *http.Request) {
	h.foodPostsRead(w, r, func(ctx context.Context, requestID string) (json.RawMessage, error) {
		return h.foodPosts.Venues(ctx, requestID, r.URL.RawQuery)
	})
}

// foodPostsRead is the shared public-read skeleton: an unconfigured client is
// an honest 503 and a Food failure is never replaced by the legacy wildcard.
func (h *Handler) foodPostsRead(w http.ResponseWriter, r *http.Request, read func(ctx context.Context, requestID string) (json.RawMessage, error)) {
	if h.foodPosts == nil {
		writeError(w, r, http.StatusServiceUnavailable, "food_posts_unavailable", foodPostsReadUnavailable)
		return
	}
	data, err := read(r.Context(), requestIDOf(w, r))
	if err != nil {
		h.writeFoodPostsFailure(w, r, err, foodPostsReadUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// Reads and creates hold separate Food credentials, so each names the service
// the user was actually using when it is not configured.
const (
	foodPostsReadUnavailable  = "美食榜暂时不可用，请稍后再试"
	foodPostCreateUnavailable = "投稿服务暂时不可用，请稍后再试"
)

// writeFoodPostsFailure forwards a Food non-2xx verbatim and otherwise writes
// an honest Gateway error. It never falls back to the Portal API proxy.
func (h *Handler) writeFoodPostsFailure(w http.ResponseWriter, r *http.Request, err error, unavailable string) {
	var upstream *foodposts.UpstreamError
	switch {
	case errors.As(err, &upstream):
		contentType := upstream.ContentType
		if contentType == "" {
			contentType = "application/json"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(upstream.StatusCode)
		_, _ = w.Write(upstream.Body)
	case errors.Is(err, foodposts.ErrUnconfigured):
		writeError(w, r, http.StatusServiceUnavailable, "food_posts_unavailable", unavailable)
	case errors.Is(err, foodposts.ErrBadRequest):
		writeError(w, r, http.StatusBadRequest, "food_post_invalid", "请求内容不完整，请检查后重试")
	default:
		writeError(w, r, http.StatusBadGateway, "food_service_unavailable", "服务暂时不可用，请稍后再来")
	}
}

var errFoodPostBodyTooLarge = errors.New("food post body exceeds the gateway cap")

// createCareerSearch forwards a signed-in Lifetime actor's create command.
func (h *Handler) createCareerSearch(w http.ResponseWriter, r *http.Request) {
	h.careerWrite(w, r, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.career.CreateSearch(ctx, actorUserID, requestID, idempotencyKey, raw)
	})
}

func (h *Handler) listCareerSearches(w http.ResponseWriter, r *http.Request) {
	h.careerRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.career.ListSearches(ctx, actorUserID, requestID)
	})
}

func (h *Handler) careerSearchStatus(w http.ResponseWriter, r *http.Request) {
	searchID := chi.URLParam(r, "search_id")
	h.careerRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.career.Search(ctx, actorUserID, requestID, searchID)
	})
}

func (h *Handler) getCareerProfile(w http.ResponseWriter, r *http.Request) {
	h.careerRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.career.Profile(ctx, actorUserID, requestID)
	})
}

func (h *Handler) updateCareerProfile(w http.ResponseWriter, r *http.Request) {
	h.careerProfileWrite(w, r, func(ctx context.Context, actorUserID, requestID string, raw []byte) (json.RawMessage, error) {
		return h.career.UpdateProfile(ctx, actorUserID, requestID, raw)
	})
}

func (h *Handler) createCareerSuification(w http.ResponseWriter, r *http.Request) {
	h.careerWrite(w, r, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return h.career.CreateSuification(ctx, actorUserID, requestID, idempotencyKey, raw)
	})
}

// createCareerExtraction forwards a signed-in Lifetime actor's resume upload.
// The multipart body is passed through byte-for-byte; Career owns the file
// validation, so the Gateway only enforces the upload-sized body cap.
func (h *Handler) createCareerExtraction(w http.ResponseWriter, r *http.Request) {
	h.careerExtractionUpload(w, r, func(ctx context.Context, actorUserID, requestID string, raw []byte) (json.RawMessage, error) {
		return h.career.CreateExtraction(ctx, actorUserID, requestID, raw, r.Header.Get("Content-Type"))
	})
}

func (h *Handler) careerExtractionStatus(w http.ResponseWriter, r *http.Request) {
	extractionID := chi.URLParam(r, "extraction_id")
	h.careerRead(w, r, func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error) {
		return h.career.Extraction(ctx, actorUserID, requestID, extractionID)
	})
}

// careerRead gates a Career read on a verified Lifetime membership. An
// anonymous caller is a 401; a signed-in free user is a 403; a membership
// dependency failure fails closed (503) rather than downgrading to allow.
func (h *Handler) careerRead(w http.ResponseWriter, r *http.Request, read func(ctx context.Context, actorUserID, requestID string) (json.RawMessage, error)) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	if !h.requireLifetime(w, r, value.UserID) {
		return
	}
	if h.career == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "career_unavailable", Message: "求职雷达服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return
	}
	data, err := read(r.Context(), value.UserID, requestIDOf(w, r))
	if err != nil {
		h.writeCareerFailure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// careerWrite is careerRead plus create-command handling: it requires a
// validated Idempotency-Key and re-signs the browser body byte-for-byte.
func (h *Handler) careerWrite(w http.ResponseWriter, r *http.Request, write func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error)) {
	h.careerWriteNoKey(w, r, false, func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error) {
		return write(ctx, actorUserID, requestID, idempotencyKey, raw)
	})
}

// careerProfileWrite is like careerWrite but does not require an
// Idempotency-Key: a profile PUT is a full replace and is naturally idempotent.
func (h *Handler) careerProfileWrite(w http.ResponseWriter, r *http.Request, write func(ctx context.Context, actorUserID, requestID string, raw []byte) (json.RawMessage, error)) {
	h.careerWriteNoKey(w, r, true, func(ctx context.Context, actorUserID, requestID, _ string, raw []byte) (json.RawMessage, error) {
		return write(ctx, actorUserID, requestID, raw)
	})
}

func (h *Handler) careerWriteNoKey(w http.ResponseWriter, r *http.Request, skipIdempotencyKey bool, write func(ctx context.Context, actorUserID, requestID, idempotencyKey string, raw []byte) (json.RawMessage, error)) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	if !h.requireLifetime(w, r, value.UserID) {
		return
	}
	if h.career == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "career_unavailable", Message: "求职雷达服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return
	}
	idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !skipIdempotencyKey && !career.ValidIdempotencyKey(idempotencyKey) {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "career_idempotency_key_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 128<<10+1))
	if err != nil || len(raw) == 0 {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "career_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	if len(raw) > 128<<10 {
		writeJSON(w, http.StatusRequestEntityTooLarge, contract.ErrorEnvelope{Error: "career_body_too_large", Message: "请求内容过大，请精简后重试", RequestID: requestIDOf(w, r)})
		return
	}
	data, err := write(r.Context(), value.UserID, requestIDOf(w, r), idempotencyKey, raw)
	if err != nil {
		h.writeCareerFailure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// careerExtractionUpload gates and forwards one resume upload with the
// extraction-sized body cap, mirroring careerWriteNoKey without an
// Idempotency-Key: each upload is a distinct file, so replays are harmless.
func (h *Handler) careerExtractionUpload(w http.ResponseWriter, r *http.Request, write func(ctx context.Context, actorUserID, requestID string, raw []byte) (json.RawMessage, error)) {
	setPrivateResponseHeaders(w)
	value, err := h.readSession(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, contract.ErrorEnvelope{Error: "not authenticated", Message: "登录已过期，请重新登录", RequestID: requestIDOf(w, r)})
		return
	}
	if !h.requireLifetime(w, r, value.UserID) {
		return
	}
	if h.career == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "career_unavailable", Message: "求职雷达服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 11<<20+1))
	if err != nil || len(raw) == 0 {
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "career_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
		return
	}
	if len(raw) > 11<<20 {
		writeJSON(w, http.StatusRequestEntityTooLarge, contract.ErrorEnvelope{Error: "career_body_too_large", Message: "请求内容过大，请精简后重试", RequestID: requestIDOf(w, r)})
		return
	}
	data, err := write(r.Context(), value.UserID, requestIDOf(w, r), raw)
	if err != nil {
		h.writeCareerFailure(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// requireLifetime checks the current Account Portfolio membership for the
// actor and returns whether they may use Career benefits. It fails closed: a
// membership dependency failure is a 503, never an allow. The authoritative
// check happens server-side on every protected request, even when the Portal
// UI already shows VIP.
func (h *Handler) requireLifetime(w http.ResponseWriter, r *http.Request, actorUserID string) bool {
	if h.accountPortfolio == nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "membership_unavailable", Message: "会员服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return false
	}
	data, err := h.accountPortfolio.Membership(r.Context(), actorUserID, requestIDOf(w, r))
	if err != nil {
		if errors.Is(err, accountportfolio.ErrUnauthorized) || errors.Is(err, accountportfolio.ErrNotFound) {
			// No valid membership for this actor: not a Lifetime member.
			writeJSON(w, http.StatusForbidden, contract.ErrorEnvelope{Error: "lifetime_required", Message: "求职雷达需要终身会员，开通后即可使用", RequestID: requestIDOf(w, r)})
			return false
		}
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "membership_unavailable", Message: "会员服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return false
	}
	// The Account Portfolio client already unwraps the owner's {data,...}
	// envelope, so `data` is the membership payload {plan, lifetime}.
	var membership struct {
		Lifetime bool `json:"lifetime"`
	}
	if err := json.Unmarshal(data, &membership); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "membership_unavailable", Message: "会员服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
		return false
	}
	if !membership.Lifetime {
		writeJSON(w, http.StatusForbidden, contract.ErrorEnvelope{Error: "lifetime_required", Message: "求职雷达需要终身会员，开通后即可使用", RequestID: requestIDOf(w, r)})
		return false
	}
	return true
}

// writeCareerFailure forwards a Career non-2xx verbatim and otherwise writes
// an honest Gateway error. It never falls back to the Portal API proxy.
func (h *Handler) writeCareerFailure(w http.ResponseWriter, r *http.Request, err error) {
	var upstream *career.UpstreamError
	switch {
	case errors.As(err, &upstream):
		contentType := upstream.ContentType
		if contentType == "" {
			contentType = "application/json"
		}
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(upstream.StatusCode)
		_, _ = w.Write(upstream.Body)
	case errors.Is(err, career.ErrUnconfigured):
		writeJSON(w, http.StatusServiceUnavailable, contract.ErrorEnvelope{Error: "career_unavailable", Message: "求职雷达服务暂时不可用，请稍后再试", RequestID: requestIDOf(w, r)})
	case errors.Is(err, career.ErrBadRequest):
		writeJSON(w, http.StatusBadRequest, contract.ErrorEnvelope{Error: "career_invalid", Message: "请求内容不完整，请检查后重试", RequestID: requestIDOf(w, r)})
	default:
		writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "career_service_unavailable", Message: "服务暂时不可用，请稍后再来", RequestID: requestIDOf(w, r)})
	}
}

// readFoodPostBody reads the raw create body byte-for-byte, capping it at
// 20MiB (six 2MiB photos plus base64 overhead). It deliberately does not
// parse the JSON: Food owns the shape validation.
func readFoodPostBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, errors.New("food post body is required")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 20<<20+1))
	if err != nil || len(raw) == 0 {
		return nil, errors.New("food post body is invalid")
	}
	if len(raw) > 20<<20 {
		return nil, errFoodPostBodyTooLarge
	}
	return raw, nil
}

// --- Proxy to portal-api ---

func (h *Handler) proxyToPortalAPI(w http.ResponseWriter, r *http.Request) {
	targetURL := h.portalAPIURL + r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		targetURL += "?" + r.URL.RawQuery
	}

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, targetURL, nil)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "proxy_error", Message: "服务暂时不可用，请稍后再来"})
		return
	}
	req.Header.Set("X-Request-Id", w.Header().Get("X-Request-Id"))
	// Forward conditional reads for cached images.
	if match := r.Header.Get("If-None-Match"); match != "" {
		req.Header.Set("If-None-Match", match)
	}

	resp, err := h.portalAPI.Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, contract.ErrorEnvelope{Error: "portal_api_unavailable", Message: "服务暂时不可用，请稍后再来"})
		return
	}
	defer resp.Body.Close()

	contentType := resp.Header.Get("Content-Type")
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	} else if resp.StatusCode != http.StatusNotModified {
		w.Header().Set("Content-Type", "application/json")
	}
	for _, header := range []string{"Cache-Control", "ETag", "Content-Disposition", "X-Content-Type-Options", "Content-Security-Policy"} {
		if value := resp.Header.Get(header); value != "" {
			w.Header().Set(header, value)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}

// --- Helpers ---

func (h *Handler) readSession(r *http.Request) (session.Value, error) {
	cookie, err := r.Cookie(h.browserCookies(r).session)
	if err != nil {
		return session.Value{}, err
	}
	v, err := h.sessionCodec.Decode(cookie.Value)
	if err != nil {
		return session.Value{}, err
	}
	if time.Now().After(v.ExpiresAt) {
		return session.Value{}, fmt.Errorf("session expired")
	}
	return v, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func setPrivateResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeJSON(w, status, contract.ErrorEnvelope{
		Error:     code,
		Message:   message,
		RequestID: requestIDOf(w, r),
	})
}

func requestIDOf(w http.ResponseWriter, r *http.Request) string {
	if id := strings.TrimSpace(w.Header().Get("X-Request-Id")); id != "" {
		return id
	}
	if id := strings.TrimSpace(r.Header.Get("X-Request-Id")); id != "" {
		return id
	}
	return ""
}

// s256Challenge is BASE64URL(SHA256(ASCII(code_verifier))) per RFC 7636 / Platform Core.
func s256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return fmt.Sprintf("%x", h[:])
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

type browserCookieProfile struct {
	oauth   string
	session string
	secure  bool
}

func (h *Handler) browserCookies(r *http.Request) browserCookieProfile {
	if h.externallyHTTPS(r) {
		return browserCookieProfile{
			oauth: "__Host-henukit_portal_oauth", session: "__Host-henukit_portal_session", secure: true,
		}
	}
	return browserCookieProfile{
		oauth: h.localOAuthCookie, session: h.localSessionCookie,
	}
}

func (h *Handler) externallyHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	peer := net.ParseIP(remoteIP(r.RemoteAddr))
	return peer != nil && h.isTrustedProxy(peer) &&
		strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (h *Handler) isTrustedProxy(address net.IP) bool {
	for _, network := range h.trustedProxies {
		if network.Contains(address) {
			return true
		}
	}
	return false
}

func remoteIP(remoteAddress string) string {
	host, _, err := net.SplitHostPort(remoteAddress)
	if err == nil && host != "" {
		return host
	}
	return remoteAddress
}
