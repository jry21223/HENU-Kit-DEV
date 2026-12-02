package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type LeaderboardRankingEntry struct {
	Rank           int       `json:"rank"`
	DisplayName    string    `json:"display_name"`
	IsAnonymous    bool      `json:"is_anonymous"`
	Count          int       `json:"count"`
	LastCreditedAt time.Time `json:"last_credited_at"`
}

type HistoricalAcknowledgement struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Count int    `json:"count"`
}

type contributionSubmissionSummary struct {
	UserID            string
	SubmissionID      string
	AttributionMode   string
	PublicDisplayName string
	NetDelta          int
	LastPlusOneAt     time.Time
}

const minLeaderboardSaltLen = 32

func anonymousContributorHandle(salt, userID string) (string, error) {
	if len(salt) < minLeaderboardSaltLen {
		return "", errors.New("leaderboard salt is not configured")
	}
	mac := hmac.New(sha256.New, []byte(salt))
	_, _ = mac.Write([]byte(strings.ToLower(strings.TrimSpace(userID))))
	sum := hex.EncodeToString(mac.Sum(nil))
	return "匿名同学 #" + sum[:4], nil
}

// buildLeaderboardRankings applies ADR-0061 §4–§5 rules:
//   - Only submissions with net SUM(delta) > 0 are counted; reversed (net == 0)
//     submissions are excluded from both count and tie-break timestamp.
//   - Each user_id holds at most one row per scope.
//   - If ANY currently net-credited submission of that user in the scope has
//     attribution_mode == "anonymous", the row renders is_anonymous=true and
//     display_name = 匿名同学 #xxxx.
//   - Otherwise, display_name is the public_display_name of the user's most
//     recently credited named submission in the scope.
//   - Ties break by ascending last_credited_at (earliest reaching current score).
func buildLeaderboardRankings(rows []contributionSubmissionSummary, salt string) ([]LeaderboardRankingEntry, map[string]LeaderboardRankingEntry, error) {
	if len(salt) < minLeaderboardSaltLen {
		return nil, nil, errors.New("leaderboard salt is not configured")
	}
	type userAgg struct {
		userID          string
		count           int
		hasAnonymous    bool
		latestNamedAt   time.Time
		latestNamedSub  string
		latestNamedName string
		lastCreditedAt  time.Time
	}
	byUser := make(map[string]*userAgg)
	for _, r := range rows {
		if r.NetDelta <= 0 {
			continue
		}
		agg := byUser[r.UserID]
		if agg == nil {
			agg = &userAgg{userID: r.UserID}
			byUser[r.UserID] = agg
		}
		agg.count += r.NetDelta
		if r.LastPlusOneAt.After(agg.lastCreditedAt) {
			agg.lastCreditedAt = r.LastPlusOneAt
		}
		if r.AttributionMode == "anonymous" {
			agg.hasAnonymous = true
		} else {
			if agg.latestNamedName == "" || r.LastPlusOneAt.After(agg.latestNamedAt) ||
				(r.LastPlusOneAt.Equal(agg.latestNamedAt) && r.SubmissionID > agg.latestNamedSub) {
				agg.latestNamedAt = r.LastPlusOneAt
				agg.latestNamedSub = r.SubmissionID
				agg.latestNamedName = r.PublicDisplayName
			}
		}
	}

	list := make([]*userAgg, 0, len(byUser))
	for _, agg := range byUser {
		if agg.count > 0 {
			list = append(list, agg)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		if !list[i].lastCreditedAt.Equal(list[j].lastCreditedAt) {
			return list[i].lastCreditedAt.Before(list[j].lastCreditedAt)
		}
		return list[i].userID < list[j].userID
	})

	ranked := make([]LeaderboardRankingEntry, 0, len(list))
	byUserRank := make(map[string]LeaderboardRankingEntry, len(list))
	for idx, agg := range list {
		isAnon := agg.hasAnonymous || strings.TrimSpace(agg.latestNamedName) == ""
		displayName := agg.latestNamedName
		if isAnon {
			handle, err := anonymousContributorHandle(salt, agg.userID)
			if err != nil {
				return nil, nil, err
			}
			displayName = handle
		}
		entry := LeaderboardRankingEntry{
			Rank:           idx + 1,
			DisplayName:    displayName,
			IsAnonymous:    isAnon,
			Count:          agg.count,
			LastCreditedAt: agg.lastCreditedAt.UTC(),
		}
		ranked = append(ranked, entry)
		byUserRank[agg.userID] = entry
	}
	return ranked, byUserRank, nil
}

func queryContributionSummariesTx(ctx context.Context, tx pgx.Tx, seasonID *string) ([]contributionSubmissionSummary, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if seasonID != nil {
		rows, err = tx.Query(ctx, `
			SELECT e.user_id::text, e.submission_id::text, s.attribution_mode, s.public_display_name,
			       SUM(e.delta)::int AS net_delta,
			       MAX(e.created_at) FILTER (WHERE e.delta = 1) AS last_plus_one_at
			FROM library_contribution_events e
			JOIN library_submissions s ON s.id = e.submission_id
			WHERE e.season_id = $1::uuid
			GROUP BY e.user_id, e.submission_id, s.attribution_mode, s.public_display_name
			HAVING SUM(e.delta) > 0
		`, *seasonID)
	} else {
		rows, err = tx.Query(ctx, `
			SELECT e.user_id::text, e.submission_id::text, s.attribution_mode, s.public_display_name,
			       SUM(e.delta)::int AS net_delta,
			       MAX(e.created_at) FILTER (WHERE e.delta = 1) AS last_plus_one_at
			FROM library_contribution_events e
			JOIN library_submissions s ON s.id = e.submission_id
			GROUP BY e.user_id, e.submission_id, s.attribution_mode, s.public_display_name
			HAVING SUM(e.delta) > 0
		`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contributionSubmissionSummary, 0)
	for rows.Next() {
		var item contributionSubmissionSummary
		var lastPlus *time.Time
		if err := rows.Scan(&item.UserID, &item.SubmissionID, &item.AttributionMode, &item.PublicDisplayName, &item.NetDelta, &lastPlus); err != nil {
			return nil, err
		}
		if lastPlus != nil {
			item.LastPlusOneAt = lastPlus.UTC()
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func queryHistoricalAcknowledgementsTx(ctx context.Context, tx pgx.Tx) ([]HistoricalAcknowledgement, error) {
	var activeRelease string
	err := tx.QueryRow(ctx, `SELECT release_id FROM library_public_releases WHERE state='active' AND activation_digest IS NOT NULL`).Scan(&activeRelease)
	if errors.Is(err, pgx.ErrNoRows) {
		return []HistoricalAcknowledgement{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT m.attribution
		FROM library_public_material_snapshots m
		WHERE `+publicCatalogRows, activeRelease)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type ackKey struct {
		name string
		role string
	}
	counts := make(map[ackKey]int)
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			continue
		}
		var attr MaterialAttribution
		if err := json.Unmarshal(raw, &attr); err != nil {
			continue
		}
		seenInMaterial := make(map[ackKey]bool)
		for _, a := range attr.Authors {
			name := strings.TrimSpace(a)
			if name == "" {
				continue
			}
			k := ackKey{name: name, role: "author"}
			if !seenInMaterial[k] {
				seenInMaterial[k] = true
				counts[k]++
			}
		}
		for _, c := range attr.Collectors {
			name := strings.TrimSpace(c)
			if name == "" {
				continue
			}
			k := ackKey{name: name, role: "collector"}
			if !seenInMaterial[k] {
				seenInMaterial[k] = true
				counts[k]++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := make([]HistoricalAcknowledgement, 0, len(counts))
	for k, cnt := range counts {
		result = append(result, HistoricalAcknowledgement{Name: k.name, Role: k.role, Count: cnt})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Count != result[j].Count {
			return result[i].Count > result[j].Count
		}
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Role < result[j].Role
	})
	if len(result) > 200 {
		result = result[:200]
	}
	return result, nil
}

func (h *service) publicLeaderboard(w http.ResponseWriter, r *http.Request) {
	if len(h.leaderboardSalt) < minLeaderboardSaltLen {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is not configured")
		return
	}
	var actorUserID string
	if rawActor := strings.TrimSpace(r.Header.Get("X-Actor-User-Id")); rawActor != "" {
		parsed, err := uuid.Parse(rawActor)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, "INVALID_REQUEST", "X-Actor-User-Id must be a valid UUID")
			return
		}
		actorUserID = parsed.String()
	}

	tx, err := h.database.BeginTx(r.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()

	var activeSeason *ContributionSeason
	seasonRow, err := scanSeasonRow(tx.QueryRow(r.Context(), `
		SELECT `+seasonSelectColumns+`
		FROM library_contribution_seasons
		WHERE status = 'active'
		LIMIT 1
	`))
	if err == nil {
		activeSeason = &seasonRow
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}

	seasonRankings := []LeaderboardRankingEntry{}
	var myRank *LeaderboardRankingEntry
	if activeSeason != nil {
		seasonSummaries, err := queryContributionSummariesTx(r.Context(), tx, &activeSeason.ID)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
			return
		}
		ranked, byUser, err := buildLeaderboardRankings(seasonSummaries, h.leaderboardSalt)
		if err != nil {
			writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is not configured")
			return
		}
		if actorUserID != "" {
			if entry, ok := byUser[actorUserID]; ok {
				copyEntry := entry
				myRank = &copyEntry
			}
		}
		if len(ranked) > 100 {
			ranked = ranked[:100]
		}
		seasonRankings = ranked
	}

	allTimeSummaries, err := queryContributionSummariesTx(r.Context(), tx, nil)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}
	allTimeRankings, _, err := buildLeaderboardRankings(allTimeSummaries, h.leaderboardSalt)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is not configured")
		return
	}
	if len(allTimeRankings) > 100 {
		allTimeRankings = allTimeRankings[:100]
	}

	historicalAcks, err := queryHistoricalAcknowledgementsTx(r.Context(), tx)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}

	writeData(w, r, http.StatusOK, map[string]any{
		"season":                      activeSeason,
		"season_rankings":             seasonRankings,
		"my_rank":                     myRank,
		"all_time_rankings":           allTimeRankings,
		"historical_acknowledgements": historicalAcks,
		"as_of":                       h.now().UTC().Format(time.RFC3339),
	})
}
