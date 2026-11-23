package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xt-line/polyforge-kit/gateway/internal/inventory"
	"github.com/xt-line/polyforge-kit/gateway/internal/overview"
	"github.com/xt-line/polyforge-kit/gateway/internal/pipeline"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
)

const maxControlBody = 64 << 10

type Generator interface {
	Run(context.Context, *string) (overview.Overview, error)
}

type Options struct {
	Generator    Generator
	Assets       fs.FS
	Inventory    inventory.Config
	Pipelines    *pipeline.Store
	Runner       PipelineStarter
	Sources      source.PortalReader
	ControlToken string
	AllowedHost  string
}

type PipelineStarter interface {
	Start(pipeline.RunInput) (pipeline.Run, bool, error)
}

type statusInput struct {
	ProjectID *string `json:"project_id,omitempty" jsonschema:"optional configured project id"`
}
type pipelineGetInput struct {
	ProjectID string `json:"project_id"`
}
type pipelinePutInput struct {
	ProjectID        string                             `json:"project_id"`
	RequestID        string                             `json:"request_id"`
	PipelineRevision int64                              `json:"pipeline_revision"`
	Nodes            map[string]pipeline.NodeDefinition `json:"nodes"`
}
type pipelineStartInput struct {
	ProjectID        string `json:"project_id"`
	PipelineRevision int64  `json:"pipeline_revision"`
	SourceRef        string `json:"source_ref"`
	PublishVersion   string `json:"publish_version,omitempty"`
	RequestID        string `json:"request_id"`
}
type pipelineStatusInput struct {
	RunID string `json:"run_id"`
}
type pipelineListInput struct {
	ProjectID string `json:"project_id,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}
type runListOutput struct {
	Items []pipeline.Run `json:"items"`
}

func New(generator Generator, assets fs.FS) http.Handler {
	return NewWithOptions(Options{Generator: generator, Assets: assets})
}

func NewWithOptions(options Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /api/v1/overview", func(w http.ResponseWriter, r *http.Request) { serveOverview(w, r, options.Generator, nil) })
	mux.HandleFunc("GET /api/v1/projects/{project_id}", func(w http.ResponseWriter, r *http.Request) {
		projectID := r.PathValue("project_id")
		if projectID == "" || strings.Contains(projectID, "/") {
			writeError(w, 400, "invalid_request", "project_id is invalid")
			return
		}
		serveOverview(w, r, options.Generator, &projectID)
	})
	if options.Sources != nil {
		mux.HandleFunc("GET /api/v1/projects/{project_id}/issues", func(w http.ResponseWriter, r *http.Request) { serveIssueList(w, r, options) })
		mux.HandleFunc("GET /api/v1/projects/{project_id}/issues/{issue_key}", func(w http.ResponseWriter, r *http.Request) { serveIssue(w, r, options) })
		mux.HandleFunc("GET /api/v1/service-jobs/{service}/{job_id}/status", func(w http.ResponseWriter, r *http.Request) { serveJobRead(w, r, options, "status") })
		mux.HandleFunc("GET /api/v1/service-jobs/{service}/{job_id}/result", func(w http.ResponseWriter, r *http.Request) { serveJobRead(w, r, options, "result") })
		mux.HandleFunc("GET /api/v1/service-jobs/{service}/{job_id}/log", func(w http.ResponseWriter, r *http.Request) { serveJobRead(w, r, options, "log") })
	}

	readOnly := mcp.NewServer(&mcp.Implementation{Name: "polyforge-gateway", Version: "0.2.0"}, nil)
	mcp.AddTool(readOnly, &mcp.Tool{Name: "polyforge.status", Title: "Read PolyForge status", Description: "Read the current deterministic portfolio overview or one configured project.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}, InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"project_id":{"type":["string","null"],"pattern":"^[a-z0-9][a-z0-9-]{0,62}$"}}}`)}, func(ctx context.Context, _ *mcp.CallToolRequest, input statusInput) (*mcp.CallToolResult, overview.Overview, error) {
		result, err := options.Generator.Run(ctx, input.ProjectID)
		return nil, result, err
	})
	mux.Handle("POST /mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return readOnly }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true}))

	if options.Pipelines != nil {
		mux.HandleFunc("GET /api/v1/control/bootstrap", func(w http.ResponseWriter, r *http.Request) {
			if err := validateLocalRequest(r, options.AllowedHost); err != nil {
				writeSecurityError(w, err)
				return
			}
			writeJSON(w, 200, map[string]any{"control_token": options.ControlToken, "header": "X-PolyForge-Control-Token"})
		})
		mux.HandleFunc("GET /api/v1/projects/{project_id}/pipeline", func(w http.ResponseWriter, r *http.Request) {
			if !guardLocal(w, r, options) {
				return
			}
			value, err := options.Pipelines.GetDefinition(r.PathValue("project_id"))
			writePipelineResult(w, value, err, 200)
		})
		mux.HandleFunc("PUT /api/v1/projects/{project_id}/pipeline", func(w http.ResponseWriter, r *http.Request) {
			if !guardMutation(w, r, options) {
				return
			}
			var request pipeline.PutRequest
			if !decodeControlJSON(w, r, &request) || !matchIdempotency(w, r, request.RequestID) {
				return
			}
			value, err := options.Pipelines.PutDefinition(r.PathValue("project_id"), request)
			writePipelineResult(w, value, err, 200)
		})
		mux.HandleFunc("POST /api/v1/projects/{project_id}/pipeline-runs", func(w http.ResponseWriter, r *http.Request) {
			if !guardMutation(w, r, options) {
				return
			}
			var input pipeline.RunInput
			if !decodeControlJSON(w, r, &input) || !matchIdempotency(w, r, input.RequestID) {
				return
			}
			if input.ProjectID != r.PathValue("project_id") {
				writeError(w, 400, "invalid_request", "body project_id must match the path")
				return
			}
			if options.Runner == nil {
				writeError(w, 503, "pipeline_unavailable", "pipeline runner is not configured")
				return
			}
			value, reused, err := options.Runner.Start(input)
			if err != nil {
				writePipelineError(w, err)
				return
			}
			writeJSON(w, 201, map[string]any{"run": value, "reused": reused})
		})
		mux.HandleFunc("GET /api/v1/pipeline-runs", func(w http.ResponseWriter, r *http.Request) {
			if !guardLocal(w, r, options) {
				return
			}
			limit, ok := intQuery(w, r, "limit", 20)
			if !ok {
				return
			}
			items, err := options.Pipelines.ListRuns(r.URL.Query().Get("project_id"), limit)
			writePipelineResult(w, runListOutput{Items: items}, err, 200)
		})
		mux.HandleFunc("GET /api/v1/pipeline-runs/{run_id}", func(w http.ResponseWriter, r *http.Request) {
			if !guardLocal(w, r, options) {
				return
			}
			value, err := options.Pipelines.GetRun(r.PathValue("run_id"))
			writePipelineResult(w, value, err, 200)
		})
		mux.HandleFunc("GET /api/v1/pipeline-runs/{run_id}/events", func(w http.ResponseWriter, r *http.Request) {
			if !guardLocal(w, r, options) {
				return
			}
			after, ok := int64Query(w, r, "after", 0)
			if !ok {
				return
			}
			items, err := options.Pipelines.Events(r.PathValue("run_id"), after)
			writePipelineResult(w, map[string]any{"items": items}, err, 200)
		})
		control := newControlMCP(options.Pipelines, options.Runner)
		controlHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return control }, &mcp.StreamableHTTPOptions{JSONResponse: true, Stateless: true})
		mux.Handle("POST /control/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if guardMutation(w, r, options) {
				controlHandler.ServeHTTP(w, r)
			}
		}))
	}

	fileServer := http.FileServer(http.FS(options.Assets))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" && r.URL.Path != "/app.js" && r.URL.Path != "/styles.css" {
			http.NotFound(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	}))
	return noStore(securityHeaders(mux))
}

func newControlMCP(store *pipeline.Store, runner PipelineStarter) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "polyforge-gateway-control", Version: "0.2.0"}, nil)
	read := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: boolPtr(false)}
	write := &mcp.ToolAnnotations{ReadOnlyHint: false, IdempotentHint: true, DestructiveHint: boolPtr(false), OpenWorldHint: boolPtr(false)}
	mcp.AddTool(server, &mcp.Tool{Name: "pipeline.get", Description: "Read the fixed delivery pipeline definition for a configured project.", Annotations: read}, func(_ context.Context, _ *mcp.CallToolRequest, input pipelineGetInput) (*mcp.CallToolResult, pipeline.Definition, error) {
		value, err := store.GetDefinition(input.ProjectID)
		return nil, value, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "pipeline.put", Description: "Replace fixed delivery nodes using optimistic revision and request idempotency.", Annotations: write}, func(_ context.Context, _ *mcp.CallToolRequest, input pipelinePutInput) (*mcp.CallToolResult, pipeline.Definition, error) {
		value, err := store.PutDefinition(input.ProjectID, pipeline.PutRequest{RequestID: input.RequestID, PipelineRevision: input.PipelineRevision, Nodes: input.Nodes})
		return nil, value, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "pipeline.start", Description: "Create a durable delivery run and asynchronously execute the fixed owner chain.", Annotations: write}, func(_ context.Context, _ *mcp.CallToolRequest, input pipelineStartInput) (*mcp.CallToolResult, pipeline.Run, error) {
		if runner == nil {
			return nil, pipeline.Run{}, &pipeline.Error{Code: "pipeline_unavailable", Message: "pipeline runner is not configured", HTTPStatus: 503}
		}
		value, _, err := runner.Start(pipeline.RunInput{ProjectID: input.ProjectID, PipelineRevision: input.PipelineRevision, SourceRef: input.SourceRef, PublishVersion: input.PublishVersion, RequestID: input.RequestID})
		return nil, value, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "pipeline.status", Description: "Read one durable pipeline run.", Annotations: read}, func(_ context.Context, _ *mcp.CallToolRequest, input pipelineStatusInput) (*mcp.CallToolResult, pipeline.Run, error) {
		value, err := store.GetRun(input.RunID)
		return nil, value, err
	})
	mcp.AddTool(server, &mcp.Tool{Name: "pipeline.list", Description: "List recent durable pipeline runs.", Annotations: read}, func(_ context.Context, _ *mcp.CallToolRequest, input pipelineListInput) (*mcp.CallToolResult, runListOutput, error) {
		items, err := store.ListRuns(input.ProjectID, input.Limit)
		return nil, runListOutput{Items: items}, err
	})
	return server
}

func serveOverview(w http.ResponseWriter, r *http.Request, generator Generator, projectID *string) {
	result, err := generator.Run(r.Context(), projectID)
	if err != nil {
		var apiErr *overview.Error
		if errors.As(err, &apiErr) {
			status := 400
			if apiErr.Code == "project_not_found" {
				status = 404
			}
			writeError(w, status, apiErr.Code, apiErr.Message)
			return
		}
		writeError(w, 500, "internal_projection_error", "overview could not be generated")
		return
	}
	writeJSON(w, 200, result)
}

func serveIssueList(w http.ResponseWriter, r *http.Request, options Options) {
	if options.AllowedHost != "" && !guardLocal(w, r, options) {
		return
	}
	project, ok := configuredProject(options.Inventory, r.PathValue("project_id"))
	if !ok {
		writeError(w, 404, "project_not_found", "project_id is not configured")
		return
	}
	limit, valid := intQuery(w, r, "limit", 50)
	if !valid {
		return
	}
	if limit < 1 || limit > 100 {
		writeError(w, 400, "invalid_request", "limit must be between 1 and 100")
		return
	}
	queryText, ok := boundedQuery(w, r, "q", 200)
	if !ok {
		return
	}
	statuses, ok := boundedValues(w, r, "status", 20, 64)
	if !ok {
		return
	}
	types, ok := boundedValues(w, r, "type", 20, 64)
	if !ok {
		return
	}
	priorities, ok := boundedValues(w, r, "priority", 20, 64)
	if !ok {
		return
	}
	assignee, ok := boundedQuery(w, r, "assignee", 128)
	if !ok {
		return
	}
	sortValue, ok := boundedQuery(w, r, "sort", 32)
	if !ok {
		return
	}
	direction, ok := boundedQuery(w, r, "direction", 8)
	if !ok {
		return
	}
	cursor, ok := boundedQuery(w, r, "cursor", 512)
	if !ok {
		return
	}
	query := source.IssueQuery{Query: queryText, Statuses: statuses, Types: types, Priorities: priorities, Assignee: assignee, Sort: sortValue, Direction: direction, Cursor: cursor, Limit: limit}
	value, err := options.Sources.ListIssues(r.Context(), project.PMProjectKey, query)
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, value)
}

func serveIssue(w http.ResponseWriter, r *http.Request, options Options) {
	if options.AllowedHost != "" && !guardLocal(w, r, options) {
		return
	}
	project, ok := configuredProject(options.Inventory, r.PathValue("project_id"))
	if !ok {
		writeError(w, 404, "project_not_found", "project_id is not configured")
		return
	}
	issueKey := r.PathValue("issue_key")
	if len(issueKey) > 64 || !strings.HasPrefix(issueKey, project.PMProjectKey+"-") {
		writeError(w, 400, "invalid_request", "issue_key is invalid for the project")
		return
	}
	value, err := options.Sources.GetIssue(r.Context(), project.PMProjectKey, issueKey)
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, value)
}

func serveJobRead(w http.ResponseWriter, r *http.Request, options Options, kind string) {
	if options.AllowedHost != "" && !guardLocal(w, r, options) {
		return
	}
	service, jobID := r.PathValue("service"), r.PathValue("job_id")
	var value map[string]any
	var err error
	switch kind {
	case "status":
		value, err = options.Sources.JobStatus(r.Context(), service, jobID)
	case "result":
		value, err = options.Sources.JobResult(r.Context(), service, jobID)
	case "log":
		after, ok := int64Query(w, r, "after", 0)
		if !ok {
			return
		}
		limit, ok := intQuery(w, r, "limit_bytes", 65536)
		if !ok {
			return
		}
		if limit < 1 || limit > 262144 {
			writeError(w, 400, "invalid_request", "limit_bytes must be between 1 and 262144")
			return
		}
		value, err = options.Sources.JobLog(r.Context(), service, jobID, after, limit)
	}
	if err != nil {
		writeSourceError(w, err)
		return
	}
	writeJSON(w, 200, value)
}

func guardLocal(w http.ResponseWriter, r *http.Request, options Options) bool {
	if err := validateLocalRequest(r, options.AllowedHost); err != nil {
		writeSecurityError(w, err)
		return false
	}
	return true
}
func guardMutation(w http.ResponseWriter, r *http.Request, options Options) bool {
	if !guardLocal(w, r, options) {
		return false
	}
	if r.Header.Get("Content-Type") != "application/json" {
		writeError(w, 415, "unsupported_media_type", "Content-Type must be application/json")
		return false
	}
	if options.ControlToken == "" || r.Header.Get("X-PolyForge-Control-Token") != options.ControlToken {
		writeError(w, 401, "control_token_required", "a valid control token is required")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxControlBody)
	return true
}

func validateLocalRequest(r *http.Request, allowedHost string) error {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return fmt.Errorf("remote_address_invalid")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("loopback_required")
	}
	if allowedHost == "" || r.Host != allowedHost {
		return fmt.Errorf("host_rejected")
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Scheme != "http" || parsed.Host != allowedHost || parsed.Path != "" {
			return fmt.Errorf("origin_rejected")
		}
	}
	return nil
}

func decodeControlJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxControlBody+1))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		writeError(w, 400, "invalid_json", "request body must match the documented JSON schema")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeError(w, 400, "invalid_json", "request body must contain one JSON value")
		return false
	}
	return true
}
func matchIdempotency(w http.ResponseWriter, r *http.Request, requestID string) bool {
	if requestID == "" || r.Header.Get("Idempotency-Key") != requestID {
		writeError(w, 400, "invalid_request", "Idempotency-Key must equal body request_id")
		return false
	}
	return true
}
func writePipelineResult[T any](w http.ResponseWriter, value T, err error, status int) {
	if err != nil {
		writePipelineError(w, err)
		return
	}
	writeJSON(w, status, value)
}
func writePipelineError(w http.ResponseWriter, err error) {
	var apiErr *pipeline.Error
	if errors.As(err, &apiErr) {
		writeError(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message)
		return
	}
	writeError(w, 500, "pipeline_store_error", "pipeline state could not be persisted")
}
func writeSourceError(w http.ResponseWriter, err error) {
	code := source.ErrorCode(err)
	status := 502
	if code == "invalid_argument" {
		status = 400
	}
	if code == "job_not_found" || code == "issue_not_found" {
		status = 404
	}
	if code == "tool_unavailable" {
		code, status = "unsupported", 501
	}
	writeError(w, status, code, "owner service could not satisfy the request")
}
func writeSecurityError(w http.ResponseWriter, err error) {
	writeError(w, 403, err.Error(), "request rejected by the local control boundary")
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(value)
}
func configuredProject(config inventory.Config, id string) (inventory.Project, bool) {
	for _, item := range config.Projects {
		if item.ProjectID == id {
			return item, true
		}
	}
	return inventory.Project{}, false
}
func boundedQuery(w http.ResponseWriter, r *http.Request, key string, limit int) (string, bool) {
	value := r.URL.Query().Get(key)
	if len(value) > limit {
		writeError(w, 400, "invalid_request", key+" is too long")
		return "", false
	}
	return value, true
}
func boundedValues(w http.ResponseWriter, r *http.Request, key string, limit, valueLimit int) ([]string, bool) {
	values := r.URL.Query()[key]
	if len(values) > limit {
		writeError(w, 400, "invalid_request", key+" has too many values")
		return nil, false
	}
	for _, value := range values {
		if len(value) > valueLimit {
			writeError(w, 400, "invalid_request", key+" contains an oversized value")
			return nil, false
		}
	}
	return values, true
}
func intQuery(w http.ResponseWriter, r *http.Request, key string, fallback int) (int, bool) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		writeError(w, 400, "invalid_request", key+" must be an integer")
		return 0, false
	}
	return value, true
}
func int64Query(w http.ResponseWriter, r *http.Request, key string, fallback int64) (int64, bool) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		writeError(w, 400, "invalid_request", key+" must be a non-negative integer")
		return 0, false
	}
	return value, true
}
func boolPtr(value bool) *bool { return &value }
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}
