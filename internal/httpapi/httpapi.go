package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xt-line/polyforge-kit/gateway/internal/overview"
)

type Generator interface {
	Run(context.Context, *string) (overview.Overview, error)
}

type statusInput struct {
	ProjectID *string `json:"project_id,omitempty" jsonschema:"optional configured project id"`
}

func New(generator Generator, assets fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("GET /api/v1/overview", func(w http.ResponseWriter, r *http.Request) {
		serveOverview(w, r, generator, nil)
	})
	mux.HandleFunc("GET /api/v1/projects/{project_id}", func(w http.ResponseWriter, r *http.Request) {
		projectID := r.PathValue("project_id")
		if projectID == "" || strings.Contains(projectID, "/") {
			writeError(w, http.StatusBadRequest, "invalid_request", "project_id is invalid")
			return
		}
		serveOverview(w, r, generator, &projectID)
	})

	server := mcp.NewServer(&mcp.Implementation{Name: "polyforge-gateway", Version: "0.1.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name: "polyforge.status", Title: "Read Polyforge status",
		Description: "Read the current deterministic portfolio overview or one configured project.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"project_id":{"type":["string","null"],"pattern":"^[a-z0-9][a-z0-9-]{0,62}$"}}}`),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, input statusInput) (*mcp.CallToolResult, overview.Overview, error) {
		result, err := generator.Run(ctx, input.ProjectID)
		return nil, result, err
	})
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true})
	mux.Handle("POST /mcp", mcpHandler)

	fileServer := http.FileServer(http.FS(assets))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" && r.URL.Path != "/app.js" && r.URL.Path != "/styles.css" {
			http.NotFound(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	}))
	return noStore(mux)
}

func serveOverview(w http.ResponseWriter, r *http.Request, generator Generator, projectID *string) {
	result, err := generator.Run(r.Context(), projectID)
	if err != nil {
		var apiErr *overview.Error
		if errors.As(err, &apiErr) {
			status := http.StatusBadRequest
			if apiErr.Code == "project_not_found" {
				status = http.StatusNotFound
			}
			writeError(w, status, apiErr.Code, apiErr.Message)
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_projection_error", "overview could not be generated")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(result)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
