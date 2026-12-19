package budget

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/argon2"
	core "henukit.dev/platform-core"
)

type probe func(context.Context) bool

func (l *lab) redisClient(t *testing.T) *redis.Client {
	if l.cache != nil {
		return l.cache
	}
	socket := filepath.Join(l.dir, "redis.sock")
	l.start(t, "redis.sock", l.command("redis-server", "--port", "0", "--unixsocket", socket, "--unixsocketperm", "700", "--save", "", "--appendonly", "no", "--maxmemory", "16mb", "--maxmemory-policy", "noeviction"))
	client := redis.NewClient(&redis.Options{Network: "unix", Addr: socket, Dialer: l.wire.dial})
	t.Cleanup(func() { _ = client.Close() })
	must(t, client.Ping(t.Context()).Err())
	l.cache = client
	return client
}

func (l *lab) account(t *testing.T) probe {
	db := l.database(t, "account", "services/platform-core")
	ctx := t.Context()
	key := make([]byte, 32)
	rand.Read(key)
	const email = "synthetic-budget-722@henu.edu.cn"
	password := rand.Text()
	lookup := hmac.New(sha256.New, key)
	lookup.Write([]byte("henukit-verification:email\x00" + email))
	salt := make([]byte, 16)
	rand.Read(salt)
	hash := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	encode := base64.RawStdEncoding.EncodeToString
	verifier := "$argon2id$v=19$m=65536,t=3,p=1$" + encode(salt) + "$" + encode(hash)
	var user string
	must(t, db.QueryRow(ctx, "INSERT INTO users (email_verified,status,display_name) VALUES (true,'active','Synthetic') RETURNING id").Scan(&user))
	// Only the lookup digest is used by password login. No mail worker runs.
	_, err := db.Exec(ctx, "INSERT INTO email_identities(user_id,email_lookup_hash,email_ciphertext,verified_at) VALUES ($1,$2,$3,now())", user, lookup.Sum(nil), make([]byte, 32))
	must(t, err)
	_, err = db.Exec(ctx, "INSERT INTO password_credentials(user_id,verifier,policy_version) VALUES ($1,$2,1)", user, verifier)
	must(t, err)
	handler, err := core.New(core.Config{Database: db, Redis: l.redisClient(t), StudentEmailDomains: []string{"henu.edu.cn"}, IdempotencyEncryptionKey: key, VerificationEncryptionKey: key})
	must(t, err)
	s := httptest.NewTLSServer(handler)
	t.Cleanup(s.Close)
	client := s.Client()
	client.Transport.(*http.Transport).DialContext = l.wire.dial
	l.tls = client
	client.Timeout = time.Second
	client.CheckRedirect = l.client.CheckRedirect
	return func(ctx context.Context) bool {
		jar, _ := cookiejar.New(nil)
		c := *client
		c.Jar = jar
		req, _ := http.NewRequestWithContext(ctx, "GET", s.URL+"/account/bootstrap?flow=login", nil)
		req.Header.Set("Accept", "application/json")
		res, err := c.Do(req)
		if err != nil {
			return false
		}
		var body struct {
			Data struct {
				CSRF string `json:"csrf_token"`
			}
		}
		err = json.NewDecoder(res.Body).Decode(&body)
		res.Body.Close()
		if res.StatusCode != 200 || err != nil || body.Data.CSRF == "" {
			return false
		}
		form := url.Values{"csrf_token": {body.Data.CSRF}, "email": {email}, "password": {password}, "return_to": {"/"}}
		req, _ = http.NewRequestWithContext(ctx, "POST", s.URL+"/login/password", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err = c.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		for _, cookie := range res.Cookies() {
			if cookie.Name == "__Host-henukit_core_session" && cookie.Value != "" {
				return res.StatusCode == 303 && res.Header.Get("Location") == "/"
			}
		}
		return false
	}
}
