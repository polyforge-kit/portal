package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	callTimeout   = 10 * time.Second
	sourceTimeout = 30 * time.Second
	maxPages      = 10
)

type Caller interface {
	Call(context.Context, string, string, map[string]any, any) error
}

type SDKCaller struct {
	HTTPClient *http.Client
}

type ToolError struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	ActiveJobID string `json:"active_job_id,omitempty"`
}

var activeJobIDPattern = regexp.MustCompile(`(?:^|[ ;,])active_job_id=([A-Za-z0-9][A-Za-z0-9._:-]{0,127})(?:$|[ ;,])`)

func (e *ToolError) Error() string {
	if e == nil {
		return "owner tool error"
	}
	return e.Code + ": " + e.Message
}

type valueFreeContext struct {
	context.Context
}

func (valueFreeContext) Value(any) any { return nil }

func (c *SDKCaller) Call(ctx context.Context, endpoint, tool string, arguments map[string]any, out any) error {
	// Inbound MCP contexts contain SDK-private protocol values that must not be
	// reused by a new outbound MCP session. Cancellation and deadlines still flow.
	ctx, cancel := context.WithTimeout(valueFreeContext{Context: ctx}, callTimeout)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "polyforge-gateway", Version: "0.1.0"}, nil)
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: callTimeout}
	}
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		return fmt.Errorf("source_unavailable: %w", err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		return fmt.Errorf("source_unavailable: %w", err)
	}
	found := false
	for _, candidate := range tools.Tools {
		if candidate.Name == tool {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("tool_unavailable: %s", tool)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: arguments})
	if err != nil {
		return fmt.Errorf("source_unavailable: %w", err)
	}
	if result.IsError {
		if result.StructuredContent != nil {
			raw, marshalErr := json.Marshal(result.StructuredContent)
			var toolErr ToolError
			if marshalErr == nil && json.Unmarshal(raw, &toolErr) == nil && toolErr.Code != "" {
				populateActiveJobID(&toolErr)
				return &toolErr
			}
		}
		for _, content := range result.Content {
			if text, ok := content.(*mcp.TextContent); ok && strings.TrimSpace(text.Text) != "" {
				var toolErr ToolError
				if json.Unmarshal([]byte(text.Text), &toolErr) == nil && toolErr.Code != "" {
					populateActiveJobID(&toolErr)
					return &toolErr
				}
				parts := strings.SplitN(text.Text, ":", 2)
				if len(parts) == 2 && stableCode(parts[0]) {
					toolErr = ToolError{Code: parts[0], Message: strings.TrimSpace(parts[1])}
					populateActiveJobID(&toolErr)
					return &toolErr
				}
				return errors.New(text.Text)
			}
		}
		return errors.New("source_unavailable: tool returned an error without a code")
	}
	if result.StructuredContent == nil {
		return errors.New("contract_invalid: missing structuredContent")
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil || json.Unmarshal(raw, out) != nil {
		return errors.New("contract_invalid: structuredContent does not match the owner contract")
	}
	return nil
}

func populateActiveJobID(toolErr *ToolError) {
	if toolErr == nil || toolErr.ActiveJobID != "" {
		return
	}
	match := activeJobIDPattern.FindStringSubmatch(toolErr.Message)
	if len(match) == 2 {
		toolErr.ActiveJobID = match[1]
	}
}

func stableCode(value string) bool {
	if value == "" || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '_' {
			return false
		}
	}
	return true
}

type LiveReader struct {
	Endpoints map[string]string
	Caller    Caller
	Now       func() time.Time
}

func NewLiveReader(endpoints map[string]string) *LiveReader {
	return &LiveReader{Endpoints: endpoints, Caller: &SDKCaller{}, Now: time.Now}
}

type page[T any] struct {
	Items      *[]T            `json:"items"`
	NextCursor json.RawMessage `json:"next_cursor"`
	HasMore    *bool           `json:"has_more"`
}

func (r *LiveReader) ReadPM(ctx context.Context, projectKeys []string) PMResult {
	observed := r.now()
	result := PMResult{IssuesByProject: map[string][]Issue{}, CompleteByKey: map[string]bool{}}
	result.Status = availableStatus("pm", observed)
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()

	projects, complete, err := paginate(ctx, r.Caller, r.Endpoints["pm"], "pm.project_list", map[string]any{}, func(p PMProject) bool {
		return p.Key != "" && p.Name != "" && !p.UpdatedAt.IsZero()
	})
	result.Projects = projects
	if err != nil {
		result.Status = statusFromError("pm", observed, err, len(projects) > 0)
		return result
	}
	if !complete {
		markTruncated(&result.Status)
	}
	projectKeysSeen := map[string]bool{}
	for _, project := range projects {
		if projectKeysSeen[project.Key] {
			result.Status = statusFromError("pm", observed, errors.New("contract_invalid: duplicate project key"), true)
			return result
		}
		projectKeysSeen[project.Key] = true
	}
	mappingMissing := false

	for _, key := range projectKeys {
		issues, issuesComplete, issueErr := paginate(ctx, r.Caller, r.Endpoints["pm"], "pm.issue_list", map[string]any{"project_key": key}, func(i Issue) bool {
			return i.Key != "" && i.ProjectKey != "" && i.Status != "" && !i.UpdatedAt.IsZero()
		})
		result.IssuesByProject[key] = issues
		result.CompleteByKey[key] = issuesComplete && issueErr == nil && projectKeysSeen[key]
		if !projectKeysSeen[key] {
			mappingMissing = true
		}
		if issueErr != nil {
			result.Status = statusFromError("pm", observed, issueErr, len(projects)+len(issues) > 0)
			continue
		}
		if !issuesComplete {
			markTruncated(&result.Status)
		}
		issueKeysSeen := map[string]bool{}
		for _, issue := range issues {
			if issueKeysSeen[issue.Key] {
				result.Status = statusFromError("pm", observed, errors.New("contract_invalid: duplicate issue key"), true)
				result.CompleteByKey[key] = false
				break
			}
			issueKeysSeen[issue.Key] = true
		}
	}
	if mappingMissing && result.Status.Status == "available" {
		result.Status.Status = "partial"
	}
	result.Status.LatestSourceUpdatedAt = latestPMTime(projects, result.IssuesByProject)
	return result
}

func paginate[T any](ctx context.Context, caller Caller, endpoint, tool string, base map[string]any, valid func(T) bool) ([]T, bool, error) {
	items := []T{}
	seen := map[string]bool{}
	cursor := ""
	for pageNumber := 0; pageNumber < maxPages; pageNumber++ {
		arguments := make(map[string]any, len(base)+2)
		for key, value := range base {
			arguments[key] = value
		}
		arguments["limit"] = 100
		if cursor != "" {
			arguments["cursor"] = cursor
		}
		var response page[T]
		if err := caller.Call(ctx, endpoint, tool, arguments, &response); err != nil {
			return items, false, err
		}
		if response.Items == nil || response.HasMore == nil || response.NextCursor == nil {
			return items, false, errors.New("contract_invalid: page fields are missing")
		}
		for _, item := range *response.Items {
			if !valid(item) {
				return items, false, errors.New("contract_invalid: required entity field is missing")
			}
			items = append(items, item)
		}
		var nextCursor *string
		if err := json.Unmarshal(response.NextCursor, &nextCursor); err != nil {
			return items, false, errors.New("contract_invalid: next_cursor is invalid")
		}
		if nextCursor == nil {
			if *response.HasMore {
				return items, false, errors.New("contract_invalid: has_more without next_cursor")
			}
			return items, true, nil
		}
		if !*response.HasMore {
			return items, false, errors.New("contract_invalid: next_cursor present while has_more is false")
		}
		next := *nextCursor
		if next == "" || seen[next] || next == cursor {
			return items, false, errors.New("cursor_repeat: repeated cursor")
		}
		seen[next] = true
		cursor = next
	}
	return items, false, nil
}

type artifact struct {
	SHA256 string `json:"sha256"`
}

type jobWire struct {
	JobID             string        `json:"job_id"`
	TargetID          string        `json:"target_id"`
	PluginID          string        `json:"plugin_id"`
	ReleaseVersion    string        `json:"release_version"`
	State             string        `json:"state"`
	Stage             string        `json:"stage"`
	ResolvedCommit    string        `json:"resolved_commit"`
	ArtifactSHA256    string        `json:"artifact_sha256"`
	Artifact          *artifact     `json:"artifact"`
	SourceArtifact    *artifact     `json:"source_artifact"`
	PublishedArtifact *artifact     `json:"published_artifact"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
	EvidenceRefs      []EvidenceRef `json:"evidence_refs"`
}

type jobListWire struct {
	Items   []jobWire       `json:"items"`
	HasMore *bool           `json:"has_more"`
	Issues  json.RawMessage `json:"issues"`
}

func (r *LiveReader) ReadJobs(ctx context.Context, sourceID string) JobResult {
	observed := r.now()
	result := JobResult{Items: []Job{}, Status: availableStatus(sourceID, observed)}
	var response jobListWire
	err := r.Caller.Call(ctx, r.Endpoints[sourceID], sourceID+".list", map[string]any{"limit": 20}, &response)
	if err != nil {
		result.Status = statusFromError(sourceID, observed, err, false)
		return result
	}
	if response.Items == nil || response.Issues == nil || response.HasMore == nil {
		result.Status = statusFromError(sourceID, observed, errors.New("contract_invalid: missing list arrays"), false)
		return result
	}
	for _, wire := range response.Items {
		if wire.JobID == "" || wire.TargetID == "" || wire.State == "" || wire.Stage == "" || wire.CreatedAt.IsZero() || wire.UpdatedAt.IsZero() {
			result.Status = statusFromError(sourceID, observed, errors.New("contract_invalid: required job field missing"), len(result.Items) > 0)
			return result
		}
		job := Job{JobID: wire.JobID, TargetID: wire.TargetID, PluginID: wire.PluginID, ReleaseVersion: wire.ReleaseVersion,
			State: wire.State, Stage: wire.Stage, ResolvedCommit: wire.ResolvedCommit, ArtifactSHA256: wire.ArtifactSHA256,
			CreatedAt: wire.CreatedAt, UpdatedAt: wire.UpdatedAt, EvidenceRefs: nonNilRefs(wire.EvidenceRefs)}
		if wire.Artifact != nil && job.ArtifactSHA256 == "" {
			job.ArtifactSHA256 = wire.Artifact.SHA256
		}
		if wire.SourceArtifact != nil {
			job.SourceSHA256 = wire.SourceArtifact.SHA256
		}
		if wire.PublishedArtifact != nil {
			job.PublishedSHA256 = wire.PublishedArtifact.SHA256
		}
		result.Items = append(result.Items, job)
	}
	result.HasMore = *response.HasMore
	result.Status.Truncated = *response.HasMore
	if *response.HasMore {
		result.Status.Status = "partial"
	}
	var ownerIssues []json.RawMessage
	if err := json.Unmarshal(response.Issues, &ownerIssues); err != nil || ownerIssues == nil {
		result.Status = statusFromError(sourceID, observed, errors.New("contract_invalid: issues must be an array"), len(result.Items) > 0)
		result.Status.Truncated = result.HasMore
		result.Status.LatestSourceUpdatedAt = latestJobTime(result.Items)
		return result
	}
	if len(ownerIssues) > 0 {
		code := "owner_data_issue"
		result.Status.Status = "partial"
		result.Status.ErrorCode = &code
	}
	result.Status.LatestSourceUpdatedAt = latestJobTime(result.Items)
	return result
}

type teamWire struct {
	Snapshot struct {
		UnreadByChannel map[string][]Message `json:"unread_by_channel"`
		Agents          []Agent              `json:"agents"`
		Decisions       []decisionWire       `json:"decisions"`
	} `json:"snapshot"`
}

type decisionWire struct {
	MsgID   string `json:"msg_id"`
	Channel string `json:"channel"`
	From    string `json:"from"`
	Ts      int64  `json:"ts"`
	Body    string `json:"body"`
}

func (r *LiveReader) ReadTeam(ctx context.Context) TeamResult {
	observed := r.now()
	result := TeamResult{Agents: []Agent{}, Blockers: []Message{}, Status: availableStatus("team", observed)}
	var response teamWire
	if err := r.Caller.Call(ctx, r.Endpoints["team"], "snapshot", map[string]any{}, &response); err != nil {
		result.Status = statusFromError("team", observed, err, false)
		return result
	}
	if response.Snapshot.Agents != nil {
		result.Agents = response.Snapshot.Agents
		result.AgentsComplete = true
		for _, agent := range result.Agents {
			if agent.AgentID == "" {
				result.Agents = []Agent{}
				result.AgentsComplete = false
				break
			}
		}
	}
	if response.Snapshot.UnreadByChannel != nil && response.Snapshot.Decisions != nil {
		result.BlockersComplete = true
		seen := map[string]bool{}
		channels := make([]string, 0, len(response.Snapshot.UnreadByChannel))
		for channel := range response.Snapshot.UnreadByChannel {
			channels = append(channels, channel)
		}
		sort.Strings(channels)
		for _, channel := range channels {
			for _, message := range response.Snapshot.UnreadByChannel[channel] {
				if (message.Type == "问题" || message.Type == "待裁决") && !seen[message.ID] {
					result.Blockers = append(result.Blockers, message)
					seen[message.ID] = true
				}
			}
		}
		for _, decision := range response.Snapshot.Decisions {
			message := Message{ID: decision.MsgID, Channel: decision.Channel, From: decision.From, Ts: decision.Ts, Body: decision.Body, Type: "待裁决"}
			if !seen[message.ID] {
				result.Blockers = append(result.Blockers, message)
				seen[message.ID] = true
			}
		}
		for _, blocker := range result.Blockers {
			if blocker.ID == "" || blocker.From == "" || blocker.Channel == "" || blocker.Ts == 0 {
				result.Blockers = []Message{}
				result.BlockersComplete = false
				break
			}
		}
	}
	result.Status.LatestSourceUpdatedAt = latestTeamTime(result.Agents, result.Blockers)
	if !result.AgentsComplete || !result.BlockersComplete {
		result.Status = statusFromError("team", observed, errors.New("contract_invalid: incomplete snapshot partition"), result.AgentsComplete || result.BlockersComplete)
		result.Status.LatestSourceUpdatedAt = latestTeamTime(result.Agents, result.Blockers)
	}
	return result
}

func (r *LiveReader) now() time.Time {
	if r.Now != nil {
		return r.Now().UTC()
	}
	return time.Now().UTC()
}

func availableStatus(sourceID string, observed time.Time) Status {
	return Status{SourceID: sourceID, Status: "available", ObservedAt: observed}
}

func statusFromError(sourceID string, observed time.Time, err error, hasFacts bool) Status {
	code := errorCode(err)
	status := "unavailable"
	if hasFacts {
		status = "partial"
	}
	return Status{SourceID: sourceID, Status: status, ObservedAt: observed, ErrorCode: &code}
}

func errorCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "deadline exceeded") {
		return "timeout"
	}
	for _, code := range []string{"contract_invalid", "tool_unavailable", "cursor_repeat", "authentication_failed", "permission_denied"} {
		if strings.Contains(err.Error(), code) {
			return code
		}
	}
	return "source_unavailable"
}

func markTruncated(status *Status) {
	status.Status = "partial"
	status.Truncated = true
	code := "truncated"
	status.ErrorCode = &code
}

func latestPMTime(projects []PMProject, issues map[string][]Issue) *time.Time {
	var latest time.Time
	for _, project := range projects {
		if project.UpdatedAt.After(latest) {
			latest = project.UpdatedAt
		}
	}
	for _, list := range issues {
		for _, issue := range list {
			if issue.UpdatedAt.After(latest) {
				latest = issue.UpdatedAt
			}
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

func latestJobTime(jobs []Job) *time.Time {
	var latest time.Time
	for _, job := range jobs {
		if job.UpdatedAt.After(latest) {
			latest = job.UpdatedAt
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

func nonNilRefs(refs []EvidenceRef) []EvidenceRef {
	if refs == nil {
		return []EvidenceRef{}
	}
	return refs
}

func latestTeamTime(agents []Agent, blockers []Message) *time.Time {
	var latest time.Time
	for _, agent := range agents {
		if agent.LastMsgTs != nil {
			candidate := time.UnixMilli(*agent.LastMsgTs).UTC()
			if candidate.After(latest) {
				latest = candidate
			}
		}
	}
	for _, blocker := range blockers {
		candidate := time.UnixMilli(blocker.Ts).UTC()
		if candidate.After(latest) {
			latest = candidate
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}
