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
	"github.com/xt-line/polyforge-kit/gateway/internal/overview"
)

type generatorFunc func(context.Context, *string) (overview.Overview, error)

func (f generatorFunc) Run(ctx context.Context, id *string) (overview.Overview, error) {
	return f(ctx, id)
}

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
