package deploy

// HookRun is the SSE snapshot of the executing deploy hook (ADR-0038); the zero value means none.
type HookRun struct {
	Stack string `json:"stack"`
	Phase string `json:"phase"` // "pre_deploy" | "post_deploy"
	Index int    `json:"index"` // 1-based position of the running command
	Total int    `json:"total"` // number of commands in this phase
}

// CurrentHookRun returns the last published state, for a client connecting mid-deploy; concurrent-safe.
func (d *Deployer) CurrentHookRun() HookRun {
	if h := d.currentHookRun.Load(); h != nil {
		return *h
	}
	return HookRun{}
}

// publishHookRun records the state for late joiners and forwards it; the zero value clears it.
func (d *Deployer) publishHookRun(h HookRun) {
	if d.hookRunSink == nil {
		return
	}
	d.currentHookRun.Store(&h)
	d.hookRunSink(h)
}
