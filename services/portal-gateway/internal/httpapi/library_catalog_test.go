package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLibraryCatalogUsesExactOwnerSnapshotAndMapsBrowserSafeFields(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/public-materials" || r.URL.RawQuery != "" {
			t.Fatalf("owner request = %s %s", r.Method, r.URL.RequestURI())
		}
		if r.Header.Get("X-Service-Id") != "portal-gateway-library-download" || r.Header.Get("X-Signature") == "" {
			t.Fatal("owner catalog request is missing service authentication")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"release_id": "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
				"materials": []map[string]any{{
					"id": "11111111-1111-4111-8111-111111111111", "type": "textbook", "subject": "高等数学",
					"title": "高等数学电子版教材", "role": "电子版教材", "file_name": "高等数学电子版教材.pdf",
					"file_size": 4096, "downloads": 12, "download_available": true,
				}},
				"material_count": 1, "download_starts": 99,
				"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
			},
			"request_id": "req_library_owner",
		})
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("catalog status = %d: %s", response.Code, response.Body.String())
	}
	var body struct {
		Materials []struct {
			ID, Type, Subject, Title, Author string
			Price, Downloads                 int64
			DownloadAvailable                bool  `json:"downloadAvailable"`
			FileSize                         int64 `json:"fileSize"`
		} `json:"materials"`
		Statistics struct {
			MaterialCount, DownloadStarts int64
			ReleaseID                     string `json:"releaseId"`
		} `json:"statistics"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Materials) != 1 || body.Materials[0].ID != "11111111-1111-4111-8111-111111111111" || body.Materials[0].Type != "textbook" || body.Materials[0].Author != "资料库收录" || body.Materials[0].Downloads != 12 || !body.Materials[0].DownloadAvailable || body.Materials[0].FileSize != 4096 {
		t.Fatalf("browser materials = %#v", body.Materials)
	}
	if body.Statistics.MaterialCount != 1 || body.Statistics.DownloadStarts != 99 || body.Statistics.ReleaseID == "" || !strings.HasPrefix(body.RequestID, "req_") || body.RequestID != response.Header().Get("X-Request-Id") {
		t.Fatalf("browser statistics = %#v request_id=%q", body.Statistics, body.RequestID)
	}
	if text := response.Body.String(); strings.Contains(text, "object_key") || strings.Contains(text, "version_id") || strings.Contains(text, "oss-cn") || strings.Contains(text, "location") {
		t.Fatalf("browser response leaked storage authority: %s", text)
	}
}

func TestLibraryCatalogPreservesExplicitEmptyOwnerSuccess(t *testing.T) {
	for _, tc := range []struct {
		name          string
		releaseID     any
		countingSince any
	}{
		{name: "no active release", releaseID: nil, countingSince: nil},
		{name: "active empty release", releaseID: "0123456789abcdef0123456789abcdef01234567-0123456789abcdef", countingSince: "2026-08-11T00:00:00Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"release_id": tc.releaseID, "materials": []any{}, "material_count": 0,
						"download_starts": 7, "counting_since": tc.countingSince, "as_of": "2026-08-11T01:00:00Z",
					},
					"request_id": "req_empty_owner",
				})
			}))
			defer owner.Close()

			handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
			response := httptest.NewRecorder()
			handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
			if response.Code != http.StatusOK {
				t.Fatalf("empty catalog status=%d body=%s", response.Code, response.Body.String())
			}
			var body struct {
				Materials  []any `json:"materials"`
				Statistics struct {
					ReleaseID      *string `json:"releaseId"`
					MaterialCount  int64   `json:"materialCount"`
					DownloadStarts int64   `json:"downloadStarts"`
					CountingSince  *string `json:"countingSince"`
				} `json:"statistics"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Materials) != 0 || body.Statistics.MaterialCount != 0 || body.Statistics.DownloadStarts != 7 {
				t.Fatalf("empty browser catalog = %#v", body)
			}
			if tc.releaseID == nil && (body.Statistics.ReleaseID != nil || body.Statistics.CountingSince != nil) {
				t.Fatalf("no-release facts = %#v", body.Statistics)
			}
			if tc.releaseID != nil && (body.Statistics.ReleaseID == nil || body.Statistics.CountingSince == nil) {
				t.Fatalf("active-empty facts = %#v", body.Statistics)
			}
		})
	}
}

func TestLibraryCatalogEnforcesOwnerCatalogBound(t *testing.T) {
	for _, tc := range []struct {
		count      int
		wantStatus int
	}{{count: 509, wantStatus: http.StatusOK}, {count: 1000, wantStatus: http.StatusOK}, {count: 1001, wantStatus: http.StatusServiceUnavailable}} {
		t.Run(fmt.Sprintf("count_%d", tc.count), func(t *testing.T) {
			materials := make([]map[string]any, 0, tc.count)
			subject, title, role, fileName := "数学", "资料", "讲义", "material.pdf"
			var attribution map[string][]string
			if tc.count == 1000 {
				subject = strings.Repeat("&", 120)
				title = strings.Repeat("&", 200)
				role = "笔记总结"
				fileName = strings.Repeat("&", 251) + ".pdf"
				attribution = map[string][]string{"authors": {"资料组 & 同学"}}
			}
			for index := range tc.count {
				materials = append(materials, map[string]any{
					"id": fmt.Sprintf("11111111-1111-4111-8111-%012x", index), "type": "note", "subject": subject,
					"title": title, "role": role, "file_name": fileName,
					"file_size": 1, "downloads": 0, "download_available": true,
				})
				if attribution != nil {
					materials[index]["attribution"] = attribution
				}
			}
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"release_id": "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
						"materials":  materials, "material_count": tc.count, "download_starts": 0,
						"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
					},
					"request_id": "req_bounded_owner",
				})
			}))
			defer owner.Close()

			handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
			response := httptest.NewRecorder()
			handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
			if response.Code != tc.wantStatus {
				t.Fatalf("count=%d status=%d want=%d", tc.count, response.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK {
				var body struct {
					Materials  []struct{ ID string }
					Statistics struct{ MaterialCount int }
				}
				wantLastID := fmt.Sprintf("11111111-1111-4111-8111-%012x", tc.count-1)
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Statistics.MaterialCount != tc.count || len(body.Materials) != tc.count || body.Materials[tc.count-1].ID != wantLastID {
					t.Fatalf("catalog did not return all %d materials: count=%d rows=%d err=%v", tc.count, body.Statistics.MaterialCount, len(body.Materials), err)
				}
			}
		})
	}
}

func TestLibraryCatalogRejectsAnOwnerBodyAboveFourMiB(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, strings.Repeat(" ", 4<<20), `{"data":{"release_id":null,"materials":[],"material_count":0,"download_starts":0,"counting_since":null,"as_of":"2026-08-11T01:00:00Z"},"request_id":"req_owner"}`)
	}))
	defer owner.Close()
	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("oversized owner body status=%d, want 503", response.Code)
	}
}

func TestLibraryCatalogFailsClosedWithoutOwnerAndDoesNotUsePortalAPI(t *testing.T) {
	portalCalled := false
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		portalCalled = true
		_, _ = w.Write([]byte(`{"materials":[{"id":"mock"}]}`))
	}))
	defer portal.Close()

	handler := newLibraryDownloadHandler(t, "", portal.URL)
	response := httptest.NewRecorder()
	handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
	if response.Code != http.StatusServiceUnavailable || portalCalled {
		t.Fatalf("status=%d portalCalled=%t body=%s", response.Code, portalCalled, response.Body.String())
	}
}

func TestLibraryCatalogRejectsPartialOrInvalidOwnerFacts(t *testing.T) {
	for _, data := range []map[string]any{
		{"release_id": "bad", "materials": []any{}, "material_count": 0, "download_starts": 0, "counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z"},
		{"release_id": nil, "materials": []map[string]any{{"id": "11111111-1111-4111-8111-111111111111", "type": "note", "subject": "数学", "title": "资料", "role": "编辑", "file_name": "a.pdf", "file_size": 1, "downloads": 0, "download_available": true}}, "material_count": 1, "download_starts": 0, "counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z"},
	} {
		owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "request_id": "req_owner"})
		}))
		handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
		response := httptest.NewRecorder()
		handler.Router().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
		owner.Close()
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("invalid owner fact status=%d body=%s", response.Code, response.Body.String())
		}
	}
}

func TestLibraryCatalogAndMaterialPassThroughOptionalAttribution(t *testing.T) {
	const attributedID = "11111111-1111-4111-8111-111111111111"
	const plainID = "22222222-2222-4222-8222-222222222222"
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"release_id": "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
				"materials": []map[string]any{
					{
						"id": attributedID, "type": "note", "subject": "高等数学",
						"title": "高数笔记", "role": "笔记总结", "file_name": "高数笔记.pdf",
						"file_size": 1024, "downloads": 3, "download_available": true,
						"attribution": map[string]any{
							"authors":    []string{"张三同学"},
							"collectors": []string{"河大资料组"},
						},
					},
					{
						"id": plainID, "type": "exam", "subject": "线性代数",
						"title": "线代真题", "role": "往年真题", "file_name": "线代真题.pdf",
						"file_size": 2048, "downloads": 5, "download_available": true,
						"attribution": map[string]any{},
					},
				},
				"material_count": 2, "download_starts": 8,
				"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
			},
			"request_id": "req_attr_owner",
		})
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")

	// List endpoint
	listResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(listResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
	if listResp.Code != http.StatusOK {
		t.Fatalf("catalog status = %d: %s", listResp.Code, listResp.Body.String())
	}
	var listBody struct {
		Materials []map[string]any `json:"materials"`
	}
	if err := json.Unmarshal(listResp.Body.Bytes(), &listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Materials) != 2 {
		t.Fatalf("materials len = %d", len(listBody.Materials))
	}
	if _, ok := listBody.Materials[0]["attribution"]; !ok {
		t.Fatalf("expected attribution on first material: %s", listResp.Body.String())
	}
	if _, ok := listBody.Materials[1]["attribution"]; ok {
		t.Fatalf("expected empty attribution to be omitted on second material: %s", listResp.Body.String())
	}

	// Single material detail endpoint
	detailResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(detailResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/"+attributedID, nil))
	if detailResp.Code != http.StatusOK || !strings.Contains(detailResp.Body.String(), `"张三同学"`) || !strings.Contains(detailResp.Body.String(), `"河大资料组"`) {
		t.Fatalf("detail response missing attribution: status=%d body=%s", detailResp.Code, detailResp.Body.String())
	}

	plainDetailResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(plainDetailResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/"+plainID, nil))
	if plainDetailResp.Code != http.StatusOK || strings.Contains(plainDetailResp.Body.String(), `"attribution"`) {
		t.Fatalf("plain detail should omit empty attribution: status=%d body=%s", plainDetailResp.Code, plainDetailResp.Body.String())
	}
}

func TestLibraryCatalogRejectsInvalidOwnerAttribution(t *testing.T) {
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"release_id": "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
				"materials": []map[string]any{{
					"id": "11111111-1111-4111-8111-111111111111", "type": "note", "subject": "高等数学",
					"title": "高数笔记", "role": "笔记总结", "file_name": "高数笔记.pdf",
					"file_size": 1024, "downloads": 0, "download_available": true,
					"attribution": map[string]any{"authors": []string{"坏\n名字"}},
				}},
				"material_count": 1, "download_starts": 0,
				"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
			},
			"request_id": "req_bad_attr",
		})
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
	resp := httptest.NewRecorder()
	handler.Router().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
	if resp.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid attribution status = %d, want 503: %s", resp.Code, resp.Body.String())
	}
}

func TestLibraryCatalogAndMaterialPassThroughOptionalIntroAndTags(t *testing.T) {
	const enrichedID = "11111111-1111-4111-8111-111111111111"
	const legacyID = "22222222-2222-4222-8222-222222222222"
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"release_id": "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
				"materials": []map[string]any{
					{
						"id": enrichedID, "type": "note", "subject": "离散数学",
						"title": "离散数学期末总结", "role": "笔记总结", "file_name": "离散数学期末总结.pdf",
						"file_size": 1024, "downloads": 7, "download_available": true,
						"intro": "梳理命题逻辑、集合论与图论核心考点，适合期末快速复习。",
						"tags":  []string{"命题逻辑", "集合论", "图论"},
					},
					{
						"id": legacyID, "type": "exam", "subject": "线性代数",
						"title": "线代真题", "role": "往年真题", "file_name": "线代真题.pdf",
						"file_size": 2048, "downloads": 5, "download_available": true,
					},
				},
				"material_count": 2, "download_starts": 12,
				"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
			},
			"request_id": "req_intro_tags_owner",
		})
	}))
	defer owner.Close()

	handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")

	listResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(listResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
	if listResp.Code != http.StatusOK {
		t.Fatalf("catalog status = %d: %s", listResp.Code, listResp.Body.String())
	}
	var listBody struct {
		Materials []struct {
			ID    string   `json:"id"`
			Intro string   `json:"intro"`
			Tags  []string `json:"tags"`
		} `json:"materials"`
	}
	if err := json.Unmarshal(listResp.Body.Bytes(), &listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Materials) != 2 {
		t.Fatalf("materials len = %d", len(listBody.Materials))
	}
	if listBody.Materials[0].Intro != "梳理命题逻辑、集合论与图论核心考点，适合期末快速复习。" || len(listBody.Materials[0].Tags) != 3 || listBody.Materials[0].Tags[0] != "命题逻辑" {
		t.Fatalf("enriched material = %#v", listBody.Materials[0])
	}
	if listBody.Materials[1].Intro != "" || len(listBody.Materials[1].Tags) != 0 {
		t.Fatalf("legacy material = %#v", listBody.Materials[1])
	}

	detailResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(detailResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/"+enrichedID, nil))
	if detailResp.Code != http.StatusOK || !strings.Contains(detailResp.Body.String(), `"命题逻辑"`) || !strings.Contains(detailResp.Body.String(), `"梳理命题逻辑、集合论与图论核心考点，适合期末快速复习。"`) {
		t.Fatalf("detail missing intro/tags: status=%d body=%s", detailResp.Code, detailResp.Body.String())
	}

	legacyDetailResp := httptest.NewRecorder()
	handler.Router().ServeHTTP(legacyDetailResp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials/"+legacyID, nil))
	if legacyDetailResp.Code != http.StatusOK || strings.Contains(legacyDetailResp.Body.String(), `"tags"`) {
		t.Fatalf("legacy detail should omit empty tags: status=%d body=%s", legacyDetailResp.Code, legacyDetailResp.Body.String())
	}
}

func TestLibraryCatalogRejectsInvalidOwnerIntroOrTags(t *testing.T) {
	cases := []struct {
		name  string
		extra map[string]any
	}{
		{name: "intro control char", extra: map[string]any{"intro": "含换行\n简介"}},
		{name: "intro too long", extra: map[string]any{"intro": strings.Repeat("介", 301)}},
		{name: "too many tags", extra: map[string]any{"tags": []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"}}},
		{name: "empty tag", extra: map[string]any{"tags": []string{"合法", ""}}},
		{name: "tag control char", extra: map[string]any{"tags": []string{"坏\n标签"}}},
		{name: "tag too long", extra: map[string]any{"tags": []string{strings.Repeat("标", 25)}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mat := map[string]any{
				"id": "11111111-1111-4111-8111-111111111111", "type": "note", "subject": "高等数学",
				"title": "高数笔记", "role": "笔记总结", "file_name": "高数笔记.pdf",
				"file_size": 1024, "downloads": 0, "download_available": true,
			}
			for k, v := range tc.extra {
				mat[k] = v
			}
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": map[string]any{
						"release_id":     "0123456789abcdef0123456789abcdef01234567-0123456789abcdef",
						"materials":      []map[string]any{mat},
						"material_count": 1, "download_starts": 0,
						"counting_since": "2026-08-11T00:00:00Z", "as_of": "2026-08-11T01:00:00Z",
					},
					"request_id": "req_bad_meta",
				})
			}))
			defer owner.Close()

			handler := newLibraryDownloadHandler(t, owner.URL, "http://portal-api.invalid")
			resp := httptest.NewRecorder()
			handler.Router().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/v1/library/materials", nil))
			if resp.Code != http.StatusServiceUnavailable {
				t.Fatalf("%s: status = %d, want 503: %s", tc.name, resp.Code, resp.Body.String())
			}
		})
	}
}
