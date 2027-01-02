package henubotmcp

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestClientSignsExactRequest(t *testing.T) {
	const secret = "test-only-hmac-key"
	const actor = "11111111-1111-4111-8111-111111111111"
	const path = "/internal/portal/tokens?param=a%2Fb&empty="
	const payload = `{"label":"课程","scopes":["campus:read"],"ttl_days":30}`
	const requests = 3
	nonces := make(chan string, requests)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		stamp, nonce := r.Header.Get("X-Kit-Timestamp"), r.Header.Get("X-Kit-Nonce")
		select {
		case nonces <- nonce:
		default:
			t.Error("received more signed requests than expected")
		}
		timestamp, err := strconv.ParseInt(stamp, 10, 64)
		if err != nil || time.Since(time.Unix(timestamp, 0)).Abs() > 5*time.Second {
			t.Error("timestamp is not the current Unix second")
		}
		decoded, err := base64.RawURLEncoding.DecodeString(nonce)
		if err != nil || len(decoded) != 24 {
			t.Error("nonce must be 24 bytes encoded as unpadded base64url")
		}
		const encodedName = "5rKz5aSn5ZCM5a2mQQ" // 河大同学A, with no base64 padding.
		if r.Method != http.MethodPost || r.RequestURI != path || string(body) != payload || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-Kit-User-Id") != actor || r.Header.Get("X-Kit-Display-Name") != encodedName {
			t.Error("signed request did not match the downstream contract")
		}
		sum := sha256.Sum256([]byte(payload))
		canonical := strings.Join([]string{"POST", path, stamp, nonce, actor, encodedName, hex.EncodeToString(sum[:])}, "\n")
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = io.WriteString(mac, canonical)
		if r.Header.Get("X-Kit-Signature") != hex.EncodeToString(mac.Sum(nil)) {
			t.Error("signature does not match the seven-line contract")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, secret)
	if err != nil {
		t.Fatal(err)
	}
	for range requests {
		status, _, err := client.Do(t.Context(), http.MethodPost, path, Actor{UserID: actor, DisplayName: "河大同学A"}, []byte(payload))
		if err != nil || status != http.StatusCreated {
			t.Fatalf("status = %d, err = %v", status, err)
		}
	}
	if len(nonces) != requests {
		t.Fatalf("received %d signed requests, want %d", len(nonces), requests)
	}
	seen := make(map[string]bool, requests)
	for range requests {
		nonce := <-nonces
		if seen[nonce] {
			t.Error("requests reused a nonce")
		}
		seen[nonce] = true
	}
}

func TestClientRefusesRedirect(t *testing.T) {
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("client followed a redirect with a signed request")
	}))
	defer redirectTarget.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, "test-only-hmac-key")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := client.Do(t.Context(), http.MethodPost, "/internal/portal/campus-account/bind", Actor{}, []byte(`{}`)); err == nil {
		t.Fatal("redirect did not fail the request")
	}
}

func TestRequestTimeoutBudgets(t *testing.T) {
	cases := []struct {
		path string
		want time.Duration
	}{
		{CampusBindPath, 20 * time.Second},
		{ElectricityBindPath, 20 * time.Second},
		{ElectricityCatalogPath, 15 * time.Second},
		{ElectricityCatalogPath + "?level=building&area_id=1", 15 * time.Second},
		{ElectricityPath, 8 * time.Second},
		{ElectricityUnbindPath, 8 * time.Second},
		{"/internal/portal/me", 8 * time.Second},
		{"/internal/portal/electricity/catalogx", 8 * time.Second},
	}
	for _, tc := range cases {
		if got := requestTimeout(tc.path); got != tc.want {
			t.Errorf("requestTimeout(%q) = %v, want %v", tc.path, got, tc.want)
		}
	}
}
