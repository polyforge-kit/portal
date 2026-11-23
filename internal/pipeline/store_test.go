package pipeline

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestDefinitionRevisionAndIdempotency(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gateway-data")
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	store, err := Open(root, []string{"portal"}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.GetDefinition("portal")
	if err != nil {
		t.Fatal(err)
	}
	request := PutRequest{RequestID: "put-1", PipelineRevision: initial.Revision, Nodes: cloneNodes(initial.Nodes)}
	request.Nodes["test"] = NodeDefinition{Enabled: true, TargetID: "macos-electron", InputFrom: "build"}
	updated, err := store.PutDefinition("portal", request)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || !updated.Nodes["test"].Enabled {
		t.Fatalf("unexpected definition: %+v", updated)
	}
	reused, err := store.PutDefinition("portal", request)
	if err != nil || reused.Revision != updated.Revision {
		t.Fatalf("idempotent retry failed: %+v %v", reused, err)
	}
	conflict := request
	conflict.Nodes = cloneNodes(request.Nodes)
	conflict.Nodes["publish"] = NodeDefinition{Enabled: true, TargetID: "macos-developer-id", InputFrom: "build"}
	_, err = store.PutDefinition("portal", conflict)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "idempotency_conflict" {
		t.Fatalf("expected idempotency conflict, got %v", err)
	}
}

func TestRunIdempotencyEventsAndRestartRecovery(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gateway-data")
	now := time.Date(2026, 11, 23, 8, 0, 0, 0, time.UTC)
	store, err := Open(root, []string{"portal"}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	input := RunInput{ProjectID: "portal", PipelineRevision: 1, SourceRef: "main", RequestID: "run-request-1"}
	run, reused, err := store.Start(input, nil)
	if err != nil || reused || run.State != "running" {
		t.Fatalf("unexpected start: %+v reused=%v err=%v", run, reused, err)
	}
	second, reused, err := store.Start(input, nil)
	if err != nil || !reused || second.RunID != run.RunID {
		t.Fatalf("run retry failed: %+v reused=%v err=%v", second, reused, err)
	}
	definition, err := store.GetDefinition("portal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.PutDefinition("portal", PutRequest{RequestID: "put-after-run", PipelineRevision: definition.Revision, Nodes: definition.Nodes}); err != nil {
		t.Fatal(err)
	}
	second, reused, err = store.Start(input, nil)
	if err != nil || !reused || second.RunID != run.RunID {
		t.Fatalf("run retry after revision change failed: %+v reused=%v err=%v", second, reused, err)
	}
	changed := input
	changed.SourceRef = "release/1.0"
	_, _, err = store.Start(changed, nil)
	var apiErr *Error
	if !errors.As(err, &apiErr) || apiErr.Code != "idempotency_conflict" {
		t.Fatalf("expected conflict, got %v", err)
	}

	now = now.Add(time.Minute)
	reopened, err := Open(root, []string{"portal"}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.GetRun(run.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.State != "interrupted" || recovered.Error == nil || recovered.Error.Code != "gateway_restarted" {
		t.Fatalf("run was not interrupted: %+v", recovered)
	}
	events, err := reopened.Events(run.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].Sequence != 1 || events[1].NodeID != "build" || events[1].State != "interrupted" || events[2].State != "interrupted" {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestUnsupportedOwnerCreatesTruthfulFailedRun(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "data"), []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	reason := &RunError{Code: "unsupported_owner_idempotency", Message: "owner contract incomplete"}
	run, _, err := store.Start(RunInput{ProjectID: "portal", PipelineRevision: 1, SourceRef: "main", RequestID: "unsupported-1"}, reason)
	if err != nil {
		t.Fatal(err)
	}
	if run.State != "failed" || run.Nodes["build"].State != "failed" || run.Nodes["test"].State != "skipped" || run.Error.Code != reason.Code {
		t.Fatalf("unexpected run: %+v", run)
	}
	events, err := store.Events(run.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Sequence != 2 || events[1].Sequence != 3 {
		t.Fatalf("unexpected events: %+v", events)
	}
}

func TestDefinitionMutationJournalRecoversAfterRestart(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	store, err := Open(root, []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.GetDefinition("portal")
	if err != nil {
		t.Fatal(err)
	}
	nodes := cloneNodes(current.Nodes)
	nodes["test"] = NodeDefinition{Enabled: true, TargetID: "macos-electron", InputFrom: "build"}
	pending := definitionMutation{Request: PutRequest{RequestID: "journal-1", PipelineRevision: 1, Nodes: nodes}, Result: Definition{ProjectID: "portal", PipelineID: PipelineID, Revision: 2, UpdatedAt: time.Now().UTC(), Nodes: nodes}}
	if err := atomicJSON(store.definitionPendingPath("portal"), pending); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root, []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	recovered, err := reopened.GetDefinition("portal")
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Revision != 2 || !recovered.Nodes["test"].Enabled {
		t.Fatalf("journal was not recovered: %+v", recovered)
	}
	reused, err := reopened.PutDefinition("portal", pending.Request)
	if err != nil || reused.Revision != 2 {
		t.Fatalf("recovered idempotency record missing: %+v %v", reused, err)
	}
}
