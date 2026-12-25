import re
p='internal/ui/UI_SPEC.md'; s=open(p).read()
def line_start(prefix, new):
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

line_start('- **Head** (`.dp-head`)', '- **Head** (`.dp-head`) — icon, name (and the host chip on a multi-host roster), then the actions that apply, **always in this order**: **Open app** (`app-link-btn`; an `<a target="_blank" rel="noopener">` for one discovered Traefik hostname, a `<button>` opening `app-link-pop` for several — ADR-0041; absent without a hostname, never a ghost) · **Show in Deploys** (`jump-btn`, the [cross-view jump](#cross-view-stack-jump); own stacks only) · **close** (`detail-close`). Labelled [buttons](#buttons) (secondary; **Show in …** and the icon-only close are ghost), not bare glyphs; on a phone and in the side column the labels of these panel actions drop and the glyphs stay (`.btn[data-action] .btn-lbl`). The app links are patched in place from the `app_links` snapshot (`data-links` keys the rendered set), so a link appearing never rebuilds an open panel.')
line_start('- **Tabs** (`.dp-tabs`, `role=tablist`', '''- **Tabs** (`.dp-tabs`, `role=tablist`; each `data-testid="detail-tab"`, `data-tab`, `aria-selected`) — always these four in this order, sharing the row equally (no tab scrolls away and selecting one moves none; up to 400 px the labels use `--fs-xs` so “Containers” and its count fit at 320 px): **Containers** (`containers`; the [service health](#stack-health) panel; counts the services, red when one is unhealthy; no count without services) · **History** (`history`; the [deploy-history](#deploy-history) panel, fetched on open; red `!` for a held or failed stack) · **Logs** (`logs`; the stack's [container log](#container-logs) embedded in the tab, or `No container to read a log from.`) · **Setup** (`setup`; see below). The panel opens on the tab that explains the row (`stackDefaultTab`): **History** after a held, failed or healed outcome, **Setup** for a parked or never-deployed stack, **Containers** otherwise — **Setup** instead when there are no containers. A container line's **Logs** button (Containers) switches to the Logs tab with that service selected. The panels inside a pane (`.dp-pane`) drop their own card chrome — the detail panel is the card.
- **Setup** (`setupRows` states it as data, `setupHTML` draws it) — one row per fact, label left and value right (stacked below 701 px), `data-testid="setup-row"` with `data-row`:

  | `data-row` | Label | Value |
  | --- | --- | --- |
  | `autosync` | Autosync | A switch (`setup-autosync`, `role=switch`) with `On: pushes deploy by themselves` or `Paused: pushes wait`, running the drawer's per-stack [flows](#autosync) (pause with Undo, resume asking first when a change waits), and below it `A pause set here lasts until skipper restarts.` A peer's stack has no switch; the primary fans in no peer autosync, so it reads `not known`. A parked stack reads `Parked in Git (disabled: true).` |
  | `pre_deploy` | Before a deploy | The hook commands, one per line in mono, or `Nothing runs before a deploy.` |
  | `post_deploy` | After a deploy | The hook commands, or `Nothing runs after a deploy.` |
  | `rollback` | If a new version fails | `always`: `skipper puts the old version back and holds the change.` · `never`: `The new version stays running; skipper does not roll this stack back.` · `patch_only`: `skipper puts the old version back only for a patch update; otherwise the new version stays running.` |
  | `self_heal` | Self-heal | `On: skipper corrects the stack when it stays unhealthy.` or `Off: skipper reports it and leaves it alone.` |
  | `rollout` | Rollout without downtime | `On for <service>, <service>` or `Off: containers are replaced in place.` |
  | `depends_on` | Waits for | The `depends_on` stacks, or `No other stack.` |
  | `triggers` | What triggers a deploy | The [change-detection](#change-detection) lead and file list |

  A footer reads `All of this except the pause is set in Git, not here.` An entry without a `rollback` policy (an older peer, a parked stack) reads `not known` for `rollback`, `self_heal` and `depends_on`. A running [hook](#running-hook-live) or [rollout](#rolling-service-live) shows its phase on its row.''')
rep('**Open the logs** (`logs`, `verdict-logs`; the same [log panel](#container-logs) as the head\'s Logs action, but it never closes a log already open)', '**Open the logs** (`logs`, `verdict-logs`; switches to the Logs tab)')
rep('(`data-testid="retry-btn"`', '(`data-testid="retry-btn"`') if False else None
# keyboard
rep(' — or `aria-label="Hooks"`/`"Rollout"` while the head\'s Hooks or Rollout pane is open', '')
rep('plus `?tab=<tab>` only once the reader moved off the default tab (`hooks`/`rollout` for the Hooks/Rollout panes)', 'plus `?tab=<tab>` (`containers`/`history`/`logs`/`setup`) only once the reader moved off the default tab. The values of the retired `triggers`, `hooks` and `rollout` tabs open Setup')
line_start("The [detail panel](#stack-detail-panel)'s **Triggers** tab", None) if False else None
rep("The [detail panel](#stack-detail-panel)'s **Triggers** tab (`data-testid=\"watched-panel\"`)", "The [detail panel](#stack-detail-panel)'s **Setup** row “What triggers a deploy” (`data-testid=\"watched-panel\"`)")
s='\n'.join(lines) if False else s
open(p,'w').write(s)
