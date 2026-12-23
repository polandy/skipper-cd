package mcpserver

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polandy/skipper-cd/internal/config"
	"github.com/polandy/skipper-cd/internal/deploy"
	"github.com/polandy/skipper-cd/internal/deviation"
	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/logbuf"
	"github.com/polandy/skipper-cd/internal/nixos"
	"github.com/polandy/skipper-cd/internal/roster"
)

// The finding codes of skipper_explain, in the order the rules run.
const (
	codeConfigErrorSystem  = "config_error_system"
	codeConfigError        = "config_error"
	codeDisabled           = "disabled"
	codeNixOSUnitsFailed   = "nixos_units_failed"
	codeNixOSFailed        = "nixos_failed"
	codeHeldBeforeStart    = "held_before_start"
	codeHeldAfterStart     = "held_after_start"
	codeTimeoutBelowBudget = "timeout_below_budget"
	codeLastDeployFailed   = "last_deploy_failed"
	codeBlocked            = "blocked_by_dependency"
	codeAutosyncPaused     = "autosync_paused"
	codeQueued             = "queued"
	codeInCurrentRun       = "in_current_run"
	codeBootstrapRun       = "bootstrap_run"
	codeUnhealthy          = "unhealthy"
	codeChangedOnHost      = "changed_on_host"
	codeNeverDeployed      = "never_deployed"
	codeNothingUnusual     = "nothing_unusual"
)

// The sources a finding's evidence comes from.
const (
	sourceRoster   = "roster"
	sourceEvent    = "event"
	sourceHealth   = "health"
	sourceAutosync = "autosync"
	sourceQueue    = "queue"
	sourceRunPlan  = "run_plan"
	sourceLog      = "skipper_log"
)

const (
	// explainEvents is how many of the stack's newest deploy events the rules read.
	explainEvents = 10
	// explainLogLines is how many of the stack's newest skipper log lines the rules read.
	explainLogLines = 200
	// explainServices is how many deviating services the changed_on_host finding names and cites.
	explainServices = 5
)

var explainTool = mcp.Tool{
	Name: "skipper_explain",
	Description: "Why a stack is in its state, by fixed rules over skipper's state (no guessing): held before or after start, " +
		"still starting and not rolled back, a timeout below the compose healthcheck budget, a failed dependency, paused autosync, " +
		"a config error, a failed nixos-rebuild or containers changed on the host. Each finding cites its evidence; next_steps say what releases it. " +
		"skipper-mcp never retries or deploys.",
}

type explainIn struct {
	Stack string `json:"stack" jsonschema:"the stack to explain"`
	Host  string `json:"host,omitempty" jsonschema:"a peer host from skipper_overview hosts; empty means the instance skipper-mcp talks to"`
}

type explainOut struct {
	page
	Host      *hostBrief `json:"host,omitempty"`
	Stack     string     `json:"stack"`
	AsOf      time.Time  `json:"as_of"`
	Findings  []finding  `json:"findings"`
	NextSteps []string   `json:"next_steps,omitempty"`
}

// finding is one rule that matched, most decisive first.
type finding struct {
	Code     string     `json:"code"`
	Reason   string     `json:"reason"`
	Evidence []evidence `json:"evidence,omitempty"`
}

// evidence is one fact a finding rests on; Text holds untrusted text such as an event error.
type evidence struct {
	Source  string     `json:"source"`
	EventID int64      `json:"event_id,omitempty"`
	Field   string     `json:"field"`
	Value   string     `json:"value,omitempty"`
	Text    *Untrusted `json:"text,omitempty"`
}

func (o *explainOut) shrink() bool {
	for i := len(o.Findings) - 1; i >= 0; i-- {
		if halve(&o.Findings[i].Evidence) {
			return true
		}
	}
	return len(o.Findings) > 1 && halve(&o.Findings)
}

// explanation collects findings and next steps while the rules run.
type explanation struct {
	findings []finding
	steps    []string
}

func (x *explanation) add(code, reason string, ev ...evidence) {
	x.findings = append(x.findings, finding{Code: code, Reason: reason, Evidence: ev})
}

func (x *explanation) step(s string) {
	if !slices.Contains(x.steps, s) {
		x.steps = append(x.steps, s)
	}
}

func (t *tools) explain(ctx context.Context, in explainIn) (*explainOut, string, error) {
	v, err := t.view(ctx, in.Host)
	if err != nil {
		return nil, "", err
	}
	out, err := t.explainOn(ctx, v, in.Stack)
	if err != nil {
		return nil, "", err
	}
	return out, explainSummary(out) + v.hostNote() + ".", nil
}

// explainOn runs the rules for stack on view v.
func (t *tools) explainOn(ctx context.Context, v *view, stack string) (*explainOut, error) {
	in := explainIn{Stack: stack}
	x := &explanation{}
	discoveryFailed, configRow, err := t.discoveryFailed(ctx, v)
	if err != nil {
		return nil, err
	}
	if discoveryFailed {
		x.add(codeConfigErrorSystem, "The last stack discovery failed and no stack event is newer, so no stack deployed since.", eventError(*configRow))
		x.step("Fix the error the _config event names in skipper's host config or the deploy repo layout; the next sync discovers the stacks again.")
	}
	rows, err := t.rows(ctx, v, eventFilter{Stack: in.Stack, Limit: explainEvents})
	if err != nil {
		return nil, err
	}
	e, err := v.snap.entry(in.Stack)
	if err != nil {
		if !discoveryFailed && !configExcluded(rows, x) {
			return nil, err
		}
		return t.explained(v, in.Stack, x), nil
	}
	if e.Disabled {
		x.add(codeDisabled, "The stack is parked with disabled: true and deploys nothing.", evidence{Source: sourceRoster, Field: "disabled", Value: "true"})
		x.step("Remove disabled: true from the stack's entry in skipper's config to deploy it again.")
		return t.explained(v, e.Name, x), nil
	}
	if err := t.explainNixOS(ctx, v, x); err != nil {
		return nil, err
	}
	before := len(x.findings)
	failure := newestFailure(rows)
	t.explainHold(e, failure, x)
	logs, err := t.stackLog(ctx, v, e.Name)
	if err != nil {
		return nil, err
	}
	logs = since(logs, newestSuccess(rows))
	explainShortfalls(failure, logs, x)
	explainLastRow(e, rows, x)
	explainAutosync(v.snap, e.Name, x)
	explainBootstrap(logs, x)
	explainHealth(v.snap, e, x)
	explainDeviation(e, x)
	if len(x.findings) == before && !discoveryFailed {
		if e.LastStatus == "" {
			x.add(codeNeverDeployed, "No deploy of this stack is recorded yet.")
		} else {
			x.add(codeNothingUnusual, nothingUnusual(v, e.LastStatus), evidence{Source: sourceRoster, Field: "last_status", Value: string(e.LastStatus)})
		}
	}
	return t.explained(v, e.Name, x), nil
}

// nothingUnusual words the absence of findings; a peer view has no autosync, queue or log, so it claims only what it sees.
func nothingUnusual(v *view, last events.Status) string {
	if v.isPeer() {
		return "Nothing stands out: the last deploy was " + string(last) + " and nothing is held; autosync, queue and skipper's log are not visible for a peer host."
	}
	return "Nothing stands out: the last deploy was " + string(last) + ", nothing is held, paused or queued."
}

// explained finishes the answer as of the injected clock.
func (t *tools) explained(v *view, stack string, x *explanation) *explainOut {
	return &explainOut{Host: v.host, Stack: ident(stack), AsOf: t.now().UTC(), Findings: x.findings, NextSteps: x.steps}
}

// newestRow returns the newest deploy event of stack, nil when there is none.
func (t *tools) newestRow(ctx context.Context, v *view, stack string) (*row, error) {
	rows, err := t.rows(ctx, v, eventFilter{Stack: stack, Limit: 1})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// discoveryFailed reports whether the newest _config event is a failure no real stack's event has superseded; a resolution only clears a gauge.
func (t *tools) discoveryFailed(ctx context.Context, v *view) (bool, *row, error) {
	r, err := t.newestRow(ctx, v, config.ReservedConfigStackName)
	if err != nil || r == nil || r.Status != events.StatusFailed {
		return false, nil, err
	}
	rows, err := t.rows(ctx, v, eventFilter{Limit: explainEvents})
	if err != nil {
		return false, nil, err
	}
	for _, n := range rows {
		if !slices.Contains(systemStacks, n.Stack) && n.Timestamp.After(r.Timestamp) {
			return false, nil, nil
		}
	}
	for _, e := range v.snap.Stacks.Roster {
		if e.LastAt != nil && e.LastAt.After(r.Timestamp) {
			return false, nil, nil
		}
	}
	return true, r, nil
}

// proseNames keeps the names that fit proseNamePattern.
func proseNames(names []string) []string {
	var out []string
	for _, n := range names {
		if p := proseName(n); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// newestSuccess returns the time of the newest success among rows, zero when there is none.
func newestSuccess(rows []row) time.Time {
	for _, r := range rows {
		if r.Status == events.StatusSuccess {
			return r.Timestamp
		}
	}
	return time.Time{}
}

// since keeps the log lines written after t, so a warning a later success left behind is not reported.
func since(logs []logbuf.Entry, t time.Time) []logbuf.Entry {
	var out []logbuf.Entry
	for _, l := range logs {
		if l.Time.After(t) {
			out = append(out, l)
		}
	}
	return out
}

// configExcluded explains a stack missing from the roster whose newest event failed: its config entry excludes it.
func configExcluded(rows []row, x *explanation) bool {
	if len(rows) == 0 || rows[0].Status != events.StatusFailed {
		return false
	}
	x.add(codeConfigError, "The stack is excluded from deploys by a configuration error in its entry, so it is not in the roster.", eventError(rows[0]))
	x.step("Fix what the event error names (the stack's override in skipper's config, its compose file, an env_files or watch_dirs path); " +
		"skipper validates it again on every sync and skipper_stack_config_error clears once it loads.")
	return true
}

// explainNixOS reports a failed newest _nixos phase: units failed after the switch, or a rebuild that aborted the stack phase.
func (t *tools) explainNixOS(ctx context.Context, v *view, x *explanation) error {
	r, err := t.newestRow(ctx, v, config.ReservedStackName)
	if err != nil || r == nil || r.Status != events.StatusFailed {
		return err
	}
	if units, ok := nixos.ParseUnitsFailed(r.Error); ok {
		failed := "units failed"
		if names := proseNames(units); len(names) > 0 {
			failed = "these units failed: " + strings.Join(names, ", ")
		}
		x.add(codeNixOSUnitsFailed, "The last nixos-rebuild switch activated the new configuration, but "+failed+".", eventError(*r))
		x.step("The stack phase ran despite the failed units; check them with journalctl on the host. The next change to the nix files rebuilds again.")
		return nil
	}
	x.add(codeNixOSFailed, "The last nixos-rebuild failed, so no stack deployed in that run.", eventError(*r))
	x.step("Read the _nixos event (skipper_deploy with its id); the next sync retries the rebuild, and a commit to the nix files fixes a broken config.")
	return nil
}

// newestFailure returns the newest failed outcome among rows, nil when the newest outcomes are not failures.
func newestFailure(rows []row) *row {
	for i, r := range rows {
		if events.Repeatable(r.Status) {
			return &rows[i]
		}
		if r.Status == events.StatusSuccess {
			return nil
		}
	}
	return nil
}

// explainHold reports a held change: backing off before start, or held after its new version failed.
func (t *tools) explainHold(e roster.Entry, failure *row, x *explanation) {
	if e.Held == nil {
		return
	}
	held := []evidence{
		{Source: sourceRoster, Field: "held.since", Value: e.Held.Since.UTC().Format(time.RFC3339)},
		{Source: sourceRoster, Field: "held.status", Value: string(e.Held.Status)},
	}
	if !e.Held.RetryAt.IsZero() {
		held = append(held,
			evidence{Source: sourceRoster, Field: "held.attempts", Value: strconv.Itoa(e.Held.Attempts)},
			evidence{Source: sourceRoster, Field: "held.retry_at", Value: e.Held.RetryAt.UTC().Format(time.RFC3339)})
		x.add(codeHeldBeforeStart, fmt.Sprintf("The change failed before any container changed (pre_deploy, pull or build; attempt %d), so skipper backs off.",
			e.Held.Attempts), held...)
		if t.now().Before(e.Held.RetryAt) {
			x.step("skipper tries the change again on its own at " + e.Held.RetryAt.UTC().Format(time.RFC3339) + "; the third failure in a row holds it until a new commit.")
		} else {
			x.step("The backoff has passed: skipper tries the change again on the next sync; the third failure in a row holds it until a new commit.")
		}
		return
	}
	if failure != nil {
		held = append(held, eventError(*failure))
	}
	retry := "an operator retry (the stack's retry in the UI, or POST /api/stacks/" + url.PathEscape(e.Name) + "/retry) " +
		"deploys the same change once more; skipper-mcp never retries."
	commit := commitOrChange(proseName(e.Held.Commit))
	if e.Held.Attempts > 0 {
		held = append(held, evidence{Source: sourceRoster, Field: "held.attempts", Value: strconv.Itoa(e.Held.Attempts)})
		x.add(codeHeldBeforeStart, fmt.Sprintf("The change failed before any container changed (pre_deploy, pull or build) %d times in a row, so skipper stopped backing off and holds it.",
			e.Held.Attempts), held...)
		x.step("Push a fix, or revert " + commit + " in the deploy repo: a new commit releases the hold. Or " + retry)
		return
	}
	switch {
	case failure != nil && deploy.IsStillStarting(failure.Error):
		x.add(codeHeldAfterStart, "The new version did not turn healthy within the health gate's timeout; it is still running and was not rolled back, so the change is held.", held...)
		x.step("Once the containers are healthy, " + retry)
		x.step("Or push a fix, or revert " + commit + " in the deploy repo: a new commit releases the hold.")
	case e.Held.Status == events.StatusRolledBack:
		x.add(codeHeldAfterStart, "The new version failed after it started and was rolled back to the previous version, so the change is held.", held...)
		x.step("Push a fix, or revert " + commit + " in the deploy repo: a new commit releases the hold. Or " + retry)
	case e.Held.Status == events.StatusRolledBackUnhealthy:
		x.add(codeHeldAfterStart, "The new version failed after it started; it was rolled back, but the restored version failed its health gate too, so the change is held.", held...)
		x.step("Check the restored version first (skipper_container_logs); then push a fix, or revert " + commit + " in the deploy repo. Or " + retry)
	default:
		x.add(codeHeldAfterStart, "The new version failed after it started and is held; rollback is off or did not apply, so the failed containers are left running.", held...)
		x.step("Push a fix, or revert " + commit + " in the deploy repo: a new commit releases the hold. Or " + retry)
	}
}

// explainShortfalls reports every timeout key below the compose healthcheck budget, from the failure's error or a warning in the log.
func explainShortfalls(failure *row, logs []logbuf.Entry, x *explanation) {
	seen := map[string]bool{}
	report := func(s deploy.Shortfall, ev evidence) {
		if seen[s.Key] {
			return
		}
		seen[s.Key] = true
		key := ident(s.Key)
		x.add(codeTimeoutBelowBudget, fmt.Sprintf("%s is %ds, below the compose healthcheck budget of %ds, so the gate can give up before the containers turn healthy.",
			key, s.Seconds, s.Budget), ev)
		x.step(fmt.Sprintf("Set %s to at least %d in skipper's config for the stack, or remove it so the gate waits the budget.", key, s.Budget))
	}
	if failure != nil {
		for _, s := range deploy.ParseShortfalls(failure.Error) {
			report(s, eventError(*failure))
		}
	}
	for _, l := range logs {
		for _, s := range deploy.ParseShortfalls(l.Msg) {
			report(s, logEvidence(l))
		}
	}
}

// explainLastRow reports the newest event when it is a failure without a hold, or a block by a dependency.
func explainLastRow(e roster.Entry, rows []row, x *explanation) {
	if len(rows) == 0 {
		return
	}
	r := rows[0]
	switch {
	case r.Status == events.StatusBlocked:
		dep, _ := deploy.BlockedBy(r.Error)
		if dep = proseName(dep); dep == "" {
			x.add(codeBlocked, "The last run blocked this stack because a dependency failed.", eventError(r))
			x.step("The event error names the dependency; explain that stack first. This stack deploys with the next run once it succeeds.")
			return
		}
		x.add(codeBlocked, "The last run blocked this stack because its dependency "+dep+" failed.", eventError(r))
		x.step(`Explain the dependency first: skipper_explain with stack "` + dep + `". This stack deploys with the next run once it succeeds.`)
	case e.Held == nil && events.Repeatable(r.Status):
		x.add(codeLastDeployFailed, "The last deploy ended "+string(r.Status)+"; nothing is held, so skipper tries again on the next sync.", eventError(r))
		x.step("Read the deploy (skipper_deploy with its id) for the error, the diff and the commits behind it.")
	}
}

// explainAutosync reports a paused autosync and a queued change.
func explainAutosync(snap *snapshot, stack string, x *explanation) {
	if st := autosyncStateOf(snap, stack); st != nil && !st.Effective {
		x.add(codeAutosyncPaused, "Autosync is paused by "+pausedBy(st.Source)+", so pushed changes wait in the queue.",
			evidence{Source: sourceAutosync, Field: "source", Value: st.Source})
	}
	if q := snap.queued(stack); q != nil {
		x.add(codeQueued, fmt.Sprintf("A change waits in the queue at position %d since %s.", q.Position, q.Since.UTC().Format(time.RFC3339)),
			evidence{Source: sourceQueue, Field: "position", Value: strconv.Itoa(q.Position)})
		x.step("The queued change deploys once autosync is resumed for the stack.")
	}
	if snap.upcoming(stack) {
		x.add(codeInCurrentRun, "The stack is in the plan of the deploy run in progress.", evidence{Source: sourceRunPlan, Field: "upcoming", Value: ident(stack)})
		x.step("Wait for the run to finish; skipper_deploys shows its outcome.")
	}
}

func pausedBy(source string) string {
	switch source {
	case autosyncFromOverride:
		return "a UI override"
	case autosyncFromStack:
		return "the stack's autosync: false in skipper's config"
	}
	return "the global autosync setting"
}

// explainBootstrap reports a bootstrap run in the log: pull skipped, floating tags not moved.
func explainBootstrap(logs []logbuf.Entry, x *explanation) {
	i := slices.IndexFunc(logs, func(l logbuf.Entry) bool { return l.Msg == deploy.BootstrapPullSkipped })
	if i < 0 {
		return
	}
	x.add(codeBootstrapRun, "A deploy ran as a bootstrap run (state.yaml was empty): pull was skipped, so floating tags were not moved.", logEvidence(logs[i]))
	x.step("A later change to an image: reference pulls as usual.")
}

// explainHealth reports a stack that is not healthy, unless a hold already explains it.
func explainHealth(snap *snapshot, e roster.Entry, x *explanation) {
	if e.Held != nil || snap.Health == nil {
		return
	}
	h, ok := snap.Health.Stacks[e.Name]
	if !ok || h.Status != health.Unhealthy {
		return
	}
	var bad []string
	for _, s := range h.Services {
		if name := proseName(s.Name); name != "" && s.Status != health.Healthy {
			bad = append(bad, name+" "+string(s.Status))
		}
	}
	reason := "Health is " + string(h.Status)
	if len(bad) > 0 {
		reason += ": " + strings.Join(bad, ", ")
	}
	x.add(codeUnhealthy, reason+".", evidence{Source: sourceHealth, Field: "status", Value: string(h.Status)})
	x.step("skipper_container_logs for the stack shows why the containers are not healthy.")
}

// explainDeviation reports containers that are not what skipper deployed; image references stay out of the prose.
func explainDeviation(e roster.Entry, x *explanation) {
	if e.Deviation == nil || len(e.Deviation.Items) == 0 {
		return
	}
	items := e.Deviation.Items
	var services []string // in item order, each once
	kinds := map[string][]string{}
	for _, i := range items {
		if _, seen := kinds[i.Service]; !seen {
			services = append(services, i.Service)
		}
		kind := proseName(string(i.Kind))
		if kind == "" {
			kind = "changed"
		}
		kinds[i.Service] = append(kinds[i.Service], kind)
	}
	named := services[:min(len(services), explainServices)]
	var parts []string
	var ev []evidence
	for _, raw := range named {
		service := proseName(raw)
		if service == "" {
			service = "a service"
		}
		parts = append(parts, service+" ("+strings.Join(kinds[raw], ", ")+")")
		for _, i := range items {
			if i.Service == raw {
				ev = append(ev, evidence{Source: sourceRoster, Field: "deviation.items", Text: untrusted(srcContainerState, itemText(i))})
			}
		}
	}
	if more := len(services) - len(named); more > 0 {
		parts = append(parts, fmt.Sprintf("and %d more", more))
	}
	x.add(codeChangedOnHost, fmt.Sprintf("The running containers differ from what skipper deployed (since %s): %s. skipper corrected nothing.",
		e.Deviation.Since.UTC().Format(time.RFC3339), strings.Join(parts, ", ")), ev...)
	if slices.ContainsFunc(items, func(i deviation.Item) bool { return !i.Stays }) {
		x.step("To keep the change, put it into Git; otherwise the next deploy of this stack replaces it.")
	} else {
		x.step("To keep the change, put it into Git.")
	}
	if slices.ContainsFunc(items, func(i deviation.Item) bool { return i.Stays }) {
		x.step("A limit or network changed in place stays until its container is recreated.")
	}
}

// itemText lists the set fields of a deviation item, one per line.
func itemText(i deviation.Item) string {
	lines := []string{"service: " + i.Service, "kind: " + string(i.Kind)}
	if i.Deployed != "" {
		lines = append(lines, "deployed: "+i.Deployed)
	}
	if i.Running != "" {
		lines = append(lines, "running: "+i.Running)
	}
	if i.Stays {
		lines = append(lines, "stays: true")
	}
	return strings.Join(lines, "\n")
}

// stackLog returns the stack's newest skipper log lines, oldest first; a peer's log is not reachable.
func (t *tools) stackLog(ctx context.Context, v *view, stack string) ([]logbuf.Entry, error) {
	if v.isPeer() {
		return nil, nil
	}
	q := url.Values{"stack": {stack}, "level": {"info"}, "limit": {strconv.Itoa(explainLogLines)}}
	var entries []logbuf.Entry
	if err := t.opts.Client.get(ctx, pathLogs, q, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func eventError(r row) evidence {
	return evidence{Source: sourceEvent, EventID: r.ID, Field: "error", Value: string(r.Status), Text: untrusted(srcError, r.Error)}
}

func logEvidence(l logbuf.Entry) evidence {
	return evidence{Source: sourceLog, Field: "msg", Value: l.Time.UTC().Format(time.RFC3339), Text: untrusted(srcSkipperLog, l.Msg)}
}

// explainSummary names the stack and its most decisive finding.
func explainSummary(o *explainOut) string {
	stack := "the stack"
	if name := proseName(o.Stack); name != "" {
		stack = "stack " + name
	}
	if len(o.Findings) == 0 {
		return stack + ": no findings"
	}
	return fmt.Sprintf("%s: %s (%d findings)", stack, strings.TrimSuffix(o.Findings[0].Reason, "."), len(o.Findings))
}
