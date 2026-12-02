// Package orphans detects running compose projects the stack set no longer accounts for (ADR-0036).
package orphans

import (
	"path/filepath"
	"sort"
	"strings"
)

// Class is how a running compose project relates to skipper's managed set.
type Class string

const (
	// Orphaned marks a project skipper once deployed but no longer manages; skipper never tears it down.
	Orphaned Class = "orphaned"
	// Unmanaged marks a project skipper never deployed; skipper never tears it down.
	Unmanaged Class = "unmanaged"
)

// Container is one container of a compose project.
type Container struct {
	Name    string `json:"name"`
	Service string `json:"service,omitempty"`
	Image   string `json:"image,omitempty"`
	State   string `json:"state,omitempty"`  // running, exited, …
	Status  string `json:"status,omitempty"` // human text, e.g. "Up 5 days"
	Ports   string `json:"ports,omitempty"`  // published ports, e.g. "0.0.0.0:8080->80/tcp"
}

// Project is a running compose project, identified by its working_dir label (stable across a rollback).
type Project struct {
	Name       string
	WorkingDir string
	ConfigFile string   // com.docker.compose.project.config_files label
	Volumes    []string // named volumes compose created for this project
	Containers []Container
}

// Orphan is one non-managed project (or stale state entry) surfaced to the UI.
type Orphan struct {
	Project    string `json:"project"`
	Class      Class  `json:"class"`
	WorkingDir string `json:"working_dir,omitempty"`
	// RepoPath is WorkingDir relative to the repo clone, empty when it lies outside it.
	RepoPath   string      `json:"repo_path,omitempty"`
	ConfigFile string      `json:"config_file,omitempty"`
	Volumes    []string    `json:"volumes,omitempty"`
	Containers []Container `json:"containers,omitempty"`
	Prunable   bool        `json:"prunable"`
	// StateOnly marks an orphan with no containers, surfaced from a stale state.yaml entry.
	StateOnly bool `json:"state_only,omitempty"`
}

// Snapshot is the full orphan-detection result published to the UI.
type Snapshot struct {
	Orphans []Orphan `json:"orphans"`
}

// Managed is the expected set; matching is by working_dir, project names are display-only.
type Managed struct {
	// RepoDir is the repo clone; orphan paths under it are shown relative to it.
	RepoDir string
	// BaseDir is stacks_base_dir; an unmatched project under it is a former stack.
	BaseDir string
	// ActiveDirs holds each active stack's project dir — a match is managed.
	ActiveDirs map[string]bool
	// DisabledDirs holds the dirs of stacks still in the repo but not active (disabled or broken), which count as managed.
	DisabledDirs map[string]bool
	// StateDirs maps recorded stack name to its last project dir, catching orphans outside BaseDir.
	StateDirs map[string]string
}

// Classify returns orphaned and unmanaged projects plus stale state-only orphans, sorted by name.
func Classify(projects []Project, m Managed) Snapshot {
	running := make(map[string]bool, len(projects))
	var orphans []Orphan
	for _, p := range projects {
		running[p.WorkingDir] = true
		if m.ActiveDirs[p.WorkingDir] || m.DisabledDirs[p.WorkingDir] {
			continue // managed — active row or disabled line
		}
		formerly := underDir(p.WorkingDir, m.BaseDir) || matchesStateDir(p.WorkingDir, m.StateDirs)
		o := Orphan{
			Project:    p.Name,
			Class:      Unmanaged,
			WorkingDir: p.WorkingDir,
			RepoPath:   repoRelative(p.WorkingDir, m.RepoDir),
			ConfigFile: p.ConfigFile,
			Volumes:    p.Volumes,
			Containers: p.Containers,
		}
		if formerly {
			o.Class = Orphaned
			o.Prunable = true
		}
		orphans = append(orphans, o)
	}

	for name, dir := range m.StateDirs {
		if m.ActiveDirs[dir] || m.DisabledDirs[dir] || running[dir] {
			continue
		}
		orphans = append(orphans, Orphan{
			Project:    name,
			Class:      Orphaned,
			WorkingDir: dir,
			RepoPath:   repoRelative(dir, m.RepoDir),
			Prunable:   true,
			StateOnly:  true,
		})
	}

	sort.Slice(orphans, func(i, j int) bool { return orphans[i].Project < orphans[j].Project })
	return Snapshot{Orphans: orphans}
}

// repoRelative returns path relative to repoDir, or "" when it lies outside it.
func repoRelative(path, repoDir string) string {
	if !underDir(path, repoDir) {
		return ""
	}
	rel, err := filepath.Rel(repoDir, path)
	if err != nil || rel == "." {
		return ""
	}
	return rel
}

// underDir reports whether path lies at or under base; an empty base never matches.
func underDir(path, base string) bool {
	if base == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// matchesStateDir reports whether path equals any recorded state project dir.
func matchesStateDir(path string, stateDirs map[string]string) bool {
	for _, dir := range stateDirs {
		if dir == path {
			return true
		}
	}
	return false
}
