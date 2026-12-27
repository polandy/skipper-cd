// app-detail.js — the row detail selection (docs/dev/ui-redesign-plan.md §3.6): which row of a table view has its detail open, on which pane. Attached as App.detail.
// Nodes are tracked by reference, not DOM position, so a wedged panel (container-logs) never strands them; a pane renders in its view's side column (ADR-0073).
// Below 1200 px the column is a page over the list, and a tap that opens it adds a history entry for Back to take.
// Panes register once per DETAIL_TAB: build(row, slot, opts) fills via slot.set while slot.live(), slot.onRefresh(fn) takes the live re-render, onClose(row) undoes what build did.
App.detail = (function () {
  const panes = {};
  // view → { sel, row, opts, nodes }; nodes are the pane's elements.
  const open = {};
  const wide = window.matchMedia(WIDE_QUERY);
  wide.addEventListener('change', widthChanged);
  window.addEventListener('popstate', popped);
  // Set while history.back() is on its way, so a second Back or Escape cannot leave the app.
  let leaving = false;
  let afterBack = null;

  const listeners = [];

  // onChange calls fn(view) when view's selection opens, closes or moves — not on a rebuild's re-open.
  function onChange(fn) {
    listeners.push(fn);
  }

  function changed(view) {
    listeners.forEach(function (fn) {
      fn(view);
    });
  }

  function registerPane(tab, pane) {
    panes[tab] = pane;
  }

  // A view that drops rows without closing them leaves a detached entry, which counts as closed.
  function entryFor(view) {
    const e = open[view];
    return e && e.row.isConnected ? e : null;
  }

  function sideFor(view) {
    return document.querySelector('.detail-side[data-detail-view="' + view + '"]');
  }

  // Moves nodes only when they change place, so focus and scroll survive.
  function place(view, entry) {
    const side = sideFor(view);
    if (!side) return;
    const nodes = entry.nodes;
    const moveToSide = nodes.length > 0 && nodes[0].parentElement !== side;
    if (moveToSide) side.append.apply(side, nodes);
    const shown = nodes.length > 0 && getComputedStyle(entry.row).display !== 'none';
    side.parentElement.classList.toggle('side-open', shown);
    setModal(side, shown && !wide.matches);
    if (moveToSide && shown && !wide.matches) focusSheet(nodes);
  }

  // focusSheet moves the focus off the covered row onto the panel, which outlives its re-renders.
  function focusSheet(nodes) {
    const inside = nodes.some(function (n) {
      return n.contains(document.activeElement);
    });
    if (inside) return;
    nodes[0].tabIndex = -1;
    nodes[0].focus({ preventScroll: true });
  }

  function relayout() {
    Object.keys(open).forEach(function (view) {
      const e = entryFor(view);
      if (e) place(view, e);
    });
  }

  // The page covers the list, so it is a modal dialog; the column beside it is not.
  function setModal(side, modal) {
    if (modal) {
      side.setAttribute('role', 'dialog');
      side.setAttribute('aria-modal', 'true');
    } else {
      side.removeAttribute('role');
      side.removeAttribute('aria-modal');
    }
  }

  // A window narrowed onto an open detail covers the list, so the focus follows.
  function widthChanged() {
    relayout();
    if (wide.matches) return;
    Object.keys(open).forEach(function (view) {
      const e = entryFor(view);
      if (e && e.nodes.length) focusSheet(e.nodes);
    });
  }

  // Forward, or a hash edited by hand, names a stack or push: the hashchange listener opens it.
  function popped(e) {
    leaving = false;
    const then = afterBack;
    afterBack = null;
    const linked = parseStackDeepLink(location.hash) || parsePushDeepLink(location.hash);
    if (!then && ((e.state && e.state.detail) || linked)) return;
    // The difference view belongs to the page that Back leaves.
    App.panels.closeDifference();
    close(App.chrome.activeView());
    if (then) then();
  }

  // The viewer's own way out of a detail: Back, Close and Escape.
  function dismiss(view) {
    if (leaving) return;
    if (!wide.matches && history.state && history.state.detail) {
      leaving = true;
      history.back();
      return;
    }
    close(view);
  }

  // Runs then from another view: a page would stay open there, holding a history entry Back cannot use.
  function leave(view, then) {
    if (wide.matches) return then();
    if (history.state && history.state.detail) {
      if (leaving) return;
      afterBack = then;
    }
    dismiss(view);
    if (!leaving) then();
  }

  function unplace(view, entry) {
    entry.nodes.forEach(function (n) {
      n.remove();
    });
    const side = sideFor(view);
    if (!side) return;
    side.parentElement.classList.remove('side-open');
    setModal(side, false);
  }

  function openRow(view) {
    const e = entryFor(view);
    return e ? e.row : null;
  }

  function isOpen(view, row, tab) {
    const e = entryFor(view);
    return !!e && e.row === row && (!tab || e.sel.tab === tab);
  }

  // linked: opened by a URL, which already is the history entry Back returns from.
  function show(view, row, tab, opts, linked) {
    drop(view);
    if (!linked && !wide.matches && !(history.state && history.state.detail))
      history.pushState({ detail: true }, '', location.href);
    openFresh(view, row, tab, opts);
  }

  function openFresh(view, row, tab, opts) {
    openEntry(view, row, tab, opts);
    const side = sideFor(view);
    if (side) side.scrollTop = 0;
    changed(view);
  }

  function openEntry(view, row, tab, opts) {
    const entry = {
      sel: detailSelection(view, row.dataset, tab),
      row: row,
      opts: opts || {},
      nodes: [],
    };
    open[view] = entry;
    const pane = panes[tab];
    row.classList.add(pane.openClass);
    setExpanded(row, true);
    pane.build(row, slotFor(view, entry), entry.opts);
  }

  // Once the entry is no longer the open one, live() and set() report it, so a late fetch never resurrects a closed pane.
  function slotFor(view, entry) {
    const live = function () {
      return open[view] === entry;
    };
    return {
      live: live,
      set: function (nodes) {
        if (!live()) return;
        entry.nodes.forEach(function (n) {
          n.remove();
        });
        entry.nodes = [].concat(nodes);
        place(view, entry);
      },
      onRefresh: function (fn) {
        entry.refresh = fn;
      },
      onTick: function (fn) {
        entry.tick = fn;
      },
    };
  }

  // A peer's detail follows its own snapshot through reapply; focus lands on the same control, else the panel.
  function refresh(stack) {
    Object.keys(open).forEach(function (view) {
      const e = entryFor(view);
      if (!e || !e.refresh || e.row.classList.contains('peer-row')) return;
      if (stack && e.sel.stack !== stack) return;
      const was = focusKey(e.nodes);
      e.refresh();
      App.clog.reattach(); // an open log sat in the replaced nodes
      if (was !== null && open[view] === e) refocus(e.nodes, was);
    });
  }

  // A peer's ages move with no snapshot to refresh them.
  function tick() {
    Object.keys(open).forEach(function (view) {
      const e = entryFor(view);
      if (e && e.tick && e.row.classList.contains('peer-row')) e.tick();
    });
  }

  // Elements a click or an open log may hold; the icon fills in on its own.
  const UNPATCHED = '.clog-panel, .stack-icon, [data-fold-toggle]';

  // Copies fresh's text, titles, styles and data attributes onto live, replacing children only where their shape differs.
  function patchInPlace(live, fresh) {
    if (live.nodeType !== Node.ELEMENT_NODE) {
      if (live.nodeValue !== fresh.nodeValue) live.nodeValue = fresh.nodeValue;
      return;
    }
    Array.from(fresh.attributes).forEach(function (a) {
      const timed = a.name === 'title' || a.name === 'style' || a.name.startsWith('data-');
      if (timed && live.getAttribute(a.name) !== a.value) live.setAttribute(a.name, a.value);
    });
    if (live.matches(UNPATCHED)) return;
    const kids = Array.from(live.childNodes).filter(function (n) {
      return !(n.nodeType === Node.ELEMENT_NODE && n.matches('.clog-panel'));
    });
    const next = Array.from(fresh.childNodes);
    const sameShape =
      kids.length === next.length &&
      kids.every(function (n, i) {
        return n.nodeName === next[i].nodeName;
      });
    if (!sameShape) {
      live.replaceChildren(...next);
      App.clog.reattach();
      return;
    }
    kids.forEach(function (n, i) {
      patchInPlace(n, next[i]);
    });
  }

  function focusKey(nodes) {
    const a = document.activeElement;
    const inside = nodes.some(function (n) {
      return n.contains(a);
    });
    if (!inside) return null;
    if (a.closest('.clog-panel')) return a; // the log moves over as it is, so its control does too
    if (nodes.includes(a)) return ''; // the panel's own data-tab names no control
    if (a.dataset.needsOpen) return `[data-needs-open="${CSS.escape(a.dataset.needsOpen)}"]`;
    if (a.dataset.tab) return '.dp-tab[data-tab="' + a.dataset.tab + '"]';
    if (a.dataset.action) return '[data-action="' + a.dataset.action + '"]';
    return '';
  }

  function refocus(nodes, was) {
    const moved = was instanceof Element;
    if (moved && was.isConnected) return was.focus({ preventScroll: true });
    const key = moved ? '' : was;
    // focusSheet parks the focus on a rebuilt page itself; that is not the control it was on.
    const kept = nodes.some(function (n) {
      return n.contains(document.activeElement) && !(key && n === document.activeElement);
    });
    if (kept) return;
    let target = null;
    if (key) {
      nodes.some(function (n) {
        target = n.querySelector(key);
        return !!target;
      });
    }
    if (!target && nodes.length) {
      target = nodes[0];
      target.tabIndex = -1;
    }
    if (target) target.focus({ preventScroll: true });
  }

  // For a redraw that bypasses refresh and reapply.
  function keepFocus(nodes, redraw) {
    const was = focusKey(nodes);
    redraw();
    if (was !== null) refocus(nodes, was);
  }

  function toggle(view, row, tab, opts) {
    if (isOpen(view, row, tab)) close(view);
    else show(view, row, tab, opts);
  }

  // Focus inside the removed pane returns to the row's toggle.
  function close(view) {
    if (drop(view)) changed(view);
  }

  function drop(view) {
    const e = open[view];
    if (!e) return false;
    delete open[view];
    const focusWasInPane = e.nodes.some(function (n) {
      return n.contains(document.activeElement);
    });
    unplace(view, e);
    const pane = panes[e.sel.tab];
    e.row.classList.remove(pane.openClass);
    setExpanded(e.row, false);
    if (pane.onClose) pane.onClose(e.row);
    const toggle = pane.toggleOf ? pane.toggleOf(e.row) : e.row.querySelector('.row-toggle');
    if (focusWasInPane && toggle) toggle.focus();
    return true;
  }

  function setExpanded(row, expanded) {
    const toggle = row.querySelector('.row-toggle');
    if (toggle) toggle.setAttribute('aria-expanded', String(expanded));
  }

  // Arrow keys move focus between the visible rows' controls of the list the control sits in.
  function moveRowFocus(toggle, e) {
    const list = toggle.closest('#tbody, #roster-list');
    if (!list) return false;
    const toggles = Array.prototype.filter.call(list.querySelectorAll('.row-toggle'), function (t) {
      return t.offsetParent !== null;
    });
    const next = rowKeyIndex(e.key, toggles.indexOf(toggle), toggles.length);
    if (next < 0) return false;
    e.preventDefault();
    toggles[next].focus();
    return true;
  }

  // The container-logs panel keeps its own Escape.
  function rowKeydown(view, e) {
    if (e.defaultPrevented) return;
    const toggle = e.target.closest('.row-toggle');
    if (toggle && (e.key === 'Enter' || e.key === ' ')) {
      e.preventDefault();
      toggle.click();
      return;
    }
    if (toggle && moveRowFocus(toggle, e)) return;
    if (e.key !== 'Escape' || e.target.closest('.clog-panel')) return;
    const entry = entryFor(view);
    if (!entry) return;
    const inside =
      (toggle && entry.row.contains(toggle)) ||
      entry.nodes.some(function (n) {
        return n.contains(e.target);
      });
    if (!inside) return;
    e.preventDefault();
    dismiss(view);
  }

  function closeIf(view, row, tab) {
    if (isOpen(view, row, tab)) close(view);
  }

  function rebind(view, from, to) {
    const e = entryFor(view);
    if (!e || e.row !== from) return;
    drop(view);
    openFresh(view, to, e.sel.tab, e.opts);
  }

  function reapply(view, rows) {
    const e = open[view];
    if (!e) return;
    delete open[view];
    const was = focusKey(e.nodes);
    unplace(view, e); // a side pane outlives the rebuilt list
    const row = Array.prototype.find.call(rows, function (r) {
      return detailMatchesRow(e.sel, r.dataset);
    });
    if (!row) return changed(view);
    openEntry(view, row, e.sel.tab, e.opts);
    App.clog.reattach();
    if (was !== null && open[view]) refocus(open[view].nodes, was);
  }

  // A focused tab is replaced by the redraw; the focus follows to the selected one.
  function keepTabFocus(panel, redraw) {
    const a = document.activeElement;
    const held = panel.contains(a) && a.classList.contains('dp-tab');
    redraw();
    if (held) panel.querySelector('.dp-tab[aria-selected="true"]').focus({ preventScroll: true });
  }

  // Clicks the tab the key lands on; the view's click path redraws the strip and keeps the focus.
  function tabKeydown(panel, e) {
    const tab = e.target.closest('.dp-tab');
    if (!tab) return;
    const strip = Array.prototype.slice.call(panel.querySelectorAll('.dp-tab'));
    const next = tabKeyIndex(e.key, strip.indexOf(tab), strip.length);
    if (next < 0) return;
    e.preventDefault();
    strip[next].focus();
    strip[next].click();
  }

  // Tab stays on the page while it is modal.
  function init() {
    document.querySelectorAll('.detail-side').forEach(function (side) {
      App.chrome.trapFocus(side, function () {
        return side.getAttribute('aria-modal') === 'true';
      });
    });
  }

  return {
    registerPane,
    tick,
    patchInPlace,
    keepFocus,
    keepTabFocus,
    onChange,
    isOpen,
    openRow,
    relayout,
    show,
    toggle,
    close,
    dismiss,
    leave,
    init,
    closeIf,
    rebind,
    reapply,
    refresh,
    tabKeydown,
    rowKeydown,
  };
})();
