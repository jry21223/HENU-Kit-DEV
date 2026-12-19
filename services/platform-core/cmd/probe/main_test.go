package main

import (
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
)

func TestProbeRequiresExplicitOptInAndSyntheticKey(t *testing.T) {
	t.Setenv("PLATFORM_PROBE_ENABLED", "")
	t.Setenv("PLATFORM_PROBE_NAMESPACE", uuid.NewString())
	if _, err := run(t.Context(), []string{"register", "42", "1"}); !errors.Is(err, errDisabled) {
		t.Fatal("probe active by default")
	}
	t.Setenv("PLATFORM_PROBE_ENABLED", "1")
	for _, args := range [][]string{nil, {"register", "document.pdf", "1"}, {"status", "1", "0"}, {"register", "1", "1", "extra"}, {"publish", "1"}, {"new-subscriber"}} {
		if _, err := run(t.Context(), args); !errors.Is(err, errUsage) {
			t.Fatalf("accepted invalid command %v: %v", args, err)
		}
	}
	t.Setenv("PLATFORM_PROBE_NAMESPACE", "*")
	if _, err := run(t.Context(), []string{"work"}); !errors.Is(err, errUsage) {
		t.Fatal("wildcard namespace allowed")
	}
}

func TestCommandCanRegisterAndReadWithNoBroker(t *testing.T) {
	if os.Getenv("PLATFORM_PROBE_DB_PORT") == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	t.Setenv("PLATFORM_PROBE_ENABLED", "1")
	t.Setenv("PLATFORM_PROBE_NAMESPACE", uuid.NewString())
	t.Setenv("PLATFORM_PROBE_NATS_PORT", "")
	first, err := run(t.Context(), []string{"register", "42", "1"})
	if err != nil {
		t.Fatal(err)
	}
	read, err := run(t.Context(), []string{"status", "42", "1"})
	if err != nil || read != first || read == "" {
		t.Fatalf("request not visible after reconnect: %v", err)
	}
}
