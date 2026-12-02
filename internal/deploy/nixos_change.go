package deploy

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/polandy/skipper-cd/internal/metrics"
	"github.com/polandy/skipper-cd/internal/nixos"
)

// errNoOutputter: derivation change detection needs an Outputter for the evaluation's stdout.
var errNoOutputter = errors.New("nixos_rebuild.change_detection: derivation needs an output-capturing runner (deploy.Config.Outputter)")

// systemDrvCache is the last evaluated system derivation and its commit; locked inputs make one evaluation per commit enough (ADR-0065).
type systemDrvCache struct {
	commit string
	drv    string
}

// systemDerivation returns HEAD's system derivation, evaluating only when HEAD moved; a failure leaves the cache untouched.
func (d *Deployer) systemDerivation(ctx context.Context, flake string) (string, error) {
	if d.outputter == nil {
		return "", errNoOutputter
	}
	head := d.headForDrvCache(ctx)
	if head != "" && head == d.systemDrv.commit {
		return d.systemDrv.drv, nil
	}
	start := time.Now()
	drv, err := nixos.SystemDerivation(ctx, d.outputter, d.repoDir, flake, os.Hostname)
	if err != nil {
		return "", withFailureCause(err)
	}
	metrics.NixOSEvaluationSeconds.Set(time.Since(start).Seconds())
	d.systemDrv = systemDrvCache{commit: head, drv: drv}
	return drv, nil
}

// headForDrvCache returns HEAD's SHA, or "" so the evaluation runs uncached rather than not at all.
func (d *Deployer) headForDrvCache(ctx context.Context) string {
	if d.commitReader == nil {
		return ""
	}
	sha, err := d.commitReader.HeadCommitSHA(ctx)
	if err != nil {
		slog.Warn("could not read HEAD commit SHA; evaluating the system derivation without the per-commit cache", "err", err)
		return ""
	}
	return sha
}

// inFlightMarker records the changed nix files, or the reserved key for a derivation-only change, since an empty marker reads as none (ADR-0025, ADR-0065).
func inFlightMarker(changed []string) []string {
	if len(changed) == 0 {
		return []string{nixos.SystemDrvKey}
	}
	return changed
}

// markedFiles returns the files a marker names, without the reserved key.
func markedFiles(marker []string) []string {
	return slices.DeleteFunc(slices.Clone(marker), func(f string) bool { return f == nixos.SystemDrvKey })
}
