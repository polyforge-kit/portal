package overview

import (
	"time"

	"github.com/xt-line/polyforge-kit/gateway/internal/gitevidence"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
)

const SchemaVersion = "polyforge.overview.v1"

type Overview struct {
	SchemaVersion string          `json:"schema_version"`
	Report        Report          `json:"report"`
	SummaryFacts  SummaryFacts    `json:"summary_facts"`
	Projects      []Project       `json:"projects"`
	Team          Team            `json:"team"`
	Sources       []source.Status `json:"sources"`
	Evidence      []Evidence      `json:"evidence"`
	Unknowns      []Unknown       `json:"unknowns"`
	Conflicts     []Conflict      `json:"conflicts"`
	FollowUp      FollowUp        `json:"follow_up"`
}

type Report struct {
	Scope         string    `json:"scope"`
	ProjectID     *string   `json:"project_id"`
	ObservedAt    time.Time `json:"observed_at"`
	Termination   string    `json:"termination"`
	OverallStatus string    `json:"overall_status"`
}

type SummaryFacts struct {
	ProjectCount         *int   `json:"project_count"`
	ProjectCountQuality  string `json:"project_count_quality"`
	WorkItemCount        *int   `json:"work_item_count"`
	WorkItemCountQuality string `json:"work_item_count_quality"`
}

type Project struct {
	ProjectID   string                  `json:"project_id"`
	Identity    Identity                `json:"identity"`
	Owner       Owner                   `json:"owner"`
	Work        Work                    `json:"work"`
	Assignees   []Assignee              `json:"assignees"`
	Delivery    Delivery                `json:"delivery"`
	Git         gitevidence.Observation `json:"git"`
	UpdatedAt   *time.Time              `json:"updated_at"`
	EvidenceIDs []string                `json:"evidence_ids"`
}

type Identity struct {
	PMProjectKey string  `json:"pm_project_key"`
	Name         *string `json:"name"`
	Quality      string  `json:"quality"`
}

type Owner struct {
	InventoryRef string  `json:"inventory_ref"`
	AccountID    *string `json:"account_id"`
	Quality      string  `json:"quality"`
}

type Count struct {
	Value   *int   `json:"value"`
	Quality string `json:"quality"`
	Reason  string `json:"reason,omitempty"`
}

type Work struct {
	Total    Count          `json:"total"`
	ByStatus map[string]int `json:"by_status"`
	Items    []WorkItem     `json:"items"`
}

type WorkItem struct {
	Key               string    `json:"key"`
	Type              string    `json:"type"`
	Title             string    `json:"title"`
	Status            string    `json:"status"`
	AssigneeAccountID *string   `json:"assignee_account_id"`
	UpdatedAt         time.Time `json:"updated_at"`
	Quality           string    `json:"quality"`
}

type Assignee struct {
	AccountID          string `json:"account_id"`
	AssignedIssueCount int    `json:"assigned_issue_count"`
	Quality            string `json:"quality"`
}

type Delivery struct {
	Build   DeliveryList `json:"build"`
	Publish DeliveryList `json:"publish"`
	Test    DeliveryList `json:"test"`
}

type DeliveryList struct {
	Items         []DeliveryItem `json:"items"`
	ReturnedCount int            `json:"returned_count"`
	HasMore       bool           `json:"has_more"`
}

type DeliveryItem struct {
	JobID          string               `json:"job_id"`
	TargetID       string               `json:"target_id"`
	State          string               `json:"state"`
	Stage          string               `json:"stage"`
	UpdatedAt      time.Time            `json:"updated_at"`
	ProjectLink    string               `json:"project_link"`
	Commit         string               `json:"commit,omitempty"`
	ArtifactSHA256 string               `json:"artifact_sha256,omitempty"`
	EvidenceRefs   []source.EvidenceRef `json:"evidence_refs"`
	EvidenceIDs    []string             `json:"evidence_ids"`
}

type Team struct {
	Agents   AgentSection   `json:"agents"`
	Blockers BlockerSection `json:"blockers"`
}

type AgentSection struct {
	Items   []source.Agent `json:"items"`
	Quality string         `json:"quality"`
	Reason  string         `json:"reason,omitempty"`
}

type BlockerSection struct {
	Items   []source.Message `json:"items"`
	Quality string           `json:"quality"`
	Reason  string           `json:"reason,omitempty"`
}

type Evidence struct {
	EvidenceID      string     `json:"evidence_id"`
	SourceID        string     `json:"source_id"`
	Category        string     `json:"category"`
	EntityID        string     `json:"entity_id"`
	RefKind         string     `json:"ref_kind,omitempty"`
	Ref             string     `json:"ref,omitempty"`
	ObservedAt      time.Time  `json:"observed_at"`
	SourceUpdatedAt *time.Time `json:"source_updated_at"`
	Quality         string     `json:"quality"`
}

type Unknown struct {
	Field    string `json:"field"`
	SourceID string `json:"source_id"`
	Reason   string `json:"reason"`
}

type Conflict struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

type FollowUp struct {
	Supported  bool     `json:"supported"`
	ProjectIDs []string `json:"project_ids"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }
