package pipeline

import (
	"net/http"
	"regexp"
)

var (
	requestIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	refPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:+-]{0,199}$`)
	versionPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	runIDPattern     = regexp.MustCompile(`^run-[a-f0-9]{32}$`)
)

func validateRequestID(value string) error {
	if !requestIDPattern.MatchString(value) {
		return apiError("invalid_request", "request_id must be 1-128 allowed characters", http.StatusBadRequest)
	}
	return nil
}

func validateRunInput(input RunInput) error {
	if err := validateRequestID(input.RequestID); err != nil {
		return err
	}
	if input.PipelineRevision < 1 {
		return apiError("invalid_request", "pipeline_revision must be positive", 400)
	}
	if !refPattern.MatchString(input.SourceRef) {
		return apiError("invalid_request", "source_ref is invalid", 400)
	}
	if input.PublishVersion != "" && !versionPattern.MatchString(input.PublishVersion) {
		return apiError("invalid_request", "publish_version is invalid", 400)
	}
	return nil
}

func validateNodes(nodes map[string]NodeDefinition) error {
	if len(nodes) != 3 {
		return apiError("invalid_pipeline", "nodes must contain build, test, and publish", 400)
	}
	build, okBuild := nodes["build"]
	test, okTest := nodes["test"]
	publish, okPublish := nodes["publish"]
	if !okBuild || !okTest || !okPublish {
		return apiError("invalid_pipeline", "nodes must contain build, test, and publish", 400)
	}
	if !build.Enabled || build.TargetID != "macos-electron" || build.InputFrom != "" {
		return apiError("invalid_pipeline", "build must be enabled with target macos-electron", 400)
	}
	if test.TargetID != "macos-electron" || test.InputFrom != "build" {
		return apiError("invalid_pipeline", "test must use target macos-electron and input_from build", 400)
	}
	if publish.TargetID != "macos-developer-id" || publish.InputFrom != "build" {
		return apiError("invalid_pipeline", "publish must use target macos-developer-id and input_from build", 400)
	}
	return nil
}

func validRunID(value string) bool { return runIDPattern.MatchString(value) }

func apiError(code, message string, status int) *Error {
	return &Error{Code: code, Message: message, HTTPStatus: status}
}
