package servicetoken

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestGenerateAndValidateTokenFormat(t *testing.T) {
	plaintext, prefix, hash, err := GeneratePlaintext()
	if err != nil {
		t.Fatalf("GeneratePlaintext() error = %v", err)
	}
	if !strings.HasPrefix(plaintext, TokenPrefix) {
		t.Fatalf("plaintext missing prefix %q", TokenPrefix)
	}
	if !ValidTokenFormat(plaintext) {
		t.Fatalf("ValidTokenFormat rejected generated token")
	}
	if !strings.HasPrefix(plaintext, prefix) || len(prefix) != len(TokenPrefix)+DisplaySuffixChars {
		t.Fatalf("unexpected display prefix %q", prefix)
	}
	if HashToken(plaintext) != hash {
		t.Fatal("HashToken mismatch")
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(plaintext, TokenPrefix))
	if err != nil || len(decoded) != TokenRandomBytes {
		t.Fatalf("decoded token len = %d, err = %v", len(decoded), err)
	}

	for _, bad := range []string{
		"",
		"hkw_" + strings.TrimPrefix(plaintext, TokenPrefix),
		"wrong_" + strings.TrimPrefix(plaintext, TokenPrefix),
		"hkst_short",
		"hkst_" + strings.Repeat("A", 42),
		plaintext + " ",
		plaintext + "\n",
		"hkst_" + strings.Repeat("!", 43),
	} {
		if ValidTokenFormat(bad) {
			t.Fatalf("ValidTokenFormat accepted invalid token %q", bad)
		}
	}
}

func TestNormalizeEnabledScopesRegistryEnforcement(t *testing.T) {
	got, err := NormalizeEnabledScopes([]string{
		ScopeQuizcraftWorkshopPublish,
		ScopeQuizcraftWorkshopRead,
		ScopeQuizcraftWorkshopPublish,
		ScopeQuizcraftWorkshopWrite,
	})
	if err != nil {
		t.Fatalf("NormalizeEnabledScopes error = %v", err)
	}
	want := []string{ScopeQuizcraftWorkshopRead, ScopeQuizcraftWorkshopWrite, ScopeQuizcraftWorkshopPublish}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeEnabledScopes = %v, want %v", got, want)
	}

	// Registered-but-disabled product scopes MUST fail with ErrScopeDisabled.
	for _, disabled := range []string{"library.read", "library.manage", "food.read", "food.review", "notice.read", "career.read"} {
		_, err := NormalizeEnabledScopes([]string{disabled})
		if !errors.Is(err, ErrScopeDisabled) {
			t.Fatalf("disabled scope %q err = %v, want ErrScopeDisabled", disabled, err)
		}
	}

	// Unregistered or malformed scopes MUST fail closed.
	for _, bad := range [][]string{
		{},
		{"platform.operations.read"},
		{"console.overview.read"},
		{"account.membership.write"},
		{ScopeQuizcraftWorkshopRead, "library.read"},
		{ScopeQuizcraftWorkshopRead, "platform.operations.write"},
		{"INVALID"},
		{""},
	} {
		if _, err := NormalizeEnabledScopes(bad); err == nil {
			t.Fatalf("NormalizeEnabledScopes(%v) succeeded, want error", bad)
		}
	}
}

func TestRegisteredScopesReflectsInitialRollout(t *testing.T) {
	enabled := RegisteredScopes(true)
	if len(enabled) != 3 {
		t.Fatalf("enabled scopes count = %d, want 3", len(enabled))
	}
	for _, spec := range enabled {
		if spec.ProductKey != "quizcraft" || !spec.Enabled {
			t.Fatalf("unexpected enabled scope in initial rollout: %+v", spec)
		}
	}
	all := RegisteredScopes(false)
	if len(all) <= len(enabled) {
		t.Fatalf("expected disabled future product extension slots in registry, got %d total", len(all))
	}
}

func TestValidName(t *testing.T) {
	for _, good := range []string{"owner-automation", "macbook.2026_q4", "ops-1"} {
		if !ValidName(good) {
			t.Fatalf("ValidName(%q) = false, want true", good)
		}
	}
	for _, bad := range []string{"", "a", "-bad", "bad-", "UPPER", "has space", "a/b"} {
		if ValidName(bad) {
			t.Fatalf("ValidName(%q) = true, want false", bad)
		}
	}
}
