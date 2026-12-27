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
	if defaults.MaxTokens != 2048 {
		t.Fatalf("MaxTokens = %d, want 2048", defaults.MaxTokens)
	}
	if defaults.DisableThinking != nil {
		t.Fatalf("DisableThinking = %v, want nil when unset", *defaults.DisableThinking)
	}
	if defaults.UserRPM != 0 || defaults.UserDailyLimit != 0 ||
		defaults.AnonRPM != 0 || defaults.AnonDailyLimit != 0 ||
		defaults.IPRPM != 0 || defaults.IPDailyLimit != 0 {
		t.Fatalf("expected all rate limit defaults to be 0 (unlimited), got %+v", defaults)
	}

	env := map[string]string{
		"PRACTICE_AI_BASE_URL":   "https://upstream.example/v1",
		"PRACTICE_AI_API_KEY":    "test-only-key",
		"PRACTICE_AI_RPM_USER":   "12",
		"PRACTICE_AI_DAILY_USER": "80",
		"PRACTICE_AI_RPM_ANON":   "0",
		"PRACTICE_AI_DAILY_ANON": "-5",
		"PRACTICE_AI_RPM_IP":     "30",
		"PRACTICE_AI_DAILY_IP":   "200",
	}
	optIn := practiceAIFromEnv(func(k string) string { return env[k] })
	if !optIn.Enabled {
		t.Fatal("expected practice AI enabled when URL and key are configured")
	}
	if optIn.UserRPM != 12 || optIn.UserDailyLimit != 80 || optIn.AnonRPM != 0 || optIn.AnonDailyLimit != 0 || optIn.IPRPM != 30 || optIn.IPDailyLimit != 200 {
		t.Fatalf("unexpected opt-in quotas: %+v", optIn)
	}
}

func TestPracticeAIDisableThinkingEnvParsing(t *testing.T) {
	cases := []struct {
		raw  string
		want *bool
	}{
		{"", nil},
		{"maybe", nil},
		{"1", boolPtr(true)},
		{" TRUE ", boolPtr(true)},
		{"on", boolPtr(true)},
		{"yes", boolPtr(true)},
		{"0", boolPtr(false)},
		{" False ", boolPtr(false)},
		{"off", boolPtr(false)},
		{"no", boolPtr(false)},
	}
	for _, tc := range cases {
		cfg := practiceAIFromEnv(func(k string) string {
			if k == "PRACTICE_AI_DISABLE_THINKING" {
				return tc.raw
			}
			return ""
		})
		if tc.want == nil && cfg.DisableThinking != nil {
			t.Fatalf("raw=%q: got %v, want nil", tc.raw, *cfg.DisableThinking)
		}
		if tc.want != nil && (cfg.DisableThinking == nil || *cfg.DisableThinking != *tc.want) {
			t.Fatalf("raw=%q: got %v, want %v", tc.raw, cfg.DisableThinking, *tc.want)
		}
	}
}

func boolPtr(v bool) *bool { return &v }
