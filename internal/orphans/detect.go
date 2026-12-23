package orphans

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
)

// Outputter runs a command and returns its captured stdout.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

// Identity is working_dir, stable across a rollback's /tmp file; Status stays last as free text.
var psColumns = []string{
	`{{.Label "com.docker.compose.project"}}`,
	`{{.Label "com.docker.compose.project.working_dir"}}`,
	`{{.Label "com.docker.compose.project.config_files"}}`,
	`{{.Names}}`,
	`{{.Label "com.docker.compose.service"}}`,
	`{{.Image}}`,
	`{{.State}}`,
	`{{.Status}}`,
	`{{.Ports}}`,
}

// psArgs lists every compose-managed container, one line each.
var psArgs = []string{
	"ps", "-a",
	"--filter", "label=com.docker.compose.project",
	"--format", strings.Join(psColumns, "\t"),
}

// External volumes carry no project label and are skipped.
var volumeArgs = []string{
	"volume", "ls",
	"--format", `{{.Label "com.docker.compose.project"}}` + "\t" + `{{.Name}}`,
}

// Config wires a Detector; Managed is read fresh per detection, Publish is optional.
type Config struct {
	Outputter Outputter
	Managed   func() Managed
	Publish   func(Snapshot)
}

// Detector finds compose projects the managed set does not account for; the caller drives Detect.
type Detector struct {
	out     Outputter
	managed func() Managed
	publish func(Snapshot)
	last    atomic.Pointer[Snapshot]
}

// New builds a Detector from cfg.
func New(cfg Config) *Detector {
	return &Detector{out: cfg.Outputter, managed: cfg.Managed, publish: cfg.Publish}
}

// Detect classifies running projects and publishes the result; a docker failure keeps the last snapshot.
func (d *Detector) Detect(ctx context.Context) Snapshot {
	out, err := d.out.Output(ctx, "", "docker", psArgs...)
	if err != nil {
		slog.Warn("orphan detection skipped: could not list compose projects", "err", err)
		return d.Current()
	}
	projects := parseProjects(out)

	// Volumes are best-effort — a failure just omits them, never blocks detection.
	if volsOut, verr := d.out.Output(ctx, "", "docker", volumeArgs...); verr != nil {
		slog.Warn("orphan detection: could not list volumes", "err", verr)
	} else {
		attachVolumes(projects, parseVolumes(volsOut))
	}

	snap := Classify(projects, d.managed())
	d.last.Store(&snap)
	if d.publish != nil {
		d.publish(snap)
	}
	return snap
}

// Current returns the most recent snapshot; safe for concurrent use.
func (d *Detector) Current() Snapshot {
	if s := d.last.Load(); s != nil {
		return *s
	}
	return Snapshot{}
}

// parseProjects folds ps lines into one Project per compose project, skipping unlabelled lines.
func parseProjects(out []byte) []Project {
	byName := map[string]*Project{}
	var order []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.SplitN(line, "\t", len(psColumns))
		if f[0] == "" {
			continue
		}
		name, dir := f[0], field(f, 1)
		p, ok := byName[name]
		if !ok {
			p = &Project{Name: name}
			byName[name] = p
			order = append(order, name)
		} else if dir != p.WorkingDir {
			p.MixedDirs = true
		}
		if p.WorkingDir == "" {
			p.WorkingDir = dir
		}
		if p.ConfigFile == "" {
			p.ConfigFile = field(f, 2)
		}
		p.Containers = append(p.Containers, Container{
			Name:    field(f, 3),
			Service: field(f, 4),
			Image:   field(f, 5),
			State:   field(f, 6),
			Status:  field(f, 7),
			Ports:   field(f, 8),
		})
	}
	projects := make([]Project, 0, len(order))
	for _, name := range order {
		projects = append(projects, *byName[name])
	}
	return projects
}

// field returns column i, or "" for an older docker that emits fewer columns.
func field(f []string, i int) string {
	if i < len(f) {
		return f[i]
	}
	return ""
}

// parseVolumes maps project to volume names, skipping unlabelled volumes.
func parseVolumes(out []byte) map[string][]string {
	byProject := map[string][]string{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		project, vol, _ := strings.Cut(line, "\t")
		if project == "" || vol == "" {
			continue
		}
		byProject[project] = append(byProject[project], vol)
	}
	return byProject
}

// attachVolumes fills each project's Volumes from the project→volumes map.
func attachVolumes(projects []Project, vols map[string][]string) {
	for i := range projects {
		projects[i].Volumes = vols[projects[i].Name]
	}
}
