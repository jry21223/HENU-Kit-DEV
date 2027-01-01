package main

import "testing"

func TestOptionalBoolEnv(t *testing.T) {
	t.Setenv("LIBRARY_CHANGE_REQUESTS_READY", "")
	if value := optionalBoolEnv("LIBRARY_CHANGE_REQUESTS_READY"); value != nil {
		t.Fatalf("unset value = %v, want nil", *value)
	}
	t.Setenv("LIBRARY_CHANGE_REQUESTS_READY", "true")
	if value := optionalBoolEnv("LIBRARY_CHANGE_REQUESTS_READY"); value == nil || !*value {
		t.Fatal("true value was not enabled")
	}
	t.Setenv("LIBRARY_CHANGE_REQUESTS_READY", "false")
	if value := optionalBoolEnv("LIBRARY_CHANGE_REQUESTS_READY"); value == nil || *value {
		t.Fatal("false value was not disabled")
	}
}
