package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"html"
	"net/http"
	"strings"

	"henukit.dev/portal-gateway/internal/librarydownload"
	"henukit.dev/portal-gateway/internal/session"
)

const companionHeader = "X-Library-Companion"

// The Gateway Docker context does not include the workspace packages.
//
//go:generate cp ../../../../packages/design-tokens/tokens.css companion_tokens.generated.css
//go:embed companion_tokens.generated.css
var companionTokens string

//go:embed library_companion.html
var companionPage string

// Not a credential. A browser tab must still present its original authenticated
// Portal Session on every request, even if another tab changes accounts.
func companionBinding(v session.Value) string {
	sum := sha256.Sum256([]byte("library-companion-v1\x00" + v.UserID + "\x00" + v.ExchangeToken))
	return hex.EncodeToString(sum[:])
}

func (h *Handler) validCompanion(r *http.Request, v session.Value) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/library/submissions/mine":
	case r.Method == http.MethodPost && (r.URL.Path == "/api/v1/library/submissions/upload-intents" || strings.HasSuffix(r.URL.Path, "/finalize")):
	default:
		return false
	}
	return h.libraryCompanion && v.ActiveVerified && len(v.ExchangeToken) >= 32 && len(r.Header.Values(companionHeader)) == 1 &&
		subtle.ConstantTimeCompare([]byte(r.Header.Get(companionHeader)), []byte(companionBinding(v))) == 1
}

func (h *Handler) libraryCompanionPage(w http.ResponseWriter, r *http.Request) {
	if !h.libraryCompanion {
		h.libraryNotFound(w, r)
		return
	}
	setLibrarySubmissionResponseHeaders(w)
	nonce := rand.Text()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'; connect-src 'self' http://127.0.0.1:* https://"+librarydownload.PublicOSSHost)
	layout := strings.NewReplacer("__NONCE__", nonce, "__TOKENS__", companionTokens, "__REQUEST_ID__", html.EscapeString(requestIDOf(w, r))).Replace(companionPage)
	notice := func(status int, message string) {
		header, _, _ := strings.Cut(layout, "<!-- authenticated -->")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(header +
			`<script nonce="` + nonce + `">history.replaceState(null,"",location.pathname)</script>` +
			message + "</main></html>"))
	}
	v, err := h.readSession(r)
	if err != nil || !v.ActiveVerified || !librarydownload.ValidCanonicalUUID(v.UserID) || v.UserID == "00000000-0000-0000-0000-000000000000" || len(v.ExchangeToken) < 32 {
		notice(http.StatusUnauthorized, `<p>请用已验证的校园邮箱登录，再从本机客户端重新打开投稿预检。</p><a href="/api/v1/auth/login?return_to=/library">登录 HENU Kit</a>`)
		return
	}
	binding := ""
	if h.libraryDownloads == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
	} else {
		binding = companionBinding(v)
		w.Header().Set(companionHeader, binding)
	}
	_, _ = w.Write([]byte(strings.NewReplacer("__BINDING__", binding, "__OSS_HOST__", librarydownload.PublicOSSHost).Replace(layout)))
}
