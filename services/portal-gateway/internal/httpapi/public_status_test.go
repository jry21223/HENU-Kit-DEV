package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"henukit.dev/portal-gateway/internal/config"
)

func getStatus(router http.Handler) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/v1/status", nil)
	r.Header.Set("Authorization", "Bearer secret")
	r.Header.Set("Cookie", "private=secret")
	r.Header.Set("X-Request-Id", "req_secret")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

func TestPublicStatus(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/readyz" || r.Header.Get("Authorization")+r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected probe %s", r.URL.Path)
		}
		w.Write([]byte("secret 10.0.0.1:1234"))
	}))
	defer s.Close()
	h, _ := newTestHandler(t, s.URL)
	w := getStatus(h.Router())
	var body struct {
		Overall string    `json:"overall_status"`
		Checked time.Time `json:"checked_at"`
		ID      string    `json:"request_id"`
		Modules []struct{ ID, Status string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil ||
		body.Overall != "operational" || body.Checked.IsZero() || body.ID == "" || body.ID != w.Header().Get("X-Request-Id") ||
		len(body.Modules) != 2 || body.Modules[1].ID != "identity" || body.Modules[1].Status != "operational" ||
		w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "*" ||
		strings.Contains(w.Body.String(), "secret") ||
		strings.Contains(w.Body.String(), "10.0.") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestPublicStatusModules(t *testing.T) {
	for _, tc := range []struct{ bad, overall string }{{"", "operational"}, {"/healthz", "degraded"}, {"/api/v1/readyz", "outage"}, {"/quiz/readyz", "degraded"}} {
		t.Run(tc.overall+tc.bad, func(t *testing.T) {
			var hits atomic.Int32
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if r.URL.Path == tc.bad {
					http.Error(w, "http://private:1234 secret", 503)
				}
			}))
			defer s.Close()
			h, _ := newTestHandler(t, s.URL)
			h.status = newStatusMonitor(config.Config{PlatformCoreURL: s.URL, PortalAPIURL: s.URL, NoticeURL: s.URL, PracticeURL: s.URL + "/quiz", LibraryDownloadURL: s.URL, FoodPostsURL: s.URL, CareerURL: s.URL, AccountPortfolioURL: s.URL})
			w := getStatus(h.Router())
			var body statusSnapshot
			raw := w.Body.String()
			if json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Overall != tc.overall ||
				len(body.Modules) != 9 || hits.Load() != 4 ||
				strings.Contains(raw, "secret") ||
				strings.Contains(raw, ":1234") ||
				strings.Contains(raw, "http://") ||
				strings.Contains(raw, "127.0.") {
				t.Fatal(raw, hits.Load())
			}
			if tc.bad != "" && !strings.Contains(raw, "UPSTREAM_UNAVAILABLE") {
				t.Fatal(raw)
			}
			t.Log(raw)
		})
	}
}

func TestPublicStatusSharedRefresh(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/healthz" {
			<-r.Context().Done()
		}
	}))
	defer s.Close()
	h, _ := newTestHandler(t, s.URL)
	h.status = newStatusMonitor(config.Config{PlatformCoreURL: s.URL, FoodPostsURL: s.URL})
	h.status.client.Timeout = 150 * time.Millisecond
	now := time.Now()
	h.status.now = func() time.Time { return now }
	router := h.Router()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			w := getStatus(router)
			if !strings.Contains(w.Body.String(), `"overall_status":"degraded"`) || !strings.Contains(w.Body.String(), "UPSTREAM_TIMEOUT") {
				t.Error(w.Body.String())
			}
		})
	}
	wg.Wait()
	first := getStatus(router)
	second := getStatus(router)
	if hits.Load() != 2 || first.Header().Get("X-Request-Id") == second.Header().Get("X-Request-Id") {
		t.Fatal(hits.Load())
	}
	now = now.Add(5 * time.Second)
	getStatus(router)
	if hits.Load() != 4 {
		t.Fatal(hits.Load())
	}
}

func TestPublicStatusParallelAndReadOnly(t *testing.T) {
	arrived := make(chan string, 2)
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- r.URL.Path:
		default:
		}
		<-release
		switch r.URL.Path {
		case "/api/v1/readyz":
			w.WriteHeader(429)
		case "/healthz":
			http.Redirect(w, r, "/private", 302)
		default:
			t.Error("followed redirect")
		}
	}))
	defer s.Close()
	h, _ := newTestHandler(t, s.URL)
	h.status = newStatusMonitor(config.Config{PlatformCoreURL: s.URL, AccountPortfolioURL: s.URL})
	router := h.Router()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/status", nil))
	if w.Code != 405 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal(w.Code)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- getStatus(router) }()
	for range 2 {
		select {
		case <-arrived:
		case <-time.After(time.Second):
			close(release)
			t.Fatal("probes did not overlap")
		}
	}
	close(release)
	raw := (<-done).Body.String()
	var body statusSnapshot
	if json.Unmarshal([]byte(raw), &body) != nil || body.Overall != "degraded" || len(body.Modules) != 3 ||
		body.Modules[1].Status != "degraded" || body.Modules[1].Reason != "DEPENDENCY_DEGRADED" ||
		body.Modules[2].Reason != "UPSTREAM_UNAVAILABLE" {
		t.Fatal(raw)
	}
}
