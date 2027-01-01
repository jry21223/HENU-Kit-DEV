package practice

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const validPracticeSessionEnvelope = `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter_id":"ch01","chapter":"基础","content":"服务端选择的题目","options":["甲","乙"]}]}}`

const validPracticeAnswerEnvelope = `{"request_id":"req_core_answer","data":{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","correct":false,"replayed":false,"expected_answer":1,"analysis":"服务端讲解"}}`

const validPracticeFeedbackEnvelope = `{"request_id":"req_core_feedback","data":{"operation_id":"77777777-7777-4777-8777-777777777777","state":"succeeded","idempotency_key":"feedback-retry-key-000001","request_id":"req_core_feedback","resource_id":"88888888-8888-4888-8888-888888888888"}}`

func TestValidatePracticeSessionEnvelopeRejectsIncompleteOrUnclosedCoreData(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "missing excluded unavailable count",
			raw:  `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-8444-8444-444444444444","mode":"random","questions":[]}}`,
		},
		{
			name: "missing required question chapter",
			raw:  `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-8444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter_id":"ch01","content":"服务端选择的题目"}]}}`,
		},
		{
			name: "question answer leaks before submission",
			raw:  `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-8444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"single","chapter_id":"ch01","chapter":"基础","content":"服务端选择的题目","answer":1}]}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validatePracticeSessionEnvelope([]byte(test.raw)); err == nil {
				t.Fatal("accepted an incomplete or unclosed Core session response")
			}
		})
	}
	if err := validatePracticeSessionEnvelope([]byte(validPracticeSessionEnvelope)); err != nil {
		t.Fatalf("rejected valid Core session response: %v", err)
	}
	withNotice := strings.Replace(validPracticeSessionEnvelope, `"questions":`, `"repeat_notice":"这一章还没做过的题只剩这些了。剩下的都是已经做过、会重复出现的题。","questions":`, 1)
	if err := validatePracticeSessionEnvelope([]byte(withNotice)); err != nil {
		t.Fatalf("rejected a chapter repeat notice: %v", err)
	}
	if err := validatePracticeSessionEnvelope([]byte(strings.Replace(validPracticeSessionEnvelope, `"questions":`, `"repeat_notice":" ","questions":`, 1))); err == nil {
		t.Fatal("accepted a blank repeat notice")
	}
	validBlankSession := `{"request_id":"req_core_session","data":{"session_id":"22222222-2222-4222-8222-222222222222","bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","excluded_unavailable_count":0,"questions":[{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","type":"blank","chapter_id":"ch03","chapter":"函数","content":"[填空1] [填空2]","blank_count":2,"blank_input_mode":"code"}]}}`
	if err := validatePracticeSessionEnvelope([]byte(validBlankSession)); err != nil {
		t.Fatalf("rejected valid blank question metadata: %v", err)
	}
	invalidBlankSessions := []struct {
		name string
		raw  string
	}{
		{
			name: "blank_count on non-blank question",
			raw:  strings.Replace(validPracticeSessionEnvelope, `"options":["甲","乙"]`, `"options":["甲","乙"],"blank_count":2`, 1),
		},
		{
			name: "zero blank_count",
			raw:  strings.Replace(validBlankSession, `"blank_count":2`, `"blank_count":0`, 1),
		},
		{
			name: "unknown blank_input_mode",
			raw:  strings.Replace(validBlankSession, `"blank_input_mode":"code"`, `"blank_input_mode":"html"`, 1),
		},
	}
	for _, tc := range invalidBlankSessions {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePracticeSessionEnvelope([]byte(tc.raw)); err == nil {
				t.Fatalf("accepted invalid blank session metadata: %s", tc.name)
			}
		})
	}
}

func TestValidatePracticeFeedbackEnvelopeRejectsIncompleteOrUnclosedCoreData(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "missing accepted resource id",
			raw:  `{"request_id":"req_core_feedback","data":{"operation_id":"77777777-7777-4777-8777-777777777777","state":"succeeded","idempotency_key":"feedback-retry-key-000001","request_id":"req_core_feedback"}}`,
		},
		{
			name: "operation did not succeed",
			raw:  `{"request_id":"req_core_feedback","data":{"operation_id":"77777777-7777-4777-8777-777777777777","state":"failed","idempotency_key":"feedback-retry-key-000001","request_id":"req_core_feedback","resource_id":"88888888-8888-4888-8888-888888888888"}}`,
		},
		{
			name: "unknown feedback write field",
			raw:  `{"request_id":"req_core_feedback","data":{"operation_id":"77777777-7777-4777-8777-777777777777","state":"succeeded","idempotency_key":"feedback-retry-key-000001","request_id":"req_core_feedback","resource_id":"88888888-8888-4888-8888-888888888888","score":1}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validatePracticeFeedbackEnvelope([]byte(test.raw)); err == nil {
				t.Fatal("accepted an incomplete or unclosed Core feedback response")
			}
		})
	}
	if err := validatePracticeFeedbackEnvelope([]byte(validPracticeFeedbackEnvelope)); err != nil {
		t.Fatalf("rejected valid Core feedback response: %v", err)
	}
}

func TestValidatePracticeAnswerEnvelopeRejectsIncompleteOrUnclosedCoreData(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "missing required analysis",
			raw:  `{"request_id":"req_core_answer","data":{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","correct":false,"replayed":false,"expected_answer":1}}`,
		},
		{
			name: "unknown answer result field",
			raw:  `{"request_id":"req_core_answer","data":{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","correct":false,"replayed":false,"expected_answer":1,"analysis":"服务端讲解","score":1}}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := validatePracticeAnswerEnvelope([]byte(test.raw)); err == nil {
				t.Fatal("accepted an incomplete or unclosed Core answer response")
			}
		})
	}
	if err := validatePracticeAnswerEnvelope([]byte(validPracticeAnswerEnvelope)); err != nil {
		t.Fatalf("rejected valid Core answer response: %v", err)
	}
	validBlankAnswer := `{"request_id":"req_core_answer","data":{"question_id":"55555555-5555-4555-8555-555555555555","question_version_id":"66666666-6666-4666-8666-666666666666","correct":false,"replayed":false,"expected_answer":["1000;1000;10"],"analysis":"服务端讲解","blank_results":[{"index":1,"user_value":"1000","correct":true,"expected_value":"1000"},{"index":2,"user_value":"100","correct":false,"expected_value":"1000"},{"index":3,"user_value":"10","correct":true,"expected_value":"10"}]}}`
	if err := validatePracticeAnswerEnvelope([]byte(validBlankAnswer)); err != nil {
		t.Fatalf("rejected valid blank_results answer response: %v", err)
	}
	invalidBlankAnswers := []struct {
		name string
		raw  string
	}{
		{
			name: "blank_results zero index",
			raw:  strings.Replace(validBlankAnswer, `"index":1`, `"index":0`, 1),
		},
		{
			name: "blank_results unknown key",
			raw:  strings.Replace(validBlankAnswer, `"expected_value":"10"`, `"expected_value":"10","extra":1`, 1),
		},
		{
			name: "blank_results null array",
			raw:  strings.Replace(validBlankAnswer, `"blank_results":[`, `"blank_results":null,"ignored":[`, 1),
		},
	}
	for _, tc := range invalidBlankAnswers {
		t.Run(tc.name, func(t *testing.T) {
			if err := validatePracticeAnswerEnvelope([]byte(tc.raw)); err == nil {
				t.Fatalf("accepted invalid blank_results payload: %s", tc.name)
			}
		})
	}
}

func TestCommandClientCreateSessionDistinguishesNoUnansweredConflict(t *testing.T) {
	t.Run("no_unanswered_questions returns ErrPracticeCommandNoUnanswered", func(t *testing.T) {
		core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"request_id":"req_empty","error":{"code":"no_unanswered_questions","message":"no unanswered questions remain"}}`))
		}))
		defer core.Close()

		client, err := NewCommandClient(core.URL, "portal-cmd", strings.Repeat("s", 32), "k1")
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.CreateSession(context.Background(), "11111111-1111-4111-8111-111111111111", "req_test", "unanswered-key-00001", []byte(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random","unanswered_only":true}`), nil)
		if !errors.Is(err, ErrPracticeCommandNoUnanswered) {
			t.Fatalf("err = %v, want ErrPracticeCommandNoUnanswered", err)
		}
	})

	t.Run("other 409 stays ErrPracticeCommandConflict", func(t *testing.T) {
		core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"request_id":"req_conflict","error":{"code":"idempotency_conflict","message":"conflict"}}`))
		}))
		defer core.Close()

		client, err := NewCommandClient(core.URL, "portal-cmd", strings.Repeat("s", 32), "k1")
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.CreateSession(context.Background(), "11111111-1111-4111-8111-111111111111", "req_test", "conflict-key-0000001", []byte(`{"bank_id":"33333333-3333-4333-8333-333333333333","bank_version_id":"44444444-4444-4444-8444-444444444444","mode":"random"}`), nil)
		if !errors.Is(err, ErrPracticeCommandConflict) {
			t.Fatalf("err = %v, want ErrPracticeCommandConflict", err)
		}
	})
}
