package gitevidence

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type Observation struct {
	Head         string       `json:"head"`
	Branch       *string      `json:"branch"`
	Detached     bool         `json:"detached"`
	Dirty        bool         `json:"dirty"`
	RecentCommit RecentCommit `json:"recent_commit"`
	ObservedAt   time.Time    `json:"observed_at"`
	Quality      string       `json:"quality"`
	ErrorCode    *string      `json:"error_code,omitempty"`
}

type RecentCommit struct {
	Hash        string    `json:"hash"`
	CommittedAt time.Time `json:"committed_at"`
	Subject     string    `json:"subject"`
}

type Reader interface {
	Observe(context.Context, string) Observation
	ContainsCommit(context.Context, string, string) bool
}

type Git struct {
	Now func() time.Time
}

func (g *Git) Observe(ctx context.Context, repoPath string) Observation {
	observed := g.now()
	result := Observation{ObservedAt: observed, Quality: "verified"}
	head, err := run(ctx, repoPath, "rev-parse", "HEAD")
	if err != nil {
		return unavailable(observed)
	}
	branch, branchErr := run(ctx, repoPath, "symbolic-ref", "--short", "-q", "HEAD")
	if branchErr != nil {
		result.Detached = true
		result.Branch = nil
	} else {
		result.Branch = &branch
	}
	status, err := run(ctx, repoPath, "status", "--porcelain=v1")
	if err != nil {
		return unavailable(observed)
	}
	logLine, err := run(ctx, repoPath, "log", "-1", "--format=%H%x00%cI%x00%s")
	if err != nil {
		return unavailable(observed)
	}
	parts := strings.SplitN(logLine, "\x00", 3)
	if len(parts) != 3 {
		return unavailable(observed)
	}
	committedAt, err := time.Parse(time.RFC3339, parts[1])
	if err != nil {
		return unavailable(observed)
	}
	result.Head = head
	result.Dirty = status != ""
	result.RecentCommit = RecentCommit{Hash: parts[0], CommittedAt: committedAt, Subject: parts[2]}
	return result
}

func (g *Git) ContainsCommit(ctx context.Context, repoPath, hash string) bool {
	if len(hash) < 7 || strings.ContainsAny(hash, "^~:{} \\t\\r\\n") {
		return false
	}
	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "cat-file", "-e", hash+"^{commit}")
	return cmd.Run() == nil
}

func run(ctx context.Context, repoPath string, args ...string) (string, error) {
	full := append([]string{"-C", repoPath}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git command failed: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func unavailable(observed time.Time) Observation {
	code := "source_unavailable"
	return Observation{ObservedAt: observed, Quality: "unknown", ErrorCode: &code}
}

func (g *Git) now() time.Time {
	if g.Now != nil {
		return g.Now().UTC()
	}
	return time.Now().UTC()
}

var ErrUnavailable = errors.New("git unavailable")
