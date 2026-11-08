package gitevidence

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestObserveDirtyRepository(t *testing.T) {
	repo := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	runTestGit(t, repo, "config", "user.email", "test@example.invalid")
	runTestGit(t, repo, "config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", "README.md")
	runTestGit(t, repo, "commit", "-m", "initial evidence")
	fixed := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	reader := &Git{Now: func() time.Time { return fixed }}
	clean := reader.Observe(context.Background(), repo)
	if clean.Quality != "verified" || clean.Dirty || clean.Branch == nil || *clean.Branch != "main" || clean.Head == "" {
		t.Fatalf("unexpected clean observation: %+v", clean)
	}
	if !reader.ContainsCommit(context.Background(), repo, clean.Head) {
		t.Fatal("HEAD should resolve as commit")
	}
	if err := os.WriteFile(filepath.Join(repo, "untracked"), []byte("dirty"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirty := reader.Observe(context.Background(), repo)
	if !dirty.Dirty || dirty.ObservedAt != fixed {
		t.Fatalf("dirty state not observed: %+v", dirty)
	}
}

func runTestGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}
