package library

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const internalNotifyCanonicalPath = "/api/v1/internal/notifications"

type InternalNotifyConfig struct {
	URL        string
	ClientID   string
	KeyID      string
	Secret     string
	HTTPClient *http.Client
}

func (c InternalNotifyConfig) Enabled() bool {
	return strings.TrimSpace(c.URL) != "" &&
		strings.TrimSpace(c.ClientID) != "" &&
		strings.TrimSpace(c.KeyID) != "" &&
		len(strings.TrimSpace(c.Secret)) >= 16
}

type outboxNotificationRow struct {
	ID            uuid.UUID
	SourceEventID string
	UserID        uuid.UUID
	Kind          string
	Title         string
	Body          string
	ActionHref    string
	Attempts      int
}

func enqueueNotificationTx(ctx context.Context, tx pgx.Tx, sourceEventID string, userID uuid.UUID, kind, title, body, actionHref string) error {
	if actionHref == "" {
		actionHref = "/library"
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO library_notification_outbox
			(id, source_event_id, user_id, kind, title, body, action_href, attempts, next_attempt_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 0, now())
		ON CONFLICT (source_event_id) DO NOTHING
	`, uuid.New(), sourceEventID, userID, kind, truncateRunes(title, 160), truncateRunes(body, 2000), actionHref)
	return err
}

func signInternalNotifyRequest(req *http.Request, rawBody []byte, cfg InternalNotifyConfig, now time.Time) error {
	nonceBytes := make([]byte, 24)
	if _, err := rand.Read(nonceBytes); err != nil {
		return err
	}
	nonce := base64.RawURLEncoding.EncodeToString(nonceBytes)
	timestamp := strconv.FormatInt(now.UTC().Unix(), 10)
	digest := sha256.Sum256(rawBody)
	canonical := strings.Join([]string{
		http.MethodPost,
		internalNotifyCanonicalPath,
		timestamp,
		nonce,
		hex.EncodeToString(digest[:]),
	}, "\n")
	mac := hmac.New(sha256.New, []byte(cfg.Secret))
	_, _ = mac.Write([]byte(canonical))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	req.SetBasicAuth(cfg.ClientID, cfg.Secret)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Service-Id", cfg.ClientID)
	req.Header.Set("X-Key-Id", cfg.KeyID)
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", signature)
	return nil
}

func deliverOutboxRow(ctx context.Context, row outboxNotificationRow, cfg InternalNotifyConfig, now time.Time) error {
	targetURL := strings.TrimSpace(cfg.URL)
	parsed, err := url.Parse(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("internal notify URL is invalid")
	}
	if !strings.HasSuffix(parsed.Path, internalNotifyCanonicalPath) {
		parsed.Path = strings.TrimRight(parsed.Path, "/") + internalNotifyCanonicalPath
	}
	payload, err := json.Marshal(map[string]any{
		"user_id":         row.UserID.String(),
		"source_service":  "library",
		"source_event_id": row.SourceEventID,
		"kind":            row.Kind,
		"title":           row.Title,
		"body":            row.Body,
		"action_href":     row.ActionHref,
	})
	if err != nil {
		return errors.New("failed to encode notification payload")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, parsed.String(), bytes.NewReader(payload))
	if err != nil {
		return errors.New("failed to create notification request")
	}
	if err := signInternalNotifyRequest(req, payload, cfg, now); err != nil {
		return errors.New("failed to sign notification request")
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("notification delivery request failed")
	}
	defer resp.Body.Close()
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK {
		return nil
	}
	return fmt.Errorf("notification delivery returned HTTP %d", resp.StatusCode)
}

func outboxRetryBackoff(nextAttempts int) time.Duration {
	if nextAttempts <= 1 {
		return 10 * time.Second
	}
	shift := nextAttempts - 1
	if shift > 6 {
		shift = 6
	}
	backoff := (10 * time.Second) << shift
	if backoff > 15*time.Minute {
		return 15 * time.Minute
	}
	return backoff
}

// FlushNotificationOutboxOnce attempts delivery of up to 20 due rows in
// library_notification_outbox. Both 201 and 200 responses mark a row delivered;
// failures increment attempts and schedule exponential backoff.
func FlushNotificationOutboxOnce(ctx context.Context, db *pgxpool.Pool, cfg InternalNotifyConfig, now func() time.Time) (int, error) {
	if db == nil || !cfg.Enabled() {
		return 0, nil
	}
	if now == nil {
		now = time.Now
	}
	current := now().UTC()
	rows, err := db.Query(ctx, `
		SELECT id, source_event_id, user_id, kind, title, body, action_href, attempts
		FROM library_notification_outbox
		WHERE delivered_at IS NULL AND next_attempt_at <= $1
		ORDER BY next_attempt_at ASC, created_at ASC
		LIMIT 20
	`, current)
	if err != nil {
		return 0, err
	}
	pending := make([]outboxNotificationRow, 0, 20)
	for rows.Next() {
		var row outboxNotificationRow
		if err := rows.Scan(&row.ID, &row.SourceEventID, &row.UserID, &row.Kind, &row.Title, &row.Body, &row.ActionHref, &row.Attempts); err != nil {
			rows.Close()
			return 0, err
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()

	delivered := 0
	for _, row := range pending {
		if ctx.Err() != nil {
			return delivered, ctx.Err()
		}
		if err := deliverOutboxRow(ctx, row, cfg, now().UTC()); err != nil {
			nextAttempts := row.Attempts + 1
			nextAt := now().UTC().Add(outboxRetryBackoff(nextAttempts))
			_, _ = db.Exec(ctx, `
				UPDATE library_notification_outbox
				SET attempts = $2, next_attempt_at = $3, last_error = $4
				WHERE id = $1 AND delivered_at IS NULL
			`, row.ID, nextAttempts, nextAt, sanitizeShortError(err.Error()))
			continue
		}
		if _, err := db.Exec(ctx, `
			UPDATE library_notification_outbox
			SET attempts = attempts + 1, delivered_at = $2, last_error = NULL
			WHERE id = $1 AND delivered_at IS NULL
		`, row.ID, now().UTC()); err == nil {
			delivered++
		}
	}
	return delivered, nil
}

// StartNotificationOutboxWorker runs a cancellable background loop delivering
// library_notification_outbox entries to account-portfolio.
func StartNotificationOutboxWorker(ctx context.Context, db *pgxpool.Pool, cfg InternalNotifyConfig, interval time.Duration) {
	if db == nil || !cfg.Enabled() {
		return
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if _, err := FlushNotificationOutboxOnce(ctx, db, cfg, time.Now); err != nil && ctx.Err() == nil {
				log.Printf("library notification outbox flush failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func sanitizeShortError(msg string) string {
	clean := strings.TrimSpace(msg)
	clean = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, clean)
	if clean == "" {
		return "delivery failed"
	}
	return truncateRunes(clean, 500)
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
