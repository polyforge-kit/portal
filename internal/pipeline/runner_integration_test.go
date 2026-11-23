package pipeline_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xt-line/polyforge-kit/gateway/internal/pipeline"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
)

type buildStartInput struct {
	TargetID  string `json:"target_id"`
	Ref       string `json:"ref"`
	RequestID string `json:"request_id"`
}

type downstreamStartInput struct {
	TargetID       string `json:"target_id"`
	ArtifactPath   string `json:"artifact_path"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	Version        string `json:"version,omitempty"`
	RequestID      string `json:"request_id"`
}

type jobInput struct {
	JobID string `json:"job_id"`
}

type logInput struct {
	JobID      string `json:"job_id"`
	After      int64  `json:"after"`
	LimitBytes int    `json:"limit_bytes"`
}

type recordedStart struct {
	Service string
	Target  string
	Ref     string
	Path    string
	SHA256  string
	Version string
	Request string
}

func TestEngineRunsThroughMCPAndHandsOffExactArtifact(t *testing.T) {
	sha := strings.Repeat("a", 64)
	publishedSHA := strings.Repeat("b", 64)
	var mu sync.Mutex
	starts := []recordedStart{}
	record := func(value recordedStart) {
		mu.Lock()
		defer mu.Unlock()
		starts = append(starts, value)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "fake-owner", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "build.start"}, func(_ context.Context, _ *mcp.CallToolRequest, input buildStartInput) (*mcp.CallToolResult, map[string]any, error) {
		record(recordedStart{Service: "build", Target: input.TargetID, Ref: input.Ref, Request: input.RequestID})
		return nil, map[string]any{"job_id": "build-job", "state": "running"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "test.start"}, func(_ context.Context, _ *mcp.CallToolRequest, input downstreamStartInput) (*mcp.CallToolResult, map[string]any, error) {
		record(recordedStart{Service: "test", Target: input.TargetID, Path: input.ArtifactPath, SHA256: input.ArtifactSHA256, Request: input.RequestID})
		return nil, map[string]any{"job_id": "test-job", "state": "running"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "publish.start"}, func(_ context.Context, _ *mcp.CallToolRequest, input downstreamStartInput) (*mcp.CallToolResult, map[string]any, error) {
		record(recordedStart{Service: "publish", Target: input.TargetID, Path: input.ArtifactPath, SHA256: input.ArtifactSHA256, Version: input.Version, Request: input.RequestID})
		return nil, map[string]any{"job_id": "publish-job", "state": "running"}, nil
	})
	for _, service := range []string{"build", "test", "publish"} {
		service := service
		mcp.AddTool(server, &mcp.Tool{Name: service + ".status"}, func(_ context.Context, _ *mcp.CallToolRequest, input jobInput) (*mcp.CallToolResult, map[string]any, error) {
			return nil, map[string]any{"job_id": input.JobID, "state": "succeeded", "stage": "finished", "error": nil}, nil
		})
		mcp.AddTool(server, &mcp.Tool{Name: service + ".log"}, func(_ context.Context, _ *mcp.CallToolRequest, input logInput) (*mcp.CallToolResult, map[string]any, error) {
			return nil, map[string]any{"text": service + " log", "next_after": 9, "eof": true, "truncated": false}, nil
		})
	}
	mcp.AddTool(server, &mcp.Tool{Name: "build.artifact"}, func(_ context.Context, _ *mcp.CallToolRequest, input jobInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"producer_service": "build-service", "producer_job_id": input.JobID, "name": "app.zip", "path": "/tmp/build/app.zip", "size_bytes": 1024, "sha256": sha, "content_type": "application/zip"}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "test.report"}, func(_ context.Context, _ *mcp.CallToolRequest, input jobInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"report_path": "/tmp/test/report.json", "report": map[string]any{"job_id": input.JobID, "summary": map[string]any{"passed": 3, "failed": 0}}}, nil
	})
	mcp.AddTool(server, &mcp.Tool{Name: "publish.artifact"}, func(_ context.Context, _ *mcp.CallToolRequest, input jobInput) (*mcp.CallToolResult, map[string]any, error) {
		return nil, map[string]any{"producer_service": "publish-service", "producer_job_id": input.JobID, "name": "app-signed.zip", "path": "/tmp/publish/app-signed.zip", "size_bytes": 1200, "sha256": publishedSHA, "content_type": "application/zip", "version": "1.2.3"}, nil
	})

	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	store := configuredStore(t, true, true)
	reader := source.NewLiveReader(map[string]string{"build": httpServer.URL, "test": httpServer.URL, "publish": httpServer.URL})
	engine := pipeline.NewEngine(store, reader)
	engine.PollInterval = time.Millisecond
	started, reused, err := engine.Start(pipeline.RunInput{ProjectID: "portal", PipelineRevision: 2, SourceRef: "main", PublishVersion: "1.2.3", RequestID: "mcp-success"})
	if err != nil || reused {
		t.Fatalf("start = %+v reused=%v err=%v", started, reused, err)
	}
	run := waitForRun(t, store, started.RunID)
	if run.State != "succeeded" || len(run.Artifacts) != 2 || run.Nodes["test"].Result == nil {
		t.Fatalf("run = %+v", run)
	}
	if run.Nodes["build"].Log == nil || run.Nodes["test"].Log == nil || run.Nodes["publish"].Log == nil {
		t.Fatalf("owner logs were not persisted: %+v", run.Nodes)
	}
	mu.Lock()
	gotStarts := append([]recordedStart(nil), starts...)
	mu.Unlock()
	if len(gotStarts) != 3 {
		t.Fatalf("starts = %+v", gotStarts)
	}
	for index, service := range []string{"build", "test", "publish"} {
		if gotStarts[index].Service != service || gotStarts[index].Request != started.RunID+":"+service {
			t.Fatalf("start %d = %+v", index, gotStarts[index])
		}
	}
	for _, downstream := range gotStarts[1:] {
		if downstream.Path != "/tmp/build/app.zip" || downstream.SHA256 != sha {
			t.Fatalf("artifact handoff = %+v", downstream)
		}
	}
	if gotStarts[2].Version != "1.2.3" {
		t.Fatalf("publish input = %+v", gotStarts[2])
	}
}

func TestEnginePreservesStructuredMCPBusyError(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fake-owner", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "build.start"}, func(context.Context, *mcp.CallToolRequest, buildStartInput) (*mcp.CallToolResult, map[string]any, error) {
		result := &mcp.CallToolResult{StructuredContent: map[string]any{"code": "build_busy", "message": "another build is running", "active_job_id": "job-active"}}
		result.SetError(errors.New(`{"code":"build_busy","message":"another build is running","active_job_id":"job-active"}`))
		return result, nil, nil
	})
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	store := configuredStore(t, false, false)
	reader := source.NewLiveReader(map[string]string{"build": httpServer.URL, "test": httpServer.URL, "publish": httpServer.URL})
	engine := pipeline.NewEngine(store, reader)
	started, _, err := engine.Start(pipeline.RunInput{ProjectID: "portal", PipelineRevision: 1, SourceRef: "main", RequestID: "mcp-busy"})
	if err != nil {
		t.Fatal(err)
	}
	run := waitForRun(t, store, started.RunID)
	if run.State != "failed" || run.Error == nil || run.Error.Code != "build_busy" || run.Error.SourceCode != "build_busy" || run.Error.ActiveJobID != "job-active" {
		t.Fatalf("busy result = %+v", run)
	}
}

func configuredStore(t *testing.T, testEnabled, publishEnabled bool) *pipeline.Store {
	t.Helper()
	store, err := pipeline.Open(filepath.Join(t.TempDir(), "data"), []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !testEnabled && !publishEnabled {
		return store
	}
	definition, err := store.GetDefinition("portal")
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]pipeline.NodeDefinition{}
	for key, value := range definition.Nodes {
		nodes[key] = value
	}
	nodes["test"] = pipeline.NodeDefinition{Enabled: testEnabled, TargetID: "macos-electron", InputFrom: "build"}
	nodes["publish"] = pipeline.NodeDefinition{Enabled: publishEnabled, TargetID: "macos-developer-id", InputFrom: "build"}
	if _, err := store.PutDefinition("portal", pipeline.PutRequest{RequestID: "configure", PipelineRevision: 1, Nodes: nodes}); err != nil {
		t.Fatal(err)
	}
	return store
}

func waitForRun(t *testing.T, store *pipeline.Store, runID string) pipeline.Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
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
	return pipeline.Run{}
}
