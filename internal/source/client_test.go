package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type callerFunc func(context.Context, string, string, map[string]any, any) error

func (f callerFunc) Call(ctx context.Context, endpoint, tool string, args map[string]any, out any) error {
	return f(ctx, endpoint, tool, args, out)
}

func assign(out any, value any) error { raw, _ := json.Marshal(value); return json.Unmarshal(raw, out) }

func TestPMCursorRepeatIsPartialAndCountUnknown(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"pm": "pm"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(_ context.Context, _ string, tool string, args map[string]any, out any) error {
		if tool == "pm.project_list" {
			return assign(out, map[string]any{"items": []any{map[string]any{"id": "p1", "key": "EX", "name": "Example", "owner_account_id": "owner", "updated_at": now}}, "next_cursor": nil, "has_more": false})
		}
		return assign(out, map[string]any{"items": []any{map[string]any{"id": "i1", "project_key": "EX", "key": "EX-1", "type": "task", "title": "One", "status": "todo", "priority": "high", "updated_at": now}}, "next_cursor": "same", "has_more": true})
	})
	result := reader.ReadPM(context.Background(), []string{"EX"})
	if result.Status.Status != "partial" || result.Status.ErrorCode == nil || *result.Status.ErrorCode != "cursor_repeat" || result.CompleteByKey["EX"] {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestPMPageCapAndCorruptContract(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	calls := 0
	reader := &LiveReader{Endpoints: map[string]string{"pm": "pm", "test": "test"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(_ context.Context, _ string, tool string, _ map[string]any, out any) error {
		if tool == "pm.project_list" {
			return assign(out, map[string]any{"items": []any{map[string]any{"id": "p", "key": "EX", "name": "Example", "owner_account_id": "o", "updated_at": now}}, "next_cursor": nil, "has_more": false})
		}
		if tool == "pm.issue_list" {
			calls++
			return assign(out, map[string]any{"items": []any{}, "next_cursor": fmt.Sprintf("page-%d", calls), "has_more": true})
		}
		return assign(out, map[string]any{"items": []any{}, "issues": []any{}})
	})
	pm := reader.ReadPM(context.Background(), []string{"EX"})
	if calls != 10 || pm.Status.Status != "partial" || !pm.Status.Truncated || pm.CompleteByKey["EX"] {
		t.Fatalf("page cap not enforced: calls=%d result=%+v", calls, pm)
	}
	jobs := reader.ReadJobs(context.Background(), "test")
	if jobs.Status.ErrorCode == nil || *jobs.Status.ErrorCode != "contract_invalid" {
		t.Fatalf("missing has_more accepted: %+v", jobs)
	}
}

func TestPMMissingInventoryProjectCannotHaveCompleteIssueCount(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"pm": "pm"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(_ context.Context, _ string, _ string, _ map[string]any, out any) error {
		return assign(out, map[string]any{"items": []any{}, "next_cursor": nil, "has_more": false})
	})
	result := reader.ReadPM(context.Background(), []string{"MISSING"})
	if result.Status.Status != "partial" || result.CompleteByKey["MISSING"] {
		t.Fatalf("missing PM project was treated as a complete zero count: %+v", result)
	}
}

func TestTimeoutHasStableErrorCode(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"publish": "publish"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(context.Context, string, string, map[string]any, any) error { return context.DeadlineExceeded })
	result := reader.ReadJobs(context.Background(), "publish")
	if result.Status.Status != "unavailable" || result.Status.ErrorCode == nil || *result.Status.ErrorCode != "timeout" {
		t.Fatalf("unexpected timeout projection: %+v", result.Status)
	}
}

func TestJobTruncationAndTeamSelfReport(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"build": "build", "team": "team"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(_ context.Context, _ string, tool string, _ map[string]any, out any) error {
		switch tool {
		case "build.list":
			return assign(out, map[string]any{"items": []any{map[string]any{"job_id": "b1", "target_id": "t", "state": "succeeded", "stage": "finished", "created_at": now, "updated_at": now, "artifact": map[string]any{"sha256": "abc"}, "evidence_refs": []any{}}}, "has_more": true, "issues": []any{}})
		case "snapshot":
			return assign(out, map[string]any{
				"snapshot": map[string]any{
					"unread_by_channel": map[string]any{
						"ops": []any{map[string]any{"id": "m1", "from": "agent-a", "channel": "ops", "body": "blocked", "type": "问题", "ts": int64(1000)}},
					},
					"agents":    []any{map[string]any{"agent_id": "agent-a", "last_msg_ts": int64(1000), "last_msg_type": "问题", "has_forward": true, "waking": false}},
					"decisions": []any{},
				},
			})
		}
		return fmt.Errorf("unexpected tool %s", tool)
	})
	jobs := reader.ReadJobs(context.Background(), "build")
	if jobs.Status.Status != "partial" || !jobs.Status.Truncated || len(jobs.Items) != 1 {
		t.Fatalf("unexpected jobs: %+v", jobs)
	}
	team := reader.ReadTeam(context.Background())
	if team.Status.Status != "available" || !team.AgentsComplete || !team.BlockersComplete || len(team.Agents) != 1 || len(team.Blockers) != 1 || team.Blockers[0].Type != "问题" {
		t.Fatalf("unexpected team: %+v", team)
	}
}

func TestJobOwnerIssuesKeepHealthyItemsButMarkSourcePartial(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name      string
		issues    any
		errorCode string
	}{
		{name: "reported owner issue", issues: []any{map[string]any{"job_id": "corrupt", "code": "corrupt_job_record"}}, errorCode: "owner_data_issue"},
		{name: "malformed issues field", issues: map[string]any{"code": "not-an-array"}, errorCode: "contract_invalid"},
		{name: "null issues field", issues: nil, errorCode: "contract_invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &LiveReader{Endpoints: map[string]string{"build": "build"}, Now: func() time.Time { return now }}
			reader.Caller = callerFunc(func(_ context.Context, _ string, _ string, _ map[string]any, out any) error {
				return assign(out, map[string]any{
					"items":    []any{map[string]any{"job_id": "healthy", "target_id": "target", "state": "succeeded", "stage": "finished", "created_at": now, "updated_at": now, "evidence_refs": []any{}}},
					"has_more": false,
					"issues":   test.issues,
				})
			})
			result := reader.ReadJobs(context.Background(), "build")
			if result.Status.Status != "partial" || result.Status.ErrorCode == nil || *result.Status.ErrorCode != test.errorCode || len(result.Items) != 1 || result.Items[0].JobID != "healthy" {
				t.Fatalf("owner issues were silently accepted or healthy item was lost: %+v", result)
			}
		})
	}
}

func TestTeamPartialSnapshotKeepsCompleteAgentPartition(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"team": "team"}, Now: func() time.Time { return now }}
	reader.Caller = callerFunc(func(_ context.Context, _ string, _ string, _ map[string]any, out any) error {
		return assign(out, map[string]any{"snapshot": map[string]any{
			"agents":            []any{map[string]any{"agent_id": "agent-a", "last_msg_ts": int64(1000), "last_msg_type": "进度", "has_forward": false, "waking": false}},
			"unread_by_channel": map[string]any{},
		}})
	})
	result := reader.ReadTeam(context.Background())
	if result.Status.Status != "partial" || result.Status.ErrorCode == nil || *result.Status.ErrorCode != "contract_invalid" || !result.AgentsComplete || result.BlockersComplete || len(result.Agents) != 1 {
		t.Fatalf("valid agent partition was not preserved: %+v", result)
	}
}

func TestLiveReaderUsesOfficialMCPClient(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	type projectInput struct {
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor,omitempty"`
	}
	type issueInput struct {
		ProjectKey string `json:"project_key"`
		Limit      int    `json:"limit"`
		Cursor     string `json:"cursor,omitempty"`
	}
	type projectOutput struct {
		Items      []PMProject `json:"items"`
		NextCursor *string     `json:"next_cursor"`
		HasMore    bool        `json:"has_more"`
	}
	type issueOutput struct {
		Items      []Issue `json:"items"`
		NextCursor *string `json:"next_cursor"`
		HasMore    bool    `json:"has_more"`
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-pm", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "pm.project_list"}, func(_ context.Context, _ *mcp.CallToolRequest, input projectInput) (*mcp.CallToolResult, projectOutput, error) {
		if input.Limit != 100 {
			t.Errorf("project limit = %d", input.Limit)
		}
		return nil, projectOutput{Items: []PMProject{{ID: "p", Key: "EX", Name: "Example", OwnerAccountID: "owner", UpdatedAt: now}}}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "pm.issue_list"}, func(_ context.Context, _ *mcp.CallToolRequest, input issueInput) (*mcp.CallToolResult, issueOutput, error) {
		if input.Limit != 100 || input.ProjectKey != "EX" {
			t.Errorf("issue input = %+v", input)
		}
		return nil, issueOutput{Items: []Issue{{ID: "i", ProjectKey: "EX", Key: "EX-1", Type: "task", Title: "One", Status: "todo", Priority: "high", UpdatedAt: now}}}, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true})
	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()
	reader := &LiveReader{Endpoints: map[string]string{"pm": httpServer.URL}, Caller: &SDKCaller{}, Now: func() time.Time { return now }}
	result := reader.ReadPM(context.Background(), []string{"EX"})
	if result.Status.Status != "available" || !result.CompleteByKey["EX"] || len(result.Projects) != 1 || len(result.IssuesByProject["EX"]) != 1 {
		t.Fatalf("unexpected SDK result: %+v", result)
	}
}

func TestSDKCallerWorksFromNestedMCPHandler(t *testing.T) {
	type listOutput struct {
		Items   []string `json:"items"`
		Issues  []string `json:"issues"`
		HasMore bool     `json:"has_more"`
	}

	upstream := mcp.NewServer(&mcp.Implementation{Name: "fake-build", Version: "1"}, nil)
	mcp.AddTool(upstream, &mcp.Tool{Name: "build.list"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, listOutput, error) {
		return nil, listOutput{Items: []string{}, Issues: []string{}}, nil
	})
	upstreamHTTP := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return upstream
	}, nil))
	defer upstreamHTTP.Close()

	caller := &SDKCaller{}
	var direct listOutput
	if err := caller.Call(context.Background(), upstreamHTTP.URL, "build.list", map[string]any{}, &direct); err != nil {
		t.Fatalf("direct call failed: %v", err)
	}

	proxy := mcp.NewServer(&mcp.Implementation{Name: "fake-gateway", Version: "1"}, nil)
	mcp.AddTool(proxy, &mcp.Tool{Name: "proxy"}, func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listOutput, error) {
		var output listOutput
		if err := caller.Call(ctx, upstreamHTTP.URL, "build.list", map[string]any{}, &output); err != nil {
			return nil, listOutput{}, err
		}
		return nil, output, nil
	})
	proxyHTTP := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return proxy
	}, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer proxyHTTP.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: proxyHTTP.URL, DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "proxy", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		raw, _ := json.Marshal(result.Content)
		t.Fatalf("nested call returned tool error: %s", raw)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok || structured["has_more"] != false {
		t.Fatalf("unexpected nested result: %#v", result.StructuredContent)
	}
}

func TestSDKCallerPreservesOwnerErrorCode(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "owner", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "test.status"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]any, error) {
		return nil, nil, fmt.Errorf("job_not_found: missing job")
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	var output map[string]any
	err := (&SDKCaller{}).Call(context.Background(), httpServer.URL, "test.status", map[string]any{}, &output)
	if err == nil || ErrorCode(err) != "job_not_found" {
		t.Fatalf("owner code was lost: %v", err)
	}
}

func TestSDKCallerPreservesStructuredOwnerErrorDetails(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "owner", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "build.start"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]any, error) {
		result := &mcp.CallToolResult{StructuredContent: map[string]any{"code": "build_busy", "message": "another build is running", "active_job_id": "job-active"}}
		result.SetError(errors.New(`{"code":"build_busy","message":"another build is running","active_job_id":"job-active"}`))
		return result, nil, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	var output map[string]any
	err := (&SDKCaller{}).Call(context.Background(), httpServer.URL, "build.start", map[string]any{}, &output)
	var toolErr *ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "build_busy" || toolErr.ActiveJobID != "job-active" {
		t.Fatalf("structured owner error was lost: %#v", err)
	}
}

func TestSDKCallerExtractsActiveJobIDFromTextOwnerError(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "owner", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "test.start"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, map[string]any, error) {
		return nil, nil, fmt.Errorf("test_busy: another test is already running; active_job_id=test-active")
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	var output map[string]any
	err := (&SDKCaller{}).Call(context.Background(), httpServer.URL, "test.start", map[string]any{}, &output)
	var toolErr *ToolError
	if !errors.As(err, &toolErr) || toolErr.Code != "test_busy" || toolErr.ActiveJobID != "test-active" {
		t.Fatalf("text owner error details were lost: %#v", err)
	}
}

func TestValueFreeContextPreservesCancellationAndDeadline(t *testing.T) {
	type contextKey struct{}
	deadline := time.Now().Add(time.Second)
	parent, cancel := context.WithDeadline(context.WithValue(context.Background(), contextKey{}, "inbound"), deadline)
	ctx, release := context.WithTimeout(valueFreeContext{Context: parent}, callTimeout)
	defer release()

	if value := ctx.Value(contextKey{}); value != nil {
		t.Fatalf("context value leaked: %v", value)
	}
	gotDeadline, ok := ctx.Deadline()
	if !ok || !gotDeadline.Equal(deadline) {
		t.Fatalf("deadline = %v, %v; want %v, true", gotDeadline, ok, deadline)
	}
	cancel()
	select {
	case <-ctx.Done():
		if ctx.Err() != context.Canceled {
			t.Fatalf("context error = %v; want %v", ctx.Err(), context.Canceled)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not propagate")
	}
}
