package deploy

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/fsatomic"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/nixos"
)

const stateFileName = "state.yaml"

// stateVersion is the format this build reads and writes. Version 0 (no field) is the pre-versioning format with absolute hash keys; version 1 has no unrestored map; version 2 has no possibly_running map; version 3 has no baselines; version 4 may hold fingerprints without holdInputsMark.
const stateVersion = 5

// ErrStateIncompatible marks a state file skipper must not overwrite: written by a newer version, or readable YAML with fields or types this build does not know.
var ErrStateIncompatible = errors.New("deploy state is incompatible with this skipper version")

// stackFileHashes maps each tracked file path to its SHA-256 hash.
type stackFileHashes map[string]string

// persistedState holds the full deploy state written to disk.
type persistedState struct {
	// Version is the file format; hash keys are stored relative to the repo clone (version 1).
	Version int `yaml:"version"`

	// repoDir anchors the repo-relative hash keys of the file; "" stores keys as they are. Run-local.
	repoDir string

	// LastDeployedCommit is the last successful run's commit: the diff base of _nixos and the fallback for a stack without a StackCommits entry.
	LastDeployedCommit string `yaml:"last_deployed_commit,omitempty"`

	// StackCommits is each stack's rollback and diff base (ADR-0061); it does not move past a failed deploy.
	StackCommits map[string]string `yaml:"stack_commits,omitempty"`

	// Held maps each stack whose change is held (ADR-0062).
	Held map[string]heldChange `yaml:"held,omitempty"`

	// Unrestored marks each stack left on a failed new version because its rollback was skipped; it outlives the hold and ends once the recorded version is applied again or a restore was attempted.
	Unrestored map[string]bool `yaml:"unrestored,omitempty"`

	// PossiblyRunning lists, per stack, the commits whose version the containers may run since an up that did not end in a success; an entry can name only the base commit, or none (ADR-0078).
	PossiblyRunning map[string][]string `yaml:"possibly_running,omitempty"`

	// NamedBuilds lists, per stack, the rolled services deploys built by name since the last success, for a revert to rebuild (ADR-0068).
	NamedBuilds map[string][]string `yaml:"named_builds,omitempty"`

	// ReplacedImages maps, per stack, an image reference to the ID it had before a build by name moved it (ADR-0068).
	ReplacedImages map[string]map[string]string `yaml:"replaced_images,omitempty"`

	// settled lists the stacks this run left at their desired state; run-local.
	settled []string

	// Stacks maps stack names to their per-file hashes from the last deployment.
	Stacks map[string]stackFileHashes `yaml:"stacks"`

	// Images holds each stack's desired service→image references; it alone decides pulls.
	Images map[string]serviceImageByName `yaml:"images,omitempty"`

	// RunningImages is what containers ran after the last success, the version-delta baseline; separate from Images, never a pull input (Invariant 5).
	RunningImages map[string]serviceImageByName `yaml:"running_images,omitempty"`

	// Baselines is what each service ran when its stack was last applied; absent after a failed version was left running.
	Baselines map[string]stackBaseline `yaml:"baselines,omitempty"`

	// ProjectDirs maps each stack to its last project directory, for orphan detection of removed stacks (ADR-0036).
	ProjectDirs map[string]string `yaml:"project_dirs,omitempty"`

	// NixOSRebuildInFlight marks a rebuild whose outcome is unrecorded; a restart reconciles it into a _nixos success (ADR-0025).
	NixOSRebuildInFlight []string `yaml:"nixos_rebuild_in_flight,omitempty"`
}

func newEmptyState() *persistedState {
	return &persistedState{
		Version:     stateVersion,
		Stacks:      map[string]stackFileHashes{},
		Images:      map[string]serviceImageByName{},
		ProjectDirs: map[string]string{},
	}
}

// isEmpty marks a bootstrap run (ADR-0051); read it before the nixos phase records its hashes.
func (s *persistedState) isEmpty() bool {
	return s.LastDeployedCommit == "" && len(s.Stacks) == 0
}

// isRecorded reports whether the stack ever deployed successfully.
func (s *persistedState) isRecorded(stack string) bool {
	_, ok := s.Stacks[stack]
	return ok
}

// hashesFor returns the per-file hashes recorded for a stack (nil when unknown).
func (s *persistedState) hashesFor(stack string) stackFileHashes {
	return s.Stacks[stack]
}

// baseCommitFor returns the stack's own base, else LastDeployedCommit.
func (s *persistedState) baseCommitFor(stack string) string {
	if sha, ok := s.StackCommits[stack]; ok {
		return sha
	}
	return s.LastDeployedCommit
}

// markSettled lets advanceCommitBases move the stack's base to HEAD; the stack runs its recorded version again.
func (s *persistedState) markSettled(stack string) {
	s.settled = append(s.settled, stack)
	delete(s.Unrestored, stack)
}

// recordRestoreOutcome marks a stack whose restore was skipped, or ends the mark once a restore was attempted.
func (s *persistedState) recordRestoreOutcome(stack string, skipped bool) {
	if !skipped {
		delete(s.Unrestored, stack)
		return
	}
	if s.Unrestored == nil {
		s.Unrestored = map[string]bool{}
	}
	s.Unrestored[stack] = true
}

// advanceCommitBases moves settled stacks' bases to head, first pinning a base-less stack to the global base so a failure cannot fall back to a broken commit. Call before advancing LastDeployedCommit.
func (s *persistedState) advanceCommitBases(head string) {
	if s.StackCommits == nil {
		s.StackCommits = map[string]string{}
	}
	if s.LastDeployedCommit != "" {
		for name := range s.Stacks {
			if config.IsReservedStackName(name) {
				continue
			}
			if _, ok := s.StackCommits[name]; !ok {
				s.StackCommits[name] = s.LastDeployedCommit
			}
		}
	}
	for _, name := range s.settled {
		s.StackCommits[name] = head
	}
	s.settled = nil
}

// recordStack stores the per-file hashes of a successfully deployed stack.
func (s *persistedState) recordStack(stack string, hashes stackFileHashes) {
	s.Stacks[stack] = hashes
}

// revertStack restores a stack's hashes to a snapshot (nil removes them), undoing a failed deploy's record so it retries.
func (s *persistedState) revertStack(stack string, previous stackFileHashes) {
	if previous == nil {
		delete(s.Stacks, stack)
		return
	}
	s.Stacks[stack] = previous
}

// forgetStack drops a removed stack's records but keeps ProjectDirs for orphan detection (ADR-0036).
func (s *persistedState) forgetStack(stack string) {
	delete(s.Stacks, stack)
	delete(s.Images, stack)
	delete(s.RunningImages, stack)
	delete(s.StackCommits, stack)
	delete(s.Held, stack)
	delete(s.Unrestored, stack)
	delete(s.PossiblyRunning, stack)
	s.forgetNamedBuilds(stack)
	s.dropBaseline(stack)
}

// recordReplacedImage keeps the first ID a reference had since the last success: later ones are of failed builds.
func (s *persistedState) recordReplacedImage(stack, ref, id string) {
	if s.ReplacedImages == nil {
		s.ReplacedImages = map[string]map[string]string{}
	}
	if s.ReplacedImages[stack] == nil {
		s.ReplacedImages[stack] = map[string]string{}
	}
	if _, known := s.ReplacedImages[stack][ref]; !known {
		s.ReplacedImages[stack][ref] = id
	}
}

// forgetNamedBuilds drops what a revert would need to undo the builds by name.
func (s *persistedState) forgetNamedBuilds(stack string) {
	delete(s.NamedBuilds, stack)
	delete(s.ReplacedImages, stack)
}

// recordNamedBuild adds services to the ones built by name for the stack.
func (s *persistedState) recordNamedBuild(stack string, services []string) {
	if s.NamedBuilds == nil {
		s.NamedBuilds = map[string][]string{}
	}
	all := slices.Concat(s.NamedBuilds[stack], services)
	slices.Sort(all)
	s.NamedBuilds[stack] = slices.Compact(all)
}

// markNixOSRebuildInFlight records a rebuild about to run, for reconcile after a self-restart.
func (s *persistedState) markNixOSRebuildInFlight(changed []string) {
	s.NixOSRebuildInFlight = changed
}

// invalidateNixOSRebuild blanks the pre-saved hashes a rebuild never applied, so they read as changed.
func (s *persistedState) invalidateNixOSRebuild(marker []string) {
	hashes := maps.Clone(s.hashesFor(NixosStateKey))
	if hashes == nil {
		hashes = stackFileHashes{}
	}
	keys := markedFiles(marker)
	if len(keys) == 0 {
		keys = slices.Collect(maps.Keys(hashes))
	}
	for _, key := range append(keys, nixos.SystemDrvKey) {
		hashes[key] = ""
	}
	s.recordStack(NixosStateKey, hashes)
}

// clearNixOSRebuildInFlight clears the marker once the outcome is observed.
func (s *persistedState) clearNixOSRebuildInFlight() {
	s.NixOSRebuildInFlight = nil
}

// imagesFor returns the service→image map recorded for a stack (nil when unknown).
func (s *persistedState) imagesFor(stack string) serviceImageByName {
	return s.Images[stack]
}

// recordImages stores the service→image map of a successfully deployed stack.
func (s *persistedState) recordImages(stack string, images serviceImageByName) {
	s.Images[stack] = images
}

// runningImagesFor returns the stack's recorded running images, nil when unknown.
func (s *persistedState) runningImagesFor(stack string) serviceImageByName {
	return s.RunningImages[stack]
}

// recordRunningImages stores the baseline; an empty map is a failed read, not "runs nothing", so it is not recorded.
func (s *persistedState) recordRunningImages(stack string, images serviceImageByName) {
	if len(images) == 0 {
		return
	}
	if s.RunningImages == nil {
		s.RunningImages = map[string]serviceImageByName{}
	}
	s.RunningImages[stack] = images
}

// runningImagesView returns a copy of the running-image map (ADR-0054); never nil.
func (s *persistedState) runningImagesView() map[string]map[string]string {
	out := make(map[string]map[string]string, len(s.RunningImages))
	for stack, images := range s.RunningImages {
		svc := make(map[string]string, len(images))
		for name, ref := range images {
			svc[name] = ref
		}
		out[stack] = svc
	}
	return out
}

// recordProjectDir stores the project directory, so orphan detection matches the project after removal.
func (s *persistedState) recordProjectDir(stack, projectDir string) {
	if s.ProjectDirs == nil {
		s.ProjectDirs = map[string]string{}
	}
	s.ProjectDirs[stack] = projectDir
}

// projectDirs returns a copy of the project-dir map; never nil.
func (s *persistedState) projectDirs() map[string]string {
	out := make(map[string]string, len(s.ProjectDirs))
	for k, v := range s.ProjectDirs {
		out[k] = v
	}
	return out
}

// trackedFiles returns a copy of the hashed-path map, sorted per stack; never nil.
func (s *persistedState) trackedFiles() map[string][]string {
	out := make(map[string][]string, len(s.Stacks))
	for stack, hashes := range s.Stacks {
		paths := make([]string, 0, len(hashes))
		for p := range hashes {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		out[stack] = paths
	}
	return out
}

// loadPersistedDeployState reads state.yaml; repoDir anchors its repo-relative hash keys. Only an absent or unparseable file reads as empty (every stack redeploys); a newer or structurally unknown file is ErrStateIncompatible, a failed read its own error.
func loadPersistedDeployState(stateDir, repoDir string) (*persistedState, error) {
	path := filepath.Join(stateDir, stateFileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return emptyStateFor(repoDir), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read deploy state: %w; make the file readable for skipper, or move it aside to redeploy every stack", err)
	}

	var head struct {
		Version int `yaml:"version"`
	}
	if err := yaml.Unmarshal(data, &head); err != nil {
		var typeErr *yaml.TypeError
		if errors.As(err, &typeErr) {
			return nil, fmt.Errorf("%w: %s: %w; fix or move the file aside to redeploy every stack", ErrStateIncompatible, path, typeErr)
		}
		return corruptState(path, repoDir, err)
	}
	if head.Version > stateVersion {
		return nil, fmt.Errorf("%w: %s is version %d, this build reads up to %d; upgrade skipper, or move the file aside to redeploy every stack", ErrStateIncompatible, path, head.Version, stateVersion)
	}
	if head.Version < 0 {
		return nil, fmt.Errorf("%w: %s has version %d", ErrStateIncompatible, path, head.Version)
	}

	state := &persistedState{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(state); err != nil {
		var typeErr *yaml.TypeError
		if errors.As(err, &typeErr) {
			return nil, fmt.Errorf("%w: %s: %w; fix or move the file aside to redeploy every stack", ErrStateIncompatible, path, typeErr)
		}
		return corruptState(path, repoDir, err)
	}
	migrateState(state)
	state.repoDir = repoDir
	state.resolveHashKeys()
	if state.Stacks == nil {
		state.Stacks = map[string]stackFileHashes{}
	}
	if state.Images == nil {
		state.Images = map[string]serviceImageByName{}
	}
	if state.ProjectDirs == nil {
		state.ProjectDirs = map[string]string{}
	}
	return state, nil
}

func emptyStateFor(repoDir string) *persistedState {
	s := newEmptyState()
	s.repoDir = repoDir
	return s
}

// corruptState is the by-design fallback for a file that is not YAML at all: every stack redeploys.
func corruptState(path, repoDir string, err error) (*persistedState, error) {
	slog.Warn("state file unreadable, all stacks will redeploy", "path", path, "err", err)
	return emptyStateFor(repoDir), nil
}

// migrateState lifts an older format to stateVersion. Version 0 only differs in its absolute hash keys, which resolveHashKeys accepts as they are; the next save writes them relative.
// Before version 2 a failed hold did not say whether its restore was skipped; it counts as skipped, since that never replaces a running version.
// Before version 3 only the hold named the version a failed change may have left running.
func migrateState(s *persistedState) {
	if s.Version < 2 {
		for stack, h := range s.Held {
			if h.Status == events.StatusFailed && h.Attempts == 0 {
				s.recordRestoreOutcome(stack, true)
			}
		}
	}
	if s.Version < 3 {
		for stack, h := range s.Held {
			if h.Commit == "" || h.Attempts > 0 || (h.Status != events.StatusFailed && h.Status != events.StatusRolledBackUnhealthy) {
				continue
			}
			s.upStarting(stack, h.Commit)
			if s.Unrestored[stack] {
				s.upSucceeded(stack, h.Commit)
			}
		}
	}
	// Version 3 has no baselines; there is nothing to convert.
	// Before version 5 a hold may cover fewer inputs; upgradeHold converts it at the stack's turn, where the inputs are read.
	s.Version = stateVersion
}

// resolveHashKeys makes every relative hash key absolute under repoDir, so the run works on absolute paths whatever the file stored.
func (s *persistedState) resolveHashKeys() {
	if s.repoDir == "" {
		return
	}
	for stack, hashes := range s.Stacks {
		s.Stacks[stack] = mapHashKeys(hashes, func(k string) string {
			if filepath.IsAbs(k) || k == nixos.SystemDrvKey {
				return k
			}
			return filepath.Join(s.repoDir, k)
		})
	}
}

// relativeHashKeys returns the stacks with every key inside repoDir made relative to it; keys outside it (env files, vars_file) stay absolute.
func (s *persistedState) relativeHashKeys() map[string]stackFileHashes {
	if s.repoDir == "" {
		return s.Stacks
	}
	out := make(map[string]stackFileHashes, len(s.Stacks))
	for stack, hashes := range s.Stacks {
		out[stack] = mapHashKeys(hashes, func(k string) string {
			if rel, inside := RelToDir(s.repoDir, k); inside && filepath.IsAbs(k) {
				return rel
			}
			return k
		})
	}
	return out
}

func mapHashKeys(in stackFileHashes, f func(string) string) stackFileHashes {
	if in == nil {
		return nil
	}
	out := make(stackFileHashes, len(in))
	for k, v := range in {
		out[f(k)] = v
	}
	return out
}

// marshal encodes the state in the on-disk format: versioned, hash keys relative to the repo.
func (s *persistedState) marshal() ([]byte, error) {
	out := *s
	out.Version = stateVersion
	out.Stacks = s.relativeHashKeys()
	return yaml.Marshal(&out)
}

func saveDeployState(stateDir string, state *persistedState) error {
	data, err := state.marshal()
	if err != nil {
		return err
	}
	return writeDeployState(stateDir, data)
}

func writeDeployState(stateDir string, data []byte) error {
	err := os.MkdirAll(stateDir, fsatomic.PrivateDirMode)
	if err == nil {
		err = fsatomic.WriteFile(filepath.Join(stateDir, stateFileName), data, fsatomic.PrivateFileMode)
	}
	if err != nil {
		metrics.StateSaveErrors.Inc()
	}
	return err
}

// stateCheckpoint saves state after each stack, so a killed run does not redeploy (or rerun hooks of) finished stacks.
type stateCheckpoint struct {
	stateDir string
	last     []byte
}

// newStateCheckpoint starts from the run's initial state; a marshal failure leaves no baseline, so the first save writes.
func newStateCheckpoint(stateDir string, state *persistedState) *stateCheckpoint {
	last, _ := state.marshal()
	return &stateCheckpoint{stateDir: stateDir, last: last}
}

// save writes only on change, so an idle tick does not rewrite state.yaml per stack.
func (c *stateCheckpoint) save(state *persistedState) error {
	data, err := state.marshal()
	if err != nil {
		return err
	}
	if bytes.Equal(data, c.last) {
		return nil
	}
	if err := writeDeployState(c.stateDir, data); err != nil {
		return err
	}
	c.last = data
	return nil
}
