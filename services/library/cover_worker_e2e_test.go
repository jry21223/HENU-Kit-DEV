package library_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	library "henukit.dev/library"
	"henukit.dev/library/internal/coverworker"
)

type e2eNonceRedis struct {
	redis.UniversalClient
	mu   sync.Mutex
	seen map[string]struct{}
}

func (m *e2eNonceRedis) SetNX(_ context.Context, key string, _ any, _ time.Duration) *redis.BoolCmd {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.seen == nil {
		m.seen = make(map[string]struct{})
	}
	if _, ok := m.seen[key]; ok {
		return redis.NewBoolResult(false, nil)
	}
	m.seen[key] = struct{}{}
	return redis.NewBoolResult(true, nil)
}

type e2eOSSStore struct {
	mu          sync.Mutex
	serverURL   string
	sources     map[string][]byte
	sourceVer   map[string]string
	sourceSHA   map[string]string
	staged      map[string][]byte
	stagedVer   map[string]string
	formal      map[string]library.FormalCoverObject
	formalBytes map[string][]byte
}

func newE2EOSSStore() *e2eOSSStore {
	return &e2eOSSStore{
		sources:     make(map[string][]byte),
		sourceVer:   make(map[string]string),
		sourceSHA:   make(map[string]string),
		staged:      make(map[string][]byte),
		stagedVer:   make(map[string]string),
		formal:      make(map[string]library.FormalCoverObject),
		formalBytes: make(map[string][]byte),
	}
}

func (s *e2eOSSStore) Head(_ context.Context, key, versionID string) (library.DownloadObjectState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.sources[key]
	if !ok || s.sourceVer[key] != versionID {
		return library.DownloadObjectState{}, false, nil
	}
	return library.DownloadObjectState{
		Bytes:      int64(len(data)),
		SHA256:     s.sourceSHA[key],
		Encryption: "AES256",
		VersionID:  versionID,
	}, true, nil
}

func (s *e2eOSSStore) AnonymousDenied(_ context.Context, _, _ string) error { return nil }

func (s *e2eOSSStore) PresignGet(_ context.Context, key, versionID, _ string, ttl time.Duration) (library.SignedDownload, error) {
	return library.SignedDownload{
		URL:       s.serverURL + "/get?key=" + key + "&ver=" + versionID,
		ExpiresAt: time.Now().UTC().Add(ttl),
	}, nil
}

func (s *e2eOSSStore) PresignCoverSourceGet(ctx context.Context, key, versionID string, ttl time.Duration) (library.SignedDownload, error) {
	return s.PresignGet(ctx, key, versionID, "", ttl)
}

func (s *e2eOSSStore) PresignCoverStagingPut(_ context.Context, key, contentType string, ttl time.Duration) (library.SignedUpload, error) {
	return library.SignedUpload{
		URL:    s.serverURL + "/put?key=" + key,
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type":                 contentType,
			"x-oss-server-side-encryption": "AES256",
		},
		ExpiresAt: time.Now().UTC().Add(ttl),
	}, nil
}

func (s *e2eOSSStore) HeadCoverStaging(_ context.Context, key, versionID string) (library.StagedObjectHead, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.staged[key]
	if !ok {
		return library.StagedObjectHead{}, false, nil
	}
	if versionID != "" && s.stagedVer[key] != versionID {
		return library.StagedObjectHead{}, false, nil
	}
	return library.StagedObjectHead{
		ContentLength: int64(len(data)),
		VersionID:     s.stagedVer[key],
	}, true, nil
}

func (s *e2eOSSStore) OpenCoverStaging(_ context.Context, key, versionID string) (io.ReadCloser, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.staged[key]
	if !ok {
		return nil, "", false, nil
	}
	if versionID != "" && s.stagedVer[key] != versionID {
		return nil, "", false, nil
	}
	return io.NopCloser(bytes.NewReader(data)), s.stagedVer[key], true, nil
}

func (s *e2eOSSStore) PutFormalCover(_ context.Context, key, _ string, body []byte, sha256Hex string) (library.FormalCoverObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	obj := library.FormalCoverObject{
		Key:       key,
		VersionID: "formal-ver-1",
		SHA256:    sha256Hex,
		Bytes:     len(body),
	}
	s.formal[key] = obj
	s.formalBytes[key] = append([]byte(nil), body...)
	return obj, nil
}

type staticWebPRenderer struct {
	webp []byte
}

func (r staticWebPRenderer) CheckTools(_ context.Context) error { return nil }
func (r staticWebPRenderer) RenderPDFCover(_ context.Context, _ string, _, _ int) ([]byte, error) {
	return r.webp, nil
}

func buildValidVP8Cover(width, height int) []byte {
	vp8 := make([]byte, 16)
	vp8[3] = 0x9d
	vp8[4] = 0x01
	vp8[5] = 0x2a
	binary.LittleEndian.PutUint16(vp8[6:8], uint16(width)&0x3fff)
	binary.LittleEndian.PutUint16(vp8[8:10], uint16(height)&0x3fff)
	riffSize := uint32(4 + 8 + len(vp8))
	out := make([]byte, 8+riffSize)
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], riffSize)
	copy(out[8:12], "WEBP")
	copy(out[12:16], "VP8 ")
	binary.LittleEndian.PutUint32(out[16:20], uint32(len(vp8)))
	copy(out[20:], vp8)
	return out
}

func TestCoverWorkerWithRealLibraryHTTPProtocol(t *testing.T) {
	nodeID := uuid.NewString()
	processID := uuid.NewString()
	hbToken := strings.Repeat("b", 32)
	eligToken := strings.Repeat("e", 32)
	workerSecret := strings.Repeat("w", 32)
	consoleSecret := strings.Repeat("c", 32)
	downloadSecret := strings.Repeat("d", 32)

	// Fake Platform Core enforcing strict separation between heartbeat & eligibility tokens.
	var coreMu sync.Mutex
	nodeOnline := false
	coreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/internal/platform-nodes/"+nodeID+"/heartbeat":
			if r.Header.Get("Authorization") != "Bearer "+hbToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			coreMu.Lock()
			nodeOnline = true
			coreMu.Unlock()
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"data":{"accepted":true},"request_id":"req_hb"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/internal/platform-nodes/"+nodeID+"/eligibility":
			if r.Header.Get("Authorization") != "Bearer "+eligToken {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			coreMu.Lock()
			online := nodeOnline
			coreMu.Unlock()
			reason := "unknown"
			if online {
				reason = "online"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"eligible": online,
					"revoked":  false,
					"reason":   reason,
				},
				"request_id": "req_el",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer coreSrv.Close()

	// Real OSS HTTP stub backing e2eOSSStore.
	ossStore := newE2EOSSStore()
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.URL.Query().Get("key")
		switch r.URL.Path {
		case "/get":
			ossStore.mu.Lock()
			data, ok := ossStore.sources[key]
			ossStore.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case "/put":
			if r.Header.Get("x-oss-server-side-encryption") != "AES256" || r.Header.Get("Content-Type") != "image/webp" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			data, _ := io.ReadAll(r.Body)
			ossStore.mu.Lock()
			ossStore.staged[key] = data
			ossStore.stagedVer[key] = "staged-v1"
			ossStore.mu.Unlock()
			w.Header().Set("x-oss-version-id", "staged-v1")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ossSrv.Close()
	ossStore.serverURL = ossSrv.URL

	// Prepare one published PDF source object.
	pdfBytes := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
	pdfSum := sha256.Sum256(pdfBytes)
	pdfSHA := hex.EncodeToString(pdfSum[:])
	matID := uuid.New()
	releaseID := strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16)
	objKey := "releases/" + releaseID + "/receipts/" + strings.Repeat("c", 64) + "/objects/" + pdfSHA + "/course/sample.pdf"
	ossStore.sources[objKey] = pdfBytes
	ossStore.sourceVer[objKey] = "src-v1"
	ossStore.sourceSHA[objKey] = pdfSHA

	store := library.NewInMemoryCoverTaskStoreForTest(matID, releaseID, "sample.pdf", objKey, "src-v1", pdfSHA, int64(len(pdfBytes)))

	handler, err := library.New(library.Config{
		Database:            new(pgxpool.Pool),
		Redis:               &e2eNonceRedis{},
		ClientID:            "console-gateway",
		Keys:                map[string]string{"ck1": consoleSecret},
		DownloadClientID:    "portal-gateway",
		DownloadKeys:        map[string]string{"dk1": downloadSecret},
		DownloadStore:       ossStore,
		CoverStore:          ossStore,
		CoverTaskStore:      store,
		CoverWorkerClientID: "wsl-cover-worker",
		CoverWorkerKeys:     map[string]string{"wk1": workerSecret},
		NodeEligibility: &library.PlatformCoreNodeChecker{
			BaseURL:    coreSrv.URL,
			HTTPClient: coreSrv.Client(),
			AuthToken:  eligToken,
		},
	})
	if err != nil {
		t.Fatalf("library.New: %v", err)
	}
	libSrv := httptest.NewServer(handler)
	defer libSrv.Close()

	// Console registers the missing cover task.
	regBody, _ := json.Marshal(map[string]any{"material_id": matID.String()})
	regReq := signServiceReq(t, http.MethodPost, libSrv.URL+"/api/v1/cover-tasks", "console-gateway", "ck1", consoleSecret, regBody)
	regReq.Header.Set("X-Actor-User-Id", uuid.NewString())
	regReq.Header.Set("X-Scope-Kind", "product")
	regReq.Header.Set("X-Product-Code", "library")
	regReq.Header.Set("X-Permission-Code", "library.manage")
	regResp, err := libSrv.Client().Do(regReq)
	if err != nil || regResp.StatusCode != http.StatusCreated {
		t.Fatalf("register cover task failed: status=%v err=%v", regResp, err)
	}
	_ = regResp.Body.Close()

	cfg := coverworker.Config{
		NodeID:            nodeID,
		NodeName:          "jerry-wsl",
		ProcessID:         processID,
		ProcessName:       "cover-render",
		Version:           "cover-worker-test",
		Source:            "wsl-cover-worker",
		SlotsTotal:        1,
		PlatformCoreURL:   coreSrv.URL,
		HeartbeatToken:    hbToken,
		LibraryURL:        libSrv.URL,
		ClientID:          "wsl-cover-worker",
		KeyID:             "wk1",
		Secret:            workerSecret,
		HeartbeatInterval: 3 * time.Second,
		PollInterval:      1 * time.Second,
		LeaseSeconds:      30,
		RenderTimeout:     10 * time.Second,
		MaxSourceBytes:    10 << 20,
		MaxWidth:          640,
		WebPQuality:       84,
	}
	client := coverworker.NewClient(cfg, libSrv.Client(), ossSrv.Client(), nil)
	webpBytes := buildValidVP8Cover(640, 900)
	worker, err := coverworker.NewWorker(cfg, client, staticWebPRenderer{webp: webpBytes}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("coverworker.NewWorker: %v", err)
	}

	// Before first heartbeat, Library must reject claim-next because node is not online.
	if _, err := worker.ProcessOnce(context.Background()); err != coverworker.ErrNodeIneligible {
		t.Fatalf("pre-heartbeat ProcessOnce err = %v, want ErrNodeIneligible", err)
	}

	// Send narrow-privilege heartbeat -> node becomes online -> worker claims, renders, stages, commits!
	if err := client.SendHeartbeat(context.Background(), 0); err != nil {
		t.Fatalf("SendHeartbeat: %v", err)
	}
	processed, err := worker.ProcessOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("post-heartbeat ProcessOnce got processed=%v err=%v", processed, err)
	}

	// Verify formal immutable cover was promoted under covers/rendered/v1/...
	ossStore.mu.Lock()
	formalCount := len(ossStore.formal)
	var promotedKey string
	for k := range ossStore.formal {
		promotedKey = k
	}
	ossStore.mu.Unlock()
	if formalCount != 1 || !strings.HasPrefix(promotedKey, "covers/rendered/v1/"+pdfSHA+"/") {
		t.Fatalf("expected 1 promoted cover under covers/rendered/v1/%s/, got count=%d key=%q", pdfSHA, formalCount, promotedKey)
	}

	// Verify cover_url is now registered on library_material_covers.
	coverURL, found, err := store.LookupActiveMaterialCover(context.Background(), matID)
	if err != nil || !found || !strings.HasSuffix(coverURL, "/"+promotedKey) {
		t.Fatalf("LookupActiveMaterialCover got (%q, %v, %v), want suffix /%s", coverURL, found, err, promotedKey)
	}
}

func signServiceReq(t *testing.T, method, rawURL, clientID, keyID, secret string, body []byte) *http.Request {
	t.Helper()
	var nonceBytes [24]byte
	if _, err := rand.Read(nonceBytes[:]); err != nil {
		t.Fatal(err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes[:])
	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	sum := sha256.Sum256(body)
	req, err := http.NewRequest(method, rawURL, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	canonical := strings.Join([]string{method, req.URL.RequestURI(), ts, nonce, hex.EncodeToString(sum[:])}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	req.SetBasicAuth(clientID, secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Service-Id", clientID)
	req.Header.Set("X-Key-Id", keyID)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", base64.RawURLEncoding.EncodeToString(mac.Sum(nil)))
	return req
}
