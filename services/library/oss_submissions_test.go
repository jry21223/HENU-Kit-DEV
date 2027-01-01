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

func TestPresignSubmissionPutPreservesCanonicalHeadersWithoutDuplicates(t *testing.T) {
	provider := osscred.CredentialsProviderFunc(func(context.Context) (osscred.Credentials, error) {
		return osscred.Credentials{
			AccessKeyID:     "test-access-key-id",
			AccessKeySecret: "test-access-key-secret",
			SecurityToken:   "sts-token-test",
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

	upload, err := store.PresignSubmissionPut(
		context.Background(),
		"submissions/pending/user-1/2026/material.pdf",
		"application/pdf",
		10*time.Minute,
	)
	if err != nil {
		t.Fatalf("PresignSubmissionPut failed: %v", err)
	}
	if upload.Method != http.MethodPut {
		t.Fatalf("expected PUT method, got %q", upload.Method)
	}

	seenLower := make(map[string]string, len(upload.Headers))
	for k, v := range upload.Headers {
		if strings.TrimSpace(k) == "" {
			t.Fatalf("unexpected blank header key in %+v", upload.Headers)
		}
		if strings.TrimSpace(v) == "" {
			t.Fatalf("unexpected blank header value for %q in %+v", k, upload.Headers)
		}
		lower := strings.ToLower(k)
		if prev, exists := seenLower[lower]; exists {
			t.Fatalf("duplicate case-insensitive header %q and %q in %+v", prev, k, upload.Headers)
		}
		seenLower[lower] = k
		if lower == "x-oss-security-token" {
			t.Fatalf("unexpected security token header %q in SignedUpload.Headers: %+v", k, upload.Headers)
		}
	}

	if got := upload.Headers["Content-Type"]; got != "application/pdf" {
		t.Fatalf("expected exact Content-Type header \"application/pdf\", got %q (headers=%+v)", got, upload.Headers)
	}
	if got := upload.Headers["x-oss-server-side-encryption"]; got != "AES256" {
		t.Fatalf("expected exact x-oss-server-side-encryption header \"AES256\", got %q (headers=%+v)", got, upload.Headers)
	}

	parsed, err := url.Parse(upload.URL)
	if err != nil {
		t.Fatalf("invalid presigned URL %q: %v", upload.URL, err)
	}
	if got := parsed.Query().Get("x-oss-security-token"); got != "sts-token-test" {
		t.Fatalf("expected x-oss-security-token in presigned URL query, got %q (url=%q)", got, upload.URL)
	}
}
