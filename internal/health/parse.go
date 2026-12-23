package health

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// psLine is one container as compose ps reports it; onDemand is set by the poller, unread when inspect printed nothing.
type psLine struct {
	Service  string
	Name     string
	Image    string
	State    string
	Health   string
	ExitCode int
	Facts    Facts

	onDemand bool
	unread   bool
}

// Facts is what a container is, as opposed to how it is doing.
type Facts struct {
	// ImageID is the short ID, without the "sha256:" prefix.
	ImageID, ConfigHash, RestartPolicy string
	// Memory (bytes) and NanoCPUs are the limits; zero means none.
	Memory, NanoCPUs int64
	Networks         []string
}

const imageIDLen = 12

// listed is one container as listArgs reports it.
type listed struct {
	Image, WorkingDir, Service, Name string
}

// Docker container states (State.Status) the poller tells apart.
const (
	stateRunning = "running"
	stateExited  = "exited"
	stateDead    = "dead"
)

// parseList returns the listed container IDs in order and what the listing says about each.
func parseList(out []byte) ([]string, map[string]listed) {
	var ids []string
	listing := map[string]listed{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if f[0] == "" {
			continue
		}
		f = append(f, make([]string, max(len(listColumns)-len(f), 0))...)
		ids = append(ids, f[0])
		listing[f[0]] = listed{Image: f[1], WorkingDir: f[2], Service: f[3], Name: f[4]}
	}
	return ids, listing
}

// parseInspect groups lines by working_dir, gating Health and ExitCode like compose ps; a missing line stays unread, never stopped.
func parseInspect(out []byte, listing map[string]listed) (map[string][]psLine, error) {
	byDir := map[string][]psLine{}
	inspected := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != len(inspectColumns) {
			return nil, fmt.Errorf("docker inspect: want %d columns, got %d in %q", len(inspectColumns), len(f), line)
		}
		exitCode, err := strconv.Atoi(f[colExitCode])
		if err != nil {
			return nil, fmt.Errorf("docker inspect: exit code %q: %w", f[colExitCode], err)
		}
		facts, err := parseFacts(f)
		if err != nil {
			return nil, err
		}
		inspected[f[colID]] = true
		l := psLine{
			Service: f[colService],
			Name:    strings.TrimPrefix(f[colName], "/"),
			Image:   listing[f[colID]].Image,
			State:   f[colState],
			Facts:   facts,
		}
		switch l.State {
		case stateRunning:
			l.Health = f[colHealth]
		case stateExited, stateDead:
			l.ExitCode = exitCode
		}
		dir := filepath.Clean(f[colWorkingDir])
		byDir[dir] = append(byDir[dir], l)
	}
	for id, c := range listing {
		if !inspected[id] {
			dir := filepath.Clean(c.WorkingDir)
			byDir[dir] = append(byDir[dir], psLine{Service: c.Service, Name: c.Name, Image: c.Image, unread: true})
		}
	}
	for _, lines := range byDir {
		sort.SliceStable(lines, func(i, j int) bool { return lines[i].Name < lines[j].Name })
	}
	return byDir, nil
}

// parseFacts reads one inspect line's columns about what the container is.
func parseFacts(f []string) (Facts, error) {
	memory, err := strconv.ParseInt(f[colMemory], 10, 64)
	if err != nil {
		return Facts{}, fmt.Errorf("docker inspect: memory %q: %w", f[colMemory], err)
	}
	nanoCPUs, err := strconv.ParseInt(f[colNanoCPUs], 10, 64)
	if err != nil {
		return Facts{}, fmt.Errorf("docker inspect: nano cpus %q: %w", f[colNanoCPUs], err)
	}
	imageID := strings.TrimPrefix(f[colImageID], "sha256:")
	var networks []string
	for _, n := range strings.Split(f[colNetworks], ",") {
		if n != "" {
			networks = append(networks, n)
		}
	}
	slices.Sort(networks)
	return Facts{
		ImageID:       imageID[:min(len(imageID), imageIDLen)],
		ConfigHash:    f[colConfigHash],
		RestartPolicy: f[colRestartPolicy],
		Memory:        memory,
		NanoCPUs:      nanoCPUs,
		Networks:      networks,
	}, nil
}

// containersOf maps parsed lines to containers; an unread line says nothing about one.
func containersOf(lines []psLine) []Container {
	var containers []Container
	for _, l := range lines {
		if !l.unread {
			containers = append(containers, Container{Service: l.Service, Name: l.Name, Image: l.Image, State: l.State, Facts: l.Facts})
		}
	}
	return containers
}

// serviceStatus prefers Health; exit 0 is stopped, and an exited on-demand container is stopped whatever its code (skipper kills it).
func serviceStatus(l psLine) Status {
	if l.unread {
		return Unknown
	}
	switch l.Health {
	case string(Healthy):
		return Healthy
	case string(Unhealthy):
		return Unhealthy
	case string(Starting):
		return Starting
	}

	switch l.State {
	case stateRunning:
		return Healthy
	case "restarting", stateDead:
		return Unhealthy
	case "created", "starting":
		return Starting
	case stateExited, "removing":
		if l.ExitCode != 0 && !l.onDemand {
			return Unhealthy
		}
		return Stopped
	default:
		return Stopped
	}
}

// rollup precedence: any unread → unknown, then unhealthy, starting, healthy; otherwise stopped.
func rollup(lines []psLine) Status {
	if len(lines) == 0 {
		return Stopped
	}
	var anyUnhealthy, anyStarting, anyHealthy bool
	for _, l := range lines {
		switch serviceStatus(l) {
		case Unknown:
			return Unknown
		case Unhealthy:
			anyUnhealthy = true
		case Starting:
			anyStarting = true
		case Healthy:
			anyHealthy = true
		}
	}
	switch {
	case anyUnhealthy:
		return Unhealthy
	case anyStarting:
		return Starting
	case anyHealthy:
		return Healthy
	default:
		return Stopped
	}
}

// servicesOf maps parsed lines to the public per-service health for the UI panel.
func servicesOf(lines []psLine) []ServiceHealth {
	if len(lines) == 0 {
		return nil
	}
	svcs := make([]ServiceHealth, 0, len(lines))
	for _, l := range lines {
		svcs = append(svcs, ServiceHealth{Name: l.Service, Image: l.Image, State: l.State, Health: l.Health, Status: serviceStatus(l), OnDemand: l.onDemand})
	}
	return svcs
}
