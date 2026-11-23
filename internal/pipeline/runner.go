package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"
)

const defaultPollInterval = 500 * time.Millisecond

var (
	sha256Pattern      = regexp.MustCompile(`^[a-f0-9]{64}$`)
	ownerJobPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	ownerErrorCodeExpr = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

type Engine struct {
	Store        *Store
	Owner        Owner
	PollInterval time.Duration
}

func NewEngine(store *Store, owner Owner) *Engine {
	return &Engine{Store: store, Owner: owner, PollInterval: defaultPollInterval}
}

func (e *Engine) Start(input RunInput) (Run, bool, error) {
	if e == nil || e.Store == nil || e.Owner == nil {
		return Run{}, false, apiError("pipeline_unavailable", "pipeline runner is not configured", 503)
	}
	run, reused, err := e.Store.Start(input)
	if err != nil || reused {
		return run, reused, err
	}
	go e.execute(run.RunID)
	return run, false, nil
}

func (e *Engine) execute(runID string) {
	ctx := context.Background()
	run, err := e.Store.GetRun(runID)
	if err != nil || run.State != "running" {
		return
	}
	build, ok := e.executeBuild(ctx, run)
	if !ok {
		return
	}
	run, err = e.Store.GetRun(runID)
	if err != nil || run.State != "running" {
		return
	}
	if run.Nodes["test"].State != "skipped" {
		if !e.executeTest(ctx, run, build) {
			return
		}
	}
	run, err = e.Store.GetRun(runID)
	if err != nil || run.State != "running" {
		return
	}
	if run.Nodes["publish"].State != "skipped" {
		if !e.executePublish(ctx, run, build) {
			return
		}
	}
	_, _ = e.Store.succeedRun(runID)
}

func (e *Engine) executeBuild(ctx context.Context, run Run) (Artifact, bool) {
	node := run.Nodes["build"]
	started, err := e.Owner.Start(ctx, "build", OwnerStartRequest{TargetID: node.TargetID, SourceRef: run.Input.SourceRef, RequestID: run.RunID + ":build"})
	if err != nil {
		e.failStart(run.RunID, "build", err)
		return Artifact{}, false
	}
	if err := validateStart(started); err != nil {
		e.failNode(run.RunID, "build", err)
		return Artifact{}, false
	}
	if err := e.Store.attachJob(run.RunID, "build", started.JobID); err != nil {
		return Artifact{}, false
	}
	status, ok := e.poll(ctx, run.RunID, "build", started.JobID)
	if !ok {
		return Artifact{}, false
	}
	artifact, err := e.Owner.Artifact(ctx, "build", started.JobID)
	if err != nil {
		e.failNode(run.RunID, "build", ownerError(err))
		return Artifact{}, false
	}
	artifact.Kind = "build"
	if err := validateArtifact(artifact, "build-service", started.JobID); err != nil {
		e.failNode(run.RunID, "build", &RunError{Code: "contract_invalid", Message: err.Error()})
		return Artifact{}, false
	}
	if _, err := e.Store.recordArtifact(run.RunID, "build", artifact); err != nil {
		e.failNode(run.RunID, "build", persistenceError(err))
		return Artifact{}, false
	}
	e.captureLog(ctx, run.RunID, "build", started.JobID)
	if _, err := e.Store.completeNode(run.RunID, "build", "succeeded", status.Stage, nil); err != nil {
		return Artifact{}, false
	}
	return artifact, true
}

func (e *Engine) executeTest(ctx context.Context, run Run, build Artifact) bool {
	if _, err := e.Store.startNode(run.RunID, "test"); err != nil {
		return false
	}
	node := run.Nodes["test"]
	started, err := e.Owner.Start(ctx, "test", OwnerStartRequest{TargetID: node.TargetID, Artifact: &build, RequestID: run.RunID + ":test"})
	if err != nil {
		e.failStart(run.RunID, "test", err)
		return false
	}
	if err := validateStart(started); err != nil {
		e.failNode(run.RunID, "test", err)
		return false
	}
	if err := e.Store.attachJob(run.RunID, "test", started.JobID); err != nil {
		return false
	}
	status, ok := e.poll(ctx, run.RunID, "test", started.JobID)
	if !ok {
		return false
	}
	report, err := e.Owner.Report(ctx, started.JobID)
	if err != nil {
		e.failNode(run.RunID, "test", ownerError(err))
		return false
	}
	if len(report) == 0 {
		e.failNode(run.RunID, "test", &RunError{Code: "contract_invalid", Message: "test.report returned an empty result"})
		return false
	}
	if _, err := e.Store.recordResult(run.RunID, "test", report); err != nil {
		e.failNode(run.RunID, "test", persistenceError(err))
		return false
	}
	e.captureLog(ctx, run.RunID, "test", started.JobID)
	_, err = e.Store.completeNode(run.RunID, "test", "succeeded", status.Stage, nil)
	return err == nil
}

func (e *Engine) executePublish(ctx context.Context, run Run, build Artifact) bool {
	if _, err := e.Store.startNode(run.RunID, "publish"); err != nil {
		return false
	}
	node := run.Nodes["publish"]
	started, err := e.Owner.Start(ctx, "publish", OwnerStartRequest{TargetID: node.TargetID, Artifact: &build, Version: run.Input.PublishVersion, RequestID: run.RunID + ":publish"})
	if err != nil {
		e.failStart(run.RunID, "publish", err)
		return false
	}
	if err := validateStart(started); err != nil {
		e.failNode(run.RunID, "publish", err)
		return false
	}
	if err := e.Store.attachJob(run.RunID, "publish", started.JobID); err != nil {
		return false
	}
	status, ok := e.poll(ctx, run.RunID, "publish", started.JobID)
	if !ok {
		return false
	}
	artifact, err := e.Owner.Artifact(ctx, "publish", started.JobID)
	if err != nil {
		e.failNode(run.RunID, "publish", ownerError(err))
		return false
	}
	artifact.Kind = "publish"
	if err := validateArtifact(artifact, "publish-service", started.JobID); err != nil {
		e.failNode(run.RunID, "publish", &RunError{Code: "contract_invalid", Message: err.Error()})
		return false
	}
	if artifact.Version != run.Input.PublishVersion {
		e.failNode(run.RunID, "publish", &RunError{Code: "contract_invalid", Message: "publish artifact version does not match the run input"})
		return false
	}
	if _, err := e.Store.recordArtifact(run.RunID, "publish", artifact); err != nil {
		e.failNode(run.RunID, "publish", persistenceError(err))
		return false
	}
	e.captureLog(ctx, run.RunID, "publish", started.JobID)
	_, err = e.Store.completeNode(run.RunID, "publish", "succeeded", status.Stage, nil)
	return err == nil
}

func (e *Engine) poll(ctx context.Context, runID, service, jobID string) (OwnerStatus, bool) {
	interval := e.PollInterval
	if interval <= 0 {
		interval = defaultPollInterval
	}
	for {
		status, err := e.Owner.Status(ctx, service, jobID)
		if err != nil {
			e.failNode(runID, service, ownerError(err))
			return OwnerStatus{}, false
		}
		if status.JobID != jobID || !validOwnerState(status.State) {
			e.failNode(runID, service, &RunError{Code: "contract_invalid", Message: "owner status returned an invalid job identity or state"})
			return OwnerStatus{}, false
		}
		if status.Error != nil && (!ownerErrorCodeExpr.MatchString(status.Error.Code) || status.Error.Message == "") {
			e.failNode(runID, service, &RunError{Code: "contract_invalid", Message: "owner status returned an invalid error"})
			return OwnerStatus{}, false
		}
		if _, err := e.Store.observeNode(runID, service, status.Stage); err != nil {
			return OwnerStatus{}, false
		}
		switch status.State {
		case "succeeded":
			return status, true
		case "failed", "interrupted":
			e.captureLog(ctx, runID, service, jobID)
			reason := status.Error
			if reason == nil {
				reason = &RunError{Code: service + "_" + status.State, Message: fmt.Sprintf("%s job %s", service, status.State)}
			}
			e.failTerminal(runID, service, status.State, status.Stage, reason)
			return status, false
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return OwnerStatus{}, false
		case <-timer.C:
		}
	}
}

func (e *Engine) captureLog(ctx context.Context, runID, service, jobID string) {
	const limit = 64 * 1024
	chunk, err := e.Owner.Log(ctx, service, jobID, 0, limit)
	if err == nil && chunk.NextAfter >= 0 && len([]byte(chunk.Text)) <= limit {
		_, _ = e.Store.recordLog(runID, service, chunk)
	}
}

func (e *Engine) failStart(runID, nodeID string, err error) {
	e.failNode(runID, nodeID, ownerError(err))
}
func (e *Engine) failNode(runID, nodeID string, reason *RunError) {
	e.failTerminal(runID, nodeID, "failed", "", reason)
}
func (e *Engine) failTerminal(runID, nodeID, state, stage string, reason *RunError) {
	_, _ = e.Store.completeNode(runID, nodeID, state, stage, reason)
}

func ownerError(err error) *RunError {
	if err == nil {
		return &RunError{Code: "owner_error", Message: "owner request failed"}
	}
	var runErr *RunError
	if errors.As(err, &runErr) {
		copy := *runErr
		if copy.SourceCode == "" {
			copy.SourceCode = copy.Code
		}
		return &copy
	}
	return &RunError{Code: "source_unavailable", Message: err.Error(), SourceCode: "source_unavailable"}
}

func persistenceError(_ error) *RunError {
	return &RunError{Code: "pipeline_persistence_failed", Message: "Gateway could not persist the owner result"}
}

func validateArtifact(artifact Artifact, producerService, jobID string) error {
	if artifact.ProducerService != producerService || artifact.ProducerJobID != jobID {
		return errors.New("artifact producer does not match the completed owner job")
	}
	if artifact.Name == "" || !filepath.IsAbs(artifact.Path) || artifact.SizeBytes < 0 || !sha256Pattern.MatchString(artifact.SHA256) || artifact.ContentType == "" {
		return errors.New("artifact metadata is incomplete or invalid")
	}
	return nil
}

func validateStart(started OwnerStartResult) *RunError {
	if !ownerJobPattern.MatchString(started.JobID) || !validOwnerState(started.State) {
		return &RunError{Code: "contract_invalid", Message: "owner start returned an invalid job identity or state"}
	}
	return nil
}

func validOwnerState(state string) bool {
	return state == "running" || state == "succeeded" || state == "failed" || state == "interrupted"
}
