package pipeline

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Store struct {
	root     string
	projects map[string]bool
	now      func() time.Time
	mu       sync.Mutex
}

type definitionMutation struct {
	Request PutRequest `json:"request"`
	Result  Definition `json:"result"`
}

func Open(root string, projectIDs []string, now func() time.Time) (*Store, error) {
	if root == "" || !filepath.IsAbs(root) {
		return nil, errors.New("pipeline_store_invalid: POLYFORGE_GATEWAY_DATA_DIR must be an absolute path")
	}
	if now == nil {
		now = time.Now
	}
	s := &Store{root: root, projects: map[string]bool{}, now: now}
	for _, id := range projectIDs {
		s.projects[id] = true
	}
	for _, dir := range []string{s.definitionDir(), s.runDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("pipeline_store_invalid: create %s: %w", dir, err)
		}
	}
	for _, id := range projectIDs {
		if err := s.recoverDefinitionMutation(id); err != nil {
			return nil, err
		}
		if _, err := s.getDefinitionLocked(id); errors.Is(err, os.ErrNotExist) {
			if err := s.writeDefinition(defaultDefinition(id, s.utcNow())); err != nil {
				return nil, err
			}
		} else if err != nil {
			return nil, err
		}
	}
	if err := s.recoverRuns(); err != nil {
		return nil, err
	}
	return s, nil
}

func defaultDefinition(projectID string, at time.Time) Definition {
	return Definition{ProjectID: projectID, PipelineID: PipelineID, Revision: 1, UpdatedAt: at, Nodes: map[string]NodeDefinition{
		"build":   {Enabled: true, TargetID: "macos-electron", InputFrom: ""},
		"test":    {Enabled: false, TargetID: "macos-electron", InputFrom: "build"},
		"publish": {Enabled: false, TargetID: "macos-developer-id", InputFrom: "build"},
	}}
}

func (s *Store) GetDefinition(projectID string) (Definition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.projects[projectID] {
		return Definition{}, apiError("project_not_found", "project_id is not configured", 404)
	}
	return s.getDefinitionLocked(projectID)
}

func (s *Store) PutDefinition(projectID string, request PutRequest) (Definition, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.projects[projectID] {
		return Definition{}, apiError("project_not_found", "project_id is not configured", 404)
	}
	if err := validateRequestID(request.RequestID); err != nil {
		return Definition{}, err
	}
	if err := validateNodes(request.Nodes); err != nil {
		return Definition{}, err
	}
	mutations, err := s.readDefinitionMutations(projectID)
	if err != nil {
		return Definition{}, err
	}
	for _, mutation := range mutations {
		if mutation.Request.RequestID != request.RequestID {
			continue
		}
		if mutation.Request.PipelineRevision != request.PipelineRevision || !nodesEqual(mutation.Request.Nodes, request.Nodes) {
			return Definition{}, apiError("idempotency_conflict", "request_id was already used with different normalized input", 409)
		}
		return mutation.Result, nil
	}
	current, err := s.getDefinitionLocked(projectID)
	if err != nil {
		return Definition{}, err
	}
	if request.PipelineRevision != current.Revision {
		return Definition{}, apiError("revision_conflict", "pipeline_revision does not match the current definition", 409)
	}
	next := Definition{ProjectID: projectID, PipelineID: PipelineID, Revision: current.Revision + 1, UpdatedAt: s.utcNow(), Nodes: cloneNodes(request.Nodes)}
	mutation := definitionMutation{Request: PutRequest{RequestID: request.RequestID, PipelineRevision: request.PipelineRevision, Nodes: cloneNodes(request.Nodes)}, Result: next}
	if err := atomicJSON(s.definitionPendingPath(projectID), mutation); err != nil {
		return Definition{}, err
	}
	if err := s.writeDefinition(next); err != nil {
		return Definition{}, err
	}
	mutations = append(mutations, mutation)
	if err := atomicJSON(s.definitionMutationsPath(projectID), mutations); err != nil {
		return Definition{}, err
	}
	if err := os.Remove(s.definitionPendingPath(projectID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Definition{}, err
	}
	return next, nil
}

func (s *Store) Start(input RunInput, unsupported *RunError) (Run, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.projects[input.ProjectID] {
		return Run{}, false, apiError("project_not_found", "project_id is not configured", 404)
	}
	if err := validateRunInput(input); err != nil {
		return Run{}, false, err
	}
	if existing, found, err := s.findByRequestID(input.ProjectID, input.RequestID); err != nil {
		return Run{}, false, err
	} else if found {
		if existing.Input != input {
			return Run{}, false, apiError("idempotency_conflict", "request_id was already used with different normalized input", 409)
		}
		return existing, true, nil
	}
	definition, err := s.getDefinitionLocked(input.ProjectID)
	if err != nil {
		return Run{}, false, err
	}
	if input.PipelineRevision != definition.Revision {
		return Run{}, false, apiError("revision_conflict", "pipeline_revision does not match the current definition", 409)
	}
	if definition.Nodes["publish"].Enabled && input.PublishVersion == "" {
		return Run{}, false, apiError("invalid_request", "publish_version is required when publish is enabled", 400)
	}
	if !definition.Nodes["publish"].Enabled && input.PublishVersion != "" {
		return Run{}, false, apiError("invalid_request", "publish_version is only accepted when publish is enabled", 400)
	}
	runID, err := randomID()
	if err != nil {
		return Run{}, false, fmt.Errorf("create run id: %w", err)
	}
	now := s.utcNow()
	run := Run{RunID: "run-" + runID, PipelineID: PipelineID, Input: input, State: "running", CreatedAt: now, UpdatedAt: now, Nodes: map[string]*NodeRun{}, Artifacts: []Artifact{}}
	for _, nodeID := range []string{"build", "test", "publish"} {
		def := definition.Nodes[nodeID]
		state := "pending"
		if !def.Enabled {
			state = "skipped"
		}
		run.Nodes[nodeID] = &NodeRun{NodeID: nodeID, State: state, Service: nodeID, UpdatedAt: now}
	}
	run.Nodes["build"].State = "running"
	events := []Event{{Sequence: 1, RunID: run.RunID, At: now, Type: "run_started", State: "running"}}
	if unsupported != nil {
		run.State = "failed"
		run.Error = unsupported
		run.Nodes["build"].State = "failed"
		run.Nodes["build"].Error = unsupported
		events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "node_changed", NodeID: "build", State: "failed", Error: unsupported})
		for _, nodeID := range []string{"test", "publish"} {
			if run.Nodes[nodeID].State == "pending" {
				run.Nodes[nodeID].State = "skipped"
				run.Nodes[nodeID].Error = &RunError{Code: "upstream_not_succeeded", Message: "an upstream node did not succeed"}
				events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "node_changed", NodeID: nodeID, State: "skipped", Error: run.Nodes[nodeID].Error})
			}
		}
		run.UpdatedAt = now
		run.FinishedAt = &now
		events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "run_changed", State: "failed", Error: unsupported})
	}
	if err := s.writeRun(run); err != nil {
		return Run{}, false, err
	}
	if err := s.writeEvents(run.RunID, events); err != nil {
		return Run{}, false, err
	}
	return run, false, nil
}

func (s *Store) GetRun(runID string) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getRunLocked(runID)
}

func (s *Store) ListRuns(projectID string, limit int) ([]Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if projectID != "" && !s.projects[projectID] {
		return nil, apiError("project_not_found", "project_id is not configured", 404)
	}
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 100 {
		return nil, apiError("invalid_request", "limit must be between 1 and 100", 400)
	}
	entries, err := os.ReadDir(s.runDir())
	if err != nil {
		return nil, err
	}
	runs := []Run{}
	for _, entry := range entries {
		if entry.IsDir() || !isRunFile(entry.Name()) {
			continue
		}
		var run Run
		if err := readJSON(filepath.Join(s.runDir(), entry.Name()), &run); err != nil {
			return nil, err
		}
		if projectID == "" || run.Input.ProjectID == projectID {
			runs = append(runs, run)
		}
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].CreatedAt.After(runs[j].CreatedAt) })
	if len(runs) > limit {
		runs = runs[:limit]
	}
	return runs, nil
}

func (s *Store) Events(runID string, after int64) ([]Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if after < 0 {
		return nil, apiError("invalid_request", "after must be non-negative", 400)
	}
	if _, err := s.getRunLocked(runID); err != nil {
		return nil, err
	}
	var all []Event
	if err := readJSON(s.eventsPath(runID), &all); err != nil {
		return nil, err
	}
	result := []Event{}
	for _, event := range all {
		if event.Sequence > after {
			result = append(result, event)
		}
	}
	return result, nil
}

func (s *Store) recoverRuns() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.runDir())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !isRunFile(entry.Name()) {
			continue
		}
		var run Run
		if err := readJSON(filepath.Join(s.runDir(), entry.Name()), &run); err != nil {
			return err
		}
		if run.State != "running" {
			continue
		}
		now := s.utcNow()
		reason := &RunError{Code: "gateway_restarted", Message: "Gateway restarted while the orchestrator run was active"}
		run.State, run.Error, run.UpdatedAt, run.FinishedAt = "interrupted", reason, now, &now
		var events []Event
		if err := readJSON(s.eventsPath(run.RunID), &events); err != nil {
			return err
		}
		for _, nodeID := range []string{"build", "test", "publish"} {
			node := run.Nodes[nodeID]
			if node == nil {
				continue
			}
			if node.State == "running" {
				node.State, node.Error, node.UpdatedAt = "interrupted", reason, now
				events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "node_changed", NodeID: nodeID, State: "interrupted", Stage: node.Stage, Error: reason})
			} else if node.State == "pending" {
				node.State, node.Error, node.UpdatedAt = "skipped", &RunError{Code: "upstream_not_succeeded", Message: "Gateway restart stopped orchestration"}, now
				events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "node_changed", NodeID: nodeID, State: "skipped", Error: node.Error})
			}
		}
		events = append(events, Event{Sequence: int64(len(events) + 1), RunID: run.RunID, At: now, Type: "run_changed", State: "interrupted", Error: reason})
		if err := s.writeRun(run); err != nil {
			return err
		}
		if err := s.writeEvents(run.RunID, events); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) findByRequestID(projectID, requestID string) (Run, bool, error) {
	runs, err := s.listAllRunsLocked()
	if err != nil {
		return Run{}, false, err
	}
	for _, run := range runs {
		if run.Input.ProjectID == projectID && run.Input.RequestID == requestID {
			return run, true, nil
		}
	}
	return Run{}, false, nil
}

func (s *Store) listAllRunsLocked() ([]Run, error) {
	entries, err := os.ReadDir(s.runDir())
	if err != nil {
		return nil, err
	}
	result := []Run{}
	for _, entry := range entries {
		if entry.IsDir() || !isRunFile(entry.Name()) {
			continue
		}
		var run Run
		if err := readJSON(filepath.Join(s.runDir(), entry.Name()), &run); err != nil {
			return nil, err
		}
		result = append(result, run)
	}
	return result, nil
}

func (s *Store) getDefinitionLocked(projectID string) (Definition, error) {
	var definition Definition
	err := readJSON(filepath.Join(s.definitionDir(), projectID+".json"), &definition)
	if err == nil {
		if definition.ProjectID != projectID || definition.PipelineID != PipelineID || definition.Revision < 1 {
			return Definition{}, fmt.Errorf("pipeline_store_corrupt: invalid definition identity for %s", projectID)
		}
		if validationErr := validateNodes(definition.Nodes); validationErr != nil {
			return Definition{}, fmt.Errorf("pipeline_store_corrupt: invalid definition for %s: %w", projectID, validationErr)
		}
	}
	return definition, err
}

func (s *Store) getRunLocked(runID string) (Run, error) {
	if !validRunID(runID) {
		return Run{}, apiError("invalid_request", "run_id is invalid", 400)
	}
	var run Run
	if err := readJSON(filepath.Join(s.runDir(), runID+".json"), &run); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Run{}, apiError("run_not_found", "pipeline run was not found", 404)
		}
		return Run{}, err
	}
	return run, nil
}

func (s *Store) writeDefinition(value Definition) error {
	return atomicJSON(filepath.Join(s.definitionDir(), value.ProjectID+".json"), value)
}
func (s *Store) writeRun(value Run) error {
	return atomicJSON(filepath.Join(s.runDir(), value.RunID+".json"), value)
}
func (s *Store) writeEvents(runID string, value []Event) error {
	return atomicJSON(s.eventsPath(runID), value)
}
func (s *Store) definitionDir() string { return filepath.Join(s.root, "definitions") }
func (s *Store) runDir() string        { return filepath.Join(s.root, "runs") }
func (s *Store) definitionMutationsPath(projectID string) string {
	return filepath.Join(s.definitionDir(), projectID+".requests.json")
}
func (s *Store) definitionPendingPath(projectID string) string {
	return filepath.Join(s.definitionDir(), projectID+".pending.json")
}
func (s *Store) eventsPath(runID string) string {
	return filepath.Join(s.runDir(), runID+".events.json")
}
func (s *Store) utcNow() time.Time { return s.now().UTC() }

func atomicJSON(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".polyforge-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func readJSON(path string, out any) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("pipeline_store_corrupt: %s: %w", path, err)
	}
	return nil
}

func randomID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func isRunFile(name string) bool {
	return filepath.Ext(name) == ".json" && !strings.HasSuffix(name, ".events.json") && validRunID(strings.TrimSuffix(name, ".json"))
}

func cloneNodes(nodes map[string]NodeDefinition) map[string]NodeDefinition {
	copy := make(map[string]NodeDefinition, len(nodes))
	for key, value := range nodes {
		copy[key] = value
	}
	return copy
}

func nodesEqual(left, right map[string]NodeDefinition) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func (s *Store) readDefinitionMutations(projectID string) ([]definitionMutation, error) {
	var mutations []definitionMutation
	if err := readJSON(s.definitionMutationsPath(projectID), &mutations); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []definitionMutation{}, nil
		}
		return nil, err
	}
	if mutations == nil {
		mutations = []definitionMutation{}
	}
	return mutations, nil
}

func (s *Store) recoverDefinitionMutation(projectID string) error {
	var pending definitionMutation
	if err := readJSON(s.definitionPendingPath(projectID), &pending); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if pending.Result.ProjectID != projectID || pending.Result.PipelineID != PipelineID || pending.Result.Revision < 1 {
		return fmt.Errorf("pipeline_store_corrupt: invalid pending definition mutation for %s", projectID)
	}
	if err := validateNodes(pending.Result.Nodes); err != nil {
		return fmt.Errorf("pipeline_store_corrupt: invalid pending definition mutation for %s: %w", projectID, err)
	}
	if err := s.writeDefinition(pending.Result); err != nil {
		return err
	}
	mutations, err := s.readDefinitionMutations(projectID)
	if err != nil {
		return err
	}
	found := false
	for _, mutation := range mutations {
		if mutation.Request.RequestID == pending.Request.RequestID {
			found = true
			break
		}
	}
	if !found {
		mutations = append(mutations, pending)
		if err := atomicJSON(s.definitionMutationsPath(projectID), mutations); err != nil {
			return err
		}
	}
	return os.Remove(s.definitionPendingPath(projectID))
}
