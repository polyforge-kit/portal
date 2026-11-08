package source

import (
	"context"
	"time"
)

type Status struct {
	SourceID              string     `json:"source_id"`
	Status                string     `json:"status"`
	ObservedAt            time.Time  `json:"observed_at"`
	LatestSourceUpdatedAt *time.Time `json:"latest_source_updated_at"`
	Stale                 bool       `json:"stale"`
	Truncated             bool       `json:"truncated"`
	ErrorCode             *string    `json:"error_code"`
}

type PMProject struct {
	ID             string    `json:"id"`
	Key            string    `json:"key"`
	Name           string    `json:"name"`
	OwnerAccountID string    `json:"owner_account_id"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Issue struct {
	ID                string    `json:"id"`
	ProjectKey        string    `json:"project_key"`
	Key               string    `json:"key"`
	Type              string    `json:"type"`
	Title             string    `json:"title"`
	Status            string    `json:"status"`
	Priority          string    `json:"priority"`
	AssigneeAccountID *string   `json:"assignee_account_id"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type PMResult struct {
	Projects        []PMProject
	IssuesByProject map[string][]Issue
	CompleteByKey   map[string]bool
	Status          Status
}

type EvidenceRef struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

type Job struct {
	JobID           string         `json:"job_id"`
	TargetID        string         `json:"target_id"`
	PluginID        string         `json:"plugin_id,omitempty"`
	ReleaseVersion  string         `json:"release_version,omitempty"`
	State           string         `json:"state"`
	Stage           string         `json:"stage"`
	ResolvedCommit  string         `json:"resolved_commit,omitempty"`
	ArtifactSHA256  string         `json:"artifact_sha256,omitempty"`
	SourceSHA256    string         `json:"source_artifact_sha256,omitempty"`
	PublishedSHA256 string         `json:"published_artifact_sha256,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	EvidenceRefs    []EvidenceRef  `json:"evidence_refs"`
	Raw             map[string]any `json:"-"`
}

type JobResult struct {
	Items   []Job
	HasMore bool
	Status  Status
}

type Agent struct {
	AgentID     string `json:"agent_id"`
	LastMsgTs   *int64 `json:"last_msg_ts"`
	LastMsgType string `json:"last_msg_type"`
	HasForward  bool   `json:"has_forward"`
	Waking      bool   `json:"waking"`
}

type Message struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Channel string `json:"channel"`
	Body    string `json:"body"`
	Type    string `json:"type"`
	Ts      int64  `json:"ts"`
}

type TeamResult struct {
	Agents           []Agent
	Blockers         []Message
	AgentsComplete   bool
	BlockersComplete bool
	Status           Status
}

type Reader interface {
	ReadPM(ctx context.Context, projectKeys []string) PMResult
	ReadJobs(ctx context.Context, sourceID string) JobResult
	ReadTeam(ctx context.Context) TeamResult
}
