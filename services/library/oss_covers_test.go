package library

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	osscred "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
)

func TestCoverObjectKeyBoundaries(t *testing.T) {
	sha := strings.Repeat("a", 64)
	coverSHA := strings.Repeat("b", 64)

	if !validCoverStagingObjectKey("cover-staging/task-1/attempt-1/" + sha + ".webp") {
		t.Fatal("expected valid cover staging key")
	}
	for _, bad := range []string{
		"covers/" + sha + ".webp",
		"covers/rendered/v1/" + sha + "/" + coverSHA + ".webp",
		"releases/r1/objects/" + sha + "/sample.pdf",
		"submissions/pending/u1/a.webp",
		"cover-staging/../covers/" + sha + ".webp",
		"cover-staging/task-1/attempt-1/" + sha + ".png",
		"cover-staging/task-1/covers/" + sha + ".webp",
	} {
		if validCoverStagingObjectKey(bad) {
			t.Fatalf("expected staging key %q to be rejected", bad)
		}
	}

	if !validFormalCoverObjectKey("covers/rendered/v1/" + sha + "/" + coverSHA + ".webp") {
		t.Fatal("expected valid formal cover key")
	}
	for _, bad := range []string{
		"cover-staging/task-1/attempt-1/" + sha + ".webp",
		"covers/staging/" + sha + ".webp",
		"covers/rendered/v1/" + sha + "/" + coverSHA + ".png",
		"releases/r1/objects/" + sha + "/sample.webp",
	} {
		if validFormalCoverObjectKey(bad) {
			t.Fatalf("expected formal cover key %q to be rejected", bad)
		}
	}
}

func TestPresignCoverStagingAndSourceBounds(t *testing.T) {
	provider := osscred.CredentialsProviderFunc(func(context.Context) (osscred.Credentials, error) {
		return osscred.Credentials{
			AccessKeyID:     "test-ak",
			AccessKeySecret: "test-sk",
			SecurityToken:   "test-sts",
		}, nil
	})
	cfg := oss.LoadDefaultConfig().
		WithCredentialsProvider(provider).
		WithRegion("cn-beijing").
		WithSignatureVersion(oss.SignatureVersionV4).
		WithEndpoint("https://oss-cn-beijing.aliyuncs.com")
	client := &AliyunDownloadStore{
		publicClient: oss.NewClient(cfg),
		bucket:       "henukit",
	}
	store := &AliyunWriteStore{AliyunDownloadStore: client, source: client}

	sha := strings.Repeat("a", 64)
	stagingKey := "cover-staging/task-1/attempt-1/" + sha + ".webp"
	upload, err := store.PresignCoverStagingPut(context.Background(), stagingKey, "image/webp", 2*time.Minute)
	if err != nil {
		t.Fatalf("PresignCoverStagingPut failed: %v", err)
	}
	if upload.Method != http.MethodPut || upload.Headers["Content-Type"] != "image/webp" || upload.Headers["x-oss-server-side-encryption"] != "AES256" {
		t.Fatalf("unexpected staging upload grant: %+v", upload)
	}
	parsedUpload, err := url.Parse(upload.URL)
	if err != nil || parsedUpload.Path != "/"+stagingKey {
		t.Fatalf("unexpected staging upload URL %q", upload.URL)
	}

	if _, err := store.PresignCoverStagingPut(context.Background(), "covers/"+sha+".webp", "image/webp", time.Minute); err == nil {
		t.Fatal("expected PresignCoverStagingPut to reject formal covers/ key")
	}
	if _, err := store.PresignCoverStagingPut(context.Background(), stagingKey, "image/png", time.Minute); err == nil {
		t.Fatal("expected PresignCoverStagingPut to reject non-webp content type")
	}

	sourceKey := "releases/" + strings.Repeat("1", 40) + "-" + strings.Repeat("2", 16) + "/receipts/" + sha + "/objects/" + sha + "/sample.pdf"
	download, err := store.PresignCoverSourceGet(context.Background(), sourceKey, "ver-123", coverSourceGrantTTL)
	if err != nil {
		t.Fatalf("PresignCoverSourceGet failed: %v", err)
	}
	parsedGet, err := url.Parse(download.URL)
	if err != nil || parsedGet.Path != "/"+sourceKey || parsedGet.Query().Get("versionId") != "ver-123" {
		t.Fatalf("unexpected source download grant URL %q", download.URL)
	}
	if _, err := store.PresignCoverSourceGet(context.Background(), sourceKey, "", coverSourceGrantTTL); err == nil {
		t.Fatal("expected PresignCoverSourceGet to require exact versionId")
	}
	if _, err := store.PresignCoverSourceGet(context.Background(), "covers/"+sha+".webp", "ver-123", coverSourceGrantTTL); err == nil {
		t.Fatal("expected PresignCoverSourceGet to reject non-releases key")
	}

	// DeleteCoverStaging must strictly reject formal covers/, releases/, submissions/, and traversal keys.
	for _, forbidden := range []string{
		"covers/" + sha + ".webp",
		"covers/rendered/v1/" + sha + "/" + sha + ".webp",
		sourceKey,
		"submissions/pending/u1/a.webp",
		"cover-staging/../covers/" + sha + ".webp",
	} {
		if err := store.DeleteCoverStaging(context.Background(), forbidden); err == nil {
			t.Fatalf("expected DeleteCoverStaging to reject %q", forbidden)
		}
	}
}
