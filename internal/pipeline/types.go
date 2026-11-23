package pipeline

import (
	"context"
	"time"
)

const PipelineID = "delivery"

type NodeDefinition struct {
	Enabled   bool   `json:"enabled"`
	TargetID  string `json:"target_id"`
	InputFrom string `json:"input_from"`
}

type Definition struct {
	ProjectID  string                    `json:"project_id"`
	PipelineID string                    `json:"pipeline_id"`
	Revision   int64                     `json:"revision"`
	UpdatedAt  time.Time                 `json:"updated_at"`
	Nodes      map[string]NodeDefinition `json:"nodes"`
}

type PutRequest struct {
	RequestID        string                    `json:"request_id"`
	PipelineRevision int64                     `json:"pipeline_revision"`
	Nodes            map[string]NodeDefinition `json:"nodes"`
}

type RunInput struct {
	ProjectID        string `json:"project_id"`
	PipelineRevision int64  `json:"pipeline_revision"`
	SourceRef        string `json:"source_ref"`
	PublishVersion   string `json:"publish_version,omitempty"`
	RequestID        string `json:"request_id"`
}

type Artifact struct {
	Kind            string `json:"kind"`
	ProducerService string `json:"producer_service"`
	ProducerJobID   string `json:"producer_job_id"`
	Name            string `json:"name"`
	Path            string `json:"path"`
	SizeBytes       int64  `json:"size_bytes"`
	SHA256          string `json:"sha256"`
	ContentType     string `json:"content_type"`
	Version         string `json:"version,omitempty"`
}

type RunError struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	SourceCode  string `json:"source_code,omitempty"`
	ActiveJobID string `json:"active_job_id,omitempty"`
}

func (e *RunError) Error() string {
	if e == nil {
		return "pipeline owner error"
	}
	return e.Code + ": " + e.Message
}

type NodeRun struct {
	NodeID       string         `json:"node_id"`
	TargetID     string         `json:"target_id"`
	InputFrom    string         `json:"input_from"`
	State        string         `json:"state"`
	Stage        string         `json:"stage,omitempty"`
	Service      string         `json:"service"`
	ServiceJobID string         `json:"service_job_id,omitempty"`
	Error        *RunError      `json:"error,omitempty"`
	Artifact     *Artifact      `json:"artifact,omitempty"`
	Result       map[string]any `json:"result,omitempty"`
	Log          *LogSnapshot   `json:"log,omitempty"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

type LogSnapshot struct {
	Text      string `json:"text"`
	NextAfter int64  `json:"next_after"`
	EOF       bool   `json:"eof"`
	Truncated bool   `json:"truncated"`
}

type Run struct {
	RunID      string              `json:"run_id"`
	PipelineID string              `json:"pipeline_id"`
	Input      RunInput            `json:"input"`
	State      string              `json:"state"`
	CreatedAt  time.Time           `json:"created_at"`
	UpdatedAt  time.Time           `json:"updated_at"`
	FinishedAt *time.Time          `json:"finished_at,omitempty"`
	Nodes      map[string]*NodeRun `json:"nodes"`
	Artifacts  []Artifact          `json:"artifacts"`
	Error      *RunError           `json:"error,omitempty"`
}

type Event struct {
	Sequence int64     `json:"sequence"`
	RunID    string    `json:"run_id"`
	At       time.Time `json:"at"`
	Type     string    `json:"type"`
	NodeID   string    `json:"node_id,omitempty"`
	State    string    `json:"state,omitempty"`
	Stage    string    `json:"stage,omitempty"`
	Error    *RunError `json:"error,omitempty"`
}

type Error struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	HTTPStatus int    `json:"-"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

type OwnerStartRequest struct {
	TargetID  string
	SourceRef string
	Artifact  *Artifact
	Version   string
	RequestID string
}

type OwnerStartResult struct {
	JobID string
	State string
}

type OwnerStatus struct {
	JobID string
	State string
	Stage string
	Error *RunError
}

type Owner interface {
	Start(context.Context, string, OwnerStartRequest) (OwnerStartResult, error)
	Status(context.Context, string, string) (OwnerStatus, error)
	Artifact(context.Context, string, string) (Artifact, error)
	Report(context.Context, string) (map[string]any, error)
	Log(context.Context, string, string, int64, int) (LogSnapshot, error)
}
