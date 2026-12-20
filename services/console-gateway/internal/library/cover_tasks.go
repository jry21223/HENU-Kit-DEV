package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

const (
	ConsoleCoverTasksPath              = "/api/v1/cover-tasks"
	ConsoleCoverTaskRetryOperationPath = "/api/v1/cover-tasks/operations/retry"
)

func (c *Client) ListCoverTasks(ctx context.Context, actorID, status string, limit int) (json.RawMessage, error) {
	path := ConsoleCoverTasksPath
	query := url.Values{}
	if status != "" {
		query.Set("status", status)
	}
	if limit > 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	if encoded := query.Encode(); encoded != "" {
		path += "?" + encoded
	}
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}

func (c *Client) GetCoverTask(ctx context.Context, actorID, taskID string) (json.RawMessage, error) {
	if !ValidCanonicalUUID(taskID) {
		return nil, ErrInvalid
	}
	path := ConsoleCoverTasksPath + "/" + taskID
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, path, actorID, "library.read", "", nil)
}

func (c *Client) RetryCoverTask(ctx context.Context, actorID, taskID, key string, body []byte) (json.RawMessage, error) {
	if !ValidCanonicalUUID(taskID) {
		return nil, ErrInvalid
	}
	path := ConsoleCoverTasksPath + "/" + taskID + "/retry"
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodPost, path, actorID, "library.manage", key, body)
}

func (c *Client) GetCoverTaskRetryOperation(ctx context.Context, actorID, key string) (json.RawMessage, error) {
	return c.requestJSON(ctx, c.httpClient, http.StatusOK, http.MethodGet, ConsoleCoverTaskRetryOperationPath, actorID, "library.manage", key, nil)
}
