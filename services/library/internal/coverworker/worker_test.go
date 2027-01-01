package coverworker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	library "henukit.dev/library"
)

func buildValidTestVP8WebP(width, height int) []byte {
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

type stubRenderer struct {
	checkErr error
	data     []byte
	err      error
}

func (s *stubRenderer) CheckTools(_ context.Context) error { return s.checkErr }
func (s *stubRenderer) RenderPDFCover(_ context.Context, _ string, _, _ int) ([]byte, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.data, nil
}

func validTestConfig(coreURL, libURL string) Config {
	return Config{
		NodeID:            uuid.NewString(),
		NodeName:          "jerry-wsl-test",
		ProcessID:         uuid.NewString(),
		ProcessName:       "cover-render",
		Version:           "cover-worker-test",
		Source:            "wsl-cover-worker",
		SlotsTotal:        1,
		PlatformCoreURL:   coreURL,
		HeartbeatToken:    strings.Repeat("h", 32),
		LibraryURL:        libURL,
		ClientID:          "cover-worker-client",
		KeyID:             "wk1",
		Secret:            strings.Repeat("s", 32),
		HeartbeatInterval: 3 * time.Second,
		PollInterval:      1 * time.Second,
		LeaseSeconds:      30,
		RenderTimeout:     10 * time.Second,
		MaxSourceBytes:    10 << 20,
		MaxWidth:          640,
		WebPQuality:       84,
	}
}

func TestConfigValidateSecurityInvariants(t *testing.T) {
	cfg := validTestConfig("http://127.0.0.1:8081", "http://127.0.0.1:8095")
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid config failed: %v", err)
	}

	// Reject heartbeat token == library worker secret.
	overlap := cfg
	overlap.Secret = overlap.HeartbeatToken
	if err := overlap.Validate(); err == nil {
		t.Fatal("expected overlapping heartbeat token and worker secret to fail")
	}

	// Reject short secret.
	short := cfg
	short.Secret = "short"
	if err := short.Validate(); err == nil {
		t.Fatal("expected short secret to fail")
	}

	// Reject embedded credentials in URL.
	badURL := cfg
	badURL.LibraryURL = "http://user:pass@127.0.0.1:8095"
	if err := badURL.Validate(); err == nil {
		t.Fatal("expected URL with credentials to fail")
	}

	// Reject invalid node UUID.
	badNode := cfg
	badNode.NodeID = "not-a-uuid"
	if err := badNode.Validate(); err == nil {
		t.Fatal("expected invalid node UUID to fail")
	}
}

func TestWorkerEndToEndClaimRenderStageCommit(t *testing.T) {
	pdfBytes := []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
	pdfHash := sha256.Sum256(pdfBytes)
	pdfSHA := hex.EncodeToString(pdfHash[:])
	webpBytes := buildValidTestVP8WebP(640, 900)
	webpHash := sha256.Sum256(webpBytes)
	webpSHA := hex.EncodeToString(webpHash[:])

	var mu sync.Mutex
	heartbeats := 0
	busy := make(chan struct{}, 1)
	var lastSlotsUsed int
	var stagedBody []byte
	var stagedHeaders http.Header
	var committedReq CommitRequest
	taskClaimed := false

	// Fake OSS server (GET source PDF + PUT staging WebP).
	ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/source.pdf":
			select {
			case <-busy:
			case <-time.After(6 * time.Second):
				t.Error("no busy heartbeat during ProcessOnce")
			}
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write(pdfBytes)
		case r.Method == http.MethodPut && r.URL.Path == "/staging.webp":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			stagedBody = body
			stagedHeaders = r.Header.Clone()
			mu.Unlock()
			w.Header().Set("x-oss-version-id", "ver-stage-1")
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ossSrv.Close()

	// Fake Platform Core internal heartbeat endpoint.
	coreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/heartbeat") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("h", 32) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var payload struct {
			Process struct {
				Capability string `json:"capability"`
				SlotsUsed  int    `json:"slots_used"`
			} `json:"process"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Process.Capability != CapabilityCoverRender {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		if payload.Process.SlotsUsed == 1 {
			select {
			case busy <- struct{}{}:
			default:
			}
		}
		heartbeats++
		lastSlotsUsed = payload.Process.SlotsUsed
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"data":{"accepted":true},"request_id":"req_hb"}`))
	}))
	defer coreSrv.Close()

	taskID := uuid.NewString()
	leaseToken := "lease-token-at-least-32-characters-long"
	stagingKey := "cover-staging/" + taskID + "/attempt-1/" + pdfSHA + ".webp"

	// Fake Library internal cover worker endpoints.
	libSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Service-Id") != "cover-worker-client" || r.Header.Get("X-Signature") == "" || r.Header.Get("X-Node-Id") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/v1/internal/cover-tasks/claim-next":
			mu.Lock()
			already := taskClaimed
			taskClaimed = true
			mu.Unlock()
			if already {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": ClaimedTask{
					TaskID:          taskID,
					Attempt:         1,
					LeaseToken:      leaseToken,
					LeaseUntil:      time.Now().UTC().Add(time.Minute).Format(time.RFC3339),
					RouteGeneration: 1,
					SourceSHA256:    pdfSHA,
					RenderVersion:   "v1",
					SourceGrant: SourceGrant{
						Method:          http.MethodGet,
						Location:        ossSrv.URL + "/source.pdf",
						ExpiresAt:       time.Now().UTC().Add(time.Minute).Format(time.RFC3339),
						ObjectVersionID: "v-src-1",
						ByteSize:        int64(len(pdfBytes)),
					},
					StagingUpload: StagingUpload{
						ObjectKey: stagingKey,
						Method:    http.MethodPut,
						Location:  ossSrv.URL + "/staging.webp",
						Headers: map[string]string{
							"Content-Type":                 "image/webp",
							"x-oss-server-side-encryption": "AES256",
						},
						ExpiresAt: time.Now().UTC().Add(2 * time.Minute).Format(time.RFC3339),
					},
				},
				"request_id": "req_claim",
			})
		case "/api/v1/internal/cover-tasks/" + taskID + "/commit":
			var req CommitRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			committedReq = req
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": CommitReceipt{
					TaskID:        taskID,
					SourceSHA256:  pdfSHA,
					RenderVersion: "v1",
					Status:        "completed",
					Attempt:       1,
					OutcomeReason: "rendered",
					CoverSHA256:   webpSHA,
					CoverBytes:    len(webpBytes),
					CoverWidth:    640,
					CoverHeight:   900,
				},
				"request_id": "req_commit",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer libSrv.Close()

	cfg := validTestConfig(coreSrv.URL, libSrv.URL)
	client := NewClient(cfg, coreSrv.Client(), ossSrv.Client(), nil)
	worker, err := NewWorker(cfg, client, &stubRenderer{data: webpBytes}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("new worker: %v", err)
	}

	// Send initial heartbeat.
	if err := client.SendHeartbeat(context.Background(), 0); err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}

	// First ProcessOnce claims, downloads, renders, stages, and commits.
	processed, err := worker.ProcessOnce(context.Background())
	if err != nil || !processed {
		t.Fatalf("first ProcessOnce got processed=%v err=%v", processed, err)
	}

	// Second ProcessOnce observes 204 No Content.
	processed2, err := worker.ProcessOnce(context.Background())
	if err != nil || processed2 {
		t.Fatalf("second ProcessOnce got processed=%v err=%v, want false nil", processed2, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if heartbeats < 2 || lastSlotsUsed != 0 {
		t.Fatalf("expected >=2 heartbeats ending at slots_used=0, got count=%d last=%d", heartbeats, lastSlotsUsed)
	}
	if !bytes.Equal(stagedBody, webpBytes) {
		t.Fatalf("staged WebP mismatch: len=%d want %d", len(stagedBody), len(webpBytes))
	}
	if stagedHeaders.Get("x-oss-server-side-encryption") != "AES256" || stagedHeaders.Get("Content-Type") != "image/webp" {
		t.Fatalf("missing required staging headers: %+v", stagedHeaders)
	}
	if committedReq.Outcome != "rendered" || committedReq.CoverSHA256 != webpSHA || committedReq.StagingObjectKey != stagingKey || committedReq.StagingObjectVersionID != "ver-stage-1" {
		t.Fatalf("unexpected commit request: %+v", committedReq)
	}
}

func TestWorkerHandlesDigestMismatchAndBlankPage(t *testing.T) {
	pdfBytes := []byte("%PDF-1.4\n1 0 obj<<>>endobj\n%%EOF\n")
	pdfHash := sha256.Sum256(pdfBytes)
	pdfSHA := hex.EncodeToString(pdfHash[:])

	for _, tc := range []struct {
		name        string
		serveBytes  []byte
		shortGrant  bool
		renderErr   error
		wantOutcome string
		wantReason  string
	}{
		{
			name: "insufficient_staging_budget", serveBytes: pdfBytes, shortGrant: true, wantOutcome: "failed", wantReason: "worker_timeout",
		},
		{
			name:        "digest_mismatch",
			serveBytes:  []byte("%PDF-1.4\ntampered\n"),
			wantOutcome: "failed",
			wantReason:  "input_digest_mismatch",
		},
		{
			name:        "blank_first_page",
			serveBytes:  pdfBytes,
			renderErr:   ErrBlankFirstPage,
			wantOutcome: "skipped",
			wantReason:  "blank_first_page",
		},
		{
			name:        "corrupted_pdf",
			serveBytes:  pdfBytes,
			renderErr:   ErrCorruptedPDF,
			wantOutcome: "failed",
			wantReason:  "corrupted_pdf",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expires := time.Now().Add(2 * time.Minute)
			if tc.shortGrant {
				expires = time.Now().Add(10 * time.Second)
			}
			var gotCommit CommitRequest
			ossSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					t.Error("unexpected PUT")
				}
				_, _ = w.Write(tc.serveBytes)
			}))
			defer ossSrv.Close()

			coreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusAccepted)
			}))
			defer coreSrv.Close()

			taskID := uuid.NewString()
			libSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v1/internal/cover-tasks/claim-next":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"data": ClaimedTask{
							TaskID:          taskID,
							Attempt:         1,
							LeaseToken:      "lease-token-at-least-32-characters-long",
							LeaseUntil:      time.Now().UTC().Add(time.Minute).Format(time.RFC3339),
							RouteGeneration: 1,
							SourceSHA256:    pdfSHA,
							RenderVersion:   "v1",
							SourceGrant: SourceGrant{
								Method:   http.MethodGet,
								Location: ossSrv.URL + "/source.pdf",
								ByteSize: int64(len(pdfBytes)),
							},
							StagingUpload: StagingUpload{
								ExpiresAt: expires.Format(time.RFC3339),
								ObjectKey: "cover-staging/" + taskID + "/attempt-1/" + pdfSHA + ".webp",
								Method:    http.MethodPut,
								Location:  ossSrv.URL + "/staging.webp",
							},
						},
					})
				case "/api/v1/internal/cover-tasks/" + taskID + "/commit":
					_ = json.NewDecoder(r.Body).Decode(&gotCommit)
					_ = json.NewEncoder(w).Encode(map[string]any{
						"data": CommitReceipt{TaskID: taskID, Status: "quarantined", OutcomeReason: gotCommit.Reason},
					})
				}
			}))
			defer libSrv.Close()

			cfg := validTestConfig(coreSrv.URL, libSrv.URL)
			client := NewClient(cfg, coreSrv.Client(), ossSrv.Client(), nil)
			worker, err := NewWorker(cfg, client, &stubRenderer{err: tc.renderErr}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			if err != nil {
				t.Fatalf("new worker: %v", err)
			}
			processed, err := worker.ProcessOnce(context.Background())
			if err != nil || !processed {
				t.Fatalf("ProcessOnce got processed=%v err=%v", processed, err)
			}
			if gotCommit.Outcome != tc.wantOutcome || gotCommit.Reason != tc.wantReason {
				t.Fatalf("commit got outcome=%q reason=%q, want %q/%q", gotCommit.Outcome, gotCommit.Reason, tc.wantOutcome, tc.wantReason)
			}
		})
	}
}

func TestWorkerRejectsRedirectsAndRevokedNode(t *testing.T) {
	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://example.invalid/evil", http.StatusFound)
	}))
	defer redirectSrv.Close()

	revokedCore := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"CONFLICT","message":"revoked"}}`))
	}))
	defer revokedCore.Close()

	cfg := validTestConfig(revokedCore.URL, redirectSrv.URL)
	client := NewClient(cfg, revokedCore.Client(), redirectSrv.Client(), nil)

	if err := client.SendHeartbeat(context.Background(), 0); !errors.Is(err, ErrNodeRevoked) {
		t.Fatalf("revoked heartbeat err = %v, want ErrNodeRevoked", err)
	}
	tmpFile := filepath.Join(t.TempDir(), "dl.pdf")
	if _, _, err := client.DownloadSource(context.Background(), SourceGrant{Method: http.MethodGet, Location: redirectSrv.URL, ByteSize: 100}, tmpFile); err == nil {
		t.Fatal("expected redirect on source download to fail closed")
	}
}

func TestPopplerWebPRendererRealPDF(t *testing.T) {
	renderer := NewPopplerWebPRenderer()
	if err := renderer.CheckTools(context.Background()); err != nil {
		t.Skipf("local PDF/WebP tools unavailable: %v", err)
	}

	pdfPath := filepath.Join(t.TempDir(), "sample.pdf")
	if err := os.WriteFile(pdfPath, buildMinimalVisiblePDF(), 0o600); err != nil {
		t.Fatalf("write sample pdf: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	webpBytes, err := renderer.RenderPDFCover(ctx, pdfPath, 640, 84)
	if err != nil {
		t.Fatalf("RenderPDFCover failed: %v", err)
	}
	info, err := library.ValidateWebPCover(webpBytes)
	if err != nil {
		t.Fatalf("ValidateWebPCover rejected rendered output: %v", err)
	}
	if info.Width > 640 || info.Width < library.MinCoverWidth || info.Height < library.MinCoverHeight {
		t.Fatalf("unexpected rendered dimensions: %+v", info)
	}
}

// buildMinimalVisiblePDF constructs a valid single-page PDF drawing a dark
// header banner so blank-page detection sees real visible content without
// external font dependencies.
func buildMinimalVisiblePDF() []byte {
	stream := "0.1 0.2 0.5 rg 40 600 515 180 re f 0.2 0.2 0.2 rg 40 420 400 40 re f\n"
	objs := []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n",
		"2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n",
		"3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R >>\nendobj\n",
		fmt.Sprintf("4 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", len(stream), stream),
	}
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs)+1)
	for i, obj := range objs {
		offsets[i+1] = buf.Len()
		buf.WriteString(obj)
	}
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefOffset)
	return buf.Bytes()
}

func TestBlankPageFallbackErrors(t *testing.T) {
	for _, tc := range []struct {
		name, command string
		want          error
	}{
		{"absent", "echo 'Wrong page range given: the first page (2) can not be after the last page (1).' >&2; exit 99", ErrBlankFirstPage},
		{"failure", "exit 1", ErrCorruptedPDF},
		{"timeout", "exec sleep 5", ErrRenderTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := writePNGFile(filepath.Join(dir, "page-1.png"), image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			tool := filepath.Join(dir, "pdftoppm")
			if err := os.WriteFile(tool, []byte("#!/bin/sh\nif [ \"$3\" = 2 ]; then "+tc.command+"; fi\n"), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			_, err := renderNonBlankPage(ctx, tool, "test.pdf", dir)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v want %v", err, tc.want)
			}
		})
	}
}
