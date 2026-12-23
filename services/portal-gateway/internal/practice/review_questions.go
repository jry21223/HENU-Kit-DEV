package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

const GetPortalReviewQuestionsPath = "/api/v1/portal/practice/review-questions"

var ErrInvalidReviewQuery = errors.New("invalid review questions query")

type ReviewBankCount struct {
	BankID   string `json:"bank_id"`
	BankName string `json:"bank_name"`
	Count    int64  `json:"count"`
}

type ReviewQuestionItem struct {
	BankID            string   `json:"bank_id"`
	BankName          string   `json:"bank_name"`
	QuestionID        string   `json:"question_id"`
	QuestionVersionID string   `json:"question_version_id"`
	Type              string   `json:"type"`
	ChapterID         string   `json:"chapter_id"`
	Chapter           string   `json:"chapter"`
	Content           string   `json:"content"`
	Options           []string `json:"options,omitempty"`
	Answer            any      `json:"answer"`
	Analysis          string   `json:"analysis"`
	AttemptCount      int64    `json:"attempt_count,omitempty"`
	CorrectCount      int64    `json:"correct_count,omitempty"`
	RecordedAt        string   `json:"recorded_at"`
}

type ReviewQuestionsPage struct {
	Source     string               `json:"source"`
	BankID     string               `json:"bank_id,omitempty"`
	Total      int64                `json:"total"`
	Limit      int                  `json:"limit"`
	Offset     int                  `json:"offset"`
	HasMore    bool                 `json:"has_more"`
	NextOffset *int                 `json:"next_offset"`
	Banks      []ReviewBankCount    `json:"banks"`
	Items      []ReviewQuestionItem `json:"items"`
}

type ReviewQuestionsEnvelope struct {
	RequestID string              `json:"request_id"`
	Data      ReviewQuestionsPage `json:"data"`
}

// ReviewQuestions reads one paginated page of the signed-in user's published
// wrong or favorited questions (with content, options, answer, and analysis)
// through the six-part actor-bound read contract.
func (c *Client) ReviewQuestions(
	ctx context.Context,
	actorUserID string,
	requestID string,
	source string,
	bankID string,
	limit int,
	offset int,
) (ReviewQuestionsEnvelope, error) {
	if c == nil || c.signer == nil || c.httpClient == nil || !validUUID(actorUserID) || strings.TrimSpace(requestID) == "" {
		return ReviewQuestionsEnvelope{}, ErrStatsUnauthorized
	}
	source = strings.TrimSpace(source)
	if source != "wrong" && source != "favorites" {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("%w: invalid source", ErrInvalidReviewQuery)
	}
	bankID = strings.TrimSpace(bankID)
	if bankID != "" && !validUUID(bankID) {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("%w: invalid bank_id", ErrInvalidReviewQuery)
	}
	if limit < 1 || limit > 100 {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("%w: invalid limit", ErrInvalidReviewQuery)
	}
	if offset < 0 || offset > 10000 {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("%w: invalid offset", ErrInvalidReviewQuery)
	}

	params := url.Values{}
	params.Set("source", source)
	params.Set("limit", strconv.Itoa(limit))
	params.Set("offset", strconv.Itoa(offset))
	if bankID != "" {
		params.Set("bank_id", bankID)
	}
	path := GetPortalReviewQuestionsPath + "?" + params.Encode()

	resp, err := c.actorBoundRead(ctx, path, actorUserID, requestID, PortalReadPermission)
	if err != nil {
		return ReviewQuestionsEnvelope{}, err
	}
	defer resp.Body.Close()

	var result ReviewQuestionsEnvelope
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("review questions decode: %w", ErrInvalidStats)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return ReviewQuestionsEnvelope{}, fmt.Errorf("review questions decode: %w", ErrInvalidStats)
	}
	if err := validateReviewQuestionsEnvelope(result, source, bankID); err != nil {
		return ReviewQuestionsEnvelope{}, err
	}
	return result, nil
}

func validateReviewQuestionsEnvelope(result ReviewQuestionsEnvelope, source, bankID string) error {
	if strings.TrimSpace(result.RequestID) == "" {
		return fmt.Errorf("review questions request id: %w", ErrInvalidStats)
	}
	if result.Data.Source != source || result.Data.Total < 0 || result.Data.Limit < 1 || result.Data.Offset < 0 {
		return fmt.Errorf("review questions page meta: %w", ErrInvalidStats)
	}
	if bankID != "" && result.Data.BankID != bankID {
		return fmt.Errorf("review questions bank filter: %w", ErrInvalidStats)
	}
	if result.Data.Banks == nil || result.Data.Items == nil {
		return fmt.Errorf("review questions slices: %w", ErrInvalidStats)
	}
	for _, bank := range result.Data.Banks {
		if !validUUID(bank.BankID) || strings.TrimSpace(bank.BankName) == "" || bank.Count < 0 {
			return fmt.Errorf("review questions bank count: %w", ErrInvalidStats)
		}
	}
	for _, item := range result.Data.Items {
		if !validUUID(item.BankID) || strings.TrimSpace(item.BankName) == "" || !validUUID(item.QuestionID) || !validUUID(item.QuestionVersionID) {
			return fmt.Errorf("review questions item id: %w", ErrInvalidStats)
		}
		switch item.Type {
		case "single", "multi", "judge", "blank":
		default:
			return fmt.Errorf("review questions item type: %w", ErrInvalidStats)
		}
		if strings.TrimSpace(item.Content) == "" || item.Answer == nil {
			return fmt.Errorf("review questions item payload: %w", ErrInvalidStats)
		}
	}
	return nil
}
