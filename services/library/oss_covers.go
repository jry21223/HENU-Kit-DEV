package library

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
)

const (
	coverStagingPrefix       = "cover-staging/"
	coverFormalPrefix        = "covers/rendered/"
	coverSourceGrantTTL      = 55 * time.Second
	coverStagingPutTTL       = 2 * time.Minute
	defaultCoverStagingTTL   = 15 * time.Minute
	minCoverStagingTTL       = 1 * time.Minute
	maxCoverStagingTTL       = 24 * time.Hour
	defaultStagingCleanLimit = 100
	maxStagingCleanLimit     = 200
)

type FormalCoverObject struct {
	Key       string
	VersionID string
	SHA256    string
	Bytes     int
}

type StagedCoverObjectInfo struct {
	Key          string
	LastModified time.Time
	Size         int64
}

// CoverStagingObjectCleaner lists and removes expired orphaned staging objects
// strictly under cover-staging/. It never touches covers/ or releases/.
type CoverStagingObjectCleaner interface {
	ListCoverStaging(ctx context.Context, limit int) ([]StagedCoverObjectInfo, error)
	DeleteCoverStaging(ctx context.Context, key string) error
}

// CoverObjectStore isolates short-lived node staging uploads under cover-staging/
// from cloud-owned immutable formal covers under covers/rendered/ and read-only
// exact-version source reads under releases/.
type CoverObjectStore interface {
	PresignCoverSourceGet(ctx context.Context, key, versionID string, ttl time.Duration) (SignedDownload, error)
	PresignCoverStagingPut(ctx context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error)
	HeadCoverStaging(ctx context.Context, key, versionID string) (StagedObjectHead, bool, error)
	OpenCoverStaging(ctx context.Context, key, versionID string) (io.ReadCloser, string, bool, error)
	PutFormalCover(ctx context.Context, key, contentType string, body []byte, sha256Hex string) (FormalCoverObject, error)
}

func validCoverSourceObjectKey(key string) bool {
	if !validOSSObjectKey(key) || !strings.HasPrefix(key, "releases/") || len(key) <= len("releases/") {
		return false
	}
	for _, seg := range strings.Split(key[len("releases/"):], "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, `\`) {
			return false
		}
	}
	return true
}

func validCoverStagingObjectKey(key string) bool {
	if !validOSSObjectKey(key) || !strings.HasPrefix(key, coverStagingPrefix) || len(key) <= len(coverStagingPrefix) {
		return false
	}
	if strings.Contains(key, "releases/") || strings.Contains(key, "covers/") || strings.Contains(key, "submissions/") {
		return false
	}
	for _, seg := range strings.Split(key[len(coverStagingPrefix):], "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, `\`) {
			return false
		}
	}
	cleaned := path.Clean(key)
	if cleaned != key {
		return false
	}
	return strings.EqualFold(path.Ext(cleaned), ".webp")
}

func validFormalCoverObjectKey(key string) bool {
	if !strings.HasPrefix(key, coverFormalPrefix) {
		return false
	}
	cleaned, ok := validateCoverObjectKey(key)
	if !ok || cleaned != key {
		return false
	}
	return strings.EqualFold(path.Ext(cleaned), ".webp")
}

func (s *AliyunWriteStore) PresignCoverSourceGet(ctx context.Context, key, versionID string, ttl time.Duration) (SignedDownload, error) {
	if !validCoverSourceObjectKey(key) || !safeObjectVersionID(versionID) || ttl <= 0 || ttl > time.Minute {
		return SignedDownload{}, errors.New("cover source presign parameters are invalid")
	}
	return s.source.PresignGet(ctx, key, versionID, "", ttl)
}

func (s *AliyunWriteStore) PresignCoverStagingPut(ctx context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error) {
	if !validCoverStagingObjectKey(key) || contentType != "image/webp" || ttl <= 0 || ttl > coverStagingPutTTL {
		return SignedUpload{}, errors.New("cover staging upload presign parameters are invalid")
	}
	result, err := s.publicClient.Presign(ctx, &oss.PutObjectRequest{
		Bucket:               oss.Ptr(s.bucket),
		Key:                  oss.Ptr(key),
		ContentType:          oss.Ptr(contentType),
		ServerSideEncryption: oss.Ptr("AES256"),
	}, oss.PresignExpires(ttl))
	if err != nil {
		return SignedUpload{}, safeDownloadOSSFailure("presign_put_cover_staging", err)
	}
	if result.Method != http.MethodPut {
		return SignedUpload{}, errors.New("OSS presign returned an invalid upload method")
	}
	headers := map[string]string{
		"Content-Type":                 contentType,
		"x-oss-server-side-encryption": "AES256",
	}
	lowerToCanonical := map[string]string{
		"content-type":                 "Content-Type",
		"x-oss-server-side-encryption": "x-oss-server-side-encryption",
	}
	signedKeys := make([]string, 0, len(result.SignedHeaders))
	for k := range result.SignedHeaders {
		signedKeys = append(signedKeys, k)
	}
	sort.Strings(signedKeys)
	for _, k := range signedKeys {
		v := result.SignedHeaders[k]
		trimmedKey := strings.TrimSpace(k)
		if trimmedKey == "" || strings.TrimSpace(v) == "" {
			continue
		}
		lowerKey := strings.ToLower(trimmedKey)
		canonicalKey, ok := lowerToCanonical[lowerKey]
		if !ok {
			canonicalKey = trimmedKey
			lowerToCanonical[lowerKey] = canonicalKey
		}
		headers[canonicalKey] = v
	}
	return SignedUpload{
		URL:       result.URL,
		Method:    http.MethodPut,
		Headers:   headers,
		ExpiresAt: result.Expiration.UTC(),
	}, nil
}

func (s *AliyunWriteStore) HeadCoverStaging(ctx context.Context, key, versionID string) (StagedObjectHead, bool, error) {
	if !validCoverStagingObjectKey(key) {
		return StagedObjectHead{}, false, errors.New("cover staging object key is invalid")
	}
	req := &oss.HeadObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	}
	if versionID != "" {
		if !safeObjectVersionID(versionID) {
			return StagedObjectHead{}, false, errors.New("cover staging object version id is invalid")
		}
		req.VersionId = oss.Ptr(versionID)
	}
	result, err := s.internalClient.HeadObject(ctx, req)
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return StagedObjectHead{}, false, nil
		}
		return StagedObjectHead{}, false, safeDownloadOSSFailure("head_cover_staging", err)
	}
	return StagedObjectHead{
		ContentLength: result.ContentLength,
		VersionID:     oss.ToString(result.VersionId),
	}, true, nil
}

func (s *AliyunWriteStore) OpenCoverStaging(ctx context.Context, key, versionID string) (io.ReadCloser, string, bool, error) {
	if !validCoverStagingObjectKey(key) {
		return nil, "", false, errors.New("cover staging object key is invalid")
	}
	req := &oss.GetObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	}
	if versionID != "" {
		if !safeObjectVersionID(versionID) {
			return nil, "", false, errors.New("cover staging object version id is invalid")
		}
		req.VersionId = oss.Ptr(versionID)
	}
	result, err := s.internalClient.GetObject(ctx, req)
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return nil, "", false, nil
		}
		return nil, "", false, safeDownloadOSSFailure("get_cover_staging", err)
	}
	return result.Body, oss.ToString(result.VersionId), true, nil
}

func (s *AliyunWriteStore) PutFormalCover(ctx context.Context, key, contentType string, body []byte, sha256Hex string) (FormalCoverObject, error) {
	if !validFormalCoverObjectKey(key) || contentType != "image/webp" || len(body) == 0 || len(body) > MaxCoverBytes || !digestPattern.MatchString(sha256Hex) {
		return FormalCoverObject{}, errors.New("formal cover object parameters are invalid")
	}
	result, err := s.internalClient.PutObject(ctx, &oss.PutObjectRequest{
		Bucket:               oss.Ptr(s.bucket),
		Key:                  oss.Ptr(key),
		Body:                 bytes.NewReader(body),
		ContentType:          oss.Ptr(contentType),
		CacheControl:         oss.Ptr("private, no-store"),
		ServerSideEncryption: oss.Ptr("AES256"),
		ForbidOverwrite:      oss.Ptr("true"),
		Metadata:             map[string]string{"sha256": sha256Hex},
	})
	if err != nil {
		var serviceErr *oss.ServiceError
		if errors.As(err, &serviceErr) && serviceErr.Code == "FileAlreadyExists" {
			headRes, headErr := s.internalClient.HeadObject(ctx, &oss.HeadObjectRequest{
				Bucket: oss.Ptr(s.bucket),
				Key:    oss.Ptr(key),
			})
			if headErr == nil && headRes.Metadata["sha256"] == sha256Hex && headRes.ContentLength == int64(len(body)) {
				return FormalCoverObject{
					Key:       key,
					VersionID: oss.ToString(headRes.VersionId),
					SHA256:    sha256Hex,
					Bytes:     len(body),
				}, nil
			}
		}
		return FormalCoverObject{}, safeDownloadOSSFailure("put_formal_cover", err)
	}
	return FormalCoverObject{
		Key:       key,
		VersionID: oss.ToString(result.VersionId),
		SHA256:    sha256Hex,
		Bytes:     len(body),
	}, nil
}

func (s *AliyunWriteStore) ListCoverStaging(ctx context.Context, limit int) ([]StagedCoverObjectInfo, error) {
	if limit <= 0 {
		limit = defaultStagingCleanLimit
	}
	if limit > maxStagingCleanLimit {
		limit = maxStagingCleanLimit
	}
	result, err := s.internalClient.ListObjectsV2(ctx, &oss.ListObjectsV2Request{
		Bucket:  oss.Ptr(s.bucket),
		Prefix:  oss.Ptr(coverStagingPrefix),
		MaxKeys: int32(limit),
	})
	if err != nil {
		return nil, safeDownloadOSSFailure("list_cover_staging", err)
	}
	items := make([]StagedCoverObjectInfo, 0, len(result.Contents))
	for _, entry := range result.Contents {
		key := oss.ToString(entry.Key)
		if !validCoverStagingObjectKey(key) {
			continue
		}
		var modified time.Time
		if entry.LastModified != nil {
			modified = entry.LastModified.UTC()
		}
		items = append(items, StagedCoverObjectInfo{
			Key:          key,
			LastModified: modified,
			Size:         entry.Size,
		})
	}
	return items, nil
}

func (s *AliyunWriteStore) DeleteCoverStaging(ctx context.Context, key string) error {
	if !validCoverStagingObjectKey(key) {
		return errors.New("cover staging delete key is invalid")
	}
	_, err := s.internalClient.DeleteObject(ctx, &oss.DeleteObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	})
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return nil
		}
		return safeDownloadOSSFailure("delete_cover_staging", err)
	}
	return nil
}

// Only the write store implements submission and cover mutation interfaces.
// Original material reads always use the download identity.
type AliyunWriteStore struct {
	*AliyunDownloadStore
	source *AliyunDownloadStore
}

func NewAliyunWriteStore(config DownloadOSSConfig, source *AliyunDownloadStore) (*AliyunWriteStore, error) {
	client, err := NewAliyunDownloadStore(config)
	if err != nil {
		return nil, err
	}
	if source == nil || (client.staticID != "" && client.staticID == source.staticID) {
		return nil, errors.New("OSS writes require an identity separate from the static download key")
	}
	return &AliyunWriteStore{AliyunDownloadStore: client, source: source}, nil
}
