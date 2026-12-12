package library

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
)

const (
	submissionPendingPrefix    = "submissions/pending/"
	submissionUploadPresignTTL = 10 * time.Minute
	submissionReviewGrantTTL   = 60 * time.Second
	submissionIngestGrantTTL   = 5 * time.Minute
)

type SignedUpload struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

type StagedObjectHead struct {
	ContentLength int64
	VersionID     string
}

// SubmissionObjectStore isolates private OSS staging operations under
// submissions/pending/ so ADR-0031's download-only public material store
// remains strictly separated from student upload staging.
type SubmissionObjectStore interface {
	PresignSubmissionPut(ctx context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error)
	HeadSubmissionObject(ctx context.Context, key, versionID string) (StagedObjectHead, bool, error)
	OpenSubmissionObject(ctx context.Context, key string) (io.ReadCloser, string, bool, error)
	PresignSubmissionGet(ctx context.Context, key, versionID, contentDisposition string, ttl time.Duration) (SignedDownload, error)
}

func validSubmissionObjectKey(key string) bool {
	if !validOSSObjectKey(key) || !strings.HasPrefix(key, submissionPendingPrefix) || len(key) <= len(submissionPendingPrefix) {
		return false
	}
	for _, seg := range strings.Split(key[len(submissionPendingPrefix):], "/") {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, `\`) {
			return false
		}
	}
	return true
}

func (s *AliyunDownloadStore) PresignSubmissionPut(ctx context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error) {
	if s.readOnlyAccessKey {
		return SignedUpload{}, ErrSubmissionStagingUnavailable
	}
	if !validSubmissionObjectKey(key) || strings.TrimSpace(contentType) == "" || ttl <= 0 || ttl > submissionUploadPresignTTL {
		return SignedUpload{}, errors.New("submission upload presign parameters are invalid")
	}
	result, err := s.publicClient.Presign(ctx, &oss.PutObjectRequest{
		Bucket:               oss.Ptr(s.bucket),
		Key:                  oss.Ptr(key),
		ContentType:          oss.Ptr(contentType),
		ServerSideEncryption: oss.Ptr("AES256"),
	}, oss.PresignExpires(ttl))
	if err != nil {
		return SignedUpload{}, safeDownloadOSSFailure("presign_put_submission", err)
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

func (s *AliyunDownloadStore) HeadSubmissionObject(ctx context.Context, key, versionID string) (StagedObjectHead, bool, error) {
	if s.readOnlyAccessKey {
		return StagedObjectHead{}, false, ErrSubmissionStagingUnavailable
	}
	if !validSubmissionObjectKey(key) {
		return StagedObjectHead{}, false, errors.New("submission object key is invalid")
	}
	req := &oss.HeadObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	}
	if versionID != "" {
		if !safeObjectVersionID(versionID) {
			return StagedObjectHead{}, false, errors.New("submission object version id is invalid")
		}
		req.VersionId = oss.Ptr(versionID)
	}
	result, err := s.internalClient.HeadObject(ctx, req)
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return StagedObjectHead{}, false, nil
		}
		return StagedObjectHead{}, false, safeDownloadOSSFailure("head_submission_object", err)
	}
	return StagedObjectHead{
		ContentLength: result.ContentLength,
		VersionID:     oss.ToString(result.VersionId),
	}, true, nil
}

func (s *AliyunDownloadStore) OpenSubmissionObject(ctx context.Context, key string) (io.ReadCloser, string, bool, error) {
	if s.readOnlyAccessKey {
		return nil, "", false, ErrSubmissionStagingUnavailable
	}
	if !validSubmissionObjectKey(key) {
		return nil, "", false, errors.New("submission object key is invalid")
	}
	result, err := s.internalClient.GetObject(ctx, &oss.GetObjectRequest{
		Bucket: oss.Ptr(s.bucket),
		Key:    oss.Ptr(key),
	})
	if err != nil {
		if isDownloadObjectNotFound(err) {
			return nil, "", false, nil
		}
		return nil, "", false, safeDownloadOSSFailure("get_submission_object", err)
	}
	return result.Body, oss.ToString(result.VersionId), true, nil
}

func (s *AliyunDownloadStore) PresignSubmissionGet(ctx context.Context, key, versionID, contentDisposition string, ttl time.Duration) (SignedDownload, error) {
	if s.readOnlyAccessKey {
		return SignedDownload{}, ErrSubmissionStagingUnavailable
	}
	if !validSubmissionObjectKey(key) || !safeObjectVersionID(versionID) || ttl <= 0 || ttl > submissionIngestGrantTTL {
		return SignedDownload{}, errors.New("submission download presign parameters are invalid")
	}
	req := &oss.GetObjectRequest{
		Bucket:               oss.Ptr(s.bucket),
		Key:                  oss.Ptr(key),
		VersionId:            oss.Ptr(versionID),
		ResponseCacheControl: oss.Ptr("private, no-store"),
	}
	if strings.TrimSpace(contentDisposition) != "" {
		req.ResponseContentDisposition = oss.Ptr(contentDisposition)
	}
	result, err := s.publicClient.Presign(ctx, req, oss.PresignExpires(ttl))
	if err != nil {
		return SignedDownload{}, safeDownloadOSSFailure("presign_get_submission", err)
	}
	if result.Method != http.MethodGet {
		return SignedDownload{}, errors.New("OSS presign returned an invalid download method")
	}
	return SignedDownload{URL: result.URL, ExpiresAt: result.Expiration.UTC()}, nil
}
