package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	defaultConsoleAuditLimit       = 20
	maxConsoleAuditLimit           = 50
	consoleAuditCursorVersion      = 1
	maxConsoleAuditCursorLength    = 512
	consoleAuditCursorConflictCode = "AUDIT_CURSOR_VERSION_CONFLICT"
)

type consoleAuditMaterialCounts struct {
	Total         int `json:"total"`
	Published     int `json:"published"`
	Withdrawn     int `json:"withdrawn"`
	PublicFree    int `json:"public_free"`
	Authenticated int `json:"authenticated"`
	Restricted    int `json:"restricted"`
}

type consoleAuditActiveRelease struct {
	ReleaseID        string                     `json:"release_id"`
	ReceiptSHA256    string                     `json:"receipt_sha256"`
	ActivationDigest string                     `json:"activation_digest"`
	ActivatedAt      time.Time                  `json:"activated_at"`
	DownloadStarts   int                        `json:"-"`
	MaterialCounts   consoleAuditMaterialCounts `json:"material_counts"`
}

type consoleAuditEvidenceSummary struct {
	ProjectionStatus             string     `json:"projection_status"`
	ProjectionNote               string     `json:"projection_note"`
	ProjectedAt                  *time.Time `json:"projected_at,omitempty"`
	SourceAt                     *time.Time `json:"source_at,omitempty"`
	DeliveryCount                int        `json:"delivery_count"`
	ActiveDeliveryID             string     `json:"active_delivery_id,omitempty"`
	ActiveDeliveryState          string     `json:"active_delivery_state,omitempty"`
	RecommendedAction            string     `json:"recommended_action,omitempty"`
	WebhookSucceededNotPublished bool       `json:"webhook_succeeded_not_published"`
}

type consoleAuditEvent struct {
	EventID           string    `json:"event_id"`
	EventType         string    `json:"event_type"`
	OccurredAt        time.Time `json:"occurred_at"`
	Outcome           string    `json:"outcome"`
	ReleaseID         string    `json:"release_id"`
	PreviousReleaseID *string   `json:"previous_release_id"`
	ActivationDigest  string    `json:"activation_digest"`
	MaterialCount     int       `json:"material_count"`
	Summary           string    `json:"summary"`
}

type consoleAuditPage struct {
	ReadOnly        bool                        `json:"read_only"`
	ReleaseID       *string                     `json:"release_id"`
	NextCursor      *string                     `json:"next_cursor"`
	CheckedAt       time.Time                   `json:"checked_at"`
	ActiveRelease   *consoleAuditActiveRelease  `json:"active_release"`
	ReleaseEvidence consoleAuditEvidenceSummary `json:"release_evidence"`
	Events          []consoleAuditEvent         `json:"events"`
}

type consoleAuditCursor struct {
	Version    int       `json:"v"`
	ReleaseID  string    `json:"r"`
	OccurredAt time.Time `json:"t"`
	EventID    string    `json:"e"`
}

type consoleAuditEventRow struct {
	ID                uuid.UUID
	ReleaseID         string
	PreviousReleaseID *string
	ActivationDigest  string
	OccurredAt        time.Time
	MaterialCount     int
}

func (h *service) listConsoleAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.require(w, r, "library.read"); !ok {
		return
	}
	limit, cursor, err := h.parseConsoleAuditQuery(r)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}
	if !isReadyPool(h.database) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计投影暂时不可用，请稍后重试")
		return
	}

	ctx := r.Context()
	tx, err := h.database.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计投影暂时不可用，请稍后重试")
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	active, err := readConsoleAuditActiveRelease(ctx, tx)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计投影暂时不可用，请稍后重试")
		return
	}
	activeID := ""
	if active != nil {
		activeID = active.ReleaseID
	}
	if cursor != nil && cursor.ReleaseID != activeID {
		writeError(w, r, http.StatusConflict, consoleAuditCursorConflictCode, "活动资料版本已切换，请从第一页重新加载审计记录")
		return
	}

	activeFact := consoleAuditReleaseFact(active)
	evidence := h.consoleAuditEvidenceSummary(ctx, activeID, activeFact, true)
	events, err := readConsoleAuditEvents(ctx, tx, limit+1, cursor)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计投影暂时不可用，请稍后重试")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计投影暂时不可用，请稍后重试")
		return
	}

	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}
	projectedEvents := make([]consoleAuditEvent, 0, len(events))
	for _, row := range events {
		projectedEvents = append(projectedEvents, consoleAuditEvent{
			EventID: row.ID.String(), EventType: "release_activated", OccurredAt: row.OccurredAt.UTC(), Outcome: "succeeded",
			ReleaseID: row.ReleaseID, PreviousReleaseID: row.PreviousReleaseID, ActivationDigest: row.ActivationDigest,
			MaterialCount: row.MaterialCount, Summary: fmt.Sprintf("Activated public release with %d materials", row.MaterialCount),
		})
	}

	var releaseID *string
	if active != nil {
		value := active.ReleaseID
		releaseID = &value
	}
	var nextCursor *string
	if hasMore && len(events) > 0 && active != nil {
		encoded, encodeErr := encodeConsoleAuditCursor(consoleAuditCursor{
			Version: consoleAuditCursorVersion, ReleaseID: active.ReleaseID,
			OccurredAt: events[len(events)-1].OccurredAt.UTC(), EventID: events[len(events)-1].ID.String(),
		}, h.keys)
		if encodeErr != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "资料库审计游标暂时不可用，请稍后重试")
			return
		}
		nextCursor = &encoded
	}

	writeData(w, r, http.StatusOK, consoleAuditPage{
		ReadOnly: true, ReleaseID: releaseID, NextCursor: nextCursor, CheckedAt: h.now().UTC(), ActiveRelease: active,
		ReleaseEvidence: evidence, Events: projectedEvents,
	})
}

func readConsoleAuditActiveRelease(ctx context.Context, tx pgx.Tx) (*consoleAuditActiveRelease, error) {
	var result consoleAuditActiveRelease
	err := tx.QueryRow(ctx, `
		SELECT r.release_id, r.receipt_sha256, r.activation_digest, r.activated_at,
			(SELECT count(*) FROM library_download_start_events e WHERE e.release_id=r.release_id)::int,
			COUNT(m.material_id)::int,
			COUNT(m.material_id) FILTER (WHERE m.status='published')::int,
			COUNT(m.material_id) FILTER (WHERE m.status='withdrawn')::int,
			COUNT(m.material_id) FILTER (WHERE m.access_level='public_free')::int,
			COUNT(m.material_id) FILTER (WHERE m.access_level='authenticated')::int,
			COUNT(m.material_id) FILTER (WHERE m.access_level='restricted')::int
		FROM library_public_releases r
		LEFT JOIN library_public_material_snapshots m ON m.release_id=r.release_id
		WHERE r.state='active' AND r.activation_digest IS NOT NULL
		GROUP BY r.release_id, r.receipt_sha256, r.activation_digest, r.activated_at
		ORDER BY r.activated_at DESC
		LIMIT 1`).Scan(
		&result.ReleaseID, &result.ReceiptSHA256, &result.ActivationDigest, &result.ActivatedAt,
		&result.DownloadStarts,
		&result.MaterialCounts.Total, &result.MaterialCounts.Published, &result.MaterialCounts.Withdrawn,
		&result.MaterialCounts.PublicFree, &result.MaterialCounts.Authenticated, &result.MaterialCounts.Restricted,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func readConsoleAuditEvents(ctx context.Context, tx pgx.Tx, limit int, cursor *consoleAuditCursor) ([]consoleAuditEventRow, error) {
	if limit < 1 || limit > maxConsoleAuditLimit+1 {
		return nil, errors.New("invalid audit event limit")
	}
	args := []any{limit}
	where := ""
	if cursor != nil {
		where = "WHERE (activated_at, id) < ($2, $3)"
		args = append(args, cursor.OccurredAt, uuid.MustParse(cursor.EventID))
	}
	rows, err := tx.Query(ctx, `
		SELECT id, release_id, previous_release_id, activation_digest, activated_at, material_count
		FROM library_public_release_activation_events
		`+where+`
		ORDER BY activated_at DESC, id DESC
		LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]consoleAuditEventRow, 0, limit)
	for rows.Next() {
		var row consoleAuditEventRow
		if err := rows.Scan(&row.ID, &row.ReleaseID, &row.PreviousReleaseID, &row.ActivationDigest, &row.OccurredAt, &row.MaterialCount); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (h *service) parseConsoleAuditQuery(r *http.Request) (int, *consoleAuditCursor, error) {
	limit := defaultConsoleAuditLimit
	var cursor *consoleAuditCursor
	for key, values := range r.URL.Query() {
		if (key != "limit" && key != "cursor") || len(values) != 1 {
			return 0, nil, errors.New("审计分页参数无效，请检查后重试")
		}
		switch key {
		case "limit":
			parsed, err := strconv.Atoi(values[0])
			if err != nil || parsed < 1 || parsed > maxConsoleAuditLimit {
				return 0, nil, errors.New("limit 必须在 1 到 50 之间")
			}
			limit = parsed
		case "cursor":
			decoded, err := decodeConsoleAuditCursor(values[0], h.keys)
			if err != nil {
				return 0, nil, errors.New("审计游标无效，请从第一页重新加载")
			}
			cursor = &decoded
		}
	}
	return limit, cursor, nil
}

func encodeConsoleAuditCursor(cursor consoleAuditCursor, keys map[string]string) (string, error) {
	if cursor.Version != consoleAuditCursorVersion || !releaseIDPattern.MatchString(cursor.ReleaseID) || cursor.OccurredAt.IsZero() || !canonicalMaterialUUID(cursor.EventID) || len(keys) == 0 {
		return "", errors.New("invalid audit cursor")
	}
	payload, err := json.Marshal(cursor)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, cursorKey(keys))
	_, _ = mac.Write(payload)
	encoded := base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if len(encoded) > maxConsoleAuditCursorLength {
		return "", errors.New("audit cursor too long")
	}
	return encoded, nil
}

func decodeConsoleAuditCursor(value string, keys map[string]string) (consoleAuditCursor, error) {
	if len(value) == 0 || len(value) > maxConsoleAuditCursorLength || len(keys) == 0 {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	supplied, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(supplied) != sha256.Size {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	valid := false
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		mac := hmac.New(sha256.New, []byte(keys[id]))
		_, _ = mac.Write(payload)
		if hmac.Equal(supplied, mac.Sum(nil)) {
			valid = true
			break
		}
	}
	if !valid {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	var cursor consoleAuditCursor
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cursor); err != nil || cursor.Version != consoleAuditCursorVersion || !releaseIDPattern.MatchString(cursor.ReleaseID) || cursor.OccurredAt.IsZero() || !canonicalMaterialUUID(cursor.EventID) {
		return consoleAuditCursor{}, errors.New("invalid audit cursor")
	}
	return cursor, nil
}

func consoleAuditReleaseFact(active *consoleAuditActiveRelease) *ReleaseActivationFact {
	if active == nil {
		return nil
	}
	return &ReleaseActivationFact{
		ReleaseID: active.ReleaseID, State: "active", ReceiptSHA256: active.ReceiptSHA256,
		ActivatedAt: active.ActivatedAt, DownloadStarts: active.DownloadStarts,
	}
}

func (h *service) consoleAuditEvidenceSummary(ctx context.Context, activeReleaseID string, activeFact *ReleaseActivationFact, reconcile bool) consoleAuditEvidenceSummary {
	snapshot := h.buildReleaseEvidenceSnapshotWithFact(ctx, maxReleaseEvidenceLimit, activeFact, reconcile, true)
	result := consoleAuditEvidenceSummary{
		ProjectionStatus: snapshot.ProjectionStatus,
		ProjectionNote:   truncateAuditText(snapshot.ProjectionNote, 400),
		ProjectedAt:      snapshot.ProjectedAt,
		SourceAt:         snapshot.SourceAt,
		DeliveryCount:    len(snapshot.Deliveries),
	}
	for _, delivery := range snapshot.Deliveries {
		if delivery.WebhookSucceededNotPublished {
			result.WebhookSucceededNotPublished = true
		}
		if activeReleaseID != "" && delivery.ReleaseID == activeReleaseID {
			if releaseEvidenceDeliveryIDPattern.MatchString(delivery.DeliveryID) {
				result.ActiveDeliveryID = delivery.DeliveryID
			}
			if isReleaseEvidenceState(delivery.State) {
				result.ActiveDeliveryState = delivery.State
			}
			if isReleaseEvidenceRecommendedAction(delivery.RecommendedAction) {
				result.RecommendedAction = delivery.RecommendedAction
			}
			if delivery.ReleaseID == activeReleaseID {
				break
			}
		}
	}
	return result
}

func truncateAuditText(value string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) > max {
		return string(runes[:max])
	}
	return value
}

func isReleaseEvidenceState(value string) bool {
	switch value {
	case "waiting", "missing_receipt", "single_object_only", "in_maintenance", "unknown_commit", "recovering", "verified", "superseded", "failed_before_maintenance":
		return true
	default:
		return false
	}
}

func isReleaseEvidenceRecommendedAction(value string) bool {
	switch value {
	case "wait", "inspect", "recover_by_runbook", "none":
		return true
	default:
		return false
	}
}
