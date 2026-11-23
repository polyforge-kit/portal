package source

import (
	"context"
	"errors"
	"fmt"

	"github.com/xt-line/polyforge-kit/gateway/internal/pipeline"
)

type ownerStartWire struct {
	JobID string `json:"job_id"`
	State string `json:"state"`
}

type ownerErrorWire struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ownerStatusWire struct {
	JobID string          `json:"job_id"`
	State string          `json:"state"`
	Stage string          `json:"stage"`
	Error *ownerErrorWire `json:"error"`
}

type ownerArtifactWire struct {
	ProducerService string `json:"producer_service"`
	ProducerJobID   string `json:"producer_job_id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	SizeBytes       int64  `json:"size_bytes"`
	SHA256          string `json:"sha256"`
	ContentType     string `json:"content_type"`
	Version         string `json:"version"`
}

func (r *LiveReader) Start(ctx context.Context, service string, request pipeline.OwnerStartRequest) (pipeline.OwnerStartResult, error) {
	arguments := map[string]any{"target_id": request.TargetID, "request_id": request.RequestID}
	switch service {
	case "build":
		arguments["ref"] = request.SourceRef
	case "test":
		if request.Artifact == nil {
			return pipeline.OwnerStartResult{}, errors.New("invalid_argument: build artifact is required")
		}
		arguments["artifact_path"] = request.Artifact.Path
		arguments["artifact_sha256"] = request.Artifact.SHA256
	case "publish":
		if request.Artifact == nil {
			return pipeline.OwnerStartResult{}, errors.New("invalid_argument: build artifact is required")
		}
		arguments["artifact_path"] = request.Artifact.Path
		arguments["artifact_sha256"] = request.Artifact.SHA256
		arguments["version"] = request.Version
	default:
		return pipeline.OwnerStartResult{}, errors.New("invalid_argument: service is invalid")
	}
	var output ownerStartWire
	if err := r.Caller.Call(ctx, r.Endpoints[service], service+".start", arguments, &output); err != nil {
		return pipeline.OwnerStartResult{}, pipelineError(err)
	}
	if output.JobID == "" || output.State == "" {
		return pipeline.OwnerStartResult{}, pipelineError(errors.New("contract_invalid: owner start response is incomplete"))
	}
	return pipeline.OwnerStartResult{JobID: output.JobID, State: output.State}, nil
}

func (r *LiveReader) Status(ctx context.Context, service, jobID string) (pipeline.OwnerStatus, error) {
	if service != "build" && service != "test" && service != "publish" {
		return pipeline.OwnerStatus{}, errors.New("invalid_argument: service is invalid")
	}
	var output ownerStatusWire
	if err := r.Caller.Call(ctx, r.Endpoints[service], service+".status", map[string]any{"job_id": jobID}, &output); err != nil {
		return pipeline.OwnerStatus{}, pipelineError(err)
	}
	var runErr *pipeline.RunError
	if output.Error != nil {
		runErr = &pipeline.RunError{Code: output.Error.Code, Message: output.Error.Message, SourceCode: output.Error.Code}
	}
	return pipeline.OwnerStatus{JobID: output.JobID, State: output.State, Stage: output.Stage, Error: runErr}, nil
}

func (r *LiveReader) Artifact(ctx context.Context, service, jobID string) (pipeline.Artifact, error) {
	if service != "build" && service != "publish" {
		return pipeline.Artifact{}, errors.New("invalid_argument: artifact service is invalid")
	}
	var output ownerArtifactWire
	if err := r.Caller.Call(ctx, r.Endpoints[service], service+".artifact", map[string]any{"job_id": jobID}, &output); err != nil {
		return pipeline.Artifact{}, pipelineError(err)
	}
	return pipeline.Artifact{ProducerService: output.ProducerService, ProducerJobID: output.ProducerJobID, Name: output.Name, Path: output.Path, SizeBytes: output.SizeBytes, SHA256: output.SHA256, ContentType: output.ContentType, Version: output.Version}, nil
}

func (r *LiveReader) Report(ctx context.Context, jobID string) (map[string]any, error) {
	result := map[string]any{}
	if err := r.Caller.Call(ctx, r.Endpoints["test"], "test.report", map[string]any{"job_id": jobID}, &result); err != nil {
		return nil, pipelineError(err)
	}
	return result, nil
}

func (r *LiveReader) Log(ctx context.Context, service, jobID string, after int64, limit int) (pipeline.LogSnapshot, error) {
	if service != "build" && service != "test" && service != "publish" {
		return pipeline.LogSnapshot{}, errors.New("invalid_argument: log service is invalid")
	}
	var result pipeline.LogSnapshot
	if err := r.Caller.Call(ctx, r.Endpoints[service], service+".log", map[string]any{"job_id": jobID, "after": after, "limit_bytes": limit}, &result); err != nil {
		return pipeline.LogSnapshot{}, pipelineError(err)
	}
	return result, nil
}

func pipelineError(err error) error {
	var toolErr *ToolError
	if errors.As(err, &toolErr) {
		return &pipeline.RunError{Code: toolErr.Code, Message: toolErr.Message, SourceCode: toolErr.Code, ActiveJobID: toolErr.ActiveJobID}
	}
	code := ErrorCode(err)
	if code == "" {
		code = "source_unavailable"
	}
	return &pipeline.RunError{Code: code, Message: fmt.Sprintf("owner request failed: %v", err), SourceCode: code}
}
