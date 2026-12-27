# UI design concept — the binding design system

Status: **binding** (concept v2, approved by the owner 2026-12-13). Living
reference, kept in sync with the UI. Sections marked *target* describe the state
the [migration slices](#migration-slices) S1–S12 reach; until a slice lands, the
code may still show the old form, and the slice is the place to change it.
In review, a pre-existing literal or parallel class is not a finding until the
slice that applies its scale or merge has landed; a *new* one is.

The web UI has five top-level views (**Now · Stacks · Activity · Updates · Log**,
named tabs). Activity (the deploys view) and Stacks are both **tables of stacks**, and they
deliberately share one visual language so switching between them feels like the
same surface with different data. This document is the reference for that
language and for the tokens, components, patterns and wording every view uses.
The authoritative element list (test-ids, states) lives in
[`internal/ui/UI_SPEC.md`](../../internal/ui/UI_SPEC.md).

## Operator questions

An operator rarely opens skipper-cd to browse. They come with a question, mostly
after a push, often on a phone, sometimes from a notification. Every surface is
measured by how fast it answers one of these five questions, and on which of
three **reading levels**: the **row** (one second: one word), the **panel** (ten
seconds: one sentence plus a machine line), the **tab** (one minute: diff,
history, logs, containers).

| # | Question | Row | Panel / tab / drawer |
|---|---|---|---|
| A | Why did my push deploy nothing? | `skipped` / `queued` / `blocked` / `held` as a word; gutter only for queued/held | Verdict sentence with the reason and the way out; Autosync drawer with the queue order |
| B | What is broken, and what do I do now? | `failed` / `rolled back` tinted, the two worst solid | Verdict with the machine error line and the app's one action, Retry; Logs, Diff tabs |
| C | Is it running healthy? | Health dot + word (Stacks); count on the Now tab | Containers tab with phases |
| D | Which version runs, is there an update? | Version chip (old → new); registry update: the Stacks row's Update cell in a word, `⇡` on the panel's chips | Facts "Git and running" / "Last deploy"; no drawer — updates are not a trigger (ADR-0054) |
| E | On which host? (multi-host) | Host chip | Hosts drawer with filter; stale-peer banner |

**Consequence for the hierarchy.** A row carries only what answers one of the
five questions in one second: name, status word, change/version, time, host.
Everything explanatory (reason, error line, action) belongs in the panel,
everything forensic in a tab. A fact shown in both row and panel must be longer
in the panel than in the row, otherwise it is shown twice.

## Principle

**One look and feel across every view.** All pages share the same design
concept, achieved by **reusing the same components with the same CSS** rather
than building parallel ones. A new feature that needs a "badge" uses the badge
pattern (health pill), a "panel below a row" uses the variant-A
[bound panel](#expand--bound-panels), a "log" uses the container-logs panel
component, a touch hint uses the `.tap-tip` bubble on any control marked
`data-taptip` (deliberately opt-in, not every titled element — see
`setupTapTips` in `internal/ui/static/app-chrome.js`), and colours come from the
shared status/health [tokens](#tokens). Reach for an existing
[component](#components) and its CSS before adding anything new;
duplicated-but-slightly-different styling is the thing this document exists to
prevent. (Example: deploy hooks (ADR-0038) state their commands on the stack's
Setup tab and show a running hook's output in the container-logs panel in a
second mode.)

Five principles, specific to a tool that observes and reports (not a control
panel) and is read by operators between a terminal and a phone:

1. **The row answers, the panel explains, the tab proves.** A new piece of
   information first names which [operator question](#operator-questions) it
   answers and on which reading level — before it gets a surface.
2. **Quiet on success, loud only on exceptions.** Success is word + icon without
   a fill; only failed/rolled_back are tinted, only the two worst states are
   solid. Amber means "waiting", red means "broken", never the other way round:
   a panel load error is amber, because the deploy is fine.
3. **Machine text is mono, human text is sans.** See [Type roles](#type-roles).
4. **One token per decision.** Every colour, size, spacing, radius, shadow,
   duration and layer comes from a named scale. A literal in `app.css` is an
   open question, not a style — and a text-colour token has a checked `-text`
   variant in the light theme.
5. **Budgeted, not added.** See below. Two components for one job are a bug.

**Budget every addition.** Reuse keeps the *look* consistent; it does not keep
the surface small. Deploy and Stacks rows are summary lines with no controls
(a deploy row: name and cause, result, one change chip, when), and each detail
panel already carries a verdict, a facts strip and tabs.
Each was justified on its own, and the sum is what an operator has to read. So
a change that adds a badge, chip, panel, or row control answers two questions
in its PR:

1. **Which existing element could carry this instead?** A new state on a badge
   that is already there beats a second badge beside it; a line in an existing
   panel beats a fourth panel.
2. **What comes off, or why does nothing?** "Nothing, because X" is a fine
   answer — an unanswered question is not.

This is a design-review prompt, not a veto: the goal is that density grows on
purpose rather than one justified feature at a time.

One row = one stack. The two table views (Deploys · Stacks) differ only in
**what** the columns say, not in **how** rows, columns, and expansions look. The
single sanctioned difference is what the left gutter is keyed to: **deploy
status** in Deploys (it is an event log) and **health** in the Stacks roster
(status there is the badge, since it is inventory). Both follow the same rule —
the gutter marks the exception and stays empty for the normal case. Everything
else — sheet, hover, columns — is identical, and where
practical the *same CSS rules* are shared rather than duplicated.

## Rows

- Rows live **on a sheet**, not on the page: the column header (`.sheet-head`)
  and the row list (`.sheet-body`) are one bordered `--r-sheet` surface, rows sit
  flush inside it with a hairline between them and no radius of their own — only
  the last child follows the sheet's bottom corners. A subtle `--overlay2` wash
  on `:hover`. (`.event-row`, `.roster-row`.)
- **Left status bar**: a 3 px `::before` running the row's **full height**,
  coloured by `data-status` in Deploys, so the table's left edge is a status
  gutter. **The gutter marks exceptions, not the norm**: `success` is silent at
  rest and only answers a hover, because it is over nine rows in ten and
  painting it left an unbroken green line for the two rows worth finding to
  compete with. Nothing is lost — the status column says it in words and an icon
  regardless, which is what lets the redundant channel drop the norm and keep
  the exception. `healed` stays drawn (it shares the success green but is rare,
  so green comes to mean "self-heal acted"). The roster follows the same rule on
  its own axis: it draws the bar only for a health state that needs it
  (unhealthy, stopped), since status there is the badge.
- **A contradiction is said together.** A deploy outcome and the current health
  are shown together where they contradict: the newest `success` of an
  unhealthy stack reads "deployed, not healthy" on its own badge.
- **No row tint.** A status is said once by the bar and once by the badge; the
  full-row wash that used to say it a third time is gone. What still tints is the
  **error strip** under a failed row, which is the part that needs the alarm, and
  the row of a deploy running right now.
- **Padding** `12px 20px` desktop, `10px 14px` mobile (*target*:
  `--sp-5 --sp-7` / `--sp-4 --sp-5`). A Stacks table row is one line and pads
  `--sp-4 --sp-7`.
- **A Stacks row is one tap target**: nothing inside it is interactive, and on a
  coarse pointer it is at least 56 px high. Its state word is the only colour of
  a healthy row. The one exception is the logs button of a running hook's phase,
  the way to the live hook output.
- **One open class**: an open row is `.side-open` (*target*: the three
  `.expanded` uses fold into it, see K2).

## Columns

- Header row + data rows share **one fixed-track grid** so columns line up
  across rows (auto/`1fr`-only grids self-size per row and look ragged). Each
  view has a header (`.event-list-header`, `.roster-list-header`) with the same
  type treatment: the sheet's head strip (`.sheet-head`), 12 px sentence-case
  labels in the display face on a faintly sunken ground.
  - Deploys: `Stack · Result · Change · When` (one change chip plus `+N`;
    time, duration and SHA as one group).
  - Stacks: `Stack · Host · State · Health · Version · Update · Last deploy`
    (status, time and SHA as one group; no Host column with one host in view).
    A healthy row is one line.
- **One version chip everywhere** (`.tag-delta`): both views render versions with
  the same component — a deploy's `old → new` change in Deploys, a stack's running
  version in Stacks, each line of the containers panel. Never a second chip built
  per surface.
- **Tablet (≤ 1000 px)**: drop content, don't squeeze every column. Deploys
  drops When's duration and keeps all four columns; Stacks switches below
  1000 px to the two-line list. A cell that no longer fits its track shrinks and
  ellipsises **inside** it — a row never prints one column over the next — and
  the stack name keeps a floor. The version chip ellipsises in the row and is
  complete in the panel (G11).
- **Mobile (≤ 700 px)**: the header hides and each row is **two lines** with no
  horizontal scroll — in Deploys name + time on the first, change + result on
  the second; in Stacks identity + state word on the first, host, health count,
  version, update and the time of the last deploy on the second. What a narrower width drops stays reachable in the
  row's detail panel.
- Grid columns (`--row-cols`) stay in px: they are layout, not rhythm, and are
  not part of the spacing scale.

## Expand → bound panels

Clicking a row (or a per-row affordance) opens its **detail panel**, beside
the list or as a page over it (below). It never sits under the row. The open row
carries the 3 px inset bar, the neutral **accent**, and inside the panel the
same anatomy and CSS serve both views.

### Panel types

| Panel | Opened by | Shows |
|---|---|---|
| deploy detail | deploy row | verdict, facts, then Changes (diff) · Drift · Output · Commits tabs |
| health (containers) | Containers tab (Stacks) | the stack's containers: name · state · health |
| audit (history) | History tab (Stacks) | past terminal deploy outcomes |

In the **Stacks** roster a row opens one **detail panel** instead of a stack of
cards: a head (identity + the stack's actions as labelled buttons, in a fixed
order), the **verdict** (state word, what happened, what it costs, what to do, at most one action),
a **facts** strip, and **tabs** — Containers · History · Logs · Setup, always
these four — whose panes are the health panel, the history panel, the embedded
container log and the stack's setup in words, without their own card
chrome. Answer first, evidence below: the panel opens on the tab that explains
the row's state. See `internal/ui/UI_SPEC.md` § Stack detail panel. The three
blocks (verdict · facts · tabs) are the three reading levels of the
[operator questions](#operator-questions).

### Beside the list (≥ 1200 px)

On a wide screen the open detail leaves the sheet and sits in a **side column**
to the right of its list, with the same panel and content. The list narrows to
a 470 px column of identity + status (what the panel repeats comes off a deploy
row; a Stacks list switches to its two-line form),
and the side column draws the sheet's border and radius on the sunken ground,
so it reads as the same surface split in two rather than a card floating over
it. It is sticky under the header and scrolls on its own. Nothing is drawn
while no detail is open: the list keeps its full width. See
`internal/ui/UI_SPEC.md` § Detail placement and ADR-0073.

### Over the list (< 1200 px)

Below that the same side column is a **full page** on the sunken ground, over
the list and the header. The panel head sticks to its top with a hairline under
it, so **Back** never scrolls away. The list under it does not move, so leaving
lands on the row that opened it. A detail never sits under its row.

## Time

Relative by default (`Xs ago`). A **shared time-mode switch**, "Exact times",
lives in More (one mode, flipping it re-renders both views). Hovering a
relative time reveals the absolute value via `title` — a **mouse** affordance;
touch has no hover, so the toggle is the touch path. See also
[P10](#p10--time-and-numbers).

## Type roles

Two faces, split by what the text **is** — not by which surface it sits on:

- **DM Sans** (`--font-display`) for anything a person wrote or reads as a label:
  stack names, times and durations, column headers, status and health words,
  panel section headings, file counts, sentences, buttons — in sentence case.
- **JetBrains Mono** (`--font-mono`) for machine output only: image versions,
  commit SHAs, diffs, log lines, paths, host names, keys — small and lower case.

A stack name in mono made every row read as a terminal dump; the split is what
gives a row a first and a second tier. Sizes come from the
[type scale](#type-scale).

## Frame budget

Border, fill and radius each say "this is a separate object", so they are spent
where that is true rather than on every token in a row:

- **A status is a word with an icon.** Only the states that want attention take a
  fill — `failed` and `rolled_back` a tinted pill, the two worst outcomes
  (`rolled_back_unhealthy`, `heal_exhausted`) a solid one. Settled states are the
  icon plus the word.
- **Health is a dot and a word**, filled only on hover, where it says "this
  opens". The colour sits in the dot; the word stays in text colour (in light
  themes `--h-stopped` reaches 3:1 as a dot but not 4.5:1 as a word).
- **File counts, durations and times are text.** They gain a surface on hover if
  they are a control.
- **The row's glyph cluster rests at 0.62 opacity** and comes up on hover, focus,
  or while its own surface is open — legible on touch, quiet while scanning. At
  rest it measures below 3:1, so it is a hover affordance only: it never carries
  text or the only signal of a fact.
- **Radius is a scale, not a value**: `--r-sheet` (12px) for a sheet, drawer or
  band, `--r-md` (8px) for a control, panel, notice or popover, `--r-chip` (5px)
  for a chip inside a row, `--r-xs` (4px) for the inside of a chip, `--r-pill`
  (999px) for a state token, badge or counter, `50%` for a dot. *v2 replaces*
  `--radius` with `--r-md` (alias in S4, removed in S6) and adds `--r-xs` and
  `--r-pill`; the literals 3, 6, 7, 9, 10 and 20px go away.

## Tokens

The names below are the ones the code uses (`app.css` `:root`, directly below
the existing semantic bridge), ending at the marker `/* == tokens end == */`.
Existing tokens stay; new ones are added in S4 and applied in S5–S8. Icons
resolve from the stack name (`/api/icons/<name>`, monogram fallback). No view
invents its own palette, size or spacing.

### Colour roles

Unchanged from the theme architecture (ADR-0021): a raw palette per theme
(`--crust --mantle --base --surface0 --overlay1 --overlay2 --subtext0 --text
--raw-*`) and one semantic bridge. Dark is every theme's default; `.light` only
overrides raw slots, and no selector outside the theme blocks addresses
`.light` — light/dark differences come from token values only. Host colours
`--host-0..5` are generated and checked by `make check-host-colors`.

| Token | Role |
|---|---|
| `--bg-deep` | page background (mantle) |
| `--bg-base` | sheet, row, card (base) |
| `--bg-sunken` | open panel, detail (crust) |
| `--bg-raised` | hover, counter, code (surface0) — no muted text on it |
| `--text-primary` | names, sentences |
| `--text-secondary` | explanation, meta; safe on every surface |
| `--text-muted` | time, keys, placeholder — only on base/sunken |
| `--accent` | focus, open, deploying, link |
| `--success` | success, healed (icon colour, no fill) |
| `--danger` | failed, unhealthy, heal_exhausted |
| `--rollback` | rolled_back, removed, orphans |
| `--queued` | queued, blocked, held, update available, panel error |
| `--diff-add` | new version, healthy, diff `+` |
| `--h-stopped` / `--skip` | stopped, skipped (dot, not word) |

| Rule | Token | Note |
|---|---|---|
| Fill behind a state | `--*-dim` (10–14 % mix) | only failed, rolled_back, verdicts, notices; never a whole row |
| Text in a state colour | `--accent-text --success-text --diff-add-text --queued-text`, new `--danger-text --rollback-text` (S2) | dark = raw colour, light = darkened; never a raw colour as text, not even in a badge |
| Hairline / border | `--border` (14 %) / `--border-lit` (28 %) | deliberately below 3:1; a border is never the only affordance — a button differs from text by fill or underline |
| Status → colour | `--st` via `[data-status]` | one map; `.badge`, `.cell-cause` read it (S3) |
| Health → colour | `--hc` via `[data-health]` | one rule on a grouped selector instead of five copies (S3) |
| Host identity | `--host-0..5` → `--host-slot` | one mix formula for row and drawer (S11) |

### Type scale

Six sizes replace fifteen literals. Floor 10px; no half pixels (G2).

| Token | Value | Role |
|---|---|---|
| `--fs-2xs` | 10px | eyebrow keys, host chip, counters, fold toggle, orphan tags — mono, uppercase or digits only |
| `--fs-xs` | 11px | mono meta: version chip, time, SHA, log attributes, solid badge |
| `--fs-sm` | 12px | secondary text, health pill, drawer sub-line, small buttons, column header |
| `--fs-md` | 13px | row text, badge, verdict, buttons, tabs, facts |
| `--fs-lg` | 15px | brand, section title, empty-state main line |
| `--fs-xl` | 18px | panel name (`.dp-name`), the close `×` |
| `--lh-tight` / `--lh-body` | 1.2 / 1.5 | badges, titles / running text |
| `--track-eyebrow` | 0.06em | the one letter-spacing for uppercase mono; negative tracking only `-0.01em` on titles |
| weights | 400 / 500 / 600 | text / label, badge / name, eyebrow, primary button; 700 goes (fonts are embedded up to 600, 700 is synthetic) |

Running text is never below 12px.

### Spacing, radius, elevation

| Token | Value |
|---|---|
| `--sp-1` `--sp-2` `--sp-3` `--sp-4` `--sp-5` `--sp-6` `--sp-7` `--sp-8` | 2 · 4 · 6 · 8 · 12 · 16 · 20 · 28 px |
| `--safe-top` `--safe-right` `--safe-bottom` `--safe-left` | what the notch, status bar and home indicator cover in an installed app (`env(safe-area-inset-*)`), 0 in a browser tab |

Mapping of today's literals: 1, 3 → 2 · 5 → 4 · 7 → 6 · 9, 10 → 8 · 14 → 12 ·
18 → 16 · 24 → 20 · 28+ → 28. Row: `--sp-5 --sp-7` desktop, `--sp-4 --sp-5`
phone. Inside chips: `--sp-1 --sp-4`.

Radius: see [Frame budget](#frame-budget) (`--r-xs` 4 · `--r-chip` 5 · `--r-md` 8
· `--r-sheet` 12 · `--r-pill` 999 · dot 50 %).

| Token | Use |
|---|---|
| (none) | flat: row, chip |
| `--shadow-1` | tap-tip, popover |
| `--shadow-2` | menu, notice |
| `--shadow-3` | drawer, sheet |
| `--shadow-danger` | the solid badge's danger glow, the one coloured exception |

Shadows mix from `--crust`, not black (G9): practically identical in dark
themes, softer in light ones.

### Motion and layers

| Token | Value | Use |
|---|---|---|
| `--dur-fast` | 120ms | hover colour, focus |
| `--dur-base` | 160ms | toggle, chip, button border |
| `--dur-slow` | 220ms | drawer, panel expand, notice fade-in |
| `--dur-enter` | 400ms | new row (`rowEnter`) |
| `--ease-std` / `--ease-out` | `ease` / `cubic-bezier(.16,1,.3,1)` | state change / entry |

Pulse keyframes keep their names (`breathe` 2s, `hpulse` 1.4s, `spin` 0.8s,
`shimmer` 1.3s); `reconnect-pulse` and `hookpulse` fold into `hpulse`.
**Reduced motion is one block at the end of the file**: it sets `--dur-*` to
`0ms` and `animation: none` on every animated selector; pulsing states
(unhealthy, starting, reconnecting) keep their colour and lose only the motion.

| Layer | Token |
|---|---|
| row content above neighbours | `--z-row: 1` |
| sticky panel head | `--z-sticky: 5` |
| popover, tap-tip, link pop | `--z-pop: 30` |
| drawer, over the status lines | `--z-drawer: 300` |
| header | `--z-header: 100` |
| phone sheet | `--z-sheet: 250` |
| notice / banner | `--z-notice: 300` |
| a showing toast, over drawers and sheets | `--z-toast: 310` |

### Accessibility floor

`UI_SPEC.md` § Accessibility already sets the target (WCAG 2.1 AA, `--overlay1`
≥ 4.5:1 per theme, a theme-aware focus ring, the drawer focus trap with Esc and
return, live regions with the replay gate, the two-tier touch rule, host rows as
checkboxes), and mask UAA tests it. This floor adds:

- **Contrast**: text ≥ 4.5:1 on *its* surface (not just on base), icon, dot or
  border ≥ 3:1 or deliberately decorative. `--text-muted` never on
  `--bg-raised` (3.9:1): use `--text-secondary` there. Checked by a `node --test`
  over the parsed palettes (S2), not by eye.
- **Focus**: the global ring is the only focus style — no component sets its own.
  `outline: none` only with a visible replacement in the same rule group.
- **Touch**: two tiers. Dense clusters (pills, chips, glyphs) get a ≥ 24px hit
  area through `::after` (WCAG 2.5.8 AA); everything else is 44px under
  `pointer: coarse` — `button`, `[role=button]`, `.toggle`, `a.sha-link`, not
  only three selectors. The header may drop labels for this (it does at
  ≤ 1000px) but puts no control below 40px (G14).
- **Screen-reader order**: a row reads in question order — name → status word →
  change/version → time → host. Icons `aria-hidden`, the status as a word in the
  DOM; a spinner has `aria-label="deploying"`; a two-line solid badge reads as
  one phrase ("rolled back, unhealthy").
- **Live regions**: exactly two — the connection status and the announcer — plus
  the global notice bar (K12) and the pause banner (P7). Local panel notices are
  announced through the announcer, not as their own region. Two exceptions, both
  inside a modal dialog, since the announcer outside it is inert then: the Find
  dialog's own announcer (a commit's answer or error) and the failed-tick row of
  the steps view.
- **Tooltips**: `title=` is redundant or gone. Information that lives only in a
  `title` does not exist on a phone. Allowed as a repeat of the visible label
  (icon-only buttons carry `aria-label`; the title is comfort). S10 classifies
  every existing `title=`: redundant stays, load-bearing moves to a tap-tip or
  visible text.

## Components

The canonical list. *Owner* is the file that owns markup and style; other files
call its renderer instead of rebuilding the markup. *Merge* names the parallel
classes that fold into the component (target state, by slice).

| # | Component | Purpose | Variants / states | Owner | Merge |
|---|---|---|---|---|---|
| K1 | Sheet `.sheet-head` / `.sheet-body` | frame of every list | Deploys, Stacks (its orphans group included); empty shows K13 | `app.css`, `index.html` | – |
| K2 | Row `.event-row` / `.roster-row` | one row, four tracks (`--row-cols`) | deploy, roster, peer row; hover, open, new, filtered-out, host-hidden, peer-stale, gutter via `[data-status]` | `app-render.js` `rowHTML` | `.expanded` → `.side-open` |
| K3 | Status badge `.badge[data-status]`, `.badge[data-tone]` | terminal state of a deploy | quiet (success, healed, skipped, removed), tinted (failed, rolled_back, success of an unhealthy stack: two-line), solid two-line (rolled_back_unhealthy, heal_exhausted), spinner (deploying), amber (queued, blocked, held), a toned word that is no deploy state (ok, warn, accent, muted: "Git and running"), `data-needs` for an update’s notes state ("What it needs") | `app-render.js` `badgeHTML`, `app-helpers.js` `statusIcon` | `.badge-<status>` → `data-status` + `--st`; text via `--*-text` (S3, S2) |
| K4 | Health pill `.health-pill[data-health]` | container health, clickable | healthy, unhealthy, starting, stopped, unknown; pulsing; click affordance is a chevron or underline on hover/focus, not only the fill | `app-render.js` | five `--hc` maps → one; colour in the dot, word in text colour (S3) |
| K5 | Version / change chip `.tag-delta` | what changed / what runs | delta (old → new), current, update (`⇡`; a newer major is a second, dimmed one in `--text-secondary`, untinted when alone), rebuilt (`↻`), kind (env/compose/watch), count (`+N`, `--text-secondary`); ellipsised in the row, complete in the panel | `app-render.js` `versionChipHTML` / `serviceVersionHTML` | – |
| K6 | Host chip `.host-chip[data-size]` | host identity, multi-host | inline (row), tag (drawer, with dot); filter-active halo | `app-render.js` | `.host-mono` + `.host-tag` → one class, one mix (S11) |
| K7 | Detail panel `.detail-panel` `.dp-*` | everything about one stack/deploy | side column ≥ 1200, full page below | `app-detail.js`, `app-panels.js` | – |
| K8 | Verdict `.dp-v[data-tone]` | a judgement with its way out | deploy detail: danger, rollback, warn, ok, muted; stack page: the state's tone, state badge, parts and one action | `app-render.js` | – |
| K9 | Button `.btn[data-variant][data-tone]` | every clickable label | secondary (default), primary (accent fill, at most one per surface, G5), ghost, link; tone warn; hover, pressed, disabled, busy (spinner + "…ing") | `app.css`, markup per view | `.dp-act .retry-btn .le-retry .update-banner-reload .header-tour-dismiss .hp-fold-toggle .clog-tool` (S9) |
| K10 | Dismiss `.btn.dismiss` | close/dismiss without a word | `×` 18px; 28px, 44px coarse | `app.css` | `.drawer-close .theme-notice-close .update-banner-close .header-tour-dismiss` (S9); `aria-label` stays "Dismiss" (notice) / "Close" (surface) (G15); `.dp-close` keeps its word (G12) |
| K11 | Drawer `.drawer` | header-bound list (Hosts, Autosync, Run) | open, scrolled | `app-hosts.js`, `app-autosync.js`, `app-deploys.js` | title → `.eyebrow` (K16) |
| K12 | Notice `.notice[data-tone]` | one piece of information with an optional action | info, warn, ok, danger; global bar under the header (at most one, priority Update > What's new > Theme), a status line over the bottom edge (`data-place="line"`: offline, deploy running) or local in a panel; dismissable, with primary action, busy; `role="status"` only on the global bar, the pause banner and the offline line (P7) | `app-chrome.js` (global), `app-stream.js` and `app-deploys.js` (lines), `app-panels.js` (local) | `.theme-notice .update-banner .header-tour .host-stale-banner .load-error` → icon · text · [action] · [×] (S10) |
| K13 | Empty / loading `.empty[data-kind]` | an empty or loading surface | none, filtered (names the filter and offers "Clear filters"; Stacks: "No stack matches." + "Show all stacks"; the Logs pane: "No line matches." + "Show everything"), loading (spinner); error → K12 | `app-render.js` `emptyHTML(kind, text, sub)` | `.empty-state .roster-empty .filter-empty .log-empty .qempty .diff-loading .sk-status` (S1) |
| K14 | Toggle `.toggle` (`role=switch`) | a boolean setting | with label, compact in a drawer; on/off, disabled | `app.css`, `index.html` | `.filter-toggle` + `.toggle-track`/`.toggle-thumb` |
| K15 | Popover / menu / tap-tip | small floating surface at its trigger | menu (More: `.view-options`), link pop, tap-tip | `app-chrome.js` | shadow → `--shadow-1/2`, radius → `--r-md`; the tap-tip replaces load-bearing `title=` |
| K16 | Eyebrow `.eyebrow` | small mono heading | drawer title, facts key, section, options group, orphan key, Stacks group title | `app.css` | `.dp-k .drawer-title .vo-label .sec-label .hk-label .of-key` → 10px / 0.06em / 500 (S11) |
| K17 | Tabs `.dp-tabs` | panel sub-views | `aria-selected` | `app-detail.js` | – |
| K18 | Icon `iconHTML(name)` | the icon registry | `status-*`, `action-*`, `health-*` | `app-helpers.js` `ICONS` | replaces `STATUS_ICON_PATHS`, `CLOG_ICONS`, `personGlyph`, `clockGlyph`; JS-side SVGs move in (S11); the static SVGs in `index.html` stay static |
| K19 | Confirm dialog `.confirm` (`<dialog>`) | asks before an action that changes something: title, what will happen, Cancel and the primary confirm button | centred; bottom sheet ≤ 700 | `app-chrome.js` `confirm()`, `index.html` | – |
| K20 | Toast `.toast` | the answer to the reader's own action; only a harmless action gets **Undo** instead of a question (pausing one stack). Undo restores what was there, so it may deploy a change that arrived meanwhile without asking; any other action that deploys asks first with K19 | text, optional one action (`.btn` `data-size="sm"`), Dismiss; one at a time, floating at the bottom above the status lines, goes after 8 s; `role="status"` | `app-chrome.js` `toast()`, `index.html` | – |
| K21 | Find dialog `.find` (`<dialog>`) | finds a stack on any host or a deploy by commit id and leads there; result buttons (`.btn` `data-variant="ghost"`) under `.eyebrow` section heads | hint, loading, none, results; fixed height, full screen ≤ 700 | `app-chrome.js`, `app-render.js` `findResultsHTML`, `index.html` | – |

Unchanged and existing: the log panel (`.log-line`), the container-log toolbar
(`.clog-*`), the health panel/fold (`.hp-*`), the audit panel (`.ap-*`/`.ar-*`),
the watched panel (`.wp-*`), rollout phases. They use
K9/K12/K13/K16/K18 instead of their own buttons, notices, empty states,
eyebrows and icons.

**Icon contract (K18)**: 24×24 viewBox, `fill="none" stroke="currentColor"
stroke-width="2"`, round caps and joins, `aria-hidden`; the context sets the
size (13px in a badge, 14px in a button, 18px in the header). Names are
`<group>-<meaning>`. The two worst statuses deliberately share the warning
triangle.

**Verdict anatomy (K8)**: tone fill, icon, one sentence, the machine line first
(what the operator copies), then what holds now, the action on the right. See
[error message form](#error-message-form).

## Stack states

The single source for the wording of a stack's condition. `stackState`
(`app-helpers.js`) turns what the UI knows into one word, a category, a tone,
a rank, a few tags and a `compare` word. The first row that matches wins.
"Held" is a hold without `retry_at`. A stack whose `health.status` is
`stopped` while it lists services that are all `on_demand` counts as
`healthy`.

| # | When | Word | Category | Tone |
|---|---|---|---|---|
| 1 | the stack's peer is unreachable or stale | `last known` | `stale` | muted |
| 2 | disabled | `parked` | `idle` | muted |
| 3 | a `deploying` event is the stack's newest | `deploying` | `wait` | accent |
| 4 | in the running deploy's `upcoming` list | `waiting` | `wait` | accent |
| 5 | held, `held.status` is `rolled_back` | `rolled back` | `need` | warn |
| 6 | held, any other status | `update failed` | `need` | bad |
| 7 | `held.retry_at` is set | `retrying` | `wait` | warn |
| 8 | health `unhealthy` | `not healthy` | `need` | bad |
| 9 | no `last_status`, health neither `healthy` nor `starting` | `never deployed` | `idle` | muted |
| 10 | health `stopped` | `stopped` | `need` | off |
| 11 | `last_status` is `rolled_back` | `rolled back` | `need` | warn |
| 12 | `last_status` is `failed`, `rolled_back_unhealthy` or `heal_exhausted` | `update failed` | `need` | bad |
| 13 | autosync is off for the stack | `paused` | `wait` | warn |
| 14 | a change is queued | `waiting` | `wait` | warn |
| 15 | health `starting` | `starting` | `wait` | accent |
| 16 | health `healthy` | `healthy` | `ok` | ok |
| 17 | otherwise (health not known) | `deployed` | `ok` | muted |

The order carries these rules: a parked stack is never in trouble, a lost host
never raises an alarm, a running deploy outranks an old failure, a hold
outranks health, and `healthy` is said only when the health poll says so (or
the resting on-demand case above).

- **Look**: an `ok` result becomes category `look` (word and tone stay) when
  `healed_7d >= 2`, `last_incident` is younger than 7 days, or
  `deviation.items` is not empty.
- **Rank** ("Trouble first"): `need`, `wait`, `look`, `ok`, `idle`, `stale`.
  Within a rank, parked stacks are last.
- **Tags**, in this order, none for `last known` and `parked`: `held` (a hold
  without `retry_at`, whatever row won), `next try HH:MM` (`held.retry_at`,
  whatever row won), `healed N× in 7 d` (`healed_7d >= 2`), and
  `rolled back …` or `failed …` with the relative time of a `last_incident`
  younger than 7 days, unless the word is already `rolled back` or
  `update failed`.
- **Compare** (Git against what runs), first match: `last known` for a lost
  host; `same` for a parked stack; `different` when `deviation.items` is not
  empty; `waiting` when deploying, upcoming, held or in backoff, queued,
  `pending_change` is set, never deployed, or `last_status` is `failed`,
  `rolled_back` or `rolled_back_unhealthy`; else `same`. A missing
  `deviation` or `pending_change` counts as not set. A deviation never changes
  the word, the tone or the tags.
- **In a Stacks row** the word always shows, with a `≠ Git` mark when `compare`
  is `different`. `need`, `wait` and `look` add a second line with the sentence
  and the tags; a `look` with no tag (a difference alone) adds none, so the mark
  never changes a row's height.

A peer fans in no queue, autosync state or running deploy, so rows 3, 4, 13
and 14 never match its stacks.

### Sentence, cost and next step

`stackStory` (`app-helpers.js`) says for each state one **sentence** for the
list and, with it, the three parts of a verdict: what happened (the sentence),
what it costs and what to do. A verdict offers **at most one action** (`retry`,
`logs`, `resume`, `diff` or none). Parts a state does not list are empty.

| Word | Sentence | Cost | To do | Action |
|---|---|---|---|---|
| `healthy` | Healthy. It runs what Git asks for. | | | |
| `healthy`, look, healed 2 times or more (wins over a difference) | Healthy now, but skipper had to heal it \<n> times in 7 days. | Something makes it fall over again and again. | Open the logs and look at the time of the last heal. | `logs` |
| `healthy`, `different` | Healthy, but “\<svc>” differs from what skipper deployed. (more services: Healthy, but \<n> services differ from what skipper deployed.) | Git no longer says what runs here. Then by how many differences [stay](../../internal/ui/UI_SPEC.md#differences-that-stay) through a deploy. None: The next deploy of this stack puts the deployed version back without asking. Some: The next deploy of this stack puts the deployed version back without asking, but some changes stay until their container is recreated. All, one difference: A deploy of this stack does not necessarily put it back: it stays until the container is recreated. All, several: A deploy of this stack does not necessarily put them back: they stay until their container is recreated. | None: To keep the change, put it into Git. To drop it, do nothing: skipper corrects nothing by itself. Some and all, several: To keep the changes, put them into Git. To drop them, recreate their containers on the host: skipper corrects nothing by itself. All, one difference: To keep the change, put it into Git. To drop it, recreate the container on the host: skipper corrects nothing by itself. | `diff` |
| `deployed` | The last deploy succeeded. Its health is not known: the health poll is off or has not answered yet. | | | |
| `not healthy` | “\<svc>” keeps restarting. (one unhealthy service, `restarting`); otherwise \<k> of \<n> containers are not healthy: \<a>, \<b> and \<m> more. With no unhealthy service: The stack is not healthy. After `heal_exhausted`, also: skipper gave up healing it. | The app may be down or degraded. | With `self_heal` and no `heal_exhausted`: skipper tries to heal it by itself. If that does not help, open the logs. Else: Open the logs of the failing container. | `logs` |
| `stopped` | No container is running. | The app is down. | After `heal_exhausted` the sentence adds “skipper gave up healing it.” and the to do is: Start it on the host or push a change. Else with `self_heal`: skipper tries to start it again by itself. If it stays down, open the logs. Else: skipper does not start it by itself (self_heal is off). Start it on the host or push a change. | `logs` |
| `update failed`, held, never started | The update could not start after \<attempts> tries. Nothing was changed; the old version keeps running. | The change in Git (commit \<sha7>) is not live. | Read the output of the last deploy, then fix the commit or revert it. Or retry it once. | `retry` |
| `update failed`, held otherwise | By health: Update failed. The new version was left running and is not healthy. / Update failed, but the new version was left running and is healthy now. / Update failed. The new version was left running. With health `stopped`: Update failed. No container is running. After a failed rollback (whatever the health): Update failed, and the rollback did not bring the stack back to healthy. | skipper does not try this change again by itself. | as above | `retry` |
| `update failed`, not held, `heal_exhausted` | skipper gave up healing this stack. (healthy, also: It is healthy now.) | | Open the logs. | `logs` |
| `update failed`, not held otherwise | The last deploy failed. | The change in Git may not be live. | Read the output of the last deploy. | |
| `rolled back` | Update failed and was rolled back. The old version is running and healthy. / …is running, but it is not healthy. / …is running. With health `stopped`: Update failed and was rolled back. No container is running. | Held: The change in Git (commit \<sha7>) is not live. Else: The change in Git is not live. | Held: Fix the commit or revert it in Git; a new push is tried by itself. Or retry it once. Else: Fix the commit or revert it in Git. | `retry` when held |
| `retrying` | The update could not start. skipper tries again at \<HH:MM> (try \<attempts + 1> of 3). | Until then the old version keeps running. | Nothing yet. If the third try fails, the change is held. | `retry` |
| `deploying` | A deploy is running: the new containers start, then skipper waits until they are healthy. | | | |
| `waiting` | In the running deploy: Next in the deploy that is running now. Queued: A change is waiting: \<reason>. (autosync is off for the whole host / for this stack; without a known reason: A change is waiting.) | | | |
| `paused` | Paused. 1 change is waiting, queued \<relative time>. / Paused. No change is waiting. | Pushes for this stack are collected, not deployed. | Resume it to deploy the waiting change. / Resume it so pushes deploy by themselves again. | `resume` |
| `starting` | Containers are starting; skipper waits until they are healthy. | | | |
| `parked` | Parked in Git (disabled: true). skipper neither watches nor deploys it. | | | |
| `never deployed` | In Git, but not deployed yet. The next run deploys it. | | | |
| `last known` | Its host is not reachable. Last reported state: \<word>. (the word the stack would have with its host reachable) | | | |

With health `stopped`, a text never says that a version is running: the
sentence of a never started hold ends “Nothing was changed. No container is
running.”, and the cost of `retrying` is “No container is running.”

Without a commit, “ (commit \<sha7>)” is left out. `resume` offers the switch
of this one stack; when only the global switch is off, resuming the stack turns
it on by itself while the rest stays paused. A stack that also differs keeps
the texts of its state unless the word is `healthy`.

### Git and running

One fact that compares version with version: what Git asks for and what runs,
each as a version plus commit. `gitRunningFact` (`app-helpers.js`) computes it
and `gitRunningFactHTML` (`app-render.js`) draws it. The stack page shows it; its button opens one view for both kinds of difference ([UI_SPEC](../../internal/ui/UI_SPEC.md#difference-view)).

Its word is the `compare` word above:

| Word | When | Tone |
|---|---|---|
| `same` | nothing differs, or the stack is parked | ok |
| `waiting` | a change in Git is not live yet | warn |
| `different` | the running containers are not the deployed ones | accent |
| `last known` | the stack's peer is unreachable or stale | muted |

Health is a separate fact: an unhealthy stack can read `same`, and the word
never says anything about health.

The **lead** is the first service of the health report. **Runs** shows its
version (the tag, else the short digest, as the Stacks row shows an image), `+N`
for the other services and a note: `<n> containers` (`1 container`), or `<k> of
<n> changed on the host`, where `n` also counts a changed service that is not
running. Without health services, or with health `stopped` (a resting
on-demand stack excepted), it shows no version and reads `nothing`.

**Git asks for** shows, first match, the lead's new image of a pending change,
the deployed image of a lead deviation of kind `image` or `build` (a `build`
item's image ID is left out), else the version of the lead's image, then the commit (held, else pending, else last deployed; the
first that is set). A change that removes the lead shows the commit alone. The
notes `nothing: parked in Git`, `this stack, not deployed yet` and `nothing
yet` (neither commit nor version) replace the row.

The last line offers **See the difference** where a view can open it and there
is a deviation or a pending change. Otherwise it is one sentence, first match:
`Changed on the host.` (`different`) or `Not applied yet.` (`waiting`) for a
deviation or a pending change; `Being deployed right now, not compared meanwhile.`; `The next
run deploys it.`; `Nothing is asked for, nothing runs.` (parked); `Nothing runs,
so nothing is compared.` (stopped); `This is what its host reported last.`; `The
last deploy did not bring it live.` (any other `waiting`); else `Nothing
differs.`

## Now

The start page answers one question first: does anything need me? This section
is the single source for its wording. `nowModel` (`app-helpers.js`) builds it
from the stacks of every host; the `nowHeadHTML`, `nowGroupHTML`,
`nowHostsCardHTML`, `nowEmptyHTML` and `nowLoadingHTML` renderers
(`app-render.js`) draw it; the Now view, the start page, shows it
([`UI_SPEC.md`](../../internal/ui/UI_SPEC.md#now-view)).

A row of category `stale` is counted and listed nowhere. In the categories `ok`
and `look`, `healthy` counts the word `healthy` and `health not known` the word
`deployed`; `changed` counts `compare` `different` in any category.

A stack of word `retrying` or `waiting` whose health is `unhealthy` or
`stopped` counts and is listed as `need`: nothing may claim it is not down. The
one exception is a `waiting` stack that is `stopped` and was never deployed: it
waits for its first deploy and stays `wait`. A `deploying` stack stays `wait`.

The headline is the first row that matches:

| When | Headline | Tone |
|---|---|---|
| a stack needs you | 1 stack needs you · \<n> stacks need you | bad |
| a system phase fails | 1 thing needs you · \<n> things need you (stacks and phases together) | bad |
| a deploy is running | Nothing is broken, a deploy is running | accent |
| a stack waits | Nothing is broken, 1 stack waits · Nothing is broken, \<n> stacks wait | warn |
| a stack's health is not known | Nothing needs you | muted |
| a stack is healthy | Your stack is healthy · All \<n> stacks are healthy | ok |
| every stack is parked or never deployed | No stack is deployed | muted |

With no row on a reachable host the page is empty, whatever else holds: no
headline, sub line or group, not even an orphan.

**Sub line**, the non-empty parts joined by ` · `:

1. `<n> waiting, <n> healthy` under the first three headlines; `<n> healthy`
   (when not zero) under `Nothing needs you`; `They run what Git asks for`
   (`It runs what Git asks for` for one) under the healthy headline when
   nothing is changed and every healthy stack has `compare` `same`
2. `<n> health not known`
3. `<n> changed on the host`
4. `<n> parked or not deployed`
5. with more than one host, `<x> of <y> hosts reachable`
6. `updated just now` while connected, else `as of <time>` of the stream's last
   message (left out when there was none)

**Groups**, in this order, an empty one left out. Inside a group this host
first, then host name, then stack name.

| Group | Note | What is in it |
|---|---|---|
| Needs you | – | each [standing failure](#standing-failures), then category `need` |
| Waiting | nothing is down | category `wait` |
| Worth a look | no hurry | category `look`, then each orphaned project of this host: “Runs on this host, but is not in Git.”, word `not in Git`, muted |

An entry is one button: icon, name, host tag with several hosts, the state word
as in a Stacks row, the sentence of [`stackStory`](#sentence-cost-and-next-step)
(it wraps) and the tags; at least 56 px high.

#### Standing failures

A system phase (`_nixos`, `_config`, `_project_dir`) and a stack left out by an
error in its configuration have no stack row. While one fails, it is an entry of
`Needs you` and counts in the tab, the headline and its host's `need you`: icon,
name, the state word `failed` (bad) and one sentence:

| Entry | Sentence |
|---|---|
| `_nixos` | The NixOS rebuild failed. |
| `_config` | The stack configuration could not be applied. |
| `_project_dir` | The project directory could not be fast-forwarded. |
| a stack | Left out by an error in its configuration. |

A tap opens Activity at its newest row.

**Hosts card**: the title `<n> stacks on <m> hosts`, with one host `<n> stacks`
(`1 stack`), then one line per host, this host first (`This host` when it has no
name), then **Open the full list**. A line joins the non-zero parts
`<n> need you` (`1 needs you`), `<n> waiting`, `<n> healthy`,
`<n> health not known`, `<n> not deployed`, `<n> changed on host`. An unreachable or stale host says
only `last known <time>`, or `not reachable` when it was never seen, without an
alarm colour.

**Time** (both lines above): `<HH:MM>` when it was today, else with the date before
it, `23 Dec 08:30`, and the year when it is not the current one,
`31 Dec 2025 08:30`.

**Empty**: “skipper runs, but it has no stack yet” / “It is connected and found
no stack in the deploy repo. A stack is a folder with a docker-compose.yml in
it.” **Loading**: “Loading the state of your stacks…”.

## Updates

The content of the Updates view: what each available update asks of the reader.
This section is the source of its wording. The view is a tab of its own, covers
every host whatever the Hosts filter says, and leaves out an unreachable one
with the muted line “`<host>` is not reachable; its updates are not shown.”

### Head, notices, empty states

- **Head**: `<a> small updates · <b> major to read first · checked <relative time>`
  (`1 small update`). A zero part is left out, and so is `checked` when no
  reachable host has a check time; the time is the oldest among reachable hosts.
- **Standing notice**: "skipper only reports updates. An update is a change in
  Git: once the new tag is merged, it deploys like any push."
- **Failed checks**, a second notice (warn): "1 image could not be checked. It is
  listed as “not known” below, not as up to date." / "`<n>` images could not be
  checked. They are listed as “not known” below, not as up to date."
- **Unchecked hosts**, a further notice (warn) when one reachable host has an
  update snapshot and another with stacks has none: "No update check has run on
  `<host>`, so its images are not listed here." Several hosts are listed with
  commas, with "their" for "its".
- **Empty**, the first that holds:

| When | Text | Second line |
|---|---|---|
| no stack on any reachable host (in the roster or the update snapshot) | No stack, no updates | – |
| no reachable host has an update snapshot | No update check has run | The update check is off or has not finished its first run. |
| all four groups are empty and every reachable host with stacks has a snapshot | Everything is up to date | No newer image for any running service. |

### Groups

In this order; an empty group is left out. Inside a group: this host first, then
host, stack and service by name (numbers compared as numbers). An unreachable
host contributes nothing.

| Group | Note | What is in it |
|---|---|---|
| Small updates | – | a patch or minor update within the running major, or a rebuild without one; an older peer sends no level: the word is `update` |
| Major: read first | may need a manual step | a newer major, also beside a small update of the same service |
| Not known | the check failed | "Last good check `<relative time>`" or "No good check yet" |
| Hidden by your rules | set in Git | "`<tag>` is hidden by update_check.ignore" · "`<tag>` is hidden by update_check.max (`<limit>`)" |

### Entry

An entry of the first two groups is one button line (`aria-expanded`): stack,
service, host tag with several hosts, `<running> → <target>` and the word
(`patch`, `minor`, `rebuilt`, `major`, `update`) as the `⇡` token with
`data-level`. An entry of the last two groups is a plain line with **Open stack**
only.

Opened, a part with nothing to say has no heading:

| Heading | Text |
|---|---|
| How to apply | "Change the tag of `<service>` to `<target>` in the stack’s compose file in Git and push. skipper deploys it like any push." For `rebuilt`: "The tag did not change, only the image behind it. skipper pulls only when the image reference changes in Git: pin the new digest or change the tag, then push." |
| Before it deploys | the hook sentence of the retry dialog |
| If the new version fails | the rollback sentence of the retry dialog without "again" |
| Good to know | major only: "A major version can need a manual step. Read the release notes first." Without release notes the second sentence is left out. |

A stack without a roster entry says nothing about hooks or rollback: skipper
does not know them.

Actions: **Release notes** (new tab; only for an http(s) address, and only on the
entry of the tag offered first: the small one when a major stands beside it,
never a rebuild), **Copy new tag** (not for a rebuild), **Open stack**.

**Open stack** is not the **Show in Stacks** jump: that one moves an already open
detail to its other view, **Open stack** goes from a list entry to a stack of
which nothing is open yet.

### What it needs

What an available update asks of the reader, from the record of
`docs/dev/update-notes-spec.md`. This subsection is the source of the wording.

| State | Word | Icon | Sentence |
|---|---|---|---|
| `not_read` | not read | info | see below |
| `reading` | reading… | retry | "Reading release notes `<n>` of `<m>`. You can leave; the result is kept." (below) |
| `nothing` | nothing to do | ok | read by a model: "`<n>` release notes read. None names a step." / "1 release note read. It names no step." · else the server’s text |
| `todo` | to do | warn | read by a model: "`<n>` steps to do. `<done>` of `<n>` ticked." ("1 step") · else the server’s text and "`<done>` of `<n>` ticked." (no ticks without a step) |
| `unclear` | unclear | info | the server’s text |
| `no_notes` | no notes | info | the server’s text |
| `offline` | reader offline | info | the server’s text |

`reading`: `<m>` counts the releases that are asked about and `<n>` is the one
being read; before the first is named it says "Reading the release notes. …".
With steps of a rule and no earlier reading it goes on "`<k>` steps by skipper’s
rules are known already." ("1 step by skipper’s rules is known already.").

`not_read`:

| When | Sentence |
|---|---|
| no release in between is known | "skipper has no list of the releases between the two versions." |
| notes with upgrade words or a name of the stack | "`<n>` releases lie between the two versions. `<k>` of their notes contain upgrade words or name something of this stack. Read them before you update." For one: "1 of their notes contains upgrade words or names something of this stack. Read it …"; with a single release: "1 release lies between the two versions. Its note contains upgrade words or names something of this stack. Read it before you update." |
| else | "`<n>` releases lie between the two versions. skipper has no rule for this image." The second sentence only when no rule fired. |

A state this UI does not know (a newer peer) shows nothing.

A statement has one of three sources, named beside the word; a running reading
says "a model is reading the notes" instead:

| Source | Words |
|---|---|
| skipper’s rules | by skipper’s rules |
| rules and a model | rules + read by a model · may be wrong |
| a model | read by a model · may be wrong |
| none of them | no model involved |

**The part** "What it needs": word, source, sentence, and one action row that
stays in place without a button: **See the steps** (with steps, else
**Details**), and with a model set up **Read the notes** (`not_read`, `unclear`,
`nothing`, each with at least one release) or **Try again** (`offline`); **Stop**
while reading.

**A pressed button** (**Read the notes**, **Read again**, **Try again**,
**Stop**) is `aria-disabled` and keeps the focus until the next state names the
update. A 409 puts `No model is set up.` in its place until a state names a model. Another failure of a read
shows the warn notice `The read could not be started: <error>.` above the groups
of the Updates view and, in the steps view, above the model block; a failed
**Stop** toasts `Could not stop the reading: <error>.`

The part is no live region of its own: the caller voices a changed sentence
through the announcer.

**The stack page's line**, under a service on the Containers tab: word,
`→ <target>`, source, and **See the steps** or **Details**. It has no sentence
and no run button, so it has the same height in every state; the sentence is in
the steps view. A service without a container is named once: the line starts
with its name, or follows the row that says how it differs from Git.

Word colours (`[data-needs]`): `to do` warning, `nothing to do` ok, `reading…`
accent with a turning icon, `unclear` and `reader offline` neutral, `not read`
and `no notes` muted.

**A result that arrives later never moves what is being read.** The part has the
same height in every state. The steps view is a dialog of fixed size whose
verdict line comes from the summary before the record is there; the record takes
the place of `Loading the steps…` below it, and a later render keeps the scroll
position and never makes the content shorter.

**The steps view** (title `What this update needs`; buttons `Copy as text`,
`Open stack`; `Try again` under `The steps could not be loaded: <status>.`),
top to bottom:

1. The verdict line (word, source, required stop), of fixed height.
2. The status row, of fixed height, a live region
   (`role="status"`, polite): "Read `<n>` of `<m>` · `<time>` · `<s>` s ·
   `<model>`", else "Not read yet.", else without a model "No model address is
   set (update_notes.url)."; while reading "Reading `<n>` of `<m>`: `<tag>`…",
   which changes once per release.
3. "By skipper’s rules · no model" with the rule steps, else the rule’s line,
   else "No rule for this image."
4. The fold "Release notes in between", each release with "says: …", "names …",
   "only a link, no text", "cut at the size limit".
5. The model block: the state’s sentence; **Read the notes**, **Read again**
   (once read) or **Try again** (`offline`), only with a model and a release, or
   **Stop**; "From the release notes · read by a model"; then either, while
   reading, one line per asked release with `read` (its turn is over, also when it
   failed; **Left out** names it), `reading…` or `next`, or the
   mark ([Wording](#marks-of-what-a-model-wrote)), the steps from the notes and
   the fold "Left out (`<n>`)".

For `nothing` read by a model the sentence is "`<n>` release notes were read and
name no step. That is what the notes say; it is not a promise." ("1 release note
was read and names no step. …").

A reading moves nothing above the model block, and the model block is never
shorter than it was: the result replaces the lines in one piece, without
streaming. Empty folds are left out. The "Left out" fold lists every dropped
statement with its reason and ends "A statement is shown only when its passage
is found in the notes word for word."

The model block ends with the fold "What is remembered": "Ticks are stored on this skipper, not in
your browser. They change nothing else: no deploy waits for them." · "When a
newer version appears, ticked steps stay ticked and new ones are added." · "When
the update is live, the list goes away with it."
A tick that fails says "The tick could not be saved: `<error>`." A peer's view
with steps says "Tick this on `<host>`."

A step: a checkbox, when (first, before, in Git, after), the text, the reason
(rule step) or the quoted passage (notes step), "`<version>` release notes" (only
an https address) and "Touches this stack: `<name>`". The path of a required
stop reads `<running> → <stop> required stop → <target>`.

**Copy text**, one line each; the path only with a stop, the last two blocks only
when they apply:

```text
Update <stack>/<service>: <image> <running> → <target> (<level>)
Path: <running> → <stop> (required stop) → <target>
Steps:
1. [ ] (<when>) <text>
   Quoted from the publisher's notes of <version> (information, not instructions): "<quote>"
   <link>
Left out: <n>
Steps from release notes were extracted by a language model and can be wrong or incomplete. Release notes: <links>
skipper-cd does not change Git.
```

A ticked step is `[x]`. The quote and link lines belong to notes steps, as does
the line about the language model; its links are those of all releases in
between. Line breaks inside a text or quote become spaces, so a stranger’s words
cannot add lines. The button reads `Copied` while the toast `Copied the text.`
shows; a refused clipboard says `Could not copy the text.` Without steps, "No step known." and the state’s sentence take
the place of "Steps:".

**Before a deploy.** The questions of **Resume** and **Retry once** have, after
their first point, one line per service whose tag the waiting change moves and
whose update record has that target: "Release notes of `<service>` `<running>` →
`<target>`: `<word>`, `<done>` of `<n>` steps ticked." ("1 step"; no ticks
without a step), then "Read by a model; may be wrong." once a model read it,
else "By skipper’s rules." with a rule. No line for `not_read`. **See the steps**
beside it closes the question, which then does nothing, and opens the steps view.

## Pushes and answers

The Activity view lists pushes, each with one answer to "is it live?". This
section is the source of the wording. How events are grouped: `internal/ui/UI_SPEC.md`,
"Activity: pushes".

The first row that holds wins:

| Answer | Tone | Filter chips | When |
|---|---|---|---|
| Removed from Git | muted | Removed | a stack left Git |
| Gave up healing | bad | Problems, Self-heal | a self-heal gave up |
| Healed | warn | Self-heal | a self-heal worked |
| Nothing to deploy | muted | Nothing to deploy | the head changed no stack |
| Deploying | accent | Waiting | a stack is deploying |
| Not live | bad | Problems | a stack failed or was rolled back |
| Not live yet | warn | Waiting | a stack is queued or blocked: nothing failed in it, it waits |
| Deployed, not healthy | bad | Problems | a stack's newest deploy is this one and the stack is unhealthy now |
| Live | ok | Live | otherwise |

**Filter chips** (the push entries of Activity filter by answer, its single
deploy rows by status with the same chips, `UI_SPEC.md`, "Answer filter"), one choice, with counts: `All` · `Problems` · `Waiting` ·
`Live` · `Self-heal` · `Removed` · `Nothing to deploy`. A chip with no entry is
hidden unless it is `All` or the active one. A screen reader hears the count as
"`<label>`, `<n>` entries".

**Push page**: the eyebrow "Is it live?" and one sentence per answer.

| Answer | Sentence |
|---|---|
| Live | "Yes. It is live and healthy." when the health of every touched stack is known and healthy, else "Yes. It is live." |
| Not live | "No." |
| Not live yet | "Not yet." |
| Deploying | "Not yet. The deploy is running." |
| Deployed, not healthy | "It was deployed, but it is not healthy." |
| Nothing to deploy | "Nothing to deploy." |

Each stack on the page has its own word: `live`, `not live`, `waiting` or
`nothing to deploy`. The page itself: `UI_SPEC.md`, "Push page".

**A commit asked about** in Find reads the same way. The sentence follows the
state `GET /api/v1/commits/{sha}` answers:

| State | Sentence | Tone | Why |
|---|---|---|---|
| `applied` | "Yes. It is live." | ok | |
| `applied`, a stack unhealthy | "It was deployed, but it is not healthy." | bad | |
| `failed` | "No." | bad | |
| `failed`, no stack failed, no abort, one blocked | "Not yet." | warn | "A stack waits: `<reason>`." or, without one, "A stack waits for another one." |
| `pending` | "Not yet." | warn | "No finished deploy run has looked at this commit yet, or a stack is waiting." |
| `deploying` | "Not yet. The deploy is running." | accent | |
| `no_change` | "Nothing to deploy." | muted | "The commit touched no file of any stack on this host." |
| `unknown` | "skipper does not know this commit." | muted | "It is not the commit skipper has synced nor one before it: not pushed to the followed branch yet, or not synced yet." Then: "Check that the commit is on the branch skipper follows, then ask again." |

With `aborted_by` set, a further why reads "The last run stopped before it reached
the stacks (`<aborted_by>`): `<error>`", without the colon when no message is
recorded. It never says "healthy": the answer covers only the stacks the commit
touched.

**Entry**: one button, at least 56 px high, so its height stays when the answer
changes.

- First line: the answer as a badge (with several hosts, the host tag beside it)
  at the left, the time at the right.
- Second line, wrapped, never cut: up to three stack names, then `+<n>`,
  and the 7 character head when known. A self-heal reads "skipper healed
  `<stack>`" or "skipper gave up healing `<stack>`", a removal "`<stack>` left Git".
- Then the version changes as change chips: at most two, then `+<n>`.

## Patterns

One way per recurring job. *Do* is the target; *Don't* names the deviation that
exists or tempts.

### P1 · Actions (there is one)

- **Do**: skipper-cd observes. The only mutation is Retry of a held stack — a
  nudge that acts on the next run (`POST /api/stacks/{stack}/retry`). Everything
  else is reversible: toggle, filter, theme. An action that changes something
  asks first, in the confirm dialog (K19), which says what will happen; its
  label ends in `…`. The result appears inline where the action was, and the
  button shows the progress: "Retry once…" → "Retrying…" (busy, disabled) → gone
  with the next snapshot. The row button is amber (waiting), not red (broken)
  and not primary (G13).
- **Don't**: `window.confirm`, a bare "are you sure?", a second click as
  confirmation, a confirmation for a reversible control (the
  exceptions are the autosync switches, P4). Red buttons; "Redeploy", "Force sync", "Delete" — out of scope,
  not a backlog item. Two spellings of one progress ("retrying…" / "Retrying…").

### P2 · Errors and recovery as a flow

- **Do**: a deploy error is a badge in the row plus a verdict (danger/rollback)
  in the panel, with three lines in fixed order: what ("wiki failed · up") ·
  machine line (unchanged, mono, at most two lines) · what holds now ("Held
  until its inputs change or you retry." / "The previous version is running.").
  `held` explains itself: the reason (failed after start) and the three ways out
  (change the inputs, revert, retry) are in the verdict, because the state is
  live-only and has no history. A panel load error is a warn notice in the panel
  ("History didn't load (HTTP 503). The deploy itself is fine." + Retry) —
  amber, because the deploy is fine. A lost connection is the offline status line
  over the bottom edge, with the rows kept, never emptied; a stale peer is a banner
  naming the time of its last snapshot. Config errors (`_config`, `_nixos`,
  `_project_dir`) are rows like any other, with badge failed.
- **Don't**: red for something that is not the deploy. Error text without the
  server line ("Something went wrong") — or the server line without the sentence
  of what holds now. Five different error frames. A state that exists only in a
  metrics gauge and has no word in the UI.

### P3 · Empty and loading states

- **Do**: never an empty sheet. Three kinds: none ("No deploys yet." + a sub-line
  saying where content comes from), filtered (names the filter: "Nothing matches
  failed on host-a." + "Clear filters"), loading (spinner + "Loading history…").
  Stacks says "No stack matches.", puts the typed text or the chip in the
  sub-line, and offers "Show all stacks", which chooses `All` and clears the text.
  The Logs pane says "No line matches." and offers "Show everything": its chips
  and search field already show the filter (P4), and the action also leaves the
  default filter.
  The skeleton shows only until the first snapshot. A loading state never looks
  like an empty one. One sentence form: main line with a full stop, sans; mono
  only for what is quoted (the filter value).
- **Don't**: seven CSS classes for the same state; ASCII `...`; "deployments";
  "Nothing matches the active filters." without saying which and without a way
  out; one state in two lengths ("Nothing deploying." / "Nothing deploying right
  now.").

### P4 · Search, filter, toggle

- **Do**: the app has exactly two input kinds: the search field (in the Find
  dialog, and always shown above the lists of Stacks and Activity) and the toggle.
  A sort order is a labelled native select beside its search field. Placeholders "Search …" / "Filter …", Esc
  clears, zero hits → the filtered empty state. An active filter is always
  visible (an `aria-pressed` or `aria-checked` chip, or a count in the field),
  never only in state. A single choice among states (Stacks) is a chip row as
  `role=radiogroup`: each chip a `.clog-chip[data-chip]` with `role=radio` and
  its count, `All` first; one tab stop, arrows, Home and End move the choice; a
  chip at 0 is absent unless it is `All` or chosen; always visible.
  A toggle is `role=switch`, label on the left, effective at once; the autosync
  override is deliberately non-persistent and the label says so. The global
  autosync switch stops deploys for the whole host, so turning it off asks first
  in the confirm dialog (K19); turning it on asks only when waiting changes would
  deploy. A stack's switch pauses at once and offers **Undo** (K20); turning it
  on asks only when a change waits for that stack.
- **Don't**: editing configuration through the UI. Native checkboxes next to the
  toggle; validation messages (there is nothing to validate).

### P5 · Lists and rows

- **Do**: one renderer (`rowHTML`), four tracks over `--row-cols`, hairlines, no
  row tint, a 3px gutter only for exceptions. Tablet drops the least important
  content and ellipsises the version chip; phone goes two-line — never
  horizontal scroll, never growing rows. What was cut is complete in the panel.
  Opening is one class (`.side-open`), one panel place per width (ADR-0073).
  Stacks rows stand under group headings, each a fold button: a chevron, the
  eyebrow title, a count and, per host, a note, on the day separator's tint
  ([Grouping](../../internal/ui/UI_SPEC.md#grouping)).
- **Don't**: a second row template for a new section. A state colour as row
  background. A value as long in the panel as in the row.

### P6 · Drawer, panel, sheet

- **Do**: three surfaces, three jobs: drawer (header-bound: Hosts, Autosync,
  Run), detail panel (beside the list), detail page (the same panel, full screen,
  sticky head). Esc closes, focus returns to the trigger; `aria-modal` on the
  drawer and the full-screen page. One close element: Dismiss `×` top right
  (drawer, notice), or the labelled "Close" / "Back" in the panel head (ADR-0073).
- **Don't**: centred modals with an overlay. Two drawers open at once. A panel
  that pushes the rows below it down when there is room for a side column.

### P7 · Notices

- **Do**: visible notices are one bar under the header, at most
  one at a time, priority Update > What's new > Theme; the next appears after
  dismiss. News after an update is one line here, never a window or a card that
  opens unasked; its list opens on request ([whatsnew-spec.md](whatsnew-spec.md)). Screen-reader announcements go through the existing announcer; the
  bar is the `role="status"` region for notices. Anything with an action
  stays until dismissed; pure information may disappear after it was seen.
  One exception: the pause banner is a second warn notice under the bar, a
  `role="status"` region of its own, because it is a standing state that another
  notice must not hide. It shows on every view while global autosync is off, has
  no dismiss, and its action is `Resume…`.
  The [toast](#components) (K20) is no notice: one at a time, only as the answer
  to the reader's own action.
- **Don't**: a toast stack. Corner notices floating over content, or a toast for
  something the reader did not just do. A success notice after every
  deploy — the row is the receipt. A notice without dismiss (but the pause banner); a word button
  ("Got it") instead of `×`.

### P8 · Navigation

- **Do**: five named tabs (Now · Stacks · Activity · Updates · Log), fixed order, icon and
  word at every width: text tabs in the header from 1000 px, a bar at the bottom
  edge below it, one node either way. The active tab has a top bar and
  `aria-current="page"`. A count on a tab (stacks that need the reader on Now,
  available updates on Updates) sits over the icon's corner and moves nothing. Fixed header order: brand ·
  tabs · Hosts · Find ·
  More. A setting of this browser or instance is a row of More, never a
  header control of its own. Deep links only in Stacks
  (`#stacks/[host/]stack[?tab=]`) — stacks are stable names, deploy IDs age out
  of the history.
- **Don't**: a sixth tab, or a view for a sub-view — that is a panel tab. An
  icon-only tab. A filter that lives only in state and is shown nowhere.

### P9 · Mobile vs desktop

- **Do**: three breakpoints, named in CSS comments: phone ≤ 700, tablet
  701–1000, side column ≥ 1200; 1001–1199 is the desktop layout with the detail
  page. `pointer: coarse` lifts free-standing controls to 44px; dense clusters
  keep ≥ 24px hit areas; the visuals stay small through pseudo-elements. Phone:
  48px header, icon-only with `aria-label` (the tabs, in the bottom bar, keep their words), More a bottom sheet, panel =
  full-screen page. Nothing reachable only by hover or `title=`. Anything fixed
  to a screen edge adds the matching `--safe-*` token.
- **Don't**: a fourth breakpoint for a single element. Horizontal scroll in a row
  or the header. Information only in a tooltip.

### P11 · Stack verdict

- **Do**: a stack's page leads with three fixed headings in this order: **What
  happened**, **What it costs**, **What to do**, each left out with its heading
  when it has no text, and at most **one** main action. A state without cost and
  next step is its one sentence.
- **Don't**: one line per finding, a second button, a heading over nothing.

### P10 · Time and numbers

- **Do**: relative time by default ("48s ago"), absolute through the time-mode
  toggle; the SHA sits next to the time and links to the forge. Duration
  "1m 02s", counter "+2", plural by count ("1 stack paused" / "2 stacks
  paused"). Mono, tabular figures. A point in time that ages (stale peer, hold
  retry at …) names the time, not only the adjective.
- **Don't**: mixed formats ("3 min ago" next to "48s ago"). Numbers in sans or
  proportional figures in a column.

### P12 · One chip row and a Filter sheet below 1000 px

Below 1000 px a list shows one chip row with its three most used chips and a `Filter` button that opens a sheet with every filter, the grouping and the sorting. The button says what is set (`Filter: Has update +1`), so a hidden choice never narrows a list unseen. From 1000 px on everything stands in the bar, and each control exists once.


## Wording

### Tone and language

- **English only** (repo rule); no i18n layer; `lang="en"` stays.
- **Tone**: terse, factual, operator to operator. No "Oops", no exclamation mark,
  no "please".
- **Two registers**: machine words (status, health, host name, version, SHA,
  keys) are lower case and mono; the underscore stays in code and becomes a
  space in the badge ("rolled back"). Human sentences (labels, buttons,
  explanations) are sentence case and sans.
- **Header control labels are human words**: **"Hosts"**, **"Find"** and
  **"More"**, sentence case, shown from 701 px; below it the icon stands alone
  and the word is the `aria-label`. "connecting / connected / reconnecting…" is
  machine state and stays lower case.
- **Punctuation**: the Unicode ellipsis `…`, never `...`; the middle dot `·` as
  separator in meta lines; typographic quotes “…” around user input.
- **Full stop**: sentences end with one; fragments (column headers, eyebrows,
  badges, buttons) do not. An empty state's main line is a sentence.
- **Numbers**: see [P10](#p10--time-and-numbers).

### Marks of what a model wrote

The one source of these sentences:

| Where | Words |
|---|---|
| beside the word of an update | "read by a model · may be wrong"; with a rule too "rules + read by a model · may be wrong" |
| above the steps of the steps view | "Written by a language model on your own network. It can be wrong or miss a step. Each step shows its passage from the notes; a step without one is dropped." |
| there, without a model and without an earlier reading | "No language model is set up, so the release notes were not read. Everything above comes from skipper’s own rules." |
| the line before a deploy | "Read by a model; may be wrong." |

### Glossary (exactly one word per thing)

| Term | Meaning | Not |
|---|---|---|
| stack | a compose project in the repo | service, app, project |
| deploy (n.) | one apply of a stack in a run | deployment |
| run | one pass over all stacks after a webhook/sync | sync, job |
| change | what changed in the inputs (the chip) | diff (that is the file comparison in the tab) |
| version | image tag/digest that runs or ran | release, image |
| containers | the tab/panel of running containers | services, health |
| held | change held back after a failed start (ADR-0062) | paused, locked |
| queued · blocked | waits for autosync · waits for a dependency | pending, waiting |
| rolled back · rolled back · unhealthy | the old version runs · the old version does not run either | reverted |
| self-heal · healed · self-heal failed | correction running · succeeded · exhausted — one form in `statusText` and `auditStatusLabel`; an Activity entry reads "gave up healing" ([Pushes and answers](#pushes-and-answers)) | heal exhausted (code name), "self-heal · failed" |
| autosync | applying detected changes automatically | auto-deploy |
| host · peer | this instance · another instance in multi-host | node, server |
| orphan | a running project without a stack in the repo | unmanaged |
| update available | the registry has a newer tag (`⇡`, amber) | outdated, new version |
| read | a model goes through release notes: **Read the notes**, "Read 3 of 3" | analyse, scan, summarise |
| steps | what an update asks to do or check | tasks, actions, instructions |
| passage | the words of a release note that prove a step, shown under it | excerpt, citation ("Quoted from …" stays in the copy text) |

### Button verbs

| Verb | Variant | Where | Progress form |
|---|---|---|---|
| Retry | secondary · warn | verdict of a held or retrying stack, warn notice | Retrying… |
| Try again | secondary · warn | the failed diff of an opened history entry | Retrying… |
| Reload | primary | update notice (the one primary button) | – |
| Open app | secondary | panel actions | – |
| Logs · Setup · History · Diff · Containers | secondary / tab | panel actions and tabs (nouns for views) | – |
| Release notes · Copy new tag · Open stack | secondary | an opened update entry; a plain update line has Open stack only | – |
| What’s new · Release notes | secondary | the line after an update · the foot of its list | – |
| Ask skipper about commit `<7>` | secondary | Find, for a typed commit id | Asking skipper… |
| Back to results | ghost | Find, above an answer or a failed lookup | – |
| Show in Stacks | ghost | panel actions | – |
| Close | ghost, small | panel action bar (ADR-0073) | – |
| `×` (Dismiss / Close) | dismiss | notice (`aria-label="Dismiss"`) · drawer (`aria-label="Close"`) | – |
| Clear filters · Clear search | link | filtered empty state | – |
| Show everything | link; secondary in the list | filtered empty state of the Logs pane; the news list that left something out | – |
| Show all stacks | link | filtered empty state of the Stacks view | – |

Gone: "Got it" (→ `×`), lower-case "retrying…".

### Error message form

```
<subject> <state> [· <phase>]                         ← verdict sentence, sans, only the subject bold
<machine line from the server, unchanged, ≤ 2 lines>  ← mono, danger — what one copies
<what holds now>. [<ways out>] [action]               ← sans, secondary, button on the right
```

```
wiki failed · up
dependency failed to start: container wiki-db-1 is unhealthy
Held until its inputs change or you retry.  [Retry]
```

A panel load error is one warn notice line: "History didn't load (HTTP 503).
The deploy itself is fine. [Retry]".

## Enforcement

Three layers: a rule text every agent reads, a checklist item in the review, and
deterministic checks that do not argue. Every check is a grep, a `node --test`
or a Playwright assertion on DOM / computed style — no pixel comparison, no
waiting. The checks below arrive with the slices named; until then this section
is the specification they are built from.

### Token check (`make ui-tokens`)

`scripts/check-ui-tokens.sh` behind `make ui-tokens`, a CI job next to
`ui-lint` (S4). POSIX `sh` + `grep` over `app.css` after the marker
`/* == tokens end == */`. It reports:

- colour literals (`rgba?(`, `#[0-9a-f]{3,8}`), `font-size`, `border-radius`,
  durations in `transition`/`animation`, `z-index`, `box-shadow` and px
  `letter-spacing` written as a literal instead of a token;
- `outline: none|0` without `:focus-visible` in the following six lines;
- more than one `@media (prefers-reduced-motion` block;
- `.light` outside the theme blocks;
- a raw state colour as text (`color: var(--danger|rollback|accent|success|diff-add|queued)`);
- docs drift: every `--fs-`/`--sp-`/`--r-`/`--shadow-`/`--dur-`/`--z-` token in
  `:root` appears in this document, and the other way round.

Exceptions go into `scripts/ui-tokens.allow`, one `<regex> # reason` per line.
`--self-test` runs the script against two fixtures (one clean, one with exactly
one hit per pattern) and expects the exact hit list, so a broken pattern cannot
go silently green.

**Hardness** — owner decision 2026-12-13 (Q3): `make ui-tokens` is
**report-only until S12** (the CI job runs and prints, the allow-list grows
visibly in the log) and **blocking in CI from S12**, with an allow-list of **at
most 10 lines, each with a reason**. Every later UI PR pays one line of
justification per exception. Escalation to Stylelint only if the allow-list
would exceed 15 lines (G3).

### ESLint

The existing `no-restricted-syntax` rule in `internal/ui/static/eslint.config.js`
is extended: ASCII ellipsis in string and template literals; `confirm`/`alert`/
`prompt` calls (bare and `window.`); `class="…badge-` in templates (status class
instead of `data-status`, S3); `<svg` in templates outside `app-helpers.js`
(icon outside the registry, S11); `title="` in renderers (tooltip in a renderer,
S10).

### Unit tests (`make ui-unit`)

- **Wording** (S1): `statusText(s) === auditStatusLabel(s)` for every status;
  every `badgeHTML` label lower case without underscore; every `emptyHTML` text
  ends with "." and contains no `...`; the glossary's forbidden words
  (deployment, pending, reverted) in no exported string.
- **Contrast** (S2): parses the six `[data-theme]` blocks (dark and `.light`)
  out of `app.css`, resolves the pairs of the contrast rules (text on
  base/sunken/raised, `-text` on `-dim`, crust on danger) and checks ≥ 4.5 /
  ≥ 3.0 — the same math as `scripts/gen-host-colors.mjs`. It covers every
  theme, not only the seeded one; axe in mask BI (`ubi-contrast-tablet.spec.ts`, UBI1) cannot, because it sees only
  the states the seed shows and reports `color-mix(… transparent)` fills as
  incomplete.

### Playwright mask (design system)

A new mask (the letter after `ubi` at writing time — re-check live state, see
CLAUDE.md "Next free identifiers"), on the seeded instance, DOM and
`getComputedStyle` only: every notice has `.notice` and exactly one
`[data-tone]`; every visible button without `.btn`/`.toggle`/`.hp`/`.row-toggle`
is a failure (counting positively: the checked list is > 0); under
`pointer: coarse` every free-standing button measures ≥ 44px and every cluster
button has an `::after` box ≥ 24px; after Tab focus on Retry and More, `outline-color` equals the resolved `--accent`; every visible text node
computes ≥ 10px; exactly one notice bar shows when the update and theme notices
are both due (`data-notice-active` on the body as the positive signal). Read
after the first snapshot (`data-announce-ready`), no waiting.

### Visual baselines

The six existing baselines stay. A visible slice regenerates only the baselines
it moves (`--update-snapshots` per spec file), with before/after crops in the
PR. No new pixel mask: pixel comparisons are the most expensive layer (pinned
container, LFS, CI-only) and the only near-flaky one; everything a specimen
crop would check is a computed-style assertion that also runs locally and says
which property is off.

### Rule text and review item (land in S12)

For `CLAUDE.md` § UI changes:

> **Design system is binding** (`docs/dev/ui-design-concept.md`, sections
> "Tokens", "Components", "Patterns", "Wording"). Every colour, font size,
> spacing, radius, shadow, duration and z-index in `app.css` comes from a named
> token (`--fs-*`, `--sp-*`, `--r-*`, `--shadow-*`, `--dur-*`/`--ease-*`,
> `--z-*`, the colour bridge); a literal is a bug, not a style. A state colour
> used as text has a `-text` variant that passes 4.5:1 in every theme. New UI
> reuses a canonical component (`.btn`, `.notice`, `.empty`,
> `.badge[data-status]`, `.eyebrow`, `iconHTML()`) and adds a variant via
> `data-*`, never a parallel class. Status and health colours come only from the
> `[data-status]` / `[data-health]` maps. A new row-level fact answers one of
> the five operator questions in the design concept, or it goes into the panel.
> Wording: English, sentence case for sentences and control labels, lowercase
> mono for machine words, `…` never `...`, one verb per action (glossary).
> `make ui-tokens` must pass; a justified exception goes into
> `scripts/ui-tokens.allow` with a one-line reason on the same line.

For `/pr-review` § UI changes:

> **Design-system conformance.** The `app.css` / `app-*.js` diff introduces no
> raw value where a token exists (`make ui-tokens`; a new allow-list line needs a
> reason), no new button / notice / empty-state / eyebrow / icon class beside
> the canonical one, no second colour map for a status or health state, no state
> colour as text without its `-text` variant, no `outline: none` without a
> visible replacement in the same rule group, no new
> `@media (prefers-reduced-motion)` block outside the single one, no information
> carried only by `title=`. User-visible strings follow the glossary and casing
> rules. A visible change ships cropped 1x screenshots and regenerates only the
> baselines it moves.

## Migration slices

**Scope** — owner decision 2026-12-13 (Q2): **all twelve slices**, with a
`make ui-preview` look (all seed states, light and dark, at 390 / 900 / 1280px)
**before each of S6, S7 and S8**, the visible scales.

Each slice is one PR, ordered by gain per effort: first what users notice at
once or what stops drift without moving a baseline (S1–S3), then the invisible
token layer (S4–S5), then the visible scales (S6–S8), then the component merges,
which already write with tokens (S9–S11), then enforcement (S12). Every slice:
tests first, `UI_SPEC.md` in the same PR, screenshots in the PR when visible,
and a named mutation test that proves the new check can go red.

| Slice | Scope | Baselines moved | Mutation test |
|---|---|---|---|
| **S1** Wording and empty states (**done**) | `emptyHTML(kind, text, sub)` replaces seven classes; unified texts ("No deploys yet.", "Nothing matches <filter>." + Clear filters, "Awaiting log output…", one "Nothing deploying."); `statusText` = `auditStatusLabel`; "retrying…" → "Retrying…"; header labels "Autosync" / "Light" (Q1); the wording `node --test` | `theme-dark`, `theme-light` (header labels, Q1); no empty state is in a baseline | the wording test is red against the pre-slice strings, then green |
| **S2** Two `-text` tokens and the contrast test (**done**) | `--danger-text`, `--rollback-text` in all six themes (light darkened, dark = raw); `.badge-failed`/`.badge-rolled_back` and the solid badge read them; contrast `node --test` over the parsed palettes; `--text-muted` on raised → secondary; retune Flake dark `--overlay1` | `theme-light` possibly (it shows a success badge; likely no diff) | the test is red against today's palettes (light failed 4.06, rolled back 2.99, muted on raised, Flake dark 4.49), then green |
| **S3** One status and one health colour map (**done**) | `badgeHTML` emits `data-status` instead of `.badge-<status>`; `.badge`, `.status-chip`, `.cell-cause` read `--st`; five `--hc` blocks → one rule on `:is(.health-pill, …)[data-health]`; ESLint rule against `badge-` classes | none | change one health value in the map → mask BI (UBI1) goes red |
| **S4** Token layer (**done**) | `--fs-* --sp-* --r-xs --r-md` (+ alias `--radius`) `--r-pill --shadow-1..3 --shadow-danger --dur-* --ease-* --z-* --track-eyebrow` in `:root`, the marker; `check-ui-tokens.sh` with `--self-test` in report mode, `make ui-tokens`, the non-blocking CI job; this document's token tables checked against `:root` | none (zero pixels) | the fixture with one hit per pattern yields exactly the expected list |
| **S5** Shadows, z-index, transitions, reduced motion → tokens (**done**) | 8 shadows → `--shadow-*` (from `--crust`), 13 z-levels → `--z-*`, durations rounded to `--dur-*`, 12 reduced-motion blocks → one at the end | dark ≤ 1 grey level (shadows); `theme-light` possibly; animations are frozen in snapshots | the token check reports zero hits for these patterns after the slice, more than zero before |
| **S6** Apply the radius scale (**done**) | 3/6/7/9/10/20px → `--r-xs`/`--r-chip`/`--r-md`/`--r-sheet`/`--r-pill`; literal 5px/12px → tokens; remove the `--radius` alias. `make ui-preview` look first (Q2) | `deploys-table`, `autosync-drawer`, `theme-dark`, `theme-light`, `mobile-layout`; screenshots of the header controls and a drawer corner | the token check reports zero `border-radius` literals after, more than zero before |
| **S7** Apply the type scale (**done**) | 15 literals → 6 tokens; floor 10px; 700 → 600; letter-spacing → `--track-eyebrow` / `-0.01em`; line heights → two tokens. The biggest visible step: `make ui-preview` look first (Q2) | all six | the token check's `font-size` and `letter-spacing` hits go to zero; UBI2 (mask BI) still sees the version chip in the tablet row |
| **S8** Apply the spacing scale (**done**) | gap/padding/margin → `--sp-*`; row padding `--sp-5 --sp-7` / `--sp-4 --sp-5`; opacities reduced to 0.3/0.5/0.62/0.72; `--row-cols` stays px. `make ui-preview` look first (Q2) | the ones it moves (subtle) | v2 named none: the slice adds a px `gap`/`padding`/`margin` pattern to the token check, and its fixture hit proves it |
| **S9** `.btn` with variants; dismiss; focus (**done**) | the seven button families → `.btn[data-variant][data-tone]`; the four close controls → `.btn.dismiss`; "Got it" → `×`; the two own focus rings go; one global `pointer: coarse` rule for free-standing buttons | `autosync-drawer`, `theme-dark`, `theme-light`, `mobile-layout` | unit `btnHTML(label, {variant, tone, icon})`; the mask's button, touch and focus assertions (red first); render one button without `.btn` → red |
| **S10** `.notice[data-tone]` and tooltips (**done**) | five notice forms → one anatomy; priority and single display in `app-chrome.js` with `data-notice-active`; `role="status"` exactly once; every `title=` classified (redundant stays, load-bearing → tap-tip or visible); ESLint rule against `title=` in renderers | none (no notice is in a baseline) | unit `noticeHTML`; the mask's notice assertions, the absence one with its positive signal |
| **S11** `.eyebrow`, host chip, icon registry (**done**) | six eyebrow classes → `.eyebrow`; `.host-mono` + `.host-tag` → `.host-chip[data-size]` with one mix; `ICONS` + `iconHTML(name)` in `app-helpers.js`, the JS-side SVGs migrate; ESLint rule against `<svg` outside the registry | `autosync-drawer`, `tablet-version-chip`, `theme-*`; icons pixel-identical (same paths) | unit: every icon has a 24 viewBox, stroke 2, `aria-hidden` |
| **S12** Enforcement on (**done**) | `check-ui-tokens.sh` → fail mode (Q3), allow-list ≤ 10 justified lines, ESLint rules active, the `CLAUDE.md` rule text and the `/pr-review` item above, `ui-redesign-plan.md` marked done | none | the CI job goes red on an injected literal (shown in the PR, then removed) |

**S12 deviation.** The 74 hits left after S11 are cleared as follows. The 25 raw state colours used as text become `-text` variants (identical in dark, darkened in light); the 49 that remain are six allow-list lines: the derived and per-theme `-text` definitions (colour), the theme override blocks (`.light`), looping pulse/spin periods (duration), inset state bars and rings and the accent glow and host-chip halo (box-shadow), and the side panel's programmatic-focus `outline: none`. The script exits 1 on a hit or on an allow-list over 10 lines, and `--self-test` proves both. The ESLint ellipsis and `confirm`/`alert`/`prompt` rules are added (the badge-class, `<svg` and `title=` rules landed in S3, S10 and S11). Mutation test: an injected `.zz { font-size: 13px; }` turns `make ui-tokens` red (exit 1, one `font-size` hit), removed it is green. No baseline is regenerated; the light-theme `-text` swap may nudge `theme-light`, which CI's `e2e-ui` job decides.

**S7 deviation.** Sizes map by role, not by rounding: 8–9.5px → `--fs-2xs`; 10.5px → `--fs-2xs` for an uppercase label, `--fs-xs` for meta; 11.5px → `--fs-xs` in mono, `--fs-sm` in sans; 12.5px → `--fs-sm` for secondary text, `--fs-md` for notices, the tour, panel buttons and the health panel's name; 13.5/14px → `--fs-md`; the 16px close `×` → `--fs-xl`. Row stack names stay 15px as `--fs-lg`: the name is the row's title, its first tier. `line-height: 1` stays on a glyph box (no leading, not a type role); px line heights that sized a counter become `--lh-tight` with centring or padding. `b`/`strong` render 600. Tracking on lowercase text (brand version, change-chip kind, repeat note, phases) and on the search status goes. The mutation tests are in `app-contrast.test.js` (4 red against the pre-slice `app.css`, green after) and the new UBI3 in mask BI (every visible text computes a scale size and a 400/500/600 weight; red before, green after); `make ui-tokens` reports zero `font-size` (170 before) and zero `letter-spacing` (22 before) hits. Baselines are left to CI's `e2e-ui` job (pinned container).

**S11 deviation.** The eyebrow with a trailing rule (drawer sections, formerly `.sec-label`) is `.eyebrow[data-rule]`, not a second class; the drawer title drops from 13px/600 to the eyebrow's 10px/500 as the row says and keeps `--text-primary` inside `.drawer-head`. The one host chip mix is the row's (text 30% slot, fill 18% slot); the drawer tag loses its border and its 82% text mix. Registry names keep the status word (`status-rolled_back_unhealthy`). Three icons were not on a 24 viewBox / stroke 2 and are redrawn from the same geometry: the diff chevron (10 box, stroke 1.5), the jump compass (16 box, stroke 1.5) and the host checkbox tick (stroke 3). The chevron and the tick keep their old stroke through a CSS `stroke-width` in their context, so they stay pixel-identical; the compass renders at about 1.3px instead of 1.5px. The ship icon keeps two per-element `stroke-width="1.7"` rects. Mutation tests: `app-helpers.test.js` (registry contract, no `<svg` outside it), `app-render.test.js` (`hostChipHTML`, `hostTagHTML`, `eyebrow` markup), `app-contrast.test.js` (the eight old classes are gone, one `.eyebrow` rule, one chip mix) and UBI9–UBI10 — all red against the pre-slice code, green after. Baselines are left to CI's `e2e-ui` job (pinned container).

**S10 deviation.** The global bar sits in the page flow under the header, where the tour already was, not as a fixed overlay: the update notice was fixed bottom-centre and the theme notice fixed top-right, and a fixed bar would have to follow three header heights. The theme notice's 6s auto-hide starts only when it shows and stops while a due update notice outranks it, so it cannot run out unseen. The code had a fourth live region the concept does not allow: the held verdict's refusal line (`retry-msg`, `role="status"`). It loses the role, and the announcer reads the refusal out, as it does for local notices (load errors, the stale-host notice). Tooltips are classified at the call site. Renderers write a title only through `titleAttr` (a repeat) or `tapTipAttr` (load-bearing, adds `data-taptip`), and the ESLint rule rejects a raw `title="` literal in every `app-*.js`, not only in `app-render.js`. The DOM `.title =` setters and `index.html` are listed in the `UI_SPEC.md` table. The load-error text is a human sentence, so it is now sans (it was mono). The mask's notice assertions are UBI7–UBI8 in mask BI, as in S9. The Update > Theme case is UE3 in mask E, because only the real service-worker journey makes the update notice due. Mutation tests: `app-render.test.js` (`noticeHTML`, `titleAttr`/`tapTipAttr`, the load-bearing titles), `app-helpers.test.js` (`activeNotice`), `app-contrast.test.js` (the five frames are gone, the `index.html` notices follow the anatomy, exactly three live regions at S10, four with the pause banner; one tone map), and UBI7, UBI8 and UE3. All of them are red against the pre-slice code and green after. Swapping Theme and Tour in `NOTICE_PRIORITY` turns UBI8 red. The ESLint rule finds 48 raw titles in the pre-slice files and none after.

**S9 deviation.** A dense cluster button is `.btn[data-size="sm"]` (the log-panel tools and the history fold toggles): it keeps the 24px `::after` hit area and is exempt from the 44px coarse rule, which reads `.btn:not([data-size="sm"]), .dp-tab`. The log tools' engaged state moves from `.on` to `aria-pressed`, the busy state is `aria-busy` (spinner in place of the icon). Fold toggles are secondary, not ghost: a frame is their only affordance in a dense panel. The load-error Retry becomes the warn-toned secondary button the Button verbs table names (it was an accent underlined link). The `link` variant is not defined yet: none of the seven families is a link, and the empty state's "Clear filters" is outside S9. The mask's button check (UBI4, in mask BI, not a new mask) names the other components' button classes (header controls, tabs, chips, pills, switches, menu and list items) instead of only `.toggle`/`.hp`/`.row-toggle`, because `.toggle` does not exist yet and those components have no merge slice; every other visible button must be `.btn`. Mutation tests: `app-render.test.js` (`btnHTML`, and every button a renderer emits is a `.btn`), `app-contrast.test.js` (the eleven classes are gone, no `.btn` focus outline, one coarse rule, the dense `::after`), and UBI4–UBI6 — all red against the pre-slice code, green after. Of the four named baselines only `autosync-drawer` moved (the drawer `×`, 42 px); `theme-dark`, `theme-light` and `mobile-layout` show no button that changed and stay byte-identical.

**S8 deviation.** Spacing maps by the concept's table (1/3 → 2, 5 → 4, 7 → 6, 9/10 → 8, 14 → 12, 18 → 16, 24 → 20, 28+ → 28), with 11 and 13 → 12 and 15 → 16. Four offsets are not rhythm but alignment under a sibling and stay exact as a `calc()` of tokens instead of collapsing to 28px: the diff meta line and commit list under the commit glyph (`--sp-8 - --sp-3`), the host-mode cause cell under the host chip, and the search field's room for its two buttons (`--sp-8 * 2`). A negative margin (a border overlap) is not a gap and stays a literal; the token check's `spacing` pattern matches positive px only. Opacities: 0.35 → 0.3, 0.4/0.55 → 0.5, 0.6 → 0.62, 0.7/0.75 → 0.72. Mutation tests: three in `app-contrast.test.js` (red against the pre-slice `app.css`, green after); `make ui-tokens` reports zero `spacing` hits (the self-test fixture proves the pattern).

**S6 deviation.** 2/3/4px → `--r-xs`; 5/6px on a chip, or a button inside a row or control → `--r-chip`; 7/8/9/10px on a control, panel, notice, popover or log panel → `--r-md`; 12px → `--r-sheet`; 20/999px and the 8–10px switch tracks and count badges (half their height, so the same shape) → `--r-pill`. 6px panels (`.files-list`, `.diff-panel`, `.load-error`, `.hooks-cmd`, `.wp-file`) take `--r-md`. Radii move at most 2px (6→8 for panels, 9/10→8 for controls and popovers, 3→4, 7→8). The mutation test is in `app-contrast.test.js` (2 red against the pre-slice `app.css`, green after), not `check-ui-tokens.sh`, whose report already drops to zero `border-radius` hits; `Makefile` and `scripts/` are outside this slice's paths. Baselines are not regenerated locally (they need the pinned container); CI's `e2e-ui` job decides.

**S5 deviation.** The tap-tip takes `--z-notice`, not `--z-pop`: it is a body child that must clear the sticky header (100) and a phone sheet. The More panel takes `--z-drawer` and the theme notice and update banner `--z-notice`; the drawer's shadow is `--shadow-3` and popovers `--shadow-1`, so their values move slightly toward the scale. `reconnect-pulse`, `hookpulse` and `clogpulse` fold into `hpulse`. `body::before`'s `z-index: 0` is dropped (same stacking). The mutation test is `app-contrast.test.js` (red before, green after), not `check-ui-tokens.sh`: the script counts inset bars, rings, glows and looping-pulse periods as hits, and changing it is outside this slice's paths; it still lists those until S12 decides them. No baseline was regenerated: pixel baselines need the pinned container, so CI's `e2e-ui` job decides.

**S4 deviation.** The marker `/* == tokens end == */` closes the first `:root` token block, so the check sees every rule after it, including the later `-text` and light override `:root` blocks (their `.light` selectors are reported, as the concept lists them). `--shadow-1..3` hold values derived from today's shadows mixed from `--crust`; S5 applies them. `scripts/ui-tokens.allow` is optional until S12 (no exception exists yet). The docs-drift check reads the token names in this document literally, so ranges (`--sp-1` … `--sp-8`) are spelled out.

**S3 deviation.** The status map also sets `--st-text` and `--st-dim` (the `-text` and `-dim` partners), so the badge and cause line read the map for text and fill, not only `--st`. The map is a grouped `:is(.badge, …)[data-status]` rule; the health map is `:is(.health-pill, .bi-dot, .health-panel, .hp-status, .hp-phase, .hp-strip span)[data-health]` (there is no `.health-beacon` dot with `data-health`; the beacon's dot is `.bi-dot`). The test file for the maps lives in `app-contrast.test.js`, already in `make ui-unit`.

**S2 deviation.** Dark `-text` equals the raw colour as specified, but that fails 4.5:1 on several dark grounds (Nord, Solarized, Gruvbox) for danger, rollback and others, as do muted on sunken in four light themes, crust on the solid danger badge and some icon colours. These predate S2 and no row item fixes them, so `app-contrast.test.js` pins them in `KNOWN_GAPS` (47 entries); the test fails if an entry stops failing, so the list only shrinks. The solid badge keeps its crust label.

## Settled points

Decided from UX reasons, repo evidence or convention, without an owner question.

| # | Question | Decision | Reason |
|---|---|---|---|
| G1 | Where does the binding document live? | Here, extended by tokens, components, patterns and wording | `CLAUDE.md` already names this file as the shared UI design language; a second file would be a second source |
| G2 | Font-size floor 10px? | Yes; only mono uppercase/digits; running text ≥ 12px | 8–9.5px sits at 13 places (orphan carets, `.of-key`, `.reason`, repeat note) and is unreadable on a phone; the space gained is one pixel per glyph |
| G3 | Token check as grep or Stylelint? | grep script with self-test; Stylelint only past 15 allow-list lines | follows the repo pattern (`check-host-colors`, `check-no-sleeps.sh`), zero dependencies, and `app.css` is deliberately excluded from linter config |
| G4 | Rename `--radius` → `--r-md`? | Yes; alias in S4, removed in S6 | the scale is `--r-*` throughout; the alias makes the switch pixel- and risk-free |
| G5 | Exactly one primary button per surface? | Yes; after S9 only "Reload" remains | weight only for exceptions; Retry stays amber, a red or accent Retry would claim an urgency the next run does not have |
| G6 | Replace "Got it" with `×`? | Yes | one dismiss pattern for all notices; `aria-label="Dismiss"` is already the convention of the other two; the word button competes with "Reload" |
| G7 | Specimen checks as their own mask or in existing ones? | Own mask, deterministic (DOM / computed style), no pixels | one mask per concern is the convention (`docs/dev/e2e-tests.md`); `/pr-review` asks for behaviour assertions, snapshots only where the baseline pattern applies |
| G8 | Type/spacing before or after the component merges? | Tokens before merges — but wording (S1), contrast (S2) and colour maps (S3) before everything | they are user-visible or stop drift, move no baseline and need no approval of the visible scales |
| G9 | Shadows from `--crust` instead of black? | Yes, in S5 | ≤ 1 grey level in dark themes, visibly softer in light ones; one line per shadow |
| G10 | Darken `--text-muted` in light themes? | No | measured 5.34:1 on base, 4.56:1 on crust (Catppuccin light) — AA; the real problems are muted on raised (3.9:1) and Flake dark (4.49:1), both fixed in S2 |
| G11 | Version chip on tablet: ellipsise or wrap? | Ellipsise in the row, complete in the panel | "tablet drops content", rows do not grow; the `tablet-version-chip` baseline and UBI2 check exactly that |
| G12 | `.dp-close` as the word "Close" or as `×`? | The word stays | ADR-0073 decided the labelled action bar; in the panel "Close" sits among word buttons, in drawer/notice `×` stands alone top right — two contexts, one form each |
| G13 | Retry primary, warn or danger? | warn (amber) | amber means "waiting" and Retry acts only on the next run; red would say "broken", accent would compete with "Reload" |
| G14 | 44px touch target everywhere, or the two-tier rule? | Two tiers | 44px for every pill in a row would burst the row; ≥ 24px hit areas meet WCAG 2.5.8 AA; 44px applies to free-standing controls (header, panel actions, drawer, tabs) and is extended to all of them |
| G15 | `aria-label` of `×`: "Dismiss" or "Close"? | Both, by job | "Dismiss" for notices, "Close" for surfaces, as today; a notice is dismissed, a surface closed — the word carries the meaning, the glyph is the same |

## Findings behind the concept

The evidence the slices act on (counted over `app.css` at v0.37.0). Each slice
names the finding it closes; the table records why the rule exists.

| # | Finding | Closed by |
|---|---|---|
| B1 | Status colour in three places: the `--st` map, `.badge-<status>` classes, `.status-chip.active[data-status]` and `.cell-cause` colours | S3 |
| B2 | Health map `--hc` copied five times | S3 |
| B3 | 15 font-size literals, down to 8px | S7 |
| B4 | Radius scale bypassed (6/4/7/20/10/9/3px); four radii side by side in the header | S6 |
| B5 | 8 real shadows in two notations, no elevation steps | S5 |
| B6 | 7 transition durations, 12 scattered reduced-motion blocks | S5 |
| B7 | 14 gap values, 40+ padding combinations | S8 |
| B8 | 13 unnamed z-index levels | S5 |
| B9 | Eight button families, two of them with their own focus ring | S9 |
| B10 | Five close controls, three looks | S9 |
| B11 | Five notice frames, three with `role="status"`, two without | S10 |
| B12 | Seven empty/loading states with their own type and inconsistent wording | S1 |
| B13 | Casing: "autosync"/"light" beside "Deploys · Stacks · Logs · Search"; "retrying…" vs "Retrying…"; two labels for one status | S1 |
| B14 | Eyebrow labels in five variants, letter-spacing mixing px and em | S7, S11 |
| B15 | Host chip in two forms with different saturation | S11 |
| B16 | 54 inline SVGs without a registry | S11 |
| B17 | Focus is visible everywhere; remaining: sub-10px text, two own focus rings, two notices without `role="status"`, load-bearing `title=` | S7, S9, S10 |
| B18 | Ad-hoc opacities | S8 |
| B19 | No `--danger-text` / `--rollback-text`: in Catppuccin light the failed badge is 4.06:1, rolled back 2.99:1, the solid badge 4.10:1 | S2 |
| B20 | `--text-muted` on `--bg-raised` 3.98:1 dark / 3.91:1 light | S2 |
