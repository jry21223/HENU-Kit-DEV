package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"henukit.dev/portal-gateway/internal/config"
)

func TestIsolatedGateway(t *testing.T) {
	h, err := New(config.Config{
		LibraryCompanionEnabled: true, SessionKey: []byte("0123456789abcdef0123456789abcdef"),
		LocalSessionCookieName: "portal_session_local", LibraryDownloadURL: os.Getenv("TEST_OWNER"),
		LibraryDownloadAuth: config.ServiceAuth{ClientID: "portal-gateway", KeyID: "active", ClientSecret: "library-download-gateway-secret-32-bytes"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("TEST_CASE") == "entry-down" {
		h.libraryDownloads = nil
	}
	router := h.Router()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attachVerifiedPortalSession(t, h, r, "11111111-1111-4111-8111-111111111111")
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()
	fmt.Println(srv.URL)
	_, _ = io.Copy(io.Discard, os.Stdin)
}
