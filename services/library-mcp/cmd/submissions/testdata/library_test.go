package tests

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	library "henukit.dev/library"
)

func TestIsolatedLibrary(t *testing.T) {
	scenario := os.Getenv("TEST_CASE")
	var limits *library.SubmissionRateLimitConfig
	if scenario == "recovery" {
		limits = &library.SubmissionRateLimitConfig{UploadIntentLimit: 4, UploadIntentWindow: time.Hour, FinalizeLimit: 6, FinalizeWindow: time.Hour}
	}
	srv, _, store, _ := newSubmissionTestEnv(t, nil, limits)
	// Simulate dependency errors without credentials, real OSS or a PR checkout.
	if scenario == "intent-down" {
		store.putErr = errors.New("staging unavailable")
	}
	if scenario == "finalize-down" {
		store.getErr = errors.New("staging unavailable")
	}
	put := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PUT" || r.Header.Get("x-oss-server-side-encryption") != "AES256" || !strings.HasPrefix(r.URL.Path, "/submissions/pending/") {
			w.WriteHeader(400)
			return
		}
		data, _ := io.ReadAll(io.LimitReader(r.Body, 1024))
		store.putObject(strings.TrimPrefix(r.URL.Path, "/"), data)
	}))
	defer put.Close()
	fmt.Println(srv.URL, put.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
