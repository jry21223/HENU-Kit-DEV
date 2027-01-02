package tests

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	library "henukit.dev/library"
)

func TestConsoleMaterialsPaginationIncludesEveryActiveSnapshot(t *testing.T) {
	releaseID := newReleaseID()
	sha := strings.Repeat("a", 64)
	versionID := "CAEQARiBgIDtest-version"
	store := &fakeDownloadStore{
		state: libraryDownloadState(sha, versionID, 2048),
		found: true,
	}
	server, pool := newLibraryDownloadServer(t, store)
	defer server.Close()
	defer pool.Close()
	clearPublicCatalog(t, pool)

	publicID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	seedActivePublicMaterial(t, pool, releaseID, publicID, sha, versionID, 2048, "public.pdf", "public_free", "published")
	if _, err := pool.Exec(context.Background(), `UPDATE library_public_releases SET activation_digest=$2 WHERE release_id=$1`, releaseID, strings.Repeat("f", 64)); err != nil {
		t.Fatal(err)
	}
	withdrawnID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	authenticatedID := uuid.MustParse("33333333-3333-4333-8333-333333333333")
	for _, row := range []struct {
		id             uuid.UUID
		access, status string
	}{
		{withdrawnID, "public_free", "withdrawn"},
		{authenticatedID, "authenticated", "published"},
	} {
		objectKey := "releases/" + releaseID + "/receipts/" + strings.Repeat("b", 64) + "/objects/" + sha + "/" + row.id.String() + ".pdf"
		if _, err := pool.Exec(context.Background(), `
			INSERT INTO library_public_material_snapshots
				(release_id,material_id,title,file_name,access_level,status,object_key,object_version_id,sha256,byte_size)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			releaseID, row.id, row.id.String(), row.id.String()+".pdf", row.access, row.status, objectKey, versionID, sha, 2048); err != nil {
			t.Fatal(err)
		}
	}

	first := send(t, server.URL, "library.read", http.MethodGet, "/api/v1/console/materials?limit=2", nil, "")
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first page status = %d: %s", first.StatusCode, readBody(t, first))
	}
	var page struct {
		Data struct {
			Materials []struct {
				MaterialID   string `json:"material_id"`
				Status       string `json:"status"`
				AccessLevel  string `json:"access_level"`
				Capabilities struct {
					Preview  bool `json:"preview"`
					Download bool `json:"download"`
				} `json:"capabilities"`
			} `json:"materials"`
			NextCursor *string `json:"next_cursor"`
		} `json:"data"`
	}
	if err := json.NewDecoder(first.Body).Decode(&page); err != nil {
		first.Body.Close()
		t.Fatal(err)
	}
	first.Body.Close()
	if len(page.Data.Materials) != 2 || page.Data.NextCursor == nil || *page.Data.NextCursor == "" {
		t.Fatalf("first page = %+v", page.Data)
	}
	seen := map[string]struct{}{}
	for _, item := range page.Data.Materials {
		seen[item.MaterialID] = struct{}{}
		if item.Status == "withdrawn" || item.AccessLevel == "authenticated" {
			if item.Capabilities.Preview || item.Capabilities.Download {
				t.Fatalf("non-public item capabilities = %+v", item)
			}
		}
	}
	secondPath := "/api/v1/console/materials?limit=2&cursor=" + *page.Data.NextCursor
	second := send(t, server.URL, "library.read", http.MethodGet, secondPath, nil, "")
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second page status = %d: %s", second.StatusCode, readBody(t, second))
	}
	var secondPage struct {
		Data struct {
			Materials []struct {
				MaterialID string `json:"material_id"`
				Status     string `json:"status"`
			} `json:"materials"`
		} `json:"data"`
	}
	if err := json.NewDecoder(second.Body).Decode(&secondPage); err != nil {
		second.Body.Close()
		t.Fatal(err)
	}
	second.Body.Close()
	for _, item := range secondPage.Data.Materials {
		seen[item.MaterialID] = struct{}{}
	}
	if len(seen) != 3 {
		t.Fatalf("pagination returned %d unique active snapshots, want 3: %v", len(seen), seen)
	}
	if _, ok := seen[withdrawnID.String()]; !ok {
		t.Fatal("withdrawn active snapshot was omitted")
	}
	if _, ok := seen[authenticatedID.String()]; !ok {
		t.Fatal("authenticated active snapshot was omitted")
	}
	if store.headCalls != 0 || store.anonymousCalls != 0 {
		t.Fatalf("list pagination issued OSS calls: head=%d anonymous=%d", store.headCalls, store.anonymousCalls)
	}
}

func libraryDownloadState(sha, version string, bytes int64) library.DownloadObjectState {
	return library.DownloadObjectState{SHA256: sha, VersionID: version, Bytes: bytes, Encryption: "AES256"}
}
