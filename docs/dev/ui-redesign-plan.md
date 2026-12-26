# UI structure — views, rows and the detail panel

Status: **done**. Why the UI has this structure, what it costs and what was
rejected: [ADR-0082](adr/0082-ui-answers-by-state-and-by-push.md). The binding
design system is [ui-design-concept.md](ui-design-concept.md), the behaviour is
[`UI_SPEC.md`](../../internal/ui/UI_SPEC.md); this page only outlines how they
fit together.

## 1. Views

| View | Answers | Unit |
|---|---|---|
| Now (start page) | Does anything need me? | a stack or a standing failure |
| Stacks | What is there, and in which state? | a stack, of every host |
| Activity | Is my push live? | a push; as a second mode, a single deploy |
| Updates | What does a newer image ask of me? | an update; report only |
| Log | What is skipper doing? | a log line |

Now, Stacks and the stack page take a stack's word, sentence, cost and next step
from the same two functions
([Stack states](ui-design-concept.md#stack-states)).

## 2. Goals

1. **One look**: one row frame, one detail panel, one action idiom and one
   status colour map across the views.
2. **Answer first**: opening a stack or a deploy says in one sentence whether it
   is fine and what to do, before any table.
3. **Calm rows**: a row is identity, state, version and time; actions live on
   the page it opens.
4. **Each fact once** on a surface.

Non-goal: a new trigger or control (see the scope rule in `CLAUDE.md`).

## 3. Shared design system

### 3.1 Rows

- A click anywhere on a row opens it. A row carries no controls; the one
  exception is the hook log of a running hook.
- Single deploys: `Stack · Result · Change · When`. Stacks: `Stack · Host ·
  State · Health · Version · Update · Last deploy`, two lines below 1000 px and
  beside an open detail. A push is one entry with its answer.
- No horizontal scroll at any width.

### 3.2 Detail panel

Head, verdict, facts, tabs: the three reading levels of the
[operator questions](ui-design-concept.md#operator-questions).

| Part | Stack | Deploy |
|---|---|---|
| Head actions | Open app · Pause or Resume | Logs · Show in Stacks |
| Verdict | what happened, what it costs, what to do | what failed or was rolled back, held, healed or queued |
| Facts | Git and running · Health · Last deploy | Commit · Change · Duration · Files |
| Tabs | Containers · History · Logs · Setup | Changes or Drift · Output · Commits |

A peer's detail is read-only.

### 3.3 Actions

Head actions are labelled, always in the same order, and shown only when they
apply. A stack verdict offers at most one action, next to the fact it acts on
(*Retry once…* on a held change).

### 3.4 Placement

Beside the list from 1200 px, a page over it below that
([ADR-0073](adr/0073-side-panel-beside-the-list.md)). The push page is placed
the same way.

### 3.5 Badges and tokens

One status map (`[data-status]` → `--st`) and one health map
(`[data-health]` → `--hc`); `badgeHTML` is the only deploy status renderer.

### 3.6 State model

`App.detail` (`app-detail.js`) holds one open detail per table view: the row and
the pane. It follows live events, survives a list rebuild and closes when its
row leaves.

## 4. Decisions

1. **Placement**: side column from 1200 px, a page below (§3.4).
2. **No error strip** under a failed row: the cause is one line under the name,
   the panel's verdict names the failed stage and its Output tab has the error.
3. **No health pill on a deploy row**: only the newest successful deploy of an
   unhealthy stack is marked, "deployed, not healthy".
4. **Single deploy rows** fold duration and commit into When.
5. **Deep links** name stable things: a stack
   (`#stacks/[<host>/]<stack>[?tab=]`), a push and an update's steps. A single
   deploy has none, since its event id ages out of the bounded history.
6. **Naming**: "Containers" for a stack's running containers, everywhere.
7. **Hooks** are rows of the Setup tab, not a tab of their own.
