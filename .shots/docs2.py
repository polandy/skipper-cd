p='internal/ui/UI_SPEC.md'; s=open(p).read()
def line(prefix, new):
    global s
    lines=s.split('\n')
    hits=[i for i,l in enumerate(lines) if l.startswith(prefix)]
    assert len(hits)==1,(prefix,len(hits))
    lines[hits[0]:hits[0]+1]=new.split('\n') if new is not None else []
    s='\n'.join(lines)
def rep(a,b):
    global s
    assert s.count(a)==1,a
    s=s.replace(a,b)

line('- **Stacks view** — the [detail panel](#stack-detail-panel)', '- **Stacks view** — embedded in the **Logs** tab of the [detail panel](#stack-detail-panel) (all services; the chips narrow). The verdict\'s **Open the logs** switches to that tab, and each container line\'s button on the Containers tab switches to it with that service selected.')
rep('Clicking it opens a panel (`clog-panel`) that trails the row/line it was opened from and streams', 'The panel (`clog-panel`) trails the row/line it was opened from — in the Logs tab it sits in the tab (`data-clog-slot`), opens when the tab is shown and closes when the tab, the detail panel or the view is left — and streams')
rep('**Row rebuilds.** A snapshot', '**Row rebuilds.** A Logs tab\'s log moves into the rebuilt tab, stream and chip selection untouched; it closes when the stack has no containers any more. For the other logs, a snapshot')
rep('Closing returns the focus to the button that opened the log, when it is still there.', 'Closing returns the focus to the button that opened the log, when it is still there; closing a Logs tab\'s log returns to the Containers tab and focuses it. An embedded log on a larger screen is not closed by `Esc`: `Esc` only leaves full screen, and otherwise does what it does elsewhere on the page.')

a=s.index('### Hooks badge + panel (defined)'); b=s.index('### Running hook (live)')
s=s[:a]+'''### Hook commands (defined)

The configured commands are on the [Setup tab](#stack-detail-panel) of the stack: **Before a deploy** lists `pre_deploy`, **After a deploy** lists `post_deploy`, each command a monospace line (`data-testid="hooks-cmd"`, prefixed with a `$`) shown verbatim (a repo-controlled string → rendered as literal text, never markup).

The text comes from the `hooks` field on the [`stacks`](#event-lifecycle-sse) snapshot's roster entry (`{pre_deploy: [...], post_deploy: [...]}`, absent when none) — so the tab needs **no fetch and no endpoint**. Hook command lines are tiny and static, unlike the lazy-fetched audit/container-logs, so inlining them is the simpler pick.

'''+s[b:]
rep("and an open Stacks detail's Hooks action gains an **active/pulsing** state (`data-hook-active`) so the badge that says \"this stack has hooks\" also says \"one is running now\" — set as the panel opens, so one opened mid-hook carries it at once. Rows carry no hooks control, so the phase sub-label is the row's cue.", "and an open Stacks detail pulses its **Setup** tab (`data-hook-active`); on the Setup tab the running phase's row pulses too and carries the same phase sub-label with its logs icon — set as the panel opens, so one opened mid-hook carries it at once. Rows carry no hooks control, so the phase sub-label is the row's cue.")
rep("The running-hook phase carries a **logs icon**", "The running-hook phase carries a **logs icon**") if False else None
rep("Clicking it opens the container-logs panel **in a second \"skipper\" mode**, inline on the same page trailing the row:", "Clicking it opens the container-logs panel **in a second \"skipper\" mode**, inline on the same page trailing the row (below the detail panel when clicked on a Setup row, so a re-render of the panel keeps it):")

a=s.index('### Rollout badge + panel (defined)'); b=s.index('### Rolling service (live)')
s=s[:a]+'''### Rolled services (defined)

The [Setup tab](#stack-detail-panel)'s **Rollout without downtime** row reads `On for <service>, <service>` (each name `data-testid="rollout-service"`, rendered as literal text — the names are repo-controlled) or `Off: containers are replaced in place.`

The service list comes from the `rollout` field on the [`stacks`](#event-lifecycle-sse) snapshot's roster entry (`{services: [...]}`, absent when none) — so the tab needs **no fetch and no endpoint**, like the [hook commands](#deploy-hooks).

'''+s[b:]
rep("in the same slot and style as the [running-hook](#running-hook-live) phase", "also on the open stack's Setup row, in the same slot and style as the [running-hook](#running-hook-live) phase")

line('| `watched-panel` |', '| `watched-panel` | [Change-detection](#change-detection) block — the Setup tab\'s “What triggers a deploy” row | `data-watched-for` = stack; from the `stacks` snapshot, no fetch |')
line('| `hooks-badge` |', None)
line('| `hooks-panel` |', None)
line('| `hooks-cmd` |', '| `hooks-cmd` | A configured hook command line on a Setup row | Verbatim (`$`-prefixed), rendered as literal text |')
line('| `rollout-badge` |', None)
line('| `rollout-panel` |', None)
line('| `rollout-service` |', '| `rollout-service` | A rolled service name on the Setup rollout row | Rendered as literal text |\n| `setup-row` | One row of the Setup tab | `data-row` = `autosync`/`pre_deploy`/`post_deploy`/`rollback`/`self_heal`/`rollout`/`depends_on`/`triggers`; `data-hook-active` while its hook runs |\n| `setup-autosync` | The Setup tab\'s autosync switch | `role=switch`, `aria-checked`, `data-stack`; own stacks only, not parked |\n| `logs-tab` | The Logs tab\'s content | Holds the log\'s slot (`data-clog-slot`), or the no-container text |')
rep('`data-tab` = the open tab (`containers`/`history`/`triggers`/`hooks`;', '`data-tab` = the open tab (`containers`/`history`/`logs`/`setup`;')
rep("On each `health-service` line, and as either detail panel's Logs head action", "On each `health-service` line, and as the deploy detail's Logs head action")
rep("`detail head actions, panel close", "`detail head actions, panel close") if False else None
open(p,'w').write(s)
