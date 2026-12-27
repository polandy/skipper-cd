# ADR-0054: Read-only registry update check

Status: accepted
Date: 2026-07-31

## Context

[ADR-0030](0030-image-update-automation.md) settled who *applies* image updates:
delegate to Renovate (shape C), whose merge arrives as an ordinary push; a
Watchtower-style direct pull (shape B) is rejected outright, and an in-repo
watcher, if ever built, must be write-back-to-git (shape A). Nothing in this ADR
touches that decision — acting on a new upstream image remains a git commit,
written by a human or by Renovate.

What ADR-0030 left open is **visibility**. A host that does not run Renovate —
or a stack Renovate does not cover — has no way to learn, in the UI it already
watches, that upstream has moved on:

- A stack pinned to a **version tag** (`gitea:1.22.3`) shows exactly what it
  runs ([ADR-0053](0053-deploy-reports-running-image-versions.md)), but nothing
  says `1.22.6` exists. The operator finds out from release notes, or never.
- A stack on a **mutable tag** (`traefik:v3.1`, `:latest`) has the blind spot
  ADR-0030 names: the registry republished the tag, the running digest is
  months old, and no surface says so.

This is a *display* gap, and display-only runtime facts are squarely in
skipper's scope ([ADR-0027](0027-live-stack-health-in-ui.md) live health,
ADR-0053 running versions — visualization, not trigger). The Stacks view
already answers "what runs" and "is it healthy"; "is it current" is the missing
third of the same question.

## Decision

**skipper periodically asks each registry what it offers for the images its
stacks run, and reports the answer — in the UI and optionally as a
notification. It acts on nothing.**

### What is checked

Per running service (from `running_images`, ADR-0053), two questions — mirroring
the two forms the version chip already distinguishes:

1. **Newer tag** (version-shaped tags only): list the repository's tags and
   compare against the running tag, considering **only tags of the same shape**
   — same prefix (`v` or none), same number of dot-separated numeric
   components, same suffix (`6.2-alpine` is only compared against
   `*-alpine`). Two facts are kept apart: the highest newer tag with the running
   tag's first component (`in_major`, the update one can apply) and the highest
   newer tag overall (`latest`, a major version when it differs). `level` names
   the step: patch, minor or major. The UI leads with
   `in_major` (`1.22.3 ⇡ 1.22.6`) and shows a newer major as a second, dimmed
   fact. Cross-shape suggestions (`latest`, a different variant
   suffix, more/fewer components) are never made — a wrong upgrade hint is
   worse than none. A first component of 1000 or more is a year, a date or a
   build number: it compares only with a first component of the same length, so
   `3` never suggests `20240807`.
2. **Moved digest** (every tag, and the only check for non-version tags like
   `latest`): fetch the manifest digest for the *running* tag and compare it
   against the repo digest of the image the container runs (`docker image
   inspect` of the recorded image ID, `RepoDigests`), not of the local tag,
   which a pull without a deploy has already moved. A self-heal `up` can start
   that newer image, so it records the running images too. A mismatch is advertised as *rebuilt*: `v3.1 ⇡ rebuilt` —
   the same-tag form the Deploys column already renders as `tag ↻`. It is
   skipped only when `in_major` answers already; a newer major version says
   nothing about whether the running tag was rebuilt. If this check fails, a
   major version already found still stands and is notified.

### How it talks to registries

A minimal client in `internal/registry` speaking the Registry HTTP API v2:
token auth (anonymous for public images; credentials from the host's docker
config for private ones — the same credentials its pulls already use),
`GET /v2/<repo>/tags/list` for question 1, `HEAD /v2/<repo>/manifests/<tag>`
for question 2. Behind a consumer-side interface so tests inject a fake, per
the `Runner` discipline ([ADR-0003](0003-runner-abstraction-and-fake-based-tests.md)).

This deliberately departs from ADR-0030's sketch of registry reads through the
`Runner` seam (`docker manifest inspect` / skopeo / crane): the docker CLI has
no tag-listing command at all, and skopeo/crane are external tools skipper
cannot assume on a host. The sketch's constraint served an *acting* watcher,
where reusing docker's code path mattered for safety; a read-only reporter
needs two GET/HEAD-shaped requests, and a scoped client is less surface than a
new binary dependency. Notably, `HEAD` manifest requests do not count against
Docker Hub's pull rate limit, and the tag list is not a pull either — a check
cycle spends no pull tokens.

The local half (`docker image inspect` for repo digests) does go through the
existing `Runner`.

### When it runs

Its own headless ticker, like reconcile and healthwatch — **not** UI-gated,
because the notification below must fire with no browser open. Additionally,
after every deploy run **whose running images changed**, the check re-runs
immediately: a deploy that applied an update clears its marker now, not at the
next tick up to a full interval later — a marker claiming an update the host
already runs would be exactly the false signal this feature must never give.
The frequent no-op reconcile runs skip that nudge without registry traffic
(the running-images comparison is local). Config, in its own `internal/config`
file per the feature-area layout:

```yaml
update_check:
  interval_seconds: 21600   # default 6h; 0 disables the feature
  notify: false             # opt-in: one notification when an update first appears
```

Per-stack opt-out: `update_check: false` in the stack's overrides (for a stack
whose floating tag is *meant* to lag, or whose registry is unreachable).
The same key takes a mapping that narrows the check per service: `ignore` lists
exact tags, `max` holds an exclusive upper bound (`<17`). Both remove tags before
the comparison, so the next best tag is reported and nothing is sent for the
others. A service the compose file does not define is a configuration error,
because a misspelled name would otherwise have no effect and no symptom. A
compose file with `include:` is not checked: its services are spread over files
that may be remote or interpolated.
Like `self_heal`/`autosync`/`rollback`, the setting is runtime policy and is
**not** part of `ConfigHash`: changing it must not redeploy.

Default **on**: the feature is read-only, spends no pull tokens, and the check
interval is measured in hours. The one cost of the default is outbound
requests to the registries the host already pulls from; a deployment that must
not phone registries outside a deploy sets `interval_seconds: 0`.

### Where the answer lives

- **Runtime-only snapshot**, held like live health and carried on the existing
  `stacks` SSE snapshot — never in a hashed input, never in the pull decision
  (Invariants 2 and 5 untouched). A failed check keeps the service's last
  result while the same image runs, lists the service under `failed` with the
  time of its last good check, and logs the reason; it never blocks anything.
  Dropping the result would read as "up to date". When the tags were listed but
  the digest question failed, the fresh tags, even if they offer nothing newer,
  stand beside the last rebuild answer, and the next failed check keeps that
  published result. A kept result sends no notification, and it lives in memory only.
  An update carries a release-notes link when the running image's source label,
  read by the image's short id (ADR-0053) rather than its tag,
  names a known forge, or else the image is on `ghcr.io`; the check still never
  pulls. Fresh tags published beside a failed digest question carry it too.
- **Removed tags**: a stack's `update_check.ignore` and `max` remove tags, per
  service, before the comparison, so they neither show nor notify. So that a
  rule never silently withholds an offer, the snapshot names per service
  (`hidden`) the newer tag the check would offer without the rules and does not
  offer with them, and the rule, `ignore` or `max` with its cap: first the
  newest, else the newest in the running major. A removed tag that is the highest
  newer one neither overall nor within the running major is not named, nor is any
  tag of a service whose check errored in that run.
- **Peers**: a peer includes its snapshot's update info in `/api/v1/snapshot`,
  so the primary's fan-in ([ADR-0048](0048-multi-host-federated-ui.md)) shows
  peer stacks' updates with no extra endpoint.
- **UI** (mockup approved, variant A): the Stacks row names one update in its
  own Update cell, in a word and the new version (`patch 1.4.3`, `rebuilt`), and
  the containers panel's version chip
  (`.tag-delta`) gains an amber `⇡ <new>` / `⇡ rebuilt` token and a faint
  queued tint — queued amber because the app already uses it for "waiting to
  be applied", which an applicable update is. A newer major version is a
  second token, `⇡major <new>`, in secondary text; a chip with only a major
  has no tint. No new badge, pill, or panel: the containers panel's per-service
  chips carry the marker, and the containers
  panel head gains a muted `⇡ N updates · checked 12m ago` in its existing
  meta slot. When the last check of a service failed, the head says
  `check failed, last result from …` or `check failed, no result yet`
  instead of the check time, also without any update. Full references live in
  the chip `title`, like every chip.
- **Notification** (opt-in `notify: true` and a sink configured): one message
  through the existing pipe when a service first flips to an advertised version —
  "gitea: 1.22.6 available (running 1.22.3)", followed by the step, what
  skipper's rules say and a link
  ([update notes](../update-notes-spec.md#messages-level-and-rule-only-never-model-text)).
  The applicable update and the
  major version are deduped separately, per stack, service and advertised
  identity, and the dedup map is persisted in its own
  small state file beside `state.yaml` (the healthwatch precedent —
  `state.yaml` itself is written under the deploy-run lock, which an
  out-of-run checker must not contend with), so a restart — skipper
  self-updates routinely — does not re-send every standing update. An errored
  check keeps its dedup record: a registry outage must not re-page on
  recovery. A stack with a configuration error counts as errored for all its
  services without a registry request, so breaking and fixing its compose file
  sends nothing again. With stack discovery, no check runs before the
  stack set is known: it would find no stack and clear the dedup map. The check
  after the first deploy run then does the work.

### What it never does

No pull, no deploy, no button. Applying an update stays a git commit — a tag
bump by hand or a Renovate PR — flowing through the unchanged
webhook/reconcile → hash → pull → up path. This ADR adds the *knowing*, not
the *doing*; shape B stays rejected.

## Consequences

- The mutable-tag blind spot becomes visible without Renovate, and pinned-tag
  hosts get a release radar in the pane they already watch. On a
  Renovate-covered repo the markers are short-lived (the PR lands, the chip
  clears on the next check after the deploy) — the two features compose rather
  than compete.
- skipper gains an outbound HTTP surface toward registries: new failure modes
  (auth, rate limits, air-gapped hosts) confined to one package, degrading to
  the last known result, marked as failed, plus a log line. `interval_seconds: 0` removes the surface
  entirely.
- Tag-shape matching is deliberately conservative, so some real updates go
  unadvertised (a repo that switches from `1.22` to `1.22.0`-style tags, a
  date-tagged image). The digest check still covers those once the running
  tag itself is republished.
- Multi-arch is handled by comparing against the manifest-list digest (what
  `RepoDigests` records); no per-arch resolution is attempted.
- A repository whose tag list exceeds 10 pages fails its check with an error
  instead of being judged on a partial list. The digest question needs no list,
  so it is still asked: its answer replaces the kept rebuild answer and is
  notified, unless a kept newer tag of the running major stands in front of it.
- Stacks with nothing running (parked, disabled, never deployed) and services
  without a recorded running image are skipped — there is nothing truthful to
  compare.
- The state dir gains one small report-only file (the notification dedup map).
- In a Stacks row the update has its own Update cell; in the containers panel
  it is a state of the version chip.

## Alternatives considered

- **Stay ADR-0030-pure: run Renovate, need no in-skipper check.** Right for
  acting, insufficient for seeing: it presumes a forge Renovate watches and
  covers every image, and even then the *UI* stays silent — the answer lives
  in a PR list, not the pane that shows what runs. Rejected as the only
  answer, kept as the acting half.
- **Registry reads via `Runner` + skopeo/crane.** Keeps the no-HTTP-client
  line, but adds a binary dependency skipper cannot assume, still cannot list
  tags via the docker CLI, and swaps a scoped, fake-injectable client for
  argv-parsing of a third-party tool. Rejected.
- **Digest-only check** (skip tag listing). Half the network surface, but it
  misses the newer-tag case — precisely the useful half for the manual-pin
  homelab this feature serves. Rejected; the conservative shape-matching
  bounds the risk of the tag half.
- **A sidecar (diun/watchtower monitor-only).** Proven tools, but another
  service to run, configure, and wire to a second notification pipe — against
  the one-pane-of-glass point of the UI, and blind to skipper's
  per-service running identity. Rejected.
- **Surface it as a deploy trigger or UI button.** Rejected — the UI
  visualizes, it does not trigger or edit (ADR-0030 shape B).

## `notify` defaults to false — the UI is the surface

The original default sent a notification for every newly appearing update.
In practice that is the wrong channel for this signal: an available update is
a standing state to look at when convenient, not an event that warrants a
push. Its cadence is set by upstream release schedules, not by anything on the
host, so across a homelab's worth of stacks it produces a steady trickle of
messages that no one acts on immediately — and that noise erodes the value of
the channel that also carries `failed`, `rolled_back` and `heal_exhausted`,
which *do* demand attention now.

`UpdateCheckNotify()` therefore defaults to **false**: the check reports in
the Stacks view (the Update cell and the panel's `⇡` marker) and nowhere else. Setting
`update_check.notify: true` opts back in; everything about the message, the
dedup identity and its persistence in `update-check.yaml` is unchanged — only
the default flips. The dedup file is still written whenever notifications are
on, and is simply unused when they are not.

## A fleet-level surface — the Updates view and filter

The per-chip `⇡` marker answers "does *this* stack have an update" for a stack
already on screen. It never answered the question an operator actually opens
the UI with — *what is waiting on one?* — and the Stacks roster is long enough
that scanning it for amber is not an answer. A check nobody looks at is a check
that does not exist.

Two surfaces answer it:

- the **Updates view**, whose tab counts the small and major updates of every
  reachable host, one per entry (spec: `internal/ui/UI_SPEC.md` §Updates view),
  and
- a single **`Has update` chip** in the Stacks view's chip row (§Updates
  filter).

The chip counts **stacks**, not services: it filters a row list, so the number
has to be the number of rows that come back. It is counted off the rendered
roster rows rather than the snapshot, so a host the Hosts filter has taken out
of view takes its updates with it. The view and its tab count ignore that
filter: they list what waits for the reader.

This forces one behaviour change on the roster's Version cell. The original
rule was "the row's chip is the lead service, and carries a marker only if the
lead itself is updating" — a marker on the `+N` would claim the wrong service.
But then a role-named stack (`monitoring` over prometheus/grafana/loki, with
`grafana` updating) shows no marker at all, and a row the chip keeps would not say
why it is there. Rather than mark
the `+N` (rejected above, still wrong), **a service with an available update
outranks the lead** in `rosterVersion()`: the Version cell shows the service the
Update cell names, in the order of
[UI_SPEC, Update markers](../../../internal/ui/UI_SPEC.md#update-markers), and
the lead has no precedence among updating services. The cell's job is to say
*which* service moved, so it has to be free to step off the lead to do it.

Both surfaces only report. Applying an update is still a git commit; nothing
in this section triggers a deploy.
