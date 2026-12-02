package deploy

// RolloutRun is the SSE snapshot of the service a rollout is cutting over (ADR-0040); the zero value means none.
type RolloutRun struct {
	Stack   string `json:"stack"`
	Service string `json:"service"`
	Index   int    `json:"index"` // 1-based position among the stack's rolled services
	Total   int    `json:"total"` // number of rolled services
}

// CurrentRolloutRun returns the last published state, for a client connecting mid-rollout; concurrent-safe.
func (d *Deployer) CurrentRolloutRun() RolloutRun {
	if r := d.currentRolloutRun.Load(); r != nil {
		return *r
	}
	return RolloutRun{}
}

// publishRolloutRun records the state for late joiners and forwards it; the zero value clears it.
func (d *Deployer) publishRolloutRun(r RolloutRun) {
	if d.rolloutRunSink == nil {
		return
	}
	d.currentRolloutRun.Store(&r)
	d.rolloutRunSink(r)
}
