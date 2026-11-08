package overview

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/xt-line/polyforge-kit/gateway/internal/gitevidence"
	"github.com/xt-line/polyforge-kit/gateway/internal/inventory"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
)

type Service struct {
	Inventory inventory.Config
	Sources   source.Reader
	Git       gitevidence.Reader
	Now       func() time.Time
}

func (s *Service) Run(ctx context.Context, projectID *string) (Overview, error) {
	selected, err := s.selectProjects(projectID)
	if err != nil {
		return Overview{}, err
	}
	observed := s.now()
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	keys := make([]string, len(selected))
	for index, project := range selected {
		keys[index] = project.PMProjectKey
	}

	var pm source.PMResult
	jobs := make(map[string]source.JobResult, 3)
	var team source.TeamResult
	gitResults := make(map[string]gitevidence.Observation, len(selected))
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(5 + len(selected))
	go func() { defer wg.Done(); pm = s.Sources.ReadPM(ctx, keys) }()
	for _, sourceID := range []string{"build", "publish", "test"} {
		sourceID := sourceID
		go func() {
			defer wg.Done()
			result := s.Sources.ReadJobs(ctx, sourceID)
			mu.Lock()
			jobs[sourceID] = result
			mu.Unlock()
		}()
	}
	go func() { defer wg.Done(); team = s.Sources.ReadTeam(ctx) }()
	for _, project := range selected {
		project := project
		go func() {
			defer wg.Done()
			result := s.Git.Observe(ctx, project.RepoPath)
			mu.Lock()
			gitResults[project.ProjectID] = result
			mu.Unlock()
		}()
	}
	wg.Wait()

	result := Overview{
		SchemaVersion: SchemaVersion,
		Report:        Report{Scope: "portfolio", ProjectID: projectID, ObservedAt: observed, Termination: "completed"},
		Projects:      []Project{}, Evidence: []Evidence{}, Unknowns: []Unknown{}, Conflicts: []Conflict{},
		FollowUp: FollowUp{Supported: true, ProjectIDs: allProjectIDs(s.Inventory.Projects)},
	}
	if projectID != nil {
		result.Report.Scope = "project"
	}
	if ctx.Err() != nil && ctx.Err() != context.DeadlineExceeded {
		result.Report.Termination = "cancelled"
	}
	projectCount := len(selected)
	result.SummaryFacts = SummaryFacts{ProjectCount: &projectCount, ProjectCountQuality: "verified", WorkItemCountQuality: "unknown"}

	result.Sources = append(result.Sources, pm.Status, jobs["build"].Status, jobs["publish"].Status, jobs["test"].Status, team.Status)
	for _, project := range selected {
		gitObservation := gitResults[project.ProjectID]
		gitStatus := source.Status{SourceID: "git:" + project.ProjectID, Status: "available", ObservedAt: gitObservation.ObservedAt}
		if gitObservation.Quality != "verified" {
			gitStatus.Status = "unavailable"
			gitStatus.ErrorCode = gitObservation.ErrorCode
		} else {
			updated := gitObservation.RecentCommit.CommittedAt
			gitStatus.LatestSourceUpdatedAt = &updated
		}
		result.Sources = append(result.Sources, gitStatus)
	}

	pmByKey := make(map[string]source.PMProject, len(pm.Projects))
	for _, project := range pm.Projects {
		pmByKey[project.Key] = project
	}
	buildLinks := s.linkBuilds(ctx, s.Inventory.Projects, jobs["build"].Items)
	publishLinks := linkByDigest(jobs["publish"].Items, jobs["build"].Items, buildLinks, func(j source.Job) []string { return []string{j.SourceSHA256} }, func(j source.Job) []string { return []string{j.ArtifactSHA256} })
	testLinks := linkTests(jobs["test"].Items, jobs["build"].Items, buildLinks, jobs["publish"].Items, publishLinks)
	recordLinkIssues(&result, "build", buildLinks)
	recordLinkIssues(&result, "publish", publishLinks)
	recordLinkIssues(&result, "test", testLinks)
	for _, sourceID := range []string{"build", "publish", "test"} {
		addJobEvidence(&result, sourceID, jobs[sourceID])
	}

	allCountsKnown := true
	totalWork := 0
	for _, configured := range selected {
		project := projectFromInventory(configured, gitResults[configured.ProjectID])
		pmProject, found := pmByKey[configured.PMProjectKey]
		if found {
			name, ownerID := pmProject.Name, pmProject.OwnerAccountID
			project.Identity.Name = &name
			project.Identity.Quality = "verified"
			project.Owner.AccountID = &ownerID
			project.Owner.Quality = "verified"
			updated := pmProject.UpdatedAt
			project.UpdatedAt = &updated
			pmEvidenceID := "pm:project:" + pmProject.Key
			project.EvidenceIDs = append(project.EvidenceIDs, pmEvidenceID)
			result.Evidence = append(result.Evidence, Evidence{EvidenceID: pmEvidenceID, SourceID: "pm", Category: "tool:pm.project_list", EntityID: pmProject.Key, ObservedAt: pm.Status.ObservedAt, SourceUpdatedAt: timePtr(pmProject.UpdatedAt), Quality: "verified"})
			if ownerID != "" && ownerID != configured.OwnerRef {
				result.Conflicts = append(result.Conflicts, Conflict{Field: "projects." + configured.ProjectID + ".owner", Reason: "inventory owner_ref and PM owner_account_id differ"})
			}
		} else {
			result.Unknowns = append(result.Unknowns, Unknown{Field: "projects." + configured.ProjectID + ".identity", SourceID: "pm", Reason: "project_missing_or_pm_unavailable"})
		}

		issues := pm.IssuesByProject[configured.PMProjectKey]
		if found && pm.CompleteByKey[configured.PMProjectKey] {
			count := len(issues)
			project.Work.Total = Count{Value: &count, Quality: "verified"}
			totalWork += count
		} else {
			allCountsKnown = false
			reason := "pm_partial_or_truncated"
			if !found {
				reason = "pm_project_missing"
			}
			project.Work.Total = Count{Quality: "unknown", Reason: reason}
			result.Unknowns = append(result.Unknowns, Unknown{Field: "projects." + configured.ProjectID + ".work.total", SourceID: "pm", Reason: reason})
		}
		assigneeCounts := map[string]int{}
		for _, issue := range issues {
			project.Work.Items = append(project.Work.Items, WorkItem{Key: issue.Key, Type: issue.Type, Title: issue.Title, Status: issue.Status,
				AssigneeAccountID: issue.AssigneeAccountID, UpdatedAt: issue.UpdatedAt, Quality: "verified"})
			project.Work.ByStatus[issue.Status]++
			if issue.AssigneeAccountID != nil {
				assigneeCounts[*issue.AssigneeAccountID]++
			}
			if project.UpdatedAt == nil || issue.UpdatedAt.After(*project.UpdatedAt) {
				value := issue.UpdatedAt
				project.UpdatedAt = &value
			}
			evidenceID := "pm:issue:" + issue.Key
			project.EvidenceIDs = append(project.EvidenceIDs, evidenceID)
			result.Evidence = append(result.Evidence, Evidence{EvidenceID: evidenceID, SourceID: "pm", Category: "tool:pm.issue_list", EntityID: issue.Key, ObservedAt: pm.Status.ObservedAt, SourceUpdatedAt: timePtr(issue.UpdatedAt), Quality: "verified"})
		}
		for accountID, count := range assigneeCounts {
			project.Assignees = append(project.Assignees, Assignee{AccountID: accountID, AssignedIssueCount: count, Quality: "verified"})
		}
		sort.Slice(project.Assignees, func(i, j int) bool { return project.Assignees[i].AccountID < project.Assignees[j].AccountID })

		project.Delivery.Build = deliveryFor(configured.ProjectID, "build", jobs["build"], buildLinks)
		project.Delivery.Publish = deliveryFor(configured.ProjectID, "publish", jobs["publish"], publishLinks)
		project.Delivery.Test = deliveryFor(configured.ProjectID, "test", jobs["test"], testLinks)
		gitEvidenceID := "git:" + configured.ProjectID + ":HEAD"
		if project.Git.Quality == "verified" {
			project.EvidenceIDs = append(project.EvidenceIDs, gitEvidenceID)
			result.Evidence = append(result.Evidence, Evidence{EvidenceID: gitEvidenceID, SourceID: "git:" + configured.ProjectID, Category: "git:read-only", EntityID: project.Git.Head, ObservedAt: project.Git.ObservedAt, SourceUpdatedAt: timePtr(project.Git.RecentCommit.CommittedAt), Quality: "verified"})
		} else {
			result.Unknowns = append(result.Unknowns, Unknown{Field: "projects." + configured.ProjectID + ".git", SourceID: "git:" + configured.ProjectID, Reason: "source_unavailable"})
		}
		sort.Strings(project.EvidenceIDs)
		result.Projects = append(result.Projects, project)
	}
	if allCountsKnown {
		result.SummaryFacts.WorkItemCount = &totalWork
		result.SummaryFacts.WorkItemCountQuality = "verified"
	}

	agentsComplete := team.Status.Status == "available" || team.AgentsComplete
	blockersComplete := team.Status.Status == "available" || team.BlockersComplete
	if agentsComplete {
		result.Team.Agents = AgentSection{Items: nonNilAgents(team.Agents), Quality: "self_report"}
	} else {
		result.Team.Agents = AgentSection{Items: []source.Agent{}, Quality: "unknown", Reason: "team_agents_unavailable"}
	}
	if blockersComplete {
		result.Team.Blockers = BlockerSection{Items: nonNilMessages(team.Blockers), Quality: "self_report"}
		for _, blocker := range team.Blockers {
			id := blocker.ID
			if id == "" {
				id = fmt.Sprintf("%s:%d", blocker.From, blocker.Ts)
			}
			result.Evidence = append(result.Evidence, Evidence{EvidenceID: "team:blocker:" + id, SourceID: "team", Category: "tool:snapshot", EntityID: id, ObservedAt: team.Status.ObservedAt, Quality: "self_report"})
		}
	} else {
		result.Team.Blockers = BlockerSection{Items: []source.Message{}, Quality: "unknown", Reason: "team_blockers_unavailable"}
	}

	for _, status := range result.Sources {
		if status.Status != "available" || status.Truncated || status.Stale {
			reason := status.Status
			if status.ErrorCode != nil {
				reason = *status.ErrorCode
			}
			result.Unknowns = append(result.Unknowns, Unknown{Field: "source." + status.SourceID, SourceID: status.SourceID, Reason: reason})
		}
	}
	result.Report.OverallStatus = overallStatus(result.Sources, hasDynamicFacts(result))
	sort.Slice(result.Evidence, func(i, j int) bool { return result.Evidence[i].EvidenceID < result.Evidence[j].EvidenceID })
	sort.Slice(result.Unknowns, func(i, j int) bool {
		if result.Unknowns[i].Field == result.Unknowns[j].Field {
			return result.Unknowns[i].SourceID < result.Unknowns[j].SourceID
		}
		return result.Unknowns[i].Field < result.Unknowns[j].Field
	})
	sort.Slice(result.Conflicts, func(i, j int) bool { return result.Conflicts[i].Field < result.Conflicts[j].Field })
	return result, nil
}

func (s *Service) selectProjects(projectID *string) ([]inventory.Project, error) {
	projects := append([]inventory.Project(nil), s.Inventory.Projects...)
	sort.Slice(projects, func(i, j int) bool { return projects[i].ProjectID < projects[j].ProjectID })
	if projectID == nil {
		return projects, nil
	}
	if *projectID == "" {
		return nil, &Error{Code: "invalid_request", Message: "project_id must not be empty"}
	}
	for _, project := range projects {
		if project.ProjectID == *projectID {
			return []inventory.Project{project}, nil
		}
	}
	return nil, &Error{Code: "project_not_found", Message: "project_id is not configured"}
}

func (s *Service) linkBuilds(ctx context.Context, projects []inventory.Project, jobs []source.Job) map[string]link {
	links := map[string]link{}
	for _, job := range jobs {
		matches := []string{}
		for _, project := range projects {
			if s.Git.ContainsCommit(ctx, project.RepoPath, job.ResolvedCommit) {
				matches = append(matches, project.ProjectID)
			}
		}
		links[job.JobID] = classify(matches)
	}
	return links
}

type link struct {
	State     string
	ProjectID string
}

func classify(projectIDs []string) link {
	set := map[string]bool{}
	for _, id := range projectIDs {
		if id != "" {
			set[id] = true
		}
	}
	if len(set) == 1 {
		for id := range set {
			return link{State: "linked", ProjectID: id}
		}
	}
	if len(set) > 1 {
		return link{State: "ambiguous"}
	}
	return link{State: "unlinked"}
}

func linkByDigest(items, parents []source.Job, parentLinks map[string]link, itemDigests, parentDigests func(source.Job) []string) map[string]link {
	result := map[string]link{}
	for _, item := range items {
		matches := []string{}
		for _, digest := range itemDigests(item) {
			if digest == "" {
				continue
			}
			for _, parent := range parents {
				if containsString(parentDigests(parent), digest) && parentLinks[parent.JobID].State == "linked" {
					matches = append(matches, parentLinks[parent.JobID].ProjectID)
				}
			}
		}
		result[item.JobID] = classify(matches)
	}
	return result
}

func linkTests(tests, builds []source.Job, buildLinks map[string]link, publishes []source.Job, publishLinks map[string]link) map[string]link {
	result := map[string]link{}
	for _, test := range tests {
		matches := []string{}
		for _, build := range builds {
			if test.ArtifactSHA256 != "" && test.ArtifactSHA256 == build.ArtifactSHA256 && buildLinks[build.JobID].State == "linked" {
				matches = append(matches, buildLinks[build.JobID].ProjectID)
			}
		}
		for _, publish := range publishes {
			if test.ArtifactSHA256 != "" && (test.ArtifactSHA256 == publish.PublishedSHA256 || test.ArtifactSHA256 == publish.SourceSHA256) && publishLinks[publish.JobID].State == "linked" {
				matches = append(matches, publishLinks[publish.JobID].ProjectID)
			}
		}
		result[test.JobID] = classify(matches)
	}
	return result
}

func deliveryFor(projectID, sourceID string, jobs source.JobResult, links map[string]link) DeliveryList {
	list := DeliveryList{Items: []DeliveryItem{}, HasMore: jobs.HasMore}
	for _, job := range jobs.Items {
		linked := links[job.JobID]
		evidenceIDs := []string{sourceID + ":job:" + job.JobID}
		for index := range job.EvidenceRefs {
			id := fmt.Sprintf("%s:job:%s:ref:%d", sourceID, job.JobID, index)
			evidenceIDs = append(evidenceIDs, id)
		}
		if linked.State != "linked" || linked.ProjectID != projectID {
			continue
		}
		digest := job.ArtifactSHA256
		if digest == "" {
			digest = job.PublishedSHA256
		}
		list.Items = append(list.Items, DeliveryItem{JobID: job.JobID, TargetID: job.TargetID, State: job.State, Stage: job.Stage, UpdatedAt: job.UpdatedAt,
			ProjectLink: linked.State, Commit: job.ResolvedCommit, ArtifactSHA256: digest, EvidenceRefs: job.EvidenceRefs, EvidenceIDs: evidenceIDs})
	}
	list.ReturnedCount = len(list.Items)
	return list
}

func addJobEvidence(result *Overview, sourceID string, jobs source.JobResult) {
	for _, job := range jobs.Items {
		result.Evidence = append(result.Evidence, Evidence{EvidenceID: sourceID + ":job:" + job.JobID, SourceID: sourceID, Category: "tool:" + sourceID + ".list", EntityID: job.JobID, ObservedAt: jobs.Status.ObservedAt, SourceUpdatedAt: timePtr(job.UpdatedAt), Quality: "verified"})
		for index, ref := range job.EvidenceRefs {
			id := fmt.Sprintf("%s:job:%s:ref:%d", sourceID, job.JobID, index)
			result.Evidence = append(result.Evidence, Evidence{EvidenceID: id, SourceID: sourceID, Category: "owner:evidence_ref", EntityID: job.JobID, RefKind: ref.Kind, Ref: ref.Path, ObservedAt: jobs.Status.ObservedAt, SourceUpdatedAt: timePtr(job.UpdatedAt), Quality: "verified"})
		}
	}
}

func recordLinkIssues(result *Overview, sourceID string, links map[string]link) {
	jobIDs := make([]string, 0, len(links))
	for jobID := range links {
		jobIDs = append(jobIDs, jobID)
	}
	sort.Strings(jobIDs)
	for _, jobID := range jobIDs {
		linked := links[jobID]
		if linked.State == "linked" {
			continue
		}
		field := "delivery." + sourceID + "." + jobID + ".project_link"
		if linked.State == "ambiguous" {
			result.Conflicts = append(result.Conflicts, Conflict{Field: field, Reason: "exact evidence matches more than one configured project"})
			continue
		}
		result.Unknowns = append(result.Unknowns, Unknown{Field: field, SourceID: sourceID, Reason: "unlinked"})
	}
}

func projectFromInventory(config inventory.Project, git gitevidence.Observation) Project {
	return Project{ProjectID: config.ProjectID, Identity: Identity{PMProjectKey: config.PMProjectKey, Quality: "unknown"}, Owner: Owner{InventoryRef: config.OwnerRef, Quality: "unknown"},
		Work: Work{Total: Count{Quality: "unknown", Reason: "pm_unavailable"}, ByStatus: map[string]int{}, Items: []WorkItem{}}, Assignees: []Assignee{},
		Delivery: Delivery{Build: DeliveryList{Items: []DeliveryItem{}}, Publish: DeliveryList{Items: []DeliveryItem{}}, Test: DeliveryList{Items: []DeliveryItem{}}}, Git: git, EvidenceIDs: []string{}}
}

func allProjectIDs(projects []inventory.Project) []string {
	ids := make([]string, len(projects))
	for i, project := range projects {
		ids[i] = project.ProjectID
	}
	sort.Strings(ids)
	return ids
}
func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}
func timePtr(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	copy := value
	return &copy
}
func nonNilAgents(items []source.Agent) []source.Agent {
	if items == nil {
		return []source.Agent{}
	}
	return items
}
func nonNilMessages(items []source.Message) []source.Message {
	if items == nil {
		return []source.Message{}
	}
	return items
}
func overallStatus(statuses []source.Status, hasFacts bool) string {
	if !hasFacts {
		return "unavailable"
	}
	for _, status := range statuses {
		if status.Status != "available" || status.Stale || status.Truncated {
			return "partial"
		}
	}
	return "complete"
}
func hasDynamicFacts(result Overview) bool {
	for _, project := range result.Projects {
		if project.Identity.Quality == "verified" || project.Git.Quality == "verified" || len(project.Work.Items) > 0 {
			return true
		}
	}
	return len(result.Team.Agents.Items) > 0 || len(result.Team.Blockers.Items) > 0
}
func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}
