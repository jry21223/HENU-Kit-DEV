package library

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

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

// UnifiedContributorEntry represents a single deduplicated row on the merged
// public library contributor leaderboard. Distinct materials are deduplicated
// per contributor by SHA-256 (falling back to material_id/submission_id) across
// both active snapshot attributions and net-credited online submissions so a
// named online submission present in manifest.json is never double-counted.
type UnifiedContributorEntry struct {
	Rank           int        `json:"rank"`
	DisplayName    string     `json:"display_name"`
	IsAnonymous    bool       `json:"is_anonymous"`
	Roles          []string   `json:"roles"`
	Count          int        `json:"count"`
	LastCreditedAt *time.Time `json:"last_credited_at,omitempty"`
}

type contributionSubmissionSummary struct {
	UserID            string
	SubmissionID      string
	SHA256            string
	AttributionMode   string
	AttributionRole   string
	PublicDisplayName string
	NetDelta          int
	LastPlusOneAt     time.Time
}

type snapshotAttributionRow struct {
	MaterialID  string
	SHA256      string
	Attribution MaterialAttribution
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
			SELECT e.user_id::text, e.submission_id::text, s.sha256, s.attribution_mode, s.attribution_role, s.public_display_name,
			       SUM(e.delta)::int AS net_delta,
			       MAX(e.created_at) FILTER (WHERE e.delta = 1) AS last_plus_one_at
			FROM library_contribution_events e
			JOIN library_submissions s ON s.id = e.submission_id
			WHERE e.season_id = $1::uuid
			GROUP BY e.user_id, e.submission_id, s.sha256, s.attribution_mode, s.attribution_role, s.public_display_name
			HAVING SUM(e.delta) > 0
		`, *seasonID)
	} else {
		rows, err = tx.Query(ctx, `
			SELECT e.user_id::text, e.submission_id::text, s.sha256, s.attribution_mode, s.attribution_role, s.public_display_name,
			       SUM(e.delta)::int AS net_delta,
			       MAX(e.created_at) FILTER (WHERE e.delta = 1) AS last_plus_one_at
			FROM library_contribution_events e
			JOIN library_submissions s ON s.id = e.submission_id
			GROUP BY e.user_id, e.submission_id, s.sha256, s.attribution_mode, s.attribution_role, s.public_display_name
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
		if err := rows.Scan(&item.UserID, &item.SubmissionID, &item.SHA256, &item.AttributionMode, &item.AttributionRole, &item.PublicDisplayName, &item.NetDelta, &lastPlus); err != nil {
			return nil, err
		}
		if lastPlus != nil {
			item.LastPlusOneAt = lastPlus.UTC()
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func queryActiveSnapshotAttributionsTx(ctx context.Context, tx pgx.Tx) ([]snapshotAttributionRow, error) {
	var activeRelease string
	err := tx.QueryRow(ctx, `SELECT release_id FROM library_public_releases WHERE state='active' AND activation_digest IS NOT NULL`).Scan(&activeRelease)
	if errors.Is(err, pgx.ErrNoRows) {
		return []snapshotAttributionRow{}, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT m.material_id::text, m.sha256, m.attribution
		FROM library_public_material_snapshots m
		WHERE `+publicCatalogRows, activeRelease)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]snapshotAttributionRow, 0)
	for rows.Next() {
		var materialID, digest string
		var raw []byte
		if err := rows.Scan(&materialID, &digest, &raw); err != nil {
			return nil, err
		}
		if len(raw) == 0 {
			continue
		}
		var attr MaterialAttribution
		if err := json.Unmarshal(raw, &attr); err != nil {
			continue
		}
		out = append(out, snapshotAttributionRow{
			MaterialID:  materialID,
			SHA256:      digest,
			Attribution: attr,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

var parentheticalNicknamePattern = regexp.MustCompile(`^(.+?)\s*[（(]([^（）()]+)[）)]$`)

var contributorIdentityAliases = map[string]string{
	"陈梓俊":         "程芷嘉",
	"codertaylor": "程芷嘉",
}

func normalizeContributorAliasKey(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// canonicalContributorDisplayName normalizes public contributor display names:
//   - Explicit identity aliases merge into a single canonical display name
//     (e.g. 陈梓俊 / Coder-Taylor variants -> 程芷嘉).
//   - Parenthetical "真实姓名（昵称）" / "真实姓名 (昵称)" entries display only
//     the parenthetical nickname (e.g. 郭麟阁（Floatend） -> Floatend).
func canonicalContributorDisplayName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if canonical, ok := contributorIdentityAliases[normalizeContributorAliasKey(trimmed)]; ok {
		return canonical
	}
	if matches := parentheticalNicknamePattern.FindStringSubmatch(trimmed); len(matches) == 3 {
		prefix := strings.TrimSpace(matches[1])
		nickname := strings.TrimSpace(matches[2])
		if prefix != "" && nickname != "" {
			if canonical, ok := contributorIdentityAliases[normalizeContributorAliasKey(prefix)]; ok {
				return canonical
			}
			if canonical, ok := contributorIdentityAliases[normalizeContributorAliasKey(nickname)]; ok {
				return canonical
			}
			return nickname
		}
	}
	return trimmed
}

func buildHistoricalAcknowledgements(snapshots []snapshotAttributionRow) []HistoricalAcknowledgement {
	type ackKey struct {
		name string
		role string
	}
	counts := make(map[ackKey]int)
	for _, snap := range snapshots {
		seenInMaterial := make(map[ackKey]bool)
		for _, a := range snap.Attribution.Authors {
			name := canonicalContributorDisplayName(a)
			if name == "" {
				continue
			}
			k := ackKey{name: name, role: "author"}
			if !seenInMaterial[k] {
				seenInMaterial[k] = true
				counts[k]++
			}
		}
		for _, c := range snap.Attribution.Collectors {
			name := canonicalContributorDisplayName(c)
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
	return result
}

func normalizeContributionMaterialKey(sha256Hex, fallbackPrefix, fallbackID string) string {
	digest := strings.ToLower(strings.TrimSpace(sha256Hex))
	if digest != "" {
		return "sha256:" + digest
	}
	return fallbackPrefix + ":" + strings.TrimSpace(fallbackID)
}

// buildUnifiedContributors merges net-credited online submissions and active
// catalog snapshot attributions into a single deduplicated leaderboard:
//   - Online submissions enforce ADR-0061 §4 privacy rules per user_id: if any
//     net-credited submission of a user is anonymous, that user renders as a
//     standalone anonymous handle (匿名同学 #xxxx) and is never merged with any
//     named contributor bucket.
//   - Named online submissions and manifest.json snapshot attributions share a
//     per-contributor distinct material set keyed by SHA-256 (falling back to
//     material_id/submission_id), so a named online submission written into
//     manifest.json is counted exactly once.
//   - If a purely named online contributor changed public_display_name across
//     submissions, earlier manifest attributions on those exact SHA-256 items
//     resolve to their latest canonical display_name instead of creating a
//     duplicate entry.
//   - A contributor listed as both author and collector on the same material is
//     counted once while retaining both roles.
func buildUnifiedContributors(
	submissions []contributionSubmissionSummary,
	snapshots []snapshotAttributionRow,
	salt string,
) ([]UnifiedContributorEntry, error) {
	if len(salt) < minLeaderboardSaltLen {
		return nil, errors.New("leaderboard salt is not configured")
	}

	type onlineUserAgg struct {
		userID          string
		hasAnonymous    bool
		latestNamedAt   time.Time
		latestNamedSub  string
		latestNamedName string
		lastCreditedAt  time.Time
		subs            []contributionSubmissionSummary
	}

	byUser := make(map[string]*onlineUserAgg)
	for _, r := range submissions {
		if r.NetDelta <= 0 {
			continue
		}
		agg := byUser[r.UserID]
		if agg == nil {
			agg = &onlineUserAgg{userID: r.UserID}
			byUser[r.UserID] = agg
		}
		agg.subs = append(agg.subs, r)
		if r.LastPlusOneAt.After(agg.lastCreditedAt) {
			agg.lastCreditedAt = r.LastPlusOneAt
		}
		if r.AttributionMode == "anonymous" {
			agg.hasAnonymous = true
		} else {
			trimmed := strings.TrimSpace(r.PublicDisplayName)
			if agg.latestNamedName == "" || r.LastPlusOneAt.After(agg.latestNamedAt) ||
				(r.LastPlusOneAt.Equal(agg.latestNamedAt) && r.SubmissionID > agg.latestNamedSub) {
				agg.latestNamedAt = r.LastPlusOneAt
				agg.latestNamedSub = r.SubmissionID
				agg.latestNamedName = trimmed
			}
		}
	}

	type contributorBucket struct {
		key            string
		displayName    string
		isAnonymous    bool
		hasAuthor      bool
		hasCollector   bool
		materials      map[string]struct{}
		lastCreditedAt *time.Time
	}

	buckets := make(map[string]*contributorBucket)
	getOrCreateBucket := func(key, displayName string, isAnonymous bool) *contributorBucket {
		b := buckets[key]
		if b == nil {
			b = &contributorBucket{
				key:         key,
				displayName: displayName,
				isAnonymous: isAnonymous,
				materials:   make(map[string]struct{}),
			}
			buckets[key] = b
		}
		return b
	}

	// Map materialKey -> previous submission display name -> canonical display name
	// for purely named online users who later updated their public_display_name.
	namedAliasByMaterial := make(map[string]map[string]string)

	for _, agg := range byUser {
		canonicalName := canonicalContributorDisplayName(agg.latestNamedName)
		isAnon := agg.hasAnonymous || canonicalName == ""
		var bucket *contributorBucket
		if isAnon {
			handle, err := anonymousContributorHandle(salt, agg.userID)
			if err != nil {
				return nil, err
			}
			bucket = getOrCreateBucket("anon:"+agg.userID, handle, true)
		} else {
			bucket = getOrCreateBucket("named:"+canonicalName, canonicalName, false)
		}

		for _, sub := range agg.subs {
			matKey := normalizeContributionMaterialKey(sub.SHA256, "sub", sub.SubmissionID)
			bucket.materials[matKey] = struct{}{}
			if !isAnon {
				switch sub.AttributionRole {
				case "author":
					bucket.hasAuthor = true
				case "collector":
					bucket.hasCollector = true
				}
				prevName := canonicalContributorDisplayName(sub.PublicDisplayName)
				if prevName != "" && prevName != bucket.displayName {
					if namedAliasByMaterial[matKey] == nil {
						namedAliasByMaterial[matKey] = make(map[string]string)
					}
					namedAliasByMaterial[matKey][prevName] = bucket.displayName
				}
			}
		}

		if !agg.lastCreditedAt.IsZero() {
			t := agg.lastCreditedAt.UTC()
			if bucket.lastCreditedAt == nil || t.After(*bucket.lastCreditedAt) {
				bucket.lastCreditedAt = &t
			}
		}
	}

	for _, snap := range snapshots {
		matKey := normalizeContributionMaterialKey(snap.SHA256, "mat", snap.MaterialID)
		aliases := namedAliasByMaterial[matKey]

		for _, a := range snap.Attribution.Authors {
			name := canonicalContributorDisplayName(a)
			if name == "" {
				continue
			}
			if canonical, ok := aliases[name]; ok {
				name = canonical
			}
			bucket := getOrCreateBucket("named:"+name, name, false)
			bucket.materials[matKey] = struct{}{}
			bucket.hasAuthor = true
		}

		for _, c := range snap.Attribution.Collectors {
			name := canonicalContributorDisplayName(c)
			if name == "" {
				continue
			}
			if canonical, ok := aliases[name]; ok {
				name = canonical
			}
			bucket := getOrCreateBucket("named:"+name, name, false)
			bucket.materials[matKey] = struct{}{}
			bucket.hasCollector = true
		}
	}

	list := make([]*contributorBucket, 0, len(buckets))
	for _, b := range buckets {
		if len(b.materials) > 0 {
			list = append(list, b)
		}
	}

	sort.Slice(list, func(i, j int) bool {
		ci, cj := len(list[i].materials), len(list[j].materials)
		if ci != cj {
			return ci > cj
		}
		if list[i].lastCreditedAt != nil && list[j].lastCreditedAt != nil && !list[i].lastCreditedAt.Equal(*list[j].lastCreditedAt) {
			return list[i].lastCreditedAt.Before(*list[j].lastCreditedAt)
		}
		if list[i].displayName != list[j].displayName {
			return list[i].displayName < list[j].displayName
		}
		if list[i].isAnonymous != list[j].isAnonymous {
			return !list[i].isAnonymous
		}
		return list[i].key < list[j].key
	})

	if len(list) > 200 {
		list = list[:200]
	}

	result := make([]UnifiedContributorEntry, 0, len(list))
	for idx, b := range list {
		roles := make([]string, 0, 2)
		if !b.isAnonymous {
			if b.hasAuthor {
				roles = append(roles, "author")
			}
			if b.hasCollector {
				roles = append(roles, "collector")
			}
		}
		result = append(result, UnifiedContributorEntry{
			Rank:           idx + 1,
			DisplayName:    b.displayName,
			IsAnonymous:    b.isAnonymous,
			Roles:          roles,
			Count:          len(b.materials),
			LastCreditedAt: b.lastCreditedAt,
		})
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

	snapshotAttributions, err := queryActiveSnapshotAttributionsTx(r.Context(), tx)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is temporarily unavailable")
		return
	}
	historicalAcks := buildHistoricalAcknowledgements(snapshotAttributions)

	unifiedContributors, err := buildUnifiedContributors(allTimeSummaries, snapshotAttributions, h.leaderboardSalt)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE", "leaderboard is not configured")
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
		"contributors":                unifiedContributors,
		"as_of":                       h.now().UTC().Format(time.RFC3339),
	})
}
