// Running images: what containers actually run, so a re-pulled floating tag shows as a version change; needs both `ps` and `images` (ADR-0053).

package deploy

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/polandy/skipper-cd/internal/command"
	"github.com/polandy/skipper-cd/internal/events"
)

// runningImageIDLen is docker's short-ID length, so short and full IDs normalize alike and a docker upgrade is not a rebuild.
const runningImageIDLen = 12

// imageLine is the subset of `docker compose images --format json` needed; it has no service, only the container name.
type imageLine struct {
	ContainerName string `json:"ContainerName"`
	ID            string `json:"ID"`
}

// runningImage is the reference plus the short image id only when the reference has no digest, so a re-pull moves it; "" without a reference.
func runningImage(ref, id string) string {
	if ref == "" || strings.Contains(ref, "@") {
		return ref
	}
	short := strings.TrimPrefix(id, "sha256:")
	if len(short) > runningImageIDLen {
		short = short[:runningImageIDLen]
	}
	if short == "" {
		return ref
	}
	return ref + "@" + short
}

// runningImages reads what each service runs after a successful deploy; nil, never partial, when unavailable, so it never fails a deploy.
func (d *Deployer) runningImages(ctx context.Context, run stackRun) serviceImageByName {
	if d.outputter == nil {
		return nil
	}
	psLines, err := composeJSONRead[containerLine](ctx, d, run, "ps", "--format", "json", "--all")
	if err != nil {
		slog.Warn("could not read running services, version delta falls back to compose references",
			"stack", run.stack.Name, "err", err)
		return nil
	}
	imgLines, err := composeJSONRead[imageLine](ctx, d, run, "images", "--format", "json")
	if err != nil {
		slog.Warn("could not read running images, version delta falls back to compose references",
			"stack", run.stack.Name, "err", err)
		return nil
	}

	// Container name → image id, the half `ps` does not report.
	idByContainer := make(map[string]string, len(imgLines))
	for _, l := range imgLines {
		if l.ContainerName != "" {
			idByContainer[l.ContainerName] = l.ID
		}
	}

	images := make(serviceImageByName, len(psLines))
	for _, l := range psLines {
		if l.Service == "" || l.isOneOff() {
			continue
		}
		// Several containers per service (a canary) run the same image, so last-one-wins is stable.
		if ref := runningImage(l.Image, idByContainer[l.Name]); ref != "" {
			images[l.Service] = ref
		}
	}
	return images
}

// composeJSONRead runs a `docker compose … --format json` read for the stack and parses it into T.
// It repeats within one deploy, so compose's warnings stay out of the log; a failure names its cause instead.
func composeJSONRead[T any](ctx context.Context, d *Deployer, run stackRun, args ...string) ([]T, error) {
	dir, env, argv, err := d.composeCommand(run, args...)
	if err != nil {
		return nil, err
	}
	out, err := d.outputter.OutputEnv(command.WithQuietStderr(ctx), dir, env, "docker", argv...)
	if err != nil {
		return nil, withFailureCause(err)
	}
	return parseComposeJSON[T](out)
}

// runningImageDelta returns the version changes, and false without a baseline (the caller keeps the compose delta).
// A baseline service missing from ps is removed only if gone from cf too; a nil cf keeps the raw delta.
func runningImageDelta(current, previous serviceImageByName, cf *composeFile) ([]events.ServiceImageChange, bool) {
	if len(current) == 0 || len(previous) == 0 {
		return nil, false
	}
	changes := imageChanges(current, previous)
	if cf != nil {
		changes = slices.DeleteFunc(changes, func(c events.ServiceImageChange) bool {
			_, declared := cf.Services[c.Service]
			return c.New == "" && declared
		})
	}
	return changes, true
}
