package config

import "testing"

func TestPracticeAIFromEnvDefaultsUnlimitedAndAllowsOptInQuotas(t *testing.T) {
	defaults := practiceAIFromEnv(func(string) string { return "" })
	if defaults.Enabled {
		t.Fatal("expected practice AI disabled when URL/key are unset")
	}
	if defaults.Model != "deepseek-flash" {
		t.Fatalf("Model = %q, want deepseek-flash", defaults.Model)
	}
	if defaults.ReasoningEffort != "medium" {
		t.Fatalf("ReasoningEffort = %q, want medium", defaults.ReasoningEffort)
	}
	if defaults.MaxTokens != 65536 {
		t.Fatalf("MaxTokens = %d, want 65536", defaults.MaxTokens)
	}
	if defaults.TimeoutSeconds != 120 {
		t.Fatalf("TimeoutSeconds = %d, want 120", defaults.TimeoutSeconds)
	}
	if defaults.UserRPM != 0 || defaults.UserDailyLimit != 0 ||
		defaults.AnonRPM != 0 || defaults.AnonDailyLimit != 0 ||
		defaults.IPRPM != 0 || defaults.IPDailyLimit != 0 {
		t.Fatalf("expected all rate limit defaults to be 0 (unlimited), got %+v", defaults)
	}

	env := map[string]string{
		"PRACTICE_AI_BASE_URL":        "https://upstream.example/v1",
		"PRACTICE_AI_API_KEY":         "test-only-key",
		"PRACTICE_AI_TIMEOUT_SECONDS": "150",
		"PRACTICE_AI_MAX_TOKENS":      "65536",
		"PRACTICE_AI_RPM_USER":        "12",
		"PRACTICE_AI_DAILY_USER":      "80",
		"PRACTICE_AI_RPM_ANON":        "0",
		"PRACTICE_AI_DAILY_ANON":      "-5",
		"PRACTICE_AI_RPM_IP":          "30",
		"PRACTICE_AI_DAILY_IP":        "200",
	}
	optIn := practiceAIFromEnv(func(k string) string { return env[k] })
	if !optIn.Enabled {
		t.Fatal("expected practice AI enabled when URL and key are configured")
	}
	if optIn.TimeoutSeconds != 150 || optIn.MaxTokens != 65536 {
		t.Fatalf("unexpected timeout/max_tokens: timeout=%d max_tokens=%d", optIn.TimeoutSeconds, optIn.MaxTokens)
	}
	if optIn.UserRPM != 12 || optIn.UserDailyLimit != 80 || optIn.AnonRPM != 0 || optIn.AnonDailyLimit != 0 || optIn.IPRPM != 30 || optIn.IPDailyLimit != 200 {
		t.Fatalf("unexpected opt-in quotas: %+v", optIn)
	}

	clamped := practiceAIFromEnv(func(k string) string {
		switch k {
		case "PRACTICE_AI_TIMEOUT_SECONDS":
			return "999"
		case "PRACTICE_AI_MAX_TOKENS":
			return "999999"
		default:
			return ""
		}
	})
	if clamped.TimeoutSeconds != 180 || clamped.MaxTokens != 65536 {
		t.Fatalf("unexpected upper clamp: timeout=%d max_tokens=%d", clamped.TimeoutSeconds, clamped.MaxTokens)
	}
}

func TestPracticeAIReasoningEffortEnvParsing(t *testing.T) {
	cases := []struct {
		model string
		raw   string
		want  string
	}{
		{"deepseek-flash", "", "medium"},
		{"deepseek-flash", "invalid", "medium"},
		{"deepseek-flash", "none", "none"},
		{"deepseek-flash", " LOW ", "low"},
		{"deepseek-flash", "Medium", "medium"},
		{"deepseek-flash", "high", "high"},
		{"deepseek-flash", "MAX", "max"},
		{"gpt-4o-mini", "", ""},
		{"gpt-4o-mini", "invalid", ""},
		{"gpt-4o-mini", "high", "high"},
		{"gpt-4o-mini", "none", "none"},
	}
	for _, tc := range cases {
		cfg := practiceAIFromEnv(func(k string) string {
			switch k {
			case "PRACTICE_AI_MODEL":
				return tc.model
			case "PRACTICE_AI_REASONING_EFFORT":
				return tc.raw
			default:
				return ""
			}
		})
		if cfg.ReasoningEffort != tc.want {
			t.Fatalf("model=%q raw=%q: got %q, want %q", tc.model, tc.raw, cfg.ReasoningEffort, tc.want)
		}
	}
}

func TestPracticeAICacheConfigDefaultsAndOverrides(t *testing.T) {
	defaults := practiceAIFromEnv(func(string) string { return "" })
	if !defaults.CacheEnabled {
		t.Fatal("expected CacheEnabled to default to true")
	}
	if defaults.PromptVersion != "v1" {
		t.Fatalf("PromptVersion = %q, want v1", defaults.PromptVersion)
	}
	if defaults.CacheTTLDays != 180 {
		t.Fatalf("CacheTTLDays = %d, want 180", defaults.CacheTTLDays)
	}

	for _, rawOff := range []string{"0", "false", "FALSE", "off", "no"} {
		cfg := practiceAIFromEnv(func(k string) string {
			if k == "PRACTICE_AI_CACHE_ENABLED" {
				return rawOff
			}
			return ""
		})
		if cfg.CacheEnabled {
			t.Fatalf("PRACTICE_AI_CACHE_ENABLED=%q should disable cache", rawOff)
		}
	}

	custom := practiceAIFromEnv(func(k string) string {
		switch k {
		case "PRACTICE_AI_CACHE_ENABLED":
			return "true"
		case "PRACTICE_AI_PROMPT_VERSION":
			return " v2-spring "
		case "PRACTICE_AI_CACHE_TTL_DAYS":
			return "90"
		default:
			return ""
		}
	})
	if !custom.CacheEnabled || custom.PromptVersion != "v2-spring" || custom.CacheTTLDays != 90 {
		t.Fatalf("unexpected custom cache config: %+v", custom)
	}

	clamped := practiceAIFromEnv(func(k string) string {
		switch k {
		case "PRACTICE_AI_CACHE_TTL_DAYS":
			return "9999"
		case "PRACTICE_AI_PROMPT_VERSION":
			return "   "
		default:
			return ""
		}
	})
	if clamped.CacheTTLDays != 365 || clamped.PromptVersion != "v1" {
		t.Fatalf("unexpected clamped cache config: %+v", clamped)
	}
}
