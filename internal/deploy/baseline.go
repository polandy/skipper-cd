// The deviation baseline: what each service ran when skipper last applied its stack.

package deploy

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/health"
)

// ServiceBaseline is what one service ran when skipper last applied the stack.
type ServiceBaseline struct {
	Image         string   `yaml:"image,omitempty"`
	ImageID       string   `yaml:"image_id,omitempty"`
	ConfigHash    string   `yaml:"config_hash,omitempty"`
	Containers    int      `yaml:"containers"`
	Exited        bool     `yaml:"exited,omitempty"`
	RestartPolicy string   `yaml:"restart_policy,omitempty"`
	Memory        int64    `yaml:"memory,omitempty"`
	NanoCPUs      int64    `yaml:"nano_cpus,omitempty"`
	Networks      []string `yaml:"networks,omitempty"`
}

type stackBaseline struct {
	RecordedAt time.Time                  `yaml:"recorded_at"`
	Services   map[string]ServiceBaseline `yaml:"services"`
}

// Baseline is the out-of-run view; Partial means only Image and ImageID are known.
type Baseline struct {
	RecordedAt time.Time
	Partial    bool
	Services   map[string]ServiceBaseline
}

// containerExited is the `ps` state of a stopped container.
const containerExited = "exited"

// readBaseline reads what the applied stack runs; nil when unavailable, so it never fails a deploy.
func (d *Deployer) readBaseline(ctx context.Context, run stackRun) map[string]ServiceBaseline {
	if d.outputter == nil {
		return nil
	}
	services, err := d.inspectServices(ctx, run)
	if err != nil {
		slog.Warn("could not read the applied containers, the deviation baseline keeps its last value",
			"stack", run.stack.Name, "err", err)
		return nil
	}
	return services
}

// inspectServices groups the stack's containers by service; the first one by name stands for the service.
func (d *Deployer) inspectServices(ctx context.Context, run stackRun) (map[string]ServiceBaseline, error) {
	lines, err := composeJSONRead[containerLine](ctx, d, run, "ps", "--format", "json", "--all")
	if err != nil {
		return nil, err
	}
	lines = slices.DeleteFunc(lines, func(l containerLine) bool { return l.Service == "" || l.isOneOff() })
	ids := make([]string, len(lines))
	for i, l := range lines {
		ids[i] = l.ID
	}
	containers, err := health.Inspect(ctx, d.outputter, ids)
	if err != nil {
		return nil, err
	}
	facts := make(map[string]health.Facts, len(containers))
	for _, c := range containers {
		facts[c.Name] = c.Facts
	}

	slices.SortFunc(lines, func(a, b containerLine) int { return cmp.Compare(a.Name, b.Name) })
	services := map[string]ServiceBaseline{}
	for _, l := range lines {
		f, ok := facts[l.Name]
		if !ok {
			return nil, fmt.Errorf("docker inspect did not report container %s", l.Name)
		}
		s, seen := services[l.Service]
		if !seen {
			s = ServiceBaseline{
				Image: l.Image, ImageID: f.ImageID, ConfigHash: f.ConfigHash, Exited: true,
				RestartPolicy: f.RestartPolicy, Memory: f.Memory, NanoCPUs: f.NanoCPUs, Networks: f.Networks,
			}
		}
		s.Containers++
		s.Exited = s.Exited && l.State == containerExited
		services[l.Service] = s
	}
	return services, nil
}

// recordBaseline stores what a stack runs; an empty map is a failed read, so the previous record stays.
func (s *persistedState) recordBaseline(stack string, services map[string]ServiceBaseline, at time.Time) {
	if len(services) == 0 {
		return
	}
	if s.Baselines == nil {
		s.Baselines = map[string]stackBaseline{}
	}
	s.Baselines[stack] = stackBaseline{RecordedAt: at, Services: services}
}

// dropBaseline removes a stack's record: what runs is not what skipper recorded.
func (s *persistedState) dropBaseline(stack string) {
	delete(s.Baselines, stack)
}

// mayRunFailedVersion reports a stack whose running images may still name the version before a failed one.
func (s *persistedState) mayRunFailedVersion(stack string) bool {
	_, uncertain := s.PossiblyRunning[stack]
	return uncertain || s.Unrestored[stack]
}

// failedVersionMayBeLeft is mayRunFailedVersion without a stack a restore brought back to its base commit.
func (s *persistedState) failedVersionMayBeLeft(stack string) bool {
	return s.Unrestored[stack] || s.mayRunAnotherVersion(stack, s.baseCommitFor(stack))
}

// baselinesView returns a copy of every baseline, partial from the running images where none is recorded and they still hold; never nil.
func (s *persistedState) baselinesView() map[string]Baseline {
	out := make(map[string]Baseline, len(s.Baselines))
	for stack, images := range s.RunningImages {
		if s.mayRunFailedVersion(stack) {
			continue
		}
		services := make(map[string]ServiceBaseline, len(images))
		for name, ref := range images {
			services[name] = partialBaseline(ref)
		}
		out[stack] = Baseline{Partial: true, Services: services}
	}
	for stack, b := range s.Baselines {
		out[stack] = Baseline{RecordedAt: b.RecordedAt, Services: cloneServices(b.Services)}
	}
	return out
}

// publishBaselines publishes the view for readers outside a run.
func (d *Deployer) publishBaselines(state *persistedState) {
	baselines := state.baselinesView()
	d.baselinesNow.Store(&baselines)
}

// partialBaseline splits a running image `<ref>@<short id>`; any other form is only an image.
func partialBaseline(running string) ServiceBaseline {
	if at := strings.LastIndex(running, "@"); at >= 0 {
		if id := running[at+1:]; len(id) == runningImageIDLen && strings.Trim(id, "0123456789abcdef") == "" {
			return ServiceBaseline{Image: running[:at], ImageID: id}
		}
	}
	return ServiceBaseline{Image: running}
}

func cloneServices(services map[string]ServiceBaseline) map[string]ServiceBaseline {
	out := maps.Clone(services)
	for name, s := range out {
		s.Networks = slices.Clone(s.Networks)
		out[name] = s
	}
	return out
}
