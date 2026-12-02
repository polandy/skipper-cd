package deploy

import "github.com/polandy/skipper-cd/internal/config"

// LogComposeInvocation returns the dir, env and leading compose args for a known stack, exactly as a deploy would target it (Invariants 1, 6); ok is false for an unknown stack.
func (d *Deployer) LogComposeInvocation(cfg *config.Config, name string) (dir string, env, composeArgs []string, ok bool, err error) {
	stack, ok := d.effectiveStack(cfg, name)
	if !ok {
		return "", nil, nil, false, nil
	}
	baseEnv, err := BaseEnv(cfg.VarsFile)
	if err != nil {
		return "", nil, nil, false, err
	}
	run := newStackRun(stack, cfg.StacksBaseDir, baseEnv)
	env, err = d.resolveEnv(run)
	if err != nil {
		return "", nil, nil, false, err
	}
	dir, composeArgs = run.composeInvocation()
	return dir, env, composeArgs, true, nil
}
