# skipper-cd Web UI — Specification

Single-page application served at `/` when `ui_enabled: true`. No external JS dependencies. The app is a set of plain-script `static/app-*.js` files, loaded in the fixed order of the `appScripts` table in `static.go` (which renders the `index.html` tags, the service-worker shell and the routes) and served same-origin by `ScriptHandler` (ADR-0035s); its pure, DOM-free helpers (time/duration formatting, health/level classification, diff-line classing, …) are extracted into `static/app-helpers.js`, loaded first so the app files call them as globals — and exercised in isolation by a `node --test` unit layer (`app-helpers.test.js`, `make ui-unit`) with no build step (ADR-0035). `static/app-state.js` (loaded after the pure layers, before the views) defines the `App` namespace the app's files share instead of a common closure: `App.state` is the store of every SSE snapshot the views read (`rosterSnap`, `healthSnap`, `peersSnap`, `selfHost`, `repoWebURL`, the display mode `absoluteTime`, …) and `App.resolve` the per-host resolvers over it (`healthMapFor`, `repoWebURLFor`, …); the stream dispatcher writes the store, everything else only reads it. The views are cut by this shape — `static/app-chrome.js` (the app chrome: announcements, the surface registry and focus management, header Find dialog, theme, view switching and cross-view jump, the Now tab's count, tap-tips, PWA prompt, `App.chrome`; wired first so every view can register its surfaces), `static/app-clog.js` (the container-logs panel, `App.clog`), `static/app-autosync.js` (the autosync control + drawer, `App.autosync`) `static/app-logs.js` (the Logs view, `App.logs`) `static/app-panels.js` (the row detail panels and the affordances that open them — app-link popover, icons — shared by every view, `App.panels`) `static/app-detail.js` (the [detail selection](#expandable-panels): which row of a view has its detail open and on which pane, the shared health/history/hooks panes, `App.detail`) `static/app-hosts.js` (the multi-host surface: peer rows, host chips, Hosts drawer and filter, `App.hosts`; the dispatcher stores a peers snapshot, then calls `App.hosts.applyPeers()`) `static/app-roster.js` (the Stacks view: roster, peer roster rows, row card, stack search, `App.roster`) and `static/app-deploys.js` (the Deploys view: the pushes list, table and rows, skeleton/empty states, run drawer, deploy-event ingest, time/version/filter controls, row-click delegation, `App.deploys`) — `static/app-updates.js` (the [Updates view](#updates-view) and its tab count, `App.updates`), `static/app-needs.js` ([what an update needs](#what-an-update-needs), `App.needs`) and `static/app-stream.js` (loaded last) is the SSE stream: the `/api/events` connection, the dispatcher that applies each state snapshot to the store and the views, the offline notice and the wake-up, `App.stream`; at its bottom sits the bootstrap, the one ordered sequence of `init()` calls that starts the app (each `init()` registers a view's document-level listeners, so the order decides who sees a key first). The pure HTML-string renderers — status badges and chips, commit links and the diff panel's commit header, the roster row cells, the autosync drawer rows, … — live in `static/app-render.js`, loaded right after the helpers and unit-tested the same way (`app-render.test.js`); a renderer that needs app state takes it as a parameter (the repo base URL, the clock) rather than reading a global, which is what lets it run under `node`. The stylesheet lives in `static/app.css`, linked from `index.html`'s `<head>` and served same-origin (`AppCSSHandler`), so `index.html` stays the app-shell markup only (ADR-0035s). Real-time deployment events via SSE (`/api/events`); real-time log lines via SSE (`/api/logs`). The `/api/events` stream also carries `autosync` and `queue` events that drive the autosync controls and the queue drawer live (see [Autosync](#autosync)), and a `health` snapshot that drives the per-stack [Stack health](#stack-health) pill.

---

## Design

Nautical-industrial theme, built on a **configurable palette** (`ui_theme` in `skipper.yml`, see [`docs/user/configuration.md`](../../docs/user/configuration.md#web-ui-theme)): **Catppuccin** (Mocha dark / Latte light) is the default, plus five built-ins — **Nord**, **Solarized**, **Gruvbox**, **Rosé Pine**, **Flake** — each with its own dark and light variant. The theme is a per-deployment choice, baked server-side into `<html data-theme="…">` at serve time (`ui.IndexHandler`); it never flashes because it is present in the initial HTML, not applied by JS. When enabled (`ui_theme_switcher`, off by default), the **Palette** group of the [More popover](#more) additionally lets a single browser override it locally without touching the deployment (see [Theme override](#theme-override)). Dark/light is a separate, per-browser axis: the appearance row in [More](#more) only flips a `.light` class on top of whichever theme is active (`localStorage` key `colorScheme` = `light`/`dark`; while none is saved the page follows the OS `prefers-color-scheme`, live; the pre-paint script `app-prepaint.js`, loaded blocking in `<head>`, applies the class before first render — dark is the stylesheet default per theme, so neither a saved nor an OS preference can flash). `color-scheme` follows the active variant.

One semantic token layer consumes the palette; all tints, borders and glows are derived from it via `color-mix()`, so no component rule names a raw colour:

| Token | Meaning |
|---|---|
| `--accent` | Active deploy, brand accent, active toggles, connecting |
| `--success` | Success, connected |
| `--danger` | Failed, errors, reconnecting, diff deletions |
| `--rollback` | Rolled back |
| `--skip` | DEBUG log level (aliases the muted text tier) |
| `--queued` | Queued/deferred deploy, pending count, autosync paused, and `blocked` (dependency failed) — all pending states (shares its colour with `--hunk`, distinct semantic) |
| `--diff-add` | Diff additions |
| `--hunk` | Diff hunk headers, WARN log level |

Each theme maps these tokens to its own raw colours (`--raw-accent`, `--raw-success`, …) under `:root[data-theme="<name>"]` / `:root[data-theme="<name>"].light`; adding a theme is a self-contained CSS block, nothing else in the page references a theme name. Background depth: `crust` (sunken — log pane, diff/files panels) → `mantle` (page) → `base` (header glass, cards) → `surface0` (raised — tags, toggle tracks). Text: `text` / `subtext0` / `overlay1` (primary / secondary / muted). Accent, success, danger and rollback *as text* use their own `--accent-text` / `--success-text` / `--diff-add-text` / `--danger-text` / `--rollback-text` tokens: identical to the raw tone in dark themes, darkened (about `#b4460a` orange, `#2c7a1f` green on Latte) in the light variants, where the light tones stay surfaces only. The e2e suite runs axe `color-contrast` once per theme (Maske BI). `app-contrast.test.js` (`make ui-unit`) additionally parses every theme block of `app.css` and checks the contrast floor per theme and variant, including pairs axe never sees; failures that predate it are pinned in its `KNOWN_GAPS` list, which may only shrink.

Fonts: **DM Sans** (everything a person reads as a label — stack names, times, column headers, status and health words, panel headings) + **JetBrains Mono** (machine output only — image versions, commit SHAs, diffs, log lines, paths). The split is the type hierarchy: see the [design concept](../../docs/dev/ui-design-concept.md#type-roles). Both are **self-hosted and embedded** (latin subset, weights 400/500/600): the `woff2` files live in `static/fonts/` and are served same-origin from the embedded FS under `/fonts/` (scoped `FontsHandler`, immutable cache), referenced by `@font-face … url(/fonts/…)`, `<link rel="preload">`ed in the head, and cached in the service-worker app shell. There is no external Google Fonts request, so the page stays fully self-contained, works offline, and renders deterministically for visual snapshots (ADR-0035; see [`docs/dev/e2e-tests.md`](../../docs/dev/e2e-tests.md) §5). While the webfonts load (`font-display: swap`), metric-compatible local fallback faces stand in: `app.css` declares one `@font-face` per common local candidate (Ubuntu/DejaVu/Liberation families, the Liberation faces doubling for their metric clones Arial and Courier New) with `size-adjust` + `ascent/descent-override` values computed from the real font metrics, so pre-swap text occupies exactly the space of the loaded face and the swap shifts no layout (Maske AN). Background: mantle under one quiet vertical wash toward `--bg-sunken`. The tables are the figure and sit on their own bordered sheet, so the page ground carries nothing else — the earlier 48 px grid showed through every transparent row and read as cell borders the layout never had.

---

## Layout

Sticky frosted-glass header (56 px) + centred main (max 1040 px). The header is **one row that never scrolls sideways** — it is how every other surface is reached, so it stays a single glanceable strip and gives up read-outs instead of width (see [Responsive](#responsive--700-px) for what goes ≤ 700 px). With every control present it fits from a 320 px viewport up, by the steps under [Responsive](#responsive--700-px).

**Header — left:** skipper-cd container-ship logo (inline SVG, 32 px — a hull with wave carrying three container boxes: one in `--accent`, one in `--success`, one outlined; hull, outline and wave follow `--text-primary` via `currentColor`, so the logo tracks the theme toggle) and, stacked beside it, a text column: the `skipper-cd` wordmark (accent `-cd`) over a small muted **version label** showing the deployed build identity (`v<semver> · <commit>`, or the branch name for feature builds; local builds without ldflags show `dev`). The label is fetched once on load from `GET /api/version`, left empty until it resolves, and carries a `title` tooltip with the full string. It is a shrinkable flex item (`min-width: 0`) that shows in full whenever the header has room and only clips with an ellipsis when space genuinely runs out — no fixed character cap. **Below 1000 px the whole brand text (wordmark + version) is hidden** and the ship carries the brand alone: the control cluster wants that width, and what is left squeezes both lines down to a character and an ellipsis, which reads as breakage rather than identity. The full `v<semver> · <commit>` string moves onto the logo's own `title`, so a hover or a [tap-tip](#layout) reaches it at every width. The favicon is a **small-size variant** of the ship as an SVG data URI — no wave, a thicker hull and bigger boxes pushed outward, box edges on whole pixels, so it still reads at 16 px where the header mark blurs — its colours drawn from the configured theme, with a `prefers-color-scheme` media query switching between its light and dark variant (favicons cannot follow the in-page toggle).

**Tabs.** The five views ([ADR-0082](../../docs/dev/adr/0082-ui-answers-by-state-and-by-push.md)) are named tabs, **Now · Stacks · Activity · Updates · Log** in this order, each an icon and a visible word at every width: a `<nav aria-label="Views">` (`view-toggle`) whose active button carries `aria-current="page"` and a top bar. The glyphs are a target, layers, rows/table, an arrow up in a circle and a pulse/waveform (a live tail, not a generic terminal). The view ids are `now`, `stacks`, `deploys` (Activity), `updates` and `logs` (Log), so the `activeView` value in `localStorage`, the [deep links](#cross-view-stack-jump) and `data-view` keep those names, as does this spec's "Deploys view" and "Logs view"; a stored value that is no view id counts as none, the default is `now`, and a stack deep link opens Stacks over either. From 1000 px the tabs sit in the header after the brand as plain text tabs, with no segmented box around them; from 1000 to 1199 px their side padding and the control gap are one step tighter. Below 1000 px they are a **bar fixed to the bottom edge**: five equal items, icon above word, each 60 px high (`--tabbar-h`) and tappable over its whole area, on the header's frosted ground with a top border and the `--safe-bottom` inset below the items; below 360 px the word steps down one type token. It is one node that `app-chrome.js` moves on load and whenever `(min-width: 1000px)` changes (into `#tab-slot`, or to the end of `<body>`), so focus and listeners survive the move; until it has run, tabs still in the header below 1000 px take no room there, so a resize never widens the page. The page's bottom padding and the [toast](#toast) grow by `--tabbar-h` (0 from 1000 px); the bar (`--z-pop`) lies under drawers, sheets, the toast and the full-screen log. The tabs are pure navigation (clicking the active one does nothing), in tab order as buttons without arrow-key roving. Each view has a visually hidden `<h1 data-testid="view-title">` (Now/Stacks/Activity/Updates/Log).

While [Now](#now-view) has stacks that need the reader, its tab shows their number in a small `--danger` pill (`tab-need`) on the icon's upper right corner, placed absolutely so neither the word nor another tab moves when it appears or grows (`99+` from 100); the button is then named `Now, <n> need you`. With none the pill is absent. It follows live updates on every view; loading and a lost connection leave the tabs alone, and offline the pill keeps the last known number.

The **Updates** tab carries the number of entries under `Small updates` and `Major: read first` in the same place and way (`tab-updates`, `99+` from 100), in queued amber; the button is then named `Updates, <n> available`, without a count `Updates`. It follows every snapshot on every view and is not narrowed by the [Hosts filter](#multi-host-federated-ui).

**Header — right.** Three named controls, each an icon and a word from 701 px and the icon alone below, `aria-label` equal to the word, in this order: **Hosts** (`hosts-btn`, only with a configured peer; opens the [host drawer](#multi-host-federated-ui), keeps the unreachable-peer dot and, from 701 px, the selected/total count and chevron), [**Find**](#find) and [**More**](#more). They are ghost [buttons](#buttons) and nothing else is on this side. Connection and deploy are not in the header: they speak through the [status lines](#status-lines). Every setting of this browser or instance is behind More. The [tabs](#layout), the only navigation, are not among them. Since touch never shows `title` tooltips, any control marked `data-taptip` (the [load-bearing](#tooltips) titles) (or nested under one — the whole header opts in as a group) flashes its label in a small **tap-reveal bubble** on tap (the control's action still fires). It is a deliberate opt-in, not every titled element — see [`docs/dev/ui-design-concept.md`](../../docs/dev/ui-design-concept.md).

### Status lines

A line over the bottom edge of the page says something exactly when there is something to say. Both lines are [notices](#notices) in one container (`data-testid="status-lines"`) on every view, `position: fixed` and as wide as the page content, so a line that appears, changes or goes moves nothing. Below 1000 px it sits directly above the [bottom bar](#layout), offset by the bar height and the `--safe-bottom` inset; from 1000 px at the bottom edge of the window. Top to bottom: the [toast](#toast), the offline line, the deploy line. `main` keeps a constant bottom padding for two lines, with or without one, so the end of every page scrolls clear. The container takes no pointer events of its own. It lies on `--z-notice`; drawers and More (`--z-drawer`, the same value, later in the document), the phone detail sheet, a fullscreen log panel and the dialogs lie above it. While a [toast](#toast) shows, the container rises to `--z-toast`, over drawers, More, the sheet and a fullscreen log panel; with one of those open the two lines are made invisible for that time, so they stay underneath. A line wraps on a phone and never widens the page.

- **Offline** (`offline-banner`, danger, `role="status"`) — shown while the stream is `reconnecting` and the page already has data: `No connection to skipper. You see the state of <HH:MM>. Trying again every few seconds; actions are off until then.` `<HH:MM>` is when the last stream message arrived. The text is written a task after the line appears, so the live region announces it, and does not change while the line is up; it goes when the stream is open again. `connecting` on the first load shows none.
- **Deploy running** (`deploy-indicator`, info) — `data-state="deploying"` while a stack of this host deploys or the [`upcoming`](#event-lifecycle-sse) list is not empty, so it stays up without a gap through a run; otherwise `data-state="idle"` and hidden. A peer's deploy shows none. The text: `skipper is deploying <stack>.` (two stacks: `<a> and <b>`; more are joined with commas before the `and`), then, with stacks still to come, ` Next: <a>, <b>, <c>` (` and <n> more` past three) and a full stop. Between two stacks of a run, with only the upcoming list left, it reads `skipper is deploying. Next: <a>.` The line has one fixed height: one line of text from 701 px, two below; what does not fit ends in `…`. **See the run** (`run-open`, `aria-expanded`) toggles the [Run panel](#run-panel).

**Actions while offline.** Retry once, every autosync switch and Resume ask `App.chrome.requireOnline()` first, and again when a confirm dialog is confirmed; without an open stream they do nothing but show the toast `No connection to skipper. Try again when it is back.`

**Connection state.** `conn-indicator` is a screen-reader-only element with `data-state` `connecting`/`connected`/`reconnecting`, bound to `/api/events`; it is no live region, the offline line announces a loss. `reconnecting` recovers on its own from *both* a transient drop (the browser's built-in retry) and a fatal stream error — a non-2xx response or bad content-type, which closes `EventSource` for good — via a capped-backoff retry the page runs itself. That retry cannot be the only way back: an OS that freezes a backgrounded tab (an installed PWA, a locked phone) tears the stream down and drops or throttles the pending timer with it, so the page would return to the foreground stuck on `reconnecting` forever. A page becoming visible again — and a `window` `online` event, for when the network rather than the tab was away — therefore reconnects immediately, cancelling any armed retry and resetting the backoff. A stream that survived the suspension (still `OPEN`) is left alone, since reopening it would drop events for nothing. The page remembers the newest deploy-event id it received and opens a stream it reopens itself as `/api/events?lastEventId=<id>`, which the server treats like the `Last-Event-ID` header (a browser-opened reconnect after a proxy `502` sends no header and would otherwise replay the whole history); the Deploys view also ignores a deploy event whose id it already ingested, so a full replay never repeats a row.

### Find

One control, **Find** (`stack-search-btn`), is in the header on every view and at every width: magnifier and the word `Find` from 701 px, the magnifier alone below (`aria-label="Find"`, `aria-haspopup="dialog"`). It opens a modal `<dialog>` (`find-dialog`) titled **Find a stack or a commit**, with a focused field (`find-input`, placeholder `Stack name or commit id`), a result area and a close button. Above 700 px it is centred near the top, at most 560 px wide; at 700 px and below it fills the screen with the field at the top. Its height is fixed and the result area scrolls, so typing never resizes or moves it. **×**, `Esc` and a click on the backdrop close it and return focus to Find.

Results follow the typed text at once, from what the browser already holds; nothing is requested until the reader [asks about a commit](#find-ask-about-a-commit).

- **Stacks** — every stack of every host that the [Stacks search](#stacks-view) matches. With several hosts the text also matches the host name, and each result names its host; a lone host is named nowhere, so it is not searched. At most 8, ordered by state, then name, then this host before the others. A result carries icon, name, host and state word. With more matches a last button **All <n> matches in Stacks** follows.
- **Deploys** — for 4 to 64 hex digits, the loaded deploys (this host and peers) whose commit id starts with them: stack, status, time and 7-character commit, newest first, at most 8.
- A section without results is left out. An empty field shows `Type a stack name or at least 4 characters of a commit id.`, no result `Nothing found for “<text>”. Type a stack name or at least 4 characters of a commit id.`, and before the first snapshot the hint reads `Loading the state of your stacks…`.

A tap closes the dialog and leads there: a stack opens in the Stacks view with its detail; **All <n> matches in Stacks** shows that view with the text in its search field, chip `All`, lifting a [host filter](#multi-host-federated-ui) that hides a match; a deploy shows Activity in [`Single deploys`](#deploy-table) with the 7-character commit in its [filter](#deploys-filter), with the answer chip back on `All` and a host filter that would hide the row lifted.

Arrow down and up move focus through the results (down from the field to the first, up from the first back to the field, no wrap at the end); `Enter` opens the focused result, or from the field the first one. Keys typed in the dialog do not reach the view behind it.

#### Find: ask about a commit

**Offer.** When the typed text, trimmed and lower-cased, is 7 to 64 hex digits, the result area ends with the button **Ask skipper about commit <first 7>** (`find-ask`). While no loaded deploy matches, it carries the note `Not among the recent pushes` and replaces the `Nothing found` hint; below a loaded deploy it has no note. Before the first snapshot the loading hint stands above it, without the note. Without a connection the line `No connection to skipper.` takes the button's place. It is a result like the others for the arrow keys and `Enter`.

**Request.** A tap sends `GET /api/v1/commits/<text>` to this host only, and the area reads `Asking skipper…`, with focus on the area. Typing and closing the dialog abort it, so at most one is running and a dropped one shows nothing.

**Answer** (`commit-answer`), in the form of a [push page](#push-page): **Back to results** (the list again, the text kept, focus in the field), the eyebrow `Is it live?`, the sentence (`commit-sentence`, `data-tone`; [sentences](../../docs/dev/ui-design-concept.md#pushes-and-answers)), the line `Answer of <host> about commit <first 7>, as of the synced commit <first 7>.` (`<host>` is this instance's name, `this host` without peers; with several hosts followed by `Other hosts are not asked from here; open their skipper.`), then why and what to do, where the sentence has them. One block per stack (`commit-item`, `data-stack`): the name, a button that closes the dialog and opens the stack in the [Stacks view](#stacks-view) (a run phase such as `_nixos` has no stack and is plain text), and a badge `live` (applied), `not live` (failed) or `waiting` (queued, blocked, pending, deploying). A failed stack shows its error whole, a waiting one its reason; the scopes `stack` and `global` of a paused stack read `autosync paused for this stack` and `autosync paused for every stack`. The sentence of the answer, or the error's text, is announced by a live region inside the dialog (`find-announce`), since the page's own is inert while the dialog is modal. Arrow down and up reach the answer's buttons as they reach results; `Enter` in the field does nothing while an answer or an error shows.

**Errors** (`commit-error`, a warn notice, below **Back to results**):

| Status | Text | Try again |
|---|---|---|
| 400 | `“<text>” is not one commit: it is no commit id or more than one commit starts with it. Type more characters.` | no |
| 429 | `Too many questions at once. Try again in a moment.` | yes |
| 503, any other, network error | `skipper did not answer. Try again.` | yes |

The dialog keeps its size in every one of these states; the result area scrolls.

### Header pop-outs

Four surfaces pop out of the header: the **Autosync**, **Hosts** and **run** drawers and [**More**](#more). They share one anchor — under the header, right-aligned; More is a bottom sheet up to 700 px — so **only one is open at a time**, and each one dismisses on `Esc` and on a click outside it. (The row-level affordances — the app-link popover, a row's detail panels — are anchored to their row, not the header, and follow their own rule: [one open detail per view](#expandable-panels).)

Each surface registers with the chrome (`registerSurface`), handing over the element it shows and hides plus the pair that reads and dismisses it; the chrome keeps the registrations in one registry (`makeSurfaceRegistry`, unit-tested with the other pure helpers) and a surface opening closes every other open one through `closeOtherSurfaces`.

### Confirm dialog

An action that changes something asks first: the [Retry once](#stack-detail-panel) of a held change, [Pause all and Resume all](#pause-all-and-resume-all), and [resuming one stack](#pause-and-resume-one-stack) whose change is waiting. One native `<dialog>` (`data-testid="confirm-dialog"`, opened with `showModal()`) carries a title, a lead sentence, a list of points (with the [release-notes lines](#what-an-update-needs) of a moved tag) and two [buttons](#buttons): **Cancel** (`confirm-cancel`, secondary), then the confirm button (`confirm-ok`, primary). `App.chrome.confirm({title, lead, points, okLabel}, onOk)` fills it with plain text and calls `onOk` once, after the dialog closed, only when the confirm button was used. Focus starts on Cancel. Cancel, `Esc` and a tap on the backdrop confirm nothing and return focus to the opening button (its successor with the same test id and stack when a snapshot replaced it). Keys typed while it is open stay in the dialog, so `Esc` leaves the detail open and type-to-search does not react. Opening it closes every open [pop-out](#header-pop-outs). Centred and at most 480 px wide; up to 700 px a sheet at the bottom edge over the full width, with the buttons side by side and at least 44 px high. Long names wrap.

### Toast

One floating answer to the reader's own action (`data-testid="toast"`, a `role="status"` region of its own; it is not also sent to the announcer): a text (`toast-text`), optionally one action button (`toast-action`, `data-size="sm"`) and always a [Dismiss](#buttons) **×**. `App.chrome.toast(text, {actionLabel, onAction})` fills it with plain text. It is the first child of the [status lines](#status-lines) container, so it stands above the lines and never over them: centred, at most 480 px wide (on a phone the full width less the page inset). It lies above an open drawer, More, the phone detail sheet and a fullscreen log panel, since it answers a tap made inside them; only the [confirm dialog](#confirm-dialog) and [Find](#find) cover it. It moves nothing. There is one at a time: a new one replaces the old one. It goes on **×**, on its action, when replaced, or after 8 seconds. A click on it is not a click outside an open [pop-out surface](#header-pop-outs), so the drawer stays open. It takes no focus; if it closes while focus is inside it, focus returns to where it was before. The drawer's focus trap does not include it: the switch that was used keeps focus and resumes the stack too, [asking first](#pause-and-resume-one-stack) when a change waits.

### More

**More** (`more-btn`, sliders glyph, `aria-haspopup="dialog"`, `aria-expanded` following the panel) holds everything that is a setting of this browser or instance. It opens a panel (`view-options`, `role="dialog"`, named More) that is the same on every view: fixed under the header at the right edge, 320 px wide, scrolling inside when the window is too low; up to 700 px a sheet from the bottom edge over the full width. It joins the [shared surface exclusivity](#header-pop-outs): opening it closes the other pop-outs and the reverse, and `Esc` or a click outside closes it.

Each entry is a full-width row at least 44 px high, with icon, name and, on the right, its state. No state change resizes or moves the panel. Top to bottom:

- **Autosync** (`autosync-btn`) — state `On` or `Paused` (the global switch), followed by ` · <n> waiting` while changes are queued; empty before the first `autosync` snapshot. Amber while anything is paused. It closes More and opens the [Autosync drawer](#autosync); when the drawer closes, focus returns to More.
- **Light appearance** / **Dark appearance** (`theme-toggle`) — names the scheme a tap switches to, with `Now: dark` / `Now: light` on the right and a moon or sun glyph for the one in use. It switches between the configured theme's dark and light variant. Until the browser saves a choice it follows the OS preference (dark when the OS states none), including a change while the page is open; a tap saves `localStorage` key `colorScheme` (`dark` / `light`), which then wins over the OS.
- **Palette** — six radio buttons (`theme-option-<id>`, group `theme-menu`), a dot marking the active one. Present only with `ui_theme_switcher: true` (see [Theme override](#theme-override)).
- **Exact times** (`time-mode`, `role="switch"`) — one switch for every view: times read as `toLocaleString()` instead of relative (`Xs ago`). On the right an example, `On: <time>` or `Off: <time>`, the newest deploy of this host in the form the lists use, taken when More opens or the switch flips; without a deploy just `On` or `Off`. `localStorage` key `timeMode`, default off.
- **What's new** (`whatsnew-btn`) — on the right the build's version label, as the brand shows it. It closes More and opens the [full list](#whats-new).
- **Manual** (`manual-link`) — opens the [published manual](https://polandy.github.io/skipper-cd/) in a new tab (`rel="noopener"`).

While deploys are queued, More carries the amber **pending count** pill (`pending-pill`) over its upper right corner, placed absolutely so the header does not move when it appears; its `title` then reads `<n> stacks queued — autosync paused`. With autosync paused globally the [pause banner](#pause-all-and-resume-all) says so too.

### Theme override

The theme picker is **opt-in**: it renders only when `ui_theme_switcher: true`. By default the flag is off — the picker is absent, the pre-paint script ignores any saved `themeOverride`, and the deployed `ui_theme` is fixed and cannot be switched from the browser. The switcher exists mainly to try palettes out. When enabled, it lets a **browser** show a different palette than the one `ui_theme` configures for the environment, without touching the deployment. This is purely a local, client-side preference:

- **Gating** — the flag is baked into `<html data-theme-switcher="on|off">` at serve time (`ui.IndexHandler`). The pre-paint script and the picker JS both read it: with the switcher off the palette group is hidden (CSS) and no override or mismatch notice is applied, so a `themeOverride` left in `localStorage` from a time the flag was on lies dormant until it is re-enabled.

- **Applying** — selecting a theme sets `document.documentElement`'s `data-theme` attribute immediately (every theme's CSS is always present in the stylesheet, so there is no reload and no flash). `<html>` carries a second, immutable attribute, `data-server-theme`, holding the value the environment is actually configured with — set once at serve time by `ui.IndexHandler` and never touched by JS. It is the reference the mismatch notice compares against.
- **Persisting** — a non-default choice is saved to `localStorage` key `themeOverride`. Picking the theme that matches `data-server-theme` again removes the override, so the page goes back to following whatever the environment is configured for (including across a `ui_theme` change on a later deploy). The pre-paint script in `<head>` re-applies a saved override before first render, the same no-flash approach the colour-scheme toggle uses.
- **Mismatch notice** — whenever `themeOverride` is set and differs from `data-server-theme` (which, by the rule above, is whenever an override exists at all), a dismissible info [notice](#notices) (`data-testid="theme-notice"`) shows in the notice bar under the header: *"Showing `<override theme>` in this browser — this environment is configured for `<server theme>`."* It auto-hides 6 seconds after it shows (the timer starts only once it is the bar's notice, and stops while a due update notice outranks it), or immediately on clicking its close button; the check re-runs (and the notice reappears if still applicable) on every page load and every theme-picker change, but never nags mid-session beyond that.
- **Scope** — the override never reaches the server: there is no endpoint to change `ui_theme` from the UI. It only ever affects the browser that set it.

---

## Deploy table

The Activity view shows the same deploys two ways, chosen with the **Show** select
(`activity-mode`) above the list: [`Pushes`](#activity-pushes), the default, and
`Single deploys`, one row per stack and deploy, which the rest of this section
describes. The choice is stored in the browser (`activityMode`; any other value
counts as `pushes`). The select shows on every Activity state, the skeleton and the
empty placeholder included. Every switch is stored, also the three the app makes
itself: a [jump from Now](#cross-view-stack-jump) and a deploy result of
[Find](#find) switch to `Single deploys`, a [push page](#push-page) opened from
Now or by its link to `Pushes`.

4-column grid (`minmax(0,1.25fr) 120px minmax(0,1fr) minmax(0,0.9fr)`): **Stack · Result · Change · When** — the Stacks table ([Stacks view](#stacks-view)) shares its row frame, so the two views read as one look. The columns live in the `--row-cols` variable on `#deploy-table` (the roster sets its own on `#stacks-view`) so the header and the rows stay in lockstep; the [tablet layout](#responsive--tablet--1000-px) narrows the tracks (When drops its duration). Like a roster row, a deploy row carries **no controls**: a click anywhere on it opens its [detail panel](#expandable-panels), where the actions (Logs, Show in Stacks) live.

- **Stack** — host chip, icon and name, plus a one-line **cause** (`data-testid="cause-line"`, full text on its `title`) under the name for the rows a reader has to act on: `failed`, `rolled_back*` (the failed phase and its cause, as the detail verdict phrases it), `blocked` (`blocked by <dep>`) and `queued` (`autosync paused for this stack` / `for every stack`). It is coloured by outcome and ellipsises inside its own line, so the name always stays whole (`deployRowCause`).
- **Result** — the status badge, plus `↻ ×N` on a [repeated failure](#repeated-outcomes). A success that retries a rollback names it in the detail verdict, not on the row ([rollback linkage](#rollback-linkage)). No health pill: health is a current value and a deploy row is history; it lives on the Stacks row. The one exception is the badge of an unhealthy stack's newest success, [deployed, not healthy](#status-badges).
- **Change** — one chip plus a muted `+N` (`data-testid="change-more"`) — see [image delta](#image-delta).
- **When** — the relative (or absolute) time, the duration muted, and the short commit SHA (`data-testid="row-sha"`, a forge link when the repo has a browse URL) once known.

Rows are prepended (newest first) with a slide-in animation, played **once**: the row drops its `new-row` class when the entrance ends or is cancelled, so showing the Deploys view again (a view switch, a filter un-hiding the row) never replays it, and a settling `deploying` row keeps its entrance spent. Every cell is one line, so rows are **centred** (`align-items: center`) — a cause line under the name centres the rest against both lines — with a hairline separator between them. Rows sit flush on the [sheet](../../docs/dev/ui-design-concept.md#rows) with no gap, so the hairline is what says where one row ends — present whatever the Change column is doing, and drawn on every child of the list, so an expanded panel is separated from the next row the same way. Time cells show relative or absolute time depending on the Exact times switch in [More](#more). Relative times refresh every 30 s; tooltip always shows the other format. A row that changed one or more service images names them in its **Change** column — the [image delta](#image-delta) — and a row whose change carried no new image names the services it reached there too ([change attribution](#change-attribution)).

### Push page

A tap on a [push entry](#activity-pushes) that is a push or changed nothing opens
its page. It is [placed](#detail-placement) as a detail is, in the Deploys side
column: below 1200 px a page with **Back**, from 1200 px beside the push list
with **Close**; Escape closes it (with the focus on the page, on the push list or
on nothing), and so does a second tap on its entry. The open entry carries
`aria-current`, and takes the focus back when the page closes; when the search or
chip hides it, the chosen answer chip does. The
page looks the push up on every host, whatever the [Hosts
selection](#multi-host-federated-ui) shows.

**Content**, top to bottom (`data-testid="push-page"`):

- The eyebrow `Is it live?` and the answer
  ([sentences](../../docs/dev/ui-design-concept.md#pushes-and-answers)).
- One line of facts: the 7 character head (a forge link when the repo address is
  known; left out when unknown), the host tag with several hosts, the time.
- One block per stack (`push-item`, `data-stack`): the name (a button that opens
  the stack in the [Stacks view](#stacks-view); a system phase such as `_nixos`
  has no stack and is plain text) and a badge with the stack's own word, `live`,
  `not live` (failed, rolled back), `waiting` (queued, blocked, deploying) or
  `nothing to deploy` (skipped). A waiting stack shows the reason of its queue
  item, when there is one; a peer's queue is not known. A failure shows its
  output as the deploy detail's Output tab does, clamped with `Show all <n>
  lines`.
- Under a stack with an outcome and recorded files, the line `What changed · <n>
  files` opens and closes its diff (`push-diff`, `data-state`). The diff is
  fetched when the block is first opened, with the states of a
  [History](#deploy-history) entry: loading, the diff, no longer kept, and
  `Could not load what changed.` with **Try again** (a peer's goes through the
  [peer proxy](#multi-host-federated-ui)). The first failed stack is open from
  the start, the others are closed; until one is opened the page requests
  nothing.
- `Commits in this push <n>`: the commits of the loaded diffs, each once, newest
  first. Left out while there is none.

**Deep link.** `#activity/push/<id>`, the id of the entry passed whole through
`encodeURIComponent` (`pushDeepLink`, `parsePushDeepLink`; see [Deep
link](#stack-detail-panel)). Opening it shows Activity in the `Pushes` mode with
the page open. An id that is not among the loaded pushes reads `This push is no
longer in the list. Older outcomes are in each stack’s History.`, once the replay
of the stream has ended; an id that names a host (it does not start with `:`)
also waits for the first `peers` snapshot. Until then the page reads `Loading
this push…`.

**Updates.** The page is redrawn with the push list, block by block: an unchanged
block is left in place, so an opened diff and the focus stay, and a running push
reads its new sentence without a tap. A lost connection keeps the page.

### Day separators and folding

The deploy list is flat and stays flat: no grouping by run or push. Two thin interstitial rows keep a long list scannable, both computed on every render and never stored.

- **Day separators** (`data-testid="deploy-day"`) — a small-caps line before the first visible row of each local calendar day: `Today`, `Yesterday`, then `17 Nov` (plus the year when it is not the current one). Local time, so they change at the viewer's midnight (`deployDayLabel`, clock injected).
- **Fold line** (`data-testid="deploy-fold"`, a button with `aria-expanded`) — three or more consecutive `success`/`healed` rows of the same stack, host, status and change kind (image / files / none) show the newest row plus one line, `↻ N more successful deploys of <stack> · <span>`; a click opens the older rows and the line stays to fold them again. Failures, rollbacks, `blocked`, `queued` and `deploying` rows never fold and break a run. The rule and wording are shared with the [deploy history](#deploy-history) fold (`AUDIT_FOLD_MIN`, `AUDIT_FOLD_NOUN`); `foldDeployRows` is the pure function.
- The answer chip and the name query act **before** the fold, so a run is judged over the visible rows only. A run holding the row with an open detail stays unfolded, and a fresh live row can break a fold (the older rows then stand as they were). A fold the user opened is remembered by its oldest row.

### Stack icons

A stack the `stacks` snapshot flags `no_icon` (a cached icon-set miss, no repo icon) gets the monogram straight away, with no request; chips built before the first `stacks` snapshot (the history replays first) show the monogram and request their icon only once it arrives.

The Stack cell carries a small icon chip (18 px, fixed box, `object-fit: contain`) left of the name for recognition. The image is served same-origin from `GET /api/icons/<stack>` (no CSP concern); on any load error the chip swaps to a **monogram** — the stack's first letter on an accent-tinted chip — via the `<img>` `error` handler, so a broken image never shows. Icons are resolved server-side (repo `icon.svg`/`icon.png` override → configured `icon:` slug → auto-match on the stack name → 404 → monogram) and cached on the host; see the README "Service Icons" section.

The reserved pseudo-stacks resolve to fixed slugs instead of the monogram: `_nixos` (the NixOS rebuild) auto-matches the `nixos` icon, and both `_config` (file-level stack-config failures in stack-discovery mode, ADR-0034/ADR-0043) and `_project_dir` (the project_directory fast-forward, ADR-0060) the `git` icon.

**Refreshing icons.** The server-side icon cache is cleared by `POST /api/icons/refresh` (e.g. `curl -X POST …/api/icons/refresh`); the next load of each icon then picks up renamed stacks and newly published icons. Like `POST /api/autosync` it is same-origin-only — a browser on another site gets `403` — which leaves the `curl` call unaffected (see [`docs/dev/http-api-spec.md`](../../docs/dev/http-api-spec.md)). It is an **ops endpoint** — there is deliberately no header control and no keyboard trigger (the single-key `i` hotkey was removed so type-to-search in the deploys view can own printable keys — see [Deploys filter](#deploys-filter)).

### Image delta

A deploy row surfaces **which service(s) it updated, and to what**, without opening the diff. When the event carries `image_changes`, the row's **Change column** (`.col-version`) holds the **first** changed service's chip (`.tag-delta`, wrapped in `data-testid="svc-delta"`) plus a muted `+N` (`data-testid="change-more"`, its `title` saying how many more) for the rest — a column, rather than a note beside the stack name, so the versions line up down the table and can be scanned vertically, and one line, so every row keeps the same height. An image bump leads over a [change attribution](#change-attribution) chip. The [deploy detail](#expandable-panels)'s **Change** fact lists every chip. Each chip shows the **service name** (always — it names which service moved, so a `caddy` service in a `web` stack, or several services, each stays identifiable), then the change. The change reduces the image reference to the shortest tokens that actually differ:

- a **tag bump** shows the tags (`ghcr.io/acme/api:1.5.0` → `ghcr.io/acme/api:1.6.0` renders `1.5.0 → 1.6.0`);
- a **same-tag rebuild** (only the pinned digest moved) shows the shared tag plus a `↻` **rebuilt** marker (`nginx:1.25@sha256:aa…` → `…bb…` renders `1.25 ↻`), not two unreadable hex digests — the full digests are on the chip's tooltip/label.

The registry and repository are dropped from the visible chip — the service name already identifies the image. In a row the chip stays on one line: a service label too wide for the column ellipsises, the change never does (the tokens ride in one nowrap `.td-val` group). In the detail's Change fact a chip too wide **wraps after the service label and never inside the change**: half a version on each line reads as two versions. Each chip carries `role="img"` + an `aria-label` announcing the change as one phrase (`web updated from 1.25 to 1.26`) and a `title` with the **full** `old → new` reference (registry + repo + digest — progressive disclosure). The chip itself is low-chroma (a neutral fill, only the new tag in the diff-add accent) so it does not compete with the status colour, the log's primary scan signal. An empty `old` reads as the service's first image (no left side); an empty `new` reads as **removed**. Only services whose image reference actually changed are listed, so a config-only deploy shows no delta.

**What the two sides are.** From a stack's second deploy on, the compared versions are the images the containers *actually ran*, as `<repo>:<tag>@<short image id>` — so a stack on a floating tag renders the **same-tag rebuild** form (`latest ↻`) whenever the image behind the tag moved, which is the everyday case rather than an exotic one. Before that baseline exists the event still carries the compose file's references, which is why a tag bump reads as one (see [ADR-0053](https://github.com/polandy/skipper-cd/blob/main/docs/dev/adr/0053-deploy-reports-running-image-versions.md)). Both forms are the same `old → new` pair to the renderer — no view-side branching on where they came from.

The event also carries `health_gated` (the deploy ran under an effective `deploy_health_check`). It is deliberately **not rendered**: the Stacks row's [health count](#stack-health) already answers "is this stack healthy" with live state, and a historical health mark in the log would compete with it. The field exists for the notification message, which has no pill.

The data rides the `image_changes` field on the event's SSE payload (small, like `heal_drift`) — no extra fetch, so the column fills the moment the row renders, and also when a live `deploying` row settles (its `deploying` event carries no `image_changes`). A **healed** row leaves the cell empty (self-heal re-applies the same version), as does a **peer row** (the fan-in's audit records carry no image changes) — both still emit the cell so the grid stays aligned.

The chip itself (`versionChipHTML`) is the UI's **one** version component: the same frame and colours render a deploy's change here, a stack's running version in the [Stacks view](#service-versions), and each line of the [containers panel](#stack-health). Only the tokens inside differ — old→new here, a single current token there.

**Width and responsive.** Stack keeps the larger share of the free width and the Change column the next; a row's chip never wraps, so a narrow column costs the service label's tail, never a row's height. Below **1000 px** When drops its duration (the SHA stays) and the tracks narrow — see [Responsive — tablet](#responsive--tablet--1000-px). On a **phone** the row is two lines — name and time on the first, change and status on the second — with no horizontal scroll (see [Responsive](#responsive--700-px)). The column is always shown.

### Change attribution

A deploy that carries **no new image** still redeployed the whole stack, and the row used to be able to say only `1 file`. When the event carries `file_changes`, the same Change column carries a **change chip per kind** (`.tag-delta` with a `.td-kind` lead token) naming the containers that change actually reached — `compose  mealie-restic` for a sidecar that gained two environment variables, the case this exists for.

- **One chip per kind, not per service** — `compose`, `build`, `env`, `vars`, `watch`, `config`, in that order. Like image chips, a row shows the first and counts the rest in its `+N`; the detail's Change fact lists them all. The chip prints at most **two** service names and counts the rest (`+3 more`): a file five sidecars read must cost a counter, not five lines of row height. The panel below still lists every one.
- **Stack-wide** (`.td-wide`) is the honest answer for an input compose applies to the whole project — a stack `env_files` entry, the global `vars_file`, a `watch_dirs` file, the stack's own config — so `vars stack-wide` answers "why did everything redeploy again" without naming a container it cannot name.
- **Two suppressions**, both because the chip would repeat what the row already says: a service already named by an [image chip](#image-delta) is dropped from the `compose` kind (on a bump row that chip *is* that service's compose change), and a **stack-wide `compose`** entry renders nothing at all (that the stack's own definition changed is what the file count says; only the attribution is new). A `compose` edit that touched no service definition — a comment, a reordering — likewise renders nothing: no container is blamed for it.
- **In the panels** — each file line of the [files list and the diff panel](#expandable-panels) carries the same attribution as a quiet trailing note (`data-testid="file-services"`): the service names, `stack-wide`, or `no service changed`. It is passed down on the panel `meta`, from the row's own stash — no extra fetch.

The data rides `file_changes` on the event's SSE payload like `image_changes`, and is **display only**: never a hashed input, a pull input or a deploy trigger. A **peer row** and an event from an older version carry none, and simply show no change chips. How the backend resolves it — service block by service block against the previously deployed revision, never by mapping diff hunk lines — is [ADR-0059](https://github.com/polandy/skipper-cd/blob/main/docs/dev/adr/0059-per-service-change-attribution.md).

### Stack health

The [Stacks view](#stacks-view) row carries a **health count** (`data-testid="health-pill"`, `data-health`) next to its state word: `<healthy> of <all>` of the stack's services, a stopped on-demand one counting as healthy, in muted text; its tooltip lists `<service>: <state>` one per line, the state being the health status, or the container state without one. Without listed services it shows nothing. It reflects the live [`health`](#event-lifecycle-sse) SSE snapshot, not the deploy outcome, and is a distinct axis from the [Status badge](#status-badges): a `success` deploy can still be `unhealthy` now (a container crash-looped afterwards), and a `deploying` stack can be `starting`. This is skipper-cd's own-stack health only (see [ADR-0027](../../docs/dev/adr/0027-live-stack-health-in-ui.md)); it is read-only and never restarts or redeploys anything. The colours below apply where health is drawn as a dot or a pill (detail panel).

| Health | Colour | Meaning |
|---|---|---|
| `healthy` | `--h-healthy` (green) | Every service running; every service with a healthcheck healthy |
| `unhealthy` | `--h-unhealthy` (red) | Any service `unhealthy`, `restarting`, or unexpectedly `exited`; dot pulses |
| `starting` | `--h-starting` (amber) | Any service still `starting` and none unhealthy; dot pulses |
| `stopped` | `--h-stopped` (grey) | No running containers for the project. Also the per-service status of an exited `on_demand_containers` container, whatever its exit code — skipper stops those on purpose after the deploy (ADR-0027) |
| `unknown` | `--h-unknown` (grey, dashed border) | Health could not be read (`ps` failed) — never a false `unhealthy` |

The health colours are their own semantic tier (`--h-*`), kept a distinct hue from `--accent` and the teal `--success` so health never reads as a deploy status.

**Placement — the Stacks row, not the log.** The deploy table is an event log (many rows per stack over time) while health is a single current per-stack value, so deploy rows carry **no** pill: on a log row it implied it belonged to a past deploy. The one exception to "history only" is the newest `success` of an unhealthy stack, whose badge reads [deployed, not healthy](#status-badges). The count lives on the stack's one roster row; what is unhealthy now is on the [Now view](#now-view).

**Surfacing unhealthy stacks.** The deploy log carries no health beyond the [deployed, not healthy](#status-badges) badge, and a stack that last deployed long ago sits far down it or has aged out of the bounded event list entirely. A currently-**unhealthy** stack is announced on the [Now view](#now-view) and its tab count.

- **Stacks view:** the [roster](#stacks-view) carries a per-row state word, the stacks that need attention **sort to the top** there ([Trouble first](#stacks-view)), and an unhealthy row wears a full-height `--danger` **severity bar** in the same left gutter a `failed`/`rolled_back` deploy row uses, so the row reads as bad at a glance, not just via its state word (a `stopped` stack gets the same gutter in the quieter stopped grey). Reordering is legitimate in an inventory (unlike the deploy log), so the Stacks view floats the signal in place rather than lifting a copy out.

A [cross-view jump](#cross-view-stack-jump) (`jumpToStack(…)`) lands on the row of its own host and lifts a host filter only when that hides the row; it degrades to a plain view switch when the stack has no row. The Deploys log is deliberately **not** re-sorted to float unhealthy rows up: that would break the event log's chronological reading.

**Per-service breakdown.** The [stack detail panel](#stack-detail-panel)'s **Containers** tab holds the health panel (`data-testid="health-panel"`), listing each service (`data-testid="health-service"`) with its running [version](#service-versions) (`data-testid="health-version"`, when the snapshot carries images), its raw container state (`running`/`exited`/…) and its **classified status** as the coloured element. The raw compose `health:` value is deliberately not spelled out — with a healthcheck it always equals the classified status, so showing both would say `healthy` twice on every line. A service from the stack's `on_demand_containers` carries an `· on-demand` label in its state cell (plus an explanatory `title`), so its `exited · stopped` reads as the scheduler-managed idle it is — the backend also classifies it that way (`stopped`, never `unhealthy`, whatever the exit code). The pill itself is a plain label, not a control: the whole roster row opens the detail.

**Status history (health watch).** When the [health watch](../../docs/user/configuration.md#health-watch) is configured (ADR-0031), the panel additionally shows *how long* each status has held and *what came before*: the service line gains the current phase's age (`unhealthy · for 6h12m`), and — once a service has **more than one** accepted phase (a lone baseline would only repeat the inline age) — a compact timeline (`data-testid="health-history"`) below it, holding the service's last accepted phases (≤ 10, newest first). Only debounce-accepted phases feed it, so the timeline shows real transitions, not probe blips. The data comes from the `healthwatch` SSE snapshot; the panel renders whatever snapshot is current at open time (like the service list itself). **Graceful degradation:** with the watchdog off there is no `healthwatch` snapshot and the panel renders exactly as before — no age, no timeline.

The timeline **folds routine churn so an incident stands alone**: every deploy or restart records a `starting → healthy` pair per service, so rendered verbatim an uneventful history is that pair repeated ×5 services — noise that buries the one phase that matters (and duplicates the deploy record the [deploy-history panel](#deploy-history) in the same card already carries). The fold rules live in the pure `foldPhases` (app-helpers.js; rendering in `healthHistoryHTML`):

- **A phase line** (`data-testid="health-phase"`) keeps the shape it always had: status-coloured dot, status, when it began (local time), how long it held, and — when the phase began within the attribution window after a deploy — the deploy's short commit as a chip (`data-testid="health-phase-commit"`, a [commit link](#commit-links)).
- **The current phase is always a line.** A routine start it rose from (a `starting` at most 5 min long that settled healthy) is absorbed into it as `· up in 58s` instead of being its own line.
- **Consecutive routine cycles collapse into one summary line** (`data-testid="health-fold"`): `↻ N more starts since <when> · up in ≤1m`, with the deploys that landed inside the run as commit chips (`data-testid="health-fold-commit"`, capped at 3 plus a `+N` rest). For an `on_demand_containers` service the same fold covers its scheduler-driven idle cycles (`⏾ N idle cycles …`, counting settled stops) — for it, `stopped` is the intended settled state, exactly as its state cell already explains.
- **Never folded:** anything involving `unhealthy`, a stop on a non-on-demand service, a start over the threshold (a service that needs 20 minutes to come up is information) or a start that never settled — those stay line-by-line. The settled phase directly below an incident line also stays expanded ("was healthy 2d19h · up in 22s"): how long the service was good before it broke is the incident's context.
- **The raw list stays reachable:** whenever folding collapsed anything, a small toggle (`data-testid="health-fold-toggle"`, `all N phases` ⇄ `fold routine cycles`) swaps the folded view for the verbatim newest-first phase list (`.hp-raw`, no per-row testids — testid counts must not see a phase twice) and back; its `aria-controls` names that list, which carries a document-unique id (the same service can hold an open panel on two surfaces at once, so the id is a counter, not the service name). The toggle is per service and non-persistent — the panel rebuilds folded on the next open/snapshot.

Above the lines, a **health strip** (`data-testid="health-strip"`) summarizes the same phases as a segmented bar — **oldest → newest, left → right, the [outcome strip](#stacks-view)'s reading direction** — one status-coloured segment per phase, width proportional to duration (a routine start stays visible as a thin sliver: the sliver *is* the deploy; red area *is* downtime), each segment's `title` carrying the full phase line. Like the outcome strip it is decoration over the textual timeline below, so it is `aria-hidden`. Budget: the summary line *replaces* up to 9 phase lines per service and the strip rides inside the timeline that already existed — net, the panel got smaller.

**Panel colour.** The panel leads with a **header echoing the stack name + status pill** and carries `data-health` — the stack's rolled-up status, the worst (least-healthy) service, the same colour as the pill: `unhealthy` (red) dominates, else `starting` (amber), else `healthy` (green), else `stopped` (grey) — for its tint (ADR-0027, variant A).

### Self-heal

Where the [Stack health](#stack-health) pill only *reports* a degraded stack, **self-heal** (opt-in, per stack) automatically restores it with a corrective `docker compose up -d` — the runtime-drift counterpart to the [periodic reconcile](../../docs/user/configuration.md#periodic-reconcile) loop's git-drift correction. It surfaces in the deploy log as two statuses (see [Status badges](#status-badges)): a `healed` row once a stack self-heal redeployed has stayed healthy for `self_heal_min_unhealthy_polls` polls (one per outage; its duration is the time to recovery — a redeploy that leaves the stack degraded draws no row, [ADR-0029](../../docs/dev/adr/0029-runtime-drift-self-heal.md)), and a single `heal_exhausted` row when skipper gives up after repeated redeploys fail to restore the stack (also the default `heal_exhausted` notification). The action is backend-only — there is no UI control to trigger or configure it; it is driven entirely by `self_heal` config. See [ADR-0029](../../docs/dev/adr/0029-runtime-drift-self-heal.md).

**Self-heal detail.** A heal is not a git deploy — nothing changed, so there is no diff and the healed row's Change cell stays empty. Clicking the row opens its [deploy detail](#expandable-panels) on the **Drift** tab: the verdict explains the corrective redeploy and the tab lists the **services that had drifted** when the heal ran (each service name + its degraded `unhealthy`/`stopped` status), so the row answers "why did this heal" rather than being a dead end. The drift rides the `healed` event on the SSE payload (it is small, unlike diffs), so no extra fetch is needed; older healed events without recorded drift show the explanation alone.

### Deploy history

The [stack detail panel](#stack-detail-panel)'s **History** tab holds a per-stack **deploy-history panel** (`data-testid="audit-panel"`), listing that stack's *durable* record of past **terminal deploy outcomes** (skipper-cd [ADR-0033](../../docs/dev/adr/0033-durable-per-stack-deploy-audit-log.md)). Unlike the live deploy table — a bounded, global, cross-stack event log — this is the answer to "what is the full deploy history of *this* stack", kept per stack and surviving both ring eviction and restarts.

- **Source.** Fetched on open from [`GET /api/audit?stack=<name>`](#audit-api) (not from the SSE feed), one request, no paging. A peer's stack uses the records of its host's `peers` snapshot.
- **Entry line** (`data-testid="history-entry"`, a button with `aria-expanded`, at least 44 px high, newest first) — status [badge](#status-badges) · `tried N×` (`data-testid="repeat-note"`, only for a record with `repeat_count` of 2 or more) · time (relative or absolute, per the time mode) · 7-character commit as text · duration · `1 file` / `N files`. A part the record does not have is left out. The line wraps rather than clip. Above the list one hint: `Tap a deploy for its output and what changed.` Only terminal outcomes appear — `success`, `failed`, `rolled_back`, `rolled_back_unhealthy`, `healed`, `heal_exhausted`, `removed`; in-progress (`deploying`), no-op (`skipped`) and deferral (`queued`, `blocked`) statuses are never recorded.
- **Opened entry** (`data-testid="history-detail"`, one at a time in the tab; a second tap closes it). Each part only when it has content, in this order:
    - `Why skipper stepped in` — a `healed` / `heal_exhausted` record's drifted services and their state, as the deploy detail's Drift tab lists them. The audit record carries no drift, so it is read from the deploy event with the same id; once that event has left the event log, and for a peer's record, the part is absent.
    - `Output` — the record's error: the condensed cause (when it differs from the text), then the whole text in a wrapping, scrolling block (`data-testid="history-output"`, focusable).
    - `What changed · 1 file` / `What changed · N files` — only for a record with an event id and changed files. The diff is fetched when the entry opens, from `/api/events/{id}/diffs` or the [peer proxy](#multi-host-federated-ui), and kept while the stack's detail stays open. States (`data-testid="history-diff"`, `data-state`), each at least three lines high: `Loading what changed…`; `The diff of this deploy is no longer kept. The commit is on the forge.` (404); `Could not load what changed.` with **Try again** ([load error](#failed-detail-fetches)); the [diff panel](#expandable-panels), where a tap on a file's header opens or closes its lines (a lone file starts open, and the choice is kept while the stack's detail stays open); `No diff recorded.` when the event is kept without one.
    - The commits of that response (id, subject, author, date), else the record's 7-character commit.
    - `Commit on the forge` (new tab) when the repo address is known.
- **Routine outcomes fold** (pure `foldAuditRecords`, app-helpers.js; rendering in `auditRowsHTML`). A long-lived stack converges the same way for weeks and the log retains 200 records per stack, so rendered verbatim its history is one line repeated — noise that buries the deploy that went wrong. The rules mirror the [health timeline](#stack-health)'s:
    - **The newest record always keeps its own line** — the panel's first line is a real deploy, never a summary.
    - **A run of `AUDIT_FOLD_MIN` (3) or more consecutive identical routine outcomes collapses into one summary line** (`data-testid="audit-fold"`, `data-status` = the folded status): `↻ N more successful deploys, folded because nothing went wrong`; a run of another outcome keeps its noun, start time and changed-file total (`↻ N more self-heals since <when> · M files`, the total left out when zero). The line is one button and carries no commit links. Below three, nothing folds. Runs never span statuses: `success` and `healed` fold separately.
    - **An incident is never folded away.** `failed`, `rolled_back`, `rolled_back_unhealthy`, `heal_exhausted` (`AUDIT_BAD_STATUSES`) always keep their own entry, and the record directly below one stays listed too: what ran last before the failure is its context. What *does* fold is a **retry storm below it**: consecutive repeats with the **same status and the same error text** collapse into one line under the failure (`↻ 8 more identical rollbacks since <when>`, in the failure's own status colour). The threshold here is `AUDIT_FOLD_INCIDENT_MIN` (2). Records that arrive already counted ([ADR-0056](../../docs/dev/adr/0056-repeated-outcomes-collapse-in-the-history.md)) are one entry and never re-folded.
    - **The fold line unfolds on a tap**, showing the verbatim newest-first list (`.ap-raw`, whose entries carry **no** testid) with the focus on the newest entry of that run. A toggle (`data-testid="audit-fold-toggle"`, `all N deploys` ⇄ `fold routine outcomes`, `aria-controls` = the list's unique id) swaps both ways.
- **Refresh.** A changed `stacks` snapshot re-opens the detail, fetching the records again; the opened entry stays open, found again by the record's event id, and closes when that id is gone (a repeat replaces the record). The diff is not fetched again.

### Cross-view stack jump

A deploy's [detail](#expandable-panels) carries **Show in Stacks** (`data-testid="jump-btn"`) in its head: it switches to the [Stacks view](#stacks-view) and lands on that same stack there. The Stacks detail has no jump the other way; its [History](#deploy-history) tab holds each deploy's output and diff. The rows themselves carry no controls. The reserved pseudo-stacks (`_nixos`, `_config`, `_project_dir` — `isPseudoStack`) have **no** jump (they are not in the Stacks roster, so there is nowhere to land) and **no** [container logs](#container-logs) (they are not compose projects).

Landing behaviour is direction-dependent: a jump to **Stacks** lands on *the* roster row (inventory, one row per stack); a jump to **Activity** (from a [Now](#now-view) entry) switches to `Single deploys` and lands on the stack's *newest* row, since the deploy table is a log. A jump lands on the row of the same host as where it started, never on a same-named stack of another host, and it lifts a [host filter](#multi-host-federated-ui) only when that hides the landing row. The landing row scrolls into view (`scrollIntoView({block:'center'})`) and flashes an accent tint + left bar for ~1.8s (`.jump-target`, `@media (prefers-reduced-motion: reduce)` skips the animation but keeps the tint) — a temporary highlight, not a persisted state like `health-open`/`audit-open`. A peers refresh that rebuilds the peer rows keeps a running flash on the new row. The button always renders; when the target view has no row for that stack (e.g. jumping to a stack that has never deployed), the jump degrades to a plain view switch with nothing to land on.

The jump also **clears the target view's own [search filter](#deploys-filter)** before landing: a leftover query from before the jump could otherwise leave the landing row `.filtered-out` (hidden), switched to but invisible with no indication why.

### Config failures

A file-level config failure in discovery mode (an unreadable stacks base dir, or a leftover in-repo `skipper.yaml` that ADR-0043 no longer reads) emits an ordinary `failed` event under the reserved `_config` pseudo-stack, so it renders as a regular failed row — no dedicated surface; its deploy detail shows the message, and its [icon](#stack-icons) is the git logo.

A run whose [`project_directory` fast-forward](../../docs/user/configuration.md#keeping-the-project-directory-current) was refused — a dirty tree, a diverged branch, an unreachable remote — emits the same shape of `failed` row under the reserved `_project_dir` pseudo-stack (ADR-0060). The stacks still deployed; the row says their bind mounts may be serving older content. A fast-forward that worked emits nothing.

A config failure — `_config`, `_project_dir` or the per-stack kind (an override with no stack directory, a compose file that does not parse) — is reported **once**, and again only when its message changes (ADR-0055). Every reconcile re-reads it, but nothing new happened, so no new row appears. The row therefore keeps the timestamp of when the error *arose* while the stack stays excluded, which is what it means: it is the last thing that happened to that stack. The stack's own row and its [roster](#stacks-view) entry keep showing that failed outcome until it deploys again.

### Orphans

Compose projects running on the host that the discovered stack set no longer accounts for (ADR-0036) are the **last group of the [Stacks view](#stacks-view) list, in every [grouping](#grouping) mode** (`data-testid="orphans"`), below the empty state when the roster has no stack. Its heading is a group heading (`data-testid="orphans-head"`, `data-group="orphans"`) reading `Running, but not in Git`, the count (`orphans-count`) and the note `skipper does not touch them`. The group is shown only with at least one such project and with this host selected in the [Hosts drawer](#multi-host-federated-ui); peers' orphans are not shown. A state [chip](#stacks-view) other than `All` hides it.

**Folding.** The group is unfolded by default and folds like the others, stored under one id (`all:orphans`) for every grouping mode. A project that turns `orphaned` after the page first received the list unfolds it once, without storing that; the first detected list after a load counts as already seen. Before the first detection `orphans` is `null`, not `[]`, and counts as no list. The count takes the `removed` colour while an `orphaned` project is present. The matching [`removed`](#status-badges) row in the deploy table says when a stack left.

Each entry carries a class tag — `orphaned` (a removed stack, or the project a moved stack left behind) or dashed-muted `unmanaged` (never deployed by skipper) — the project name, its path — relative to the repo clone when it lies under it (`repo_path`), else the absolute `working_dir` — and the container count (`orphanMeta`) or `state only` for a stale `state.yaml` entry with nothing running. In the two-line (narrow) list the path takes a line of its own and wraps.

Every entry is an **expandable button** (`aria-expanded`, a leading caret). Opened, it shows the `config` compose file and the `volumes` compose created (tagged `never removed`), then the explanation (`orphanExplanation`):

- `orphaned`: `skipper never removes a project by itself, because data hangs on it. To remove it, run this on <host>. Volumes stay.` followed by the command `docker compose -p <project> down` as plain, selectable text (`data-testid="orphan-remove"`, no button, no request). `<host>` is this host's name from the peers snapshot, `the host` without one. Without a command (no container, or a name that is not compose's own form or is shared — the snapshot's `name_shared`) only the first sentence shows, ending in `because data hangs on it.`
- `unmanaged`: `Shown so you know it runs. skipper did not start it and does not touch it.`

Last come the containers, one line each: a state dot (`orphanStateClass`), name, image, published ports and status text (e.g. `Up 5 days`). Driven by the [`orphans`](#event-lifecycle-sse) SSE snapshot on the health-poll cadence.

The [stack search](#stacks-view) also scans orphans (`orphanMatchesQuery`: project name, working_dir, config file, volumes, container fields). A matching entry is **auto-expanded** and the group unfolded; on a container match the other containers are hidden. Entries that do not match are hidden, the count shows the matching ones, and a group without a match is hidden.

### Status badges

A status is a **word with an icon**, not a box. Every badge leads with an icon in a shared fixed slot (`svg.badge-ico`, 24×24 stroke geometry matching the header icons; `currentColor`, so it inherits the badge's text colour) so the glyphs read at one optical size regardless of label width (T3.14). `deploying` keeps its animated spinner in that slot; unknown/label-only statuses render text alone. The icon markup comes from the pure `statusIcon` helper (`app-helpers.js`), so `badgeHTML` stays a string builder. Status names are never bare strings in the app files: they come from the frozen `STATUS` object in `app-helpers.js` (mirroring `events.Status`, checked by a unit test), and an ESLint rule rejects a status literal in a comparison or `case`. A status outside the set skipper emits — a [peer](#multi-host-federated-ui)'s records are relayed verbatim — renders as escaped text on the neutral `data-status="unknown"` badge, never as markup. The badge carries its status only as `data-status` (no `badge-<status>` class; an ESLint rule rejects one in a template): `app.css` has **one status colour map** (`--st`, `--st-text`, `--st-dim`) over `.event-row`, `.audit-row`, `.outcome-dot` and `.badge`, which the badge and the deploy row's cause line read, and **one health colour map** (`--hc`) as a single grouped rule over the health elements that carry `[data-health]` (pill, health panel and its status/phase/strip parts; the [marked success badge](#status-badges) carries the attribute too but takes the danger tokens). A colour change is one edit in the map.

**Only what needs attention takes a surface.** A settled outcome (`success`, `healed`, `removed`, `deploying`, `queued`, `blocked`) is its icon plus the word, with no fill and no border — a page of successes reads as quiet text, and the eye finds the exception instead of parsing every chip. `failed` and `rolled_back` wear a **tinted pill** in their own colour, the only fill in the column. The two worst terminal states — `rolled_back_unhealthy` and `heal_exhausted` — keep the **solid alert chip** (opaque `--danger` fill, `--crust` text + warning icon, a soft danger glow), the loudest chip in the status column (T3.14). Labels stay lowercase, speaking with the [health pill](#stack-health) directly under them; the row's own [status gutter](../../docs/dev/ui-design-concept.md#rows) carries the colour a full-row tint used to — for the **exceptions** only. A `success` row leaves the gutter empty at rest and fills it on hover: it is the overwhelming majority of rows, and drawing it made the gutter one continuous green line rather than a place to look. The outcome is still stated in full by the badge beside it. `healed` keeps its bar, so a drawn green gutter means self-heal acted.

| Status | Icon | Colour | Notes |
|---|---|---|---|
| `deploying` | spinner | `--accent` (peach) | Animated spinner dot |
| `success` | check | `--success` (teal) | |
| `failed` | cross | `--danger` (red) | Deploy detail's verdict + Output tab show the error |
| `rolled_back` | revert arrow | `--rollback` (maroon) | Deploy failed but old containers restored and verified healthy; the deploy detail shows details |
| `rolled_back_unhealthy` | warning | `--danger` (red, **solid**) | Rollback ran but the restored version also failed the health gate — a solid danger chip with a warning icon; the label still stacks "rolled back" / "unhealthy" on two lines (one line would overflow the status column); the deploy detail shows details |
| `queued` | clock | `--queued` (yellow) | Deploy deferred — autosync paused, change waiting; an amber left gutter and a cause line under the name (`autosync paused for this stack` / `… for every stack`). See [Autosync](#autosync). |
| `blocked` | no-entry | `--queued` (yellow) | Deploy held back — a `depends_on` dependency failed this run; shares the amber pending treatment of `queued` (amber left gutter) with a `blocked by <dep>` cause line under the name. Like `queued` it is a pending row keyed by stack, not a notification. See [Deploy ordering](../../docs/user/configuration.md#deploy-ordering). |
| `healed` | heal cross | `--success` (teal) | Self-heal restored a degraded stack with a corrective redeploy, confirmed by a later healthy poll (not a git deploy — no diffs); teal left gutter. Its Change cell is empty; the row opens its [deploy detail](#expandable-panels) on the Drift tab (what drifted). See [Self-heal](#self-heal). |
| `removed` | minus circle | `--rollback` (maroon) | The stack left the deploy set — its directory is gone from the repo (or its entry from the host config). Nothing was torn down: the row records *when* it stopped being managed, against the commit that removed it, while its containers surface in [Orphans](#orphans). Quiet maroon left gutter; it shares the orphan tag's colour so the two read as one fact. Notified only to a target that lists `removed`. |
| `heal_exhausted` | warning | `--danger` (red, **solid**) | Self-heal gave up after repeated redeploys did not restore the stack — a solid danger chip with a warning icon; the label stacks "self-heal" / "failed" on two lines (like `rolled_back_unhealthy`); red left gutter; the deploy detail shows details. See [Self-heal](#self-heal). |

**Deployed, not healthy.** A green `success` on a stack that is broken now would report the worst case as done, so the two are shown together. The newest terminal deploy of a stack on its host, when it is a `success` and the stack's [health](#stack-health) is `unhealthy` at this moment, reads **deployed, not healthy** (the badge's visible text and, through `role="img"` with `aria-label`, its accessible name). It keeps `data-status="success"`, so the answer filter and its counts do not change, gains `data-health="unhealthy"`, keeps the check icon (the deploy did run) and wears a tinted `--danger` pill with the two-line `.badge-lbl` label. Its layout box is as wide as the plain `success` badge's (no padding; the pill's edge is an `outline`, a negative block margin absorbs most of the second line), so neither the status column nor anything beside the badge moves when the health changes. The rules are the pure `deployBadgeHealth` / `newestTerminalDeploys` / `liveStackHealthStatus` helpers (`app-helpers.js`):

- **Deploys view** — only the newest row per stack and host. `deploying`, `queued`, `blocked`, `held` and `skipped` rows above it are no outcome and are passed over; filtered rows count like others. When the newest terminal row is not a `success` (for example `healed`), nothing is marked, and a newer deploy returns the older row to its plain badge.
- **Stacks view** — the last-deploy badge of an unhealthy stack's row.
- **Unmarked** — health `unknown`, `starting` or `stopped`, no health poll, and the rows of a peer that is unreachable or stale. A peer's rows use that peer's health.

The marking follows each `health` and `peers` snapshot without a reload; the detail panel's badge and the History tab keep the recorded outcome.

### Rollback linkage

A rollback's trace must survive the successful retry that usually follows it: on 2026-08-05 a rollback was recorded correctly — event ring, audit log, notification — and was still untraceable in the UI five minutes later, because the retry's `success` had become every surface's newest word on the stack. When a `success` deploys a stack whose **previous terminal outcome was `rolled_back` / `rolled_back_unhealthy`** — the retry of a change that was rolled back — the event carries `follows_rollback: true` (plus `rollback_event_id` when the rollback event is still in the bounded history), determined server-side from the audit log at emission and riding the SSE payload like `image_changes` (small, no fetch). The success's [detail panel](#expandable-panels) then opens with a `--rollback`-toned verdict line (`data-kind="after_rollback"`, **Retry after a rollback.**) carrying an **Open rollback** action (`data-testid="rollback-link"`, `data-rollback-id` when the rollback event is still in the history): it flashes the rollback's own row (`.jump-target`) when it is still rendered, else opens the stack's History tab in the Stacks view, where the record lives durably. The row itself stays calm — the badge alone. The pairing reads in both directions — the rollback row keeps its badge, and the success that superseded it names it instead of papering over it.

### Repeated outcomes

A stack that keeps failing the same way produces the same terminal outcome on every reconcile tick. Left alone that is not just noise: on 2026-08-18 one stale override produced **199 identical failures in 16½ hours**, which filled that stack's entire 200-record audit window (one real deploy survived) and took **91 of the 100 slots** in the global event ring, leaving every other stack's fourteen hours of deploys as nine rows. Folding at render time (below) cannot recover what eviction already dropped, so the collapse happens where the records are stored (skipper-cd [ADR-0056](../../docs/dev/adr/0056-repeated-outcomes-collapse-in-the-history.md)): a repeat — same stack, same failure status, same error, nothing else for that stack in between — is folded into the record it repeats, which then carries `repeat_count` and `first_seen` (`timestamp` stays the newest occurrence).

The Deploys table marks such a record with a **repeat note** (`data-testid="repeat-note"`): `↻ ×N`, muted, `font-variant-numeric: tabular-nums`, its `title` naming the run in words and time (`199 identical failures, <first> → <last>`). It borrows the [fold line](#deploy-history)'s ↻ glyph deliberately — both mean "this line stands for more than one occurrence" — and is a qualifier on the outcome, not a second outcome, which is why it stays in the muted tier while the badge beside it keeps the status colour.

- In the **Deploys** view it sits beside the status badge.
- In the **[deploy-history panel](#deploy-history)** the entry line says `tried N×` instead, after the badge.
- On a **[peer row](#multi-host-federated-ui)** it sits in the same place as on a local row: the fan-in carries the peer's `repeat_count` through unchanged, and without the count one row would read as a one-off incident. A peer running an older build simply sends no count and gets no marker.

Live, a collapsed repeat arrives as an event carrying `supersedes_id` — the id of the event it absorbed. The client **removes that row before inserting the new one** (an open deploy detail moves to the new row), so the count moves in place instead of the list growing. An event whose superseded row is not on screen (a reconnect replay, a row already evicted) simply inserts.

Only failure statuses collapse; `success` and `healed` never do, so the display-time fold below keeps its job.

### Commit links

Every commit SHA the UI prints — the roster's [Last deploy](#stacks-view) cell and the [detail panel](#stack-detail-panel)'s Last deploy fact, an opened [deploy-history](#deploy-history) entry, the [deploy detail](#expandable-panels)'s Commit fact and Commits tab, the [health timeline](#stack-health)'s phase chip, the [change-detection](#change-detection) lead's `Unchanged since <sha>` — is an `<a class="sha-link">` to that commit on the forge, `<repo_web_url>/commit/<sha>` (the path shape Gitea and GitHub share). The href always carries the **full** SHA even where the cell prints the 7-char short form. It opens in a new tab (`target="_blank" rel="noopener noreferrer"`): the UI is a live SSE stream, so navigating away from it would cost the session. A click on the link is swallowed by the row handlers, so following a commit never also toggles that row's panel.

In the two-line list the roster row drops its SHA (see [Stacks view](#stacks-view)), so there the linked SHA is the one in the [detail panel](#stack-detail-panel), the [deploy history](#deploy-history), the [deploy detail](#expandable-panels) or the [health timeline](#stack-health) — those keep theirs at every width.

The base comes from the `stacks` state (`repo_web_url`), set explicitly via the `repo_web_url` config key or derived server-side from `repo_url` with any credentials stripped. A **peer's** SHAs link through that peer's own `repo_web_url` — each host tracks its own deploy repo — and a peer that reports none leaves them plain.

**Graceful degradation:** with no forge URL (a clone from a local path, or a peer running an older skipper) each SHA renders as the plain `<span>` it was before links existed — same class, same colour, no dead link. The link styling is affordance-only (`color: inherit`, no underline at rest; accent + underline on hover/focus), so a linked SHA does not shout over the status badges in the same dense row.

### Expandable panels

- **Detail selection** (`App.detail`, `static/app-detail.js`) — each table view (Deploys, Stacks) keeps **one** open detail: a row plus the pane it shows (deploy, health, history, hooks, overview). Opening a pane on any row of the view closes whatever that view had open, on the same row or another; activating the open pane's own trigger closes it. The detail tracks its row and the pane's elements by reference, so a panel wedged between them (the [container-logs panel](#container-logs)) never strands it, and a late diff fetch for a pane that has since closed is dropped. A view that rebuilds its rows re-opens the selection on the row with the same host, stack and deploy event; a row that left the view takes its detail with it.
- **Live refresh** — an open local detail re-renders in place, on the same tab, when a `health`, `stacks`, `hookrun`, `deploy`, `autosync` or `queue` event changes what it shows: the Stacks detail's verdict, facts, head and tab (a Containers tab follows the health poll), the deploy detail's head (Logs appears once the stack reports containers) and verdict. An update that changes nothing leaves the panel alone; one that does keeps the focus on the panel itself, on the same tab or action or on the same control of an open container log, also when an `app_links` change redraws only the head. An open container log inside the panel moves under the re-rendered logs button, stream untouched (as on a [row rebuild](#container-logs)); the late diff answer of a deploy detail moves it the same way. The History tab keeps its fetched records until the next changed `stacks` snapshot re-opens the detail; its [opened entry](#deploy-history) stays open and no diff is refetched. A peer's detail follows its host's `peers` snapshot instead.
- **Deploy detail** — a deploy row opens exactly **one** panel, the [stack detail panel](#stack-detail-panel)'s anatomy and CSS applied to one deploy event (`data-testid="detail-panel"`, `data-kind="deploy"`, `data-stack`, `data-host`, `data-status`, `data-tab` = the open tab). A click anywhere on the row opens it, on **Drift** for a [healed](#self-heal) row; activating the open row again closes it. The open row gets `audit-open` — the neutral accent bar the roster and history panels use, not a status colour (the verdict carries the status). Observe-only apart from the one **Retry once…** a held change offers in its verdict (below): no redeploy or trigger.
  - **Head** (`.dp-head`) — icon, stack name (and host chip on a multi-host feed), the status badge, then `X ago · duration`; actions in this order: **Logs** (`clog-btn`, only when the stack runs containers) · **Show in Stacks** (`jump-btn`, the [cross-view jump](#cross-view-stack-jump) landing on the stack's detail; absent for a pseudo-stack) · **Close** (`detail-close`, from 1200 px; below that **Back**, `detail-back`, leads the head). Every action is an icon and its word. On a phone `X ago · duration` takes its own line.
  - **Verdict** (`data-testid="detail-verdict"`, `.dp-v` lines) — from the pure `deployVerdict` helper, **before any diff**: what failed and at which stage (`Failed at docker compose up`), what a rollback restored (`Rolled back to app 1.25`), whether the change is held and what releases it, why a self-heal ran or gave up, why a queued row waits, a [repeat](#repeated-outcomes) count. A failure with no deploy stage (config, project dir) claims no hold. A plain success has no verdict.
  - **Facts** (`data-testid="detail-facts"`) — **Commit** (the newest commit's linked short SHA + subject, `data-testid="commit-sha"`; lazily from `GET /api/events/{id}/diffs`, `—` until it lands; a peer record's own SHA meanwhile) · **Change** (the first [image delta](#image-delta) or change chip, `+N` for the rest) · **Duration** · **Files** (`N files`). Four columns on a desktop, two on a phone, where the Change chip wraps between its old and new tag rather than overflow its cell.
  - **Tabs** (`.dp-tabs`, each `data-testid="detail-tab"`) — **Changes** (counts the files; the syntax-coloured diff panel `data-testid="diff-panel"`, or the plain file list `files-panel` when no diff was recorded) · **Drift** (replaces Changes on a `healed`/`heal_exhausted` row: the drifted services `data-testid="heal-drift"`, each name + degraded status, carried on the event — no fetch) · **Output** (red `!`; the deploy's error in monospace, `data-testid="deploy-output"`, clamped at 6 lines behind **Show all N lines** — a button carrying `aria-expanded` and `aria-controls` on the output, which keeps the focus across the toggle) · **Commits** (only for a push of more than one commit; the per-commit list `data-testid="diff-commit-list"`). The panel opens on the first offered tab.
  - **Diff** — each file is a collapsible section (a single-file diff opens expanded) with its `+N −M` stat; additions green, deletions red, hunk headers yellow; the per-file git header is not shown. Diffs and commits are fetched once per open.
  - **Peers** — a [peer row](#multi-host-federated-ui) opens the same panel from its audit record: the diff comes through the primary's proxy (`GET /api/peers/{name}/events/{id}/diffs`), a 404 (the peer evicted the event) shows no diff rather than an error, and the peer's containers live in its Stacks detail — **Show in Stacks** lands there.
  - **Load error** — a failed diff fetch shows the [load-error line](#failed-detail-fetches) with Retry inside the Changes tab; the head, verdict and facts stay.
  - **Survives a repeat** — when a live event with `supersedes_id` replaces the open row, the panel moves to the new row.
- **Other panes** — the Stacks detail's [health](#stack-health), [history](#deploy-history), [hooks](#deploy-hooks) and [rollout](#zero-downtime-rollout) panes keep their own shape and join the one-open-detail rule.
- **Log-line diff** — a diff opened from a [log line](#log-view)'s diff pill is unbound (no row): the diff panel with its commit header (newest commit's subject, `author · time · short SHA`, or `oldest → newest` with an `N commits` pill toggling `diff-commit-list`).

### Detail placement

Where an open detail sits depends on the viewport width (ADR-0073); what it shows does not. There are two places, for the Stacks detail, the Deploys detail and the [push page](#push-page) alike.

- **≥ 1200 px — beside the list.** Each view's list shares a grid with its side column (`.detail-side`, `data-testid="detail-side"`, `data-detail-view` = `deploys`/`stacks`). While a detail is open, the list narrows to 470 px and the panel fills the rest, sticky under the header and scrolling on its own. The narrowed list keeps each row's identity and status: Deploys show Stack and Result, and Stacks show Stack, Health and the last deploy's badge. Change, When, Version and the time and commit come back when the detail closes, and the open panel carries all of them meanwhile. With nothing open the side column is not shown and the list keeps its full width. The detail closes by its **Close** button, by Escape, or by a tap on its row. Every action in the panel shows its word, except the Containers tab's per-service log button, which is a glyph.
- **< 1200 px — a page over the list.** The same side column turns into a fixed page that covers the list and the header, scrolled to its top when it opens; the panel head stays at its top while the page scrolls. Opening it moves the focus onto the panel (`tabindex=-1`), since the page covers the row that had it. The list underneath is locked, so **Back** (or Escape) returns to it at the scroll position it had and the focus to the row's toggle.
- **Modal page** — below 1200 px the page is a `role="dialog"` with `aria-modal`, and Tab stays in it; the column is neither.
- **Leaving by a jump** — **Show in Stacks** from a deploy page closes it and takes its history entry with it, then switches.
- **Browser Back** — a detail opened by a tap below 1200 px adds one history entry (`history.state.detail`); browser Back takes it and closes the page, and so do the head's Back and Escape. A detail opened by a [deep link](#stack-detail-panel) adds none: Back and Escape close it directly and clear the hash, and browser Back leaves the page as it would any link. A page that closes for another reason (its stack left, the window was widened and **Close** used) leaves its entry behind, so the next browser Back does nothing visible. An entry whose URL names a stack or a push (Forward, a hash edited by hand) is left to the deep link, which opens it.
- **Resize** — crossing 1200 px moves an open detail between column and page without closing it; its row stays `audit-open`.
- **Filters** — a filter or host toggle that hides the open row hides its column or page too, so the list never shows a detail whose row it does not show.
- **Order** — in the side column the panel follows the list in Tab order.

### Failed detail fetches

The lazy detail fetches — [deploy history](#deploy-history) (`/api/audit`), a row's or log line's [diff](#expandable-panels) (`/api/events/{id}/diffs`) and a [peer's diff](#multi-host-federated-ui) (`/api/peers/{name}/events/{id}/diffs`) — used to render their genuine-empty (or silent-fallback) result when the fetch itself failed, so a network drop looked identical to "nothing here" (T4.16). Instead a failed fetch (network error or any status but `404`) now shows a warn [notice](#notices) (`data-testid="load-error"`, voiced through the announcer): the warning glyph, a plain message (`Couldn't load deploy history.` / `Couldn't load the diff.` / `Couldn't reach <host> for the diff.` / `Could not load what changed.`), and a **Retry** (`data-testid="load-retry"`) that re-runs just that one fetch in place. `createLoadError` takes an optional `{sub, label}`: a second line and the button's own label, used by the [unreachable stream](#empty-and-loading-states). It is deliberately **amber, not the red** of a failed deploy's [verdict](#expandable-panels): the *deploy* is fine — only the panel fetch failed — so it reads as transient, not as a failed deployment. Only a genuine 404 (an evicted event / a peer that dropped the event) is **not** an error: it keeps its old behaviour (fall back to the file list, or show no peer diff). In the deploy detail it sits inside the Changes tab, so the verdict and facts stay readable.

### Blocked storage

Every persisted preference goes through the `store` helper (`app-helpers.js`: `get`/`set`/`remove`). When `localStorage` is blocked or throws (cookies off, private mode, quota) it keeps the value in memory for the session, so the page still renders and the choice holds until reload; `app-prepaint.js` guards its reads the same way.

### Deploys filter

A **type-to-search** filter over the deploy rows by stack name or commit id (placeholder `Search stack or commit id`, accessible name `Filter deploys by stack or commit id`), reusing the [Autosync drawer](#autosync)'s filter styling (magnifier + input + `×` clear). The field (`data-testid="deploy-filter"`) is always shown above the table. **Type-to-search**: any printable key while the Activity view is active (with at least one row rendered) focuses it and seeds the first character (this is why the old single-key `i` icon-refresh hotkey was removed — see [Stack icons](#stack-icons)). [Find](#find) fills it when a deploy result is opened.

- **Narrow screens** — up to 400 px the placeholder is set one size smaller and the empty field gives up the room reserved for the count and `×`, so the placeholder is not cut off. With an answer chip other than `All` chosen the count takes that room and the placeholder is not shown.
- **Pushes** — in [`Pushes`](#activity-pushes) the search matches the stack name of
  any item of an entry, or by the same commit rule its head or any item's commit;
  the count is `shown/total` entries.
- **Matching** — case-insensitive substring on the stack name, or, for a query of at least 4 characters that are all hex digits, a prefix of the row's commit id. A shorter or non-hex query matches names only. The commit is the newest one of the deploy's change, carried on the event (`commit`; a peer record's `commit_sha`), so no detail has to be opened; a row without one (a self-heal, or a deploy with no base commit to compare against, such as the first run) matches by name only. Below 700 px the rows do not print the commit id, but the search still matches it. Only the loaded rows are searched; the server is not asked. Non-matching rows are hidden (`filtered-out`), and a detail panel trailing a hidden row is hidden with it. A small `shown/total` count sits in the field; an all-hidden result shows the [filtered empty state](#empty-and-loading-states) (`data-testid="deploy-filter-empty"`): with `All` chosen it names the query and offers **Clear filters**, with another [answer chip](#answer-filter) it reads `Nothing in this filter` and offers **Show all**.
- **Live rows** — the filter re-applies as new deploy events arrive, so a freshly deploying stack obeys the active query.
- **Dismissing** — `Esc` clears a non-empty field and selects the `All` chip (first press), then leaves the field (second press); nothing is hidden. The query is purely client-side — no request, no persistence.

### Answer filter

The deploy table is an event log, so a bad outcome sinks below every later event. The [filter bar](#deploys-filter) therefore carries, under the input, the **answer chips** (`data-testid="answer-chips"`): `All` · `Problems` · `Waiting` · `Live` · `Self-heal` · `Removed` · `Nothing to deploy`, one choice, each with the count of rows under it (`answerChipsHTML`, the Stacks view's chip idiom: a radio group with one tab stop, arrow keys move the choice). In [`Pushes`](#activity-pushes) the chips count and
filter entries by their answer (`answerChips`); the counts cover the entries of the
selected hosts, whatever the query hides. Switching the [mode](#deploy-table) keeps
the chosen chip unless its count in the other mode is zero, then `All` is chosen.

In `Single deploys`, `statusChips(status)` maps a row's status to its chips:

| Chip | Row status |
|---|---|
| `Problems` | `failed`, `rolled_back`, `rolled_back_unhealthy`, `heal_exhausted` |
| `Waiting` | `queued`, `blocked`, `deploying` |
| `Live` | `success` |
| `Self-heal` | `healed`, `heal_exhausted` |
| `Removed` | `removed` |
| `Nothing to deploy` | `skipped` |

`All` counts every row, a status outside the table included. `skipped` and `held` are never rows, so `Nothing to deploy` is hidden there. A chip with count 0 is hidden unless it is `All` or the chosen one. A screen reader hears a chip as "`<label>`, `<n>` entries". The counts cover all rows, whatever the query or the host filter hides.

- **Combining** — chip and name query narrow independently; a row shows only when it passes both. The `shown/total` count covers the combined result.
- **Without match** — with a chip other than `All` and no row to show (also when its last row has left), the note reads `Nothing in this filter` and **Show all** selects `All` and clears the search.
- **Visibility & dismissal** — the chips are always shown with the field, and `Esc`'s first press selects `All` together with clearing the query. The choice is deliberately **not stored** — a sticky exclusion filter would silently hide rows across sessions, as the Logs view's persisted severity chips did (see [Quick filters](#quick-filters)).
- **Live rows** — the chip re-applies as events arrive: a `deploying` row that settles into an outcome outside the chosen chip leaves the view, and the counts follow. A focused chip keeps the focus when the counts are rewritten, without scrolling the page.
- **Below 1000 px** — the row shows `All`, `Problems` and `Waiting`; the other answers are in the [Filter sheet](#one-chip-row-and-the-filter-sheet).

---

## Stacks view

A third top-level view (`data-testid="stacks-view"`, [View toggle](#layout) `stacks`) that lists the **full set of stacks skipper owns** — the discovered set in [stack-discovery mode](../../docs/user/configuration.md#stack-discovery) (ADR-0034), the host `stacks:` list when discovery is off — each with its **last deploy outcome**. Where the [deploy table](#deploy-table) is an event log (only stacks with recent events, disabled stacks deliberately absent), this is **inventory**: every declared stack appears, including ones that have never deployed and ones parked with `disabled: true`. It is read-only; deploys are still git-driven. It reuses the deploy table's row/column/expand design wholesale ([`docs/dev/ui-design-concept.md`](../../docs/dev/ui-design-concept.md)); see also [`docs/dev/stack-roster-spec.md`](../../docs/dev/stack-roster-spec.md). Switching to it hides the deploy table and the log pane (and vice versa); the [orphans group](#orphans) closes its list.

- **Aligned table** — at 1000 px and wider, and with no detail beside the list, a column header (`.roster-list-header`, `Stack · Host · State · Health · Version · Update · Last deploy`) stands over the rows; header and rows share one grid (`--row-cols`, gap `--sp-4`). The **Host** column is absent with one host, with only one host selected in the [Hosts drawer](#multi-host-federated-ui), or with the rows [grouped](#grouping) by host. **No** count or mode line above it. The [empty state](#empty-and-loading-states) (`data-testid="roster-empty"`) shows the loading state before the first `stacks` snapshot and `The list is empty` when the set is empty.
- **Two-line list** — below 1000 px (`max-width: 999.98px`), and at 1200 px and wider while a detail stands beside the list, there is no header and a stack takes two lines: icon and name with the state word on the right; then host tag (when the Host column would show), health count, version and update, each but the last followed by a middot, so line two may wrap onto a further line and none starts with one, with the time of the last deploy on the right. The deploy badge and the commit are not shown here (they are in the detail). `app-roster.js` sets `.two-line` on the list.
- **Rows** (`data-testid="roster-row"`, one per stack, `data-stack` = name) — the deploy table's row frame, on the same [sheet](../../docs/dev/ui-design-concept.md#rows), **without** a deploy-status left bar (status is the badge; the gutter is reserved for health). Every row holds seven cells in this order: **Stack** (icon `/api/icons/<name>` and name) · **Host** (the full host name as a tag, not a button; filtering by host stays in the [Hosts drawer](#multi-host-federated-ui)) · **State** · **Health** · **[Version](#service-versions)** · **[Update](#update-markers)** · **Last deploy**. A healthy table row is one line, 40 px high; a cell without a value stays empty. Text that does not fit is ellipsised with the full text in its `title`, except **Last deploy**, which wraps and grows the row (an absolute time, a long badge, a running hook or rollout phase); the state word and the count never shrink. Their order is the [sort choice](#stacks-view) inside their [group](#grouping). An unhealthy row carries a `data-health` marker driving a full-height `--danger` **severity bar** (the same left gutter a `failed` deploy row uses). The order is applied at full render (view switch / changed roster or peers snapshot / an `autosync` or `queue` snapshot / a changed sort, grouping, filter or host selection) and once when the first current, non-empty health snapshot arrives with no panel open (the roster arrives before it on a page load; a replayed snapshot marked `stale` does not count, the fresh one behind it does), never on a later health poll, so rows never jump out from under an open panel.
  - **State** (one fixed 150 px track in the table, so a changed word moves nothing) — the [state word](../../docs/dev/ui-design-concept.md#stack-states) (`data-testid="stack-state"`, `data-state` = the word, `data-tone` = `ok`/`bad`/`warn`/`off`/`muted`/`accent`), then, when Git and the running containers differ, the mark **≠ Git** (`data-testid="stack-mark"`, accent border, `: runs differently from Git` for screen readers). The [health count](#stack-health) is the next cell. A host that is unreachable or stale reads `last known`. The word is the only coloured element of a healthy, up-to-date row on one host: the `success` or `healed` icon of its badge is grey.
  - **Second line** — a row of category `need`, `wait` or `look` adds a line across the row: the state's sentence (`data-testid="stack-sentence"`, it wraps and is never cut off) and its tags (`data-testid="stack-tag"`, `data-tag` = kind). A row that is only `look` because it differs from Git has no second line; the mark says it, and the row is as tall as without it. The `held` and `retry` (`next try HH:MM`) tags carry `data-testid="held-chip"` and a tooltip that says when and how the change failed and at which commit; while a change that failed **before it started** (a `pre_deploy` hook, `pull` or `build`; ADR-0064) is retried, it also says how often it failed and when the next attempt is due (local time). The retry lives in the panel's [verdict](#stack-detail-panel). The `healed N× in 7 d` tag (a stack [self-heal](../../docs/user/configuration.md#self-heal) restored 2 or more times in the last 7 days) carries `data-testid="heal-count"` and the tooltip `Self-heal restored this stack N times in the last 7 days`. Notes for a running hook or rollout phase stay in the last-deploy group.
  - **Last deploy** — in the table, the deploy [status badge](#status-badges) (`data-testid="status-badge"`), its time and the short commit SHA **as text** (the [link](#commit-links) is in the detail). A parked or never deployed stack leaves the badge empty: its word says so. A live `deploying` event refreshes just that row, keeping its time and commit.
  - **One tap target** — nothing inside a row is interactive: a click or tap anywhere opens the detail. The one exception is the hook-log button (`clog-btn.hook-log-btn`) that the [hook phase](#deploy-hooks) carries while a hook runs: it is the way to the live hook output. The stack name is the focus stop (Enter and Space), and on a touch screen a row is at least 56 px high. In the [two-line list](#stacks-view) only the time shows, plus a running hook's or rollout's phase.
  - The word, count, sentence and tags follow every health, roster, queue, autosync and deploy update in place, without re-sorting. Before the first health snapshot a row reads `deployed` (or its trouble state), with no count.
- **Expand → detail panel** — clicking a row opens the stack's [detail panel](#stack-detail-panel) (beside the list at 1200 px and wider, a page over it below that, see [Detail placement](#detail-placement)); clicking the row again or the panel's close button closes it, and opening another row moves it there — one stack open at a time.
- **Time mode** — follows the **Exact times** switch in [More](#more); default relative, hover reveals the absolute time (mouse).
- **Sort** — a labelled native select (`data-testid="roster-sort"`, label `Sort by`) in the search bar: `Trouble first` (default), `Name`, `Last deploy`. The choice is stored in the browser (`store` key `rosterSort`); an unknown stored value falls back to the default.
  - **Trouble first** — by the rank of the [stack state](../../docs/dev/ui-design-concept.md#stack-states): `need`, `wait`, `look`, `ok`, `idle`, `stale`; parked stacks last within a rank, else the snapshot's order (enabled stacks alphabetically, then the parked ones).
  - **Name** — alphabetical, ignoring case.
  - **Last deploy** — newest `last_at` first, stacks without one last, ties by name.
  - In every order the parked (disabled) stacks stay after the others of their [group](#grouping). The order applies inside each group; a changed sort keeps an open detail open.
- **Filter** — a text search and a row of state chips; a row shows only when it passes both.
  - **Search** — a field (`data-testid="roster-filter-wrap"`) that is always shown above the chips, placeholder `Search name, image, version, commit`; a roster without any row shows no bar, only the [empty state](#empty-and-loading-states). Type-to-search (a printable key while on the Stacks view with rows) focuses it. Case-insensitive: the text is contained in the stack name, a service name or a service's image reference (so a tag finds its stack), or, for at least 4 characters that are all hex digits, the last commit starts with it; with several hosts, also in the host name. Peer rows are searched with the peer's health; orphans by their own fields. A clear button (`roster-filter-clear`) shows while the field holds text; its room is always taken, so the field keeps its width.
  - **Layout** — from 1000 px on, field, the two selects and the count line stand in one line with the chips below; the count keeps its room while empty. Below 1000 px the field takes the full width, then [one chip row](#one-chip-row-and-the-filter-sheet) and the count line; the selects are in the sheet. Up to 700 px the field is at least 40 px high. Under `pointer: coarse`, at every width, the field, its clear button and the selects are at least 44 px high.
  - **State chips** (`data-testid="roster-chips"`, `role="radiogroup"`) — in the search bar; one choice: `All`, `Needs you`, `Waiting`, `Healthy`, `Has update` (the [updates filter](#updates-filter)), `Changed on host` (`data-chip="changed"`), `Not deployed`, `Last known` (`data-chip="stale"`), each with its count. A stack is in `All`, in exactly one of the five state chips by the category of its [stack state](../../docs/dev/ui-design-concept.md#stack-states) ([rule](../../docs/dev/stack-roster-spec.md#state-chips)) and, with an update, also in `Has update`. A stack whose compare word is `different` (see [Git and running](#stack-detail-panel)) is also in `Changed on host`; this chip is no category either. A stack of a lost host (category `stale`) is in `All` and `Last known` only, and the [Updates view](#updates-view) leaves its updates out. A running deploy moves its stack to `Waiting` at once. When a snapshot rebuilds the rows, keyboard focus on a row stays on that stack's row; if the row is then in a [folded group](#grouping) (also when `Esc` clears a chip or search and the folds return), the focus moves to that group's heading. A chip at 0 is absent, except `All` and the chosen one. Each is a `.clog-chip` button with `role="radio"`, `data-chip`, `aria-checked` and the accessible name `Needs you, 2 stacks` (`1 stack`); counts are tabular figures with room for two digits. The group is one tab stop; the arrow keys, `Home` and `End` move the choice. From 1000 px on the chips wrap (below, see [the one chip row](#one-chip-row-and-the-filter-sheet)); they are at least 44px high on a coarse pointer.
  - **Below 1000 px** the row shows `All`, `Needs you` and `Waiting`; the others are in the [Filter sheet](#one-chip-row-and-the-filter-sheet).
  - **Scope** — chips count and filter the own and the peers' rows, without rows of a host deselected in the [Hosts filter](#multi-host-federated-ui). Peers fan in no queue and no autosync state, so neither counts for their rows. Orphans are no stacks: they are never counted, and a chip other than `All` hides their group.
  - **Count line** (`data-testid="roster-filter-count"`) — `Showing 2 of 3 stacks` (`of 1 stack`) while the list is narrowed, empty otherwise.
  - **Changed on host words** — the text `changed on host` (any case, any part of it of 4 characters or more) matches a stack whose compare word is `different`, in this search and in [Find](#find); a text and a chip combine as usual.
  - **No match** — the [filtered empty state](#empty-and-loading-states) (`data-testid="roster-filter-empty"`): `No stack matches.`, then `No stack is in this state right now.` when only a chip narrows or `Nothing fits “<text>” in this filter. The search looks at names, images, versions and commits.` with a text, and **Show all stacks**, which chooses `All` and clears the text. It is not shown while the text finds an orphan under `All`. `Esc` first clears text and chip, then leaves the field.
  - **Live** — counts, count line and empty state follow every roster, health, queue, autosync, orphans and peers snapshot and every Hosts choice, and the chosen chip stays; a focused chip keeps the focus without scrolling the page. A row that leaves its state is hidden at once, except while its detail is open; then it goes when the detail closes, and focus that was on the row moves to the chosen chip. The chip is not stored: a reload shows `All`. Before the first roster snapshot, and with no stack rows, there is no chip row.

Driven by the [`stacks`](#event-lifecycle-sse) snapshot (initial value in the stream's connect baseline, republished over SSE after every run), which carries the `roster` alongside the `disabled` list, which the UI does not read (parked stacks are roster rows).

### Grouping

The rows stand in groups chosen with a labelled native select (`data-testid="roster-group"`, label `Group by`) next to the sort select: `State` (default), `Host`, `Nothing`. The choice is stored in the browser (`store` key `rosterGroup`); an unknown stored value falls back to the default. A heading (`data-testid="roster-group-head"`, `data-group` = key) is a button with `aria-expanded` that folds and unfolds its group, at least 44 px high on a coarse pointer. It holds a chevron (pointing right when folded, down when open), the title (the [eyebrow](../../docs/dev/ui-design-concept.md#components) style, upper case by CSS) and, outside it, the count of the group's rows that pass the filter, folded ones included, with room for two digits. A heading is a whole number of pixels tall (27 on one line), a wrapped note included, so it never moves the rows below off the pixel grid: the count has line height 1, the note is `--fs-sm`.

- **State** — in this order, a group without rows left out: `Needs you` (category `need`), `Waiting` (`wait`), `Healthy` (`ok` and `look`), `Parked or not deployed yet` (`idle`), `Last known` (`stale`), keys `need`, `wait`, `healthy`, `idle`, `stale`. The counts of `Needs you` and `Waiting` take the danger and the waiting text colour, the others are neutral. Rows of several hosts mix; equal rows keep the order this host, then the peers as configured.
- **Host** — one group per selected host that has rows, this host first, then the peers as configured; key and title are the host name (`This host` where a single-host instance has none), led by its reachability dot. The count is neutral. A note follows: `<n> need you, <m> waiting` (`1 needs you` for one; a part of 0 left out); when neither, `all healthy` if at least one stack is not idle and every such stack reads `healthy`, otherwise no note; or for an unreachable or stale peer `not reachable, last known <time>` (`not reachable` without a last-seen time); it speaks for all the host's rows, whatever the filter shows. Such a lost peer has its heading even without rows. The Host column is hidden.
- **Nothing** — no headings, one list in the chosen sort.

**Folding.** A folded group's rows are not in the page; its count and the chip counts still count them. Every group starts unfolded except `Parked or not deployed yet` (grouping by state), which starts folded. The choice is stored in the browser as JSON lists of `<groupBy>:<key>`, one for each departure from the default: `rosterFolded` (groups the reader folded) and `rosterUnfolded` (the default-folded group the reader opened); a broken value counts as empty. So each grouping remembers its own folds, and a group of one host folds too.

A group is also unfolded, without storing anything, when:

- it holds the row of the open detail, or the row a jump or [deep link](#cross-view-stack-jump) targets; it then stays open for this visit (until a reload) or until the reader folds it. Folding the group of the open detail closes the detail first.
- a text or a chip narrows the list: every group is shown unfolded, and its heading is `aria-disabled` — a click does nothing, since a fold would have no visible effect.

A heading keeps the keyboard focus across re-renders; when its group has no row left, the focus moves to the chosen [state chip](#stacks-view) without scrolling the page.

Chips and search filter the rows, and a group left without rows disappears, folded or not; the [count line and the no-match state](#stacks-view) are unchanged. Hosts deselected in the [Hosts drawer](#multi-host-federated-ui) contribute no rows. An empty roster shows the empty state, no selects and no headings.

Grouping is applied at a full render (view switch, a changed roster or peers snapshot, an `autosync` or `queue` snapshot, a changed grouping, sort, filter or host selection, a fold or unfold, a jump or deep link that unfolds a group, and the first health snapshot), never on a later health poll: a row whose state changes keeps its place until then, while its word updates at once. A peers snapshot that lands while a detail is open keeps every row where it is; a stack new in that moment goes to the end of its group.

### Stack detail panel

One panel (`data-testid="detail-panel"`, `.detail-panel`; `data-stack`, `data-host`, `data-tab` = the open tab) answers everything about one stack, top to bottom: **who** (head), **what is wrong and what to do** (verdict), **the standing facts** (facts strip), then **the detail** (one tab at a time). It replaces the earlier stack of three bound cards (containers + history + change detection) and the row's glyph cluster — the answer to "is this stack fine?" used to need three cards read in sequence plus the meaning of five icons.

- **Head** (`.dp-head`, sticky at the top of the page or column) — below 1200 px **Back** (`detail-back`, at least 44 px high) at the left; the stack's icon and name (below 701 px on a line of its own, wrapping) and the host chip on a multi-host roster; then, on a line of their own at every width, the actions that apply, each an icon and its word, at least 44 px high on a coarse pointer, **always in this order**: **Open app** (`detail-open-app`; absent without a discovered Traefik hostname, never a ghost; for one hostname an `<a target="_blank" rel="noopener">`, for several a button opening `app-link-pop`, headed `This stack answers under more than one address.` with one link per address — ADR-0041) · **Pause** or **Resume** (`detail-pause`, `data-enabled` = autosync on; runs the same two flows as the [drawer's switch](#pause-and-resume-one-stack); both words share the button's width, so the head does not move when it switches; own stacks only, and none for a parked stack or one autosync does not list) · from 1200 px **Close** (`detail-close`) at the right. The app links are patched in place from the `app_links` snapshot (`data-links` keys the rendered set), so a link appearing never rebuilds an open panel, neither on the redraw of the head nor on the next refresh.
- **Verdict** (`data-testid="stack-verdict"`, `data-state` = the state word, `data-tone`) — the same three questions for every stack in trouble, from the pure `stackState` and `stackStory` helpers (wording in the [design concept](../../docs/dev/ui-design-concept.md), "Stack states"), drawn by `stackVerdictHTML`. It shows the state word as a `.badge[data-tone]` (`stack-state`), then, for a state with a cost or a next step, the parts **What happened** (the sentence), **What it costs** and **What to do**; a part without text is left out with its heading. Every other state shows only the sentence. At most **one** main action (the story's `action`): **Retry once…** (`retry`), **Open the logs** (`logs`, `verdict-logs`; switches to the Logs tab), **Resume…** when a change waits, else **Resume** (`resume`, `verdict-resume`; the switch of this stack, with the dialog of the autosync drawer when a change waits); **See the difference** (`diff`, `verdict-diff`) opens the [difference view](#difference-view). **A peer's verdict shows no action.** A button holding the focus keeps it when the panel is rebuilt. A row whose host is lost gets a warn [notice](#buttons) above the verdict (`stack-lost`): `<host> is not reachable. This is what it reported last, at <HH:MM>. It may have changed since.`, without “, at <HH:MM>” when the peer has no `last_seen`. The panel is rebuilt when anything the state reads changes (health, queue, autosync, running and upcoming deploys, the host's reachability).
- **Retry once…** (`data-testid="retry-btn"`, `data-retry-stack`) stands on the verdict of a held or retrying change (the [deploy detail](#expandable-panels) of the failure that caused the hold carries the same button while the hold stands; once released, that panel drops the "The change is held…" sentence and the button — `deployVerdict` takes the hold state from the roster entry, matching status and commit; a peer's deploy detail shows the sentence as recorded and never the button). It asks first in the [confirm dialog](#confirm-dialog). The dialog is titled `Retry <stack> once?` and says which commit is deployed again (with the host name on a multi-host instance), what runs before the deploy (the first `pre_deploy` command and how many more, or that no backup is taken), that it replaces what was changed on the host (the same point as for [resuming](#pause-and-resume-one-stack), only with a deviation), what a second failure does (by the stack's `rollback` policy; no line when it is unknown; for a change that failed before it started, under any policy: `If it fails before it starts again, nothing changes; after the third failed attempt the change is held.`) and that going back means reverting the commit in Git; its confirm button reads `Retry once`. Only that button POSTs `/api/stacks/<name>/retry` — the retry button then keeps its width, disables itself and reads `Retrying…` until the next `stacks` snapshot replaces it, changed or not (clearing the hold, or carrying it again if the retry failed once more); a refused request re-enables it and names the reason on the line itself (`data-testid="retry-msg"`, in `--danger`, voiced through the `a11y-announce` region — it is no live region of its own: the server's plain-text reason, the HTTP status when it gave none (or an HTML error page), or that the request never reached the server), plus a UI note.
- **Facts** (`data-testid="detail-facts"`) — three cells (`.dp-fact`), each with a fixed minimum height so a changing value moves nothing: **Git and running** (below), **Health** (`n of m healthy`, a resting on-demand service counting as healthy; `no containers` for a stopped stack without one; `not known` without health data) and **Last deploy** (status badge, age · linked short SHA, then the [outcome strip and last-incident line](#outcome-strip--last-incident); `never` without a deploy). Git and running takes two of the four columns on a desktop; up to 700 px it spans the row and the other two share the next one.
- **Git and running** (wording in the [design concept](../../docs/dev/ui-design-concept.md), "Git and running") — one block of the facts grid (`data-testid="git-running"`, `data-compare` = the word), drawn by the pure `gitRunningFactHTML`. Top to bottom: the eyebrow `Git and running` with the word as a `.badge[data-tone]` (`git-running-word`) at the right; **Git asks for** (version chip, `+N`, 7-character commit, or a note); **Runs** (version chip, `+N`, note); the last line (`git-running-next`), which holds either **See the difference** (small button, `git-running-diff`, which opens the [difference view](#difference-view); present with a deviation or a pending change) or one sentence. The two version chips carry the lead service's name, which the caller passes as `opts.service` (the fact itself has none). When a row is too narrow, the note is cut first, then the service name, the version last; chip and note keep the full text in `title`, the note's also on touch through the tap-tip. The shape is fixed: the word's slot fits `last known`, each of the two rows is one line cut with an ellipsis beside a fixed label column, and the last line is at least 40 px high with button or sentence. It spans two columns of the facts grid, which is the full row below 701 px.
- **Tabs** (`.dp-tabs`, `role=tablist`; each `data-testid="detail-tab"`, `data-tab`, `aria-selected`) — always these four in this order, sharing the row equally (no tab scrolls away and selecting one moves none; up to 400 px the labels use `--fs-xs` so “Containers” and its count fit at 320 px): **Containers** (`containers`; the [service health](#stack-health) panel; counts the services, red when one is unhealthy; no count without services) · **History** (`history`; the [deploy-history](#deploy-history) panel, fetched on open; red `!` for a held or failed stack) · **Logs** (`logs`; the stack's [container log](#container-logs) embedded in the tab, or `No container to read a log from.`, or `Container state not known.` while health says nothing about them) · **Setup** (`setup`; see below). The panel opens on the tab that explains the row (`stackDefaultTab`): **History** after a held, failed or healed outcome, **Setup** for a parked or never-deployed stack, **Containers** otherwise — **Setup** instead when there are no containers. A container line's **Logs** button (Containers) switches to the Logs tab with that service selected. The panels inside a pane (`.dp-pane`) drop their own card chrome — the detail panel is the card.
- **What differs** (Containers) — a service with items in the roster entry's `deviation` has one line under its row, after its last container (`data-testid="svc-changed"`, `data-service`): one `.badge[data-tone="accent"]` per item (`other image`, `same tag, other build`, `other settings`, `limits changed`, `networks changed`, `missing`, `not in the deploy`, `other number`), then `differs from what skipper deployed`. A service without a container has a row of its own with its name and the badges: for `missing` (`data-testid="svc-missing"`) then `skipper deployed <deployed>. No container exists.`, with no Logs button and no health history; for any other kind the line's text (`svc-changed`). The line wraps, is never cut and adds height to its own row only. For a lost host it shows what was reported last, as does the Setup row.
- **Setup** (`setupRows` states it as data, `setupHTML` draws it) — one row per fact, label left and value right (stacked below 701 px), `data-testid="setup-row"` with `data-row`:

  | `data-row` | Label | Value |
  | --- | --- | --- |
  | `autosync` | Autosync | A switch (`setup-autosync`, `role=switch`) with `On: pushes deploy by themselves` or `Paused: pushes wait`, running the same per-stack [flows](#autosync) as the head's **Pause** / **Resume** (pause with Undo, resume asking first when a change waits); both always show the same state, and below it `A pause set here lasts until skipper restarts.` A peer's stack has no switch; the primary fans in no peer autosync, so it reads `not known`. A parked stack reads `Parked in Git (disabled: true).` |
  | `pre_deploy` | Before a deploy | The hook commands, one per line in mono, or `Nothing runs before a deploy.` |
  | `post_deploy` | After a deploy | The hook commands, or `Nothing runs after a deploy.` |
  | `rollback` | If a new version fails | `always`: `skipper puts the old version back and holds the change.` · `never`: `The new version stays running; skipper does not roll this stack back.` · `patch_only`: `skipper puts the old version back only for a patch update; otherwise the new version stays running.` |
  | `self_heal` | Self-heal | `On: skipper corrects the stack when it stays unhealthy.` or `Off: skipper reports it and leaves it alone.` |
  | `compare` | Compared with the last deploy | By `deviation_check`: `On: image, settings, limits, networks, the services and their number. skipper reports a difference and corrects nothing.` or `Off: skipper does not compare this stack.`; `not known` without the field (an older peer) and for a parked stack |
  | `rollout` | Rollout without downtime | `On for <service>, <service>` or `Off: containers are replaced in place.` |
  | `depends_on` | Waits for | The `depends_on` stacks, or `No other stack.` |
  | `triggers` | What triggers a deploy | The [change-detection](#change-detection) lead and file list |

  A footer reads `All of this except the pause is set in Git, not here.` An entry without a `rollback` policy (an older peer, a parked stack) reads `not known` for `rollback`, `self_heal` and `depends_on`. A parked entry carries only its name, so `pre_deploy`, `post_deploy` and `rollout` read `not known` too. A running [hook](#running-hook-live) or [rollout](#rolling-service-live) shows its phase on its row.
- **Keyboard and screen readers** (the ARIA tabs pattern, shared by the deploy detail): each tab has an id and `aria-controls` the one pane (`role=tabpanel`, `tabindex=0`), which is `aria-labelledby` the selected tab. Only the selected tab (else the first) is a Tab stop (`tabindex=0`, the rest `-1`); ←/→ move to the previous/next tab, wrapping, and Home/End to the first/last, selecting it as the focus lands. Selecting a focused tab by Enter or Space keeps the focus on it in the redrawn strip (on a phone the full-screen log of the Logs tab takes it, by arrow keys too). In the deploy detail the focus also stays on its control when the diff arrives; Retry on a failed diff, which the redraw removes, hands it to the panel. The ids are `stack-detail-*` here and `deploy-detail-*` in the deploy detail — each view keeps one detail open.
- **Survives a republish** — a changed `stacks` snapshot rebuilds every row, so the open panel is re-opened on the same row afterwards, **on the same tab**, carrying the new snapshot — the run that republished is exactly when it has something new to say, and dropping it there would take the answer away mid-read. The same restore covers the roster's other full rebuilds (view switch, time-mode toggle); only a stack that has left the set (parked, removed from the repo) loses it, having no row left to carry it. The panel is rebuilt on those renders, not on every health poll; the focus stays on the panel itself, on the same tab or action or on the same control of an open container log.
- **Peers** — a peer's roster row opens the same panel (`.peer-panel`), from that host's fanned-in data: health, history and logs go through the primary's [peer proxies](#multi-host-federated-ui), the head has no Pause, and the verdict no action. Under the head a notice (`peer-notice`) reads `Seen through <this host>. Reading works from here; to retry or pause, open that host.` with a link `Open <peer host>` to the peer's address in a new tab (no link when that address is not `http`/`https`).
- **Deep link** — the URL hash names the open panel, so the address bar can be shared or bookmarked: `#stacks/<stack>` for an own stack, `#stacks/<host>/<stack>` for a peer's, plus `?tab=<tab>` (`containers`/`history`/`logs`/`setup`) only once the reader moved off the default tab, and `diff=1`, last, while the [difference view](#difference-view) is open. The values of the retired `triggers`, `hooks` and `rollout` tabs open Setup. Loading a link with `diff=1` opens the stack and then the view, unless nothing differs. Written with `history.replaceState` — a selection is not a history entry — and cleared when the panel closes or another view comes up (switching back restores it with the kept selection). Loading such a URL, or editing the hash in place (`hashchange`), switches to the Stacks view, clears its search filter and opens that stack's panel on that tab, landing like a [cross-view jump](#cross-view-stack-jump); a row that has not arrived yet (a peer's, before its first poll) opens as soon as it does, unless the reader opens or closes a panel first. An unknown tab falls back to the default and drops out of the hash. On Activity the hash names the open [push page](#push-page) instead, `#activity/push/<id>`, written, cleared and followed the same way. The deploy detail has no link: its event ids age out of the bounded history.

### Difference view

One view for both ways Git and the running containers can differ: a change in Git that is not applied yet, and containers that were changed on the host. It is a native `<dialog>` (`data-testid="diff-dialog"`, opened with `showModal()`), built like the [confirm dialog](#confirm-dialog): centred and at most 680 px wide, up to 700 px a sheet at the bottom edge over the full width, at most 90% of the screen height with its body scrolling inside. It floats and moves nothing. Head: `<stack>: Git and running` and a close **×** (`diff-close`); foot: **Close** (`diff-done`, primary), where the focus starts. **×**, **Close**, `Esc` and a click on the backdrop close it and return focus to the opening button (its successor when the panel was rebuilt), dropping `diff=1` in the same step; opened by a link it has none. Below 1200 px the browser's Back closes it together with the stack's page. Opening it closes every [pop-out](#header-pop-outs), and keys typed in it stay there. It opens from **See the difference** in the [stack panel](#stack-detail-panel) (facts and verdict) or from a `diff=1` link.

The model is the pure `differenceModel`, the HTML the pure `differenceHTML`. It shows what the roster held when it opened; a later snapshot does not repaint it. Top to bottom:

- **The sentence** (`diff-sentence`), its first words bold. `<next>` by `pending_change.kind`: `paused` `It deploys when you resume.`; `blocked` and `waiting` `It deploys by itself once the stack it waits for has succeeded.`; `held` `It failed and is held: Retry once applies exactly this again; a fix or a revert in Git replaces it.`; `retrying` `The last try failed before any container was touched; skipper tries again by itself.`; any other kind nothing.
  - A pending change only: `Git is ahead. This change is in Git but not applied yet. <next>`
  - A deviation only: `Running is off. Git and the last deploy agree, but 1 service was changed on <host>. skipper corrects nothing by itself; the next deploy of this stack puts the deployed version back. To keep the change, put it into Git.` (`<n> services were` for more; `on the host` on a single-host instance)
  - Both: `Both. Git is ahead by one change that is not applied yet, and the running containers were changed on the host. <next> Applying the change also puts back what was changed on the host.`
  - <a id="differences-that-stay"></a>A deploy does not put back a difference that `stays`. When every item stays and there are several, `it` reads `them … they stay until their container is recreated` in the deviation sentence and `those changes stay until their container is recreated` in Both. When the one item stays, the deviation sentence reads `… by itself; a deploy of this stack does not necessarily put it back: it stays until the container is recreated. To keep …`, and the last sentence of Both `Applying the change does not necessarily put back what was changed on the host: it stays until the container is recreated.` When only some stay, `the next deploy of this stack puts the deployed version back` and `Applying the change also puts back what was changed on the host` each gain `, but some changes stay until their container is recreated.` The stack page's verdict follows the same count in its cost and next step ([texts](../../docs/dev/ui-design-concept.md#sentence-cost-and-next-step)).
  - While the change is `gone` there is no sentence.
- **In Git** (`diff-git`, only with a pending change): the eyebrow `In Git, not running yet · 1 file` (`<n> files`; without a count while there is none), the [diff panel](#expandable-panels) with each file's kind and the services it reaches (a changed file without a diff is listed too; no panel without files; a file header is a button that `Enter` and `Space` toggle), and `Compared with <base, 7 characters>, the version skipper deployed last.` (left out without a base). Env files show keys only, as the server sends them. This part is read from `GET /api/v1/stacks/<stack>/pending` on opening. Until it is there, a line of at least three lines' height (`diff-state`, `data-state`) reads `Loading what would change…` (`loading`), `The change is no longer waiting.` (`gone`, a 404), or holds the load error `Could not load what would change.` with **Try again** (`error`).
- **A peer's stack** fetches nothing: In Git lists the roster entry's image changes (`<service> <old> → <new>`), then `To read the files, open <peer>.` and, when the peer has a web address, **Open <peer> UI** (`diff-peer-link`).
- **Running** (`diff-running`, only with a deviation, from the roster entry): the eyebrow `Running, not in Git · 1 difference` (`<n> differences`) with `· first seen <age>`, and per item the service, the deviation word as a badge, two lines in the look of a diff and a note. The lines are `- skipper deployed <deployed>` and `+ runs <running>`; `extra` has only the second, `missing` has the context line `skipper deployed <deployed>` and `- no container exists`, `settings` reads `- the settings skipper deployed` and `+ other settings`. The note is `Stays until this container is recreated.` when the item `stays`, else `The next deploy of this stack puts it back.`

No button in the view applies or corrects anything.

### Outcome strip & last incident

The roster's Last deploy cell shows the *last* outcome — which is precisely how a rollback vanished five minutes after it happened on 2026-08-05: the successful retry became the badge, and no surface short of opening the history panel said anything had gone wrong. Two additions in the [detail panel](#stack-detail-panel)'s **Last deploy** fact keep short-lived incidents readable at a glance:

- **Outcome strip** (`data-testid="outcome-strip"`) — after the deploy's age and commit, the stack's last ≤ 10 terminal outcomes as a row of small status-coloured dots (`data-testid="outcome-dot"`, `data-status` per dot), **oldest → newest, left → right**, so the strip reads as a timeline running into the present. Each dot's `title` names its status, relative time and short commit. It is decoration, not a control: the panel's History tab holds every dot's full record, and the dots are `aria-hidden` (the badge and the incident line below carry the same information in words). Hidden when the stack has at most one record — a lone dot would only repeat the badge — and absent on disabled and never-deployed rows.
- **Last incident line** (`data-testid="last-incident"`) — when the newest *bad* record (`failed` / `rolled_back` / `rolled_back_unhealthy` / `heal_exhausted`) is **not** the last outcome — later successes have taken the badge — a muted, `--rollback`-tinted line after the strip names it: `↺ rolled back · 2h ago` (full timestamp in `title`). When the last outcome itself is bad the badge already says it, so the line is dropped rather than doubled; a stack with no bad record in its retained history shows none.

Both ride the [`stacks`](#event-lifecycle-sse) snapshot — the roster entry gains `recent` (the last ≤ 10 terminal records as `{status, at, commit?}`, newest first like the audit API) and `last_incident` (`{status, at}`, absent when none applies) — so, like the hooks badge, they need **no fetch**: they are re-derived from the audit log on every roster build and land with the snapshot.

### Service versions

Inventory answers "what is running", so a roster row also shows **which version** — the image each container actually runs, from the health poll's container listing (`health.ServiceHealth.Image`, on the [`health`](#event-lifecycle-sse) snapshot). This is the *running* version, not the one the compose file declares: after a successful deploy the two agree, and while a change is pending or a deploy failed they do not — the row shows what is live.

- **On the row** — the **Version** cell (`data-testid="roster-version"`, the deploy table's own `.col-version`; a health poll that changes nothing in it leaves it alone, so a click on it is not lost) holds **one** chip: the stack's lead service (with an update, the service the [Update cell](#update-markers) names) and its running version, plus a muted `+N` (`.ver-count`) for the services it stands for. One chip, not the Deploys column's full stack of them, so the roster keeps its one-line-per-stack rhythm: a deploy touches a service or two, while a stack *has* all of them — listing every service on every row would treble the height of an inventory. It is the same [version chip](#image-delta) in its **current-value** mode: one token, no arrow, and deliberately neutral (`.td-cur`) — the diff-add green there means "this is the new version", which a standing fact must not claim.
- **Lead service** — a stack is normally named after its main image, so the lead is the service whose own name or **image repository** mentions the stack name, shortest name first (`immich-server` beats `immich-machine-learning`); a stack of exactly one service needs no guess. When the name identifies none of them — a role-named stack like `monitoring` over prometheus/grafana/loki — naming one would be arbitrary, so the cell shows only the count (`3 services`) and defers to the panel. Resolved by the pure `rosterVersion()` helper. A service carrying an **available update** outranks the lead: the cell shows the service the [Update cell](#update-markers) names, so a role-named stack like `monitoring` shows `grafana 11.6.0` beside `major 12.0.1` rather than a bare count.
- **In the panel** — each line of the [containers panel](#stack-health) carries its service's version between the name and its state (`data-testid="health-version"`), the panel's `.has-versions` class adding that column. The chip drops its service label there (the line already names the service), and the free width moves into the version column so every chip starts at the same x, right beside its service. On **mobile** the version moves to a second line under the service, since five cells do not fit a phone.
- **Degrading** — a snapshot without images (a stopped stack, or a peer running an older skipper) renders **no** version at all: an empty cell on the row and no version column in the panel, never an empty chip or an empty track. Parked (`disabled`) stacks are not polled and so never show one.
- **Freshness** — versions arrive with the `health` snapshot, not the roster one, so the cell is patched **in place** on every poll (`updateRosterHealth`) — it fills in on the first poll after the roster renders and updates after a deploy without rebuilding (and refetching) an open card. Peer rows get versions the same way, since the [fan-in](#multi-host-federated-ui) forwards each peer's health verbatim.

There is **no** view-option to hide the column (unlike the Deploys [Version changes](#more) toggle): a single-line cell costs the roster no height, so there is nothing to reclaim.

### Update markers

The read-only registry update check (ADR-0054) annotates the version chips with what upstream offers. The data rides the `stacks` snapshot (`updates: {stacks: {<stack>: {<service>: {running, latest?, in_major?, level?, rebuilt?}}}, checked_at, failed?: {<stack>: {<service>: time|null}}}` (the time of the last good check), absent while the check is disabled or has not run) — per stack, **only** the services with an available update; a service whose last check failed keeps its last result while the same image runs, and is listed under `failed`. `in_major` is the update one can apply and `level` its step (`patch`, `minor`); a `latest` beyond it is a newer major version (`level` `major` when there is nothing nearer).

- **On the chip** (containers panel; a row's chip carries no marker) — a marked service's version chip gains an amber `⇡` token (`.td-upd`) and the faint queued tint on the chip itself: `1.22.3 ⇡ 1.22.6` for the newer same-shape tag within the running major, `v3.1 ⇡ rebuilt` when the running tag's upstream digest moved (mirroring the Deploys column's `↻ rebuilt` form). **Queued amber** on purpose — the app's "waiting to be applied" colour: not the diff-add green (that claims "new"), not red (that claims a fault). Applying stays a git commit; there is no button. The `.td-upd` carries `data-level="patch|minor|major"` and the level's words stand in the chip's `aria-label` and `title` (`minor update 16.6 available`); patch and minor look the same, the numbers show the difference. A newer major is a second `.td-upd` with the visible word, `⇡major 17.2`, in `--text-secondary`: `16.4 ⇡16.6 ⇡major 17.2`. A chip whose only update is a major has no amber tint. The full detail lives in the chip `title`.
- **On the row** — the **Update** cell names one update of the stack in a word and the new version (`data-testid="stack-update"`, `data-level` = `patch`/`minor`/`major`/`rebuilt`): `patch 1.4.3`, `minor 1.5.0`, `major 2.0.0`, or `rebuilt` for a new build of the same tag. The nearest one wins: a patch or minor update before a rebuild before a major. Among several services: `patch`, then `minor`, then an older peer's level-less update, then `rebuilt`, then `major`; equals go to the first service by name. Amber (`--queued-text`), a major `--text-secondary`. The `title` lists every service with its updates (`db: rebuilt`, `web: minor 1.5.0, major 2.0.0`), one per line. An older peer sends no level: the cell shows the version alone, without a word or `data-level`. Empty without an update; a failed check shows nothing here (a kept result shows like a fresh one). The [Version cell](#service-versions) shows the same service when health reports an image for it, else the next service of that order that has one, else the stack's lead service.
- **In the panel** — each containers-panel line's chip carries its own service's marker, and the panel **head** gains a right-aligned summary (`data-testid="update-check-meta"`, `.hp-head-check`): `⇡ N updates · checked 12m ago` — the amber count plus the check's freshness, the only place the check time shows. When a service's last check failed the freshness is replaced: `⇡ 1 update · check failed, last result from 12h ago`, with the oldest time among the stack's failed services, or `check failed, no result yet` when none has one; it appears without any update too, and the tooltip names the services. Absent when the stack has no updates and no failed check, so an all-current panel head looks exactly as before. The panel shows a service's applicable update and its major together. Up to 700px the head wraps, so the failed-check text never widens the page.
- **Peers** — a peer's markers come from that peer's own fanned-in `stacks` state (`resolveUpdates`, the `resolveRepoWebURL` pattern); an older peer without the field simply shows none, and one that sends `latest` without `level` renders the amber `⇡` with no `data-level` (on a row: the version alone).
- **Degrading** — no snapshot, an opted-out stack (`update_check: false`), a service the check could not answer for and has no earlier result: no marker, never a placeholder. A service whose check failed keeps its last marker, and the panel head names the failure; a kept result shows its marker like a fresh one.

### Updates view

The fifth [tab](#layout) (`data-testid="updates-view"`, `app-updates.js`): one column, at most 720 px wide, listing what each available update asks of the reader. Grouping, entries and wording: `docs/dev/ui-design-concept.md`, "Updates". It has no control that deploys or pulls.

- **Content** — `updatesModel` over every host: the head line (`updates-head`), the notices (info, and warn for a failed check or an unchecked host), then the groups. An entry of the first two groups (`update-entry`) opens in place, one at a time; the others are a line with **Open stack**.
- **Actions** — **Release notes** opens in a new tab. **Copy new tag** writes the tag to the clipboard and toasts `Copied: <tag>`; without a clipboard (plain `http://` other than localhost) or when it refuses, `Could not copy. The tag is <tag>.` **Open stack** opens that stack's page.
- **From the stack page** — the containers-panel head of a stack with an update has **See updates**, which switches here with that stack's first openable entry open, focused and scrolled into view; for a lost host's stack nothing is open, and the view names the host.
- **Live** — the view re-renders on every `stacks` and `peers` snapshot; the open entry and the focus stay.
- **Hosts** — the [Hosts filter](#multi-host-federated-ui) does not narrow this view or its count. An unreachable or stale peer's updates are left out, and a muted line under the groups says `<host> is not reachable; its updates are not shown.`
- **States** — before the first snapshot `Loading the state of your stacks…` (empty while the load error shows); the model's empty cases use the [empty component](#empty-and-loading-states).
- **Layout** — an opened entry stacks its parts, actions wrap and are 44 px high on a coarse pointer, and a long tag wraps.

The pure parts are `updatesModel`, `updateAdvice`, `updatesCount`, `tabUpdates`, `updateKey` and `firstUpdateKey` (`app-helpers.js`) and `updateHeadHTML`, `updateGroupHTML`, `updateEntryHTML` (`app-render.js`).

### What an update needs

`app-needs.js` (`App.needs`) shows what each available update asks of the reader, from `update_notes` in the `stacks` state (a peer's own for a peer) and the record route. States, wording and copy text: `docs/dev/ui-design-concept.md`, "What it needs".

- **Row** — an openable entry of the [Updates view](#updates-view) has the state's word after the versions, in a slot of fixed width (`--needs-w`). The record describes one target, so of a service with a small and a major update only the entry with that target has a word; the other slot is empty. Without `update_notes` for the host there is no slot.
- **Opened entry** — the part "What it needs" (`needsPartHTML`) comes first, above "How to apply". It has the same height in every state: one word line, the sentence in two lines from 701 px and three below (cut off; the steps view has all of it), and a 44 px action row. A changed sentence of the open entry is announced.
- **Read and stop** — **Read the notes**, **Read again** and **Try again** (`data-needs-run`) `POST /api/update-notes/{stack}/{service}/read`, **Stop** `…/cancel`. A pressed button is `aria-disabled`, keeps the focus and ignores further presses until a new `stacks` state names the update. A 409 replaces it with `No model is set up.` until a state names a model; another failure of a read shows the notice `The read could not be started: <status text>.` (in the view and the steps view) until the next press; a failed Stop toasts `Could not stop the reading: <status text>.` A peer's part has none of them.
- **Reading** — `progress` and `asking` of the line (the release of each part) give the release being read and how many are asked about. The entry's sentence counts them; the steps view's status row (`needs-status`, a live region) names the tag, and its model block lists each release as `read`, `reading…` or `next` until the result replaces the lines. `read` says the release's turn is over; the result's **Left out** names one that could not be read. Nothing above the model block moves.
- **Stack page** — on the Containers tab of the [stack page](#stack-health), a service with an update whose record describes one of its targets has a line (`svc-needs`) under its last container: the word, `→ <target>`, the source and **See the steps** or **Details**, which opens the steps view. Below 701 px the source stands on a second line; the height is the same in every state. A service without a container has the line in a row of its own, under its name; when it also [differs](#stack-health) from the last deploy, the line follows that row and the name is not repeated. No record, a record of another target or an unknown state: no line. Reading is started and stopped in the Updates view only. A peer's line comes from that peer's `update_notes`.

**The steps view** (`data-testid="needs-dialog"`, a `.confirm` dialog with `data-m="needs"`): a fixed frame of `min(88vh, 760px)`, a sheet from the bottom below 701 px, with head (`What this update needs`, `<stack> · <service> <running> → <target>`, close), a scrolling body and the foot **Copy as text**, **Open stack**.

- **Address** — `#updates/<stack>/<service>/needs`, for a peer `#updates/<host>/<stack>/<service>/needs`. Opening sets it, closing removes it; a link or a reload switches to the Updates view and opens the dialog. An address that names a host opens once the peers snapshot has that host, and never for a host that is not one.
- **Loading** — the verdict line (word and source) stands at once from the summary, above the empty status row and `Loading the steps…`; `GET /api/v1/update-notes/{stack}/{service}` fills the status row and replaces that block with `needsStepsHTML`, A required stop's path stands under the verdict.
- **Ticking** — a change of a checkbox `POST`s `/api/update-notes/{stack}/{service}/steps/{id}` with `{"done": …}` at once and keeps the box as set; requests of one box run in order. A ticked step's line is muted and struck through, at the same size. On failure the box goes back and a danger `.notice` in the row `needs-tick-error`, between the body and the foot, says `The tick could not be saved: <error>.` (`<error>`: the answer's `error`, else the status text); the row is a `role="status"` region of its own, inside the dialog, because everything outside a modal dialog is inert. The row always has the height of two lines, so nothing moves; it is emptied by the next tick and on open. With the view closed meanwhile the text is a toast. Focus stays on the checkbox, also when the record is read again. **Copy as text** has the ticks as shown.
- **Failure** — `The steps could not be loaded: <status text>.` and **Try again**.
- **Peer** — no record is read from a peer, so it has no checkboxes: the body has the summary's sentence, `Tick this on <host>.` when the line has steps, and **Open `<host>`**, a link to the same view there; **Copy as text** is hidden.
- **Live** — the record is fetched again only when the line's `target`, `state`, `steps` or `done` changed; while reading, every new `stacks` state repaints from the record at hand. A re-render keeps the scroll position, open folds and the focus, and neither the body nor the model block gets shorter.
- **Copy as text** — writes `needsText(record)` to the clipboard; the button reads `Copied` for as long as the toast `Copied the text.` shows. Refused or without a clipboard: `Could not copy the text.`
- **Focus** — to the heading on open, back to the button that opened it on close. Escape, the close button and the backdrop close it, and the view, the focus and the address change in the same step.
- **Before a deploy** — the [confirm dialog](#confirm-dialog) of **Resume** and **Retry once** adds `needsConfirmLine` after its first point for each service whose tag the waiting change (`pending_change.image_changes`) moves to the target of an `update_notes` line, with **See the steps**, which closes the question without confirming and opens the steps view; closing that returns the focus to the question's opener. Wording: the design concept, "What it needs".

### Activity: pushes

In the `Pushes` mode of the [Activity view](#deploy-table) the line `One entry per
push, newest first.` heads a list of one entry per push, each with one answer to
"is it live?". Answers, chips, entry layout and wording:
`docs/dev/ui-design-concept.md`, "Pushes and answers".

- **Feeds.** This host's deploy events and each selected peer's deploys, merged by
  time, with [day separators](#day-separators-and-folding). The [host
  selection](#multi-host-federated-ui) filters this host too. The page keeps the
  events it received by id (`storePushEvent`): a superseding event removes the one
  it replaces, `held` is not kept, of `skipped` only the first per head, and beyond
  500 events the oldest go.
- **Queue.** Until the first `queue` snapshot, and for a peer, a waiting item is
  kept whether or not the queue lists it.
- **Live.** The list follows deploy, queue, health and peers updates, rebuilt once
  per microtask and only while it is shown: a running push reads `Deploying` and
  changes its answer in place, a health change turns `Live` into `Deployed, not
  healthy` and back. An unchanged entry is not replaced, and a focused one keeps
  the focus (found by `data-push`; if it left the list, the chosen chip takes it).
- **Tap.** A push, also one that changed nothing, opens its [push
  page](#push-page). A self-heal opens that stack in the [Stacks view](#stacks-view).
  A removal switches to Stacks and, when this host's stack still runs, unfolds and
  scrolls to [Running, but not in Git](#orphans).
- **Search and chips.** See [Deploys filter](#deploys-filter) and
  [Answer filter](#answer-filter).
- **States.** With no entry: [`No push yet`](#empty-and-loading-states). Under a
  list with entries: `skipper keeps a limited number of recent deploys here. Older
  outcomes are in each stack’s History.`

- `app-helpers.js`: `pushesFrom(events, host, waiting)` returns entries
  `{id, host, run, head, at, items, kind}`, newest first. `id` is
  `<host>:<head>`, else `<host>:r<run>`, else `<host>:e<event id>`; removal and
  heal entries are always `<host>:e<event id>`. `items` is one event per stack,
  pseudo stacks first. Equal times are ordered by event id, newest first.
  - The head names the push: retried, resumed and periodic runs of one head are
    one entry, and a waiting or failed stack stays with it when the same commit is
    tried under a later head. A `deploying` event names no commit, so under a later
    head it is an entry of its own until the outcome is known.
  - `removed`, `healed` and `heal_exhausted` are entries of their own. `held`
    never appears.
  - `skipped` makes a "nothing to deploy" entry only for a head that brought
    nothing else, and only when another head is known. The server does not keep
    `skipped` events, so such an entry is gone after a reload.
  - A waiting item is dropped when a newer change of its stack overtakes it or
    the stack left the queue (`waiting` null: queue not known, kept).
- `pushEventFromRecord(rec, fallbackId)` shapes an audit record for `pushesFrom`
  (the fallback id for a record that carries none). A peer sends
  only terminal outcomes, so its push never reads Deploying or Not live yet.
- `newestDeploys(events)`, `pushAnswer(entry, healthByStack, newestByStack)`,
  `answerChips(answer)`, `answerChipCounts(answers)`,
  `keptAnswerChip(chip, counts)`, `pushMatchesQuery(entry, q)`, and the tables `PUSH_ANSWER`, `PUSH_CHIPS`, `PUSH_KIND`.
- `app-render.js`: `pushEntryHTML(entry, answer, opts)`
  (`data-testid="push-entry"`, `data-push`, `data-answer`) and
  `answerChipsHTML(counts, active)`. An entry's stack names wrap onto further
  lines; none is cut off.

### Updates filter

The markers above answer "does *this* stack have an update"; the [Updates view](#updates-view) lists them all, and the Stacks view can be narrowed to them:

- **Filter chip** (`data-testid="roster-update-chip"`) — the `Has update` chip of the [Stacks chip row](#stacks-view), with the count of stacks an update is waiting on, absent at zero unless chosen. One chip rather than a chip per service: an update is a single yes/no fact about a stack.
- **Combining** — chip and name query narrow independently, with the count line and empty state of the [Stacks view](#stacks-view).
- **Not persisted** — like every chip of the [Stacks view](#stacks-view): a sticky filter silently hiding rows across sessions is the failure mode the Logs view's persisted severity chips demonstrated.

### Change detection

The [detail panel](#stack-detail-panel)'s **Setup** row “What triggers a deploy” (`data-testid="watched-panel"`) answers the question the rest of the UI leaves to `state.yaml` on the host: **"I pushed and this stack did nothing — why?"** A stack redeploys only when one of its hashed inputs changes (Invariant 2), so the panel names those inputs and, after a clean deploy, the commit they have not changed since.

- **Lead line** (`data-testid="watched-lead"`, from the pure `watchedSummary` helper) — `Unchanged since <short sha>. A deploy runs when any of these change:` after a `success`/`healed` outcome — falling back to *since the last deploy* when the audit record carries no commit, which is the case for a stack's very first deploy (there was no prior commit to diff against). A stack whose last outcome was `failed`/`rolled_back*`/`queued`/`blocked`/`heal_exhausted` has a change **pending**, so the "unchanged" claim is dropped and only the second sentence remains — saying nothing changed would be exactly backwards there. A stack that has never deployed has nothing recorded, so every input counts as changed; a stack parked with `disabled: true` reports that it is neither watched nor deployed, whatever its last deploy recorded.
- **File list** (`data-testid="watched-file"`) — the recorded input paths, sorted: the compose file, `env_files`, the global `vars_file`, `watch_dirs` contents, `build:` Dockerfiles, `include:`/`extends:` files and the auto-loaded override file. A path inside the repo clone renders **repo-relative** (the form the operator edits and commits); a host path — an env file, a vars file — stays absolute, since that is where it lives.
- **Config entry** (`data-testid="watched-config"`) — the stack's deploy-shaping config is hashed too, so editing it redeploys the stack. It is **not** a path: that hash is recorded under a synthetic `<stacks_base_dir>/skipper.yaml` key, and the file itself no longer exists (the config is host-side). It therefore renders as a **plain muted line** below the file list — *plus this stack's settings in the host `skipper.yml`* — rather than in the boxed, monospace frame a path gets, so nobody goes looking for a file that isn't there. (It started as a box distinguished only by a dashed border; rendered side by side that read as a second file, and the border style all but vanished in the light variant.) The backend keeps the two apart (`roster.Entry.WatchedConfig` vs `Watched`) rather than leaving the UI to recognise a path.
- **No fetch.** Unlike the History tab, the data rides the `stacks` snapshot (`roster[].watched`), so there is no loading state and nothing to fail.

---

### One chip row and the Filter sheet

One media query, `(max-width: 999px)`, turns it on for Stacks and Activity (`App.chrome.compactFilters()`, which views subscribe to). From 1000 px on there is no `Filter` button, all chips and both selects are in the bar, and an open sheet closes when the width crosses the breakpoint.

- **The row** — the chip group stays one radiogroup and shows its primary chips only: Stacks `All`, `Needs you`, `Waiting`; Activity `All`, `Problems`, `Waiting`. A chip with count 0 is hidden unless it is `All` or the chosen one; every other chip carries `data-secondary` and is hidden. At the right end stands a button (`data-testid="filter-open"`, `data-view="stacks"` or `"activity"`, `aria-haspopup="dialog"`). The row is one line, 40 px high (44 px under `pointer: coarse`, with the chips' touch targets), and never wraps or scrolls: a long button label is cut with an ellipsis (the button is at least 64 px wide), the chips are not. Up to 360 px the chips have less side padding, so that two-digit counts leave the button its width.
- **Keys** — arrow keys move among the chips shown. While the chosen chip is hidden in the row, `All` holds the row's tab stop. Crossing 1000 px keeps the focus in the bar: from the closing sheet to the chosen chip, and from a chip or select that hides or moves to the row's tab stop.
- **Button label** — `Filter` while the chosen chip is a primary one and nothing else is set; `Filter: <chip label>` for any other chip; ` +<n>` follows in Stacks for a grouping other than `State` and a sorting other than `Trouble first` (1 or 2). Any label but plain `Filter` sets `aria-pressed="true"`.
- **The sheet** (`data-testid="filter-dialog"`) — a native `<dialog>` at the bottom edge over the full width, built like the [confirm dialog](#confirm-dialog): `Esc` and a tap on the backdrop close it, keys stay inside, opening it closes every [pop-out](#header-pop-outs). Focus starts on the chosen chip. Stacks: title `Filter, group and sort`, the heading `Show`, every chip of the view (`data-testid="filter-sheet-chips"`, same counts and hiding rule), then `Sort by` and `Group by`, which move from the bar into the sheet and back (each exists once). Activity: title `Filter` and the chips. **Show everything** (`filter-reset`) chooses `All` and, in Stacks, grouping `State` and sorting `Trouble first`; the search text stays. **Done** (`filter-done`, primary) closes it. A choice applies at once behind the sheet, which stays open.

## Now view

The start page (`#now-view`, `data-testid="now-view"`, `app-now.js`), one column
of at most 720 px, centred; on a phone the full width with the page inset. Its
content is `nowModel` (`app-helpers.js`), drawn by `nowHeadHTML`, `nowGroupHTML`,
`nowHostsCardHTML`, `nowEmptyHTML` and `nowLoadingHTML` (`app-render.js`).
Wording and rules:
[`docs/dev/ui-design-concept.md`](../../docs/dev/ui-design-concept.md#now).
A `waiting` or `retrying` stack whose containers are down is listed under
`Needs you`, not `Waiting` (the concept has the exact rule).

The page and the count on its tab announce trouble: the header has no
badge for it and no view carries a band. `Needs you` lists this
host's stacks and every reachable peer's, however old a hold is. A failure that a
later success recovered raises no alarm: it is the `failed …` or `rolled back …`
tag on the stack's row and, for 7 days, puts the stack under `Worth a look`.

A failed system phase (`_nixos`, `_config`, `_project_dir`) and a stack left out
by an error in its configuration have no roster row. They come from the `failing`
list of the [`stacks` snapshot](#event-lifecycle-sse), own and every reachable,
non-stale peer's, lead `Needs you` (`data-kind="failure"`) and count on the tab
([wording](../../docs/dev/ui-design-concept.md#standing-failures)). A tap opens
the Activity view at the stack's newest row and flashes it.

**Latest push.** The newest entry of kind push ([pushes](#activity-pushes)) of
any reachable host is a card under the sub line: the eyebrow `Latest push`, the
answer badge and the time, then the stack names (up to three, then `+<n>`). The
badge and the time share a line of their own, so a changed answer does not change
the card's height. The card is a button that opens the [push page](#push-page)
(`data-testid="now-latest-push"`). With no such push, and in the empty state,
there is no card. `nowModel` takes the pushes as `{entry, answer}` over all hosts
and returns `latestPush`; `nowLatestPushHTML` draws it.

**Content**, top to bottom: headline and sub line; the card “Latest push”; the groups `Needs you`,
`Waiting`, `Worth a look`; the card “All stacks” (its title counts stacks and
hosts). The page shows every host: the Hosts drawer's selection does not filter
it. A row handed to `nowModel` is `{host, self, entry, state, input}`: the Stacks
view's row plus `input`, the `stackState` input the sentence needs. An entry also
carries `compare`, `roster` (the roster entry) and `slot` (the host colour), so
badge, tags and host tag are the Stacks row's own renderers. A host that is not
reachable has the amber `stale` reachability dot, never the red one. An entry is a
full-width button on the sheet surface, at least 56 px high; from 900 px it puts
name, host and state word on one line with the sentence beside or below as room
allows, below that it stacks them.

**Updates.** It re-renders on every event of the stream (roster, health, queue,
autosync, orphans, peers, deploy), on a connection change and on the 30 s tick;
an unchanged page is left alone. A focused control keeps the focus across a
re-render (found by `data-testid`, `data-kind`, `data-host`, `data-stack`).
While another view is up nothing is computed; switching to Now renders it.
`connected` is the open event stream (`App.stream.isOpen()`), `as of <time>` is
`App.state.lastStreamAt`, the time of the stream's last message. That time and a
lost host's `last known <time>` read `HH:MM` for today and carry the date
otherwise (`seenTime`; the [design concept](../../docs/dev/ui-design-concept.md)
has the format).

**States.** Before the first `stacks` snapshot the page says
“Loading the state of your stacks…”. When the first connection fails, the
[load error](#empty-and-loading-states) replaces that line. With no stack on any
reachable host it shows the empty state, and below it the hosts card only if a
peer exists. A lost connection keeps the last page; the sub line says
`as of <time>`. All healthy: headline, sub line and hosts card, no group.

**Taps.** A failure entry is told above. A stack entry switches to Stacks and opens its detail, as a
[deep link](#cross-view-stack-jump) does; a peer's entry opens that host's stack,
and a row the Hosts drawer hides lifts the host filter first. An orphan entry
switches to Stacks, clears the filter, unfolds “Running, but not in Git” and
scrolls to it. **Open the full list** switches to Stacks. A host line is not
interactive.

Test hooks: `now-view`, `now-headline` (`data-tone`), `now-sub`, `now-group`
(`data-group`), `now-entry` (`data-stack`, `data-host`, `data-kind`),
`now-latest-push` (`data-push`), `now-open-stacks`.

---

## Multi-host (federated UI)

When the config lists `peers:` ([ADR-0048](../../docs/dev/adr/0048-multi-host-federated-ui.md), [`docs/dev/multi-host-spec.md`](../../docs/dev/multi-host-spec.md)), the primary fans in each peer's read data and renders **one merged UI** — every host is a dimension on each row, never a page you navigate to. On a single-host instance (no `peers:`) none of the below appears and the UI is unchanged.

- **Hosts control** (`data-testid="hosts-btn"`) — a header button (server-rack glyph + `selected/total` badge + a warning dot when any peer is unreachable + chevron), joining the right-hand controls; lights the accent when a filter is narrowing the view. Shown only when peers are configured. Opens the **Hosts drawer** (`data-testid="hosts-drawer"`), which reuses the [autosync drawer](#autosync) `.drawer` shell (its `data-settled` signal included) and is a registered [pop-out surface](#header-pop-outs). The drawer lists every host (`data-testid="host-row"`, `data-host` = name): a multi-select check, the host's colour chip + name (a `self` badge on the primary), a reachability dot (up / stale / down) — an unreachable host also spells its state next to the dot (`data-testid="host-reach"`: `unreachable`, or `last-known` while its last-known data is shown) and in the row's accessible name, since a dot's hover title reaches neither touch nor screen readers — and — for a peer — a link to open its own UI (`data-testid="host-link"`; `self` has none, and the link sits in a fixed-width slot so the dots align). A **"Select all"** entry (`data-testid="hosts-all-btn"`) clears the filter. A re-render replaces only a host row that changed, so a deploy event or snapshot arriving between press and release does not drop the click. The selection is persisted per browser (`localStorage` key `hostFilter`) and restores the first time the peers snapshot arrives, reconciled against the current host set (a saved host no longer present is dropped; an empty or now-complete intersection falls back to all hosts).
- **Per-host identity chip** (`.host-chip[data-size="inline"]`) — a small colour-tinted **monogram** chip (`hostMonogram`: initials of a separated name, e.g. `host-a`→`HA`, else first three letters, `argoneon`→`ARG`) leading each merged-feed row's stack cell (a Stacks row carries the full-name [host tag](#stacks-view) instead, which is not a button), coloured by the host's palette slot (`assignHostColors`, six per-theme `--host-0…5` slots kept clear of the status hues; deterministic name-hash with collision-avoidance + an interleaved slot order so no two hosts share or near-share a colour until the six slots are exhausted). A **labelled chip, not a dot** — a dot already means deploy status, so the identity channel takes a different shape, separate from the status left-bar/badge. The chip doubles as a **quick filter**: clicking it (on a feed row or a detail head) isolates both views to that host, clicking any chip again clears back to all (a toggle complementing the drawer's multi-select). Chips stay visible in multi-host even at one host in view (so one is always there to clear the filter); while a filter is active they wear a steady host-colour halo. The chip shows its full hostname on hover (`title`) and tap (`data-taptip`).
- **Merged deploy feed** — local + peer deploy rows interleaved by timestamp. Peer rows are **read-only mirrors** (`.peer-row`): host chip, time, stack, status badge, duration, changed-file **count** — no *local* history/hooks fetch, but a click opens the same [deploy detail](#expandable-panels) as a local row, its diff loaded through the primary's proxy (`GET /api/peers/{name}/events/{id}/diffs`); its detail's **Show in Stacks** opens the peer stack's Stacks detail, where its containers and proxied logs live. Local rows are prepended live; peer rows are re-slotted by timestamp after they land.
- **Merged roster** (Stacks view) — the peers' stacks join the own ones, all host-tagged and obeying the same filter, sort and [grouping](#grouping), by each host's stack states. Peer rows [fold](#grouping) with their group like own ones, and the rows of a lost peer (category `stale`) are what the `Last known` chip and group hold. Peer roster rows are read-only (host tag + icon + name, health, version, last deploy) and open the same [detail panel](#stack-detail-panel) as a local row, read-only and fed from the peer's fanned-in data (its `app_links` drive the Open app action); only the peer rows (and their panels) rebuild on a peers refresh, so an open local panel is never collapsed.
- **A poll that changes nothing leaves the page alone** — a `peers` snapshot that differs from the shown one only in the `last_seen` of peers that answer is stored without re-rendering, so peer rows and their open panels stay the same elements and a click spanning a poll lands. Any other difference rebuilds the peer rows, including the `last_seen` of a lost peer. Ages still advance: the 30 s tick that refreshes relative times also patches each peer row's state, health, second line and time, a lost host's group heading, and an open peer detail panel, in place; an expanded history toggle keeps its label and list.
- **Unreachable peer → flagged, not blanked** — a stale peer's last-known rows stay but dimmed (`.peer-stale`), and a warn [notice](#notices) above the feed (`data-testid="host-stale-banner"`) names them, voiced once per change through the announcer; other hosts stay live.

Driven by the [`peers`](#event-lifecycle-sse) snapshot; the effective host set is also served by `GET /api/peers`.

---

## Event lifecycle (SSE)

**Everything arrives on `/api/events`.** On connect the stream replays the
deploy-event history as `deploy` events, emits a **`synced` marker**, then sends
the **state baseline** — one event per state name (`stacks`, `health`,
`autosync`, …) — and then streams live `deploy` events and live state changes.
The baseline is built from the same collector `GET /api/v1/snapshot` serves, so
the stream and that read surface cannot drift; the endpoint stays for external
consumers (the multi-host fan-in) but is not the UI's connect path.

The baseline rides the stream rather than a separate fetch because subscribing
and reading the baseline have to be **one ordered operation**: the server
subscribes first and collects second, so a change published while a client is
connecting is delivered right after the baseline instead of falling into a
window where the client is not yet listening and the baseline no longer reflects
it (ADR-0039). A reconnect resyncs state the same way, since every
(re)open carries a fresh baseline.

**Loading vs. empty (T4.17).** The deploy events are a *separate* channel from
the state baseline, so until the history has replayed the UI cannot
tell "still connecting" from "no deploys". Rather than show the empty placeholder
in both cases, the table starts as a **loading skeleton** (`data-testid="loading-state"`
— a spinner + `Connecting to deployment stream…` over shimmer rows). It retires
the instant the picture is known: the first replayed `deploy` event shows the
table; if the history is empty, the `synced` marker reveals the genuine-empty
state (`data-testid="empty-state"`, `No deploys yet.`). A failed snapshot does
**not** settle it — the skeleton stays until a live event or the next reconnect
resolves, so a transient outage never reads as "no deployments". The `synced`
marker is the deterministic seam this hangs on (no timers).

**Unreachable (offline).** Not settling must not mean promising forever: a page
that cannot reach the server at all — an installed PWA opened off the network,
which the service worker still paints from its cached shell — would otherwise sit
on `Connecting to deployment stream…` with no way out. Once attempts have failed
`OFFLINE_AFTER_FAILURES` times in a row (more than one, so a single blip during a
normal connect never flashes it), the skeleton gives way to the same warn
**load-error notice** the [failed detail fetches](#failed-detail-fetches) use
(`data-testid="load-error"`), reading `skipper did not answer` over the sub line
`Your stacks keep running either way; only this view is blind.`, whose **Try again** reconnects on the spot rather than reloading. The line
stands under the view title, not inside the skeleton: that subtree is `aria-hidden`
decoration, and a focusable button placed in there would be tabbable while absent
from the accessibility tree. Clearing the line restores the skeleton when the
picture is still unknown. The count is
kept per stream and only a connection that comes up clears it, so a wake-up that
still cannot reach the server keeps saying offline. Failures are counted from the
stream errors themselves rather than from the scheduled retries: a stream the
browser is still retrying by itself never schedules one, and that is exactly the
shape of an unreachable server.

| Transition | Behaviour |
|---|---|
| `deploying` | New row prepended, tracked in memory. |
| `success` / `failed` / `rolled_back` / `rolled_back_unhealthy` (deploying row exists) | Existing row mutated in-place. |
| `success` / `failed` / `rolled_back` / `rolled_back_unhealthy` (no existing row) | New row created directly. |
| `skipped` | Dropped — never rendered (an unchanged stack carries no signal). |
| `held` | Dropped — never rendered. It recurs every reconcile tick while a change is [held](../../docs/user/configuration.md#held-changes); the failure row already says what happened, and the [Stacks view](#stacks-view) chip carries the standing hold. Live-only, never in the history. |
| `queued` / `blocked` | Pending row **keyed by stack**, sharing one lifecycle: a further `queued`/`blocked` for the same stack (another push while paused, or another reconcile tick while blocked) replaces it rather than stacking a duplicate. `queued` shows an `autosync paused …` cause line; `blocked` a `blocked by <dep>` one. Removed when the stack next deploys (a `deploying` event supersedes it) or when it leaves the pending set in a `queue` snapshot — together with its deploy detail when open, so a drained row never strands a panel. Both carry `has_diffs`, so the row expands the held-back diff. The cause's reason comes from the `queue` snapshot, which is not ordered against the deploy event — the cause re-renders when a snapshot lands, so the reason always appears once known. It embeds a stack name (repo-controlled in stack-discovery mode), so it — like every stack name in the page — renders as literal text, never as markup. **The tag yields before the stack name does**: it ellipsises as the row narrows and is dropped entirely below 1000 px, where it had nothing useful left to say. The name is the row's identity and the badge already carries the state, so the reason is the cheaper thing to lose — it stays in full in the [autosync drawer](#autosync). |
| `removed` | New row created directly (a removal is preceded by no `deploying` event), superseding the stack's pending row if it had one. Emitted once, on the first run that sees the stack gone, and carries the removing commit's changed files and diff like any other change. |
| `healed` / `heal_exhausted` | New row created directly (self-heal is not preceded by a `deploying` event); `heal_exhausted` carries an error, shown in its deploy detail. See [Self-heal](#self-heal). |

Besides `deploy` events, the stream carries named **state snapshots** — `autosync`, `queue`, `upcoming`, `hookrun`, `rolloutrun`, `health`, `healthwatch`, `stacks`, `app_links`, and (when peers are configured) `peers` — each replacing the prior snapshot of that name. A `stacks` snapshot equal to the one on screen is dropped, so it rebuilds no row and no open panel (every autosync change republishes it); only after a [retry](#stack-detail-panel) request is the next one applied either way. The initial value of each rides the connect baseline (above); the stream then carries live changes to it.

- **`upcoming`** `{ "upcoming": ["grafana", "loki"] }` — the stacks that will deploy *after* the one currently deploying, in deploy order. The backend hashes every stack once upfront (after the git sync) to know which will actually deploy this run, then publishes the shrinking list as each stack starts; an empty list is published when the run ends. Drives the [deploy line](#status-lines) and the [Run panel](#run-panel). Distinct from the autosync pending `queue` (deferred, paused stacks). `_nixos` is excluded — the rebuild has no per-stack deploying state.
- **`health`** `{ "stacks": { "gitea": { "status": "healthy", "services": [{ "name": "gitea", "state": "running", "health": "healthy" }] }, … } }` — the current runtime health of skipper-cd's own stacks, driving the [Stack health](#stack-health) pill. The backend reads every stack's containers in one batched `docker ps` + `docker inspect` (only while the UI is on **and** a client is subscribed), rolls each stack up to `healthy`/`unhealthy`/`starting`/`stopped`/`unknown`, and republishes the snapshot over SSE on its interval and after each deploy run (its initial value comes from the stream's connect baseline). `_nixos` carries no health (it is not a compose project). See [ADR-0027](../../docs/dev/adr/0027-live-stack-health-in-ui.md) and [ADR-0069](../../docs/dev/adr/0069-health-poll-batches-container-state.md). The snapshot replayed to a connecting client carries `"stale": true` when it is old enough to be refreshed right away (the poller idles while nobody watches); the refreshed one follows without the mark.
- **`stacks`** `{ "disabled": ["experiments"], "repo_web_url": "https://forge.example.com/owner/repo", "incidents_24h": [ { "stack": "nextcloud", "status": "rolled_back", "at": "…" } ], "roster": [ { "name": "traefik", "disabled": false, "last_status": "success", "last_at": "…", "last_commit": "a1b2c3d", "recent": [ { "status": "success", "at": "…", "commit": "a1b2c3d" }, … ], "last_incident": { "status": "rolled_back", "at": "…" }, "hooks": { "pre_deploy": ["docker exec traefik-restic backup"], "post_deploy": [] } }, … ] }` — stack-set facts that are not deploy events. `disabled` lists the names parked via `disabled: true` in stack-discovery mode (ADR-0034); it is empty/null when stacks are listed explicitly, and the UI reads `roster` instead. `roster` is the full inventory driving the [Stacks view](#stacks-view) — every declared stack with its last outcome (`last_status` empty = never deployed; disabled entries carry no outcome). A roster entry carries a `hooks` object with the stack's configured `pre_deploy` / `post_deploy` command lines (omitted when the stack declares none), driving the [hooks badge + panel](#deploy-hooks) with no extra fetch, and a `rollout` object with its rolled `services` list (omitted when the stack declares none), driving the [rollout badge + panel](#zero-downtime-rollout); `healed_7d` counts the self-heals of the last 7 days (omitted at 0), driving the row's heal note; `recent` (its last ≤ 10 terminal audit records, newest first) and `last_incident` drive the [outcome strip & last incident](#outcome-strip--last-incident), both omitted when empty. `incidents_24h` lists the bad terminal audit records (`failed`/`rolled_back`/`rolled_back_unhealthy`/`heal_exhausted`) of the last 24 h across all stacks (capped at 50, newest first); the UI renders nothing from it. `failing` names what fails now without a roster entry: a system phase or a stack its configuration leaves out (sorted, omitted when nothing fails), shown on the [Now view](#now-view). Unlike `incidents_24h` it does not age out. A change to it republishes `stacks`, also from a run that aborts. `repo_web_url` is the deploy repo's forge browse URL every [commit link](#commit-links) is built from — omitted when the host could derive none. Initial value in the stream's connect baseline, republished over SSE after every deploy run.
  The same state carries `update_notes`, one line per available update (`docs/dev/update-notes-spec.md`, "The summary"); the UI shows it as [what an update needs](#what-an-update-needs). While a model reads an update's notes its line has `state: "reading"` and `progress: [done, of]` (parts of the notes); the state is republished before each request and when the reading ends.
- **`hookrun`** `{ "stack": "paperless", "phase": "pre_deploy", "index": 1, "total": 2 }` — the hook a deploy is currently executing (ADR-0038), driving the [running-hook](#deploy-hooks) phase sub-label on the deploying row. Published by `runHooks` as each hook starts and cleared (empty payload) when the phase's hooks finish; only emitted with a UI sink, so headless deploys never compute it. Distinct from `upcoming` (which stacks come next) — this is the sub-step *within* the deploying stack.
- **`rolloutrun`** `{ "stack": "web", "service": "app", "index": 1, "total": 2 }` — the service a zero-downtime rollout is cutting over (ADR-0040), driving the [rolling](#rolling-service-live) sub-label on the deploying row. Published by `rollout` as each rolled service's cutover starts (after the in-place `up` of the stack's other services) and cleared (empty payload) when the cutovers end, pass or fail — before any git-restore rollback starts; only emitted with a UI sink, like `hookrun`.
- **`orphans`** `{ "orphans": [{ "project": "old", "class": "orphaned", "working_dir": "…", "repo_path": "stacks/old", "config_file": "…/docker-compose.yml", "volumes": ["old_data"], "containers": [{ "name": "old-app-1", "service": "app", "image": "nginx:1.25", "state": "running", "status": "Up 3 days", "ports": "0.0.0.0:80->80/tcp" }], "prunable": true }] }` — compose projects the discovered stack set no longer accounts for (ADR-0036), driving the [orphans group](#orphans). Initial value in the stream's connect baseline, republished over SSE on each health-poll tick while a UI client is subscribed; `[]` when none are found and `null` before the first detection.
- **`app_links`** `{ "stacks": { "media": ["media.example.com"], "auth": ["auth.example.com", "sso.example.com"] } }` — each stack's Traefik-routed hostname(s), discovered live from running containers' labels (ADR-0041), driving the [App-link icon](#stacks-view). A stack with none discovered is simply absent from the map. Initial value in the stream's connect baseline, republished over SSE on each health-poll tick while a UI client is subscribed, riding the same cadence as `health`/`orphans`.
- **`peers`** `{ "self": "host-a", "peers": [ { "name": "host-b", "url": "http://host-b:8001", "reachable": true, "stale": false, "last_seen": "…", "state": { "stacks": {…}, "health": {…}, "healthwatch": {…}, "app_links": {…} }, "deploys": [ /* audit records */ ] }, … ] }` — the merged multi-host read model (ADR-0048), present only when `peers:` is configured. `self` is the primary's own label; each peer carries its reachability + last-known curated state and recent deploys, tagged by host. Drives the [Multi-host](#multi-host-federated-ui) merged views. Republished on the health-poll cadence by the `peers-fanin` loop; the lean effective host set is also at `GET /api/peers`.
- **`healthwatch`** `{ "stacks": { "vaultwarden": { "vaultwarden": [{ "status": "unhealthy", "since": "2026-07-16T15:47:05Z", "commit": "a1b2c3d…", "deploy_correlated": true }, …] } } }` — the health watchdog's per-service status history (≤ 10 accepted phases per service, newest first), driving the [Status history](#stack-health) in the per-service panel. Only present when `health_watch` is configured; initial value in the stream's connect baseline, republished over SSE on every accepted change. `deploy_correlated` is derived by the backend from the attribution window — the UI never computes it. See [ADR-0031](../../docs/dev/adr/0031-notify-on-own-stack-health-change.md).

---

### Design tokens

`app.css` `:root` carries the design-system scales (`--fs-*`, `--lh-*`, `--track-eyebrow`, `--sp-*`, `--r-xs`/`--r-chip`/`--r-md`/`--r-sheet`/`--r-pill`, `--shadow-1..3`/`--shadow-danger`, `--dur-*`, `--ease-*`, `--z-*`), closed by the marker `/* == tokens end == */`. Shadows, z-index, durations and reduced motion are applied (S5), and so is the radius scale (S6): `--r-sheet` 12px for a drawer, `--r-md` 8px for a control, panel, notice or popover, `--r-chip` 5px for a chip or button inside a row or control, `--r-xs` 4px for the inside of a chip, `--r-pill` for a state token, badge, counter or switch track, `50%` for a dot; no `border-radius` in `app.css` is a px literal. The type scale is applied too (S7): every `font-size` is an `--fs-*` token (10 · 11 · 12 · 13 · 15 · 18px; nothing below 10px, mono meta 11px, secondary text 12px, row text, buttons and notices 13px, stack names and the brand 15px, the panel name and a close `×` 18px), weights are 400/500/600 (`b`/`strong` render 600, no synthetic 700), uppercase labels track `--track-eyebrow` and names `-0.01em`, and line heights are `--lh-tight` (badges, titles, counters) or `--lh-body` (running text, logs, diffs), with `1` only for a glyph box. The spacing scale is applied too (S8): every `gap`, `padding` and `margin` is an `--sp-*` token (2 · 4 · 6 · 8 · 12 · 16 · 20 · 28px; 1/3 → 2, 5 → 4, 7 → 6, 9/10 → 8, 14 → 12, 18 → 16, 24 → 20, 28+ → 28), a deploy row pads `--sp-5 --sp-7` (12px 20px) on desktop and `--sp-4 --sp-5` (8px 12px) on a phone, a Stacks row `--sp-4 --sp-7` in the table and `--sp-4 --sp-5` in the two-line list, an indent that must line up with a sibling (the host-chip offset, the search buttons' room) is a `calc()` of tokens, a negative offset stays a literal, and dimming opacities are one of 0.3 · 0.5 · 0.62 · 0.72; the grid columns (`--row-cols`) stay in px. `make ui-tokens` (`scripts/check-ui-tokens.sh`) lists the literals after the marker that should be tokens and checks that the token names in `:root` and in `docs/dev/ui-design-concept.md` match; it is blocking (CI job `ui-tokens`, S12): a hit, or a `scripts/ui-tokens.allow` over 10 justified lines, exits 1, and `--self-test` proves each pattern and the exit codes against fixtures. A state colour used as text is its `-text` variant; ESLint also rejects `...` in a string and native `confirm`/`alert`/`prompt`.

**Eyebrow, host chip, icon registry (S11).** `.eyebrow` is the one small mono heading (10px · weight 500 · `--track-eyebrow` · uppercase · muted): the drawer titles (`--text-primary` inside `.drawer-head`), the facts keys, the options-menu palette label, the rollout/hooks panel labels and the orphan fact keys. `.eyebrow[data-rule]` adds the flex row with the trailing rule and its margins (drawer sections). The host chip is `.host-chip[data-size]` with one colour mix (text 30% slot, fill 18% slot): `inline` is the monogram of a deploy row and a detail head (a button, shown when peers are configured), `tag` is the pill with a dot and the full name on a Stacks row, on the Now page and in the Hosts drawer (not a button) (`hostChipHTML` / `hostTagHTML` in `app-render.js`). Icons come from the registry `ICONS` in `app-helpers.js` through `iconHTML(name, cls)`: 24×24 viewBox, `stroke="currentColor"` width 2, round caps and joins, `aria-hidden`; names are `<group>-<meaning>` (`status-*`, `action-*`, `meta-*`, `notice-*`, `health-*`, `run-*`). A context sets the size and may override the stroke in CSS (the diff chevron and the host checkbox tick). An ESLint rule rejects `<svg` in any `app-*.js` but the registry; the static SVGs in `index.html` stay static.

### Empty and loading states

One component, `emptyHTML(kind, text, sub, action)` (`app-render.js`; the words live in `EMPTY_STATES` in `app-helpers.js`): `<div class="empty" data-kind="none|filtered|loading">` with a sans main line (`.empty-main`), an optional muted sub-line saying where content comes from (`.empty-sub`) and, in the filtered kind, a link button (`data-empty-action`): **Clear filters**, **Show all** in Deploys under an [answer chip](#answer-filter), **Show all stacks** in the [Stacks view](#stacks-view), or **Show everything** in the [Logs view](#quick-filters). Only a quoted filter value is set in mono (`.empty-q`). A main line ends in a full stop, except the heading-like `The list is empty`, `Nothing in this filter` and `No push yet`. Activity's [`Pushes`](#activity-pushes) list without an entry reads `No push yet` / `Every push to the deploy repo appears here with one answer: is it live?`, on the page placeholder before any deploy and in the list's place otherwise; a filter without match reads `Nothing in this filter` with **Show all** there too, which also clears the search. Loading shows the skeleton in both modes. The Stacks view and the Autosync drawer's stack list say `The list is empty` / `Every stack skipper finds in your deploy repo appears here, on every host, healthy or not.`; before the first `stacks` snapshot the Stacks view says `Loading the state of your stacks…`. The loading kind shows a spinner and its line ends in `…` ("Loading history…", "Awaiting log output…"); a loading state never reads as an empty one. The filtered line of a Deploys search with the `All` chip is built by `filterEmptyText`: "Nothing matches “zzz”."; under another chip it is `EMPTY_STATES.deploysNoMatch`. The Stacks one is built by `rosterNoMatch`: "No stack matches.". The Logs pane is the exception: its line is the fixed `EMPTY_STATES.logNoMatch`, "No line matches.", as its chips and search field already show the filter. Where it appears: Deploys (page placeholder, filter), Stacks (set, filter), the Autosync drawer (queue, stack list), the history and containers panels, the Logs pane, the Run panel ("Nothing deploying."). The static slots in `index.html` carry the same markup as `emptyHTML` (a unit test compares them).

### Buttons

One component, `.btn` (`app.css`; `btnHTML(label, {variant, tone, size, icon, iconOnly, attrs, extra, href})` in `app-render.js` for rendered markup, the same classes in `index.html`), and one dismiss, `.btn.dismiss`. Variants ride attributes, never a parallel class:

- **`data-variant`** — `secondary` (default: bordered, base fill; panel actions, Open rollback, Logs), `primary` (accent fill, crust text; the update banner's **Reload** only — at most one per surface), `ghost` (no frame until hover; **Show in …**, the panel close, the log tools).
- **`data-tone="warn"`** — amber text and border: **Retry** (held verdict, load error). Retry is never red or primary.
- **`data-size="sm"`** — a dense cluster button (log-panel tools, history fold toggles): smaller, mono label, a 24px `::after` hit area; icon-only it is a 26px square.
- **States** — hover lifts text and border; `aria-pressed="true"` (an open pane, an engaged log tool) takes the accent fill; `disabled` dims to 0.62; `aria-busy="true"` swaps the icon for a spinner while the label reads the progress form ("Retrying…").
- **Dismiss** (`.btn.dismiss`) — the bare `×` (18px in a 28px box) top right of a drawer, notice and the update banner; `aria-label` is **Dismiss** for a notice and **Close** for a surface. The detail panel's close stays a labelled panel action.
- **Focus** — the global `:focus-visible` ring (2px `--accent`) is the only focus style; no button rule sets an outline.
- **Touch** — one `pointer: coarse` rule lifts every button without `data-size="sm"` to 44×44px.

### Notices

One component, `.notice[data-tone]` (`app.css`; `noticeHTML(text, {tone, action, dismiss, testid, attrs})` in `app-render.js` for rendered markup, the same markup in `index.html`): **icon · text · [action] · [×]** — a `.notice-ico` glyph in the tone's `-text` colour, the sentence (`.notice-text`, sans), at most one [button](#buttons) and the [dismiss](#buttons) `×` (`aria-label="Dismiss"`). The tone is one `data-tone` read through one map (`--nt`, `--nt-text`, `--nt-dim`): `info` (accent; update, theme), `warn` (amber; load errors, the stale-host notice), `ok`, `danger`. A notice never carries `role`.

- **Global** — the notice bar (`#notice-bar`, `data-testid="notice-bar"`, `role="status"`) under the header holds the update, [what's new](#whats-new) and theme notices as full-width strips. **At most one shows**, by priority **Update > What's new > Theme** (`activeNotice` in `app-helpers.js`); the next one due shows after a dismiss, and `body[data-notice-active]` names the shown one (`none` when the bar is empty, already in the served markup). It sits in the page flow.
- **Line** (`data-place="line"`) — the [status lines](#status-lines), opaque and shadowed because they lie over the page.
- **Local** — a framed box inside a view or panel: the [load-error notice](#failed-detail-fetches) with its warn **Retry**, the offline stream notice, the [stale-host notice](#multi-host-federated-ui). It is no live region; its text goes through the announcer. The [pause banner](#pause-all-and-resume-all) is a strip of its own under the global bar and is its own live region.

### What's new

After an update of this skipper the notice bar shows one info line, `skipper-cd v<version> is installed.`, with **What’s new** (`whatsnew-open`) and `×` (`whatsnew-close`). When it is due, what is stored and why: [`docs/dev/whatsnew-spec.md`](../../docs/dev/whatsnew-spec.md). `app-whatsnew.js` (`App.whatsnew`), `whatsNewView` in `app-render.js`.

- **No jump** — `app-prepaint.js` sets `html[data-whatsnew-due]` before the first paint and the line stands from the first frame; `App.whatsnew.init` hands it to the notice bar and removes the attribute. It takes no focus and lies in the page flow, above the [pause banner](#pause-all-and-resume-all).
- **Closing** — `×` or Escape. Escape reaches it last: not while a pop-out or the app addresses (`app-link-pop`) are open, while something lies over the line, from a text field, or when the press closes a detail or an embedded log. Focus inside the line moves to More; focus elsewhere stays.
- **The list** (`whatsnew-dialog`, a `.confirm` dialog with `data-kind="difference"`: 680 px wide, a sheet from the bottom up to 700 px) — title `What’s new in v<version>` for one version, else `What’s new in skipper-cd` with `Since your last visit, newest version first` and one heading per version. A point is its bold title, its sentence and `Where: <place>`. **Show everything** (`whatsnew-all`) turns it into the full list (`Newest version first`), which is also what More opens; without any release, `This build has no release text.`
- **Foot** — **Release notes** opens the GitHub releases in a new tab; **Close**.
- **Loading** — `Loading what’s new…`; a failure is a warn notice `Couldn’t load what’s new.` with **Try again**, and the line stays until the list was shown.
- **Focus** — to the title on open and on **Show everything**; on close to More, or to **What’s new** while the line still stands. Escape, `×`, **Close** and the backdrop close it.
- **API** — `GET /api/whatsnew?seen=<version>`: `{"releases": […], "seen": "<version to store>", "history": […]}`; a release is `{"version", "points": [{"title", "text", "place"}]}`. `releases` is the notice, `history` the full list.

### Tooltips

A `title` repeats what is visible or in `aria-label` (comfort for a pointer), or it is **load-bearing** and also rides the touch [tap-tip](#layout) (`data-taptip`), since touch shows no `title`. Renderers write titles only through `titleAttr(text)` (a repeat) or `tapTipAttr(text)` (load-bearing); ESLint rejects a raw `title="` string in `app-*.js`. Classification:

| Element | Class | Why |
|---|---|---|
| Header controls, view buttons, More rows, log tools, detail head actions, panel close | repeat | `aria-label` or the visible label carries it (the visible word or row name) |
| Deploy and roster time cells, commit time, audit time, last incident | repeat | the Exact times switch shows the other form |
| Cause line, version and change chips, `+N` counters, held chip, outcome strip, health strip segments, fold lines, roster name, panel name, commit links | repeat | the [detail panel](#expandable-panels) or a tab shows it in full |
| Stack prefix in a log line, hook/rollout badges, app links, host link and reachability dot, the Stacks row's heal count tag | repeat | the visible label, the panel or the host row's `aria-label` carries it |
| Host chip, logo (build identity), container-log buttons, hook-log button, autosync switches | tap-tip | the only place the text is visible on a narrow or touch screen |
| Update-check note, health fold criterion, on-demand service, repeat note, audit error, log-line date | tap-tip | the explanation or the full text exists nowhere else |
| Orphan container state dot, its image, an orphan's directory | tap-tip | the dot's state is only colour (it also carries `role="img"` + `aria-label`), the others are ellipsised |

## Autosync

Controls whether detected changes deploy automatically, per stack and globally. Paused stacks queue their changes and deploy them when sync resumes. Behaviour, semantics and the API contract are specified in [`docs/dev/autosync-spec.md`](../../docs/dev/autosync-spec.md); this section covers only the UI surface.

**Where it opens** — the Autosync row in [More](#more) shows the global state and the number waiting, and opens the drawer; More itself carries the pending count pill. Both reflect server state (the `autosync`/`queue` SSE events), never `localStorage`.

**Autosync drawer** — an on-demand panel anchored under the header, opened from that row. Default hidden; a registered [pop-out surface](#header-pop-outs). Updated in real time from the `autosync` and `queue` SSE events, and painted from `GET /api/autosync` + `GET /api/queue` when opened. Contents, top to bottom:

- **Global autosync** — a switch (the More row mirrors its state). Toggling posts `POST /api/autosync {scope:"global", enabled}`, after [asking first](#pause-all-and-resume-all) where that section says so.
- **Queued (N) · drains in this order** — the pending stacks in **deploy order** (`_nixos` first, then `skipper.yml` order), each row: position number, stack name, a `reason` chip (`global` / `stack`), changed-file count, and how long it has waited. When nothing is queued it shows the [empty state](#empty-and-loading-states) "Nothing queued.".
- **All stacks** — one switch per managed stack with its current state, in the server's order, scrolling inside the drawer. Toggling posts `POST /api/autosync {scope:"stack", stack, enabled}`. The switch reflects `effective`.

#### Pause and resume one stack

**Turning a stack's switch off** is sent at once. Once the server has taken it, the [toast](#toast) reads `<stack> is paused. Pushes for it wait.` with the action `Undo`, which switches the stack on again without asking, also when a change arrived in the meantime.

**Turning it on** is sent at once when no change waits for the stack. A change waits when the `queue` state lists the stack or its roster entry's `pending_change.kind` is `paused` or `waiting`, because the `stacks` state can arrive first. Before the first `queue` state, a resume that nothing yet names as waiting is held and runs when that state arrives. Otherwise it [asks](#confirm-dialog): title `Resume <stack>?`, lead `Its waiting change (commit <sha7>, <service> <old> → <new>) deploys at once.`, button `Resume and deploy`, and these points. The commit and the versions come from the roster entry's `pending_change`, the versions from its first image change; a part that is missing is left out, and with neither the lead is `Its waiting change deploys at once.` A version is the image's tag, else its short digest; `none` for a service that is new or removed; the full references when both sides would read the same.

- the hook point and the rollback point of [Retry once](#stack-detail-panel), from the stack's roster entry (both left out without one);
- `It also replaces what was changed on the host.`, only with a deviation; `It also replaces what was changed on the host; some changes stay until their container is recreated.` when only some items [stay](#differences-that-stay), no point when all do;
- `It cannot be undone from here. To go back, revert the commit in Git.`

The stack panel's [head](#stack-detail-panel) runs both flows too. Cancelling leaves the switch off and returns focus to More, or to the head's button when it asked. Every successful resume, asked or not, shows the toast `<stack> deploys by itself again.`, which also replaces a paused toast still on screen.

A write that the server refuses, or that never reaches it, shows the toast `Autosync for <stack> could not be changed. Try again.`

#### Pause all and resume all

`<host>` is this instance's host name; without a peer, ` on <host>` is left out of every text here. The [confirm dialog](#confirm-dialog) closes the drawer, and cancelling returns focus to More (or to the banner button it was opened from). Nothing is written before the confirm button.

**Stacks with a switch of their own.** A stack switched on by itself deploys while global autosync is off, and one switched off by itself stays paused when it goes on. The session override wins over the config: `<own>` counts the stacks that are overridden to on, or not overridden and `autosync: true` in the config.

**Turning the global switch off** asks: title `Pause all deploys on <host>?`, lead `Autosync goes off for every stack on <host>.`, button `Pause all`, and these points:

- `Pushes are still received and collected, but nothing deploys.` — with `<own>` above 0: `Pushes are still received and collected. Only stacks that are switched on by themselves (<own>) still deploy.`
- `A deploy that is running right now still finishes.`
- `A banner stays on every page until you resume. The pause ends by itself when skipper restarts.`

**Turning it on** (switch or banner) is sent at once when no waiting change would deploy; before the first `queue` state it is held in the same way as for one stack. Otherwise it asks: title `Resume all deploys on <host>?`, lead `Autosync goes on again for every stack that is not paused by itself.`, button `Resume and deploy`, and these points:

- `1 waiting change deploys at once: <stack>.` or `<n> waiting changes deploy at once: <a>, <b>, <c>.`, more than five names ending with ` and <k> more`.
- `It cannot be undone from here. To go back, revert the commit in Git.`

The named stacks are those with a [waiting change](#pause-and-resume-one-stack), the queue's first in queue order and then those only the roster names, that the autosync snapshot does not show as paused by their own config or override. The queue item's `reason` is not used: it dates from the last deploy run and reads `stack` for an override that a global pause has since [collapsed](../../docs/dev/autosync-spec.md#override-collapse).

**Pause banner** (`data-testid="pause-banner"`) — a warn [notice](#notices) strip under the notice bar, outside its one-at-a-time rule, on every view while the snapshot says `global: false`; hidden before the first snapshot, and it keeps the last known state while the stream is offline. It pushes the page down and covers nothing. Text: `Autosync is paused on <host>. Pushes are collected, nothing deploys.`, or for a pause from the config (`global_config: false`, not overridden) `Autosync is off in the config on <host>. Pushes are collected, nothing deploys.` With `<own>` above 0, `nothing deploys` reads `only stacks switched on by themselves deploy`. Its button `Resume…` (`data-testid="pause-banner-resume"`, at least 44 px high on a phone) does what turning the switch on does.

**Per-stack switch is an exception, not a pin.** A per-stack UI override is held only while it differs from what the stack would inherit; toggling a stack back to its inherited value clears the override (the "return to global" gesture) and toggling the global switch collapses any per-stack override that now matches the baseline. So the global switch behaves as a true master and a UI pause does not survive a global off→on cycle. Full semantics: [`docs/dev/autosync-spec.md`](../../docs/dev/autosync-spec.md#override-collapse) / [ADR-0019](../../docs/dev/adr/0019-autosync-ui-overrides-collapse-to-inherit.md).

**Enable triggers a drain; disable does not.** Enabling sync (global or a stack) triggers a deploy run that drains the queue; disabling only updates state. Switches use the same track/thumb geometry as the header `.filter-toggle`.

**A switch never acts on state the drawer does not have.** The drawer's markup carries optimistic defaults (global "on"), which is what the user sees between page load and the first `autosync` snapshot. Until that snapshot lands the drawer is marked `data-ready="false"` and the global switch is `aria-disabled` with `pointer-events: none` — so an early click **waits** for the real state instead of hitting a control that could not compute the opposite value and silently posted nothing. `data-ready` flips to `"true"` with the first snapshot and stays there.

**A redraw never takes a press away.** The queued and all-stacks lists are patched in place while their rows and order are unchanged, and rebuilt only when the row set or its order changes. While a press is held on a stack's switch, the drawer's content (global row, lists, summary line) stands still; the redraw runs once the press has ended, with the newest state. The press therefore acts once, on the stack and the state it began on. The header row and the pause banner are not held.

- **Mouse** — a press ends with its click. Ending outside the switch, or on another one, does nothing.
- **Touch** — the switch acts when the finger lifts from it, not on the browser's later `click`, which could find another row in its place. A finger that moved at most 15 px counts as still on the switch, and how long it rested does not matter. Ending elsewhere does nothing. A touch that starts within 150 ms of the drawer's last scroll event only stops the scroll and does nothing.
- **Cancelled** — a scroll, the context menu, a second finger, the window losing the focus or the next press (when the end of the first never arrived) ends the hold without acting.
- **Keyboard** — `Enter` and `Space` act on key down, and a held key acts once, on the global switch too. A rebuild keeps the focus on the stack's switch; when its queue row is gone the focus goes to its row under All stacks, and without that to the global switch.

**The drawer says when its geometry has settled.** The open/close animation transitions `max-height` with `overflow-y: auto`, so while it runs a transient scrollbar can re-wrap text and move the right-aligned switches. `data-settled` is set to `"false"` whenever the drawer is toggled and flips to `"true"` on the open transition's `transitionend`; under reduced motion there is no transition, so opening sets `"true"` at once. A caller (the e2e suite's `openAutosync` and `openHostsDrawer`) waits for it instead of clicking into moving geometry. A click that does land astray is recorded on `window.__uiNotes` with its geometry (pointer position, the target switch's box, `document.fonts.status`), and the fonts' own arrival is timestamped as `fonts: settled`, so a missed toggle names the layout shift that ate it.

**Diagnostics survive the console.** Anything the UI reports about its own
failures goes through `uiNote`, which logs to the console *and* keeps a bounded
copy (50 entries) on `window.__uiNotes`. The console alone is collected by
nothing, so a CI failure would otherwise arrive without the reason the UI
already knew; the e2e harness attaches the buffer when a test fails.

**A refused write is announced, not hidden.** A toggle that the server refuses — or that never reaches it — leaves the switch showing *server* state, shows the [failure toast](#pause-and-resume-one-stack) for a stack switch, and reports the reason on the browser console (`autosync: toggle refused for …` / `… did not reach the server`). Painting the attempted value would claim a write that did not happen; saying nothing at all is indistinguishable from a dead control, which is exactly the ambiguity that cost time chasing a flake. Mask UAM covers both paths.

**A switch never snaps back.** Autosync state reaches the UI over two channels — the toggle's own `POST` response and the `autosync` SSE event the same change broadcasts — and they can overtake each other. The UI applies a snapshot only when its `version` is not below the one already applied, so a late payload is dropped instead of repainting the state before the last change (two quick toggles of the same switch are exactly that window). The version is re-baselined on every reconnect, since it restarts with the server. A drop is announced on the browser console, since it is by design invisible in the interface. See [`docs/dev/autosync-spec.md`](../../docs/dev/autosync-spec.md#snapshot-ordering).

---

## Run panel

A read-only panel listing the **current deploy run** in deploy order, opened by **See the run** on the [deploy line](#status-lines). It closes when the run ends; the focus, if it was in the panel or on the line, then goes to the active tab, because the button is gone. Styled like the [Autosync drawer](#autosync) — same glass shell, anchored under the header, and joins the [shared surface exclusivity](#header-pop-outs). Painted from the in-memory deploying rows plus the `upcoming` snapshot; no dedicated endpoint.

- **Header** — title `This deploy run`; sub-line `<b>stack</b> deploying · N more this run` (or `· last in this run`, or `Nothing deploying.`).
- **Rows** — the active deploy first, a pulsing **ship badge** and `deploying now` (accent-tinted row); then the upcoming stacks, each a **position number** badge and `next` / `then`. Accent-tinted (active run) rather than the queue's amber. No switches — unlike the autosync drawer, this panel does not act on anything.

---

## Autosync & queue API

`GET /api/autosync`, `POST /api/autosync`, `GET /api/queue`, and the `autosync` / `queue` SSE events on `/api/events` are specified in [`docs/dev/autosync-spec.md`](../../docs/dev/autosync-spec.md). The `POST` shares the trust level of the other endpoints (unauthenticated at the process; edge auth in front).

`POST /api/stacks/{stack}/retry` asks for one more attempt at a [held](../../docs/user/configuration.md#held-changes) change and starts a run (ADR-0062); a run that ends before it reaches the stack uses the request up. It answers `202` with `{"stack": "<name>"}`, or `409` with a plain-text reason when the stack has nothing held (`stack <name>: no held change to retry`) or its autosync is paused (`stack <name>: autosync is paused; resume it, then retry`). The button stays on a paused stack; its `retry-msg` shows that reason. It is same-origin guarded like the autosync `POST`.

---

## Log view

Styled as one big [container-log panel](#container-logs) (`clog-panel`) — the same search/body/footer chrome as the `docker compose logs` popup in the Deploys/Stacks views, just page-sized — rather than a plain pane with its controls tucked behind the view buttons. It carries **no title bar** (`clog-head`): the view switch already names the view, so the row would spend vertical space on a label and nothing else; the [quick-filter row](#quick-filters) is the panel's only chrome. Shows all skipper-cd log output **chronologically: the newest line is at the bottom**, like `journalctl -f` and like the container-log panel this view borrows its chrome from. There is no sort toggle. Each line: muted timestamp, level badge, optional stack prefix, message, then dim `key=value` attrs.

The [quick-filter row](#quick-filters) (`clog-quick`) is that chrome: a **live/pause** pill (`clog-live`; pause freezes the pane without dropping anything — lines keep landing in the client-side buffer below and a click on live re-renders the window to catch up in one go) at its left, the filter chips in the middle, and the pane tools — **wrap** and **fullscreen** — at its right, after the hit count. The row wraps on a narrow screen rather than dropping a control. Unlike the container-log panel there is no backlog-size (`clog-tail`) selector — `/api/logs` always replays its own backlog, the same reason the hook-log skipper mode hides it (see [Container logs](#container-logs)). These controls are **not** in [More](#more), since every control already lives in the panel.

**Search** is the panel's own tool (`log-search`), at every width. It reveals a filter bar (also seeded by type-to-search) — non-matching lines are hidden, matches highlighted, and a hit count shown; clicking it again closes it and clears the query. Wrap soft-wraps long lines. **Fullscreen** fills the whole viewport, **header included** — the header strip is exactly what it exists to reclaim, so it is not the way back out; the panel's own fullscreen tool (still on screen, in the filter row) and `Esc` are. It is an extra step, not the way to get the width: the view is already edge-to-edge without it (below). Fullscreen also **ends with the view**: switching to Deploys or Stacks drops it, so a viewport-filling overlay is never left over the view the viewer asked for.

**Fitting the display.** The view is **edge-to-edge**: `main` drops its centred 1180 px column, its padding and its margins here, and the panel drops its own frame (no side/bottom border, no radius) — a log line is the widest thing the UI renders, and margin around it is screen the viewer paid for. The pane takes the 12 px type size fullscreen uses. Vertically the view is a flex column and the panel gets whatever is left, so nothing is sized against a constant (the [notice bar](#notices) sits above it and just works).

`main` also carries an explicit `width: 100%`: its base rule's `auto` side margins are auto margins in this column's *cross* axis, which suppress the flex stretch and leave the column shrink-to-fit — i.e. no narrower than its min-content, and one pre-formatted inline-diff line is wider than a tablet. That is what used to hang the panel off the right edge of the screen. A line that does not fit scrolls inside the diff block itself; the page column never exceeds the viewport ([Maske AR](../../docs/dev/e2e-tests.md)).

Timestamps show the time of day; lines from another day get a date prefix, and the full `toLocaleString()` timestamp is always in the tooltip.

### Narrated lines

A message skipper's console narrates ([`internal/prettylog`](../prettylog/render.go), ADR-0042) is narrated here too, so the two surfaces read alike: `✓ nextcloud deployed` rather than `INFO deploy complete stack=nextcloud event_id=412`. A narrated line drops the level badge for a **status glyph** (`data-testid="log-glyph"`, fixed width so lines stay aligned) carrying the outcome's colour — `▸` deploying, `✓` success, `✗` failure, `↺` rollback, `⟲` self-heal, `▪` no-op, `⇢` lifecycle, `↳` a step under the line above — then the stack, the narrated text, and any trailing detail dimmed.

Two consequences worth stating:

- The **run summary** lists only non-zero outcomes (`run complete · 1 deployed · 29 skipped`, or `· no changes`) and takes its glyph and colour from the worst one present, so a failed run reads as failed before the counts are read. The raw record's six `=0` counters never reach the pane.
- A message with **no narrative falls back** to the level badge + message + attrs blob, complete. The narrative table duplicates the message strings from `internal/deploy` by hand — the same rule prettylog's anchor table documents, so a display layer cannot influence the core's log wording. A message that drifts stops matching and renders raw; it is never dropped.

The `[stack]` prefix stays a filter control on narrated lines (see [Quick filters](#quick-filters)) — but only when the line has a real `stack` attr. A synthesised label (`peer argoneon`) is rendered plain, since filtering to it could only ever match nothing.

The glyph is `aria-hidden`: it is a second reading of what the line already says in words (`failed`, `deployed`, `29 skipped`), so announcing it would only repeat them. The one thing it carries alone is severity — a narrated failure reads as "failed" rather than "ERROR".

**Inline diffs.** A `file changed` line carries the changed file's diff on the record, and the pane renders it as a block beneath the line (`data-testid="log-diff"`) in the diff panel's own line classes, so one diff looks the same wherever it is shown. Because the block is part of the line, the [in-log search](#log-view) matches diff content too — searching for an image tag finds the line that changed it. The console prints the same block for the same reason. The content arrives already clamped by the capture layer (`internal/logbuf` keeps ~40 lines and appends `… (N lines omitted)`), which is what keeps the sliding window, auto-scroll and the [new-lines pill](#auto-scroll-and-arriving-lines) workable; the full diff stays one click away on the deploy's own [diff pill](#log-view).

Level colours: `ERROR` → red, `WARN` → yellow, `DEBUG` → muted, `INFO` → secondary text. Lines with a `stack` attr (the deploy lifecycle: `deploying stack`, `deploy complete`, failures) render it as an accent-coloured `[gitea]`-style prefix and omit it from the trailing attrs, so what was deployed when is scannable. Child-process lines (attrs contain `cmd` and `stream`) render a muted `[docker]`-style command prefix instead of a level badge and the message in primary text; child output carries no stack attribution (known limitation — the runner does not know which stack it runs for). **Exception: deploy-hook output** — `runHooks` knows the stack, so hook child-lines additionally carry `stack` + `hook` attrs and render with the `[stack]` prefix + a hook marker, making a running hook's output filterable by stack (see [Deploy hooks](#deploy-hooks)).

`deploy complete` lines carry the deploy event's ID as an `event_id` attr (logged only when an event sink is configured, i.e. `ui_enabled`). The log view renders it as a **diff pill** instead of a plain attr: clicking fetches the deploy's diff from `GET /api/events/{id}/diffs` and inserts the same collapsible diff panel the deploy detail uses directly below the line (click again to close; a notice appears when no diff was recorded, e.g. the event fell out of the bounded history).

### Folded repeats

A run of identical lines is shown as one line with a count. Two lines are identical when level, message, stack and attributes are equal; time and id are ignored. Only neighbours fold (A, B, A stays three lines), and an [outcome line](#narrated-lines) never folds, also not with its twin.

The folded line renders like the newest of its run and ends in a note, `×<count>, same line folded` (`.repeat-note`, `data-testid="log-fold"`), whose title reads `<count> identical lines between <first time> and <last time>` (full timestamps). The note never shrinks; on a phone, after the full-width attrs, it sits on its own row with their indent. The line carries `data-count`.

Folding applies to what the [quick filters](#quick-filters) and the pause let through: a line a filter hides stays its own hidden line and does not end a run, so a filter change renders the window again, counting only the lines still buffered: a row grown live past the buffer then shows a lower count and a later first time. Open diff panels and a focused `[stack]` prefix survive that render, and a paused pane stays as it was when paused, or when the view was last re-entered. A repeat arriving live updates the last shown line in place instead of adding one. The search works on what is shown and never changes a fold; its hit count counts shown lines. The window's size counts shown rows, a folded run as one, while the filter's `<shown> of <all>` counts log lines. The [new-lines pill](#auto-scroll-and-arriving-lines) counts arriving lines, folded or not. The hook log of a [container panel](#container-logs) does not fold.

### Quick filters

A chip row (`clog-quick`, `data-testid="log-quick-bar"`) — the panel's [only chrome row](#log-view) — narrows what the pane shows, without a round trip and without a config change — the backend logs at a fixed level, so **this is the only verbosity control there is**. Three independent axes:

- **Severity** (`data-testid="log-sev-*"`) — `Problems` (`log-sev-WARN`) / `Errors` (`log-sev-ERROR`) / `Everything` (`log-sev-ALL`), in that order, exactly one active. `Problems` and `Errors` are **thresholds**: each shows its level **and worse** (`Problems` = warnings and errors). They started as exact matches — "the chip label and what lands on screen say the same thing" — but exact-match plus persistence proved a trap on 2026-08-05: a sticky `Errors` chip showed a failing deploy's ERROR lines and hid the WARN-level line saying the stack had been *rolled back* — the outcome, filtered out by the control meant to surface problems. A threshold keeps the promise a severity filter actually makes ("at least this bad") and can never hide a worse line behind a milder one. Additionally, **narrated [outcome lines](#narrated-lines) classify by their outcome, not their record's level**: a `failed` / `rolled_back` / `rolled_back_unhealthy` / `heal_exhausted` outcome line — and a run summary whose worst outcome is one of them — counts as `Errors`-tier on this axis, whatever level the core logged it at. That is a display-layer classification (`app-helpers.js`), so the core packages' log levels stay untouched — the same boundary the narrative table itself keeps. `Everything` is the only severity chip that shows child-process output, which carries no level of its own. The active chip carries its own severity hue (amber, red) rather than the shared accent, so a deliberately narrowed pane reads as narrowed rather than as broken.
- **Kind** (`data-testid="log-kind-*"`) — `Deploys` (the deploy lifecycle) and `Command output` (child-process output from docker/git/nixos-rebuild), independent toggles; neither selected means no restriction. The deploy-lifecycle message set lives in `app-helpers.js` (`LOG_DEPLOY_MESSAGES`), duplicated from `internal/deploy` by hand for the same reason [`internal/prettylog`](../prettylog/render.go) duplicates its anchor table: a display-layer concern must not gain influence over the core packages' log wording. A message that drifts stops matching the filter; it is never hidden from the unfiltered view.
- **Stack** — added by clicking a line's `[stack]` prefix (which is a `role="button"` control in this view), removed via the chip's `×` or by clicking the prefix again. Several stacks can be selected at once.

The row is **always shown**: the filter state persists, and a narrowed pane that hides its own filter reads as an empty log. While any axis narrows, a `N of M` count sits at the row's end, so it shows on the default too.

**Default.** A browser that never chose a filter opens on `Problems`, no kind and no stack chip. The default is not written to the storage; a stored choice always wins, also a stored `Everything`.

**Nothing matches.** When the filters or the search leave no line on screen while the buffer holds lines, the pane shows the filtered [empty state](#empty-and-loading-states) `No line matches.` with the action `Show everything` (`data-testid="log-show-all"`, beside the lines). It selects `Everything`, clears the kind chips, the stack chips and the search, stores that and moves the focus to the `Everything` chip. With an empty buffer the loading state stays. The hook log of a [container panel](#container-logs) ignores the quick filters.

The whole state is persisted in `localStorage` (`logQuickFilters`), so it survives a reload and a PWA relaunch. A stored value that cannot be trusted falls back to the default (`parseLogFilters`): wholly when it is unparseable or no object, and per axis for an unknown severity or kind. Quick filters and the [in-log search](#log-view) narrow **independently**: a line stays hidden while either excludes it (`.log-out` vs `.clog-out`), and the search's hit count only counts lines the quick filters let through.

### Auto-scroll and arriving lines

A live log follows the newest line, at the **bottom**, for as long as the reader is at the end; there is no follow switch, only [Pause](#quick-filters). The pane is *at the end* when its scroll position is within 40 px of the bottom, read when a line arrives (before it is appended): at the end it scrolls to the newest line, further up the viewport stays where it is. The jump is immediate, never smooth.

Lines that arrive while the reader is further up *and survive the quick filters* are counted into a **`↓ N new lines` pill** (`↓ 1 new line` for one; `data-testid="log-newpill"`) floating over the pane's lower edge. Tapping it jumps to the end, so the pane follows again; scrolling to the end by hand does the same and hides the pill. It counts only visible-if-shown lines — offering to jump to arrivals the pane would not display is worse than staying quiet.

A reader at the end stays there when a quick filter, the [in-log search](#log-view) or **wrap** re-lays out the pane, and when the pane is resized (window resize, rotation), where the position from before the resize counts; further up, none of them jumps to the end. Opening the view, going live after a pause and leaving full screen start at the end.

Received lines are held in a bounded client-side buffer (2000 entries, oldest dropped on overflow) and the pane renders a sliding window of it. Narrated terminal **outcome lines are exempt from buffer eviction**: the lines that say how a deploy ended (`✓ deployed`, `✗ failed`, `↺ rolled back`, `self-heal exhausted`, and a run summary whose counts contain a real outcome — a no-op reconcile's `run complete` is routine, not pinned) are held in a small separate pinned set (last 50) that overflow never touches and are merged back into chronological position when the window renders — so a busy run's child-process burst can never push the one line that names the outcome out of the pane before it was read. The server-side ring keeps the same exemption (see [Log API](#log-api)), so a reload replays them too. The window starts at **500 shown rows** (the newest 500 the [quick filters](#quick-filters) let through, [a folded run as one](#folded-repeats), with the filtered-out lines between them, so a warning stays on screen behind any burst of routine lines; never more rows than the two buffers hold) and grows by up to **500** each time the user scrolls to the older (top) edge; a scroll that reveals older lines preserves the reading position and leaves the rendered lines in place. Live lines are appended at the bottom, and the rendered window is trimmed back to its size from the older (top) edge — trimmed entries stay in the buffer, so scrolling back reveals them again. An active in-log search re-applies to freshly rendered lines. The `EventSource` for `/api/logs` is created lazily on first activation of the view and kept open afterwards; while the view is hidden, lines are buffered and the pane is rebuilt from the buffer on re-activation. It recovers from a fatal stream error (a non-2xx response or bad content-type, which closes `EventSource` for good) via the same capped-backoff retry the deploy stream uses — necessary because the log stream has no indicator of its own, so a silent stop would otherwise leave the pane frozen with no on-screen cue.

---

## Container logs

A **logs icon** (`clog-btn`) opens a live `docker compose logs` panel for a stack, filterable to a subset of its services ([ADR-0037](../../docs/dev/adr/0037-container-logs-in-ui.md)). It appears in both views:

- **Deploys view** — the **Logs** head action of a row's [deploy detail](#expandable-panels) (per stack, services merged; only when the stack runs containers).
- **Stacks view** — embedded in the **Logs** tab of the [detail panel](#stack-detail-panel) (all services; the chips narrow). The verdict's **Open the logs** switches to that tab, and each container line's button on the Containers tab switches to it with that service selected.

The panel (`clog-panel`) trails the row/line it was opened from — in the Logs tab it sits in the tab (`data-clog-slot`), opens when the tab is shown and closes when the tab, the detail panel or the view is left — and streams from `/api/container-logs`: an initial backlog then a live follow. **Only one log is open at a time** — opening another closes the previous one (and stops its stream), so a viewer holds at most one follow stream. The same panel component has a second **"skipper" mode** ([Deploy hooks](#deploy-hooks), ADR-0038): opened from a running hook's logs icon it streams `/api/logs` filtered to the stack instead of `docker compose logs`, reusing the same header controls and single-log rule.

**Row rebuilds.** A Logs tab's log moves into the rebuilt tab, stream and chip selection untouched; it closes when the stack has no containers any more. For the other logs, a snapshot that rebuilds the rows (a `stacks` or `peers` publish re-renders the roster, the peer rows and the open detail panel) would drop the panel with its old row. Instead it moves under the same stack's (and service's) logs button in the rebuilt row, stream untouched; when that button is gone too, the panel closes.

The panel header carries: a **live/pause** pill (`clog-live`; pause freezes the stream), **auto-scroll** (follow the tail), **line-wrap** (on when a panel opens, at every width: long lines wrap; the button switches it off for the open panel), **in-log search**, a **per-service filter** (see below), a **backlog selector** (`clog-tail`: 50/200/1000, default 200), and **fullscreen** (`clog-fullscreen`; the panel reparents to `<body>` to overlay above the sticky header, restoring its place on exit; Esc exits; on a phone it works differently, see **Phone** below). The body (`clog-body`) renders each line with a dimmed timestamp; the whole-stack and multi-service views prefix each line with its compose service, tinting `warn`/`error` lines. While a log is open, **typing routes into its search** (overriding the deploys/stacks type-to-search): matching lines highlight, the rest hide, and a hit count shows.

**Phone.** When the viewport is 700 px wide or less at the moment of opening, the panel (the hook log too) opens full screen at once, with the focus on the full-screen button. That button shows a `×`, is named `Close full screen`, carries no pressed state and closes the panel: there is no readable inline size to return to. `Esc` closes it in one press, except that an open search is closed by the first press. Closing returns the focus to the button that opened the log, when it is still there; closing a Logs tab's log returns to the Containers tab and focuses it. An embedded log on a larger screen is not closed by `Esc`: `Esc` only leaves full screen, and otherwise does what it does elsewhere on the page. Turning the device does not change this for the open panel. The head stays in place while the body scrolls above the foot.

**Touch.** On a coarse pointer every control of the panel head (live/pause, search, service filter, wrap, auto-scroll, each line count, full screen) measures at least 44 × 44 px; the head wraps onto more lines as needed, and the three line counts stay one group.

**Stream status.** The panel footer (`clog-stat`) reads `live · streaming` while the stream is up and `paused` while frozen. On an error it distinguishes what `EventSource` will actually do next (`clogStreamStatus`): a dropped connection the browser retries by itself shows `reconnecting…`, while a stream the server *closed* — a non-2xx response, i.e. a `404` for a stack that went away or a `429` when the server already runs its maximum number of log follows — shows `stream closed — reopen the log to retry`. `EventSource` never retries a non-2xx, so reporting `reconnecting…` there would promise a retry that never comes.

A closed stream also **settles the live/pause pill** (`.clog-live.dead`, label `closed`, `--danger` dot): the pill is the panel's other status surface, and leaving it green would state two contradictory things at once. It goes inert with it — without that, toggling it would put `live · streaming` back on a stream that is gone.

**Per-service filter.** The filter tool (funnel glyph) toggles a collapsible chip row (`clog-svcs`) under the head: an **all** chip plus one per service. Chips are multi-select toggles — tap to add a service, tap again to drop it, **all** clears back to the merged stream. The header scope reflects the selection (`stack · all services` → `stack / api` → `stack / api + db` → `stack / N services`). Selecting exactly one service drops the compose prefix (the scope is unambiguous); zero or several keep it so each line stays labelled. The selection rides the stream as a comma-separated `?services=` list; changing it re-pulls the backlog. Suppressed entirely for a stack with fewer than two services (nothing to filter) and in hook (skipper) mode.

---

## Deploy hooks

A stack can declare `pre_deploy` / `post_deploy` shell hooks that run around its deploy ([ADR-0038](../../docs/dev/adr/0038-pre-post-deploy-hooks.md), full spec [`docs/dev/deploy-hooks-spec.md`](../../docs/dev/deploy-hooks-spec.md)). The UI makes them **visible** — that a stack has hooks, and that one is running now, with its output reachable. Read-only: hooks are config-driven, never triggered from the UI.

### Hook commands (defined)

The configured commands are on the [Setup tab](#stack-detail-panel) of the stack: **Before a deploy** lists `pre_deploy`, **After a deploy** lists `post_deploy`, each command a monospace line (`data-testid="hooks-cmd"`, prefixed with a `$`) shown verbatim (a repo-controlled string → rendered as literal text, never markup).

The text comes from the `hooks` field on the [`stacks`](#event-lifecycle-sse) snapshot's roster entry (`{pre_deploy: [...], post_deploy: [...]}`, absent when none) — so the tab needs **no fetch and no endpoint**. Hook command lines are tiny and static, unlike the lazy-fetched audit/container-logs, so inlining them is the simpler pick.

### Running hook (live)

While a deploy executes a hook, the stack's row shows the active phase **identically in the Deploys view and the Stacks roster**: the [status badge](#status-badges) gains a phase sub-label (`data-testid="hook-phase"`) reading `pre_deploy hook 1/2` / `post_deploy hook`, and an open Stacks detail pulses its **Setup** tab (`data-hook-active`); on the Setup tab the running phase's row pulses too and carries the same phase sub-label with its logs icon — set as the panel opens, so one opened mid-hook carries it at once. Rows carry no hooks control, so the phase sub-label is the row's cue. The status cell stacks the badge over the phase; on the roster the phase joins the Last deploy group beside the badge. The phase carries the **logs icon** that opens the hook log (below).

Driven by the [`hookrun`](#event-lifecycle-sse) SSE snapshot `{stack, phase, index, total}` — published as each hook starts and cleared to the zero value when the phase's hooks finish. Painted on both the deploy table and the roster (the roster re-renders wipe the status cell, so the phase is re-applied after each roster render). The plain `deploying` badge covers pull/up/probe; this refines it **during hook phases only**. When no hook is running the sub-label is absent and the row reads exactly as a normal deploying row.

### Hook log

Hook stdout/stderr already streams to `/api/logs` via the log pipeline (ADR-0013). For hooks these child-process lines carry a **`stack`** attr (threaded through the command context — `runHooks` knows the stack), so the [log view](#log-view) prefixes them `[stack]` and the stack filter matches them, unlike unattributed `docker`/`git` child output.

The running-hook phase carries a **logs icon** — the *same* `clog-btn` glyph the [container logs](#container-logs) feature uses (`data-testid="clog-btn"`, class `hook-log-btn`). Clicking it opens the container-logs panel **in a second "skipper" mode**, inline on the same page trailing the row (below the detail panel when clicked on a Setup row, so a re-render of the panel keeps it; it stays below that panel when the list is rebuilt, closes when the detail closes or another opens, and gives way to the container log when the Logs tab is chosen): instead of `docker compose logs` it streams `/api/logs`, keeping only this stack's attributed lines (the hook output + the stack's deploy lifecycle), rendered via the shared log-line renderer. It reuses the panel's live/pause/wrap/search/fullscreen and the **one-log-open-at-a-time** rule; the tail selector is hidden (`/api/logs` replays its own backlog). Because it is a `.clog-btn`, both the deploy-table and the roster click handlers intercept `.hook-log-btn` **before** their container-logs handler, so it never opens compose logs by mistake. This icon shows **only while a hook runs** (on the `hook-phase`), temporally distinct from the persistent per-row container-logs `clog-btn` in the stack cell.

---

## Zero-downtime rollout

A stack can opt services into a zero-downtime rollout (`rollout.services`), which starts a healthy canary beside the old container before draining it ([ADR-0040](../../docs/dev/adr/0040-zero-downtime-rollout-traefik.md), full spec [`docs/dev/zero-downtime-rollout-spec.md`](../../docs/dev/zero-downtime-rollout-spec.md)). The UI makes the opt-in **visible** — which services roll — and the cutover observable while it runs. Read-only: rollout is config-driven, never triggered from the UI.

### Rolled services (defined)

The [Setup tab](#stack-detail-panel)'s **Rollout without downtime** row reads `On for <service>, <service>` (each name `data-testid="rollout-service"`, rendered as literal text — the names are repo-controlled) or `Off: containers are replaced in place.`

The service list comes from the `rollout` field on the [`stacks`](#event-lifecycle-sse) snapshot's roster entry (`{services: [...]}`, absent when none) — so the tab needs **no fetch and no endpoint**, like the [hook commands](#deploy-hooks).

### Rolling service (live)

While a zero-downtime rollout cuts a service over, the stack's `deploying` row gains a sub-label (`data-testid="rollout-phase"`) reading `rolling app (1/2)` — the service and, when the stack rolls several, its position — **identically in the Deploys view and the Stacks roster**, also on the open stack's Setup row, in the same slot and style as the [running-hook](#running-hook-live) phase (the two never overlap: hooks run before and after the rollout). Driven by the [`rolloutrun`](#event-lifecycle-sse) snapshot and re-applied after every row re-render by the same painter as the hook phase. Pull/build and the in-place `up` of the non-rolled services read as a plain `deploying`. No logs icon: the cutover's commands are in the stack's deploy log.

---

## Log API

`GET /api/logs` — SSE stream of captured log lines, event name `log`, payload:

```json
{"id":1720012345001,"time":"2026-07-10T12:00:00Z","level":"INFO","msg":"deploying stack","attrs":{"stack":"gitea"}}
```

On connect the in-memory backlog (bounded ring, 2000 entries — matching the client-side buffer, so a reload replays the whole window the pane could scroll through; no persistence across restarts) is replayed — filtered by `Last-Event-ID` on reconnect — then live entries stream in. Terminal deploy-**outcome lines are exempt from ring eviction**: they are retained in a separate bounded set (last 50) beside the ring and merged into the replay in chronological order, so the outcome of a rollback survives the child-process burst of the runs that follow it and a late reader still finds it (the client-side buffer keeps the same exemption — see [Auto-scroll and arriving lines](#auto-scroll-and-arriving-lines)). A **no-op run summary** (`run complete` with zero deployed/failed/rolled-back counts — the periodic reconcile's line) is **not** pinned: at one line per reconcile tick it would fill the small pinned set within hours and evict exactly the outcomes the exemption exists to keep. Entry IDs are seeded from the process start time so they stay monotonic across restarts. Slow consumers have lines dropped rather than blocking the logger. Same trust level as `/api/events` (unauthenticated); child-process output (`docker compose`, `git`, `nixos-rebuild`) is included — see ADR-0013.

---

## Container logs API

`GET /api/container-logs/{stack}` — SSE stream where each `data:` frame is one `docker compose logs` line: the backlog (`?tail=N`, default 200, clamped `[1,1000]`) then a live follow. With no `?services=` it streams the whole stack (services merged); a comma-separated `?services=a,b` list narrows it to that subset (exactly one drops the compose prefix, several keep it). `?since=<RFC3339>` resumes after a reconnect (server passes `--since`, skipping the backlog). UI-only (present only with `ui_enabled: true`). `{stack}` must be in the current stack set and every selected service must appear in the stack's health snapshot, else `404`. At most 16 follows run at once across all clients (each holds a `docker compose logs --follow` child, and the endpoint is unauthenticated like the rest of the read surface); beyond that a request is refused with `429` + `Retry-After` rather than spawning another child, and the slot is released on disconnect. The compose invocation reuses the deploy path's project selection so a read targets exactly the deployed project ([ADR-0037](../../docs/dev/adr/0037-container-logs-in-ui.md)); a client disconnect cancels the request context and kills the `logs --follow` child. Same trust level as `/api/logs`.

`GET /api/peers/{name}/container-logs/{stack}` — the peer proxy for the above (ADR-0048): the primary forwards a configured peer's container-logs SSE stream to the browser, which can't reach the peer cross-origin. The `?services=`/`?tail`/`?since` query passes through to the peer, which validates the stack/services (a `404` there is forwarded); `{name}` not a configured peer is `404` from the primary. Frames are forwarded with a flush; a client disconnect cancels the request context, tearing down the upstream stream (and the peer's `logs --follow` child). Present only when `peers:` is configured.

---

## Diff API

`GET /api/events/{id}/diffs` — returns `{"diffs": {"filepath": "diff content", ...}, "commits": [{"sha","subject","author","date"}, ...]}` or `{"diffs": null, "commits": null}`. `commits` are the git commits in the range `LastDeployedCommit..HEAD` that touched the event's changed files, newest first (capped at 50). Returns 404 for unknown event IDs.

## Audit API

`GET /api/audit` — the durable per-stack deploy audit log ([ADR-0033](../../docs/dev/adr/0033-durable-per-stack-deploy-audit-log.md)) as a JSON array, newest first. Each record: `{"stack","timestamp","status","duration_ms","commit_sha","changed_files","error"}` (`changed_files` is a **count**, not a list; `commit_sha` and `error` may be absent). Query params: `stack=<name>` returns that one stack's history (omit for recent records across all stacks); `limit=<n>` caps the count. An empty history returns `[]`. Only terminal outcomes are recorded (`success`, `failed`, `rolled_back`, `rolled_back_unhealthy`, `healed`, `heal_exhausted`); records are retained per stack (default 200 each). Drives the [Deploy history](#deploy-history) panel.

## Version API

`GET /api/version` — returns the build identity `{"version": "<semver>|dev", "branch": "<name>", "commit": "<short-sha>"}`. Fields are injected at build time via `-ldflags "-X main.version=… -X main.commit=… -X main.branch=…"`:

- `version` — semver from `.release-please-manifest.json` (`dev` for local builds without ldflags).
- `commit` — short git SHA. Injected by the Nix flake (`self.shortRev`) and by Docker/CI; for a local `go build` it is recovered from the Go build info (`-dirty` suffix for an uncommitted tree). May be empty.
- `branch` — git branch name. Only CI/Docker builds know it; the Nix flake and plain local builds leave it empty.

The header label is painted once on load: a **feature-branch** build (branch set and ≠ `main`) shows `branch · commit`; otherwise it shows `v<version> · commit` (or `dev · commit`). The same `version-commit` string is baked into the service worker's cache name (`/sw.js`) so two feature-branch builds that share a release semver still bust the app-shell cache.

Diffs and commit metadata are stored in `deploy-history.yaml` alongside events but are **not** included in SSE payloads (only `has_diffs: true` is sent). This keeps the real-time stream lightweight. Large diffs are truncated at 10 KB per file and 50 KB total per event.

---

## Content Security Policy

Every response on the main port carries a strict CSP plus `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: same-origin` (`ui.SecurityHeaders`, [ADR-0067](../../docs/dev/adr/0067-csp-and-host-allowlist.md)). What it means for UI code:

- **Script only from embedded files** (`script-src 'self'`): no inline `<script>`, no `on*=` attribute, no `eval`/`new Function`. Attach handlers with `addEventListener`. The pre-paint script is the file `static/app-prepaint.js`, loaded blocking in `<head>`; a new script file also goes into the service worker's `SHELL`. `TestIndexHTML_HasNoInlineScript` guards the shell.
- **Inline style is allowed** — renderers may emit computed `style=` attributes.
- **Everything else is `'self'`** (images, fonts, fetch/SSE, manifest, worker); `data:` images only for the baked favicon. No external origin of any kind, which ADR-0035 already requires.
- The page cannot be framed (`frame-ancestors 'none'`).

---

## Progressive Web App (PWA)

The UI is an **installable PWA** (full spec: [`docs/dev/pwa-spec.md`](../../docs/dev/pwa-spec.md); decisions: [ADR-0018](../../docs/dev/adr/0018-pwa-installable-ui.md), [ADR-0023](../../docs/dev/adr/0023-pwa-update-prompt.md)). It is an enhancement layer — the page behaves exactly as before in a normal browser tab.

- **Manifest** — `GET /manifest.webmanifest` (`<link rel="manifest">` in `<head>`): `name` `skipper-cd`, `short_name` `skipper`, `display` `standalone`, `start_url`/`scope` `/`, `theme_color` `#1e1e2e` (Mocha base), `background_color` `#181825` (Mocha mantle) for the splash. Icons at 192 and 512 px (`purpose: any`) plus a 512 px `maskable` variant, all rendered from the ship logo and served under `/icons/`.
- **App identity** — the small-size ship mark (the favicon's) becomes the app icon (including a maskable variant so Android crops it into the system shape without clipping). Served as PNG because iOS ignores SVG and manifest icons for the home screen; an `apple-touch-icon` link and `apple-mobile-web-app-*` metas cover iOS.
- **Theme colour** — two `<meta name="theme-color" media="(prefers-color-scheme: …)">` tags (dark `#1e1e2e`, light Latte `#eff1f5`) let the OS window/status-bar colour follow the **OS** light/dark preference. Like the favicon, this cannot follow the in-page Mocha/Latte toggle (a platform limitation).
- **Service worker** — `GET /sw.js` (registered after `load`, failure-tolerant). Caches only the **app shell** (`/`, manifest, icons) and serves it **network-first with a cache fallback**, so a reachable server always wins and a just-deployed UI is picked up promptly. **Invariant: live traffic is never cached** — the worker bypasses `/api/*` (incl. the SSE streams `/api/events`, `/api/logs`), `/metrics`, and `/webhook` without `respondWith`, so streaming is untouched. The cache name carries the build version, so a new release changes the served `sw.js` bytes and the browser installs a new worker.
- **Update banner** (ADR-0023) — on an update the new worker does **not** `skipWaiting`; it stays *waiting* so a long-lived standalone window is not silently swapped. When a new worker reaches `installed` while one already controls the page (or is already `waiting` on load), a dismissible info [notice](#notices) **`#update-banner`** (`data-testid="update-banner"`) takes the notice bar under the header — it outranks the what's new and theme notices: text plus a **Reload** action (`update-banner-reload`) and a **dismiss** (`update-banner-close`). Reload posts `{type:'SKIP_WAITING'}` to the waiting worker; the worker calls `self.skipWaiting()`, and the resulting `controllerchange` reloads the page **once** — when the update was accepted (Reload tapped) or a worker already controlled the page at load (cross-tab), but never on a bare first-install `clients.claim()`. `registration.update()` is polled on load and on `visibilitychange`→visible so a backgrounded app notices a deploy. Prompts are deduped per worker so a dismissed banner can still re-appear for a *later* deploy.
- **Safe areas** — the viewport meta sets `viewport-fit=cover`, so the page reaches the screen edges, and the tokens `--safe-top`, `--safe-right`, `--safe-bottom`, `--safe-left` hold what the notch, status bar and home indicator cover. At the top the header, drawers, full-screen detail, side column and full-screen logs keep clear; at the bottom the page, the [tab bar](#layout), the [status lines](#status-lines), full-screen detail, side column, full-screen logs. Left and right, the notice bar and full-screen logs always keep clear, drawers on the right, the header and page from 701 px up (a landscape phone; a phone in portrait has no side insets). All four are 0 in a browser tab.
- **Secure context** — installability requires HTTPS (or `localhost`); the usual TLS reverse proxy satisfies this. Over plain HTTP the UI still works but is not installable. No new configuration — the PWA is active whenever `ui_enabled: true`.

---

## Test hooks (`data-testid`)

The E2E UI suite ([`docs/dev/e2e-tests.md`](../../docs/dev/e2e-tests.md)) selects **only** on
`data-testid` — never on `id`, text, or CSS class — so refactoring markup or
styling never breaks the tests. These attributes are a public contract of the
UI; keep them stable when editing `index.html` or the `app-*.js` files. Dynamic rows also carry data
attributes (`data-stack`, `data-status`, `data-level`, `data-state`) the tests
assert on.

| `data-testid` | Element | Notes |
|---|---|---|
| `brand-name` | Header `skipper-cd` wordmark | Stacked over the version label; hidden ≤ 700 px (logo alone carries the brand) |
| `brand-version` | Header version label | `v<semver> · <commit>` / branch; `dev` local; empty until `/api/version` resolves; full string in `title`; shown in portrait ≤ 700 px |
| `view-toggle` | The [tabs](#layout) Now/Stacks/Activity/Updates/Log, in the header or the bottom bar | Active button has `.active` and `aria-current="page"` |
| `tab-need` | The count pill on the Now tab | Absent while no stack needs the reader |
| `tab-updates` | The count pill on the Updates tab | Absent without a small or major update |
| `updates-view` | The [Updates view](#updates-view) | |
| `updates-head` | Its head line of counts and check time | |
| `update-entry` | The button line of an openable entry | `aria-expanded` |
| `held-chip` | The `held` or `retry` tag on a [Stacks view](#stacks-view) row for a [held](../../docs/user/configuration.md#held-changes) change (`data-tag` = `held`/`retry`) | In the row's second line; tooltip names the failure, time and commit, and for `retry` the next attempt |
| `confirm-dialog` | The [confirm dialog](#confirm-dialog) | One `<dialog>` for the whole app, open only while it asks |
| `confirm-cancel` / `confirm-ok` | Its **Cancel** and confirm buttons | Only `confirm-ok` performs the action |
| `retry-btn` | **Retry once…** on the verdict of the [stack detail panel](#stack-detail-panel) (held or retrying change) and of the deploy detail of the failure that caused the hold | Own stacks only (never in a peer's panel); `data-retry-stack` = stack; a warn-toned [button](#buttons); busy while the retry runs (disabled, spinner, "Retrying…") |
| `retry-msg` | The reason a **Retry once…** was refused, on the verdict (empty and hidden until a refusal; the announcer voices it) | Own stacks only, beside `retry-btn` |
| `stack-search-btn` | Find button among the header controls, on every view and width | Opens `find-dialog`; word `Find` from 701 px |
| `find-dialog` | The Find dialog | Modal `<dialog>`; holds field, results, close |
| `find-ask` | The offer to ask skipper about a commit | [Find: ask about a commit](#find-ask-about-a-commit) |
| `commit-answer` / `commit-sentence` / `commit-item` | The answer, its sentence, one stack's block | `commit-item` carries `data-stack`; the sentence `data-tone` |
| `commit-error` | The notice of a failed lookup | With **Try again** except on a 400 |
| `find-announce` | The dialog's live region | Polite; holds the sentence or the error |
| `find-input` | Its field | Focused on open |
| `filter-open` | The `Filter` button of a [chip row](#one-chip-row-and-the-filter-sheet) | `data-view` = `stacks`/`activity`; hidden from 1000 px on; `aria-pressed` while something is set |
| `filter-dialog` / `filter-sheet-chips` | The Filter sheet and its chips | One `<dialog>` for both views; the chips are rendered only while it is open |
| `filter-reset` / `filter-done` | Its **Show everything** and **Done** buttons | The search text stays |
| `deploy-indicator` | [Deploy line](#status-lines) | `data-state` = `idle` (hidden)/`deploying`; its text names the run |
| `run-open` | **See the run** on the deploy line | `aria-expanded` follows the run panel |
| `status-lines` | Container of the toast and the status lines | |
| `offline-banner` | [Offline line](#status-lines) | Shown while `reconnecting` with data |
| `run-drawer` | The run panel (this run's stacks) | `.open` when shown |
| `hosts-btn` | Hosts button in the header | Only with a configured peer |
| `more-btn` | More button in the header | Opens `view-options`; `aria-expanded` follows it |
| `autosync-btn` | Autosync row in More (drawer opener) | `data-global` = `true`/`false` (global autosync state) |
| `pending-pill` | Amber pending-count pill on More | Hidden at zero |
| `view-options` | The [More](#more) panel | `.open` when shown; the same on every view |
| `manual-link` | Manual row in More | Opens the published manual in a new tab |
| `time-mode` | Exact times switch in More | `.active` and `aria-checked` when on; one setting for all views |
| `theme-toggle` | Appearance row in More | Switches dark/light; `.active` in light |
| `manual-link` | Manual row in More | Link to the published manual |
| `theme-menu` / `theme-option-<id>` | Palette group and its radio options in More | Present only when `ui_theme_switcher` is enabled. See [Theme override](#theme-override) |
| `view-title` | Visually hidden `<h1>` | Names the active view |
| `autosync-drawer-note` | Drawer head line | "Changes here last until skipper restarts. Set autosync in the config to keep them." |
| `notice-bar` | The global notice bar under the header, the `role="status"` region for its notices | `body[data-notice-active]` names the notice it shows (`update`, `whatsnew`, `theme`) or `none` |
| `whatsnew-notice` | [What's new](#whats-new) line | `html[data-whatsnew-ready]` is set once the page knows whether a seen version is to be stored |
| `whatsnew-open` / `whatsnew-close` | The line's **What’s new** and dismiss buttons | |
| `whatsnew-btn` | What's new row in More | Carries the version label |
| `whatsnew-dialog` | The list of points per version | |
| `whatsnew-all` | **Show everything** in that list | Only when the notice's list left something out |
| `whatsnew-x` / `whatsnew-done` | The list's `×` and **Close** | |
| `theme-notice` | Theme mismatch notice | Shown when `themeOverride` differs from `data-server-theme` |
| `theme-notice-close` | Theme mismatch notice's dismiss button | |
| `conn-indicator` | Screen-reader-only connection state | `data-state` = `connecting`/`connected`/`reconnecting` |
| `loading-state` | Loading skeleton for the deploy table | Spinner + shimmer rows shown until the first snapshot settles; retires on the first `deploy` event or the `synced` marker (T4.17) |
| `empty-state` | Genuine-empty placeholder (`No deploys yet.`) | Shown only once the `synced` marker confirms an empty history (T4.17) |
| `load-error` | Warn [notice](#notices) "Couldn't load …" for a failed detail fetch | Audit / diff (local or peer); carries a `load-retry` button (T4.16) |
| `load-retry` | Warn-toned Retry [button](#buttons) inside a `load-error` | Re-runs just that fetch in place; busy (disabled, spinner) while it runs and the line reads "Retrying…" |
| `a11y-announce` | Off-screen polite live region | Announces terminal deploy outcomes to screen readers (T2.8); `sr-only`, `role="status"`. Carries `data-announce-ready` (`0`/`1`): the post-connect gate that keeps the history replay silent, published so a test can await it opening instead of sleeping past it |
| `deploys-table` | The deploys view container (header + rows) | Snapshot anchor (UA1) |
| `deploy-row` | A deploy table row | `data-stack`, `data-status` |
| `status-badge` | Status badge inside a row | |
| `stack-icon` | Icon chip in the stack cell | |
| `health-pill` | Health count of a Stacks row | A label, not a control; `data-health` = `healthy`/`unhealthy`/`starting`/`stopped`/`unknown`; absent without listed services |
| `stack-state` | State word of a Stacks row | `data-state` = the word, `data-tone` |
| `stack-mark` | `≠ Git` mark after the word | Only when the stack runs differently from Git |
| `stack-sentence` | Sentence of a Stacks row's second line | Categories `need`, `wait`, `look` |
| `stack-tag` | Tag in the second line, `data-tag` = kind | `held`/`retry` carry `held-chip`, `healed` carries `heal-count` instead |
| `rollback-link` | Open rollback action in a deploy detail's verdict ([rollback linkage](#rollback-linkage)) | Only when the event carries `follows_rollback`; `data-rollback-id` when the rollback is still in the history; flashes the rollback row when rendered, else opens the stack's History tab |
| `repeat-note` | `↻ ×N` marker on an outcome that collapsed a run of identical repeats ([repeated outcomes](#repeated-outcomes)) | Only when the record carries `repeat_count` ≥ 2; in the status cell (Deploys), and as `tried N×` on a history entry |
| `heal-count` | The `healed N× in 7 d` tag on a [Stacks view](#stacks-view) row | Only when `healed_7d` ≥ 2 and the stack is neither parked nor on a lost host |
| `health-panel` | Per-service health breakdown panel below the row | Sibling of the row, like the deploy detail; leads with a stack + status header; carries `data-health` (drives the shared left bar/tint); the open row gets `health-open` + `data-health` |
| `health-service` | A service row inside `health-panel` | `data-health` per service |
| `health-version` | The service's running version inside a `health-service` line | Only when the health snapshot carries container images; holds the current-mode version chip (no service label — the line names it) |
| `svc-changed` | The difference line of a service on the Containers tab | `data-service`; see [Stack detail panel](#stack-detail-panel) |
| `svc-missing` | The row of a service without a container | `data-service`; no Logs button |
| `health-history` | Per-service [status timeline](#stack-health) under its `health-service` line (ADR-0031) | Only with the health watch on and ≥ 2 accepted phases; folded by default (`.show-raw` swaps in the raw list) |
| `health-strip` | Segmented per-service phase bar atop the timeline | Oldest → newest like the outcome strip; segment width ∝ duration; `aria-hidden` decoration |
| `health-phase` | One rendered phase line in the folded timeline | `data-health` per phase; absorbed routine starts show as `· up in Xs`; raw-list lines carry **no** testid |
| `health-fold` | The routine-cycles summary line | `↻ N more starts …` / `⏾ N idle cycles …`; correlated deploys as `health-fold-commit` chips (≤ 3 + `+N`) |
| `health-fold-toggle` | Toggle between folded view and raw phase list | Present only when folding collapsed something; `aria-expanded` + `aria-controls` on the `.hp-raw` list's unique id; non-persistent |
| `roster-chips` | The state [chip row](#stacks-view) in the Stacks search bar | Empty (and collapsed) without stack rows |
| `roster-chip-row` / `answer-chip-row` | The row around the chips and, below 1000 px, the `Filter` button | No box of its own from 1000 px on |
| `roster-update-chip` | The `Has update` chip | [Updates filter](#updates-filter); `.sc-count` carries the stack count; not persisted |
| `update-check-meta` | The containers-panel head's update summary (`⇡ N updates · checked Xm ago`, or `check failed, …`, ADR-0054) | Only when the stack has an advertised update or a failed check; the version chips of the affected services carry the `⇡` marker (`.td-upd`: amber, or dimmed for a major) |
| `jump-btn` | Cross-view jump action in a deploy detail's head | **Show in Stacks**; never on a pseudo-stack; `data-jump-view`/`data-jump-stack` name the target; switches view and flashes `.jump-target` on the landing row |
| `audit-panel` | Per-stack deploy-history panel below the row | Sibling of the row; fetched from `/api/audit`; opens exclusively with the health panel and deploy detail; the open row gets `audit-open` |
| `watched-panel` | [Change-detection](#change-detection) block — the Setup tab's “What triggers a deploy” row | `data-watched-for` = stack; from the `stacks` snapshot, no fetch |
| `watched-lead` | Its lead line — what is watched, and since which commit | Phrasing from the pure `watchedSummary` helper |
| `watched-file` | One watched input path | Repo-relative inside the clone, absolute for a host path |
| `watched-config` | The hashed stack config entry | Not a path — the synthetic config-hash key, rendered as prose |
| `history-entry` | A past deploy's button inside `audit-panel` | `data-status` = the terminal deploy status, `aria-expanded`, `data-entry` = event id (else timestamp); raw-list entries carry **no** testid |
| `history-detail` | The opened entry under its button | One per tab |
| `history-output` | The record's error text | Only for a record with an error |
| `history-diff` | The diff block | `data-state` = `loading`/`ok`/`gone`/`error` |
| `audit-fold` | The folded-run button | `↻ N more successful deploys, folded …` / `↻ N more identical rollbacks …`; `data-status` = the folded outcome (and its colour) |
| `audit-fold-toggle` | Toggle between the folded view and the verbatim list | Present only when folding collapsed something; `aria-expanded` + `aria-controls` on the `.ap-raw` list's unique id; non-persistent |
| `time-cell`, `duration-cell` | Time / duration cells | Masked in snapshots (dynamic) |
| `cause-line` | Muted cause under the stack name of a failed, rolled-back, blocked or queued deploy row | Text from the pure `deployRowCause`; ellipsises, its `title` carries it whole |
| `change-more` | `+N` beside a deploy row's first Change chip | Present only when the deploy changed more than one thing; `title` counts them |
| `row-sha` | Short commit SHA in a deploy row's When cell | A [commit link](#commit-links); hidden on a phone |
| `files-panel` | Plain file list in the deploy detail's Changes tab | When no diff was recorded |
| `diff-panel` | Diff panel | In the deploy detail's Changes tab, or under a log line |
| `deploy-output` | The deploy detail's Output tab | The error text; `.clamped` beyond 6 lines |
| `heal-drift` | The deploy detail's Drift tab | One `li` per drifted service |
| `activity-mode` | The **Show** select of Activity | `pushes` or `deploys` |
| `push-list` | The list of push entries | Shown in the `Pushes` mode |
| `push-entry` | One push | `data-push` = entry id, `data-answer`; `aria-current` while its page is open |
| `push-page` | The [push page](#push-page) | In the Deploys side column |
| `push-answer` | The page's answer sentence | `data-tone` |
| `push-item` | One stack's block on the page | `data-stack` |
| `push-diff` | The opened diff of a block | `data-state` = `loading`, `ok`, `gone`, `error` |
| `push-empty` | Empty state of the pushes list | `No push yet` or `Nothing in this filter` |
| `deploy-filter-wrap` | The filter bar container | Always shown on Activity |
| `deploy-filter` | Deploys filter input | Always shown; typing on the view lands in it |
| `deploy-filter-clear` | Deploys filter clear (`×`) button | Shown only when the field is non-empty |
| `deploy-filter-empty` | Filtered empty state ("Nothing matches …" + Clear filters, or "Nothing in this filter" + Show all under an answer chip) | Shown when the query or the answer chip leaves no row |
| `answer-chips` | [Answer filter](#answer-filter) chip row under the filter input | Radio group, `data-chip` + per-chip row count; one choice; zero-count chips hidden; not stored |
| `orphans` | The orphans group, last in the Stacks list | `.shown` when it has an entry to show; `.folded` hides the entries |
| `orphan-remove` | The removal command of an opened orphan | Only for an `orphaned` project with containers and a plain, unshared project name |
| `stacks-view` | Stacks roster view container | Shown only when `activeView === 'stacks'` |
| `roster-row` | One stack's inventory row | `data-stack` = name; `.disabled` when parked; `.audit-open` while its detail panel is open |
| `detail-panel` | A stack's [detail panel](#stack-detail-panel) or a [deploy detail](#expandable-panels), in its view's `detail-side` | `data-stack`, `data-host`, `data-tab` = the open tab (`containers`/`history`/`logs`/`setup`; `changes`/`drift`/`output`/`commits`); `data-kind="deploy"` + `data-status` on a deploy detail; `.peer-panel` for a peer |
| `detail-close` | The panel head's **Close** button, shown from 1200 px | Closes the panel |
| `detail-back` | The panel head's **Back** button, shown below 1200 px | Closes the page (see [Detail placement](#detail-placement)) |
| `detail-pause` | **Pause** / **Resume** in a stack's panel head | `data-enabled` = `true` (reads Pause) / `false` (reads Resume); own stacks only |
| `peer-notice` | Notice under a peer's panel head | Holds the `Open <peer host>` link |
| `stack-verdict` | The stack panel's verdict | `data-state`, `data-tone`; holds `stack-state`, `retry-btn`, `verdict-logs` or `verdict-resume` |
| `stack-state` | The state word as a badge in that verdict | |
| `verdict-logs` | **Open the logs** | Own stacks, a `logs` story |
| `verdict-resume` | **Resume** / **Resume…** | Own stacks, a paused stack |
| `stack-lost` | The notice above the verdict of a lost host | Peer panels only |
| `detail-verdict` | A deploy detail's verdict lines | One `.dp-v` per finding (`data-tone`, `data-kind`); may hold `retry-btn` |
| `detail-facts` | The panel's facts strip | Git and running · Health · Last deploy; Commit · Change · Duration · Files on a deploy detail (Change lists every chip) |
| `detail-tab` | One tab of the panel | `data-tab`, `aria-selected`, `role=tab`, `aria-controls`, roving `tabindex`; an optional `.dp-n` count (`.bad` when it holds a problem) |
| `stack-update` | A stack's Update cell text in the roster row | `data-level` = `patch`/`minor`/`major`/`rebuilt`, none for an older peer; `title` lists every service's updates; absent without an update |
| `roster-version` | A stack's Version cell in the roster row | Holds the running-version chip of the lead service (with an update, of the service the Update cell names) + a `+N` count, or a bare service count when no lead resolves; empty when no health data carries images |
| `outcome-strip` | Mini-history of the last ≤ 10 terminal outcomes in the detail panel's Last deploy fact | One `outcome-dot` (`data-status`) per record, oldest→newest; `aria-hidden`; hidden with < 2 records and on disabled/never-deployed rows |
| `last-incident` | "Last incident" line after the outcome strip | Only when the newest bad record is not the last outcome; `--rollback`-tinted; full timestamp in `title` |
| `roster-empty` | Loading state, then the "The list is empty" state | Loading before the first `stacks` snapshot, then shown when the set is empty |
| `roster-filter-wrap` / `roster-filter` | Stacks search field | Always visible while the roster has a row |
| `roster-group` | The `Group by` select of the [Stacks view](#stacks-view) | Values `state`, `host`, `none` |
| `roster-group-head` | One [group](#grouping) heading, a fold button | `data-group` = `need`/`wait`/`healthy`/`idle`/`stale`, or the host name; `aria-expanded`; `aria-disabled` while the list is narrowed |
| `roster-sort` | The `Sort by` select of the [Stacks view](#stacks-view) | Values `trouble`, `name`, `deployed` |
| `roster-filter-count` / `roster-filter-clear` / `roster-filter-empty` | Stacks filter count line / clear / filtered empty state | Count line `Showing <shown> of <total> stacks` |
| `detail-open-app` | **Open app** action in the detail panel head (ADR-0041) | Present only when the stack has a discovered Traefik hostname; `<a>` for one host, `<button>` (opens `app-link-pop`) for several |
| `app-link-pop` | List under **Open app** with every discovered hostname | Only rendered for a multi-host stack; each entry is its own `<a target="_blank">`; closes on `Esc` or an outside click |
| `log-line` | A log line | `data-level` = level (or `cmd` for child output) |
| `level-badge` | Log level badge | |
| `stack-prefix` | `[stack]` prefix on a deploy log line | In the Log view it is also the control that filters to that stack: `role="button"`, keyboard-operable, `data-stack` carries the name |
| `cmd-prefix` | `[cmd]` prefix on child-process output | |
| `diff-pill` | Diff pill on a `deploy complete` log line | |
| `clog-btn` | Console icon that opens a log (ADR-0037) | On each `health-service` line, and as the deploy detail's Logs head action (`data-clog-stack`/`data-clog-service`); the `hook-log-btn` variant on a running `hook-phase` opens the same panel in skipper mode (ADR-0038) |
| `clog-panel` | The live container-log panel | Trails the row/line; only one open at a time; gets `clog-fullscreen` in fullscreen |
| `clog-body` | The streamed log lines | `.clog-ln` per line; `.clog-hit` / `.clog-out` under an active in-log search |
| `clog-live` | Live/pause pill in the panel header | `.paused` when paused |
| `clog-search` | In-log search row inside the panel | Revealed by the search tool or by typing; holds the input + `.clog-hits` count |
| `clog-tail` | Backlog-size selector (50/200/1000) | |
| `clog-svcs` | Per-service filter chip row | Collapsible under the head (funnel tool toggles it); `all` + one `.clog-chip` per service, multi-select toggles; absent for a <2-service stack or hook mode |
| `hooks-cmd` | A configured hook command line on a Setup row | Verbatim (`$`-prefixed), rendered as literal text |
| `rollout-service` | A rolled service name on the Setup rollout row | Rendered as literal text |
| `setup-row` | One row of the Setup tab | `data-row` = `autosync`/`pre_deploy`/`post_deploy`/`rollback`/`self_heal`/`compare`/`rollout`/`depends_on`/`triggers`; `data-hook-active` while its hook runs |
| `setup-autosync` | The Setup tab's autosync switch | `role=switch`, `aria-checked`, `data-stack`; own stacks only, not parked |
| `logs-tab` | The Logs tab's content | Holds the log's slot (`data-clog-slot`), or the no-container text |
| `rollout-phase` | Rolling sub-label on a `deploying` row (both views) | Present only while a rollout cuts a service over (`rolling app (1/2)`, the count only when several services roll) |
| `hook-phase` | Phase sub-label on a `deploying` row (both views) | Present only while a hook runs (`pre_deploy hook 1/2` / `post_deploy hook`); carries a `clog-btn.hook-log-btn` logs icon that opens the inline hook log (the container-logs panel in skipper mode) |
| `logs-panel` | The Log view, styled as a page-sized `clog-panel` | `#log-view`; gets `.clog-fullscreen` in fullscreen |
| `logs-live` | Live/pause pill, first in the Log view's filter row | `role="button"`, keyboard-operable (`Enter`/`Space`); `.paused` when paused; pausing freezes the pane, buffering continues |
| `logs-stat` | Connection status text in the Log view's footer | "live · streaming" / "paused" / "reconnecting…" |
| `log-wrap`, `log-fs` | Wrap/fullscreen tools in the Log view's filter row | dense ghost [buttons](#buttons) (`data-size="sm"`); `aria-pressed="true"` when engaged; `log-fs` is cleared on a view switch |
| `log-search` | The panel's own search tool | At every width; clicking it again closes the bar and clears the query |
| `log-quick-bar` | The [quick-filter](#quick-filters) chip row — the panel's only chrome row | Holds `logs-live`, the severity chips (`log-sev-WARN`/`-ERROR`/`-ALL`, exactly one `.active`; `WARN`/`ERROR` are thresholds — that level and worse, narrated outcome lines classified by outcome), the kind chips (`log-kind-deploy`/`-output`), the stack chips and the `log-quick-count` |
| `log-show-all` | The Logs view's `No line matches.` empty state | Beside the lines; hidden while a line is on screen or the buffer is empty; its button is **Show everything** |
| `log-stack-chips`, `log-stack-chip` | Container and chips for the per-stack filters | Added by clicking a line's `stack-prefix`; each carries `data-stack` and a `×` that removes it |
| `log-quick-count` | `N of M` count while any quick filter narrows | Empty when nothing is filtered |
| `log-glyph` | Status glyph on a [narrated line](#narrated-lines) | Replaces the level badge; carries the outcome tone |
| `log-diff` | A changed file's inline diff block | Under its `file changed` line; diff-panel line classes; clamped upstream |
| `log-newpill` | `↓ N new lines` pill over the pane's lower edge | Only while the reader is above the end and matching lines arrived; click jumps to the end |
| `log-filter-wrap` / `log-filter` | Logs in-view search bar / input | Revealed by `log-search` or typing; no separate clear button — closing the search tool clears it |
| `log-filter-count` | Logs search hit count | |
| `autosync-drawer` | The autosync drawer | `data-ready` — `"false"` until the first `autosync` snapshot, then `"true"`; `data-settled` — `"true"` once the drawer is open and no longer moving |
| `global-switch` | Global autosync switch | `aria-disabled="true"` and inert while the drawer is not ready |
| `toast` / `toast-text` / `toast-action` | The [toast](#toast), its text and its action | `toast-action` is hidden without an action |
| `pause-banner` | The [pause banner](#pause-all-and-resume-all) | Shown only while global autosync is off |
| `pause-banner-resume` | Its **Resume…** button | |
| `stack-item` | A row in the "All stacks" list | `data-stack` |
| `stack-switch` | Per-stack switch in "All stacks" | `data-stack`; only in the all-stacks list |
| `queue-item` | A row in the queued list | `data-stack` |
| `wait-cell` | Wait-time text on a queue item | Masked in snapshots (dynamic) |
| `now-view` | The [Now view](#now-view) | |
| `now-headline`, `now-sub` | Headline and sub line | `data-tone` on the headline |
| `now-group` | A group | `data-group` = `need` / `wait` / `look` |
| `now-entry` | An entry button | `data-stack`, `data-host`, `data-kind` = `stack` / `orphan` |
| `now-open-stacks` | The hosts card's **Open the full list** | |
| `update-banner` | PWA "new version available" banner | Hidden until a newer service worker is waiting (UE1–UE3) |
| `update-banner-reload` | Banner's Reload action | Activates the waiting worker → one reload |
| `update-banner-close` | Banner's dismiss button | |
| `hosts-btn` | Header Hosts control (drawer opener) | Multi-host only; `.enabled` when peers exist, `.filtered` under an active filter, `.has-offline` when a peer is unreachable |
| `hosts-drawer` | The Hosts drawer | Multi-select host filter + per-host reachability + open-UI link; `data-settled` as on `autosync-drawer` |
| `host-row` | A host row in the drawer | `data-host` = name; `.selected` when in view |
| `host-reach` | Reachability label in a `host-row` | Only on an unreachable host: `unreachable` or `last-known` |
| `host-link` | A peer's "open its own UI" link | Peers only (`self` has none) |
| `hosts-all-btn` | "Select all" (clear filter) in the drawer | |
| `host-stale-banner` | Unreachable-peer warn notice above the merged feed | Shown when a selected peer is unreachable |

---

## Accessibility

The UI targets WCAG 2.1 AA. Beyond the per-component semantics noted above (the detail actions and hooks badge are real `<button>`s, `aria-expanded` on every pop-out trigger, `role="switch"` + `aria-checked` on the autosync toggles), the cross-cutting guarantees:

- **Contrast** — the muted text tier (`--overlay1`, carrying timestamps, version label, duration, diff meta) meets AA (≥4.5:1) in every theme + variant. The low-contrast themes (Solarized both, Catppuccin/Rosé-Pine light) are retuned so muted < secondary < primary each stay distinct *and* AA. The queued amber, which fails on a light ground, has a darkened `--queued-text` token for its tag/badge/count **labels** (the bar/dot/glyph uses keep the brighter amber). Flake is the one palette whose `--raw-accent` is a *different colour* per variant rather than a retune of the same one: its source blue reaches only ~3.5:1 on the dark ground, so dark takes the palette's lighter blue and light the darker one. Its greens are likewise darkened for the light variant, the same treatment every other light variant applies.
- **Focus ring** — one theme-aware `:focus-visible` ring (2px `--accent`) on every interactive control, keyboard-only (pointer focus never shows it). Element/role/attribute selectors cover the header controls and the custom `role="button"`/`role="switch"` controls; a handful of non-button controls keep their own tuned ring; a [button](#buttons) never sets its own.
- **Row detail** — a Deploys row holds other controls (host chip, commit link), so the row itself is not the button; a Stacks row holds none (except the hook-log button while a hook runs) and follows the same keyboard way. In both, its stack name (`.row-toggle`, `role="button"`, `tabindex=0`) is the keyboard way in, with `aria-expanded` following the row's detail. Enter/Space toggles the detail; Escape from inside the open detail (or on its toggle) closes it, and closing it while the focus is inside — Escape or the close button — returns the focus to the toggle. Opening leaves the focus on the toggle: below 1200 px the detail renders right after the row, so Tab enters it next; in the [side column](#detail-placement) it follows the list. The container-logs panel keeps its own Escape.
- **Drawers/popovers** — opening the autosync / hosts / run drawer or More moves focus inside it (onto its first control, never the close button); Escape (or a keyboard close) returns focus to the opener; an outside-click close leaves focus where the click put it. Each drawer's title row carries a visible **×** [dismiss](#buttons) (`.btn.dismiss`, `data-testid="drawer-close"`, `aria-label="Close"`), so touch and screen-reader users have a named way out besides Escape and the outside click. The three `role="dialog"` drawers are `aria-modal` and **trap Tab** so it can't wander behind the open panel.
- **Live regions** — the [offline line](#status-lines) is a `role="status"` region, and the [notice bar](#notices) and the [pause banner](#pause-all-and-resume-all) are the notice regions (the [what's new](#whats-new) line in the bar is `aria-live="off"` and voiced once by the announcer); the steps view's [failed-tick row](#what-an-update-needs) is a region inside its dialog; terminal deploy outcomes, local notices (load errors, the stale-host notice) and a refused retry are voiced through the off-screen `a11y-announce` region as they land **live** (never on the history replay — each connect shuts a gate for 700 ms while the replay burst renders, and the region publishes that gate's state as `data-announce-ready`). The [Find](#find) dialog has a polite region of its own (`find-announce`), because a modal dialog makes `a11y-announce` inert.
- **Touch targets** — small glyph buttons and status pills carry a transparent `::after` hit-area overlay lifting them to ≥24px (WCAG 2.5.8 AA) without changing anything visible; header controls grow taller (the header has the room), and every More row is 44px. On a touch screen (`pointer: coarse`) one rule makes every free-standing [button](#buttons) (`.btn` without `data-size="sm"`: panel actions, Retry, the dismiss `×`, Reload) and every tab (`.dp-tab`) a full **44px** target (AAA); a dense `.btn[data-size="sm"]` (log tools, fold toggles) keeps the 24px `::after` hit area instead.
- **Multi-host** — the drawer host rows are keyboard-operable `role="checkbox"`es (`aria-checked` = in-view, Space toggles, focus is restored across the toggle rebuild) and the `host-chip` monogram on a deploy row or detail head is a keyboard-operable `role="button"` quick-filter.

## Responsive — tablet (≤ 1000 px)

A tablet keeps the four deploy columns and narrows them (`minmax(0,1.15fr) 112px minmax(0,1fr) minmax(0,0.7fr)`):

- **When drops its duration**; the time and the short SHA stay. The duration is in the deploy detail's facts.
- **Change keeps its column** on the first line, so versions still line up down the page; its chip ellipsises the service label, never the change.
- **The Stacks view is the [two-line list](#stacks-view)** below 1000 px; the table starts at 1000 px.
- **The [tabs](#layout) are the bottom bar** below 1000 px; the header keeps every other control.
- A deploy row's stack name may shrink and ellipsise, never below a **7 ch floor**; host chip and icon wrap below it rather than eat the name. Tablet/phone only — the desktop grid has the width.

## Responsive (≤ 700 px)

**Header — compact single row.** ≤ 700 px the row is 48 px, the gap tightens, the [three named controls](#layout) drop their word, and Hosts also drops its count and chevron (the drawer repeats them), keeping the unreachable-peer dot. The row **must never scroll horizontally**.

**Below 500 px** the header controls leave no room for their full size: the header padding and `.status-area` gap go down, the controls' own side padding and gaps tighten. **Below 390 px** the header also gives up the logo (and with it the version tooltip). Every control that leads to a surface (Hosts, Find, More) stays, so that the row fits 320 px with every control lit. The brand is the ship logo alone (the wordmark and the version label go at 1000 px already — see [Layout](#layout); the identity is on the logo's tooltip). Control-specific changes:

- **More** — a bottom sheet over the full width; the pending count pill stays on its button.
- **Tabs** — the [bottom bar](#layout).
- **Status lines** — the deploy line holds two lines of text.
- **Palette** — offered on a phone as everywhere (with `ui_theme_switcher`).

On touch there are no hover tooltips, so each control's label is reachable via the **tap-reveal bubble** (a tap flashes the `title`; the action still fires).

**Deploy table.** Column header hidden. Rows are two lines with no horizontal scroll: **stack (and its cause line) + time on the first, change + result on the second** — the change indented under the name, time and result right-aligned so they share one edge, the same rule the roster's status cell follows below, since the two views are one look. **Duration and SHA are hidden** (both are in the deploy detail).

**Stacks view.** The [two-line list](#stacks-view): no header; name and state word, then host, health count, version and update with the time of the last deploy on the right. A second line, where the state has one, follows below. Nothing scrolls sideways at 320 px: long names and versions ellipsise.

The [detail panel](#stack-detail-panel) is a page over the list (see [Detail placement](#detail-placement)) and narrows: the stack name takes a line of its own and wraps, the head actions keep their words and wrap, the facts strip goes to **two columns** (Git and running spans both), and the side margins tighten to 14 px. In the Containers tab the version moves to a second line under its service, since name + version + state + status + logs do not fit one phone line.

Tapping anywhere on a row opens its detail page; **Back** returns to the list where it was.

**Containers tab on a phone.** The Containers head wraps its update summary and health pill instead of running past the edge.

**Log view.** Unlike the header, the panel's own chrome row *does* wrap — it is content, not the way around the app, so a second line there costs nothing: live pill and chips first, the tools following.

The Autosync drawer spans the full width below the header.

### Detail panel, keyboard and autosync hints (review D4/D6/U4/U5)

- **Head actions** show their word and carry it as `aria-label`. The commit message is its own full-width `Message` fact (`dp-fact-wide`) under the SHA.
- **Arrow keys** move focus between visible rows (`↑`/`↓`, `Home`/`End`) on Deploys and Stacks; the host badge is out of the tab order (`tabindex="-1"`). The row control already carries `aria-expanded`.
- **Autosync drawer** heads with the restart note; the per-stack reason chip reads *paused in config* (or *paused here* for a UI override) instead of `STACK`.
- The last-deploy dot strip carries a legend title (`Last N deploys, oldest to newest`); `.last-incident` never wraps.

### Elevation, layers and motion (S5)

Elevation is `--shadow-1` (tap-tip, link popover, the new-lines pill), `--shadow-2` (More), `--shadow-3` (drawer) and `--shadow-danger` (solid badge), mixed from `--crust`. Inset bars, rings and glows are not elevation and stay literal. Layers are `--z-row` (1), `--z-sticky` (5), `--z-pop` (30), `--z-header` (100), `--z-sheet` (250), `--z-drawer` (300, over the status lines), `--z-toast` (310, the status-lines container while a toast shows) and `--z-notice` (300; also the tap-tip, which must clear the header, and `main` while a detail page or fullscreen log panel lives in it). Transitions and one-shot animations use `--dur-fast|base|slow|enter` and `--ease-*`; looping pulses keep their named keyframes (`breathe`, `hpulse`, `spin`, `shimmer`; the reconnect, hook and log-dot pulses are `hpulse`). The single `prefers-reduced-motion` block at the end of `app.css` sets every `--dur-*` to `0ms` and `animation: none` on every animated selector; pulsing states keep their colour. `app-contrast.test.js` (`make ui-unit`) fails on a shadow, z-index or duration literal and on a second reduced-motion block.
