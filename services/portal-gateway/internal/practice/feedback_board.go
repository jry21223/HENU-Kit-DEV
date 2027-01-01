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
	"time"
)

const (
	GetFeedbackBoardPath    = "/api/v1/feedback-board"
	DefaultFeedbackBoardCap = 20
	MaxFeedbackBoardCap     = 30
)

var ErrInvalidFeedbackBoardQuery = errors.New("invalid feedback board query")

type FeedbackBoardQuery struct {
	BankID string
	Status string
	Limit  int
}

type FeedbackBoardSummary struct {
	TotalActive int64  `json:"total_active"`
	Pending     int64  `json:"pending"`
	InProgress  int64  `json:"in_progress"`
	Blocked     int64  `json:"blocked"`
	Resolved    int64  `json:"resolved"`
	BankCount   int    `json:"bank_count"`
	UpdatedAt   string `json:"updated_at"`
}

type FeedbackBoardBankItem struct {
	BankID         string  `json:"bank_id"`
	BankKey        string  `json:"bank_key"`
	BankName       string  `json:"bank_name"`
	Total          int64   `json:"total"`
	Pending        int64   `json:"pending"`
	InProgress     int64   `json:"in_progress"`
	Blocked        int64   `json:"blocked"`
	Resolved       int64   `json:"resolved"`
	LastResolvedAt *string `json:"last_resolved_at,omitempty"`
}

type FeedbackBoardCategoryItem struct {
	Category string `json:"category"`
	Label    string `json:"label"`
	Count    int64  `json:"count"`
	Resolved int64  `json:"resolved"`
	Pending  int64  `json:"pending"`
}

type FeedbackBoardRecentResolvedItem struct {
	ID            string `json:"id"`
	BankID        string `json:"bank_id"`
	BankKey       string `json:"bank_key"`
	BankName      string `json:"bank_name"`
	ChapterName   string `json:"chapter_name"`
	Category      string `json:"category"`
	CategoryLabel string `json:"category_label"`
	Status        string `json:"status"`
	UpdatedAt     string `json:"updated_at"`
	Summary       string `json:"summary"`
}

type FeedbackBoardPayload struct {
	BankID         string                            `json:"bank_id,omitempty"`
	Summary        FeedbackBoardSummary              `json:"summary"`
	ByBank         []FeedbackBoardBankItem           `json:"by_bank"`
	ByCategory     []FeedbackBoardCategoryItem       `json:"by_category"`
	RecentResolved []FeedbackBoardRecentResolvedItem `json:"recent_resolved"`
}

type FeedbackBoardEnvelope struct {
	RequestID string               `json:"request_id"`
	Data      FeedbackBoardPayload `json:"data"`
}

const nilUUID = "00000000-0000-0000-0000-000000000000"

func NormalizeFeedbackBoardQuery(bankIDRaw, statusRaw, limitRaw string) (FeedbackBoardQuery, error) {
	query := FeedbackBoardQuery{
		Status: "all",
		Limit:  DefaultFeedbackBoardCap,
	}

	bankID := strings.TrimSpace(bankIDRaw)
	if bankID != "" {
		if !validUUID(bankID) || strings.EqualFold(bankID, nilUUID) {
			return FeedbackBoardQuery{}, ErrInvalidFeedbackBoardQuery
		}
		query.BankID = bankID
	}

	status := strings.TrimSpace(statusRaw)
	if status != "" {
		switch status {
		case "all", "resolved", "pending", "in_progress", "blocked":
			query.Status = status
		default:
			return FeedbackBoardQuery{}, ErrInvalidFeedbackBoardQuery
		}
	}

	limitText := strings.TrimSpace(limitRaw)
	if limitText != "" {
		parsed, err := strconv.Atoi(limitText)
		if err != nil || parsed < 1 || parsed > MaxFeedbackBoardCap {
			return FeedbackBoardQuery{}, ErrInvalidFeedbackBoardQuery
		}
		query.Limit = parsed
	}

	return query, nil
}

// PublicFeedbackBoard reads the public, sanitized feedback correction board
// from QuizCraft using the explicit anonymous actor. It never forwards any
// browser session identity and rejects unknown or unsafe fields.
func (c *Client) PublicFeedbackBoard(ctx context.Context, requestID string, query FeedbackBoardQuery) (FeedbackBoardEnvelope, error) {
	values := url.Values{}
	if query.BankID != "" {
		values.Set("bank_id", query.BankID)
	}
	if query.Status != "" && query.Status != "all" {
		values.Set("status", query.Status)
	}
	if query.Limit > 0 {
		values.Set("limit", strconv.Itoa(query.Limit))
	}
	path := GetFeedbackBoardPath
	if encoded := values.Encode(); encoded != "" {
		path += "?" + encoded
	}

	resp, err := c.portalRead(ctx, AnonymousCatalogActor, requestID, path)
	if err != nil {
		return FeedbackBoardEnvelope{}, err
	}
	defer resp.Body.Close()

	var result FeedbackBoardEnvelope
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return FeedbackBoardEnvelope{}, fmt.Errorf("feedback board decode: %w", ErrInvalidPortalRead)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return FeedbackBoardEnvelope{}, fmt.Errorf("feedback board trailing decode: %w", ErrInvalidPortalRead)
	}
	if err := validateFeedbackBoard(result); err != nil {
		return FeedbackBoardEnvelope{}, err
	}
	return result, nil
}

func validateFeedbackBoard(result FeedbackBoardEnvelope) error {
	if strings.TrimSpace(result.RequestID) == "" {
		return ErrInvalidPortalRead
	}
	data := result.Data
	if data.BankID != "" && !validUUID(data.BankID) {
		return ErrInvalidPortalRead
	}
	s := data.Summary
	if s.TotalActive < 0 || s.Pending < 0 || s.InProgress < 0 || s.Blocked < 0 || s.Resolved < 0 || s.BankCount < 0 {
		return ErrInvalidPortalRead
	}
	if _, err := time.Parse(time.RFC3339, s.UpdatedAt); err != nil {
		return ErrInvalidPortalRead
	}
	if data.ByBank == nil || data.ByCategory == nil || data.RecentResolved == nil {
		return ErrInvalidPortalRead
	}
	for _, bank := range data.ByBank {
		if !validUUID(bank.BankID) || strings.TrimSpace(bank.BankKey) == "" || strings.TrimSpace(bank.BankName) == "" {
			return ErrInvalidPortalRead
		}
		if bank.Total < 0 || bank.Pending < 0 || bank.InProgress < 0 || bank.Blocked < 0 || bank.Resolved < 0 {
			return ErrInvalidPortalRead
		}
		if bank.LastResolvedAt != nil {
			if _, err := time.Parse(time.RFC3339, *bank.LastResolvedAt); err != nil {
				return ErrInvalidPortalRead
			}
		}
	}
	for _, cat := range data.ByCategory {
		if strings.TrimSpace(cat.Category) == "" || strings.TrimSpace(cat.Label) == "" || cat.Count < 0 || cat.Resolved < 0 || cat.Pending < 0 {
			return ErrInvalidPortalRead
		}
	}
	if len(data.RecentResolved) > MaxFeedbackBoardCap {
		return ErrInvalidPortalRead
	}
	for _, item := range data.RecentResolved {
		if item.Status != "resolved" {
			return ErrInvalidPortalRead
		}
		if strings.TrimSpace(item.ID) == "" || !validUUID(item.BankID) || strings.TrimSpace(item.BankKey) == "" || strings.TrimSpace(item.BankName) == "" || strings.TrimSpace(item.Category) == "" || strings.TrimSpace(item.Summary) == "" {
			return ErrInvalidPortalRead
		}
		if strings.ContainsAny(item.Summary, "<>") || strings.Contains(item.Summary, "{{") {
			return ErrInvalidPortalRead
		}
		if _, err := time.Parse(time.RFC3339, item.UpdatedAt); err != nil {
			return ErrInvalidPortalRead
		}
	}
	return nil
}
