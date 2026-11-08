package overview

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/xt-line/polyforge-kit/gateway/internal/gitevidence"
	"github.com/xt-line/polyforge-kit/gateway/internal/inventory"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
)

type fakeSources struct {
	pm   source.PMResult
	jobs map[string]source.JobResult
	team source.TeamResult
}

func (f fakeSources) ReadPM(context.Context, []string) source.PMResult       { return f.pm }
func (f fakeSources) ReadJobs(_ context.Context, id string) source.JobResult { return f.jobs[id] }
func (f fakeSources) ReadTeam(context.Context) source.TeamResult             { return f.team }

type fakeGit struct {
	observations map[string]gitevidence.Observation
	commits      map[string]map[string]bool
}

func (f fakeGit) Observe(_ context.Context, path string) gitevidence.Observation {
	return f.observations[path]
}
func (f fakeGit) ContainsCommit(_ context.Context, path, commit string) bool {
	return f.commits[path][commit]
}

func TestFullOverviewLinksExactEvidenceAndIsDeterministic(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	updated := now.Add(-time.Minute)
	available := func(id string) source.Status {
		return source.Status{SourceID: id, Status: "available", ObservedAt: now, LatestSourceUpdatedAt: &updated}
	}
	config := inventory.Config{Projects: []inventory.Project{{ProjectID: "example", PMProjectKey: "EX", RepoPath: "/repo/example", OwnerRef: "owner"}}}
	readers := fakeSources{
		pm: source.PMResult{Projects: []source.PMProject{{ID: "p", Key: "EX", Name: "Example", OwnerAccountID: "owner", UpdatedAt: updated}}, IssuesByProject: map[string][]source.Issue{"EX": {{ID: "i", ProjectKey: "EX", Key: "EX-1", Type: "task", Title: "Ship", Status: "in_progress", AssigneeAccountID: stringPtr("maker"), UpdatedAt: updated}}}, CompleteByKey: map[string]bool{"EX": true}, Status: available("pm")},
		jobs: map[string]source.JobResult{
			"build":   {Items: []source.Job{{JobID: "b1", TargetID: "app", State: "succeeded", Stage: "finished", ResolvedCommit: "abc1234", ArtifactSHA256: "digest-1", CreatedAt: updated, UpdatedAt: updated, EvidenceRefs: []source.EvidenceRef{}}}, Status: available("build")},
			"publish": {Items: []source.Job{{JobID: "p1", TargetID: "app", State: "succeeded", Stage: "finished", SourceSHA256: "digest-1", PublishedSHA256: "digest-2", CreatedAt: updated, UpdatedAt: updated, EvidenceRefs: []source.EvidenceRef{}}}, Status: available("publish")},
			"test":    {Items: []source.Job{{JobID: "t1", TargetID: "app", State: "succeeded", Stage: "finished", ArtifactSHA256: "digest-2", CreatedAt: updated, UpdatedAt: updated, EvidenceRefs: []source.EvidenceRef{}}}, Status: available("test")},
		},
		team: source.TeamResult{Agents: []source.Agent{{AgentID: "agent-a"}}, Blockers: []source.Message{{ID: "m1", From: "agent-a", Channel: "ops", Type: "问题", Body: "needs decision", Ts: 1000}}, Status: available("team")},
	}
	git := fakeGit{observations: map[string]gitevidence.Observation{"/repo/example": {Head: "abc1234", Branch: stringPtr("main"), RecentCommit: gitevidence.RecentCommit{Hash: "abc1234", CommittedAt: updated, Subject: "ship"}, ObservedAt: now, Quality: "verified"}}, commits: map[string]map[string]bool{"/repo/example": {"abc1234": true}}}
	service := &Service{Inventory: config, Sources: readers, Git: git, Now: func() time.Time { return now }}
	first, err := service.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Report.OverallStatus != "complete" || first.Team.Blockers.Quality != "self_report" {
		t.Fatalf("unexpected overview status/team: %+v", first)
	}
	project := first.Projects[0]
	if project.Work.Total.Value == nil || *project.Work.Total.Value != 1 || len(project.Delivery.Build.Items) != 1 || len(project.Delivery.Publish.Items) != 1 || len(project.Delivery.Test.Items) != 1 {
		t.Fatalf("exact links/counts missing: %+v", project)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Fatalf("fixed-clock output is not deterministic\n%s\n%s", a, b)
	}
}

func TestPartialTeamAndAmbiguousCommitStayExplicit(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	unavailableCode := "source_unavailable"
	available := func(id string) source.Status {
		return source.Status{SourceID: id, Status: "available", ObservedAt: now}
	}
	projects := []inventory.Project{{ProjectID: "one", PMProjectKey: "ONE", RepoPath: "/one", OwnerRef: "o"}, {ProjectID: "two", PMProjectKey: "TWO", RepoPath: "/two", OwnerRef: "o"}}
	pmProjects := []source.PMProject{{ID: "1", Key: "ONE", Name: "One", OwnerAccountID: "o", UpdatedAt: now}, {ID: "2", Key: "TWO", Name: "Two", OwnerAccountID: "o", UpdatedAt: now}}
	readers := fakeSources{pm: source.PMResult{Projects: pmProjects, IssuesByProject: map[string][]source.Issue{"ONE": {}, "TWO": {}}, CompleteByKey: map[string]bool{"ONE": true, "TWO": true}, Status: available("pm")}, jobs: map[string]source.JobResult{
		"build":   {Items: []source.Job{{JobID: "b", TargetID: "x", State: "succeeded", Stage: "finished", ResolvedCommit: "abc1234", CreatedAt: now, UpdatedAt: now, EvidenceRefs: []source.EvidenceRef{}}}, Status: available("build")},
		"publish": {Items: []source.Job{}, Status: available("publish")}, "test": {Items: []source.Job{}, Status: available("test")}}, team: source.TeamResult{Status: source.Status{SourceID: "team", Status: "unavailable", ObservedAt: now, ErrorCode: &unavailableCode}}}
	git := fakeGit{observations: map[string]gitevidence.Observation{"/one": verifiedGit(now), "/two": verifiedGit(now)}, commits: map[string]map[string]bool{"/one": {"abc1234": true}, "/two": {"abc1234": true}}}
	result, err := (&Service{Inventory: inventory.Config{Projects: projects}, Sources: readers, Git: git, Now: func() time.Time { return now }}).Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.OverallStatus != "partial" || result.Team.Agents.Quality != "unknown" {
		t.Fatalf("partial team not preserved: %+v", result.Report)
	}
	if len(result.Conflicts) == 0 || result.Conflicts[0].Field != "delivery.build.b.project_link" {
		t.Fatalf("ambiguity not explicit: %+v", result.Conflicts)
	}
	for _, project := range result.Projects {
		if len(project.Delivery.Build.Items) != 0 {
			t.Fatalf("ambiguous build linked to %s", project.ProjectID)
		}
	}
}

func TestDuplicateDigestParentsInSameProjectStayLinked(t *testing.T) {
	parents := []source.Job{{JobID: "b1", ArtifactSHA256: "same"}, {JobID: "b2", ArtifactSHA256: "same"}}
	parentLinks := map[string]link{"b1": {State: "linked", ProjectID: "one"}, "b2": {State: "linked", ProjectID: "one"}}
	items := []source.Job{{JobID: "publish", SourceSHA256: "same"}}
	links := linkByDigest(items, parents, parentLinks, func(job source.Job) []string { return []string{job.SourceSHA256} }, func(job source.Job) []string { return []string{job.ArtifactSHA256} })
	if links["publish"].State != "linked" || links["publish"].ProjectID != "one" {
		t.Fatalf("same-project duplicate parents became ambiguous: %+v", links["publish"])
	}
	parentLinks["b2"] = link{State: "linked", ProjectID: "two"}
	links = linkByDigest(items, parents, parentLinks, func(job source.Job) []string { return []string{job.SourceSHA256} }, func(job source.Job) []string { return []string{job.ArtifactSHA256} })
	if links["publish"].State != "ambiguous" {
		t.Fatalf("cross-project duplicate parents should remain ambiguous: %+v", links["publish"])
	}
}

func TestMissingPMProjectKeepsWorkUnknownAndPartialTeamKeepsAgents(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	contractInvalid := "contract_invalid"
	available := func(id string) source.Status {
		return source.Status{SourceID: id, Status: "available", ObservedAt: now}
	}
	config := inventory.Config{Projects: []inventory.Project{{ProjectID: "missing", PMProjectKey: "MISS", RepoPath: "/missing", OwnerRef: "owner"}}}
	readers := fakeSources{
		pm: source.PMResult{Projects: []source.PMProject{}, IssuesByProject: map[string][]source.Issue{"MISS": {}}, CompleteByKey: map[string]bool{"MISS": true}, Status: available("pm")},
		jobs: map[string]source.JobResult{
			"build": {Items: []source.Job{}, Status: available("build")}, "publish": {Items: []source.Job{}, Status: available("publish")}, "test": {Items: []source.Job{}, Status: available("test")},
		},
		team: source.TeamResult{Agents: []source.Agent{{AgentID: "agent-a"}}, AgentsComplete: true, BlockersComplete: false, Status: source.Status{SourceID: "team", Status: "partial", ObservedAt: now, ErrorCode: &contractInvalid}},
	}
	git := fakeGit{observations: map[string]gitevidence.Observation{"/missing": verifiedGit(now)}, commits: map[string]map[string]bool{"/missing": {}}}
	result, err := (&Service{Inventory: config, Sources: readers, Git: git, Now: func() time.Time { return now }}).Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	project := result.Projects[0]
	if project.Work.Total.Value != nil || project.Work.Total.Quality != "unknown" || project.Work.Total.Reason != "pm_project_missing" {
		t.Fatalf("missing PM project became verified zero: %+v", project.Work.Total)
	}
	if result.Team.Agents.Quality != "self_report" || len(result.Team.Agents.Items) != 1 || result.Team.Blockers.Quality != "unknown" {
		t.Fatalf("partial team partitions were projected incorrectly: %+v", result.Team)
	}
	if result.Report.OverallStatus != "partial" {
		t.Fatalf("partial team did not make report partial: %+v", result.Report)
	}
}

func TestEmptyPortfolioAndProjectNotFound(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	available := func(id string) source.Status {
		return source.Status{SourceID: id, Status: "available", ObservedAt: now}
	}
	readers := fakeSources{pm: source.PMResult{Projects: []source.PMProject{}, IssuesByProject: map[string][]source.Issue{}, CompleteByKey: map[string]bool{}, Status: available("pm")}, jobs: map[string]source.JobResult{
		"build": {Items: []source.Job{}, Status: available("build")}, "publish": {Items: []source.Job{}, Status: available("publish")}, "test": {Items: []source.Job{}, Status: available("test")}}, team: source.TeamResult{Agents: []source.Agent{}, Blockers: []source.Message{}, Status: available("team")}}
	service := &Service{Inventory: inventory.Config{}, Sources: readers, Git: fakeGit{observations: map[string]gitevidence.Observation{}, commits: map[string]map[string]bool{}}, Now: func() time.Time { return now }}
	result, err := service.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.SummaryFacts.ProjectCount == nil || *result.SummaryFacts.ProjectCount != 0 || result.Report.OverallStatus != "unavailable" || len(result.Projects) != 0 {
		t.Fatalf("unexpected empty portfolio: %+v", result)
	}
	id := "missing"
	_, err = service.Run(context.Background(), &id)
	var apiErr *Error
	if err == nil || !errorAs(err, &apiErr) || apiErr.Code != "project_not_found" {
		t.Fatalf("unexpected not-found error: %v", err)
	}
}

func verifiedGit(now time.Time) gitevidence.Observation {
	branch := "main"
	return gitevidence.Observation{Head: "head", Branch: &branch, RecentCommit: gitevidence.RecentCommit{Hash: "head", CommittedAt: now, Subject: "x"}, ObservedAt: now, Quality: "verified"}
}
func stringPtr(value string) *string { return &value }

func errorAs(err error, target **Error) bool {
	value, ok := err.(*Error)
	if ok {
		*target = value
	}
	return ok
}
