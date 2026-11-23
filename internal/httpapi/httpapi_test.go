package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xt-line/polyforge-kit/gateway/internal/inventory"
	"github.com/xt-line/polyforge-kit/gateway/internal/overview"
	"github.com/xt-line/polyforge-kit/gateway/internal/pipeline"
)

type generatorFunc func(context.Context, *string) (overview.Overview, error)

func (f generatorFunc) Run(ctx context.Context, id *string) (overview.Overview, error) {
	return f(ctx, id)
}

type starterFunc func(pipeline.RunInput) (pipeline.Run, bool, error)

func (f starterFunc) Start(input pipeline.RunInput) (pipeline.Run, bool, error) { return f(input) }

func TestRESTAndMCPReturnSameSchema(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	generator := generatorFunc(func(_ context.Context, id *string) (overview.Overview, error) {
		scope := "portfolio"
		if id != nil {
			scope = "project"
		}
		return overview.Overview{SchemaVersion: overview.SchemaVersion, Report: overview.Report{Scope: scope, ProjectID: id, ObservedAt: now, Termination: "completed", OverallStatus: "unavailable"}, Projects: []overview.Project{}, Evidence: []overview.Evidence{}, Unknowns: []overview.Unknown{}, Conflicts: []overview.Conflict{}, FollowUp: overview.FollowUp{Supported: true, ProjectIDs: []string{"example"}}}, nil
	})
	assets := fstest.MapFS{"index.html": {Data: []byte(`<main>source health unknown unavailable stale self_report truncated</main>`)}, "app.js": {Data: []byte(`fetch('/api/v1/overview')`)}, "styles.css": {Data: []byte(`body{color:black}`)}}
	server := httptest.NewServer(New(generator, assets))
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/overview")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("missing no-store")
	}
	var rest map[string]any
	if err := json.NewDecoder(response.Body).Decode(&rest); err != nil {
		t.Fatal(err)
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "gateway-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "polyforge.status" || tools.Tools[0].Annotations == nil || !tools.Tools[0].Annotations.ReadOnlyHint {
		t.Fatalf("unexpected tools: %+v", tools.Tools)
	}
	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: "polyforge.status", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content type %T", result.StructuredContent)
	}
	if !jsonEqual(rest, structured) {
		t.Fatalf("REST and MCP differ\nREST=%v\nMCP=%v", rest, structured)
	}
	if len(result.Content) == 0 {
		t.Fatal("MCP compatibility text content missing")
	}
}

func TestEmbeddedSurfaceAndProjectError(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte(`unknown unavailable stale self_report truncated source health`)}, "app.js": {Data: []byte(`/api/v1/overview /api/v1/projects/`)}, "styles.css": {Data: []byte(`body{}`)}}
	generator := generatorFunc(func(_ context.Context, id *string) (overview.Overview, error) {
		if id != nil {
			return overview.Overview{}, &overview.Error{Code: "project_not_found", Message: "missing"}
		}
		return overview.Overview{}, nil
	})
	server := httptest.NewServer(New(generator, assets))
	defer server.Close()
	for _, path := range []string{"/", "/app.js", "/styles.css"} {
		response, err := http.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != 200 || len(body) == 0 {
			t.Fatalf("asset %s: %d %q", path, response.StatusCode, body)
		}
	}
	response, err := http.Get(server.URL + "/api/v1/projects/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatalf("got %d", response.StatusCode)
	}
	body, _ := io.ReadAll(response.Body)
	if !strings.Contains(string(body), "project_not_found") {
		t.Fatalf("unsafe error shape: %s", body)
	}
}

func jsonEqual(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return string(left) == string(right)
}

func TestControlBoundaryAndPipelineREST(t *testing.T) {
	store, err := pipeline.Open(t.TempDir(), []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	generator := generatorFunc(func(context.Context, *string) (overview.Overview, error) { return overview.Overview{}, nil })
	handler := NewWithOptions(Options{
		Generator: generator,
		Assets:    fstest.MapFS{"index.html": {Data: []byte("portal")}, "app.js": {Data: []byte("//")}, "styles.css": {Data: []byte("body{}")}},
		Inventory: inventory.Config{Projects: []inventory.Project{{ProjectID: "portal", PMProjectKey: "PORTAL"}}},
		Pipelines: store, Runner: starterFunc(func(input pipeline.RunInput) (pipeline.Run, bool, error) { return store.Start(input) }), ControlToken: "secret", AllowedHost: "127.0.0.1:8930",
	})

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8930/api/v1/control/bootstrap", nil)
	request.Host, request.RemoteAddr = "127.0.0.1:8930", "127.0.0.1:43210"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 || !strings.Contains(response.Body.String(), "secret") {
		t.Fatalf("bootstrap: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8930/api/v1/control/bootstrap", nil)
	request.Host, request.RemoteAddr = "evil.example", "127.0.0.1:43210"
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 403 || !strings.Contains(response.Body.String(), "host_rejected") {
		t.Fatalf("host boundary: %d %s", response.Code, response.Body.String())
	}

	body := `{"request_id":"put-1","pipeline_revision":1,"nodes":{"build":{"enabled":true,"target_id":"macos-electron","input_from":""},"test":{"enabled":true,"target_id":"macos-electron","input_from":"build"},"publish":{"enabled":false,"target_id":"macos-developer-id","input_from":"build"}}}`
	request = httptest.NewRequest(http.MethodPut, "http://127.0.0.1:8930/api/v1/projects/portal/pipeline", strings.NewReader(body))
	request.Host, request.RemoteAddr = "127.0.0.1:8930", "127.0.0.1:43210"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-PolyForge-Control-Token", "secret")
	request.Header.Set("Idempotency-Key", "put-1")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"revision":2`) {
		t.Fatalf("pipeline put: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8930/api/v1/projects/portal/pipeline-runs", strings.NewReader(`{"project_id":"portal","pipeline_revision":2,"source_ref":"main","request_id":"run-1"}`))
	request.Host, request.RemoteAddr = "127.0.0.1:8930", "127.0.0.1:43210"
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-PolyForge-Control-Token", "secret")
	request.Header.Set("Idempotency-Key", "run-1")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 201 || !strings.Contains(response.Body.String(), `"state":"running"`) {
		t.Fatalf("pipeline run: %d %s", response.Code, response.Body.String())
	}
}

func TestControlMCPToolCatalogAnnotations(t *testing.T) {
	store, err := pipeline.Open(t.TempDir(), []string{"portal"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := newControlMCP(store, starterFunc(func(input pipeline.RunInput) (pipeline.Run, bool, error) { return store.Start(input) }))
	httpServer := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))
	defer httpServer.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "control-test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: httpServer.URL, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"pipeline.get": "read", "pipeline.put": "write", "pipeline.start": "write", "pipeline.status": "read", "pipeline.list": "read"}
	if len(result.Tools) != len(want) {
		t.Fatalf("unexpected tools: %+v", result.Tools)
	}
	for _, tool := range result.Tools {
		kind, ok := want[tool.Name]
		if !ok || tool.Annotations == nil || !tool.Annotations.IdempotentHint {
			t.Fatalf("unexpected tool: %+v", tool)
		}
		if kind == "read" && !tool.Annotations.ReadOnlyHint {
			t.Fatalf("read tool annotation: %+v", tool)
		}
		if kind == "write" && (tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint) {
			t.Fatalf("write tool annotation: %+v", tool)
		}
	}
}
