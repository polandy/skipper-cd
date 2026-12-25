// Package orphans detects running compose projects the stack set no longer accounts for (ADR-0036).
package orphans

import (
	"path/filepath"
	"regexp"
	"slices"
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
	MixedDirs  bool // containers disagree on working_dir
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
	// NameShared marks a project name that `compose -p` would not limit to this orphan.
	NameShared bool `json:"name_shared,omitempty"`
}

// Snapshot is the full orphan-detection result published to the UI.
type Snapshot struct {
	Orphans []Orphan `json:"orphans"`
}

// Managed is the expected set; matching is by working_dir, project names only tell MovedDirs leftovers apart.
type Managed struct {
	// RepoDir is the repo clone; orphan paths under it are shown relative to it.
	RepoDir string
	// BaseDir is stacks_base_dir; an unmatched project under it is a former stack.
	BaseDir string
	// ActiveDirs holds each active stack's project dir — a match is managed.
	ActiveDirs map[string]bool
	// DisabledDirs holds every dir of the stacks still in the repo that are disabled or broken, which count as managed.
	DisabledDirs map[string]bool
	// StateDirs maps recorded stack name to its last project dir, catching orphans outside BaseDir.
	StateDirs map[string]string
	// MovedDirs maps an active stack's repo dir to its differing project dir.
	MovedDirs map[string]string
}

// Classify returns orphaned and unmanaged projects plus stale state-only orphans, sorted by name.
func Classify(projects []Project, m Managed) Snapshot {
	running := make(map[string]bool, len(projects))
	namesIn := map[string][]string{}
	for _, p := range projects {
		namesIn[p.WorkingDir] = append(namesIn[p.WorkingDir], p.Name)
	}
	managed := managedNames(m.ActiveDirs, m.DisabledDirs)
	orphans := []Orphan{} // never nil: null on the wire means "not detected yet"
	for _, p := range projects {
		running[p.WorkingDir] = true
		if m.ActiveDirs[p.WorkingDir] || m.DisabledDirs[p.WorkingDir] {
			continue // managed — active or parked row
		}
		// Compose keeps the old label on containers it does not recreate, so only another project makes these leftovers.
		if dir, moved := m.MovedDirs[p.WorkingDir]; moved && !slices.ContainsFunc(namesIn[dir], func(n string) bool { return n != p.Name }) {
			continue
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
			NameShared: p.MixedDirs || managed[p.Name],
		}
		if formerly {
			o.Class = Orphaned
			o.Prunable = true
		}
		orphans = append(orphans, o)
	}

	for name, dir := range m.StateDirs {
		_, moved := m.MovedDirs[dir]
		if m.ActiveDirs[dir] || m.DisabledDirs[dir] || moved || running[dir] {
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

// managedNames holds the project names compose derives from the managed stacks' dirs.
func managedNames(dirSets ...map[string]bool) map[string]bool {
	names := map[string]bool{}
	for _, dirs := range dirSets {
		for dir := range dirs {
			name := notInProjectName.ReplaceAllString(strings.ToLower(filepath.Base(dir)), "")
			names[strings.TrimLeft(name, "_-")] = true
		}
	}
	return names
}

// notInProjectName matches what compose strips from a dir name to form a project name.
var notInProjectName = regexp.MustCompile(`[^a-z0-9_-]`)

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
