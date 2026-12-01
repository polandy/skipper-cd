package prettylog

import (
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Basic 16-color SGR codes so the terminal theme remaps them.
const (
	ansiReset    = "\x1b[0m"
	ansiDim      = "\x1b[2m"
	ansiBold     = "\x1b[1m"
	ansiAccent   = "\x1b[36m" // cyan: system/lifecycle events (sync, webhook, startup)
	ansiSuccess  = "\x1b[32m" // green: deployed, self-heal restored
	ansiWarn     = "\x1b[33m" // yellow: queued/deferred
	ansiDanger   = "\x1b[31m" // red: failed, unhealthy
	ansiRollback = "\x1b[35m" // magenta: rolled back (recovered, but not the intended outcome)
)

func colorize(enabled bool, code, s string) string {
	if !enabled || code == "" || s == "" {
		return s
	}
	return code + s + ansiReset
}

// style is an anchor message's rendering: icon, color, nesting and optional body.
type style struct {
	glyph  string
	color  string
	indent bool
	gap    bool // blank line before this record — a new stack block starting
	body   func(attrs []attr, color bool) string
	// block renders newline-terminated extra lines below the record's own.
	block func(attrs []attr, color bool) string
}

// anchors duplicates message text on purpose; a drifted message falls back to the generic renderer.
var anchors = map[string]style{
	"starting deploy run":                             {glyph: "⇢", color: ansiAccent, gap: true, body: bodyStartingRun},
	"webhook accepted, starting deploy in background": {glyph: "⇢", color: ansiAccent, gap: true, body: bodyPlain("webhook received, deploying")},
	"pulling latest commits":                          {glyph: "⇢", color: ansiAccent, body: bodySync},
	"cloning repository":                              {glyph: "⇢", color: ansiAccent, body: bodySync},

	"deploying stack":               {glyph: "▸", body: bodyDeployingStack},
	"running deploy hook":           {glyph: "↳", indent: true, body: bodyDeployHook},
	"deploy complete":               {glyph: "✓", color: ansiSuccess, body: bodyDeployComplete},
	"deploy failed":                 {glyph: "✗", color: ansiDanger, body: bodyFailed("failed", ansiDanger)},
	"deploy failed but rolled back": {glyph: "↺", color: ansiRollback, body: bodyFailed("rolled back", ansiRollback)},
	"deploy failed, rollback ran but stack is still unhealthy":           {glyph: "↺", color: ansiDanger, body: bodyFailed("rolled back · still unhealthy", ansiDanger)},
	"skipping stack, no changes detected":                                {glyph: "▪", color: ansiDim, body: bodySkipped},
	"deploy deferred: autosync paused":                                   {glyph: "▪", color: ansiWarn, body: bodyDeferred},
	"self-heal: restoring stack to its deployed running state":           {glyph: "⟲", color: ansiSuccess, body: bodySelfHeal("self-heal: restoring")},
	"self-heal: stack restored":                                          {glyph: "⟲", color: ansiSuccess, body: bodySelfHeal("self-heal: restored")},
	"file changed":                                                       {glyph: "↳", indent: true, body: bodyFileChanged, block: blockDiff},
	"stack removed from the deploy set, its containers are left running": {glyph: "−", color: ansiRollback, body: bodyRemoved},

	"multi-host fan-in enabled": {glyph: "⇢", color: ansiAccent, body: bodyFanIn},
	"peer unreachable":          {glyph: "▲", color: ansiWarn, body: bodyPeer("unreachable", ansiWarn)},
	"peer reachable again":      {glyph: "✓", color: ansiSuccess, body: bodyPeer("reachable again", ansiSuccess)},
}

// render renders one record as a newline-terminated line.
func render(r slog.Record, attrs []attr, color bool) string {
	switch r.Message {
	case MsgRunComplete:
		glyph, code := runCompleteTone(attrs)
		return renderLine(r.Time, glyph, code, false, true, bodyRunComplete(attrs, color), color)
	case MsgStacksResolved:
		return renderLine(r.Time, "▣", ansiBold, false, true, bodyStacksResolved(attrs, color), color)
	case MsgStackDiscovered:
		return renderLine(r.Time, "◆", ansiAccent, false, false, bodyStackDiscovered(attrs, color), color)
	case MsgStacksDisabled:
		return renderLine(r.Time, "▪", ansiDim, false, false, bodyStacksDisabled(attrs, color), color)
	}
	if st, ok := anchors[r.Message]; ok {
		line := renderLine(r.Time, st.glyph, st.color, st.indent, st.gap, st.body(attrs, color), color)
		if st.block != nil {
			line += st.block(attrs, color)
		}
		return line
	}
	glyph, code := levelGlyph(r.Level)
	indent := hasKey(attrs, "stack")
	return renderLine(r.Time, glyph, code, indent, false, genericBody(r.Message, attrs, color), color)
}

func renderLine(t time.Time, glyph, code string, indent, gap bool, body string, color bool) string {
	var b strings.Builder
	if gap {
		b.WriteByte('\n')
	}
	b.WriteString(colorize(color, ansiDim, t.Format("15:04:05")))
	b.WriteString("  ")
	if indent {
		b.WriteString(colorize(color, ansiDim, "  ↳ "))
	} else {
		b.WriteString(colorize(color, code, glyph))
		b.WriteString(" ")
	}
	b.WriteString(body)
	b.WriteByte('\n')
	return b.String()
}

// levelGlyph is the fallback icon/color for any message not in anchors.
func levelGlyph(level slog.Level) (glyph, color string) {
	switch {
	case level >= slog.LevelError:
		return "✗", ansiDanger
	case level >= slog.LevelWarn:
		return "▲", ansiWarn
	case level >= slog.LevelInfo:
		return "·", ""
	default:
		return "·", ansiDim
	}
}

// genericBody renders message plus dim key=value attrs.
func genericBody(message string, attrs []attr, color bool) string {
	var b strings.Builder
	b.WriteString(message)
	for _, a := range attrs {
		fmt.Fprintf(&b, "%s", colorize(color, ansiDim, fmt.Sprintf("  %s=%s", a.key, a.val.String())))
	}
	return b.String()
}

func bodyPlain(text string) func([]attr, bool) string {
	return func([]attr, bool) string { return text }
}

func bodyStartingRun(attrs []attr, color bool) string {
	return colorize(color, ansiBold, "run starting") + colorize(color, ansiDim, "  · "+str(attrs, "stacks")+" stacks")
}

func bodySync(attrs []attr, color bool) string {
	branch := str(attrs, "branch")
	if branch == "" {
		return "sync"
	}
	return "sync" + colorize(color, ansiDim, "  branch="+branch)
}

// changeSummary counts changed files instead of listing them.
func changeSummary(files []string) string {
	switch len(files) {
	case 0:
		return "changed"
	case 1:
		return "changed · " + files[0]
	default:
		return fmt.Sprintf("changed · %d files", len(files))
	}
}

func bodyDeployingStack(attrs []attr, color bool) string {
	stack := colorize(color, ansiBold, str(attrs, "stack"))
	return stack + "  " + colorize(color, ansiDim, changeSummary(strSlice(attrs, "changed_files")))
}

func bodyDeployComplete(attrs []attr, color bool) string {
	return colorize(color, ansiBold, str(attrs, "stack")) + "  " + colorize(color, ansiSuccess, "deployed")
}

func bodyFailed(label, tone string) func([]attr, bool) string {
	return func(attrs []attr, color bool) string {
		line := colorize(color, ansiBold, str(attrs, "stack")) + "  " + colorize(color, tone, label)
		if e := str(attrs, "err"); e != "" {
			line += colorize(color, ansiDim, "  — "+e)
		}
		return line
	}
}

func bodySkipped(attrs []attr, color bool) string {
	return colorize(color, ansiDim, str(attrs, "stack")+"  unchanged, skipped")
}

// bodyRemoved narrates a stack leaving the deploy set.
func bodyRemoved(attrs []attr, color bool) string {
	return colorize(color, ansiBold, str(attrs, "stack")) + "  " +
		colorize(color, ansiRollback, "removed from the deploy set") +
		colorize(color, ansiDim, deletedSummary(strSlice(attrs, "changed_files"))+" · containers left running")
}

// deletedSummary is empty when the stack tracked nothing inside the repo.
func deletedSummary(files []string) string {
	switch len(files) {
	case 0:
		return ""
	case 1:
		return " · 1 file deleted"
	default:
		return fmt.Sprintf(" · %d files deleted", len(files))
	}
}

func bodyDeferred(attrs []attr, color bool) string {
	return colorize(color, ansiBold, str(attrs, "stack")) + "  " + colorize(color, ansiWarn, "deferred · autosync paused")
}

func bodySelfHeal(label string) func([]attr, bool) string {
	return func(attrs []attr, color bool) string {
		return colorize(color, ansiBold, str(attrs, "stack")) + "  " + colorize(color, ansiSuccess, label)
	}
}

// bodyDeployHook shows the 0-based index as a 1-based step.
func bodyDeployHook(attrs []attr, color bool) string {
	return colorize(color, ansiDim, fmt.Sprintf("%s [%d]", str(attrs, "phase"), intAttr(attrs, "index")+1))
}

func bodyFileChanged(attrs []attr, color bool) string {
	return colorize(color, ansiDim, str(attrs, "file"))
}

const diffIndent = "      "

// blockDiff prints the diff inline since the console cannot fetch it; upstream caps its size.
func blockDiff(attrs []attr, color bool) string {
	diff := str(attrs, "diff")
	if diff == "" {
		return ""
	}
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimRight(diff, "\n"), "\n") {
		b.WriteString(diffIndent)
		b.WriteString(colorize(color, diffLineColor(line), line))
		b.WriteByte('\n')
	}
	return b.String()
}

// Headers first, so `+++`/`---` read as metadata, not as changes.
func diffLineColor(line string) string {
	switch {
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		return ansiDim
	case strings.HasPrefix(line, "@@"):
		return ansiWarn
	case strings.HasPrefix(line, "+"):
		return ansiSuccess
	case strings.HasPrefix(line, "-"):
		return ansiDanger
	default:
		return ansiDim
	}
}

func bodyFanIn(attrs []attr, color bool) string {
	return colorize(color, ansiBold, "multi-host fan-in") +
		colorize(color, ansiDim, fmt.Sprintf("  · %s peers · poll %ss", str(attrs, "peers"), str(attrs, "poll_interval_seconds")))
}

// bodyPeer renders a peer reachability edge with the failure reason when going down.
func bodyPeer(label, tone string) func([]attr, bool) string {
	return func(attrs []attr, color bool) string {
		line := colorize(color, ansiBold, "peer "+str(attrs, "peer")) + "  " + colorize(color, tone, label)
		if e := str(attrs, "err"); e != "" {
			line += colorize(color, ansiDim, "  — "+e)
		}
		return line
	}
}

// runCompleteTone picks the icon/color from the worst outcome present.
func runCompleteTone(attrs []attr) (glyph, color string) {
	switch {
	case intAttr(attrs, "failed") > 0 || intAttr(attrs, "rolled_back_unhealthy") > 0:
		return "✗", ansiDanger
	case intAttr(attrs, "rolled_back") > 0:
		return "↺", ansiRollback
	case intAttr(attrs, "deployed") > 0:
		return "✓", ansiSuccess
	default:
		return "·", ansiDim
	}
}

func bodyRunComplete(attrs []attr, color bool) string {
	type part struct {
		n     int64
		label string
		tone  string
	}
	order := []part{
		{intAttr(attrs, "deployed"), "deployed", ansiSuccess},
		{intAttr(attrs, "rolled_back"), "rolled back", ansiRollback},
		{intAttr(attrs, "rolled_back_unhealthy"), "rolled back · unhealthy", ansiDanger},
		{intAttr(attrs, "queued"), "queued", ansiWarn},
		{intAttr(attrs, "blocked"), "blocked", ansiWarn},
		{intAttr(attrs, "held"), "held", ansiWarn},
		{intAttr(attrs, "removed"), "removed", ansiDim},
		{intAttr(attrs, "skipped"), "skipped", ansiDim},
		{intAttr(attrs, "failed"), "failed", ansiDanger},
	}
	var parts []string
	for _, p := range order {
		if p.n == 0 {
			continue
		}
		parts = append(parts, colorize(color, p.tone, fmt.Sprintf("%d %s", p.n, p.label)))
	}
	if len(parts) == 0 {
		return colorize(color, ansiDim, "run complete · no changes")
	}
	return colorize(color, ansiBold, "run complete") + "  " + strings.Join(parts, colorize(color, ansiDim, " · "))
}

func bodyStacksResolved(attrs []attr, color bool) string {
	return colorize(color, ansiBold, "stacks") + colorize(color, ansiDim, "  · "+str(attrs, "stacks")+" discovered")
}

func bodyStacksDisabled(attrs []attr, color bool) string {
	names := strSlice(attrs, "stacks")
	return colorize(color, ansiDim, fmt.Sprintf("parked · disabled: %s", strings.Join(names, ", ")))
}

func bodyStackDiscovered(attrs []attr, color bool) string {
	name := colorize(color, ansiBold, str(attrs, "stack"))

	hooks := "—"
	pre, post := intAttr(attrs, "pre_deploy_hooks"), intAttr(attrs, "post_deploy_hooks")
	if pre+post > 0 {
		var hp []string
		if pre > 0 {
			hp = append(hp, fmt.Sprintf("pre_deploy·%d", pre))
		}
		if post > 0 {
			hp = append(hp, fmt.Sprintf("post_deploy·%d", post))
		}
		hooks = strings.Join(hp, " ")
	}

	watch := "—"
	if dirs := strSlice(attrs, "watch_dirs"); len(dirs) > 0 {
		watch = strings.Join(dirs, ", ")
	}

	return name + colorize(color, ansiDim, fmt.Sprintf("  hooks %s   watch %s", hooks, watch))
}
