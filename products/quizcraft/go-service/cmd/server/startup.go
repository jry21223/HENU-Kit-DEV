package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/url"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	quizcraft "henukit.dev/quizcraft"
)

var errTarget = errors.New("unexpected Practice database target")

// Keep the reviewed Docker host route and native loopback development route.
// Do not try a second host, even if it has a database with the same name.
func practicePool(ctx context.Context, raw string) (*pgxpool.Pool, error) {
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "postgres" && target.Scheme != "postgresql") ||
		target.Path != "/"+quizcraft.QuizcraftV2DatabaseName || target.Fragment != "" ||
		(target.RawQuery != "" && target.RawQuery != "sslmode=disable") {
		return nil, errTarget
	}
	switch target.Hostname() {
	case "host.docker.internal", "localhost", "127.0.0.1", "::1":
	default:
		return nil, errTarget
	}
	cfg, err := pgxpool.ParseConfig(raw)
	if err != nil || cfg.ConnConfig.Host != target.Hostname() || cfg.ConnConfig.Database != quizcraft.QuizcraftV2DatabaseName {
		return nil, errTarget
	}
	host, port := cfg.ConnConfig.Host, cfg.ConnConfig.Port
	for _, fallback := range cfg.ConnConfig.Fallbacks {
		if fallback.Host != host || fallback.Port != port {
			return nil, errTarget
		}
	}
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		var database string
		var serverPort int
		if err := conn.QueryRow(ctx, "SELECT current_database(), current_setting('port')::int").Scan(&database, &serverPort); err != nil {
			return err
		}
		if database != quizcraft.QuizcraftV2DatabaseName || (host == "host.docker.internal" && serverPort != int(port)) {
			return errTarget
		}
		return nil
	}
	return pgxpool.NewWithConfig(ctx, cfg)
}

// Only transport failures and PostgreSQL startup states can heal by waiting.
// Never pass raw driver errors, addresses or connection strings to the logger.
func startupFailure(err error) (string, bool) {
	var pg *pgconn.PgError
	var dns *net.DNSError
	var network *net.OpError
	switch {
	case errors.Is(err, errTarget):
		return "target", false
	case errors.Is(err, quizcraft.ErrPracticePrivileges):
		return "authorization", false
	case errors.Is(err, quizcraft.ErrPracticeSchema):
		return "schema", false
	case errors.Is(err, quizcraft.ErrNoScorableBank):
		return "no_scorable_bank", false
	case errors.As(err, &pg):
		switch pg.Code {
		case "28P01", "28000", "42501":
			return "authorization", false
		case "3D000":
			return "target", false
		case "42P01", "42703", "3F000":
			return "schema", false
		case "57P03", "57P01", "53300":
			return "postgres_starting", true
		}
	case errors.As(err, &dns):
		return "dns", true
	case errors.Is(err, syscall.ECONNREFUSED):
		return "listener", true
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", true
	case errors.As(err, &network), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "network", true
	}
	return "preflight", false
}

func startPractice(ctx context.Context, raw string, verify bool, writes bool) (*pgxpool.Pool, quizcraft.PracticeProbeReport) {
	var report quizcraft.PracticeProbeReport
	pool, err := practicePool(ctx, raw)
	if err != nil {
		log.Print("ALERT quizcraft_startup_blocked reason=target")
		return nil, report
	}
	delays := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second}
	for attempt := 1; ; attempt++ {
		check, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = quizcraft.CheckPracticeReadiness(check, pool)
		if err == nil && (verify || writes) {
			report, err = quizcraft.VerifyPracticeFlow(check, pool)
		}
		cancel()
		if err == nil {
			log.Printf("quizcraft_database_ready attempt=%d", attempt)
			return pool, report
		}
		reason, retry := startupFailure(err)
		if !verify && retry && attempt <= len(delays) && ctx.Err() == nil {
			delay := delays[attempt-1]
			log.Printf("quizcraft_database_wait reason=%s attempt=%d delay=%s", reason, attempt, delay)
			select {
			case <-time.After(delay):
				continue
			case <-ctx.Done():
			}
		}
		log.Printf("ALERT quizcraft_startup_blocked reason=%s attempt=%d", reason, attempt)
		pool.Close()
		return nil, report
	}
}
