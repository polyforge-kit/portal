package source

import (
	"context"
	"testing"
	"time"
)

func TestPortalPMAndBoundedOwnerReads(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	reader := &LiveReader{Endpoints: map[string]string{"pm": "pm", "test": "test"}}
	reader.Caller = callerFunc(func(_ context.Context, endpoint, tool string, args map[string]any, out any) error {
		switch tool {
		case "pm.issue_list":
			if endpoint != "pm" || args["project_key"] != "PORTAL" || args["q"] != "token" || args["limit"] != 25 {
				t.Fatalf("unexpected issue args: %#v", args)
			}
			return assign(out, map[string]any{"items": []any{map[string]any{"id": "i", "project_key": "PORTAL", "key": "PORTAL-1", "type": "task", "title": "Token", "status": "todo", "priority": "high", "updated_at": now}}, "next_cursor": nil, "has_more": false})
		case "pm.issue_get":
			return assign(out, map[string]any{"id": "i", "project_id": "p", "project_key": "PORTAL", "key": "PORTAL-1", "type": "task", "title": "Token", "description": "detail", "status": "todo", "priority": "high", "tags": []any{}, "created_at": now, "updated_at": now})
		case "test.log":
			if endpoint != "test" || args["job_id"] != "job-1" || args["after"] != int64(12) || args["limit_bytes"] != 4096 {
				t.Fatalf("unexpected log args: %#v", args)
			}
			return assign(out, map[string]any{"text": "real log", "next_after": 20, "eof": true, "truncated": false})
		default:
			t.Fatalf("unexpected tool %s", tool)
			return nil
		}
	})
	page, err := reader.ListIssues(context.Background(), "PORTAL", IssueQuery{Query: "token", Limit: 25})
	if err != nil || len(page.Items) != 1 || page.Items[0].Key != "PORTAL-1" {
		t.Fatalf("unexpected page: %+v %v", page, err)
	}
	detail, err := reader.GetIssue(context.Background(), "PORTAL", "PORTAL-1")
	if err != nil || detail.Description != "detail" || detail.Tags == nil {
		t.Fatalf("unexpected detail: %+v %v", detail, err)
	}
	log, err := reader.JobLog(context.Background(), "test", "job-1", 12, 4096)
	if err != nil || log["text"] != "real log" {
		t.Fatalf("unexpected log: %+v %v", log, err)
	}
}
