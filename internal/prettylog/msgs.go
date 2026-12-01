package prettylog

// Pretty-mode messages shared by emitter and matcher so they cannot drift (ADR-0042).
const (
	// MsgStacksResolved headers the startup/first-run stack roster.
	MsgStacksResolved = "stacks resolved"
	// MsgStackDiscovered is logged once per stack in the roster.
	MsgStackDiscovered = "stack discovered"
	// MsgStacksDisabled lists discovered but disabled stacks.
	MsgStacksDisabled = "stacks disabled"
	// MsgRunComplete summarizes one sync-and-deploy run's outcome counts.
	MsgRunComplete = "run complete"
)
