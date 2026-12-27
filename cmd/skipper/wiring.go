package main

import (
	"io"
	"log/slog"
	"path/filepath"
	"slices"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/healthwatch"
	"github.com/polandy/skipper-cd/internal/logbuf"
	"github.com/polandy/skipper-cd/internal/orphans"
	"github.com/polandy/skipper-cd/internal/redact"
	"github.com/polandy/skipper-cd/internal/selfheal"
)

// deployerRef breaks the construction cycle around the deployer; get panics before set.
type deployerRef struct{ d *deploy.Deployer }

func (r *deployerRef) set(d *deploy.Deployer) { r.d = d }

func (r *deployerRef) get() *deploy.Deployer {
	if r.d == nil {
		panic("deployer used before wiring completed")
	}
	return r.d
}

// stackViews reads the effective stack set: the static list or, in discovery mode, the last discovered set.
type stackViews struct {
	cfg      *config.Config
	deployer *deployerRef
}

func (v stackViews) effective() []config.Stack {
	if v.cfg.StackDiscovery {
		return v.deployer.get().CurrentStacks()
	}
	return v.cfg.Stacks
}

// discoveryPending reports that discovery has not named a stack yet.
func (v stackViews) discoveryPending() bool {
	return v.cfg.StackDiscovery && len(v.deployer.get().CurrentDiscoveredStacks()) == 0
}

// misconfigured reports whether a stack outside the effective set is in the repo and not disabled, so its entry failed its checks.
func (v stackViews) misconfigured(name string) bool {
	d := v.deployer.get()
	return slices.Contains(d.CurrentDiscoveredStacks(), name) && !slices.Contains(d.CurrentDisabledStacks(), name)
}

// managed builds the expected set for orphan detection (ADR-0036).
func (v stackViews) managed() orphans.Managed {
	m := orphans.Managed{
		RepoDir:      v.cfg.RepoDir,
		BaseDir:      v.cfg.StacksBaseDir,
		ActiveDirs:   map[string]bool{},
		DisabledDirs: map[string]bool{},
		StateDirs:    v.deployer.get().CurrentProjectDirs(),
		MovedDirs:    map[string]string{},
	}
	active := map[string]bool{}
	for _, s := range v.effective() {
		active[s.Name] = true
		// Cleaned like compose cleans the working_dir label.
		dir := filepath.Clean(stackProjectDir(v.cfg, s))
		m.ActiveDirs[dir] = true
	}
	for name, dir := range m.StateDirs {
		m.StateDirs[name] = filepath.Clean(dir)
	}
	// claims lists, per dir, the stacks in the repo whose containers may run there.
	claims := map[string][]string{}
	claim := func(dir, name string) {
		if dir != "" {
			claims[dir] = append(claims[dir], name)
		}
	}
	for _, s := range v.effective() {
		claim(filepath.Clean(stackProjectDir(v.cfg, s)), s.Name)
		claim(m.StateDirs[s.Name], s.Name)
	}
	// A discovered directory that is disabled or fails its entry checks is paused or broken, not gone.
	for _, name := range v.deployer.get().CurrentDiscoveredStacks() {
		if active[name] {
			continue
		}
		dirs := append(v.inactiveProjectDirs(name, m.StateDirs), filepath.Join(v.cfg.StacksBaseDir, name))
		for _, dir := range dirs {
			m.DisabledDirs[filepath.Clean(dir)] = true
			claim(filepath.Clean(dir), name)
		}
	}
	for _, s := range v.effective() {
		repoDir := filepath.Join(v.cfg.StacksBaseDir, s.Name)
		dir := filepath.Clean(stackProjectDir(v.cfg, s))
		switch {
		case repoDir == dir:
		case slices.ContainsFunc(claims[dir], func(name string) bool { return name != s.Name }):
			// The other project there may be that stack's, so it proves no leftover.
			m.DisabledDirs[repoDir] = true
		default:
			m.MovedDirs[repoDir] = dir
		}
	}
	return m
}

// inactiveProjectDirs returns where an inactive stack's containers may run besides its repo dir: configured and last recorded.
func (v stackViews) inactiveProjectDirs(name string, recorded map[string]string) []string {
	var dirs []string
	if entry, ok := v.cfg.StackByName(name); ok && entry.ProjectDirectory != "" {
		dirs = append(dirs, entry.ProjectDirectory)
	} else if v.cfg.ProjectDirectoryBase != "" {
		dirs = append(dirs, filepath.Join(v.cfg.ProjectDirectoryBase, name))
	}
	if dir := recorded[name]; dir != "" {
		dirs = append(dirs, dir)
	}
	return dirs
}

// appLinkDirs maps each active stack to its project dir for app-link detection.
func (v stackViews) appLinkDirs() map[string]string {
	stacks := v.effective()
	m := make(map[string]string, len(stacks))
	for _, s := range stacks {
		m[s.Name] = stackProjectDir(v.cfg, s)
	}
	return m
}

// order returns the effective stack names in DeployAllStacks order.
func (v stackViews) order() []string { return deploy.RunOrder(v.cfg, v.effective()) }

// setupLogging installs the slog handler, tees into the /api/logs ring with the UI on, and logs config warnings first.
func setupLogging(cfg *config.Config, out io.Writer, secrets *redact.Secrets) (*logbuf.Log, command.LineSink) {
	var logRing *logbuf.Log
	logHandler := newLogHandler(cfg.LogFormat, out)
	if *cfg.UIEnabled {
		logRing = logbuf.New(logbuf.DefaultCapacity)
		logRing.RedactWith(secrets.Text)
		logHandler = logbuf.NewHandler(logHandler, logRing)
	}
	slog.SetDefault(slog.New(logHandler))

	for _, w := range cfg.Warnings {
		slog.Warn("config warning", "msg", w)
	}

	// A typed-nil *logbuf.Log would defeat the runner's sink != nil check.
	var sink command.LineSink
	if logRing != nil {
		sink = logRing
	}
	return logRing, sink
}

// buildEventFanout composes the deploy-event sink, skipping nil consumers; nil when none remain.
func buildEventFanout(sinks ...func(events.DeployEvent)) func(events.DeployEvent) {
	active := make([]func(events.DeployEvent), 0, len(sinks))
	for _, s := range sinks {
		if s != nil {
			active = append(active, s)
		}
	}
	if len(active) == 0 {
		return nil
	}
	return func(e events.DeployEvent) {
		for _, s := range active {
			s(e)
		}
	}
}

// recordThenPublish stores first, so a snapshot taken after a row is visible counts it.
func recordThenPublish(record, publish func(events.DeployEvent)) func(events.DeployEvent) {
	return buildEventFanout(record, publish)
}

// selfHealResetSink resets a stack's self-heal breaker when a git deploy of it starts (ADR-0029).
func selfHealResetSink(engine *selfheal.Engine) func(events.DeployEvent) {
	if engine == nil {
		return nil
	}
	return func(e events.DeployEvent) {
		if e.Status == events.StatusDeploying {
			engine.Reset(e.Stack)
		}
	}
}

// healthWatchSink feeds deploy events to the watchdog for commit attribution; nil when it is off.
func healthWatchSink(w *healthwatch.Watcher) func(events.DeployEvent) {
	if w == nil {
		return nil
	}
	return w.ObserveDeploy
}
