package source

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

type IssueDetail struct {
	Issue
	ProjectID      string    `json:"project_id"`
	Description    string    `json:"description"`
	EstimatePoints *float64  `json:"estimate_points"`
	Tags           []string  `json:"tags"`
	SprintID       *string   `json:"sprint_id"`
	AgentSessionID *string   `json:"agent_session_id"`
	CreatedAt      time.Time `json:"created_at"`
	DueDate        *string   `json:"due_date"`
	Version        int64     `json:"version"`
	Source         string    `json:"source"`
}

type IssuePage struct {
	Items      []Issue `json:"items"`
	NextCursor *string `json:"next_cursor"`
	HasMore    bool    `json:"has_more"`
}

type IssueQuery struct {
	Query      string
	Statuses   []string
	Types      []string
	Priorities []string
	Assignee   string
	Sort       string
	Direction  string
	Limit      int
	Cursor     string
}

type PortalReader interface {
	ListIssues(context.Context, string, IssueQuery) (IssuePage, error)
	GetIssue(context.Context, string, string) (IssueDetail, error)
	JobStatus(context.Context, string, string) (map[string]any, error)
	JobResult(context.Context, string, string) (map[string]any, error)
	JobLog(context.Context, string, string, int64, int) (map[string]any, error)
}

var jobIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

func (r *LiveReader) ListIssues(ctx context.Context, projectKey string, query IssueQuery) (IssuePage, error) {
	arguments := map[string]any{"project_key": projectKey, "limit": query.Limit}
	if query.Query != "" {
		arguments["q"] = query.Query
	}
	if len(query.Statuses) > 0 {
		arguments["status"] = query.Statuses
	}
	if len(query.Types) > 0 {
		arguments["type"] = query.Types
	}
	if len(query.Priorities) > 0 {
		arguments["priority"] = query.Priorities
	}
	if query.Assignee != "" {
		arguments["assignee"] = query.Assignee
	}
	if query.Sort != "" {
		arguments["sort"] = query.Sort
	}
	if query.Direction != "" {
		arguments["direction"] = query.Direction
	}
	if query.Cursor != "" {
		arguments["cursor"] = query.Cursor
	}
	var result IssuePage
	if err := r.Caller.Call(ctx, r.Endpoints["pm"], "pm.issue_list", arguments, &result); err != nil {
		return IssuePage{}, err
	}
	if result.Items == nil {
		return IssuePage{}, errors.New("contract_invalid: items must be an array")
	}
	for _, item := range result.Items {
		if item.Key == "" || item.ProjectKey != projectKey || item.Title == "" || item.Status == "" || item.UpdatedAt.IsZero() {
			return IssuePage{}, errors.New("contract_invalid: required issue field is missing")
		}
	}
	return result, nil
}

func (r *LiveReader) GetIssue(ctx context.Context, projectKey, issueKey string) (IssueDetail, error) {
	var result IssueDetail
	if err := r.Caller.Call(ctx, r.Endpoints["pm"], "pm.issue_get", map[string]any{"project_key": projectKey, "issue_key": issueKey}, &result); err != nil {
		return IssueDetail{}, err
	}
	if result.Key != issueKey || result.ProjectKey != projectKey || result.Title == "" || result.Status == "" || result.UpdatedAt.IsZero() {
		return IssueDetail{}, errors.New("contract_invalid: issue detail does not match the request")
	}
	if result.Tags == nil {
		result.Tags = []string{}
	}
	return result, nil
}

func (r *LiveReader) JobStatus(ctx context.Context, service, jobID string) (map[string]any, error) {
	return r.jobCall(ctx, service, service+".status", jobID, nil)
}

func (r *LiveReader) JobResult(ctx context.Context, service, jobID string) (map[string]any, error) {
	tool := service + ".artifact"
	if service == "test" {
		tool = "test.report"
	}
	return r.jobCall(ctx, service, tool, jobID, nil)
}

func (r *LiveReader) JobLog(ctx context.Context, service, jobID string, after int64, limit int) (map[string]any, error) {
	extra := map[string]any{"after": after, "limit_bytes": limit}
	return r.jobCall(ctx, service, service+".log", jobID, extra)
}

func (r *LiveReader) jobCall(ctx context.Context, service, tool, jobID string, extra map[string]any) (map[string]any, error) {
	if service != "build" && service != "publish" && service != "test" {
		return nil, errors.New("invalid_argument: service is invalid")
	}
	if !jobIDPattern.MatchString(jobID) {
		return nil, errors.New("invalid_argument: job_id is invalid")
	}
	arguments := map[string]any{"job_id": jobID}
	for key, value := range extra {
		arguments[key] = value
	}
	result := map[string]any{}
	if err := r.Caller.Call(ctx, r.Endpoints[service], tool, arguments, &result); err != nil {
		return nil, err
	}
	if len(result) == 0 {
		return nil, errors.New("contract_invalid: empty owner response")
	}
	return result, nil
}

func ErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var toolErr *ToolError
	if errors.As(err, &toolErr) {
		return toolErr.Code
	}
	text := err.Error()
	if index := strings.IndexByte(text, ':'); index > 0 {
		code := text[:index]
		if regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(code) {
			return code
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "source_unavailable"
}
