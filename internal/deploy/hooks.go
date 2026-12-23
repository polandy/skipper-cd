package deploy

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/polandy/skipper-cd/internal/command"
)

// Hook phase names: injected as SKIPPER_HOOK and used in error/log messages.
const (
	hookPhasePre  = "pre_deploy"
	hookPhasePost = "post_deploy"
)

// runHooks runs the phase's commands via `sh -c` in the project directory, stopping at the first failure (ADR-0038).
func (d *Deployer) runHooks(ctx context.Context, run stackRun, phase string, cmds []string) error {
	if len(cmds) == 0 {
		return nil
	}
	env, err := d.resolveEnv(run)
	if err != nil {
		return err
	}
	env = append(env, "SKIPPER_STACK="+run.stack.Name, "SKIPPER_HOOK="+phase)
	env = append(env, run.hookEnv...)
	ctx = command.WithStack(ctx, run.stack.Name) // attribute hook output to the stack in the log
	timeout := time.Duration(run.stack.Hooks.TimeoutSeconds) * time.Second
	defer d.publishHookRun(HookRun{}) // clear the indicator when the phase finishes, pass or fail
	for i, cmd := range cmds {
		d.publishHookRun(HookRun{Stack: run.stack.Name, Phase: phase, Index: i + 1, Total: len(cmds)})
		slog.Info("running deploy hook", "stack", run.stack.Name, "phase", phase, "index", i)
		if err := d.runHook(ctx, run.effectiveProjectDir(), env, timeout, cmd); err != nil {
			return fmt.Errorf("%s hook %d (%q): %w", phase, i+1, cmd, err)
		}
	}
	return nil
}

// runHook runs one hook; split out so each timeout context is released per iteration.
func (d *Deployer) runHook(ctx context.Context, dir string, env []string, timeout time.Duration, cmd string) error {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return withFailureCause(d.runner.Run(ctx, dir, env, "sh", "-c", cmd))
}
