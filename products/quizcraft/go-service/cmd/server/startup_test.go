package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
)

func TestVerifyPracticeRefusesAlternateDatabaseRoutes(t *testing.T) {
	if os.Getenv("QUIZCRAFT_TEST_VERIFY") == "1" {
		os.Args = []string{"quizcraft", "verify-practice"}
		main()
		return
	}
	// A live loopback listener makes an unintended fallback observable.
	trap, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer trap.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestVerifyPracticeRefusesAlternateDatabaseRoutes$")
	cmd.Env = []string{"QUIZCRAFT_TEST_VERIFY=1", "DATABASE_URL=postgres://probe:private@" + trap.Addr().String() + "/other?sslmode=disable"}
	out, err := cmd.CombinedOutput()
	if err == nil || ctx.Err() != nil || !strings.Contains(string(out), "reason=target") || strings.Contains(string(out), "private") {
		t.Fatal("wrong database did not fail fast with a redacted target alert")
	}
}

// Exercise the server entrypoint against a synthetic PostgreSQL endpoint.
// PostgreSQL is still starting on the first connection. A second connection must follow
// after a delay and a permanent auth refusal must stop any further retries.
func TestServerRetriesStartupButStopsAtAuthorization(t *testing.T) {
	if os.Getenv("QUIZCRAFT_TEST_START") == "1" {
		os.Args = []string{"quizcraft"}
		main()
		return
	}
	db, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServerRetriesStartupButStopsAtAuthorization$")
	cmd.Env = []string{"QUIZCRAFT_TEST_START=1", "DATABASE_URL=postgres://probe:private@" + db.Addr().String() + "/quizcraft_v2?sslmode=disable", "QUIZCRAFT_HTTP_ADDR=127.0.0.1:0"}
	var output bytes.Buffer
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = cmd.Wait()
		logs := output.String()
		if !strings.Contains(logs, "quizcraft_database_wait") || !strings.Contains(logs, "ALERT quizcraft_startup_blocked reason=authorization attempt=2") || strings.Contains(logs, "private") {
			t.Error("expected one retry and a redacted terminal authorization alert")
		}
	}()
	for i := 0; i < 2; i++ {
		_ = db.SetDeadline(time.Now().Add(3 * time.Second))
		conn, err := db.Accept()
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		backend := pgproto3.NewBackend(conn, conn)
		if _, err := backend.ReceiveStartupMessage(); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		code := "57P03"
		if i == 1 {
			code = "28P01"
		}
		backend.Send(&pgproto3.ErrorResponse{Severity: "FATAL", Code: code, Message: "private test diagnostic"})
		if err := backend.Flush(); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		conn.Close()
	}
	_ = db.SetDeadline(time.Now().Add(2500 * time.Millisecond))
	if conn, err := db.Accept(); err == nil {
		conn.Close()
		t.Fatal("permanent refusal retried")
	} else if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
}
