package nixos

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrActivatedUnitsFailed marks a switch that activated but left units failed (exit 4, ADR-0071).
var ErrActivatedUnitsFailed = errors.New("nixos-rebuild switch activated the new configuration, but units failed")

const switchUnitsFailedStatus = "4"

// failedUnitsPrefix starts the line switch-to-configuration prints listing them.
const failedUnitsPrefix = "the following units failed: "

// journalTailLines reaches the unit list near the end of the journal.
const journalTailLines = "200"

// UnitsFailedError is ErrActivatedUnitsFailed with the units the switch named.
type UnitsFailedError struct {
	Unit  string   // the transient rebuild unit, for the journalctl hint
	Units []string // empty when the journal could not be read
}

// The parts of UnitsFailedError's message that ParseUnitsFailed reads back.
const (
	unitsFailedLead  = "nixos-rebuild switch activated the new configuration, but "
	unitsFailedNamed = "these units failed: "
	unitsFailedHint  = " (see: journalctl -u "
)

func (e *UnitsFailedError) Error() string {
	failed := "some units failed"
	if len(e.Units) > 0 {
		failed = unitsFailedNamed + strings.Join(e.Units, ", ")
	}
	return fmt.Sprintf("%s%s%s%s)", unitsFailedLead, failed, unitsFailedHint, e.Unit)
}

// ParseUnitsFailed reads a _nixos event error back: ok when the switch activated but units failed, with the units it named.
func ParseUnitsFailed(msg string) (units []string, ok bool) {
	_, rest, ok := strings.Cut(msg, unitsFailedLead)
	if !ok {
		return nil, false
	}
	list, named := strings.CutPrefix(rest, unitsFailedNamed)
	if !named {
		return nil, true
	}
	list, _, _ = strings.Cut(list, unitsFailedHint)
	for unit := range strings.SplitSeq(list, ", ") {
		if unit != "" {
			units = append(units, unit)
		}
	}
	return units, true
}

// Is makes errors.Is(err, ErrActivatedUnitsFailed) hold.
func (e *UnitsFailedError) Is(target error) bool { return target == ErrActivatedUnitsFailed }

// activatedWithFailedUnits reads the unit's exit status and, for 4, the failed units from its journal.
func (r *Rebuilder) activatedWithFailedUnits(unit string) (*UnitsFailedError, bool) {
	if r.out == nil {
		return nil, false
	}
	props := parseProperties(r.readOutput("systemctl", "show", "-p", "ExecMainStatus", "-p", "InvocationID", unit))
	if props["ExecMainStatus"] != switchUnitsFailedStatus {
		return nil, false
	}
	return r.unitsFailed(unit, props["InvocationID"]), true
}

// unitsFailed names the failed units from the journal of that invocation.
func (r *Rebuilder) unitsFailed(unit, invocationID string) *UnitsFailedError {
	failed := &UnitsFailedError{Unit: unit}
	if invocationID != "" {
		failed.Units = parseFailedUnits(r.readOutput("journalctl", "_SYSTEMD_INVOCATION_ID="+invocationID, "-n", journalTailLines, "--no-pager", "-o", "cat"))
	}
	return failed
}

// readOutput returns stdout or "" on failure, using a background context so shutdown cannot cut the post-mortem.
func (r *Rebuilder) readOutput(name string, args ...string) string {
	out, err := r.out.Output(context.Background(), "", name, args...)
	if err != nil {
		return ""
	}
	return string(out)
}

// parseProperties parses `systemctl show` Key=Value lines.
func parseProperties(out string) map[string]string {
	props := make(map[string]string)
	for line := range strings.Lines(out) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			props[key] = value
		}
	}
	return props
}

// parseFailedUnits returns the units of the last failed-units line in journal.
func parseFailedUnits(journal string) []string {
	var units []string
	for line := range strings.Lines(journal) {
		_, list, ok := strings.Cut(line, failedUnitsPrefix)
		if !ok {
			continue
		}
		units = nil
		for unit := range strings.SplitSeq(list, ",") {
			if unit = strings.TrimSpace(unit); unit != "" {
				units = append(units, unit)
			}
		}
	}
	return units
}
