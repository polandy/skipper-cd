// Package deviation tells whether a stack's containers are the ones skipper last applied (ADR-0079).
package deviation

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind names what differs about a service.
type Kind string

// The kinds, one per way a service can differ.
const (
	KindImage    Kind = "image"
	KindBuild    Kind = "build"
	KindSettings Kind = "settings"
	KindLimits   Kind = "limits"
	KindNetworks Kind = "networks"
	KindMissing  Kind = "missing"
	KindExtra    Kind = "extra"
	KindCount    Kind = "count"
)

// Item is one difference of one service.
type Item struct {
	Service  string `json:"service" yaml:"service"`
	Kind     Kind   `json:"kind" yaml:"kind"`
	Deployed string `json:"deployed,omitempty" yaml:"deployed,omitempty"`
	Running  string `json:"running,omitempty" yaml:"running,omitempty"`
	// Stays marks a difference the next deploy does not put back (changed in place).
	Stays bool `json:"stays,omitempty" yaml:"stays,omitempty"`
}

// Deviation is a stack's published differences and when the first of them was confirmed.
type Deviation struct {
	Since time.Time `json:"since" yaml:"since"`
	Items []Item    `json:"items" yaml:"items"`
	// RecordedAt is that of the baseline compared against, so a restart still sees a later apply.
	RecordedAt time.Time `json:"-" yaml:"recorded_at,omitempty"`
}

// Service is what one service ran when its stack was last applied.
type Service struct {
	Image, ImageID, ConfigHash, RestartPolicy string
	Containers                                int
	Exited                                    bool
	Memory, NanoCPUs                          int64
	Networks                                  []string
}

// Container is one container of a poll.
type Container struct {
	Service, Name, Image, ImageID, ConfigHash, State, RestartPolicy string
	Memory, NanoCPUs                                                int64
	Networks                                                        []string
}

// Baseline is a stack's recorded services; Partial means only Image and ImageID are known.
type Baseline struct {
	Partial  bool
	Services map[string]Service
}

const (
	stateRunning    = "running"
	noRestartPolicy = "no"
	unlimited       = "unlimited"
	noNetworks      = "none"
	nanoPerCPU      = 1e9
	buildSeparator  = ", build "
)

// AnyRunning reports whether there is anything to compare: a stopped stack is no proof either way.
func AnyRunning(containers []Container) bool {
	return slices.ContainsFunc(containers, func(c Container) bool { return c.State == stateRunning })
}

// Compare lists how running differs from base, by service name; nil for an empty baseline or a stack with no running container.
func Compare(base Baseline, running []Container, onDemand []string) []Item {
	if len(base.Services) == 0 || !AnyRunning(running) {
		return nil
	}
	byService := map[string][]Container{}
	for _, c := range running {
		byService[c.Service] = append(byService[c.Service], c)
	}
	names := slices.Collect(maps.Keys(base.Services))
	for name := range byService {
		if _, ok := base.Services[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	var items []Item
	for _, name := range names {
		containers := byService[name]
		slices.SortFunc(containers, func(a, b Container) int { return strings.Compare(a.Name, b.Name) })
		want, recorded := base.Services[name]
		switch {
		case !base.Partial && !recorded:
			items = append(items, Item{Service: name, Kind: KindExtra, Running: containers[0].Image})
		case !base.Partial && len(containers) == 0:
			if !want.Exited && !slices.Contains(onDemand, name) {
				items = append(items, Item{Service: name, Kind: KindMissing, Deployed: want.Image})
			}
		case recorded:
			items = append(items, compareService(name, want, containers, base.Partial, slices.Contains(onDemand, name))...)
		}
	}
	return items
}

// compareService compares a service that is in the baseline; containers are sorted by name.
func compareService(name string, want Service, containers []Container, partial, onDemand bool) []Item {
	var items []Item
	// first adds the item of the first container that differs.
	first := func(diff func(Container) (Item, bool)) {
		for _, c := range containers {
			if item, ok := diff(c); ok {
				item.Service = name
				items = append(items, item)
				return
			}
		}
	}
	if !partial && len(containers) != want.Containers && !want.Exited && !onDemand {
		items = append(items, Item{
			Service: name, Kind: KindCount,
			Deployed: containersText(want.Containers), Running: containersText(len(containers)),
		})
	}
	first(func(c Container) (Item, bool) {
		return Item{Kind: KindImage, Deployed: want.Image, Running: c.Image},
			otherImage(want, c) && c.Image != want.Image
	})
	first(func(c Container) (Item, bool) {
		return Item{
			Kind:     KindBuild,
			Deployed: want.Image + buildSeparator + want.ImageID,
			Running:  c.Image + buildSeparator + c.ImageID,
		}, otherImage(want, c) && c.Image == want.Image
	})
	if partial {
		return items
	}
	first(func(c Container) (Item, bool) {
		return Item{Kind: KindSettings}, want.ConfigHash != "" && c.ConfigHash != want.ConfigHash
	})
	first(func(c Container) (Item, bool) {
		differs := restartPolicy(c.RestartPolicy) != restartPolicy(want.RestartPolicy) ||
			c.Memory != want.Memory || c.NanoCPUs != want.NanoCPUs
		return Item{
			Kind: KindLimits, Stays: true,
			Deployed: limitsText(want.RestartPolicy, want.Memory, want.NanoCPUs),
			Running:  limitsText(c.RestartPolicy, c.Memory, c.NanoCPUs),
		}, differs
	})
	first(func(c Container) (Item, bool) {
		deployed, running := networksText(want.Networks), networksText(c.Networks)
		return Item{Kind: KindNetworks, Stays: true, Deployed: deployed, Running: running}, deployed != running
	})
	return items
}

// otherImage needs both ids: a partial baseline of a digest-pinned image has none.
func otherImage(want Service, c Container) bool {
	return want.ImageID != "" && c.ImageID != "" && c.ImageID != want.ImageID
}

func containersText(n int) string {
	if n == 1 {
		return "1 container"
	}
	return fmt.Sprintf("%d containers", n)
}

func restartPolicy(p string) string {
	if p == "" {
		return noRestartPolicy
	}
	return p
}

func limitsText(policy string, memory, nanoCPUs int64) string {
	mem, cpus := unlimited, unlimited
	if memory != 0 {
		mem = strconv.FormatInt(memory, 10)
	}
	if nanoCPUs != 0 {
		cpus = strconv.FormatFloat(float64(nanoCPUs)/nanoPerCPU, 'f', -1, 64)
	}
	return fmt.Sprintf("restart %s, memory %s, cpus %s", restartPolicy(policy), mem, cpus)
}

func networksText(networks []string) string {
	if len(networks) == 0 {
		return noNetworks
	}
	sorted := slices.Sorted(slices.Values(networks))
	return strings.Join(sorted, ", ")
}

// Sentence is the one wording of an item, for the log and notifications.
func (i Item) Sentence() string {
	svc := `"` + i.Service + `"`
	switch i.Kind {
	case KindImage, KindCount:
		return fmt.Sprintf("%s runs %s, skipper deployed %s.", svc, i.Running, i.Deployed)
	case KindBuild:
		image, _, _ := strings.Cut(i.Running, buildSeparator)
		return fmt.Sprintf("%s runs another build of %s.", svc, image)
	case KindSettings:
		return svc + " runs with other settings than deployed."
	case KindLimits:
		return fmt.Sprintf("%s: limits changed (%s; deployed: %s).", svc, i.Running, i.Deployed)
	case KindNetworks:
		return fmt.Sprintf("%s: networks changed (%s; deployed: %s).", svc, i.Running, i.Deployed)
	case KindMissing:
		return fmt.Sprintf("%s has no container, skipper deployed %s.", svc, i.Deployed)
	case KindExtra:
		return fmt.Sprintf("%s runs %s, but skipper did not deploy it.", svc, i.Running)
	default:
		// A kind from a newer state file.
		return svc + " differs from what skipper deployed."
	}
}
