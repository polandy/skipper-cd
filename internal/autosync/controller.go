// Package autosync resolves per-stack autosync from config and non-persistent UI overrides, and queues deferred deploys.
package autosync

import (
	"maps"
	"sync"
)

// Controller resolves autosync per stack: stack beats global, UI override beats config. Use NewController.
type Controller struct {
	mu sync.RWMutex

	globalConfig *bool            // config-as-code global default; nil = on
	stackConfig  map[string]*bool // per-stack config value; nil/absent = inherit

	globalOverride *bool            // UI override; nil = none
	stackOverride  map[string]*bool // per-stack UI override; absent = none

	version uint64 // bumped by every mutation; stamped into Snapshot
}

// NewController builds a Controller; a nil or absent stackConfig entry inherits global.
func NewController(globalConfig *bool, stackConfig map[string]*bool) *Controller {
	sc := make(map[string]*bool, len(stackConfig))
	maps.Copy(sc, stackConfig)
	return &Controller{
		globalConfig:  globalConfig,
		stackConfig:   sc,
		stackOverride: make(map[string]*bool),
	}
}

// Effective reports whether autosync is currently on for the stack.
func (c *Controller) Effective(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.effectiveLocked(name)
}

func (c *Controller) effectiveLocked(name string) bool {
	if ov, ok := c.stackOverride[name]; ok {
		return *ov
	}
	if cv := c.stackConfig[name]; cv != nil {
		return *cv
	}
	return c.globalEffectiveLocked()
}

func (c *Controller) globalEffectiveLocked() bool {
	if c.globalOverride != nil {
		return *c.globalOverride
	}
	if c.globalConfig != nil {
		return *c.globalConfig
	}
	return true
}

// baselineLocked is the stack's state without its UI override (ADR-0019).
func (c *Controller) baselineLocked(name string) bool {
	if cv := c.stackConfig[name]; cv != nil {
		return *cv
	}
	return c.globalEffectiveLocked()
}

// GlobalEffective reports the effective global autosync state.
func (c *Controller) GlobalEffective() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.globalEffectiveLocked()
}

// Reason is "stack" or "global" for the scope causing a pause, "" when autosync is on.
func (c *Controller) Reason(name string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.effectiveLocked(name) {
		return ""
	}
	if c.stackScopeSetLocked(name) {
		return "stack"
	}
	return "global"
}

func (c *Controller) stackScopeSetLocked(name string) bool {
	if _, ok := c.stackOverride[name]; ok {
		return true
	}
	return c.stackConfig[name] != nil
}

// SetGlobal sets or clears the global UI override, collapsing stack overrides that now match their baseline (ADR-0019).
func (c *Controller) SetGlobal(v *bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version++
	c.globalOverride = v
	for name, ov := range c.stackOverride {
		if ov != nil && *ov == c.baselineLocked(name) {
			delete(c.stackOverride, name)
		}
	}
}

// SetStack sets or clears a stack's UI override; one equal to the baseline collapses to inherit (ADR-0019).
func (c *Controller) SetStack(name string, v *bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version++
	if v == nil || *v == c.baselineLocked(name) {
		delete(c.stackOverride, name)
		return
	}
	c.stackOverride[name] = v
}

// StackState is the per-stack autosync state in an API snapshot.
type StackState struct {
	Name       string `json:"name"`
	Effective  bool   `json:"effective"`
	Config     *bool  `json:"config"`     // config-as-code value; null = inherit
	Overridden bool   `json:"overridden"` // a UI override is in force
}

// Snapshot is the autosync state served at GET /api/autosync.
type Snapshot struct {
	// Version advances on every mutation so a consumer can drop stale payloads.
	Version          uint64       `json:"version"`
	Global           bool         `json:"global"`
	GlobalConfig     *bool        `json:"global_config"`
	GlobalOverridden bool         `json:"global_overridden"`
	Stacks           []StackState `json:"stacks"`
}

// Snapshot returns the current state for the given stacks, in the given order.
func (c *Controller) Snapshot(order []string) Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s := Snapshot{
		Version:          c.version,
		Global:           c.globalEffectiveLocked(),
		GlobalConfig:     c.globalConfig,
		GlobalOverridden: c.globalOverride != nil,
		Stacks:           make([]StackState, 0, len(order)),
	}
	for _, name := range order {
		_, overridden := c.stackOverride[name]
		s.Stacks = append(s.Stacks, StackState{
			Name:       name,
			Effective:  c.effectiveLocked(name),
			Config:     c.stackConfig[name],
			Overridden: overridden,
		})
	}
	return s
}
