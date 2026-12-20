package library

import (
	"testing"
	"time"
)

func TestExtractSafeOSSCoverKey(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"https://henukit.oss-cn-beijing.aliyuncs.com/covers/abcdef0123456789.webp", "covers/abcdef0123456789.webp"},
		{"https://henukit.oss-cn-beijing.aliyuncs.com/covers/2026/sample.PNG", "covers/2026/sample.PNG"},
		{"https://henukit.oss-cn-beijing.aliyuncs.com/covers/a.jpeg", "covers/a.jpeg"},
	}
	for _, tc := range valid {
		got, ok := extractSafeOSSCoverKey(tc.raw)
		if !ok || got != tc.want {
			t.Fatalf("extractSafeOSSCoverKey(%q) = (%q, %v), want (%q, true)", tc.raw, got, ok, tc.want)
		}
	}

	invalid := []string{
		"",
		"http://henukit.oss-cn-beijing.aliyuncs.com/covers/a.webp",
		"https://evil.example/covers/a.webp",
		"https://henukit.oss-cn-beijing.aliyuncs.com/releases/r1/objects/abc/file.pdf",
		"https://henukit.oss-cn-beijing.aliyuncs.com/covers/../releases/secret.webp",
		"https://henukit.oss-cn-beijing.aliyuncs.com/covers/file.pdf",
		"https://henukit.oss-cn-beijing.aliyuncs.com/covers/a.webp?x=1",
		"https://henukit.oss-cn-beijing.aliyuncs.com/covers/staging/a.webp",
		"https://henukit.oss-cn-beijing.aliyuncs.com/cover-staging/t1/a.webp",
		"https://henukit.oss-cn-beijing.aliyuncs.com/covers/",
	}
	for _, raw := range invalid {
		if got, ok := extractSafeOSSCoverKey(raw); ok {
			t.Fatalf("extractSafeOSSCoverKey(%q) unexpectedly succeeded with %q", raw, got)
		}
	}

	now := time.Unix(1700000000, 0).UTC()
	if !validCoverSignedURL(SignedDownload{
		URL:       "https://henukit.oss-cn-beijing.aliyuncs.com/covers/a.webp?x-oss-signature=1&x-oss-credential=test&x-oss-security-token=tok&x-oss-signature-version=OSS4-HMAC-SHA256&x-oss-date=20231114T221320Z&x-oss-expires=30",
		ExpiresAt: now.Add(30 * time.Second),
	}, now, "covers/a.webp") {
		t.Fatal("expected valid cover signed URL")
	}
	if validCoverSignedURL(SignedDownload{
		URL:       "https://henukit.oss-cn-beijing.aliyuncs.com/releases/a.pdf",
		ExpiresAt: now.Add(30 * time.Second),
	}, now, "covers/a.webp") {
		t.Fatal("expected mismatched path to be rejected")
	}
}
