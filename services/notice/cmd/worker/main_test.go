package main

import (
	"testing"
	"time"
)

func TestDeliveryTimeout(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  time.Duration
	}{
		{"", 30 * time.Second},
		{"invalid", 30 * time.Second},
		{"3", 5 * time.Second},
		{"5", 5 * time.Second},
		{" 45 ", 45 * time.Second},
		{"60", 60 * time.Second},
		{"90", 60 * time.Second},
	} {
		if got := deliveryTimeout(tc.input); got != tc.want {
			t.Errorf("deliveryTimeout(%q) = %s, want %s", tc.input, got, tc.want)
		}
	}
}
