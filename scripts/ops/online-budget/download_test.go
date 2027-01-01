package budget

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"henukit.dev/library"
)

const assetBytes = 256 << 10

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

type objectStore map[string]string

func (s objectStore) Head(_ context.Context, key, version string) (library.DownloadObjectState, bool, error) {
	file, ok := s[key]
	if !ok {
		return library.DownloadObjectState{}, false, nil
	}
	data, err := os.ReadFile(file)
	sha := digest(data)
	return library.DownloadObjectState{VersionID: version, Bytes: int64(len(data)), SHA256: sha, Encryption: "AES256"}, version == "v-"+sha[:16], err
}

func (s objectStore) AnonymousDenied(_ context.Context, key, version string) error {
	info, err := os.Stat(s[key])
	if err != nil || info.Mode().Perm() != 0600 {
		return errors.New("fixture not private")
	}
	return nil
}

type downloadFixture struct {
	objectStore
	file, object, token string
	download            probe
}

func (d *downloadFixture) PresignGet(_ context.Context, key, version, disposition string, ttl time.Duration) (library.SignedDownload, error) {
	now := time.Now().UTC().Truncate(time.Second)
	q := url.Values{"versionId": {version}, "response-cache-control": {"private, no-store"}, "response-content-disposition": {disposition},
		"x-oss-credential": {"fixture"}, "x-oss-date": {now.Format("20060102T150405Z")}, "x-oss-expires": {strconv.Itoa(int(ttl / time.Second))},
		"x-oss-security-token": {"fixture"}, "x-oss-signature": {d.token}, "x-oss-signature-version": {"OSS4-HMAC-SHA256"}}
	return library.SignedDownload{URL: "https://henukit.oss-cn-beijing.aliyuncs.com/" + key + "?" + q.Encode(), ExpiresAt: now.Add(ttl)}, nil
}

func (l *lab) library(t *testing.T) *downloadFixture {
	db := l.database(t, "downloads", "services/library")
	data := bytes.Repeat([]byte("x"), assetBytes)
	sha := digest(data)
	release := strings.Repeat("a", 40) + "-" + sha[:16]
	receipt := digest([]byte("fixture"))
	version := "v-" + sha[:16]
	object := "releases/" + release + "/receipts/" + receipt + "/objects/" + sha + "/original.pdf"
	file := filepath.Join(l.dir, "original")
	must(t, os.WriteFile(file, data, 0600))
	d := &downloadFixture{objectStore: objectStore{object: file}, file: file, object: object, token: rand.Text()}
	_, err := db.Exec(t.Context(), "INSERT INTO library_public_releases (release_id,receipt_sha256,state,activated_at) VALUES ($1,$2,'active',now())", release, receipt)
	must(t, err)
	var id string
	must(t, db.QueryRow(t.Context(), `INSERT INTO library_public_material_snapshots(release_id,material_id,title,file_name,access_level,status,object_key,object_version_id,sha256,byte_size)
 VALUES ($1,gen_random_uuid(),'Synthetic','original.pdf','public_free','published',$2,$3,$4,$5) RETURNING material_id`, release, object, version, sha, len(data)).Scan(&id))
	key := rand.Text() + rand.Text()
	handler, err := library.New(library.Config{Database: db, Redis: l.redisClient(t), ClientID: "console-gateway", Keys: map[string]string{"active": rand.Text() + rand.Text()}, DownloadClientID: "portal-gateway", DownloadKeys: map[string]string{"active": key}, DownloadStore: d, HTTPClient: l.client})
	must(t, err)
	owner := serve(t, handler)
	local := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+object || r.URL.Query().Get("versionId") != version || r.URL.Query().Get("x-oss-signature") != d.token {
			w.WriteHeader(403)
			return
		}
		http.ServeFile(w, r, file)
	}))
	d.download = func(ctx context.Context) bool {
		res, err := l.client.Do(signed(ctx, "POST", owner, "/api/v1/public-materials/"+id+"/download-starts", key))
		if err != nil {
			return false
		}
		var grant struct{ Data struct{ Location string } }
		err = json.NewDecoder(res.Body).Decode(&grant)
		res.Body.Close()
		if err != nil || res.StatusCode != 201 || res.Header.Get("Cache-Control") != "no-store" {
			return false
		}
		u, err := url.Parse(grant.Data.Location)
		if err != nil || u.Host != "henukit.oss-cn-beijing.aliyuncs.com" || u.Path != "/"+object {
			return false
		}
		// Never dial a grant host. Only the private loopback object fixture receives the GET.
		req, err := http.NewRequestWithContext(ctx, "GET", local+u.RequestURI(), nil)
		if err != nil {
			return false
		}
		res, err = l.client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(res.Body, assetBytes+1))
		return err == nil && res.StatusCode == 200 && len(raw) == assetBytes && digest(raw) == sha
	}
	return d
}
