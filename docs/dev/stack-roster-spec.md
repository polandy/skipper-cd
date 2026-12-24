# Stacks roster tab

Status: implemented, living reference — kept in sync with the Stacks view.

The deploy table is an **event log** — it shows only stacks that emitted an
event this session (plus persisted history), and by design a disabled or
never-deployed stack has no row (see `internal/ui/UI_SPEC.md`). Stack discovery
(ADR-0034) made the *full set of stacks skipper owns* an authoritative, known
quantity (`Deployer.CurrentStacks()`), so the UI can now answer questions the
event log can't: **what stacks exist, which have never deployed, which are
parked, and what each one's last outcome was.**

The **Stacks** view is a third top-level view (header switcher:
`Deploys / Stacks / Logs`) that renders that inventory. It is pure
visualization — no trigger/edit (see the project's viz-only scope).

## Data source

Two facts per stack, merged:

- **Membership + config** — the effective stack set via `stackViews.effective()`
  (`CurrentStacks()` in discovery mode, the host `stacks:` list in host-list
  mode), so the tab works in both modes. `disabled: true` names come from
  `CurrentDisabledStacks()`.
- **Last outcome** — the newest `audit.Record` per stack
  (`auditLog.Stack(name, 1)`, ADR-0033): terminal status, timestamp, commit
  SHA. A stack with no audit record has **never deployed**.

No new persistence and no new poll: both sources already exist.

A third, optional fact rides along: whether the stack's change is **held**
(ADR-0062), from `Deployer.HeldStacks()`, which the deployer publishes after
every run and seeds from `state.yaml` at startup. `State.WithHeld` marks those
entries (`held: {since, status, commit}`), and the Stacks view renders them as a
tag on the row, with the retry button in the stack's detail.

**`pending_change`** names the change that is in Git and not applied
([ADR-0080](adr/0080-pending-change-record.md)), from
`Deployer.CurrentPending()` via `State.WithPending`:
`{kind, commit, since, image_changes}`; absent when nothing waits. It carries no
diff, since it rides every `stacks` event; the full record is
`GET /api/v1/stacks/{stack}/pending`
([http-api-spec.md](http-api-spec.md)). The Stacks view renders nothing for it.

Beside the roster the state carries **`update_notes`**, one line per available
update, from the update-note records; absent with the update check off. Shape:
[update-notes-spec.md](update-notes-spec.md#the-summary). The Stacks view renders
nothing for it.

A fourth, optional fact is the stack's **deviation** (ADR-0079): the running
containers are not the ones skipper last applied. `State.WithDeviations` marks
those entries with the tracker's published set; a parked stack never gets one.
The Stacks view renders nothing for it.

`State.WithDeviationCheck` sets **`deviation_check`** on every entry: true when
`deviation_check.enabled` is on and the stack did not set
`deviation_check: false`. It is false for a parked stack. It states the
configuration, not that a poll has run. A peer too old to send it reads as
false.

The comparison runs after every health poll (`deviationSink`,
`cmd/skipper/layers.go`):

- A stack that is switched off, has no baseline or left the stack set is
  forgotten, which clears its deviation.
- While a deploy run holds the lock, or for a stack whose health is `unknown` or
  missing from the poll, the poll is not counted.
- Until discovery has named a stack, nothing is forgotten; an empty effective
  set after that (every stack parked) forgets every stack.
- No tracker is built while no health poll would run, so a saved deviation is
  neither published nor exported then.
- The unit tests cover the decisions; `e2e/deviation_test.go` (P49) covers the
  wiring to the poll.
- A change is logged, sets `skipper_stack_deviation`, is saved to
  `deviation.yaml` in the state directory and republishes the `stacks` state.
  With `notify` on, every notification target is told when a stack starts to
  differ, its differences change, or it matches again. A clear by an apply and
  a stack that is no longer compared send nothing.
- A poll with no running container (stopped or taken down) keeps a published
  deviation and sends nothing; only an apply clears it then.
- The poll is two docker calls, with or without the check. Alone, with a
  notification target and `notify` on, it runs every 5 minutes.

## Backend

`internal/roster` (small, one job): merges the three inputs into a stable,
sorted list.

```go
type Entry struct {
    Name       string        `json:"name"`
    Disabled   bool          `json:"disabled"`
    LastStatus events.Status `json:"last_status,omitempty"` // empty = never deployed
    LastAt     *time.Time    `json:"last_at,omitempty"`
    LastCommit string        `json:"last_commit,omitempty"`
    Healed7d   int           `json:"healed_7d,omitempty"` // self-heals of the last 7 days
    Hooks      *Hooks        `json:"hooks,omitempty"`    // declared deploy hooks
    Watched       []string   `json:"watched,omitempty"`        // hashed input paths
    WatchedConfig bool       `json:"watched_config,omitempty"` // config hash tracked
    Rollback      string     `json:"rollback,omitempty"`       // effective policy: always, never, patch_only
    SelfHeal      bool       `json:"self_heal,omitempty"`      // self-heal corrects this stack
    DependsOn     []string   `json:"depends_on,omitempty"`     // stacks that deploy before this one
    DeviationCheck bool      `json:"deviation_check"`          // the configuration compares this stack
    Deviation     *deviation.Deviation `json:"deviation,omitempty"`
}

func Build(stacks []config.Stack, disabled []string,
    last func(name string) (audit.Record, bool),
    watched func(name string) []string) []Entry
```

- **`rollback`, `self_heal`**: the effective values (global default plus
  per-stack override) of the rollback policy (ADR-0074) and self-heal
  (ADR-0029), set by `State.WithPolicies`. Both are omitted for a parked stack.
  `self_heal` is also omitted when false, and is false for every stack when no
  self-heal engine runs: under discovery with the global `self_heal` off, a
  per-stack `self_heal: true` has no effect.
- **`depends_on`**: the stacks that deploy before this one (ADR-0032), a copy of
  the configured list. Omitted when there are none and for a parked stack.
  These three fields are read-only: no deploy input, not hashed. A peer's
  entries pass them through; an older peer sends none.
- **`deviation`**: `{since, items}`, where `since` is when the first difference
  was confirmed and each item is `{service, kind, deployed, running, stays}`.
  `deployed`, `running` and `stays` are omitted when empty; `stays` marks a
  difference the next deploy does not put back. There are eight kinds, listed in
  the order one service's items come in (services are in name order):

  | `kind` | the service | `deployed` / `running` |
  |---|---|---|
  | `extra` | runs but was not recorded | — / image |
  | `missing` | has no container, and is neither recorded as exited nor on demand | image / — |
  | `count` | has another number of containers, and is neither recorded as exited nor on demand | `1 container`, `<n> containers` |
  | `image` | runs another image id under another reference | image |
  | `build` | runs another image id under the same reference | `<image>, build <id>` |
  | `settings` | has another compose config hash | — |
  | `limits` | has another restart policy, memory or CPU limit (`stays`) | `restart <policy>, memory <bytes>, cpus <n>`; `no` and `unlimited` when unset |
  | `networks` | is on other networks (`stays`) | sorted names, `none` when there are none |

  `extra` and `missing` are the only item of their service. A baseline that
  holds only image and image id yields `image` and `build` items only. An empty
  image id on either side, or an empty recorded config hash, is no difference.
  An empty baseline or a stack with no running container (none in state
  `running`) has no items. CPU limits are written unrounded.
- **`healed_7d`**: how many `healed` records the stack's audit log holds in the
  last 7 days (`healWindow`), counted while the `stacks` snapshot is built; a
  record exactly 7 days old counts. Omitted at 0 and for a parked stack. The
  count refreshes with each snapshot, so it can stand still on an idle host; a
  peer's rows carry the count of the peer's own snapshot. An outcome is stored in
  the audit log before its deploy event is published, so a snapshot built after a
  `healed` row is visible counts it.
- **`Watched`**: the input paths whose hashes decide whether the stack
  redeploys (Invariant 2), as recorded by its last successful deploy
  (`Deployer.CurrentTrackedFiles`, published after every run like the project
  dirs orphan detection reads). It is what lets the UI answer "why did nothing
  happen for this stack" without an operator opening `state.yaml` on the host.
  Empty for a stack that has never deployed, and deliberately omitted for a
  parked (`disabled: true`) one — skipper is not watching it, whatever its last
  deploy recorded. `cmd/skipper` renders a path inside the repo clone
  repo-relative before it ships (`splitTrackedPaths`); host paths stay absolute.
- **`WatchedConfig`**: the stack's deploy-shaping config is hashed as well
  (`Stack.ConfigHash`), but under a *synthetic* `<stacks_base_dir>/skipper.yaml`
  key — ADR-0043 moved that config host-side, so no such file exists. It travels
  as a flag rather than inside `Watched` so the UI can render it as prose; a
  path would send an operator looking for a file that is not there.
- The frontend resolves each stack's icon from its **name** via the existing
  `/api/icons/<name>` endpoint (override + repo icon + monogram fallback all
  server-side), exactly like the deploy table. `no_icon: true` marks a stack
  already known to have none (no repo icon and a cached icon-set miss); the UI
  then draws the monogram without requesting it, so absent icons cost no 404.
  A stack not yet looked up omits the field and is requested once.
- **Order**: enabled stacks first (alphabetical), then disabled
  (alphabetical) — inventory reads as "what's live" then "what's parked",
  stable across snapshots. (The UI sorts by the rank of the
  [stack state](ui-design-concept.md#stack-states) at render time, a
  client-side concern, since runtime health is not part of the roster snapshot;
  see `internal/ui/UI_SPEC.md`.)

Wired into the existing `stacks` SSE snapshot (`roster.State`), which is
published on connect, as soon as a run resolves the stack set, and after every
deploy run — the roster's natural cadence. The middle one matters in
stack-discovery mode: the set is unknown until the first run reads it from the
repo (`Deployer.CurrentStacks` is nil before that), so publishing only at the
end of a run would leave the roster — and every affordance derived from the
stack config, such as the hooks badge — empty for the run's whole duration. The snapshot keeps its existing `disabled` array (the web UI shows parked
stacks from the roster) and gains `roster`:

```json
{ "disabled": ["experiments"],
  "repo_web_url": "https://forge.example.com/owner/repo",
  "roster": [ { "name": "traefik", "disabled": false,
                "last_status": "success", "last_at": "…", "last_commit": "a1b2c3d" },
              { "name": "grafana", "disabled": false },
              { "name": "experiments", "disabled": true } ] }
```

## Frontend

The Stacks view is a **table of stacks** that reuses the deploy table's row,
column, and expand language wholesale — see
[`docs/dev/ui-design-concept.md`](ui-design-concept.md) for that shared design.
Only what is specific to the roster is listed here.

- Third `data-view="stacks"` button in the header view switcher; `activeView`
  gains the `stacks` value (persisted in `localStorage`). The roster container
  shows for the stacks view and hides the deploy table + logs pane (and back).
- **Aligned table**, same fixed-grid + header treatment as the deploy table
  (`.roster-list-header`): columns `Stack · Host · State · Health · Version ·
  Update · Last deploy`. The
  Stack cell is icon (`/api/icons/<name>`) + name, like the deploy table's Stack
  cell. Rows are the deploy table's frame **without** the status left bar
  (status is the badge). Below 1000 px and beside an open detail a stack is a
  two-line entry without a header.
- **Status** reuses `badgeHTML` for the last terminal outcome; a parked or
  never deployed stack leaves it empty, since its state word says so (see
  [Stacks view](../../internal/ui/UI_SPEC.md#stacks-view)). Time and commit
  reuse `formatTime` / `fullTime` / `shortSHA`; the commit is text in the row and
  a forge link in the detail ([Commit links](../../internal/ui/UI_SPEC.md#commit-links)).
- **Version** shows the running version of the stack's lead service, or of the
  service the Update cell names, plus a `+N`
  for the rest — the glance; the containers panel below carries every service's
  version. It reads the image each container actually runs
  (`health.ServiceHealth.Image`, from the container listing the health poller
  already runs), so it is *live* state, not what the compose file declares. Rendered with
  the same version chip as the Deploys view's per-service image delta, in its
  current-value mode. Details (lead-service rule, degradation, mobile) in
  `internal/ui/UI_SPEC.md`.
- **Update** names the nearest registry update of the stack in a word; the row's
  columns and its two-line form are in `internal/ui/UI_SPEC.md` § Stacks view.
- **No title line.** The roster starts straight at the column header — no count
  or mode hint, matching the deploy table (which has none either).
- **Row model and groups.** The view takes one list of all rows of all selected
  hosts, `{host, self, entry, state}` (`state` from `stackState`), and the pure
  `rosterGroups(rows, groupBy, sort, hostsMeta)` returns the groups in display
  order, each `{key, title, note, tone, rows}`, sorted inside by the chosen
  sort. The headings and rows are siblings in one flat list; a filter or a host
  choice moves the existing row nodes, so an open detail survives. Rows of an
  unselected host stay in the DOM, hidden, so a jump or deep link still finds
  them. A folded group's rows leave the DOM but stay in the view's list of all
  rows, which counts, patches and lookups read; `rosterGroupFolded` decides
  whether a group is folded and `rosterFoldChoice` what a fold stores. A jump or
  deep link goes through `revealRow`, which puts the row back. Behaviour: `internal/ui/UI_SPEC.md` § Grouping.
- Re-renders on each `stacks` snapshot. A live `deploying` event refreshes only
  the affected row (an open panel survives); the next snapshot settles it.

### Row interactions (parity with the deploys view)

- **No inline actions.** A row is one tap target; logs, app link, hooks and the
  cross-view jump are in the stack's detail. The one exception is the logs button
  of a running hook's phase, the way to the live hook output.
- **Click a row → containers + deploy history.** Expanding a stack stacks two
  bound panels below the row as one accent card: the **containers** panel first
  (the stack's live health/services, `createHealthPanel`, from the `health`
  snapshot — shown only when health data exists for the stack), then the
  **deploy-history** panel (ADR-0033, `createAuditPanel`, `/api/audit`). One
  stack open at a time; a full re-render (new snapshot, view switch, time-mode
  toggle) re-opens the card on the same row afterwards, so it carries the new
  data instead of vanishing while it is being read.
  These are the same two panels the Deploys view opens separately (health pill /
  clock button); in the roster they carry the neutral accent bar.
- **Time mode.** The Stacks options popover carries the same **Absolute time**
  toggle as Deploys — one shared mode; flipping it re-renders the roster too.
  Hovering a relative time reveals the absolute value (mouse; touch uses the
  toggle).
- **Search.** A field that is always shown, finding a stack by name, service
  name, image reference or the start of its last commit
  (`rosterMatchesQuery`); trailing panels share their row's filtered
  visibility.
- **Sort.** `Sort by` offers `Trouble first` (default, the order above),
  `Name` (alphabetical, ignoring case) and `Last deploy` (newest first, never
  deployed last, ties by name); parked stacks stay last in each
  (`rosterSorted`). The choice is kept in the browser. Wording, layout and when
  the order is applied: [UI_SPEC "Stacks view"](../../internal/ui/UI_SPEC.md#stacks-view).

### State chips

"Show me only the broken ones" needs one click: a single-choice chip row above
the list (behaviour and wording: [UI_SPEC "Stacks view"](../../internal/ui/UI_SPEC.md#stacks-view)).
A chip shows the category of the
[stack state](ui-design-concept.md#stack-states) (`stackState`):

| Category | Chip |
|---|---|
| `need` | `Needs you` |
| `wait` | `Waiting` |
| `ok`, `look` | `Healthy` |
| `idle` | `Not deployed` |
| `stale` | `Last known` |

`All` cuts across the categories, and so does `Has update`, which leaves out
`stale`. The chips follow every deploy event of the local stacks. The stacks
still ahead in a run move to `Waiting` with the next event or snapshot after
the `upcoming` list arrives.

## Testing

- `internal/roster`: table tests — merge/sort, never-deployed (no record),
  disabled ordering + parking, empty set.
- The Version column has its own coverage: `internal/health` (the image reaches
  the snapshot), the `app-helpers` unit layer (`rosterVersion` picks the service) and
  Playwright Maske AK (`uak-service-versions.spec.ts`).
- Frontend: Playwright Maske R (`ur-roster.spec.ts`) — view switch + deployed/
  disabled rows + aligned column header (UR1), click-a-row → containers +
  history (UR2), search incl. the mobile popover entry (UR3/UR4), and the shared
  time-mode toggle (UR5), and the state chips (UR8–UR13, UR24). Behaviour-only; the "never deployed" state is covered
  by the roster unit test (in
  discovery mode the first sync deploys every stack, so it isn't
  deterministically seedable in e2e).
- The header switcher gained a third control, so the full-page `ud-chrome`
  baselines (`theme-dark`, `theme-light`, `mobile-layout`) were regenerated for
  it; the roster's own view is not snapshotted (behaviour-only) and the
  element-scoped baselines are unaffected.

Not an ADR: no new architectural decision — this is a presentation surface over
the set ADR-0034 already established. Recorded here, in
[`ui-design-concept.md`](ui-design-concept.md), and in `UI_SPEC.md`.
