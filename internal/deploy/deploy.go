// Package deploy applies docker compose stacks whose tracked files changed since the last deployment.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/polandy/skipper-cd/internal/autosync"
	"github.com/polandy/skipper-cd/internal/compose"
	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/redact"
)

// CommitReader reads git commits for diffs and for the old compose file on rollback.
type CommitReader interface {
	HeadCommitSHA(ctx context.Context) (string, error)
	DiffSinceCommit(ctx context.Context, fromSHA, filePath string) (string, error)
	CommitsSinceCommit(ctx context.Context, fromSHA string, filePaths []string) ([]events.CommitInfo, error)
	// FileAtCommit follows symlinks; one that leads to a file Git does not hold is an unheldLink error.
	FileAtCommit(ctx context.Context, commitSHA, filePath string) ([]byte, error)
	// FilesAtCommit returns those of the paths that exist at the commit, so "absent" is not mistaken for a git failure; linked directories as in FileAtCommit.
	FilesAtCommit(ctx context.Context, commitSHA string, filePaths []string) ([]string, error)
	// DirAtCommit returns the directory the commit reaches dir's files in; a link out of Git is an unheldLink error.
	DirAtCommit(ctx context.Context, commitSHA, dir string) (string, error)
}

// RepoSyncer syncs the clone so sync and deploy run under one lock.
type RepoSyncer interface {
	Sync(ctx context.Context) error
}

// Outputter runs a command and returns its stdout, for the compose status reads and the nixos phase.
type Outputter interface {
	Output(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
	// OutputEnv runs with env replacing the process environment; compose reads need the stack env (Invariant 6).
	OutputEnv(ctx context.Context, dir string, env []string, name string, args ...string) ([]byte, error)
}

// Config wires a Deployer; Runner is required, every nil/zero field disables its feature.
type Config struct {
	// Runner executes docker/git/nixos commands; tests inject a fake.
	Runner Runner

	// Outputter feeds rollout's `docker compose ps` reads; nil disables rollout.
	Outputter Outputter

	// CommitReader enables diff logging and rollback; nil disables both.
	CommitReader CommitReader

	// Syncer syncs the clone in SyncAndDeployAll; nil when calling DeployAllStacks directly.
	Syncer RepoSyncer

	// ProjectDirSyncer fast-forwards the project_directory checkout once per run (ADR-0060); nil disables it.
	ProjectDirSyncer ProjectDirSyncer

	// RepoDir is the clone; diffs skip files outside it and event paths are relative to it.
	RepoDir string

	// StateDir holds state.yaml; "" uses /var/lib/skipper.
	StateDir string

	// ShutdownCtx abandons the wait for an in-flight nixos-rebuild on shutdown, so a self-restarting switch cannot deadlock (ADR-0014); nil never abandons.
	ShutdownCtx context.Context

	// Secrets collects the run's secret env values and masks them out of every event (ADR-0070).
	Secrets *redact.Secrets

	// EventSink receives every deploy status change; nil disables events.
	EventSink func(events.DeployEvent)

	// StartEventID seeds the event ID counter (e.g. from persisted history).
	StartEventID int64

	// Autosync and Queue: a nil Autosync means always on, a nil Queue disables pending tracking.
	Autosync *autosync.Controller
	Queue    *autosync.Queue

	// PostRunHook runs at the end of every completed run, after state is saved.
	PostRunHook func()

	// RunEndHook runs when a run ends by any path, including an abort PostRunHook never sees.
	RunEndHook func()

	// SyncSink receives each run's sync outcome: "" on success, else the masked cause; nil disables it.
	SyncSink func(failure string)

	// StackSetSink runs once discovery resolved the stack set, before any deploy, so the roster is not empty for the whole first run; nil disables it.
	StackSetSink func()

	// RunPlanSink receives the run plan as each stack begins and an empty plan at the end; nil skips planning.
	RunPlanSink func(RunPlan)

	// HookRunSink receives the executing deploy hook, the zero value when a phase ends (ADR-0038); nil disables it.
	HookRunSink func(HookRun)

	// RolloutRunSink receives the service a rollout is cutting over, the zero value at the end; nil disables it.
	RolloutRunSink func(RolloutRun)

	// LastOutcome returns a stack's newest terminal outcome and its event ID (0 once evicted), so a success can mark a rollback retry; nil disables that.
	LastOutcome func(stack string) (status events.Status, eventID int64, ok bool)

	// Timing and probe seams: zero values use production defaults; tests set small ones for deterministic waits.

	// ProbeClient issues deploy_health_check URL probes (ADR-0022); nil uses an http.Client.
	ProbeClient HTTPDoer

	// ProbeInterval is the pause between probe attempts; 0 uses 2s.
	ProbeInterval time.Duration

	// RolloutPollInterval is the pause between `docker compose ps` polls for a canary or gated deploy; 0 uses 2s.
	RolloutPollInterval time.Duration

	// RolloutTimeoutOverride forces the canary health deadline; 0 derives it from config.
	RolloutTimeoutOverride time.Duration

	// RolloutDrainOverride forces the wait before draining the old container; 0 uses rollout.drain_seconds.
	RolloutDrainOverride time.Duration

	// SyncRetryDelay is the base git sync backoff (ADR-0058); 0 uses defaultSyncRetryDelay.
	SyncRetryDelay time.Duration

	// Now is the clock for the pre-start failure backoff (ADR-0064); nil uses time.Now.
	Now func() time.Time
}

// Deployer orchestrates deployments for all stacks; construct it with New.
type Deployer struct {
	// Collaborators fixed at construction, read-only afterwards (see Config).
	runner           Runner
	outputter        Outputter
	commitReader     CommitReader
	syncer           RepoSyncer
	projectDirSyncer ProjectDirSyncer
	repoDir          string
	stateDir         string
	shutdownCtx      context.Context
	eventSink        func(events.DeployEvent)
	secrets          *redact.Secrets
	autosync         *autosync.Controller
	queue            *autosync.Queue
	postRunHook      func()
	runEndHook       func()
	syncSink         func(failure string)
	stackSetSink     func()
	runPlanSink      func(RunPlan)
	hookRunSink      func(HookRun)
	rolloutRunSink   func(RolloutRun)
	lastOutcome      func(stack string) (events.Status, int64, bool)
	prober           *httpHealthProber

	// Timing overrides from Config; 0 = derive from stack config / defaults.
	rolloutPollInterval    time.Duration
	rolloutTimeoutOverride time.Duration
	rolloutDrainOverride   time.Duration
	syncRetryDelay         time.Duration
	now                    func() time.Time

	// mu serializes deploy runs (Invariant 7) and guards the fields below.
	mu             sync.Mutex
	plan           []string        // stacks planned to deploy this run, in order
	bootstrapRun   bool            // the current stack still awaits its first-run deploy: converge without force-refreshing images (ADR-0051)
	savesAtEnd     bool            // the run started from an empty state: no save between its stacks (ADR-0051)
	systemDrv      systemDrvCache  // last evaluated system derivation and its commit (ADR-0065)
	unpinnedImages *configErrorLog // unpinned image references already warned about, per stack
	shortTimeouts  *configErrorLog // timeouts below the healthcheck budget already warned about, per stack
	refusedFiles   *configErrorLog // refused compose files already warned about, per stack
	configErrors   *configErrorLog // entry-level config errors already reported, so an unchanged one stays quiet (ADR-0055)
	// projectDirErrors is its own log: configErrors is cleared against a stack-error set this phase runs before.
	projectDirErrors *configErrorLog
	nixosFailing     nixosFailure
	standing         atomic.Pointer[[]string] // what StandingFailures reads
	pendingDirty     bool                     // the pending records changed since they were last saved
	run              runRef
	lastRunID        int64 // keeps run ids distinct within one clock millisecond

	// Read/written from any goroutine without holding mu.
	nextEventID       atomic.Int64
	lastSyncErr       atomic.Pointer[syncOutcome]                  // nil until the first run
	runStartedAt      atomic.Int64                                 // unix nanos of the run holding the lock, 0 when idle
	currentRunPlan    atomic.Pointer[RunPlan]                      // latest published plan, for late joiners
	currentHookRun    atomic.Pointer[HookRun]                      // latest published hook-run state, for late joiners
	currentRolloutRun atomic.Pointer[RolloutRun]                   // latest published rollout state, for late joiners
	discoveredStacks  atomic.Pointer[config.RepoStacks]            // stack-discovery result, nil when stacks are listed explicitly
	projectDirs       atomic.Pointer[map[string]string]            // recorded stack→project-dir, for orphan detection
	trackedFiles      atomic.Pointer[map[string][]string]          // recorded stack→hashed input paths, for the roster
	runningImagesNow  atomic.Pointer[map[string]map[string]string] // recorded stack→service→running image, for the update check
	commitBasesNow    atomic.Pointer[map[string]string]            // recorded stack→commit it runs, for the commit status
	baselinesNow      atomic.Pointer[map[string]Baseline]          // recorded stack→applied services
	lastRun           atomic.Pointer[RunResult]                    // nil until a run ended
	heldNow           atomic.Pointer[map[string]HeldStack]         // stacks whose change is held (ADR-0062), for the roster and the retry endpoint
	pendingNow        atomic.Pointer[map[string]PendingChange]     // changes in Git and not applied (ADR-0080)

	retryMu       sync.Mutex
	retryRequests map[string]uint64 // held stacks an operator asked to retry, by the number of the request
	retrySeq      uint64            // number of the newest request
}

// syncOutcome records the result of the most recent repository sync.
type syncOutcome struct {
	err error // nil on success
}

const defaultStateDir = "/var/lib/skipper"

// New builds a Deployer from cfg.
func New(cfg Config) *Deployer {
	stateDir := cfg.StateDir
	if stateDir == "" {
		stateDir = defaultStateDir
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	d := &Deployer{
		now:                    now,
		runner:                 cfg.Runner,
		outputter:              cfg.Outputter,
		commitReader:           cfg.CommitReader,
		syncer:                 cfg.Syncer,
		projectDirSyncer:       cfg.ProjectDirSyncer,
		repoDir:                cfg.RepoDir,
		stateDir:               stateDir,
		shutdownCtx:            cfg.ShutdownCtx,
		eventSink:              cfg.EventSink,
		secrets:                cfg.Secrets,
		autosync:               cfg.Autosync,
		queue:                  cfg.Queue,
		postRunHook:            cfg.PostRunHook,
		runEndHook:             cfg.RunEndHook,
		syncSink:               cfg.SyncSink,
		stackSetSink:           cfg.StackSetSink,
		runPlanSink:            cfg.RunPlanSink,
		hookRunSink:            cfg.HookRunSink,
		rolloutRunSink:         cfg.RolloutRunSink,
		lastOutcome:            cfg.LastOutcome,
		prober:                 newHealthProber(cfg.ProbeClient, cfg.ProbeInterval),
		rolloutPollInterval:    cfg.RolloutPollInterval,
		rolloutTimeoutOverride: cfg.RolloutTimeoutOverride,
		rolloutDrainOverride:   cfg.RolloutDrainOverride,
		syncRetryDelay:         cfg.SyncRetryDelay,
		configErrors:           newConfigErrorLog(),
		unpinnedImages:         newConfigErrorLog(),
		shortTimeouts:          newConfigErrorLog(),
		refusedFiles:           newConfigErrorLog(),
		projectDirErrors:       newConfigErrorLog(),
	}
	d.nextEventID.Store(cfg.StartEventID)
	d.loadPending()

	// Seed the tracked-file view from state so the roster is right before the first run completes, even if the sync fails.
	if state, err := loadPersistedDeployState(stateDir, cfg.RepoDir); err != nil {
		slog.Warn("could not read deploy state to seed the tracked-file view", "err", err)
	} else {
		tracked := state.trackedFiles()
		d.trackedFiles.Store(&tracked)
		d.publishDeployed(state)
		d.publishBaselines(state)
		d.publishHeld(state)
	}
	return d
}

// stackRun bundles the per-stack values resolved once and threaded through every compose call.
type stackRun struct {
	stack       config.Stack
	composePath string   // compose file, always from the repo clone
	projectDir  string   // --project-directory; "" = compose file's own dir
	baseEnv     []string // os.Environ() + vars_file (env_files are added per call)
	commit      string   // commit the applied version is from; "" when unknown
	varsFile    string   // vars_file baseEnv was built from; rollback restores it (ADR-0077)

	// extraComposeFiles are further -f files: the build contexts an apply pins, or the override a restore brings back.
	extraComposeFiles []string

	// untouched are the rolled services whose old containers still serve; a rollback leaves them alone.
	untouched map[string]bool

	// recreateContainers makes every up of the run replace the containers, since one of the stack's networks changed (ADR-0078).
	recreateContainers bool

	// effective is the compose file with the auto-loaded override merged in; nil when the compose file failed to parse.
	effective *composeFile

	// hookEnv tells the hooks what this deploy changes; only a deploy sets it.
	hookEnv []string
}

// upArgs returns the args of an up of the whole stack.
func (r stackRun) upArgs(flags ...string) []string {
	args := append([]string{"up", "-d"}, flags...)
	if r.recreateContainers {
		args = append(args, "--force-recreate")
	}
	return args
}

// effectiveProjectDir is compose's working_dir label (Invariant 1), which orphan detection matches.
func (r stackRun) effectiveProjectDir() string {
	if r.projectDir != "" {
		return r.projectDir
	}
	return filepath.Dir(r.composePath)
}

// newStackRun resolves the compose file from the clone and project_directory (Invariant 1).
func newStackRun(stack config.Stack, baseDir string, baseEnv []string) stackRun {
	return stackRun{
		stack:       stack,
		composePath: filepath.Join(baseDir, stack.Name, compose.FileName),
		projectDir:  stack.ProjectDirectory,
		baseEnv:     baseEnv,
	}
}

// composeInvocation returns the dir and leading `compose` args shared by every call; extra files follow the stack's own, so they win.
func (r stackRun) composeInvocation() (dir string, args []string) {
	dir = filepath.Dir(r.composePath)
	args = []string{"compose"}
	if r.projectDir == "" && len(r.extraComposeFiles) == 0 {
		return dir, args
	}
	args = append(args, "-f", r.composePath)
	for _, f := range r.extraComposeFiles {
		args = append(args, "-f", f)
	}
	if r.projectDir != "" {
		args = append(args, "--project-directory", r.projectDir)
		dir = r.projectDir
	}
	return dir, args
}

// composeCommand returns the dir, env and docker argv of a compose call for the stack; every compose run and read goes through it, so none drops the stack env.
func (d *Deployer) composeCommand(run stackRun, args ...string) (dir string, env, argv []string, err error) {
	env, err = d.resolveEnv(run)
	if err != nil {
		return "", nil, nil, err
	}
	dir, argv = run.composeInvocation()
	return dir, env, append(argv, args...), nil
}

// resolveEnv returns baseEnv plus the stack's env_files, which win (Invariant 6).
func (r stackRun) resolveEnv() ([]string, error) {
	env := make([]string, len(r.baseEnv))
	copy(env, r.baseEnv)
	for _, envFile := range r.stack.EnvFiles {
		envVars, err := parseEnvFile(envFile)
		if err != nil {
			return nil, fmt.Errorf("read env file %s: %w", envFile, err)
		}
		env = append(env, envVars...)
	}
	return env, nil
}

// resolveEnv is run.resolveEnv that also registers the env's secret values for masking.
func (d *Deployer) resolveEnv(run stackRun) ([]string, error) {
	env, err := run.resolveEnv()
	if err == nil && d.secrets != nil {
		d.secrets.AddEnv(env)
	}
	return env, err
}

// isPaused reports whether autosync is not effective for the stack; no controller means always on.
func (d *Deployer) isPaused(stack string) bool {
	return d.autosync != nil && !d.autosync.Effective(stack)
}

// markQueued records a deferred deploy and returns the level to log it at; only reached after isPaused, so d.autosync is non-nil.
func (d *Deployer) markQueued(stack string, changed []string) (reason string, level slog.Level) {
	reason = d.autosync.Reason(stack)
	return reason, d.markPending(stack, changed, reason)
}

// clearQueued removes any pending entry for the stack (when installed).
func (d *Deployer) clearQueued(stack string) {
	if d.queue != nil {
		d.queue.Clear(stack)
	}
}

// SyncAndDeployAll takes the deploy lock, syncs and deploys all stacks; concurrent callers wait.
func (d *Deployer) SyncAndDeployAll(ctx context.Context, cfg *config.Config) {
	if !d.mu.TryLock() {
		slog.Info("deploy already in progress, waiting")
		metrics.DeployLockWaits.Inc()
		d.mu.Lock()
	}
	defer d.mu.Unlock()

	d.syncAndDeployLocked(ctx, cfg)
}

// TrySyncAndDeployAll runs only if no deploy is in progress and reports whether it ran; a dropped reconcile tick loses nothing (ADR-0028).
func (d *Deployer) TrySyncAndDeployAll(ctx context.Context, cfg *config.Config) bool {
	if !d.mu.TryLock() {
		return false
	}
	defer d.mu.Unlock()

	d.syncAndDeployLocked(ctx, cfg)
	return true
}

// BaseEnv returns the environment plus vars_file entries (Invariant 6); the health poller uses it so its compose reads interpolate the same.
func BaseEnv(varsFile string) ([]string, error) {
	baseEnv := os.Environ()
	if varsFile == "" {
		return baseEnv, nil
	}
	varsEnv, err := parseEnvFile(varsFile)
	if err != nil {
		return nil, fmt.Errorf("load vars_file %s: %w", varsFile, err)
	}
	return append(baseEnv, varsEnv...), nil
}

// syncAndDeployLocked syncs and deploys all stacks; the caller must hold d.mu.
func (d *Deployer) syncAndDeployLocked(ctx context.Context, cfg *config.Config) {
	metrics.RunStartedTimestamp.Set(float64(time.Now().Unix()))
	defer metrics.RunStartedTimestamp.Set(0)
	d.runStartedAt.Store(d.now().UnixNano())
	defer d.runStartedAt.Store(0)
	defer d.dropUnusedRetries(d.newestRetry())
	if d.syncer != nil {
		if err := d.syncRepository(ctx); err != nil {
			slog.Error("git sync failed, aborting deploy", "err", err)
			d.lastSyncErr.Store(&syncOutcome{err: err})
			if ctx.Err() == nil { // a shutdown says nothing about the remote
				metrics.GitSyncFailures.Inc()
				d.reportSync(d.secrets.Text(withFailureCause(err).Error()))
			}
			return
		}
		metrics.LastSyncSuccess.Set(float64(d.now().Unix()))
		d.reportSync("")
	}
	d.lastSyncErr.Store(&syncOutcome{})
	d.DeployAllStacks(ctx, cfg)
}

// reportSync hands a run's sync outcome to the sink, when installed.
func (d *Deployer) reportSync(failure string) {
	if d.syncSink != nil {
		d.syncSink(failure)
	}
}

// Linear backoff: the last attempt lands ~15s in, inside one reconcile interval (ADR-0058).
const (
	syncAttempts          = 3
	defaultSyncRetryDelay = 5 * time.Second
)

// syncRepository retries a failed sync, so a remote briefly down after boot does not wait for the next tick (ADR-0058).
func (d *Deployer) syncRepository(ctx context.Context) error {
	delay := d.syncRetryDelay
	if delay <= 0 {
		delay = defaultSyncRetryDelay
	}
	var err error
	for attempt := 1; attempt <= syncAttempts; attempt++ {
		if err = d.syncer.Sync(ctx); err == nil {
			return nil
		}
		if attempt == syncAttempts {
			break
		}
		// Checked first: select picks at random when both cases are ready.
		if ctx.Err() != nil {
			return err
		}
		wait := time.Duration(attempt) * delay
		slog.Warn("git sync failed, retrying", "attempt", attempt, "attempts", syncAttempts, "retry_in", wait, "err", err)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
	return err
}

// Health returns the last sync error, nil before the first run; stack failures do not count.
func (d *Deployer) Health() error {
	if outcome := d.lastSyncErr.Load(); outcome != nil {
		return outcome.err
	}
	return nil
}

// RunningFor reports how long the run holding the deploy lock has been going; false when idle.
func (d *Deployer) RunningFor() (time.Duration, bool) {
	started := d.runStartedAt.Load()
	if started == 0 {
		return 0, false
	}
	return d.now().Sub(time.Unix(0, started)), true
}

// WaitIdle blocks until no deploy runs, so shutdown does not interrupt compose mid-run.
func (d *Deployer) WaitIdle() {
	d.mu.Lock()
	defer d.mu.Unlock()
}

// DeployAllStacks runs one pass: nixos first (its failure aborts the stacks), then changed stacks in dependency order; the caller holds the lock.
func (d *Deployer) DeployAllStacks(ctx context.Context, cfg *config.Config) {
	if d.runEndHook != nil {
		defer d.runEndHook()
	}
	d.beginRun(ctx)
	defer d.endRun()
	baseEnv, err := BaseEnv(cfg.VarsFile)
	if err != nil {
		slog.Error("could not load vars_file, aborting", "err", err)
		d.recordAbort(ctx, AbortedByVarsFile)
		return
	}

	state, err := loadPersistedDeployState(d.stateDir, d.repoDir)
	if errors.Is(err, ErrStateIncompatible) {
		// Deploying on an empty state would overwrite what a newer skipper recorded.
		d.reportConfigError(ConfigStateKey, fmt.Errorf("no stack deploys this run: %w", err))
		d.recordAbort(ctx, ConfigStateKey)
		return
	}
	if err != nil {
		slog.Error("could not load deploy state, deploying all stacks", "err", err)
		state = emptyStateFor(d.repoDir)
	}

	// Bootstrap run (ADR-0051): decided before the nixos phase, whose hashes would make the state non-empty.
	d.savesAtEnd = state.isEmpty()
	if d.savesAtEnd {
		slog.Info("no deploy state recorded: converging every stack without refreshing images already on the host")
	}

	if cfg.NixOSRebuild.IsEnabled() && !d.rebuildNixOSIfChanged(ctx, cfg, state) {
		// A self-restarting switch is not a failure: the next process reports the run.
		if !d.shutdownRequested() {
			d.recordAbort(ctx, NixosStateKey)
		}
		return
	}

	// Before the stack phase: relative bind mounts resolve in the project_directory checkout (ADR-0060); a refusal is not fatal.
	d.syncProjectDirectory(ctx)

	cfg, stackErrs, err := d.resolveStackSet(cfg)
	if err != nil {
		// Earlier stack errors stay remembered: this run never evaluated them.
		d.reportConfigError(ConfigStateKey, fmt.Errorf("stack discovery failed, no stacks deploy this run: %w", err))
		d.recordAbort(ctx, ConfigStateKey)
		return
	}

	// Report removed stacks before the deploys, so history follows the push order.
	d.announceRemovedStacks(ctx, cfg, state)

	// Debug: the run outcome is logged at the end (ADR-0042).
	slog.Debug("starting deploy run", "stacks", len(cfg.Stacks))
	head := d.run.head
	d.deployStacksGated(ctx, cfg, baseEnv, state, stackErrs, head)
	if d.savesAtEnd && ctx.Err() != nil {
		// Like a killed bootstrap run: an empty state makes the resume a bootstrap run too (ADR-0051).
		return
	}
	d.finishRun(ctx, state, head)
	d.recordRunEnd(ctx, head, "")
}

// headCommit returns the clone's HEAD, or "" without a commit reader or on error.
func (d *Deployer) headCommit(ctx context.Context) string {
	if d.commitReader == nil {
		return ""
	}
	sha, err := d.commitReader.HeadCommitSHA(ctx)
	if err != nil {
		slog.Warn("could not read HEAD commit SHA", "err", err)
		return ""
	}
	return sha
}

// resolveStackSet returns the effective config (ADR-0034); entry errors come back as stackErrs, a file-level error aborts the stack phase.
func (d *Deployer) resolveStackSet(cfg *config.Config) (*config.Config, []config.StackError, error) {
	if !cfg.StackDiscovery {
		return cfg, nil, nil
	}
	repo, errs, err := config.LoadRepoStacks(cfg.StacksBaseDir, cfg.Stacks, cfg.ProjectDirectoryBase)
	if err != nil {
		return nil, nil, err
	}
	d.discoveredStacks.Store(&repo)
	// The set is known: let the UI show it before the deploys start.
	if d.stackSetSink != nil {
		d.stackSetSink()
	}
	effective := *cfg
	effective.Stacks = repo.Stacks
	return &effective, errs, nil
}

// deployStacksGated deploys every stack in dependency order (ADR-0032) behind the dependency gate and keeps the run plan current.
func (d *Deployer) deployStacksGated(ctx context.Context, cfg *config.Config, baseEnv []string, state *persistedState, stackErrs []config.StackError, head string) {
	// UI look-ahead only: the loop below re-evaluates each stack and stays the source of truth.
	if d.runPlanSink != nil {
		d.plan = d.computeRunPlan(ctx, cfg, state)
	} else {
		d.plan = nil
	}

	// deployStackGated emits each stack's terminal event with its change context; the gate only tracks outcomes for dependents.
	gate := newDepGate()
	d.reportConfigErrors(stackErrs)
	d.warnUnpinnedImages(cfg.Stacks, cfg.StacksBaseDir)
	d.warnShortTimeouts(cfg.Stacks, cfg.StacksBaseDir)
	for _, se := range stackErrs {
		gate.record(se.Stack, depBlocked)
	}
	checkpoint := newStateCheckpoint(d.stateDir, state)
	ordered := orderStacks(cfg.Stacks)
	for i, stack := range ordered {
		if ctx.Err() != nil {
			// Hashing under a dead context would report every remaining stack as failed.
			slog.Warn("deploy run cancelled, leaving the remaining stacks to the next run", "remaining", len(ordered)-i)
			break
		}
		// Resolved here, where the global default is in scope (ADR-0050).
		rollback := cfg.RollbackPolicyFor(stack.Name)
		stack.Rollback = &rollback
		d.bootstrapRun = state.LastDeployedCommit == "" && !state.isRecorded(stack.Name)
		outcome := d.deployStackGated(ctx, stack, cfg.StacksBaseDir, cfg.VarsFile, baseEnv, state, gate.decide(stack.DependsOn))
		gate.record(stack.Name, outcome)
		// A killed bootstrap run must leave the state empty, so its resume is a bootstrap run too (ADR-0051).
		if !d.savesAtEnd {
			d.checkpointState(checkpoint, state, head)
		}
	}

	// Run finished: clear the look-ahead so the deploy line goes.
	d.publishRunPlan(nil)
}

// checkpointState saves state between two stacks; last_deployed_commit waits for finishRun.
func (d *Deployer) checkpointState(checkpoint *stateCheckpoint, state *persistedState, head string) {
	if head != "" {
		state.advanceCommitBases(head)
	}
	if err := checkpoint.save(state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}
	d.publishDeployed(state)
	d.publishBaselines(state)
}

// finishRun persists the run's results and publishes the post-run views.
func (d *Deployer) finishRun(ctx context.Context, state *persistedState, head string) {
	// Advance last_deployed_commit only with nothing queued: a deferred change would otherwise diff HEAD..HEAD, and rollback restores from this base. A stack's own base advances regardless (ADR-0061).
	if head != "" {
		state.advanceCommitBases(head)
		// A first run cut short records no commit, which would end it for the stacks it never reached (ADR-0051).
		firstRunCut := state.LastDeployedCommit == "" && ctx.Err() != nil
		if !firstRunCut && (d.queue == nil || d.queue.Count() == 0) {
			state.LastDeployedCommit = head
		}
	}

	if err := saveDeployState(d.stateDir, state); err != nil {
		slog.Error("could not save deploy state", "err", err)
	}

	// Publish the recorded project dirs for out-of-run orphan detection.
	dirs := state.projectDirs()
	d.projectDirs.Store(&dirs)

	// Publish the hashed input paths, for the roster's "what is watched".
	tracked := state.trackedFiles()
	d.trackedFiles.Store(&tracked)

	// Publish what the stacks run, for the out-of-run update check and commit status.
	d.publishDeployed(state)
	d.publishBaselines(state)

	d.publishHeld(state)
	d.savePending()

	// Queue depth may have changed this run.
	if d.postRunHook != nil {
		d.postRunHook()
	}
}
