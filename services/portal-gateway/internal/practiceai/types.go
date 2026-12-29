package practiceai

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const (
	MaxRequestBodyBytes = 32 << 10 // 32 KiB
	MaxIdentifierRunes  = 128
	MaxBankNameRunes    = 120
	MaxChapterRunes     = 160
	MaxStemRunes        = 4000
	MaxOptionsCount     = 12
	MaxOptionRunes      = 1000
	MaxUserAnswerRunes  = 1000
	MaxExpectedRunes    = 1000
	MaxAnalysisRunes    = 3000
	MaxMessagesCount    = 12
	MaxUserMsgRunes     = 1000
	MaxAssistantRunes   = 2500
	MaxTotalMsgRunes    = 8000
)

const (
	ModeHint         = "hint"
	ModeDirectAnswer = "direct_answer"
	ModeExplain      = "explain"
)

var (
	ErrInvalidRequest  = errors.New("invalid practice ask-ai request")
	ErrPayloadTooLarge = errors.New("practice ask-ai payload too large")
	ErrUnconfigured    = errors.New("practice ask-ai is not configured")
	ErrUpstreamTimeout = errors.New("practice ask-ai upstream timed out")
	ErrUpstreamFailed  = errors.New("practice ask-ai upstream failed")
)

type RateLimitError struct {
	RetryAfterSeconds int
}

func (e *RateLimitError) Error() string {
	return "practice ask-ai upstream rate limited"
}

type QuestionContext struct {
	BankID            string   `json:"bank_id,omitempty"`
	BankVersionID     string   `json:"bank_version_id,omitempty"`
	QuestionID        string   `json:"question_id,omitempty"`
	QuestionVersionID string   `json:"question_version_id,omitempty"`
	BankName          string   `json:"bank_name,omitempty"`
	Chapter           string   `json:"chapter,omitempty"`
	QuestionType      string   `json:"question_type"`
	Stem              string   `json:"stem"`
	Options           []string `json:"options,omitempty"`
	UserAnswer        string   `json:"user_answer,omitempty"`
	Submitted         bool     `json:"submitted"`
	Correct           *bool    `json:"correct,omitempty"`
	ExpectedAnswer    string   `json:"expected_answer,omitempty"`
	Analysis          string   `json:"analysis,omitempty"`
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type AskRequest struct {
	Question    QuestionContext `json:"question"`
	Mode        string          `json:"mode,omitempty"`
	Messages    []ChatMessage   `json:"messages"`
	Stream      *bool           `json:"stream,omitempty"`
	Refresh     bool            `json:"refresh,omitempty"`
	BypassCache bool            `json:"bypass_cache,omitempty"`
}

type AskResponseData struct {
	Reply  string `json:"reply"`
	Mode   string `json:"mode"`
	Cached bool   `json:"cached,omitempty"`
}

type AskResponse struct {
	RequestID string          `json:"request_id"`
	Data      AskResponseData `json:"data"`
}

func (r *AskRequest) WantStream() bool {
	if r.Stream == nil {
		return true
	}
	return *r.Stream
}

// ValidateAndNormalize checks request bounds, strips answer/analysis fields
// when the question has not been submitted yet, and returns the effective mode.
func ValidateAndNormalize(req *AskRequest) (string, error) {
	if req == nil {
		return "", ErrInvalidRequest
	}
	q := &req.Question
	q.BankID = strings.TrimSpace(q.BankID)
	q.BankVersionID = strings.TrimSpace(q.BankVersionID)
	q.QuestionID = strings.TrimSpace(q.QuestionID)
	q.QuestionVersionID = strings.TrimSpace(q.QuestionVersionID)
	q.BankName = strings.TrimSpace(q.BankName)
	q.Chapter = strings.TrimSpace(q.Chapter)
	q.QuestionType = strings.TrimSpace(q.QuestionType)
	q.Stem = strings.TrimSpace(q.Stem)
	q.UserAnswer = strings.TrimSpace(q.UserAnswer)
	q.ExpectedAnswer = strings.TrimSpace(q.ExpectedAnswer)
	q.Analysis = strings.TrimSpace(q.Analysis)

	if q.Stem == "" {
		return "", ErrInvalidRequest
	}
	switch q.QuestionType {
	case "single", "multi", "judge", "blank":
	default:
		return "", ErrInvalidRequest
	}

	if utf8.RuneCountInString(q.BankID) > MaxIdentifierRunes ||
		utf8.RuneCountInString(q.BankVersionID) > MaxIdentifierRunes ||
		utf8.RuneCountInString(q.QuestionID) > MaxIdentifierRunes ||
		utf8.RuneCountInString(q.QuestionVersionID) > MaxIdentifierRunes ||
		utf8.RuneCountInString(q.BankName) > MaxBankNameRunes ||
		utf8.RuneCountInString(q.Chapter) > MaxChapterRunes ||
		utf8.RuneCountInString(q.Stem) > MaxStemRunes ||
		utf8.RuneCountInString(q.UserAnswer) > MaxUserAnswerRunes ||
		utf8.RuneCountInString(q.ExpectedAnswer) > MaxExpectedRunes ||
		utf8.RuneCountInString(q.Analysis) > MaxAnalysisRunes ||
		len(q.Options) > MaxOptionsCount {
		return "", ErrPayloadTooLarge
	}

	cleanOptions := make([]string, 0, len(q.Options))
	for _, opt := range q.Options {
		trimmed := strings.TrimSpace(opt)
		if utf8.RuneCountInString(trimmed) > MaxOptionRunes {
			return "", ErrPayloadTooLarge
		}
		cleanOptions = append(cleanOptions, trimmed)
	}
	q.Options = cleanOptions

	// Enforce anti-spoiler at the boundary: before submission, ignore any
	// client-supplied expected answer, grading verdict, or official analysis.
	if !q.Submitted {
		q.Correct = nil
		q.ExpectedAnswer = ""
		q.Analysis = ""
	}

	mode := strings.TrimSpace(req.Mode)
	switch mode {
	case "":
		if q.Submitted {
			mode = ModeExplain
		} else {
			mode = ModeHint
		}
	case ModeHint, ModeDirectAnswer, ModeExplain:
		if q.Submitted {
			mode = ModeExplain
		} else if mode == ModeExplain {
			// Before submission, default "explain" stays spoiler-safe unless
			// the student explicitly requests ModeDirectAnswer.
			mode = ModeHint
		}
	default:
		return "", ErrInvalidRequest
	}
	req.Mode = mode

	if len(req.Messages) == 0 {
		return "", ErrInvalidRequest
	}
	if len(req.Messages) > MaxMessagesCount {
		return "", ErrPayloadTooLarge
	}

	totalRunes := 0
	cleanMessages := make([]ChatMessage, 0, len(req.Messages))
	for _, msg := range req.Messages {
		role := strings.TrimSpace(msg.Role)
		content := strings.TrimSpace(msg.Content)
		if role != "user" && role != "assistant" {
			return "", ErrInvalidRequest
		}
		if content == "" {
			return "", ErrInvalidRequest
		}
		runes := utf8.RuneCountInString(content)
		if role == "user" && runes > MaxUserMsgRunes {
			return "", ErrPayloadTooLarge
		}
		if role == "assistant" && runes > MaxAssistantRunes {
			return "", ErrPayloadTooLarge
		}
		totalRunes += runes
		if totalRunes > MaxTotalMsgRunes {
			return "", ErrPayloadTooLarge
		}
		cleanMessages = append(cleanMessages, ChatMessage{Role: role, Content: content})
	}
	if cleanMessages[len(cleanMessages)-1].Role != "user" {
		return "", ErrInvalidRequest
	}
	req.Messages = cleanMessages
	return mode, nil
}
