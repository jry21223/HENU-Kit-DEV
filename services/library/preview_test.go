package library

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakePreviewRecordStore struct {
	CoverTaskStore
	snapshots        map[uuid.UUID]publicMaterialSnapshot
	downloadRecorded int
}

func (s *fakePreviewRecordStore) LookupActiveMaterial(_ context.Context, id uuid.UUID) (publicMaterialSnapshot, bool, error) {
	snap, ok := s.snapshots[id]
	return snap, ok, nil
}

func (s *fakePreviewRecordStore) RecordPublicDownloadStart(_ context.Context, _ uuid.UUID, _ publicMaterialSnapshot, _, _ time.Time, _ string) (bool, error) {
	s.downloadRecorded++
	return true, nil
}

type fakePreviewObjectStore struct {
	headState      DownloadObjectState
	headFound      bool
	headErr        error
	anonErr        error
	presignURL     string
	presignExpires time.Time
	presignErr     error
	lastDisp       string
	lastKey        string
	lastVersion    string
}

func (f *fakePreviewObjectStore) Head(_ context.Context, key, versionID string) (DownloadObjectState, bool, error) {
	f.lastKey = key
	f.lastVersion = versionID
	return f.headState, f.headFound, f.headErr
}

func (f *fakePreviewObjectStore) AnonymousDenied(_ context.Context, _, _ string) error {
	return f.anonErr
}

func (f *fakePreviewObjectStore) PresignGet(_ context.Context, key, versionID, contentDisposition string, ttl time.Duration) (SignedDownload, error) {
	f.lastKey = key
	f.lastVersion = versionID
	f.lastDisp = contentDisposition
	if f.presignErr != nil {
		return SignedDownload{}, f.presignErr
	}
	if f.presignURL != "" {
		return SignedDownload{URL: f.presignURL, ExpiresAt: f.presignExpires}, nil
	}
	now := time.Unix(1700000000, 0).UTC()
	q := url.Values{
		"versionId":                    {versionID},
		"response-cache-control":       {"private, no-store"},
		"response-content-disposition": {contentDisposition},
		"x-oss-signature-version":      {"OSS4-HMAC-SHA256"},
		"x-oss-signature":              {"sig123"},
		"x-oss-security-token":         {"tok123"},
		"x-oss-credential":             {"cred123"},
		"x-oss-date":                   {now.Format("20060102T150405Z")},
		"x-oss-expires":                {"55"},
	}
	return SignedDownload{
		URL:       "https://" + publicOSSHost + "/" + key + "?" + q.Encode(),
		ExpiresAt: now.Add(ttl),
	}, nil
}

func TestPublicMaterialPreviewGrant(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	releaseID := "0123456789abcdef0123456789abcdef01234567-0123456789abcdef"
	receiptSHA := strings.Repeat("a", 64)
	fileSHA := strings.Repeat("b", 64)

	pdfID := uuid.New()
	docxID := uuid.New()
	htmlID := uuid.New()

	pdfKey := "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + fileSHA + "/lecture.pdf"
	docxKey := "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + fileSHA + "/notes.docx"
	htmlKey := "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + fileSHA + "/evil.html"

	store := &fakePreviewRecordStore{
		snapshots: map[uuid.UUID]publicMaterialSnapshot{
			pdfID: {
				MaterialID:      pdfID,
				ReleaseID:       releaseID,
				ReceiptSHA256:   receiptSHA,
				FileName:        "lecture.pdf",
				ObjectKey:       pdfKey,
				ObjectVersionID: "v-pdf-1",
				SHA256:          fileSHA,
				ByteSize:        4096,
			},
			docxID: {
				MaterialID:      docxID,
				ReleaseID:       releaseID,
				ReceiptSHA256:   receiptSHA,
				FileName:        "notes.docx",
				ObjectKey:       docxKey,
				ObjectVersionID: "v-docx-1",
				SHA256:          fileSHA,
				ByteSize:        2048,
			},
			htmlID: {
				MaterialID:      htmlID,
				ReleaseID:       releaseID,
				ReceiptSHA256:   receiptSHA,
				FileName:        "evil.html",
				ObjectKey:       htmlKey,
				ObjectVersionID: "v-html-1",
				SHA256:          fileSHA,
				ByteSize:        1024,
			},
		},
	}

	objStore := &fakePreviewObjectStore{
		headFound: true,
		headState: DownloadObjectState{
			Bytes:      4096,
			SHA256:     fileSHA,
			Encryption: "AES256",
			VersionID:  "v-pdf-1",
		},
	}

	svc := &service{
		downloadStore: objStore,
		coverTasks:    store,
		now:           func() time.Time { return now },
	}

	call := func(target string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, strings.NewReader(body))
		req = req.WithContext(context.WithValue(req.Context(), requestIDKey, "req_preview_test"))
		// Extract path parameter matching chi/net/http PathValue.
		trimmed := strings.TrimPrefix(req.URL.Path, "/api/v1/public-materials/")
		idPart := strings.TrimSuffix(trimmed, "/preview-grant")
		req.SetPathValue("material_id", idPart)
		rec := httptest.NewRecorder()
		svc.publicMaterialPreviewGrant(rec, req)
		return rec
	}

	t.Run("PDF succeeds with inline grant and does not record download start", func(t *testing.T) {
		res := call("/api/v1/public-materials/"+pdfID.String()+"/preview-grant", "")
		if res.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", res.Code, res.Body.String())
		}
		if res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("unexpected headers: %+v", res.Header())
		}
		var env struct {
			Data struct {
				Method      string `json:"method"`
				Location    string `json:"location"`
				ExpiresAt   string `json:"expires_at"`
				FileName    string `json:"file_name"`
				ContentType string `json:"content_type"`
				ByteSize    int64  `json:"byte_size"`
				SHA256      string `json:"sha256"`
			} `json:"data"`
			RequestID string `json:"request_id"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if env.Data.Method != http.MethodGet || env.Data.ContentType != "application/pdf" || env.Data.FileName != "lecture.pdf" || env.Data.ByteSize != 4096 || env.Data.SHA256 != fileSHA {
			t.Fatalf("unexpected grant payload: %+v", env.Data)
		}
		if !strings.HasPrefix(objStore.lastDisp, "inline") {
			t.Fatalf("expected inline disposition, got %q", objStore.lastDisp)
		}
		if store.downloadRecorded != 0 {
			t.Fatalf("preview recorded %d download starts, want 0", store.downloadRecorded)
		}
	})

	t.Run("non-PDF DOCX and HTML fail closed with 415", func(t *testing.T) {
		for _, id := range []uuid.UUID{docxID, htmlID} {
			res := call("/api/v1/public-materials/"+id.String()+"/preview-grant", "")
			if res.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("id %s status = %d, want 415; body = %s", id, res.Code, res.Body.String())
			}
			if !strings.Contains(res.Body.String(), "PREVIEW_FORMAT_UNSUPPORTED") {
				t.Fatalf("missing PREVIEW_FORMAT_UNSUPPORTED in %s", res.Body.String())
			}
		}
	})

	t.Run("unknown or malformed material ID returns 404", func(t *testing.T) {
		for _, id := range []string{uuid.New().String(), "not-a-uuid"} {
			res := call("/api/v1/public-materials/"+id+"/preview-grant", "")
			if res.Code != http.StatusNotFound {
				t.Fatalf("id %s status = %d, want 404", id, res.Code)
			}
		}
	})

	t.Run("query string or body rejected with 400", func(t *testing.T) {
		if res := call("/api/v1/public-materials/"+pdfID.String()+"/preview-grant?foo=1", ""); res.Code != http.StatusBadRequest {
			t.Fatalf("query status = %d, want 400", res.Code)
		}
		if res := call("/api/v1/public-materials/"+pdfID.String()+"/preview-grant", "x"); res.Code != http.StatusBadRequest {
			t.Fatalf("body status = %d, want 400", res.Code)
		}
	})

	t.Run("private bucket check failure or digest mismatch fails closed with 503", func(t *testing.T) {
		objStore.anonErr = errors.New("bucket became public")
		defer func() { objStore.anonErr = nil }()
		res := call("/api/v1/public-materials/"+pdfID.String()+"/preview-grant", "")
		if res.Code != http.StatusServiceUnavailable {
			t.Fatalf("anon failure status = %d, want 503", res.Code)
		}
		objStore.anonErr = nil
		objStore.headState.SHA256 = strings.Repeat("c", 64)
		defer func() { objStore.headState.SHA256 = fileSHA }()
		res = call("/api/v1/public-materials/"+pdfID.String()+"/preview-grant", "")
		if res.Code != http.StatusServiceUnavailable {
			t.Fatalf("sha mismatch status = %d, want 503", res.Code)
		}
	})
}
