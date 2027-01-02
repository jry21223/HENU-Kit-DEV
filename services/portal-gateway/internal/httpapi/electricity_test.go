package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPElectricityRequiresSessionAndSameOrigin(t *testing.T) {
	h := testMCPHandler(t, "")
	for _, tc := range []struct{ method, suffix string }{
		{http.MethodGet, "/electricity"},
		{http.MethodGet, "/electricity/catalog?level=campus"},
		{http.MethodPost, "/electricity/bind"},
		{http.MethodPost, "/electricity/unbind"},
	} {
		if w := serveMCP(t, h, mcpRequest(t, h, tc.method, tc.suffix, `{}`, ""), http.StatusUnauthorized); !strings.Contains(w.Body.String(), `"LOGIN_REQUIRED"`) {
			t.Errorf("%s %s: expected LOGIN_REQUIRED, got %s", tc.method, tc.suffix, w.Body.String())
		}
	}
	for _, suffix := range []string{"/electricity/bind", "/electricity/unbind"} {
		for _, invalid := range []struct{ header, value string }{
			{"Origin", ""},
			{"Origin", "https://evil.test"},
			{"Sec-Fetch-Site", "cross-site"},
			{"Content-Type", "text/plain"},
		} {
			r := mcpRequest(t, h, http.MethodPost, suffix, `{}`, mcpTestActor)
			r.Header.Set(invalid.header, invalid.value)
			if w := serveMCP(t, h, r, http.StatusForbidden); !strings.Contains(w.Body.String(), `"ORIGIN_REJECTED"`) {
				t.Errorf("%s with %s=%q: expected ORIGIN_REJECTED", suffix, invalid.header, invalid.value)
			}
		}
	}
}

func TestMCPElectricityUnconfiguredAndPrePR1Fallback(t *testing.T) {
	// Unconfigured handler
	hUnconfigured := testMCPHandler(t, "")
	w := serveMCP(t, hUnconfigured, mcpRequest(t, hUnconfigured, http.MethodGet, "/electricity", "", mcpTestActor), http.StatusOK)
	if w.Body.String() != `{"provider_configured":false,"account_bound":false,"bound":false}`+"\n" {
		t.Fatalf("unexpected unconfigured electricity GET body: %s", w.Body.String())
	}
	w = serveMCP(t, hUnconfigured, mcpRequest(t, hUnconfigured, http.MethodGet, "/electricity/catalog?level=campus", "", mcpTestActor), http.StatusServiceUnavailable)
	if !strings.Contains(w.Body.String(), `"ELECTRICITY_NOT_CONFIGURED"`) {
		t.Fatalf("expected ELECTRICITY_NOT_CONFIGURED, got %s", w.Body.String())
	}
	w = serveMCP(t, hUnconfigured, mcpRequest(t, hUnconfigured, http.MethodPost, "/electricity/bind", `{"area_id":"1","build_id":"2","level_id":"3","room":"638"}`, mcpTestActor), http.StatusServiceUnavailable)
	if !strings.Contains(w.Body.String(), `"ELECTRICITY_NOT_CONFIGURED"`) {
		t.Fatalf("expected ELECTRICITY_NOT_CONFIGURED, got %s", w.Body.String())
	}

	// Upstream returns 404 (PR 1 not yet deployed)
	owner := httptest.NewServer(http.NotFoundHandler())
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)
	w = serveMCP(t, h, mcpRequest(t, h, http.MethodGet, "/electricity", "", mcpTestActor), http.StatusOK)
	if w.Body.String() != `{"provider_configured":false,"account_bound":false,"bound":false}`+"\n" {
		t.Fatalf("expected smooth 404 fallback, got %s", w.Body.String())
	}
	for _, tc := range []struct{ method, suffix, body string }{
		{http.MethodGet, "/electricity/catalog?level=campus", ""},
		{http.MethodPost, "/electricity/bind", `{"area_id":"1","build_id":"2","level_id":"3","room":"638"}`},
		{http.MethodPost, "/electricity/unbind", `{}`},
	} {
		w = serveMCP(t, h, mcpRequest(t, h, tc.method, tc.suffix, tc.body, mcpTestActor), http.StatusServiceUnavailable)
		if !strings.Contains(w.Body.String(), `"ELECTRICITY_NOT_CONFIGURED"`) {
			t.Errorf("%s %s 404: expected ELECTRICITY_NOT_CONFIGURED, got %s", tc.method, tc.suffix, w.Body.String())
		}
	}
}

func TestMCPElectricityHappyPathAndSanitization(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("X-Kit-Signature") == "" || r.Header.Get("Cookie") != "" {
			t.Error("missing HMAC signature or leaked browser Cookie")
		}
		if r.URL.Path != "/internal/portal/public-info" && r.Header.Get("X-Kit-User-Id") != mcpTestActor {
			t.Errorf("wrong actor for %s: %q", r.URL.Path, r.Header.Get("X-Kit-User-Id"))
		}
		switch r.URL.Path {
		case "/internal/portal/public-info":
			_, _ = io.WriteString(w, `{"public_mcp_url":"https://portal.test/mcp/public","personal_mcp_url":"https://portal.test/mcp/personal","public_tools":[],"personal_read_tools":[],"personal_write_tools":[]}`)
		case "/internal/portal/me":
			_, _ = io.WriteString(w, `{"user":{"user_id":"`+mcpTestActor+`","display_name":"河大同学"},"campus_account":{"bound":true,"degraded":false,"warning":""},"electricity":{"provider_configured":true,"account_bound":true,"bound":true,"campus":"金明","building":"东苑26号公寓","floor":"6层","room":"638","dorm_label":"金明 · 东苑26号公寓 638","meters":[{"meter":"aircon","label":"空调表","roomverify":"secret-rv-1"},{"meter":"lighting","label":"照明表","roomverify":"secret-rv-2"},{"meter":"bogus","label":"坏表"}],"cookie":"secret-cookie","bound_at":"2027-01-02T03:00:00Z"},"tokens":[],"recent_calls":[]}`)
		case "/internal/portal/electricity":
			_, _ = io.WriteString(w, `{"provider_configured":true,"account_bound":true,"bound":true,"campus":"金明","building":"东苑26号公寓","floor":"6层","room":"638","dorm_label":"金明 · 东苑26号公寓 638","meters":[{"meter":"aircon","label":"空调表","roomverify":"secret-rv-1"}],"cookie":"secret-cookie","referer":"https://h5cloud.17wanxiao.com:18443/secret"}`)
		case "/internal/portal/electricity/catalog":
			if r.URL.RawQuery != "area_id=1&build_id=26&level=room&level_id=6" {
				t.Errorf("unexpected catalog query: %q", r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, `{"level":"room","items":[{"id":"rv_638","name":"638房间","factorycode":"fc-secret"},{"id":"bad id!","name":"bad"}],"schoolcode":"sc-secret","payProId":"pp-secret","cached_at":"2027-01-02T03:00:00Z"}`)
		case "/internal/portal/electricity/bind":
			if string(raw) != `{"area_id":"1","build_id":"26","level_id":"6","room":"638"}` {
				t.Errorf("unexpected bind body: %s", raw)
			}
			_, _ = io.WriteString(w, `{"electricity":{"provider_configured":true,"account_bound":true,"bound":true,"campus":"金明","building":"东苑26号公寓","floor":"6层","room":"638","dorm_label":"金明 · 东苑26号公寓 638","meters":[{"meter":"aircon","label":"空调表","roomverify":"secret-rv-1"},{"meter":"lighting","label":"照明表","roomverify":"secret-rv-2"}],"cookie":"secret-cookie"},"message":"upstream raw message"}`)
		case "/internal/portal/electricity/unbind":
			if string(raw) != `{}` {
				t.Errorf("unexpected unbind body: %s", raw)
			}
			_, _ = io.WriteString(w, `{"electricity":{"provider_configured":true,"account_bound":true,"bound":false,"campus":"should-drop","cookie":"secret-cookie"}}`)
		default:
			t.Errorf("unexpected upstream path: %s", r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)

	checks := []struct {
		method, suffix, body, want string
	}{
		{http.MethodGet, "", "", `"dorm_label":"金明 · 东苑26号公寓 638"`},
		{http.MethodGet, "/electricity", "", `"provider_configured":true`},
		{http.MethodGet, "/electricity/catalog?level=room&area_id=1&build_id=26&level_id=6", "", `"name":"638房间"`},
		{http.MethodPost, "/electricity/bind", `{"area_id":"1","build_id":"26","level_id":"6","room":"638"}`, `"message":"宿舍电表已绑定。"`},
		{http.MethodPost, "/electricity/unbind", ``, `"bound":false`},
	}
	for _, tc := range checks {
		w := serveMCP(t, h, mcpRequest(t, h, tc.method, tc.suffix, tc.body, mcpTestActor), http.StatusOK)
		out := w.Body.String()
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s %s missing %q in %s", tc.method, tc.suffix, tc.want, out)
		}
		for _, leak := range []string{"secret-rv", "secret-cookie", "fc-secret", "sc-secret", "pp-secret", "h5cloud.17wanxiao.com", "upstream raw message", "bogus", "should-drop", "bad id!"} {
			if strings.Contains(out, leak) {
				t.Errorf("%s %s leaked %q in %s", tc.method, tc.suffix, leak, out)
			}
		}
	}
}

func TestMCPElectricityRejectsForbiddenFieldsAndInvalidQueries(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid request reached upstream: %s %s", r.Method, r.URL.RequestURI())
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer owner.Close()
	h := testMCPHandler(t, owner.URL)

	for _, query := range []string{
		"",
		"?level=unknown",
		"?level=campus&area_id=1",
		"?level=building",
		"?level=building&area_id=1&build_id=2",
		"?level=floor&area_id=1",
		"?level=floor&area_id=1&build_id=2&level_id=3",
		"?level=room&area_id=1&build_id=2",
		"?level=room&area_id=1&build_id=2&level_id=3&extra=1",
		"?level=building&area_id=../evil",
		"?level=campus&level=campus",
	} {
		w := serveMCP(t, h, mcpRequest(t, h, http.MethodGet, "/electricity/catalog"+query, "", mcpTestActor), http.StatusBadRequest)
		if !strings.Contains(w.Body.String(), `"INVALID_REQUEST"`) {
			t.Errorf("catalog %q: expected INVALID_REQUEST, got %s", query, w.Body.String())
		}
	}

	for _, body := range []string{
		`{}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":""}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638","roomverify":"evil"}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638","cookie":"evil"}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638","referer":"https://evil.test"}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638","url":"https://evil.test"}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638","schoolcode":"100"}`,
		`{"area_id":"1","build_id":"2","level_id":"3","room":"638"} {}`,
		`{"area_id":"bad/id","build_id":"2","level_id":"3","room":"638"}`,
	} {
		w := serveMCP(t, h, mcpRequest(t, h, http.MethodPost, "/electricity/bind", body, mcpTestActor), http.StatusBadRequest)
		if !strings.Contains(w.Body.String(), `"INVALID_REQUEST"`) {
			t.Errorf("bind %s: expected INVALID_REQUEST, got %s", body, w.Body.String())
		}
	}

	w := serveMCP(t, h, mcpRequest(t, h, http.MethodPost, "/electricity/unbind", `{"user_id":"forged"}`, mcpTestActor), http.StatusBadRequest)
	if !strings.Contains(w.Body.String(), `"INVALID_REQUEST"`) {
		t.Errorf("unbind with extra field: expected INVALID_REQUEST, got %s", w.Body.String())
	}
}

func TestMCPElectricityClosedSetErrorMapping(t *testing.T) {
	cases := []struct {
		upstreamStatus int
		upstreamBody   string
		wantStatus     int
		wantCode       string
		wantHint       string
	}{
		{409, `{"error":{"code":"ACCOUNT_UNBOUND","message":"raw secret"}}`, 409, "ACCOUNT_UNBOUND", "校园账号绑定"},
		{409, `{"error":{"code":"ELECTRICITY_ROOM_AMBIGUOUS","message":"raw secret"},"candidates":[{"campus":"金明","building":"东苑26号公寓","floor":"6层","room":"638"},{"campus":"","building":"x","room":"y"}]}`, 409, "ELECTRICITY_ROOM_AMBIGUOUS", "多个楼层"},
		{404, `{"error":{"code":"ELECTRICITY_ROOM_NOT_FOUND","message":"raw secret"}}`, 404, "ELECTRICITY_ROOM_NOT_FOUND", "未找到"},
		{422, `{"error":{"code":"ELECTRICITY_METER_TYPE_UNKNOWN","message":"raw secret"}}`, 422, "ELECTRICITY_METER_TYPE_UNKNOWN", "本次绑定未完成"},
		{422, `{"error":{"code":"ELECTRICITY_VERIFY_FAILED","message":"raw secret"}}`, 422, "ELECTRICITY_VERIFY_FAILED", "暂未能确认"},
		{429, `{"error":{"code":"ELECTRICITY_BUSY","message":"raw secret"}}`, 429, "ELECTRICITY_BUSY", "正忙"},
		{503, `{"error":{"code":"ELECTRICITY_BUSY","message":"raw secret"}}`, 503, "ELECTRICITY_BUSY", "正忙"},
		{429, `{"error":"UNKNOWN_RATE"}`, 429, "RATE_LIMITED", "频繁"},
		{503, `{"error":{"code":"ELECTRICITY_SESSION_EXPIRED","message":"raw cookie secret"}}`, 503, "ELECTRICITY_SESSION_EXPIRED", "无需重新绑定校园账号"},
		{503, `{"error":{"code":"ELECTRICITY_ACCESS_DENIED","message":"raw useFlag"}}`, 503, "ELECTRICITY_ACCESS_DENIED", "额度"},
		{503, `{"error":{"code":"ELECTRICITY_NOT_CONFIGURED","message":"raw"}}`, 503, "ELECTRICITY_NOT_CONFIGURED", "暂未开通"},
		{401, `{"error":"UNAUTHORIZED","message":"bad hmac"}`, 503, "GATEWAY_UPSTREAM_UNAVAILABLE", "暂时不可用"},
		{403, `{"error":"ORIGIN_DENIED","message":"bad origin"}`, 503, "GATEWAY_UPSTREAM_UNAVAILABLE", "暂时不可用"},
		{500, `{"error":"SOMETHING_INTERNAL","message":"stacktrace secret"}`, 503, "GATEWAY_UPSTREAM_UNAVAILABLE", "暂时不可用"},
	}
	for _, tc := range cases {
		owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.upstreamStatus)
			_, _ = io.WriteString(w, tc.upstreamBody)
		}))
		h := testMCPHandler(t, owner.URL)
		w := serveMCP(t, h, mcpRequest(t, h, http.MethodPost, "/electricity/bind", `{"area_id":"1","build_id":"2","level_id":"3","room":"638"}`, mcpTestActor), tc.wantStatus)
		owner.Close()
		out := w.Body.String()
		if !strings.Contains(out, `"`+tc.wantCode+`"`) || !strings.Contains(out, tc.wantHint) {
			t.Errorf("%d %s -> got %s, want %d %s %q", tc.upstreamStatus, tc.upstreamBody, out, tc.wantStatus, tc.wantCode, tc.wantHint)
		}
		for _, secret := range []string{"raw secret", "raw cookie", "bad hmac", "bad origin", "stacktrace", "useFlag"} {
			if strings.Contains(out, secret) {
				t.Errorf("error response leaked %q: %s", secret, out)
			}
		}
		if tc.wantCode == "ELECTRICITY_ROOM_AMBIGUOUS" {
			var parsed electricityErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &parsed); err != nil || len(parsed.Candidates) != 1 || parsed.Candidates[0].Floor != "6层" {
				t.Errorf("unexpected ambiguous candidates: %+v err=%v", parsed.Candidates, err)
			}
		}
	}
}
