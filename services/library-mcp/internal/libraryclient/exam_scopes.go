package libraryclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
)

const (
	examScopesPath           = "/api/v1/exam-scopes"
	examScopeSubmissionsPath = "/api/v1/exam-scopes/submissions"
)

// ExamScopeQuestionType describes one exam score section item.
type ExamScopeQuestionType struct {
	Type        string `json:"type"`
	Detail      string `json:"detail"`
	Points      int    `json:"points"`
	Approximate bool   `json:"approximate,omitempty"`
	Inferred    bool   `json:"inferred,omitempty"`
	Note        string `json:"note,omitempty"`
}

// ExamScopeEvidencePaper cites one real past exam material backing an inferred scope.
type ExamScopeEvidencePaper struct {
	MaterialID   string `json:"material_id"`
	Title        string `json:"title"`
	Term         string `json:"term,omitempty"`
	PaperType    string `json:"paper_type,omitempty"`
	ScoreSummary string `json:"score_summary,omitempty"`
}

// ExamScope represents one published course exam scope from Library.
type ExamScope struct {
	Slug                 string                   `json:"slug"`
	Code                 string                   `json:"code"`
	CourseName           string                   `json:"course_name"`
	Term                 string                   `json:"term"`
	TermLabel            string                   `json:"term_label"`
	College              string                   `json:"college"`
	CollegeID            string                   `json:"college_id"`
	Grade                string                   `json:"grade,omitempty"`
	GradeLabel           string                   `json:"grade_label,omitempty"`
	RecommendedSemester  string                   `json:"recommended_semester,omitempty"`
	Status               string                   `json:"status"`
	SourceType           string                   `json:"source_type,omitempty"`
	Confidence           string                   `json:"confidence,omitempty"`
	InferenceDisclaimer  string                   `json:"inference_disclaimer,omitempty"`
	EvidencePapers       []ExamScopeEvidencePaper `json:"evidence_papers,omitempty"`
	Summary              string                   `json:"summary"`
	ScoreNote            string                   `json:"score_note"`
	QuestionTypes        []ExamScopeQuestionType  `json:"question_types"`
	KeyChapters          []string                 `json:"key_chapters"`
	HighFreqPoints       []string                 `json:"high_freq_points"`
	ExcludedTopics       []string                 `json:"excluded_topics"`
	StudyTips            []string                 `json:"study_tips"`
	DiscrepancyNotes     []string                 `json:"discrepancy_notes"`
	Keywords             []string                 `json:"keywords"`
	LinkedLibrarySubject string                   `json:"linked_library_subject"`
	LinkedPracticeBank   string                   `json:"linked_practice_bank"`
	LibraryURL           string                   `json:"library_url,omitempty"`
	PracticeURL          string                   `json:"practice_url,omitempty"`
	UpdatedAt            string                   `json:"updated_at"`
	URL                  string                   `json:"url"`
	SubmitURL            string                   `json:"submit_url"`
}

// ExamScopeList represents GET /api/v1/exam-scopes response data.
type ExamScopeList struct {
	Total     int         `json:"total"`
	UpdatedAt string      `json:"updated_at"`
	WallURL   string      `json:"wall_url"`
	Items     []ExamScope `json:"items"`
}

// ExamScopeSubmissionRequest represents POST /api/v1/exam-scopes/submissions body.
type ExamScopeSubmissionRequest struct {
	TargetSlug        string   `json:"target_slug,omitempty"`
	CourseName        string   `json:"course_name"`
	Term              string   `json:"term"`
	College           string   `json:"college,omitempty"`
	Summary           string   `json:"summary,omitempty"`
	QuestionTypesNote string   `json:"question_types_note,omitempty"`
	KeyChapters       []string `json:"key_chapters,omitempty"`
	ExcludedTopics    []string `json:"excluded_topics,omitempty"`
	StudyTips         []string `json:"study_tips,omitempty"`
	SourceNote        string   `json:"source_note,omitempty"`
	ContributorLabel  string   `json:"contributor_label,omitempty"`
	SourceChannel     string   `json:"source_channel"`
}

// ExamScopeSubmissionReceipt represents POST /api/v1/exam-scopes/submissions response data.
type ExamScopeSubmissionReceipt struct {
	SubmissionID string `json:"submission_id"`
	Status       string `json:"status"`
	SubmittedAt  string `json:"submitted_at"`
	WallURL      string `json:"wall_url"`
	Message      string `json:"message"`
}

// ExamScopeWallURL returns the public exam scope wall URL.
func (c *Client) ExamScopeWallURL() string {
	return c.publicBaseURL + "/exam-scope"
}

// ListExamScopes queries GET /api/v1/exam-scopes with optional filters.
func (c *Client) ListExamScopes(ctx context.Context, query url.Values) (ExamScopeList, error) {
	path := examScopesPath
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ExamScopeList
	err := getSignedJSON(ctx, c, path, maxSmallBodyBytes, &out)
	return out, err
}

// GetExamScope queries GET /api/v1/exam-scopes/{slug}.
func (c *Client) GetExamScope(ctx context.Context, slug string) (ExamScope, error) {
	var out ExamScope
	err := getSignedJSON(ctx, c, examScopesPath+"/"+url.PathEscape(slug), maxSmallBodyBytes, &out)
	return out, err
}

// SubmitExamScope submits a contribution into Library's pending review queue.
func (c *Client) SubmitExamScope(ctx context.Context, req ExamScopeSubmissionRequest, clientKey string) (ExamScopeSubmissionReceipt, error) {
	var out ExamScopeSubmissionReceipt
	req.SourceChannel = "mcp"
	body, err := json.Marshal(req)
	if err != nil {
		return out, fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	err = postSignedJSON(ctx, c, examScopeSubmissionsPath, body, clientKey, maxSmallBodyBytes, &out)
	return out, err
}

func postSignedJSON[T any](ctx context.Context, c *Client, path string, body []byte, clientKey string, limit int64, dst *T) error {
	if c == nil || c.baseURL == "" || c.signer == nil {
		return ErrUnavailable
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	reqID := "req_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	request.Header.Set("X-Request-Id", reqID)
	request.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(clientKey) != "" {
		request.Header.Set("X-Submit-Client-Key", strings.TrimSpace(clientKey))
	}
	if err := c.signer.Sign(request); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	response, err := c.httpClient.Do(request)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if int64(len(raw)) > limit {
		return fmt.Errorf("%w: response exceeds size limit", ErrInvalidResponse)
	}
	respReqID := strings.TrimSpace(response.Header.Get("X-Request-Id"))
	if respReqID == "" {
		respReqID = reqID
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return parseUpstreamError(response.StatusCode, respReqID, raw)
	}
	var envelope struct {
		Data      json.RawMessage `json:"data"`
		RequestID string          `json:"request_id"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	trimmedData := bytes.TrimSpace(envelope.Data)
	if len(trimmedData) == 0 || bytes.Equal(trimmedData, []byte("null")) {
		return fmt.Errorf("%w: missing or null data payload", ErrInvalidResponse)
	}
	if err := json.Unmarshal(trimmedData, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidResponse, err)
	}
	return nil
}
