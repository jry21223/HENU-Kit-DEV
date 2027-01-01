package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"henukit.dev/platform-core/internal/contract"
	"henukit.dev/platform-core/internal/verification"
)

func TestWriteVerificationCodeRequestErrorMapsRateLimitAndDependencySeparately(t *testing.T) {
	var logs bytes.Buffer
	handler := &Handler{logger: slog.New(slog.NewJSONHandler(&logs, nil))}

	t.Run("rate limited returns 429 with Retry-After and VERIFICATION_RATE_LIMITED", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "https://account.example/register/code", nil)
		deviceCookie := &http.Cookie{Name: "__Host-henukit_device", Value: "device-cookie"}

		handler.writeVerificationCodeRequestError(
			recorder,
			request,
			"register_verification_request",
			deviceCookie,
			&verification.RateLimitError{RetryAfter: 44100 * time.Millisecond},
		)

		if recorder.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 429", recorder.Code)
		}
		if got := recorder.Header().Get("Retry-After"); got != "45" {
			t.Fatalf("Retry-After = %q, want 45", got)
		}
		if got := recorder.Header().Get("Set-Cookie"); got == "" {
			t.Fatal("expected device cookie to be preserved on 429")
		}
		var envelope contract.ErrorEnvelope
		if err := json.NewDecoder(recorder.Body).Decode(&envelope); err != nil {
			t.Fatalf("decode error envelope: %v", err)
		}
		if envelope.Error.Code != "VERIFICATION_RATE_LIMITED" {
			t.Fatalf("error code = %q, want VERIFICATION_RATE_LIMITED", envelope.Error.Code)
		}
	})

	t.Run("dependency failure returns 503 with VERIFICATION_UNAVAILABLE", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "https://account.example/register/code", nil)

		handler.writeVerificationCodeRequestError(
			recorder,
			request,
			"register_verification_request",
			nil,
			verification.ErrDependency,
		)

		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", recorder.Code)
		}
		if got := recorder.Header().Get("Retry-After"); got != "" {
			t.Fatalf("Retry-After = %q, want empty on 503", got)
		}
		var envelope contract.ErrorEnvelope
		if err := json.NewDecoder(recorder.Body).Decode(&envelope); err != nil {
			t.Fatalf("decode error envelope: %v", err)
		}
		if envelope.Error.Code != "VERIFICATION_UNAVAILABLE" {
			t.Fatalf("error code = %q, want VERIFICATION_UNAVAILABLE", envelope.Error.Code)
		}
	})

	t.Run("random source failure returns 503 RANDOM_SOURCE_UNAVAILABLE", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "https://account.example/register/code", nil)

		handler.writeVerificationCodeRequestError(
			recorder,
			request,
			"register_verification_request",
			nil,
			verification.ErrRandomSource,
		)

		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", recorder.Code)
		}
		var envelope contract.ErrorEnvelope
		if err := json.NewDecoder(recorder.Body).Decode(&envelope); err != nil {
			t.Fatalf("decode error envelope: %v", err)
		}
		if envelope.Error.Code != "RANDOM_SOURCE_UNAVAILABLE" {
			t.Fatalf("error code = %q, want RANDOM_SOURCE_UNAVAILABLE", envelope.Error.Code)
		}
	})
}

func TestWriteFlowErrorIncludesRetryAfterOnRateLimit(t *testing.T) {
	handler := &Handler{logger: slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil))}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "https://account.example/api/v1/auth/email-codes", nil)

	handler.writeFlowError(recorder, request, &verification.RateLimitError{RetryAfter: 59 * time.Second})

	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", recorder.Code)
	}
	if got := recorder.Header().Get("Retry-After"); got != "59" {
		t.Fatalf("Retry-After = %q, want 59", got)
	}
	var envelope contract.ErrorEnvelope
	if err := json.NewDecoder(recorder.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if envelope.Error.Code != "RATE_LIMITED" {
		t.Fatalf("error code = %q, want RATE_LIMITED", envelope.Error.Code)
	}
}
