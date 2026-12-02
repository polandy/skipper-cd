package deploy

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/fsatomic"
	"github.com/polandy/skipper-cd/internal/metrics"
)

const stateFileName = "state.yaml"

// stackFileHashes maps each tracked file path to its SHA-256 hash.
type stackFileHashes map[string]string

// persistedState holds the full deploy state written to disk.
type persistedState struct {
	// LastDeployedCommit is the last successful run's commit: the diff base of _nixos and the fallback for a stack without a StackCommits entry.
	LastDeployedCommit string `yaml:"last_deployed_commit,omitempty"`

	// StackCommits is each stack's rollback and diff base (ADR-0061); it does not move past a failed deploy.
	StackCommits map[string]string `yaml:"stack_commits,omitempty"`

	// Held maps each stack whose change is held (ADR-0062).
	Held map[string]heldChange `yaml:"held,omitempty"`

	// settled lists the stacks this run left at their desired state; run-local.
	settled []string

	// Stacks maps stack names to their per-file hashes from the last deployment.
	Stacks map[string]stackFileHashes `yaml:"stacks"`

	// Images holds each stack's desired service→image references; it alone decides pulls.
	Images map[string]serviceImageByName `yaml:"images,omitempty"`

	// RunningImages is what containers ran after the last success, the version-delta baseline; separate from Images, never a pull input (Invariant 5).
	RunningImages map[string]serviceImageByName `yaml:"running_images,omitempty"`

	// ProjectDirs maps each stack to its last project directory, for orphan detection of removed stacks (ADR-0036).
	ProjectDirs map[string]string `yaml:"project_dirs,omitempty"`

	// NixOSRebuildInFlight marks a rebuild whose outcome is unrecorded; a restart reconciles it into a _nixos success (ADR-0025).
	NixOSRebuildInFlight []string `yaml:"nixos_rebuild_in_flight,omitempty"`
}

func newEmptyState() *persistedState {
	return &persistedState{
		Stacks:      map[string]stackFileHashes{},
		Images:      map[string]serviceImageByName{},
		ProjectDirs: map[string]string{},
	}
}

// isEmpty marks a bootstrap run (ADR-0051); read it before the nixos phase records its hashes.
func (s *persistedState) isEmpty() bool {
	return s.LastDeployedCommit == "" && len(s.Stacks) == 0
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

// markSettled lets advanceCommitBases move the stack's base to HEAD.
func (s *persistedState) markSettled(stack string) {
	s.settled = append(s.settled, stack)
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
}

// markNixOSRebuildInFlight records a rebuild about to run, for reconcile after a self-restart.
func (s *persistedState) markNixOSRebuildInFlight(changed []string) {
	s.NixOSRebuildInFlight = changed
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

func loadPersistedDeployState(stateDir string) (*persistedState, error) {
	data, err := os.ReadFile(filepath.Join(stateDir, stateFileName))
	if os.IsNotExist(err) {
		return newEmptyState(), nil
	}
	if err != nil {
		return nil, err
	}

	state := &persistedState{}
	if err := yaml.Unmarshal(data, state); err != nil {
		// A corrupt state file means all stacks redeploy — by design.
		slog.Warn("state file corrupt, all stacks will redeploy", "err", err)
		return newEmptyState(), nil
	}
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

func saveDeployState(stateDir string, state *persistedState) error {
	data, err := yaml.Marshal(state)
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
	last, _ := yaml.Marshal(state)
	return &stateCheckpoint{stateDir: stateDir, last: last}
}

// save writes only on change, so an idle tick does not rewrite state.yaml per stack.
func (c *stateCheckpoint) save(state *persistedState) error {
	data, err := yaml.Marshal(state)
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
