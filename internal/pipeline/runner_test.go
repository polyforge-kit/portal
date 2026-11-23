package pipeline

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeOwner struct {
	mu          sync.Mutex
	starts      []fakeStart
	startErrors map[string]error
	statuses    map[string][]OwnerStatus
	artifacts   map[string]Artifact
	report      map[string]any
	logs        map[string]LogSnapshot
	startBlock  <-chan struct{}
}

type fakeStart struct {
	Service string
	Request OwnerStartRequest
}

func (f *fakeOwner) Start(_ context.Context, service string, request OwnerStartRequest) (OwnerStartResult, error) {
	if f.startBlock != nil {
		<-f.startBlock
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, fakeStart{Service: service, Request: request})
	if err := f.startErrors[service]; err != nil {
		return OwnerStartResult{}, err
	}
	return OwnerStartResult{JobID: service + "-job", State: "running"}, nil
}

func TestEngineStartReturnsAfterDurableRunBeforeOwnerCompletes(t *testing.T) {
	store := newPipelineStore(t, false, false)
	block := make(chan struct{})
	owner := &fakeOwner{
		startBlock:  block,
		startErrors: map[string]error{},
		statuses:    map[string][]OwnerStatus{"build": {{State: "succeeded", Stage: "finished"}}},
		artifacts:   map[string]Artifact{"build": {ProducerService: "build-service", Name: "app.zip", Path: "/tmp/app.zip", SizeBytes: 1, SHA256: strings.Repeat("d", 64), ContentType: "application/zip"}},
		logs:        map[string]LogSnapshot{},
	}
	engine := NewEngine(store, owner)
	started, reused, err := engine.Start(RunInput{ProjectID: "portal", PipelineRevision: 1, SourceRef: "main", RequestID: "detached-start"})
	if err != nil || reused || started.State != "running" {
		t.Fatalf("start = %+v reused=%v err=%v", started, reused, err)
	}
	persisted, err := store.GetRun(started.RunID)
	if err != nil || persisted.State != "running" {
		t.Fatalf("persisted run = %+v err=%v", persisted, err)
	}
	close(block)
	if run := waitRun(t, store, started.RunID); run.State != "succeeded" {
		t.Fatalf("run = %+v", run)
	}
}

func (f *fakeOwner) Status(_ context.Context, service, jobID string) (OwnerStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := f.statuses[service]
	if len(items) == 0 {
		return OwnerStatus{}, errors.New("missing fake status")
	}
	status := items[0]
	if len(items) > 1 {
		f.statuses[service] = items[1:]
	}
	status.JobID = jobID
	return status, nil
}

func (f *fakeOwner) Artifact(_ context.Context, service, jobID string) (Artifact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	artifact, ok := f.artifacts[service]
	if !ok {
		return Artifact{}, errors.New("missing fake artifact")
	}
	artifact.ProducerJobID = jobID
	return artifact, nil
}

func (f *fakeOwner) Report(context.Context, string) (map[string]any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.report, nil
}

func (f *fakeOwner) Log(_ context.Context, service, _ string, _ int64, _ int) (LogSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.logs[service], nil
}

func TestEngineRunsExactBuildTestPublishChain(t *testing.T) {
	store := newPipelineStore(t, true, true)
	sha := strings.Repeat("a", 64)
	owner := &fakeOwner{
		startErrors: map[string]error{},
		statuses: map[string][]OwnerStatus{
			"build":   {{State: "running", Stage: "building"}, {State: "succeeded", Stage: "finished"}},
			"test":    {{State: "succeeded", Stage: "finished"}},
			"publish": {{State: "running", Stage: "publishing"}, {State: "succeeded", Stage: "finished"}},
		},
		artifacts: map[string]Artifact{
			"build":   {ProducerService: "build-service", Name: "app.zip", Path: "/tmp/build/app.zip", SizeBytes: 1024, SHA256: sha, ContentType: "application/zip"},
			"publish": {ProducerService: "publish-service", Name: "app-signed.zip", Path: "/tmp/publish/app-signed.zip", SizeBytes: 1200, SHA256: strings.Repeat("b", 64), ContentType: "application/zip", Version: "1.2.3"},
		},
		report: map[string]any{"report": map[string]any{"state": "succeeded"}, "report_path": "/tmp/test/report.json"},
		logs:   map[string]LogSnapshot{"build": {Text: "build log", EOF: true}, "test": {Text: "test log", EOF: true}, "publish": {Text: "publish log", EOF: true}},
	}
	engine := NewEngine(store, owner)
	engine.PollInterval = time.Millisecond
	started, reused, err := engine.Start(RunInput{ProjectID: "portal", PipelineRevision: 2, SourceRef: "main", PublishVersion: "1.2.3", RequestID: "request-success"})
	if err != nil || reused {
		t.Fatalf("start = %+v reused=%v err=%v", started, reused, err)
	}
	run := waitRun(t, store, started.RunID)
	if run.State != "succeeded" || len(run.Artifacts) != 2 {
		t.Fatalf("run = %+v", run)
	}
	if run.Nodes["test"].Result == nil || run.Nodes["test"].Log.Text != "test log" {
		t.Fatalf("test node = %+v", run.Nodes["test"])
	}
	if run.Artifacts[0].Kind != "build" || run.Artifacts[1].Kind != "publish" || run.Artifacts[0].SHA256 != sha {
		t.Fatalf("artifacts = %+v", run.Artifacts)
	}
	owner.mu.Lock()
	starts := append([]fakeStart(nil), owner.starts...)
	owner.mu.Unlock()
	if len(starts) != 3 {
		t.Fatalf("starts = %+v", starts)
	}
	for index, service := range []string{"build", "test", "publish"} {
		if starts[index].Service != service || starts[index].Request.RequestID != started.RunID+":"+service {
			t.Fatalf("start %d = %+v", index, starts[index])
		}
	}
	if starts[1].Request.Artifact == nil || starts[2].Request.Artifact == nil || *starts[1].Request.Artifact != *starts[2].Request.Artifact || starts[1].Request.Artifact.SHA256 != sha {
		t.Fatalf("artifact handoff changed: %+v", starts)
	}
	if starts[2].Request.Version != "1.2.3" {
		t.Fatalf("publish version = %q", starts[2].Request.Version)
	}
	events, err := store.Events(started.RunID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for index, event := range events {
		if event.Sequence != int64(index+1) {
			t.Fatalf("event sequence = %+v", events)
		}
	}
}

func TestEngineStopsDownstreamOnFailureAndBusy(t *testing.T) {
	t.Run("owner failure", func(t *testing.T) {
		store := newPipelineStore(t, true, true)
		owner := &fakeOwner{startErrors: map[string]error{}, statuses: map[string][]OwnerStatus{"build": {{State: "failed", Stage: "building", Error: &RunError{Code: "build_failed", Message: "compiler failed"}}}}, artifacts: map[string]Artifact{}, logs: map[string]LogSnapshot{}}
		engine := NewEngine(store, owner)
		engine.PollInterval = time.Millisecond
		started, _, err := engine.Start(RunInput{ProjectID: "portal", PipelineRevision: 2, SourceRef: "main", PublishVersion: "1.0.0", RequestID: "request-failed"})
		if err != nil {
			t.Fatal(err)
		}
		run := waitRun(t, store, started.RunID)
		if run.State != "failed" || run.Error.Code != "build_failed" || run.Nodes["test"].State != "skipped" || run.Nodes["publish"].State != "skipped" {
			t.Fatalf("run = %+v", run)
		}
		if len(owner.starts) != 1 {
			t.Fatalf("downstream started: %+v", owner.starts)
		}
	})
	t.Run("busy", func(t *testing.T) {
		store := newPipelineStore(t, true, false)
		owner := &fakeOwner{startErrors: map[string]error{"build": &RunError{Code: "build_busy", Message: "busy", SourceCode: "build_busy", ActiveJobID: "active-build"}}, statuses: map[string][]OwnerStatus{}, artifacts: map[string]Artifact{}, logs: map[string]LogSnapshot{}}
		engine := NewEngine(store, owner)
		started, _, err := engine.Start(RunInput{ProjectID: "portal", PipelineRevision: 2, SourceRef: "main", RequestID: "request-busy"})
		if err != nil {
			t.Fatal(err)
		}
		run := waitRun(t, store, started.RunID)
		if run.State != "failed" || run.Error.Code != "build_busy" || run.Error.ActiveJobID != "active-build" || run.Error.SourceCode != "build_busy" {
			t.Fatalf("run = %+v", run)
		}
	})
}

func TestEngineRunRequestIdempotencyDoesNotStartTwice(t *testing.T) {
	store := newPipelineStore(t, false, false)
	owner := &fakeOwner{startErrors: map[string]error{}, statuses: map[string][]OwnerStatus{"build": {{State: "succeeded", Stage: "finished"}}}, artifacts: map[string]Artifact{"build": {ProducerService: "build-service", Name: "app.zip", Path: "/tmp/app.zip", SizeBytes: 1, SHA256: strings.Repeat("c", 64), ContentType: "application/zip"}}, logs: map[string]LogSnapshot{}}
	engine := NewEngine(store, owner)
	engine.PollInterval = time.Millisecond
	input := RunInput{ProjectID: "portal", PipelineRevision: 1, SourceRef: "main", RequestID: "same-request"}
	first, reused, err := engine.Start(input)
	if err != nil || reused {
		t.Fatalf("first = %+v %v %v", first, reused, err)
	}
	second, reused, err := engine.Start(input)
	if err != nil || !reused || second.RunID != first.RunID {
		t.Fatalf("second = %+v %v %v", second, reused, err)
	}
	waitRun(t, store, first.RunID)
	owner.mu.Lock()
	count := len(owner.starts)
	owner.mu.Unlock()
	if count != 1 {
		t.Fatalf("start count = %d", count)
	}
	conflict := input
	conflict.SourceRef = "release"
	if _, _, err := engine.Start(conflict); err == nil {
		t.Fatal("expected idempotency conflict")
	}
}

func newPipelineStore(t *testing.T, testEnabled, publishEnabled bool) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "data"), []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if testEnabled || publishEnabled {
		definition, err := store.GetDefinition("portal")
		if err != nil {
			t.Fatal(err)
		}
		nodes := cloneNodes(definition.Nodes)
		nodes["test"] = NodeDefinition{Enabled: testEnabled, TargetID: "macos-electron", InputFrom: "build"}
		nodes["publish"] = NodeDefinition{Enabled: publishEnabled, TargetID: "macos-developer-id", InputFrom: "build"}
		if _, err := store.PutDefinition("portal", PutRequest{RequestID: "configure", PipelineRevision: 1, Nodes: nodes}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func waitRun(t *testing.T, store *Store, runID string) Run {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		run, err := store.GetRun(runID)
		if err != nil {
			t.Fatal(err)
		}
		if run.State != "running" {
			return run
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("pipeline run did not finish")
	return Run{}
}
