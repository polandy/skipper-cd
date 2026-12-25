p='docs/dev/e2e-tests.md'; s=open(p).read()
def rep(a,b):
    global s
    assert s.count(a)==1,a
    s=s.replace(a,b)
def block(start,end,new):
    global s
    i=s.index(start); j=s.index(end,i)
    s=s[:i]+new+s[j:]
def row(mask,new):
    global s
    lines=s.split('\n')
    hits=[i for i,l in enumerate(lines) if l.startswith('| **%s** |'%mask)]
    assert len(hits)==1,(mask,hits)
    lines[hits[0]:hits[0]+1]=new
    s='\n'.join(lines)

rep("""— head (name and actions), verdict, facts, and one tab of Containers · History ·
Triggers (""", """— head (name and actions), verdict, facts, and one tab of Containers · History ·
Logs · Setup (""")
rep("Containers (`aria-selected`, `health-panel`), a parked one on Triggers", "Containers (`aria-selected`, `health-panel`), a parked one on Setup")
block("- **UBC3 — One order for the head.**", "- **UBC5 — ", """- **UBC3 — One order for the head.** `web`'s actions read app link · Show in
  Deploys · close, in DOM order, once the app-link poll has landed (the positive
  signal the comparison waits on); `api`'s read Show in Deploys · close — an
  action that does not apply is absent.
""")
rep("History and Triggers each replace\n  the one pane.", "History and Setup each replace\n  the one pane.")
block("- **UBC10 — The Hooks pane is named.**", "- **UBC11 — ", "")
rep("`#stacks/wip?tab=nope` opens `wip` on its default Triggers tab and the hash", "`#stacks/wip?tab=nope` opens `wip` on its default Setup tab and the hash")
rep("""- **UBC18 — Unhealthy.** Three headings and one button; **Open the logs** opens
  the `clog-panel`.""", """- **UBC18 — Unhealthy.** Three headings and one button; **Open the logs**
  switches to the Logs tab, which holds the `clog-panel`.""")
block("- **UBC26 — Log stays open.**", "- **UBC27 — ", "")
rep("""  on **Open the logs**.

### 4.64""", """  on **Open the logs**.
- **UBC28 — Four tabs.** `web` (with containers) and `db` (without) both read
  Containers · History · Logs · Setup, in that order.
- **UBC29 — Setup in words.** `web` declares a `pre_deploy` hook and
  `depends_on: [db]`, self-heal is on: the rows name the command, `Nothing runs
  after a deploy.`, the rollback and self-heal sentences, `Off: containers are
  replaced in place.`, `db`, and the footer says the settings live in Git.
- **UBC30 — Autosync from Setup.** The switch reads on; a click pauses the stack
  (`aria-checked=false`, `Paused: pushes wait`, the verdict `paused`), a second
  click resumes it.
- **UBC31 — The Logs tab.** It shows `web · all services` with the backlog and
  writes `?tab=logs`; choosing History removes the panel and closes its
  `EventSource` (`readyState` 2, the positive signal), and so does closing the
  detail.
- **UBC32 — A container's Logs button** on the Containers tab switches to the
  Logs tab with that one service selected.
- **UBC33 — Old links.** `#stacks/web?tab=rollout` opens the Setup tab.
- **UBC34 — 320 px.** Selecting Setup moves no tab, no tab label is clipped and
  nothing scrolls sideways or reaches past the viewport.
- **UBC35 — No containers.** The Logs tab of `db` reads `No container to read a
  log from.` and no `clog-panel` exists.
- **UBC36 — Phone.** At 390 px the Logs tab opens its log full screen; closing
  it returns to the Containers tab, which holds the focus.

### 4.64""")

rep("""- **UT2 — Per-container panel.** On the Containers tab of the stack's Stacks
  detail, clicking a `health-service` line's `clog-btn` opens that one service's
  log (scope `web / app`, no compose prefix).""", """- **UT2 — Per-container panel.** On the Containers tab of the stack's Stacks
  detail, clicking a `health-service` line's `clog-btn` switches to the Logs tab
  with that one service's log (scope `web / app`, no compose prefix).""")
rep("""- **UY2 — Toggle closed.** A second click on the same peer `clog-btn` closes the
  panel, like a local container log.""", """- **UY2 — Leaving closes.** Leaving the Logs tab closes the peer log, like a
  local one.""")
rep("""rebuilds the open peer panel; the open `clog-panel` moves into the rebuilt panel, still streaming and
  with its `clog-btn` still marked on, instead of vanishing with the old one.""", """rebuilds the open peer panel; the open `clog-panel` moves into the rebuilt panel, still streaming,
  instead of vanishing with the old one.""")
rep("The hooks UI surface: the per-stack **hooks badge** + command panel, the hook", "The hooks UI surface: the hook commands on the **Setup tab**, the hook")
rep("so the badge/phase\nnever appear in a baseline", "so the phase\nnever appears in a baseline") if "so the badge/phase\nnever appear in a baseline" in s else None
block("- **UU1 — Badge + panel.**", "- **UU2 — ", """- **UU1 — Hooks in Setup.** `web`'s Setup tab lists the two `pre_deploy` and the
  one `post_deploy` command verbatim; `api` (no hooks) reads that nothing runs
  before or after a deploy.
""")
rep("""deploying `web` row shows the `hook-phase` (`pre_deploy hook …`) and no
  `hooks-badge` (the pulse rides the Stacks detail, UU4).""", """deploying `web` row shows the `hook-phase` (`pre_deploy hook …`) and carries no
  hooks control (the pulse rides the Stacks detail, UU4).""")
block("- **UU4 — Phase in the roster.**", "\n### ", """- **UU4 — Phase in the roster.** The same running-hook phase renders on the
  Stacks `roster-row` for `web`, identical to the Deploys view. Once its detail
  panel opens, the **Setup** tab carries the pulse (`data-hook-active`) at once —
  a panel opened mid-hook must not wait for the next hookrun frame — and on it
  the **Before a deploy** row pulses and shows the phase with its logs icon.
- **UU5 — Rollout in Setup.** A stack with a `rollout` block: its Setup row reads
  `On for` the rolled services.
""")
rep("""- **UBE1 — The label names the rolled service in both views.** A pushed bump
  with a `starting` canary shows `rolling app` on the deploy row and, after a
  switch to Stacks, on the roster row;""", """- **UBE1 — The label names the rolled service in both views.** A pushed bump
  with a `starting` canary shows `rolling app` on the deploy row and, after a
  switch to Stacks, on the roster row and on the open stack's Setup row;""")

row('UU1',['| **UU1** | hook commands on the Setup tab | `uu-hooks.spec.ts` |'])
row('UU5',['| **UU5** | rolled services on the Setup tab | `uu-hooks.spec.ts` |'])
row('UY2',['| **UY2** | leaving the Logs tab closes the peer log | `uy-peer-logs.spec.ts` |'])
row('UBC1',['| **UBC1** | a healthy stack opens on Containers, a parked one on Setup | `ubc-stack-detail.spec.ts` |'])
row('UBC4',[])
row('UBC10',[])
row('UBC26',[])
titles={28:'four tabs in order',29:'Setup states hooks, rollback and self-heal in words',30:'the Autosync switch in Setup pauses the stack',31:'the Logs tab shows the stack’s log and leaving it stops the stream',32:'a container’s Logs button opens the Logs tab with that service selected',33:'an old link with ?tab=rollout opens Setup',34:'Setup fits at 320 px',35:'a stack without containers has no log to read',36:'on a phone closing the log returns to Containers'}
lines=s.split('\n'); i=[n for n,l in enumerate(lines) if l.startswith('| **UBC27** |')][0]
lines[i+1:i+1]=['| **UBC%d** | %s | `ubc-stack-detail.spec.ts` |'%(k,v) for k,v in titles.items()]
s='\n'.join(lines)
open(p,'w').write(s)
