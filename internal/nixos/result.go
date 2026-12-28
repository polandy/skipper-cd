package nixos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/polandy/skipper-cd/internal/fsatomic"
	"github.com/polandy/skipper-cd/internal/regularfile"
)

var (
	// ErrInterrupted marks a rebuild that was cut off before it ran to its end.
	ErrInterrupted = errors.New("nixos-rebuild was cut off before it ended (host reboot, shutdown or stopped unit)")
	// ErrNoRecord marks a rebuild without even the started record: a skipper that lost its records began it (ADR-0025).
	ErrNoRecord = errors.New("nixos-rebuild left no record of how it ended")
	// ErrUnitUnreadable marks a unit whose state cannot be read, so its outcome is still open.
	ErrUnitUnreadable = errors.New("read the state of the rebuild unit")
)

// resultEnv names the record's path inside the unit.
const resultEnv = "SKIPPER_REBUILD_RESULT"

// recordResult is the unit's ExecStopPost; `:` leaves `$` to the shell, since a systemd reload escapes a `$$` once more.
const recordResult = `ExecStopPost=:/bin/sh -c 'echo "$SERVICE_RESULT $EXIT_CODE $EXIT_STATUS $INVOCATION_ID" >"$` + resultEnv +
	`.tmp" && mv "$` + resultEnv + `.tmp" "$` + resultEnv + `"'`

// startedRecord stands in the record's place until the unit ends, and reads as cut off.
const startedRecord = "started\n"

// maxResultBytes is far above one record line.
const maxResultBytes = 1024

// unitResult is how the unit's main process ended, as systemd told ExecStopPost.
type unitResult struct {
	service, code, status, invocationID string
}

// ResetResult replaces the record by a started one, so an earlier run's cannot vouch for the next one.
func ResetResult(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), fsatomic.PrivateDirMode); err != nil {
		return fmt.Errorf("create the rebuild record's directory: %w", err)
	}
	if err := fsatomic.WriteFile(path, []byte(startedRecord), fsatomic.PrivateFileMode); err != nil {
		return fmt.Errorf("reset the rebuild record: %w", err)
	}
	return nil
}

// readResult returns the zero record for an incomplete one and ErrNoRecord when there is none.
func readResult(path string) (unitResult, error) {
	f, err := regularfile.Open(path, regularfile.FollowLinks)
	if errors.Is(err, fs.ErrNotExist) {
		return unitResult{}, ErrNoRecord
	}
	if err != nil {
		return unitResult{}, fmt.Errorf("open the rebuild record: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxResultBytes))
	if err != nil {
		return unitResult{}, fmt.Errorf("read the rebuild record: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return unitResult{}, nil
	}
	res := unitResult{service: fields[0], code: fields[1], status: fields[2]}
	if len(fields) > 3 {
		res.invocationID = fields[3]
	}
	return res, nil
}

// cutOff reports an incomplete record, or a process stopped from outside; a runtime limit or a crash is a failure.
func (res unitResult) cutOff() bool {
	stopped := res.service == "exit-code" && res.code == "exited" && res.status == stopSignalStatus
	return res == unitResult{} || (res.service == "success" && res.code != "exited") || stopped
}

// Resume settles a rebuild an earlier skipper process started, waiting while its unit still runs.
func (r *Rebuilder) Resume(ctx context.Context, resultPath string, timeout time.Duration) error {
	unit := rebuildUnit + ".service"
	return r.waitForUnit(ctx, unit, timeout, func() error { return r.recordedOutcome(unit, resultPath, timeout) })
}

// ResumeUnrecorded is Resume for a rebuild whose unit writes no record: only a unit that reads failed is a failure (ADR-0025).
func (r *Rebuilder) ResumeUnrecorded(ctx context.Context, timeout time.Duration) error {
	return r.waitForUnit(ctx, rebuildUnit+".service", timeout, func() error { return nil })
}

// recordedOutcome judges a unit that no longer reads failed; only its record proves it ran to its end.
func (r *Rebuilder) recordedOutcome(unit, resultPath string, timeout time.Duration) error {
	res, err := readResult(resultPath)
	if err != nil {
		return err
	}
	return r.judge(unit, res, timeout)
}

// judge tells how a rebuild ended, by the same rules for a record and a failed unit.
func (r *Rebuilder) judge(unit string, res unitResult, timeout time.Duration) error {
	switch {
	case res.cutOff():
		return ErrInterrupted
	case res.service == "success" && res.code == "exited" && res.status == "0":
		return nil
	case res.service == "exit-code" && res.code == "exited" && res.status == switchUnitsFailedStatus:
		return r.unitsFailed(unit, res.invocationID)
	}
	return switchFailed(unit, timeout)
}
