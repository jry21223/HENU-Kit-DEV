package library

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Test-only values. They are deliberately not shaped like Alibaba Cloud
// AccessKey IDs so secret scanners and readers never mistake them for real keys.
const (
	testAccessKeyID     = "TESTONLYACCESSKEYID0001"
	testAccessKeySecret = "TestOnlySecretValueNotReal0000001"
)

func writeAccessKeyFile(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library-oss-access-key")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func validAccessKeyFile(t *testing.T) string {
	t.Helper()
	return writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o400)
}

func accessKeyDownloadConfig(keyFile string) DownloadOSSConfig {
	return DownloadOSSConfig{
		Bucket:           fixedDownloadBucket,
		Region:           fixedDownloadRegion,
		InternalEndpoint: fixedDownloadPublicEndpoint,
		PublicEndpoint:   fixedDownloadPublicEndpoint,
		AccessKeyFile:    keyFile,
	}
}

func TestAccessKeyFileSignsExactVersionGrantWithoutSecurityToken(t *testing.T) {
	store, err := NewAliyunDownloadStore(accessKeyDownloadConfig(validAccessKeyFile(t)))
	if err != nil {
		t.Fatalf("NewAliyunDownloadStore() error = %v", err)
	}
	snapshot := publicMaterialSnapshot{ObjectKey: "releases/r1/receipts/x/objects/y/material.pdf", ObjectVersionID: "CAEQexample"}
	disposition := `attachment; filename=material.pdf`
	issuedAt := time.Now().UTC()

	signed, err := store.PresignGet(context.Background(), snapshot.ObjectKey, snapshot.ObjectVersionID, disposition, downloadGrantTTL)
	if err != nil {
		t.Fatalf("PresignGet() error = %v", err)
	}
	if !signed.SignedWithAccessKey {
		t.Fatal("grant signed with the access key file is not marked as such")
	}
	parsed, err := url.Parse(signed.URL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != publicOSSHost {
		t.Fatalf("signed host = %q, want %q", parsed.Host, publicOSSHost)
	}
	query := parsed.Query()
	if _, present := query["x-oss-security-token"]; present {
		t.Fatal("long-term access key grant must not carry a security token")
	}
	if credential := query.Get("x-oss-credential"); !strings.HasPrefix(credential, testAccessKeyID+"/") {
		t.Fatalf("x-oss-credential = %q, want the RAM user AccessKey ID scope", credential)
	}
	if strings.Contains(signed.URL, testAccessKeySecret) {
		t.Fatal("signed URL contains the AccessKey secret")
	}
	if _, valid := validateSignedDownload(signed, issuedAt, snapshot, disposition); !valid {
		t.Fatalf("validateSignedDownload rejected an access key grant: %s", parsed.Path)
	}
}

func TestOSSCredentialSourceMustBeExactlyOne(t *testing.T) {
	keyFile := validAccessKeyFile(t)
	for _, tc := range []struct {
		name          string
		role, keyFile string
		want          string
	}{
		{name: "both configured", role: "henukit-library-download", keyFile: keyFile, want: "ambiguous"},
		{name: "neither configured", want: "not configured"},
		{name: "blank values count as unset", role: "  ", keyFile: " ", want: "not configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := accessKeyDownloadConfig(tc.keyFile)
			config.ECSRAMRole = tc.role
			store, err := NewAliyunDownloadStore(config)
			if err == nil || store != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("NewAliyunDownloadStore() = %v, %v; want error containing %q", store, err, tc.want)
			}
		})
	}
}

func TestAccessKeyFileMustBeAPrivateWellFormedRegularFile(t *testing.T) {
	valid := validAccessKeyFile(t)
	symlink := filepath.Join(t.TempDir(), "key-link")
	if err := os.Symlink(valid, symlink); err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for _, tc := range []struct {
		name, path, want string
	}{
		{name: "missing file", path: filepath.Join(t.TempDir(), "absent"), want: "does not exist"},
		{name: "relative path", path: "library-oss-access-key", want: "absolute path"},
		{name: "symlink", path: symlink, want: "regular file"},
		{name: "directory", path: directory, want: "regular file"},
		{name: "owner writable", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o600), want: "mode 0400"},
		{name: "group readable", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o440), want: "mode 0400"},
		{name: "world readable", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o444), want: "mode 0400"},
		{name: "empty", path: writeAccessKeyFile(t, "", 0o400), want: "between 1 and 1024 bytes"},
		{name: "oversized", path: writeAccessKeyFile(t, strings.Repeat("x", maxAccessKeyFileBytes+1), 0o400), want: "between 1 and 1024 bytes"},
		{name: "missing secret", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\n", 0o400), want: "content is invalid"},
		{name: "duplicate id", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o400), want: "content is invalid"},
		{name: "unknown line", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\nsecurity_token="+testAccessKeySecret+"\n", 0o400), want: "content is invalid"},
		{name: "temporary STS id", path: writeAccessKeyFile(t, "access_key_id=STS."+testAccessKeyID+"\naccess_key_secret="+testAccessKeySecret+"\n", 0o400), want: "access_key_id must be 16-128 letters or digits"},
		{name: "secret with whitespace", path: writeAccessKeyFile(t, "access_key_id="+testAccessKeyID+"\naccess_key_secret= "+testAccessKeySecret+"\n", 0o400), want: "access_key_secret must be 16-256 printable characters without spaces"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := NewAliyunDownloadStore(accessKeyDownloadConfig(tc.path))
			if err == nil || store != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("NewAliyunDownloadStore() = %v, %v; want error containing %q", store, err, tc.want)
			}
			if !strings.Contains(err.Error(), "LIBRARY_OSS_ACCESS_KEY_FILE") {
				t.Fatalf("error %q does not name the configuration variable", err)
			}
			if strings.Contains(err.Error(), testAccessKeySecret) || strings.Contains(err.Error(), testAccessKeyID) {
				t.Fatalf("error %q leaks key material", err)
			}
		})
	}
}

func TestAccessKeyFileAcceptsCRLFLineEndings(t *testing.T) {
	path := writeAccessKeyFile(t, "access_key_secret="+testAccessKeySecret+"\r\naccess_key_id="+testAccessKeyID+"\r\n", 0o400)
	if _, err := NewAliyunDownloadStore(accessKeyDownloadConfig(path)); err != nil {
		t.Fatalf("NewAliyunDownloadStore() error = %v", err)
	}
}

func TestServerSideEndpointAllowsOnlyBeijingInternalOrPublicHTTPS(t *testing.T) {
	keyFile := validAccessKeyFile(t)
	for _, tc := range []struct {
		endpoint string
		ok       bool
	}{
		{endpoint: "https://oss-cn-beijing-internal.aliyuncs.com", ok: true},
		{endpoint: "https://oss-cn-beijing.aliyuncs.com", ok: true},
		{endpoint: "http://oss-cn-beijing.aliyuncs.com"},
		{endpoint: "oss-cn-beijing.aliyuncs.com"},
		{endpoint: "https://oss-cn-shanghai.aliyuncs.com"},
		{endpoint: "https://attacker.example"},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			config := accessKeyDownloadConfig(keyFile)
			config.InternalEndpoint = tc.endpoint
			_, err := NewAliyunDownloadStore(config)
			if (err == nil) != tc.ok {
				t.Fatalf("NewAliyunDownloadStore(%q) error = %v, want ok=%v", tc.endpoint, err, tc.ok)
			}
		})
	}
	for _, publicEndpoint := range []string{"https://oss-cn-beijing-internal.aliyuncs.com", "http://oss-cn-beijing.aliyuncs.com"} {
		config := accessKeyDownloadConfig(keyFile)
		config.PublicEndpoint = publicEndpoint
		if _, err := NewAliyunDownloadStore(config); err == nil {
			t.Fatalf("grant endpoint %q was accepted", publicEndpoint)
		}
	}
}

func TestReadOnlyAccessKeyDisablesSubmissionStagingBeforeAnyOSSCall(t *testing.T) {
	store, err := NewAliyunDownloadStore(accessKeyDownloadConfig(validAccessKeyFile(t)))
	if err != nil {
		t.Fatal(err)
	}
	if store.SubmissionStagingAvailable() {
		t.Fatal("read-only access key store reports submission staging as available")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // any network attempt would surface as a transport error instead
	key := submissionPendingPrefix + "11111111-1111-4111-8111-111111111111/material.pdf"
	if _, err := store.PresignSubmissionPut(ctx, key, "application/pdf", submissionUploadPresignTTL); err != ErrSubmissionStagingUnavailable {
		t.Fatalf("PresignSubmissionPut error = %v", err)
	}
	if _, _, err := store.HeadSubmissionObject(ctx, key, ""); err != ErrSubmissionStagingUnavailable {
		t.Fatalf("HeadSubmissionObject error = %v", err)
	}
	if _, _, _, err := store.OpenSubmissionObject(ctx, key); err != ErrSubmissionStagingUnavailable {
		t.Fatalf("OpenSubmissionObject error = %v", err)
	}
	if _, err := store.PresignSubmissionGet(ctx, key, "CAEQexample", "", submissionIngestGrantTTL); err != ErrSubmissionStagingUnavailable {
		t.Fatalf("PresignSubmissionGet error = %v", err)
	}
}

func TestECSRoleStoreKeepsSubmissionStagingAndTemporaryTokenRequirement(t *testing.T) {
	store, err := NewAliyunDownloadStore(DownloadOSSConfig{
		Bucket: fixedDownloadBucket, Region: fixedDownloadRegion,
		InternalEndpoint: fixedDownloadInternalEndpoint, PublicEndpoint: fixedDownloadPublicEndpoint,
		ECSRAMRole: "henukit-library-download",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !store.SubmissionStagingAvailable() {
		t.Fatal("ECS role store disabled submission staging")
	}
	snapshot := publicMaterialSnapshot{ObjectKey: "releases/r1/receipts/x/objects/y/material.pdf", ObjectVersionID: "CAEQexample"}
	issuedAt := time.Now().UTC()
	query := url.Values{
		"versionId": {snapshot.ObjectVersionID}, "response-cache-control": {"private, no-store"},
		"response-content-disposition": {"attachment"}, "x-oss-signature-version": {"OSS4-HMAC-SHA256"},
		"x-oss-signature": {"sig"}, "x-oss-credential": {"cred"}, "x-oss-expires": {"55"},
		"x-oss-date": {issuedAt.Format("20060102T150405Z")},
	}
	unsigned := SignedDownload{URL: "https://" + publicOSSHost + "/" + snapshot.ObjectKey + "?" + query.Encode(), ExpiresAt: issuedAt.Truncate(time.Second).Add(55 * time.Second)}
	if _, valid := validateSignedDownload(unsigned, issuedAt, snapshot, "attachment"); valid {
		t.Fatal("an ECS role grant without a security token was accepted")
	}
	unsigned.SignedWithAccessKey = true
	if _, valid := validateSignedDownload(unsigned, issuedAt, snapshot, "attachment"); !valid {
		t.Fatal("an access key grant without a security token was rejected")
	}
	query.Set("x-oss-security-token", "token")
	withToken := SignedDownload{URL: "https://" + publicOSSHost + "/" + snapshot.ObjectKey + "?" + query.Encode(), ExpiresAt: unsigned.ExpiresAt, SignedWithAccessKey: true}
	if _, valid := validateSignedDownload(withToken, issuedAt, snapshot, "attachment"); valid {
		t.Fatal("an access key grant carrying a security token was accepted")
	}
}

func TestAccessKeyFilePathIsTrimmedLikeTheActivationCLI(t *testing.T) {
	if _, err := NewAliyunDownloadStore(accessKeyDownloadConfig("  " + validAccessKeyFile(t) + "\n")); err != nil {
		t.Fatalf("NewAliyunDownloadStore() with a padded path error = %v", err)
	}
}
