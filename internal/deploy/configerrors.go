// Entry-level config errors are a standing state: reported once, again only when the message changes or it clears (ADR-0055).

package deploy

import (
	"log/slog"
	"slices"
	"sort"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// configErrorLog remembers each stack's last reported config error, in memory so a restart re-announces once (ADR-0055); guarded by the deploy mutex.
type configErrorLog struct {
	reported map[string]string
}

func newConfigErrorLog() *configErrorLog {
	return &configErrorLog{reported: map[string]string{}}
}

// record stores stack's error and reports whether it is new or changed.
func (l *configErrorLog) record(stack, message string) bool {
	if previous, ok := l.reported[stack]; ok && previous == message {
		return false
	}
	l.reported[stack] = message
	return true
}

// clear forgets stack's error and reports whether one was standing.
func (l *configErrorLog) clear(stack string) bool {
	if _, ok := l.reported[stack]; !ok {
		return false
	}
	delete(l.reported, stack)
	return true
}

// forgetOthers drops every stack absent from current and returns their names sorted.
func (l *configErrorLog) forgetOthers(current map[string]bool) []string {
	var cleared []string
	for stack := range l.reported {
		if !current[stack] {
			cleared = append(cleared, stack)
		}
	}
	sort.Strings(cleared)
	for _, stack := range cleared {
		delete(l.reported, stack)
	}
	return cleared
}

// reportConfigErrors announces this run's entry-level stack errors and clears the ones that are gone.
func (d *Deployer) reportConfigErrors(errs []config.StackError) {
	current := make(map[string]bool, len(errs))
	for _, se := range errs {
		current[se.Stack] = true
	}
	for _, stack := range d.configErrors.forgetOthers(current) {
		metrics.StackConfigError.DeleteLabelValues(stack)
		slog.Info("stack configuration error resolved", "stack", stack)
	}
	for _, se := range errs {
		d.reportConfigError(se.Stack, se.Err)
	}
	d.publishStanding()
}

// reportConfigError emits a failed event only when the error is new or changed; the gauge carries the standing condition (ADR-0055).
func (d *Deployer) reportConfigError(stack string, err error) {
	metrics.StackConfigError.WithLabelValues(stack).Set(1)
	if !d.configErrors.record(stack, err.Error()) {
		slog.Debug("configuration error unchanged since it was reported", "stack", stack, "err", err)
		return
	}
	d.emitDeployFailure(stack, 0, err, changeSet{})
	d.publishStanding()
}

// nixosFailure is what stands of the last failed _nixos phase; guarded by the deploy mutex.
type nixosFailure struct {
	rebuild bool // ends with a rebuild or with nothing left to rebuild
	units   bool // failed units after a switch end with a rebuild only
}

func (f *nixosFailure) set(message string) {
	if _, ok := nixos.ParseUnitsFailed(message); ok {
		f.units = true
		return
	}
	f.rebuild = true
}

// StandingFailures names the phases and excluded stacks that fail now, sorted; safe to read during a run.
func (d *Deployer) StandingFailures() []string {
	if names := d.standing.Load(); names != nil {
		return *names
	}
	return []string{}
}

// SeedNixOSFailure restores a failed rebuild recorded before a restart; call it before the first run.
func (d *Deployer) SeedNixOSFailure(message string) {
	d.nixosFailing.set(message)
	d.publishStanding()
}

// publishStanding republishes the stacks snapshot when what stands has changed, also from a run that aborts.
func (d *Deployer) publishStanding() {
	names := []string{}
	if d.nixosFailing != (nixosFailure{}) {
		names = append(names, NixosStateKey)
	}
	for stack := range d.configErrors.reported {
		names = append(names, stack)
	}
	for stack := range d.projectDirErrors.reported {
		names = append(names, stack)
	}
	sort.Strings(names)
	if slices.Equal(names, d.StandingFailures()) {
		return
	}
	d.standing.Store(&names)
	if d.stackSetSink != nil {
		d.stackSetSink()
	}
}
