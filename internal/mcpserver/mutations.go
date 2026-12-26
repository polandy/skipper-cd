package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/autosync"
)

// The two mutating tools, registered only with --allow-mutations (ADR-0075); each call waits for the user's confirmation.
var (
	retryTool = mcp.Tool{
		Name: "skipper_retry",
		Description: "Asks skipper for one more attempt at a stack's held change; skipper's next run makes it. " +
			"Only for a stack skipper_stack shows as held and whose autosync is not paused. The user confirms every call; the answer says whether skipper accepted it.",
	}
	autosyncTool = mcp.Tool{
		Name: "skipper_autosync",
		Description: "Turns autosync on or off for every stack (scope global) or one stack (scope stack), e.g. to stop a failure loop. " +
			"The override is not persistent: a skipper restart drops it. Turning it on deploys the changes waiting in the queue. " +
			"The user confirms every call.",
	}
)

// Audit outcomes of a mutating call; failed is a confirmed write skipper did not take.
const (
	outcomeApplied      = "applied"
	outcomeFailed       = "failed"
	outcomeNotConfirmed = "not_confirmed"
	outcomeRefused      = "refused"
	outcomeAsked        = "asked"
)

// Autosync scopes, as POST /api/autosync names them.
const (
	scopeGlobal = "global"
	scopeStack  = "stack"
)

// mutation computes a mutating tool's answer, asking the user through c before any write.
type mutation[In any, Out sized] func(ctx context.Context, c *confirmer, in In) (Out, string, error)

// addMutation registers a mutating tool whose answer is cleaned, size-capped and audited with its outcome.
func addMutation[In any, Out sized](s *mcp.Server, t *tools, tool mcp.Tool, idempotent bool, m mutation[In, Out]) {
	tool.Annotations = &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: idempotent, OpenWorldHint: new(false)}
	mcp.AddTool(s, &tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		var zero Out
		c, err := newConfirmer(req, t.confirmKey, t.spent, t.opts.Now, tool.Name, in)
		if err != nil {
			return nil, zero, err
		}
		h := func(ctx context.Context, in In) (Out, string, error) { return m(ctx, c, in) }
		out, summary, body, err := run(ctx, t.opts, tool.Name, in, h, resultSize)
		if err != nil {
			return nil, zero, err
		}
		if c.ask != nil {
			return c.result(), zero, nil
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: textOf(summary, body)}}}, out, nil
	})
}

// confirmable returns stack when it can stand in a confirmation exactly as skipper names it.
func confirmable(stack string) (string, error) {
	if name := proseName(stack); name != "" {
		return name, nil
	}
	return "", fmt.Errorf("stack %q is not a plain name (letters, digits, '.', '_', '@', '-'), so it cannot be shown for confirmation; use the web UI", ident(stack))
}

type retryIn struct {
	Stack string `json:"stack" jsonschema:"stack name as skipper_overview lists it"`
}

type retryOut struct {
	page
	Stack   string   `json:"stack"`
	Applied bool     `json:"applied"`
	Reason  string   `json:"reason,omitempty"`
	Held    *heldOut `json:"held,omitempty"`
	result  string
}

func (o *retryOut) shrink() bool { return false }

func (o *retryOut) outcome() string {
	if o == nil {
		return ""
	}
	return o.result
}

func (t *tools) retry(ctx context.Context, c *confirmer, in retryIn) (*retryOut, string, error) {
	snap, err := t.opts.Client.snapshot(ctx)
	if err != nil {
		return nil, "", err
	}
	e, err := snap.entry(in.Stack)
	if err != nil {
		return nil, "", err
	}
	stack, err := confirmable(e.Name)
	if err != nil {
		return nil, "", err
	}
	out := &retryOut{Stack: stack, Held: heldOf(e.Held), result: outcomeRefused}
	if e.Held == nil {
		out.Reason = "stack " + stack + " has no held change; a retry applies only to a held change"
		return out, "retry refused: " + stack + " has no held change", nil
	}
	if st := snap.autosyncOf(e.Name); st != nil && !st.Effective {
		out.Reason = "autosync is paused for " + stack + "; the change stays held until autosync is resumed and the retry is asked for again"
		return out, "retry refused: autosync is paused for " + stack, nil
	}
	v, why, err := c.confirm(ctx, retryQuestion(stack, out.Held))
	switch {
	case err != nil:
		return nil, "", err
	case v == asking:
		out.result = outcomeAsked
		return out, "", nil
	case v == notConfirmed:
		out.result, out.Reason = outcomeNotConfirmed, why+"; nothing was sent to skipper"
		return out, "retry of " + stack + " not sent: " + why, nil
	}
	err = t.opts.Client.post(ctx, pathStacks+e.Name+pathRetry, struct{}{}, nil)
	if errors.Is(err, errConflict) {
		out.Reason = "skipper has no held change for " + stack + " any more (a new commit, a revert or another retry released it), or autosync was paused meanwhile"
		return out, "retry of " + stack + " refused by skipper", nil
	}
	if err != nil {
		out.result = outcomeFailed
		return out, "", err
	}
	out.result, out.Applied = outcomeApplied, true
	return out, "retry of " + stack + " requested; skipper's next run makes the attempt", nil
}

// retryQuestion asks for one retry, naming the held change by its plain-name commit only.
func retryQuestion(stack string, h *heldOut) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Retry the held change of stack %s", stack)
	if commit := proseName(h.Commit); commit != "" {
		fmt.Fprintf(&b, " (commit %s)", commit)
	}
	fmt.Fprintf(&b, ", held since %s as %s? skipper's next run deploys it once more.", h.Since.Format(time.RFC3339), h.Status)
	return b.String()
}

type autosyncIn struct {
	Scope   string `json:"scope" jsonschema:"global for every stack, stack for one"`
	Stack   string `json:"stack,omitempty" jsonschema:"the stack, required with scope stack and empty with scope global"`
	Enabled bool   `json:"enabled" jsonschema:"true turns autosync on, false pauses it"`
}

type autosyncOut struct {
	page
	Scope     string `json:"scope"`
	Stack     string `json:"stack,omitempty"`
	Enabled   bool   `json:"enabled"`
	Applied   bool   `json:"applied"`
	Reason    string `json:"reason,omitempty"`
	Effective *bool  `json:"effective,omitempty"`
	// StacksDiffering lists, after a global change, the stacks whose own config or override keeps them on the other value.
	StacksDiffering []string `json:"stacks_differing,omitempty"`
	result          string
}

func (o *autosyncOut) shrink() bool { return halve(&o.StacksDiffering) }

func (o *autosyncOut) outcome() string {
	if o == nil {
		return ""
	}
	return o.result
}

func (t *tools) autosync(ctx context.Context, c *confirmer, in autosyncIn) (*autosyncOut, string, error) {
	if err := checkAutosyncArgs(in); err != nil {
		return nil, "", err
	}
	snap, err := t.opts.Client.snapshot(ctx)
	if err != nil {
		return nil, "", err
	}
	if snap.Autosync == nil {
		return nil, "", errors.New("skipper published no autosync state; nothing to change")
	}
	target, name := "every stack", ""
	if in.Scope == scopeStack {
		e, err := snap.entry(in.Stack)
		if err != nil {
			return nil, "", err
		}
		if name, err = confirmable(e.Name); err != nil {
			return nil, "", err
		}
		target = "stack " + name
	}
	out := &autosyncOut{Scope: in.Scope, Stack: name, Enabled: in.Enabled, result: outcomeNotConfirmed}
	v, why, err := c.confirm(ctx, autosyncQuestion(target, in.Enabled))
	switch {
	case err != nil:
		return nil, "", err
	case v == asking:
		out.result = outcomeAsked
		return out, "", nil
	case v == notConfirmed:
		out.Reason = why + "; nothing was sent to skipper"
		return out, "autosync for " + target + " unchanged: " + why, nil
	}
	var after autosync.Snapshot
	if err := t.opts.Client.post(ctx, pathAutosync, autosyncIn{Scope: in.Scope, Stack: name, Enabled: in.Enabled}, &after); err != nil {
		out.result = outcomeFailed
		return out, "", err
	}
	out.result, out.Applied = outcomeApplied, true
	out.Effective = effectiveAfter(after, in.Scope, name)
	if in.Scope == scopeGlobal {
		for _, s := range after.Stacks {
			if s.Effective != after.Global {
				out.StacksDiffering = append(out.StacksDiffering, ident(s.Name))
			}
		}
	}
	if out.Effective == nil {
		return out, fmt.Sprintf("autosync for %s set; skipper's answer does not list the stack", target), nil
	}
	return out, fmt.Sprintf("autosync for %s is now %s until skipper restarts", target, onOff(*out.Effective)), nil
}

// effectiveAfter is the value skipper reports for the scope after the change, nil when its answer does not list the stack.
func effectiveAfter(after autosync.Snapshot, scope, stack string) *bool {
	if scope == scopeGlobal {
		return &after.Global
	}
	for _, s := range after.Stacks {
		if s.Name == stack {
			return &s.Effective
		}
	}
	return nil
}

// checkAutosyncArgs refuses a scope and stack that do not go together, before anything is read.
func checkAutosyncArgs(in autosyncIn) error {
	switch in.Scope {
	case scopeGlobal:
		if in.Stack != "" {
			return fmt.Errorf("scope %q applies to every stack; leave stack empty, or use scope %q", scopeGlobal, scopeStack)
		}
	case scopeStack:
		if in.Stack == "" {
			return fmt.Errorf("stack is required with scope %q", scopeStack)
		}
	default:
		return fmt.Errorf("scope %q: want %q or %q", ident(in.Scope), scopeGlobal, scopeStack)
	}
	return nil
}

// autosyncQuestion asks for the override and says what it does and how long it lasts.
func autosyncQuestion(target string, enabled bool) string {
	effect := "Changes pushed meanwhile wait in the queue."
	if enabled {
		effect = "skipper then deploys the changes waiting in the queue."
	}
	return fmt.Sprintf("Turn autosync %s for %s? %s The override lasts until skipper restarts.", onOff(enabled), target, effect)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
