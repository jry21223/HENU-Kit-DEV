package quizcraft

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Release catalog fingerprints are derived from the accepted exact migration
// stream on PostgreSQL16. Ownership and OIDs are deliberately not schema shape.
//
//go:embed db/release/catalog.sql
var releaseCatalogSQL string

var releaseCatalogFingerprints = map[string]string{
	"000015": "fa48a71d33c61c4ffae52a1f8134fff973ee0a30bd870cf5fe427042fe19ef5d",
	"000016": "9275c28784c8c5ae62b2da8cf207a49767e01e3a01e6911d696563a64a528433",
}
var releaseSnapshotPattern = regexp.MustCompile(`^[0-9A-F]+-[0-9A-F]+-[0-9]+$`)

type ReleaseDatabaseIdentity struct {
	Database string    `json:"database"`
	OID      uint32    `json:"oid"`
	Started  time.Time `json:"started"`
	Port     int       `json:"port"`
	Version  int       `json:"version"`
}
type ReleaseSchemaState struct {
	Version       string            `json:"version"`
	History       []SchemaMigration `json:"history"`
	HistorySHA256 string            `json:"history_sha256"`
	CatalogSHA256 string            `json:"catalog_sha256"`
}
type ReleaseState struct {
	Format                        string                  `json:"format"`
	DatabaseIdentity              ReleaseDatabaseIdentity `json:"database_identity"`
	Schema                        ReleaseSchemaState      `json:"schema"`
	RequiresEnglishTrainingDataV1 bool                    `json:"requires_english_training_data_v1"`
}

// ReadReleaseState recognizes only the two reviewed tracked release schemas.
// It never adopts history, creates tables, accepts SQL, or changes a fact.
// The command boundary additionally requires the independently owned V2 target.
func ReadReleaseState(ctx context.Context, pool *pgxpool.Pool, directory, snapshot string) (ReleaseState, error) {
	return readReleaseState(ctx, pool, directory, snapshot, nil)
}

// ReadReleaseStateForMedia checks the intersection of the verified consumer
// inventories inside the read-only snapshot. No authored references leave Core.
func ReadReleaseStateForMedia(ctx context.Context, pool *pgxpool.Pool, directory, snapshot string, available []string) (ReleaseState, error) {
	media := make(map[string]bool, len(available))
	for _, key := range available {
		decoded, err := hex.DecodeString(key)
		if err != nil || len(decoded) != sha256.Size || media[key] {
			return ReleaseState{}, errors.New("invalid release audio inventory")
		}
		media[key] = true
	}
	return readReleaseState(ctx, pool, directory, snapshot, media)
}

func readReleaseState(ctx context.Context, pool *pgxpool.Pool, directory, snapshot string, media map[string]bool) (ReleaseState, error) {
	var state ReleaseState
	if pool == nil {
		return state, errors.New("release target is required")
	}
	if snapshot != "" && !releaseSnapshotPattern.MatchString(snapshot) {
		return state, errors.New("invalid release snapshot")
	}
	sources, err := readMigrationSources(os.DirFS(directory), directory)
	if err != nil {
		return state, err
	}
	if len(sources) != 16 {
		return state, errors.New("unknown release migration source inventory")
	}
	for i, s := range sources {
		if s.Version != fmt.Sprintf("%06d", i+1) {
			return state, errors.New("noncontiguous release source inventory")
		}
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return state, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if snapshot != "" {
		if _, err = tx.Exec(ctx, "SET TRANSACTION SNAPSHOT '"+snapshot+"'"); err != nil {
			return state, err
		}
	}
	if _, err = tx.Exec(ctx, `SET LOCAL search_path=public,pg_catalog`); err != nil {
		return state, err
	}
	if err = tx.QueryRow(ctx, `SELECT current_database(),(SELECT oid FROM pg_database WHERE datname=current_database()),pg_postmaster_start_time(),current_setting('port')::int,current_setting('server_version_num')::int`).Scan(&state.DatabaseIdentity.Database, &state.DatabaseIdentity.OID, &state.DatabaseIdentity.Started, &state.DatabaseIdentity.Port, &state.DatabaseIdentity.Version); err != nil {
		return state, err
	}
	if state.DatabaseIdentity.Version < 160000 || state.DatabaseIdentity.Version >= 170000 {
		return state, errors.New("release state requires PostgreSQL16")
	}
	rows, err := tx.Query(ctx, `SELECT version,filename,source_sha256 FROM public.quizcraft_schema_migrations ORDER BY version`)
	if err != nil {
		return state, err
	}
	for rows.Next() {
		var s SchemaMigration
		if err = rows.Scan(&s.Version, &s.File, &s.SHA256); err != nil {
			rows.Close()
			return state, err
		}
		state.Schema.History = append(state.Schema.History, s)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return state, err
	}
	rows.Close()
	n := len(state.Schema.History)
	if n != 15 && n != 16 {
		return state, errors.New("unknown release history")
	}
	for i, s := range state.Schema.History {
		if s != sources[i].SchemaMigration {
			return state, errors.New("release history differs from exact source")
		}
	}
	state.Schema.Version = state.Schema.History[n-1].Version
	body, err := json.Marshal(state.Schema.History)
	if err != nil {
		return state, err
	}
	sum := sha256.Sum256(body)
	state.Schema.HistorySHA256 = hex.EncodeToString(sum[:])
	rows, err = tx.Query(ctx, releaseCatalogSQL)
	if err != nil {
		return state, err
	}
	h := sha256.New()
	for rows.Next() {
		var record string
		if err = rows.Scan(&record); err != nil {
			rows.Close()
			return state, err
		}
		_, _ = h.Write([]byte(record + "\n"))
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return state, err
	}
	rows.Close()
	state.Schema.CatalogSHA256 = hex.EncodeToString(h.Sum(nil))
	if state.Schema.CatalogSHA256 != releaseCatalogFingerprints[state.Schema.Version] {
		return state, errors.New("release catalog is not a known healthy schema")
	}
	if n == 16 {
		// Include drafts and retired versions: a learner may still have a pinned session.
		rows, err = tx.Query(ctx, `SELECT DISTINCT document #>> '{unit,media,sha256}' AS digest
			FROM quizcraft_training_unit_versions ORDER BY digest`)
		if err != nil {
			return state, err
		}
		references, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return state, err
		}
		for _, digest := range references {
			if media != nil && !media[digest] {
				return state, errors.New("release does not contain all required listening audio")
			}
			asset, readErr := trainingMedia.ReadFile("media/" + digest + ".mp3")
			if readErr != nil || hash(asset) != digest {
				return state, errors.New("pinned listening audio unavailable in candidate Core")
			}
		}
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM quizcraft_training_units) OR EXISTS(SELECT 1 FROM quizcraft_training_unit_versions) OR EXISTS(SELECT 1 FROM quizcraft_training_members) OR EXISTS(SELECT 1 FROM quizcraft_training_sessions) OR EXISTS(SELECT 1 FROM quizcraft_training_outcomes) OR EXISTS(SELECT 1 FROM quizcraft_training_disclosures) OR EXISTS(SELECT 1 FROM quizcraft_practice_sessions WHERE purpose='training')`).Scan(&state.RequiresEnglishTrainingDataV1)
		if err != nil {
			return state, err
		}
	}
	state.Format = "quizcraft-release-state-v1"
	if err = tx.Commit(ctx); err != nil {
		return ReleaseState{}, err
	}
	return state, nil
}
