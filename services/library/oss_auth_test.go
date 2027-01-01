package library

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestStaticOSSGrants(t *testing.T) {
	path := t.TempDir() + "/key"
	cfg := DownloadOSSConfig{Bucket: "henukit", Region: "cn-beijing", InternalEndpoint: fixedDownloadPublicEndpoint, PublicEndpoint: fixedDownloadPublicEndpoint, AccessKeyFile: path}
	if err := os.WriteFile(path, []byte("fixture-id\nfixture-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAliyunDownloadStore(cfg); err == nil {
		t.Fatal("accepted writable key")
	}
	if err := os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	s, err := NewAliyunDownloadStore(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := any(s).(SubmissionObjectStore); ok {
		t.Fatal("download credentials can sign uploads")
	}
	now := time.Now()
	grant, err := s.PresignGet(t.Context(), "covers/a.webp", "", "", 55*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED", "")
	if validCoverSignedURL(grant, now, "covers/a.webp") {
		t.Fatal("accepted static grant by default")
	}
	t.Setenv("LIBRARY_DOWNLOAD_ACCESS_KEY_GRANTS_ENABLED", "1")
	if !validCoverSignedURL(grant, now, "covers/a.webp") {
		t.Fatal("rejected static cover")
	}
	snap := publicMaterialSnapshot{ObjectKey: "releases/r/objects/a/file.pdf", ObjectVersionID: "v1"}
	grant, err = s.PresignGet(t.Context(), snap.ObjectKey, "v1", "attachment", 55*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := validateSignedDownload(grant, now, snap, "attachment"); !ok {
		t.Fatal("rejected static download")
	}
	cfg.InternalEndpoint += ".evil"
	if _, err := NewAliyunDownloadStore(cfg); err == nil {
		t.Fatal("accepted untrusted endpoint")
	}
	cfg.InternalEndpoint = fixedDownloadPublicEndpoint
	if _, err := NewAliyunWriteStore(cfg, s); err == nil {
		t.Fatal("accepted download identity as writer")
	}
	cfg.AccessKeyFile = t.TempDir() + "/writer"
	if err := os.WriteFile(cfg.AccessKeyFile, []byte("writer-id\nwriter-secret\n"), 0400); err != nil {
		t.Fatal(err)
	}
	writer, err := NewAliyunWriteStore(cfg, s)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	staging, err := writer.PresignCoverStagingPut(t.Context(), "cover-staging/task-1/attempt-1/"+sha+".webp", "image/webp", 2*time.Minute)
	if err != nil || !strings.Contains(staging.URL, "writer-id") {
		t.Fatal("incorrect cover signer", err)
	}
	source, err := writer.PresignCoverSourceGet(t.Context(), "releases/"+strings.Repeat("1", 40)+"-"+strings.Repeat("2", 16)+"/receipts/"+sha+"/objects/"+sha+"/sample.pdf", "version-1", 55*time.Second)
	if err != nil || !strings.Contains(source.URL, "fixture-id") {
		t.Fatal("incorrect source signer", err)
	}
	put, err := writer.PresignSubmissionPut(t.Context(), "submissions/pending/user-1/2026/material.pdf", "application/pdf", 10*time.Minute)
	if err != nil || !strings.Contains(put.URL, "writer-id") {
		t.Fatal("incorrect submission signer", err)
	}
}
