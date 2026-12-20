package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"henukit.dev/portal-gateway/internal/config"
)

const statusTTL = 5 * time.Second

type moduleStatus struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason_code"`
}

type statusSnapshot struct {
	Overall string         `json:"overall_status"`
	Checked time.Time      `json:"checked_at"`
	Modules []moduleStatus `json:"modules"`
}

type statusProbe struct{ id, name, url string }
type statusMonitor struct {
	mu      sync.Mutex
	cached  statusSnapshot
	expires time.Time
	now     func() time.Time
	probes  []statusProbe
	client  http.Client
}

func newStatusMonitor(cfg config.Config) *statusMonitor {
	m := &statusMonitor{
		now: time.Now,
		client: http.Client{
			Timeout:       1500 * time.Millisecond,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	add := func(id, name, base, path string) {
		base = strings.TrimRight(strings.TrimSpace(base), "/")
		if base != "" {
			m.probes = append(m.probes, statusProbe{id, name, base + path})
		}
	}
	add("identity", "登录认证", cfg.PlatformCoreURL, "/api/v1/readyz")
	add("portal", "门户数据", cfg.PortalAPIURL, "/api/v1/healthz")
	add("account", "个人账户", cfg.AccountPortfolioURL, "/healthz")
	add("library", "资料库", cfg.LibraryDownloadURL, "/healthz")
	practice := cfg.PracticeURL
	if cfg.QuizCraftV2ReadsEnabled {
		practice = cfg.QuizCraftCoreURL
	}
	add("practice", "刷题", practice, "/readyz")
	add("food", "美食", cfg.FoodPostsURL, "/healthz")
	add("career", "就业", cfg.CareerURL, "/healthz")
	noticePath := "/healthz"
	if strings.TrimRight(cfg.NoticeURL, "/") == strings.TrimRight(cfg.PortalAPIURL, "/") {
		noticePath = "/api/v1/healthz"
	}
	add("notice", "通知", cfg.NoticeURL, noticePath)
	return m
}

func (m *statusMonitor) check(url string) string {
	resp, err := m.client.Get(url)
	if errors.Is(err, context.DeadlineExceeded) {
		return "UPSTREAM_TIMEOUT"
	}
	if err != nil {
		return "UPSTREAM_UNAVAILABLE"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return "DEPENDENCY_DEGRADED"
	}
	if resp.StatusCode != http.StatusOK {
		return "UPSTREAM_UNAVAILABLE"
	}
	return "OK"
}

func (m *statusMonitor) snapshot() statusSnapshot {
	// One bounded refresh per gateway instance, independent of caller cancellation.
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.now().Before(m.expires) {
		return m.cached
	}
	result := statusSnapshot{Overall: "operational", Modules: []moduleStatus{{"gateway", "门户网关", "operational", "OK"}}}
	// Aliases share a single check. Publish results in configuration order.
	reasons := make(map[string]*string)
	var wg sync.WaitGroup
	for _, p := range m.probes {
		if reasons[p.url] != nil {
			continue
		}
		var reason string
		reasons[p.url] = &reason
		wg.Go(func() { reason = m.check(p.url) })
	}
	wg.Wait()
	for _, p := range m.probes {
		reason := *reasons[p.url]
		status := "operational"
		if reason != "OK" {
			status = "outage"
			if reason == "DEPENDENCY_DEGRADED" {
				status = "degraded"
			}
			if p.id == "identity" && status == "outage" {
				result.Overall = "outage"
			} else if result.Overall == "operational" {
				result.Overall = "degraded"
			}
		}
		result.Modules = append(result.Modules, moduleStatus{p.id, p.name, status, reason})
	}
	now := m.now()
	result.Checked = now.UTC()
	m.cached = result
	m.expires = now.Add(statusTTL)
	return result
}

func (h *Handler) publicStatus(w http.ResponseWriter, r *http.Request) {
	setPrivateResponseHeaders(w)
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "X-Request-Id")
	// Public snapshots must never reflect arbitrary client-supplied IDs.
	id := "req_" + strings.ReplaceAll(uuid(), "-", "")
	w.Header().Set("X-Request-Id", id)
	writeJSON(w, http.StatusOK, struct {
		statusSnapshot
		TTL       int              `json:"cache_ttl_seconds"`
		RequestID string           `json:"request_id"`
		Guide     map[string][]int `json:"http_status_guide"`
	}{h.status.snapshot(), int(statusTTL / time.Second), id, map[string][]int{
		"server_error":  {500, 502, 503, 504, 520, 521, 522, 523, 524, 525},
		"auth_required": {401},
		"forbidden":     {403},
		"client_error":  {400, 404, 409, 422},
		"rate_limited":  {429},
	}})
}
