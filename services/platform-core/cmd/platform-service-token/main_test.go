package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"strings"
	"testing"

	"henukit.dev/platform-core/internal/servicetoken"
)

func TestHelpNeverPrintsDatabaseSecret(t *testing.T) {
	t.Setenv("PLATFORM_CORE_DATABASE_URL", "postgres://platform:DO_NOT_PRINT_SECRET@localhost:5432/platform")
	for _, args := range [][]string{{"-h"}, {"mint", "-h"}, {"list", "-h"}, {"revoke", "-h"}, {"scopes", "-h"}} {
		var stdout, stderr bytes.Buffer
		err := run(context.Background(), args, &stdout, &stderr)
		if !errors.Is(err, flag.ErrHelp) {
			t.Fatalf("run(%v) err = %v, want flag.ErrHelp", args, err)
		}
		combined := stdout.String() + stderr.String()
		if strings.Contains(combined, "DO_NOT_PRINT_SECRET") {
			t.Fatalf("run(%v) leaked database URL secret", args)
		}
	}
}

func TestScopesSubcommandListsEnabledAndReservedScopes(t *testing.T) {
	t.Setenv("PLATFORM_CORE_DATABASE_URL", "")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"scopes", "--enabled-only", "--json"}, &stdout, &stderr); err != nil {
		t.Fatalf("scopes --enabled-only --json error = %v", err)
	}
	var enabled []servicetoken.ScopeSpec
	if err := json.Unmarshal(stdout.Bytes(), &enabled); err != nil {
		t.Fatalf("unmarshal enabled scopes: %v", err)
	}
	if len(enabled) != 3 {
		t.Fatalf("enabled scopes = %d, want 3", len(enabled))
	}
	for _, s := range enabled {
		if s.ProductKey != "quizcraft" || !s.Enabled {
			t.Fatalf("unexpected enabled scope: %+v", s)
		}
	}

	stdout.Reset()
	if err := run(context.Background(), []string{"scopes"}, &stdout, &stderr); err != nil {
		t.Fatalf("scopes table error = %v", err)
	}
	if !strings.Contains(stdout.String(), "quizcraft.workshop.read") || !strings.Contains(stdout.String(), "library.read") {
		t.Fatalf("scopes table missing expected entries:\n%s", stdout.String())
	}
}

func TestValidationBeforeDatabaseConnect(t *testing.T) {
	t.Setenv("PLATFORM_CORE_DATABASE_URL", "")
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"mint", "--name", "INVALID NAME", "--scopes", "quizcraft.workshop.read"}, &stdout, &stderr); err == nil {
		t.Fatal("invalid name accepted")
	}
	if err := run(context.Background(), []string{"mint", "--name", "valid-name", "--scopes", "library.read"}, &stdout, &stderr); err == nil {
		t.Fatal("disabled scope accepted")
	}
	if err := run(context.Background(), []string{"mint", "--name", "valid-name", "--scopes", "platform.operations.write"}, &stdout, &stderr); err == nil {
		t.Fatal("unregistered scope accepted")
	}
	if err := run(context.Background(), []string{"mint", "--name", "valid-name"}, &stdout, &stderr); err == nil {
		t.Fatal("empty scopes accepted")
	}
	if err := run(context.Background(), []string{"revoke"}, &stdout, &stderr); err == nil {
		t.Fatal("revoke without id or name accepted")
	}
	if err := run(context.Background(), []string{"revoke", "--id", "1", "--name", "foo"}, &stdout, &stderr); err == nil {
		t.Fatal("revoke with both id and name accepted")
	}
}
