package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	osscred "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	openapicred "github.com/aliyun/credentials-go/credentials"
)

const (
	fixedDownloadBucket           = "henukit"
	fixedDownloadRegion           = "cn-beijing"
	fixedDownloadInternalEndpoint = "https://oss-cn-beijing-internal.aliyuncs.com"
	fixedDownloadPublicEndpoint   = "https://oss-cn-beijing.aliyuncs.com"
)

type AliyunDownloadStore struct {
	internalClient  *oss.Client
	publicClient    *oss.Client
	anonymousClient *http.Client
	bucket          string
	// readOnlyAccessKey marks the ADR-0063 exception: requests are signed with
	// a long-lived, read-only RAM user AccessKey instead of ECS role STS
	// credentials, and submission staging (which needs write access) is off.
	readOnlyAccessKey bool
}

// DownloadOSSConfig selects exactly one credential source: ECSRAMRole (the
// default, ADR-0027) or AccessKeyFile (the read-only exception, ADR-0063).
// InternalEndpoint is the endpoint for server-side HEAD/GET requests; outside
// Alibaba Cloud it may be the public Beijing endpoint.
type DownloadOSSConfig struct {
	Bucket           string
	Region           string
	InternalEndpoint string
	PublicEndpoint   string
	ECSRAMRole       string
	AccessKeyFile    string
}

// ErrSubmissionStagingUnavailable is returned by every submission staging
// operation when Library signs with the read-only AccessKey (ADR-0063).
var ErrSubmissionStagingUnavailable = errors.New("submission staging is unavailable with the read-only OSS access key")

func NewAliyunDownloadStore(config DownloadOSSConfig) (*AliyunDownloadStore, error) {
	if config.Bucket != fixedDownloadBucket || config.Region != fixedDownloadRegion || config.PublicEndpoint != fixedDownloadPublicEndpoint {
		return nil, errors.New("fixed OSS download configuration is invalid")
	}
	if config.InternalEndpoint != fixedDownloadInternalEndpoint && config.InternalEndpoint != fixedDownloadPublicEndpoint {
		return nil, errors.New("fixed OSS download configuration is invalid: LIBRARY_OSS_INTERNAL_ENDPOINT must be " + fixedDownloadInternalEndpoint + " or " + fixedDownloadPublicEndpoint)
	}
	useRole, useKeyFile := strings.TrimSpace(config.ECSRAMRole) != "", strings.TrimSpace(config.AccessKeyFile) != ""
	var provider osscred.CredentialsProvider
	switch {
	case useRole && useKeyFile:
		return nil, errors.New("OSS credential source is ambiguous: configure only one of LIBRARY_OSS_ECS_RAM_ROLE or LIBRARY_OSS_ACCESS_KEY_FILE")
	case useKeyFile:
		accessKeyID, accessKeySecret, err := readAccessKeyFile(strings.TrimSpace(config.AccessKeyFile))
		if err != nil {
			return nil, err
		}
		provider = osscred.NewStaticCredentialsProvider(accessKeyID, accessKeySecret)
	case useRole:
		provider = ecsRAMRoleCredentials(config.ECSRAMRole)
	default:
		return nil, errors.New("OSS credential source is not configured: set LIBRARY_OSS_ECS_RAM_ROLE or LIBRARY_OSS_ACCESS_KEY_FILE")
	}
	base := oss.LoadDefaultConfig().WithCredentialsProvider(provider).WithRegion(config.Region).WithSignatureVersion(oss.SignatureVersionV4)
	if useKeyFile {
		// The SDK debug log dumps signed request headers and queries, so with
		// the long-lived key it stays off regardless of OSS_SDK_LOG_LEVEL.
		base = base.WithLogLevel(oss.LogOff)
	}
	internalConfig := base.Copy()
	publicConfig := base.Copy()
	return &AliyunDownloadStore{
		internalClient:    oss.NewClient(internalConfig.WithEndpoint(config.InternalEndpoint)),
		publicClient:      oss.NewClient(publicConfig.WithEndpoint(config.PublicEndpoint)),
		anonymousClient:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		bucket:            config.Bucket,
		readOnlyAccessKey: useKeyFile,
	}, nil
}

// SubmissionStagingAvailable reports whether this store may stage student
// submissions. It is false with the read-only AccessKey (ADR-0063).
func (s *AliyunDownloadStore) SubmissionStagingAvailable() bool {
	return !s.readOnlyAccessKey
}

func ecsRAMRoleCredentials(roleName string) osscred.CredentialsProvider {
	credential, credentialErr := openapicred.NewCredential(new(openapicred.Config).
		SetType("ecs_ram_role").SetRoleName(roleName).SetDisableIMDSv1(true))
	return osscred.CredentialsProviderFunc(func(context.Context) (osscred.Credentials, error) {
		if credentialErr != nil {
			return osscred.Credentials{}, errors.New("could not initialize ECS RAM role credentials")
		}
		value, err := credential.GetCredential()
		if err != nil {
			return osscred.Credentials{}, errors.New("could not refresh ECS RAM role credentials")
		}
		if value.AccessKeyId == nil || value.AccessKeySecret == nil || value.SecurityToken == nil {
			return osscred.Credentials{}, errors.New("ECS RAM role returned incomplete temporary credentials")
		}
		return osscred.Credentials{AccessKeyID: *value.AccessKeyId, AccessKeySecret: *value.AccessKeySecret, SecurityToken: *value.SecurityToken}, nil
	})
}

const maxAccessKeyFileBytes = 1024

var (
	accessKeyIDPattern     = regexp.MustCompile(`^[A-Za-z0-9]{16,128}$`)
	accessKeySecretPattern = regexp.MustCompile(`^[\x21-\x7e]{16,256}$`)
)

// readAccessKeyFile reads the read-only RAM user AccessKey once at startup.
// The file must be an absolute, regular, mode-0400 file containing exactly
// the lines access_key_id=<id> and access_key_secret=<secret>. Errors name the
// variable and the broken rule but never echo the path's content.
func readAccessKeyFile(name string) (string, string, error) {
	if !filepath.IsAbs(name) {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE must be an absolute path")
	}
	metadata, err := os.Lstat(name)
	if err != nil {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE does not exist or cannot be inspected")
	}
	if !metadata.Mode().IsRegular() {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE must be a regular file, not a symlink or directory")
	}
	if metadata.Mode().Perm() != 0o400 {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE must have mode 0400 (owner read-only)")
	}
	if metadata.Size() <= 0 || metadata.Size() > maxAccessKeyFileBytes {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE must be between 1 and 1024 bytes")
	}
	file, err := os.Open(name)
	if err != nil {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE cannot be read by the Library process")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(metadata, opened) {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE changed while opening")
	}
	content, err := io.ReadAll(io.LimitReader(file, maxAccessKeyFileBytes+1))
	if err != nil || len(content) > maxAccessKeyFileBytes {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE cannot be read by the Library process")
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		key, value, found := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if _, duplicate := values[key]; !found || duplicate || (key != "access_key_id" && key != "access_key_secret") {
			return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE content is invalid: expected exactly one access_key_id= line and one access_key_secret= line")
		}
		values[key] = value
	}
	if len(values) != 2 {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE content is invalid: expected exactly one access_key_id= line and one access_key_secret= line")
	}
	if !accessKeyIDPattern.MatchString(values["access_key_id"]) {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE content is invalid: access_key_id must be 16-128 letters or digits (a long-term RAM user AccessKey ID, not an STS ID)")
	}
	if !accessKeySecretPattern.MatchString(values["access_key_secret"]) {
		return "", "", errors.New("LIBRARY_OSS_ACCESS_KEY_FILE content is invalid: access_key_secret must be 16-256 printable characters without spaces")
	}
	return values["access_key_id"], values["access_key_secret"], nil
}

func (s *AliyunDownloadStore) AnonymousDenied(ctx context.Context, key, versionID string) error {
	location := url.URL{Scheme: "https", Host: publicOSSHost, Path: "/" + key}
	query := location.Query()
	query.Set("versionId", versionID)
	location.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return errors.New("could not construct anonymous OSS verification")
	}
	response, err := s.anonymousClient.Do(request)
	if err != nil {
		return errors.New("anonymous OSS verification request failed")
	}
	defer response.Body.Close()
	_, _ = io.CopyN(io.Discard, response.Body, 4096)
	if response.StatusCode != http.StatusForbidden {
		return fmt.Errorf("anonymous OSS request returned status %d", response.StatusCode)
	}
	return nil
}

func (s *AliyunDownloadStore) Head(ctx context.Context, key, versionID string) (DownloadObjectState, bool, error) {
	result, err := s.internalClient.HeadObject(ctx, &oss.HeadObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(key), VersionId: oss.Ptr(versionID)})
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return DownloadObjectState{}, false, nil
		}
		return DownloadObjectState{}, false, safeDownloadOSSFailure("head_object", err)
	}
	return DownloadObjectState{Bytes: result.ContentLength, SHA256: result.Metadata["sha256"], Encryption: oss.ToString(result.ServerSideEncryption), VersionID: oss.ToString(result.VersionId)}, true, nil
}

func (s *AliyunDownloadStore) PresignGet(ctx context.Context, key, versionID, contentDisposition string, ttl time.Duration) (SignedDownload, error) {
	if ttl <= 0 || ttl > time.Minute {
		return SignedDownload{}, errors.New("download grant lifetime is invalid")
	}
	result, err := s.publicClient.Presign(ctx, &oss.GetObjectRequest{
		Bucket:                     oss.Ptr(s.bucket),
		Key:                        oss.Ptr(key),
		VersionId:                  oss.Ptr(versionID),
		ResponseContentDisposition: oss.Ptr(contentDisposition),
		ResponseCacheControl:       oss.Ptr("private, no-store"),
	}, oss.PresignExpires(ttl))
	if err != nil {
		return SignedDownload{}, safeDownloadOSSFailure("presign_get_object", err)
	}
	if result.Method != http.MethodGet {
		return SignedDownload{}, errors.New("OSS presign returned an invalid method")
	}
	return SignedDownload{URL: result.URL, ExpiresAt: result.Expiration, SignedWithAccessKey: s.readOnlyAccessKey}, nil
}

func isDownloadObjectNotFound(err error) bool {
	var serviceError *oss.ServiceError
	return errors.As(err, &serviceError) && serviceError.StatusCode == http.StatusNotFound && (serviceError.Code == "NoSuchKey" || serviceError.Code == "NoSuchVersion")
}

func safeDownloadOSSFailure(operation string, err error) error {
	var serviceError *oss.ServiceError
	if errors.As(err, &serviceError) {
		return fmt.Errorf("operation=%s category=service status=%d code=%s request_id=%s", operation, serviceError.StatusCode, safeDownloadToken(serviceError.Code), safeDownloadToken(serviceError.RequestID))
	}
	return fmt.Errorf("operation=%s category=transport", operation)
}

func safeDownloadToken(value string) string {
	if value == "" {
		return "none"
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z') && !(char >= 'A' && char <= 'Z') && !(char >= '0' && char <= '9') && char != '.' && char != '_' && char != '-' {
			return "redacted"
		}
	}
	return value
}
