# ADR-0073: the detail panel sits beside the list on a wide screen, over it below that

Status: accepted
Date: 2026-11-20

## Context

The Activity and Stacks views each open one detail panel at a time
(`App.detail`; in Activity a deploy's detail or a push's page). A panel inserted under its row costs two things. The rows
below the open one are pushed off screen by a panel that is often taller than
the viewport, so comparing the open stack with its neighbours means closing it
again. And the panel inherits the list's width (up to ~1400 px), which
stretches a diff or a facts strip into lines too long to read, while the space
beside a short list stays empty.

## Decision

**There are two placements. At a viewport of 1200 px or wider the open detail
sits in a side column to the right of its list; below that it is a full page
over the list.** Each view's list and an `<aside class="detail-side">` share a
`.detail-layout` grid, and `place()` in `app-detail.js` always sends the panel
to that aside: only the CSS differs. While a detail is open and its row is
visible, the layout carries `side-open`.

### Beside the list (≥ 1200 px)

The list narrows to a 470 px column and the panel takes the rest. The panel is
sticky under the header and scrolls on its own.

- **The narrowed list keeps identity and status.** Single deploys keep Stack
  and Result and drop Change and When. Stacks switch to their two-line list
  (name and state word; host, health count, version, update and time), which
  has no deploy badge and no commit. Everything dropped is in the open panel.
- **Nothing is shown in the side column while no detail is open.** The list
  then keeps its full width and all columns. A placeholder would cost every
  wide screen half the table to say "click a row".

### The page (< 1200 px)

- The column is `position: fixed; inset: 0` above the header, the panel head
  stays sticky at its top, and it opens scrolled to the top.
- **The list never moves.** While the page is open the list's page is locked
  (`overflow: hidden` on the body of the view that holds it), so its scroll
  offset is untouched and Back returns to the list exactly where it was. The
  page scrolls on its own, with `overscroll-behavior: contain`.
- **The page takes the focus.** The focused row toggle is covered, so the panel
  itself is focused. Not a button in it: a pane re-renders its contents, which
  would drop a focused child.
- **Browser Back closes the page**, as on any page a tap opened. Opening by a
  tap calls `history.pushState({detail: true}, …)` before the deep-link hash is
  written into that entry with `replaceState`. Nothing is pushed if the entry
  already has `detail`, for a deep link, or from 1200 px. On `popstate` without
  `detail` the active view's detail closes without touching history; a URL
  that names a stack is left to the `hashchange` listener. The Back button and
  Escape call `history.back()` when the entry has `detail`, else close directly.
- **Accepted:** a page that closes for another reason (its stack left, the
  window was widened and Close used) leaves its entry behind, so the next
  browser Back does nothing visible.

### Both

- **One breakpoint, two places that know it.** The CSS media queries lay the
  grid or the page out, and `matchMedia('(min-width: 1200px)')` in
  `app-detail.js` decides about focus and history. A `change` event moves the
  focus onto an open detail that a resize turned into a page.
- **The nodes move only when their place changes.** A refresh that keeps the
  panel where it is leaves focus and scroll alone. A list rebuild re-opens the
  detail and puts the focus back on the same tab or action.
- **The column or page follows its row's visibility.** When a filter or a host
  toggle hides the open row, it hides with it.
- **The head says how to leave.** Beside the list it has a Close button, since
  finding the row again is the only other way and there is no touch equivalent
  of Escape. The page has a Back button at the left of its head.

## Alternatives considered

- **Bound panels under the row**, at every width or between 701 and 1199 px.
  Rejected because the panel pushes the rest of the list away, its close button
  scrolls out of reach, and it is a third layout to keep working.
- **The side column from 1000 px.** At 1000–1199 px a 470 px list leaves the
  panel under 530 px, too narrow for the four-column facts strip and a diff.
  Narrowing the list further cuts the stack name below its 7-character floor.
- **A permanent side column.** This means an empty-state panel while nothing
  is selected. It is rejected for the cost stated above. It would also turn
  the Activity list into a master-detail screen even for an operator who only
  scans it.
- **The detail as a drawer on a wide screen.** This covers the list it belongs
  to. The drawers are for global settings, not per-row data.
- **A separate page element below 1200 px.** It would duplicate the side
  column's placement, filter and Escape handling for the same nodes.

## Consequences

- In side mode the side column comes after its list in the DOM, so the
  keyboard reaches the panel by tabbing past the remaining rows. Escape and
  Close still return the focus to the row's toggle.
- Code that looked for the open panel as its row's next sibling now asks
  `App.detail` (`openRow`), and the click and key delegation of each list also
  listens on its side column.
- The e2e suite runs at 1280 px by default, so masks check where a panel sits
  with `detailHome`. Mask BF covers both placements and the resize between them.
