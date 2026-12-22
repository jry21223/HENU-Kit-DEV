package practice

import (
	"context"
	"encoding/json"
	"net/http"
)

func (c *CommandClient) SubmitAssistantQuiz(ctx context.Context, user, requestID, key string, raw []byte) (CommandResult, error) {
	if !ValidUUID(user) {
		return CommandResult{}, ErrPracticeCommandUnauthorized
	}
	var input struct {
		QuestionID string `json:"question_id"`
	}
	if json.Unmarshal(raw, &input) != nil || !ValidUUID(input.QuestionID) {
		return CommandResult{}, ErrPracticeCommandBadRequest
	}
	return c.command(ctx, http.MethodPost, "/api/v1/portal/practice/assistant/submit", user, requestID, key, raw, nil, http.StatusOK, func(receipt []byte) error {
		result, ok := practiceRequiredObject(receipt)
		if !ok || !practiceOnlyKeys(result, "questionId", "questionType", "correct", "userAnswer", "correctAnswer", "explanation", "wrongBookUpdated", "stats") {
			return ErrPracticeCommandInvalid
		}
		id, _ := practiceRequiredString(result, "questionId")
		kind, _ := practiceRequiredString(result, "questionType")
		_, correct := practiceRequiredBool(result, "correct")
		_, wrong := practiceRequiredBool(result, "wrongBookUpdated")
		_, analysis := practiceRequiredString(result, "explanation")
		if id != input.QuestionID || !correct || !wrong || !analysis || !validAssistantValue(kind, result["userAnswer"], false) || !validAssistantValue(kind, result["correctAnswer"], true) {
			return ErrPracticeCommandInvalid
		}
		stats, ok := practiceRequiredObject(result["stats"])
		if !ok || len(stats) != 4 {
			return ErrPracticeCommandInvalid
		}
		for _, field := range []string{"totalAnswered", "correctCount", "accuracy", "todayAnswered"} {
			if n, valid := practiceRequiredInt(stats, field); !valid || n < 0 || field == "accuracy" && n > 100 {
				return ErrPracticeCommandInvalid
			}
		}
		return nil
	})
}

func validAssistantValue(kind string, raw json.RawMessage, expected bool) bool {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	switch kind {
	case "single":
		_, ok := value.(float64)
		_, text := value.(string)
		return ok || expected && text
	case "judge":
		_, ok := value.(bool)
		return ok
	case "blank":
		if _, ok := value.(string); ok {
			return true
		}
		if !expected {
			return false
		}
	case "multi":
	default:
		return false
	}
	values, ok := value.([]any)
	if !ok || len(values) == 0 {
		return false
	}
	for _, v := range values {
		if kind == "blank" {
			if _, ok := v.(string); !ok {
				return false
			}
		} else if _, ok := v.(float64); !ok {
			if _, text := v.(string); expected && text {
				continue
			}
			return false
		}
	}
	return true
}
