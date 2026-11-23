package pipeline

import (
	"errors"
	"os"
	"reflect"
)

func (s *Store) mutateRun(runID string, change func(*Run) []Event) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, err := s.getRunLocked(runID)
	if err != nil {
		return Run{}, err
	}
	if run.State != "running" {
		return run, apiError("run_not_running", "pipeline run is no longer running", 409)
	}
	events := change(&run)
	if len(events) == 0 {
		return run, nil
	}
	var persisted []Event
	if err := readJSON(s.eventsPath(runID), &persisted); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return Run{}, err
		}
		persisted = []Event{}
	}
	now := s.utcNow()
	run.UpdatedAt = now
	for index := range events {
		events[index].Sequence = int64(len(persisted) + index + 1)
		events[index].RunID = runID
		events[index].At = now
	}
	persisted = append(persisted, events...)
	if err := s.writeRun(run); err != nil {
		return Run{}, err
	}
	if err := s.writeEvents(runID, persisted); err != nil {
		return Run{}, err
	}
	return run, nil
}

func (s *Store) attachJob(runID, nodeID, jobID string) error {
	_, err := s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || node.ServiceJobID == jobID {
			return nil
		}
		node.ServiceJobID = jobID
		node.UpdatedAt = s.utcNow()
		return []Event{{Type: "node_changed", NodeID: nodeID, State: node.State, Stage: node.Stage}}
	})
	return err
}

func (s *Store) observeNode(runID, nodeID, stage string) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || node.Stage == stage {
			return nil
		}
		node.Stage = stage
		node.UpdatedAt = s.utcNow()
		return []Event{{Type: "node_changed", NodeID: nodeID, State: node.State, Stage: stage}}
	})
}

func (s *Store) startNode(runID, nodeID string) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || node.State != "pending" {
			return nil
		}
		node.State = "running"
		node.UpdatedAt = s.utcNow()
		return []Event{{Type: "node_changed", NodeID: nodeID, State: "running"}}
	})
}

func (s *Store) recordArtifact(runID, nodeID string, artifact Artifact) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || node.Artifact != nil && reflect.DeepEqual(*node.Artifact, artifact) {
			return nil
		}
		copy := artifact
		node.Artifact = &copy
		node.UpdatedAt = s.utcNow()
		found := false
		for index := range run.Artifacts {
			if run.Artifacts[index].Kind == artifact.Kind && run.Artifacts[index].ProducerJobID == artifact.ProducerJobID {
				run.Artifacts[index] = artifact
				found = true
				break
			}
		}
		if !found {
			run.Artifacts = append(run.Artifacts, artifact)
		}
		return []Event{{Type: "artifact_recorded", NodeID: nodeID, State: node.State, Stage: node.Stage}}
	})
}

func (s *Store) recordResult(runID, nodeID string, result map[string]any) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || reflect.DeepEqual(node.Result, result) {
			return nil
		}
		node.Result = result
		node.UpdatedAt = s.utcNow()
		return []Event{{Type: "result_recorded", NodeID: nodeID, State: node.State, Stage: node.Stage}}
	})
}

func (s *Store) recordLog(runID, nodeID string, log LogSnapshot) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil || node.Log != nil && reflect.DeepEqual(*node.Log, log) {
			return nil
		}
		copy := log
		node.Log = &copy
		node.UpdatedAt = s.utcNow()
		return []Event{{Type: "log_recorded", NodeID: nodeID, State: node.State, Stage: node.Stage}}
	})
}

func (s *Store) completeNode(runID, nodeID, state, stage string, reason *RunError) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		node := run.Nodes[nodeID]
		if node == nil {
			return nil
		}
		if stage != "" {
			node.Stage = stage
		}
		node.State = state
		node.Error = reason
		node.UpdatedAt = s.utcNow()
		events := []Event{{Type: "node_changed", NodeID: nodeID, State: state, Stage: node.Stage, Error: reason}}
		if state != "failed" && state != "interrupted" {
			return events
		}
		finalState := state
		run.State = finalState
		run.Error = reason
		now := s.utcNow()
		run.FinishedAt = &now
		seen := false
		for _, downstream := range []string{"build", "test", "publish"} {
			if downstream == nodeID {
				seen = true
				continue
			}
			if !seen {
				continue
			}
			candidate := run.Nodes[downstream]
			if candidate != nil && candidate.State == "pending" {
				candidate.State = "skipped"
				candidate.Error = &RunError{Code: "upstream_not_succeeded", Message: "an upstream node did not succeed"}
				candidate.UpdatedAt = now
				events = append(events, Event{Type: "node_changed", NodeID: downstream, State: "skipped", Error: candidate.Error})
			}
		}
		events = append(events, Event{Type: "run_changed", State: finalState, Error: reason})
		return events
	})
}

func (s *Store) succeedRun(runID string) (Run, error) {
	return s.mutateRun(runID, func(run *Run) []Event {
		now := s.utcNow()
		run.State = "succeeded"
		run.FinishedAt = &now
		return []Event{{Type: "run_changed", State: "succeeded"}}
	})
}
