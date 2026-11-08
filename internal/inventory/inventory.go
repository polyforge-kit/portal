package inventory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	projectIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	pmKeyPattern     = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}$`)
)

var requiredSources = []string{"pm", "build", "publish", "test", "team"}

type Config struct {
	Sources  []Source  `json:"sources"`
	Projects []Project `json:"projects"`
}

type Source struct {
	SourceID string `json:"source_id"`
	Endpoint string `json:"endpoint"`
}

type Project struct {
	ProjectID    string `json:"project_id"`
	PMProjectKey string `json:"pm_project_key"`
	RepoPath     string `json:"repo_path"`
	OwnerRef     string `json:"owner_ref"`
}

func Load(path string) (Config, error) {
	f, err := os.Open(path)
	if err != nil {
		return Config{}, fmt.Errorf("inventory_invalid: open inventory: %w", err)
	}
	defer f.Close()
	config, err := Decode(f)
	if err != nil {
		return Config{}, err
	}
	if err := validateRepos(config.Projects); err != nil {
		return Config{}, err
	}
	return config, nil
}

func Decode(r io.Reader) (Config, error) {
	decoder := json.NewDecoder(io.LimitReader(r, 1<<20))
	decoder.DisallowUnknownFields()
	var config Config
	if err := decoder.Decode(&config); err != nil {
		return Config{}, fmt.Errorf("inventory_invalid: decode inventory: %w", err)
	}
	if err := ensureEOF(decoder); err != nil {
		return Config{}, err
	}
	if err := Validate(config); err != nil {
		return Config{}, err
	}
	return config, nil
}

func ensureEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("inventory_invalid: multiple JSON values")
		}
		return fmt.Errorf("inventory_invalid: trailing data: %w", err)
	}
	return nil
}

func Validate(config Config) error {
	seenSources := make(map[string]bool, len(config.Sources))
	for _, source := range config.Sources {
		if !contains(requiredSources, source.SourceID) || seenSources[source.SourceID] {
			return fmt.Errorf("inventory_invalid: source_id %q is unexpected or duplicated", source.SourceID)
		}
		seenSources[source.SourceID] = true
		if err := validateEndpoint(source.Endpoint); err != nil {
			return fmt.Errorf("inventory_invalid: source %s: %w", source.SourceID, err)
		}
	}
	for _, required := range requiredSources {
		if !seenSources[required] {
			return fmt.Errorf("inventory_invalid: missing source %s", required)
		}
	}

	seenProjects := make(map[string]bool, len(config.Projects))
	seenKeys := make(map[string]bool, len(config.Projects))
	for _, project := range config.Projects {
		if !projectIDPattern.MatchString(project.ProjectID) || seenProjects[project.ProjectID] {
			return fmt.Errorf("inventory_invalid: project_id %q is invalid or duplicated", project.ProjectID)
		}
		seenProjects[project.ProjectID] = true
		if !pmKeyPattern.MatchString(project.PMProjectKey) || seenKeys[project.PMProjectKey] {
			return fmt.Errorf("inventory_invalid: pm_project_key %q is empty or duplicated", project.PMProjectKey)
		}
		seenKeys[project.PMProjectKey] = true
		if !filepath.IsAbs(project.RepoPath) {
			return fmt.Errorf("inventory_invalid: repo_path for %s must be absolute", project.ProjectID)
		}
		if strings.TrimSpace(project.OwnerRef) == "" {
			return fmt.Errorf("inventory_invalid: owner_ref for %s is required", project.ProjectID)
		}
	}
	return nil
}

func validateEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("endpoint must be an absolute HTTP(S) URL")
	}
	if u.User != nil || u.Fragment != "" {
		return errors.New("endpoint must not contain credentials or a fragment")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("endpoint must be loopback-only")
	}
	return nil
}

func validateRepos(projects []Project) error {
	for _, project := range projects {
		cmd := exec.Command("git", "-C", project.RepoPath, "rev-parse", "--is-inside-work-tree")
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != "true" {
			return fmt.Errorf("inventory_invalid: repo_path for %s is not a Git worktree", project.ProjectID)
		}
	}
	return nil
}

func (c Config) Endpoint(sourceID string) string {
	for _, source := range c.Sources {
		if source.SourceID == sourceID {
			return source.Endpoint
		}
	}
	return ""
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func ValidateListen(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return errors.New("listen address must use an explicit loopback IP")
	}
	return nil
}
