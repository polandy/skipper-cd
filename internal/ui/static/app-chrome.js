// Chrome: announcements, pop-out surfaces, header controls, view switching, badges, PWA prompt (ADR-0035).
// Loads before every view; the bootstrap calls init() before any view's init.
App.chrome = (function () {
  const S = App.state;

  const stackSearchBtn = document.getElementById('stack-search-btn');
  const a11yAnnounce = document.getElementById('a11y-announce');

  // Cleared first, then set on the next frame, so two identical consecutive outcomes still re-fire.
  function announce(msg) {
    if (!a11yAnnounce || !msg) return;
    a11yAnnounce.textContent = '';
    requestAnimationFrame(function () {
      a11yAnnounce.textContent = msg;
    });
  }
  // The events stream replays the backlog through the live handler: announcements stay gated until that burst settles (T2.8).
  // Mirrored as data-announce-ready so tests assert on the attribute instead of sleeping.
  // Console plus a bounded buffer the e2e harness reads on failure; a plain array because attaching a console listener changes the timing of the race UC11 chases.
  const UI_NOTES_MAX = 50;
  // A by-design drop stays `debug`, a failure is a `warn`; both are recorded.
  function uiNote(level) {
    const args = Array.prototype.slice.call(arguments, 1);
    console[level].apply(console, args);
    window.__uiNotes.push(
      new Date().toISOString() +
        ' ' +
        args
          .map(function (a) {
            return a instanceof Error ? a.message : String(a);
          })
          .join(' '),
    );
    if (window.__uiNotes.length > UI_NOTES_MAX) window.__uiNotes.shift();
  }

  // Long enough for the replay burst to render, short enough that a deploy right after a reconnect is voiced.
  const ANNOUNCE_SETTLE_MS = 700;
  let announceReady = false;
  let announceSettleTimer = null;
  let announceWaiting = null;
  function setAnnounceReady(ready) {
    announceReady = ready;
    if (a11yAnnounce) a11yAnnounce.dataset.announceReady = ready ? '1' : '0';
    if (!ready || !announceWaiting) return;
    const text = announceWaiting;
    announceWaiting = null;
    announce(text());
  }
  // Voices text() now or once the gate opens; an empty text is not voiced.
  function announceWhenReady(text) {
    if (announceReady) announce(text());
    else announceWaiting = text;
  }
  // A reconnect must not announce the backlog (T2.8).
  function announceOutcome(message) {
    if (announceReady) announce(message);
  }
  // One-shot per connect; incoming events do not re-arm it, or a deploy right after connect would keep it shut.
  function armAnnounceGate() {
    setAnnounceReady(false);
    clearTimeout(announceSettleTimer);
    announceSettleTimer = setTimeout(function () {
      setAnnounceReady(true);
    }, ANNOUNCE_SETTLE_MS);
  }

  // Pop-out surfaces share one anchor, so only one may be open at a time.
  const surfaces = makeSurfaceRegistry();

  // Escape, an outside click, or another surface opening closes it; `within` lists the elements (surface plus trigger) whose clicks are internal.
  function registerSurface(opts) {
    surfaces.add({ surface: opts.surface, isOpen: opts.isOpen, close: opts.close });
    const closeBtn = opts.surface.querySelector('.dismiss');
    if (closeBtn) closeBtn.addEventListener('click', opts.close);
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') opts.close();
    });
    document.addEventListener('click', function (e) {
      if (!opts.isOpen()) return;
      // The toast lies over open surfaces and is no click outside them.
      if (toastEl.contains(e.target)) return;
      // composedPath() survives a handler that re-rendered and detached e.target (Hosts drawer); contains(e.target) would wrongly close.
      const path = typeof e.composedPath === 'function' ? e.composedPath() : [];
      if (
        opts.within.some(function (el) {
          return el.contains(e.target) || path.indexOf(el) !== -1;
        })
      )
        return;
      opts.close();
    });
  }

  function closeOtherSurfaces(surface) {
    surfaces.closeOthers(surface);
  }

  // Pop-out focus management (T2.7): focus in on open, back to the opener on close, Tab trapped in dialog drawers.
  const FOCUSABLE_SEL =
    'a[href],button:not([disabled]),input:not([disabled]),' +
    'select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';
  // Frame cap for open-focus retries; longer than the 0.22s open transition (~14 frames).
  const FOCUS_SETTLE_FRAMES = 30;
  function focusablesIn(el) {
    return Array.prototype.filter.call(el.querySelectorAll(FOCUSABLE_SEL), function (n) {
      return n.offsetWidth > 0 || n.offsetHeight > 0 || n.getClientRects().length > 0;
    });
  }
  // The bare surface fallback (tabindex=-1 container) does not count as focus inside.
  function focusRestsInside(surface) {
    const ae = document.activeElement;
    return !!ae && ae !== surface && surface.contains(ae);
  }
  // Restore only when focus is still inside (Escape/keyboard close); an outside click already moved it.
  // The first attempt is synchronous; if the surface is not focusable yet it retries per frame, bounded by FOCUS_SETTLE_FRAMES, and stops once focus is inside.
  function manageSurfaceFocus(surface, opener, open) {
    if (open) {
      surface._opener = opener;
      let tries = FOCUS_SETTLE_FRAMES;
      (function settle() {
        if (!surface.classList.contains('open')) return; // toggled off already
        if (focusRestsInside(surface)) return; // observer moved focus in — don't override
        const target =
          focusablesIn(surface).filter(function (n) {
            return !n.classList.contains('dismiss');
          })[0] || surface;
        // preventScroll: the scroll box is still a sliver mid-open and would park the drawer past its first rows.
        target.focus({ preventScroll: true });
        if (document.activeElement === target || --tries <= 0) return;
        requestAnimationFrame(settle);
      })();
    } else {
      const ae = document.activeElement;
      const returnFocus = surface._opener && (!ae || ae === document.body || surface.contains(ae));
      const opener = surface._opener;
      surface._opener = null;
      if (returnFocus && opener && typeof opener.focus === 'function')
        opener.focus({ preventScroll: true });
    }
  }
  // Reduced motion zeroes the duration, and then no transitionend ever comes.
  function markDrawerToggled(drawer) {
    const still = parseFloat(getComputedStyle(drawer).transitionDuration) === 0;
    drawer.dataset.settled = String(still && drawer.classList.contains('open'));
  }
  function trackDrawerSettle(drawer) {
    drawer.addEventListener('transitionend', function (e) {
      if (e.target === drawer && e.propertyName === 'max-height') {
        drawer.dataset.settled = String(drawer.classList.contains('open'));
      }
    });
  }
  // isOpen defaults to the drawers' open class.
  function trapFocus(dialog, isOpen) {
    dialog.addEventListener('keydown', function (e) {
      const open = isOpen ? isOpen() : dialog.classList.contains('open');
      if (e.key !== 'Tab' || !open) return;
      const f = focusablesIn(dialog);
      if (!f.length) {
        e.preventDefault();
        dialog.focus();
        return;
      }
      const first = f[0],
        last = f[f.length - 1];
      // Shift+Tab from the container itself (or a panel inside it) would leave it too.
      if (e.shiftKey && (document.activeElement === first || !f.includes(document.activeElement))) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    });
  }

  // The one confirm dialog: onOk runs once, after it closed, only for the confirm button.
  const confirmDialog = document.getElementById('confirm-dialog');
  let confirmPending = null;

  // A release-notes line, whose button leaves the question for the steps view.
  function confirmNote({ stack, service, text }, opener) {
    const li = document.createElement('li');
    li.innerHTML = `<span>${escapeHtml(text)}</span> ${btnHTML('See the steps', { size: 'sm' })}`;
    li.querySelector('button').addEventListener('click', function () {
      confirmDialog.close();
      App.needs.open({ stack, service, host: '' }, opener);
    });
    return li;
  }

  function confirmAction(text, onOk) {
    const opener = document.activeElement;
    closeOtherSurfaces(confirmDialog);
    document.getElementById('confirm-title').textContent = text.title;
    document.getElementById('confirm-lead').textContent = text.lead;
    const points = text.points.map(function (point) {
      const li = document.createElement('li');
      li.textContent = point;
      return li;
    });
    const notes = text.bumps ? App.needs.confirmNotes(text.bumps) : [];
    points.splice(1, 0, ...notes.map((note) => confirmNote(note, opener)));
    document.getElementById('confirm-points').replaceChildren(...points);
    confirmDialog.querySelector('#confirm-ok .btn-lbl').textContent = text.okLabel;
    confirmDialog.returnValue = '';
    confirmPending = { opener, onOk };
    confirmDialog.showModal();
    document.getElementById('confirm-cancel').focus();
  }

  // A snapshot may have replaced the opener; its successor has the same test id and stack.
  function restoreConfirmFocus(opener) {
    if (!opener) return;
    let target = opener.isConnected ? opener : null;
    const { testid, retryStack, pauseStack } = opener.dataset;
    const attr = retryStack ? 'data-retry-stack' : 'data-pause-stack';
    const stack = retryStack || pauseStack;
    if (!target && testid && stack) {
      const sel = `[data-testid="${testid}"][${attr}="${CSS.escape(stack)}"]`;
      target = Array.from(document.querySelectorAll(sel)).find(function (el) {
        return el.getClientRects().length > 0;
      });
    }
    if (target) target.focus({ preventScroll: true });
  }

  function initConfirm() {
    // The document's Escape and type-to-search handlers must not see keys typed into the dialog.
    confirmDialog.addEventListener('keydown', function (e) {
      e.stopPropagation();
    });
    // The content fills the dialog, so a click on the element itself is the backdrop.
    confirmDialog.addEventListener('click', function (e) {
      if (e.target === confirmDialog) confirmDialog.close();
    });
    document.getElementById('confirm-cancel').addEventListener('click', function () {
      confirmDialog.close();
    });
    document.getElementById('confirm-ok').addEventListener('click', function () {
      confirmDialog.close('ok');
    });
    confirmDialog.addEventListener('close', function () {
      const pending = confirmPending;
      confirmPending = null;
      restoreConfirmFocus(pending.opener);
      if (confirmDialog.returnValue === 'ok') pending.onOk();
    });
  }

  // Keep in step with the 999px media queries in app.css.
  const compactQuery = window.matchMedia('(max-width: 999px)');
  const filterDialog = document.getElementById('filter-dialog');
  const sheetChips = document.getElementById('filter-sheet-chips');
  let sheetGroup = null; // the chip list the open sheet shows

  function compactFilters() {
    return compactQuery.matches;
  }

  function onCompactFilters(fn) {
    compactQuery.addEventListener('change', function () {
      fn(compactQuery.matches);
    });
  }

  function focusTabStop(el, options) {
    const stop = el.querySelector('[tabindex="0"]');
    if (stop) stop.focus(options);
  }

  // One view's single-choice chip list, shown in its row and, while the sheet is open, in the sheet.
  // opts: view, row, chips (id, label), choose(id), reset(), extras() where the sheet has more than chips.
  function filterGroup(opts) {
    const { view, row, chips } = opts;
    let html = '';
    let chosen = 'all';
    row.insertAdjacentHTML(
      'afterend',
      btnHTML('Filter', {
        size: 'sm',
        attrs: ` data-testid="filter-open" data-view="${view}" aria-haspopup="dialog" aria-pressed="false"`,
      }),
    );
    const button = row.nextElementSibling;

    function labelButton() {
      const label = chips.find((c) => c[0] === chosen)[1];
      const extras = opts.extras ? opts.extras() : 0;
      const text = filterButtonLabel(view, label, isSecondaryChip(chosen), extras);
      button.querySelector('.btn-lbl').textContent = text;
      button.setAttribute('aria-pressed', String(text !== 'Filter'));
    }

    // A chosen chip the row hides leaves the row's tab stop to All.
    function placeTabStop() {
      const on = row.querySelector('[aria-checked="true"]');
      if (!on) return;
      const all = Array.from(row.querySelectorAll('[data-chip]'));
      const stop = compactFilters() && on.hasAttribute('data-secondary') ? all[0] : on;
      all.forEach(function (chip) {
        chip.tabIndex = chip === stop ? 0 : -1;
      });
    }

    // Keeps focus on the choice: every snapshot or event may rewrite the counts.
    function paint(el) {
      const focused = el.contains(document.activeElement);
      el.innerHTML = html;
      el.querySelectorAll('[data-chip]').forEach(function (chip) {
        chip.toggleAttribute('data-secondary', isSecondaryChip(chip.dataset.chip));
      });
      if (el === row) placeTabStop();
      if (focused) focusTabStop(el, { preventScroll: true });
    }

    function onClick(e) {
      const chip = e.target.closest('[data-chip]');
      if (chip) opts.choose(chip.dataset.chip);
    }

    function onKeydown(e) {
      const el = e.currentTarget;
      const shown = Array.from(el.querySelectorAll('[data-chip]')).filter(
        (chip) => chip.getClientRects().length > 0,
      );
      const key = { ArrowUp: 'ArrowLeft', ArrowDown: 'ArrowRight' }[e.key] || e.key;
      const next = tabKeyIndex(key, shown.indexOf(e.target), shown.length);
      if (next === -1 || e.metaKey || e.ctrlKey || e.altKey) return;
      e.preventDefault();
      opts.choose(shown[next].dataset.chip);
      focusTabStop(el);
    }

    const group = {
      view,
      onClick,
      onKeydown,
      reset: opts.reset,
      render: function (next, active) {
        chosen = active;
        labelButton();
        if (next === html) return;
        html = next;
        paint(row);
        if (sheetGroup === group) paint(sheetChips);
      },
      fillSheet: function () {
        sheetChips.setAttribute('aria-label', row.getAttribute('aria-label'));
        paint(sheetChips);
      },
      focusChosen: function (options) {
        focusTabStop(row, options);
      },
    };
    row.addEventListener('click', onClick);
    row.addEventListener('keydown', onKeydown);
    button.addEventListener('click', function () {
      openFilterSheet(group);
    });
    // The browser blurs a chip the row hides before the media query reports the change.
    let hidFocus = false;
    row.addEventListener('focusin', function () {
      hidFocus = false;
    });
    row.addEventListener('focusout', function (e) {
      hidFocus = !e.relatedTarget && !e.target.getClientRects().length;
    });
    onCompactFilters(function () {
      placeTabStop();
      if (hidFocus && document.activeElement === document.body) focusTabStop(row);
      hidFocus = false;
    });
    return group;
  }

  function openFilterSheet(group) {
    closeOtherSurfaces(filterDialog);
    sheetGroup = group;
    const stacks = group.view === 'stacks';
    document.getElementById('filter-title').textContent = stacks
      ? 'Filter, group and sort'
      : 'Filter';
    document.getElementById('filter-show').hidden = !stacks;
    document.getElementById('filter-sheet-selects').hidden = !stacks;
    group.fillSheet();
    filterDialog.showModal();
    focusTabStop(sheetChips);
  }

  function initFilterSheet() {
    // The document's Escape and type-to-search handlers must not see keys typed into the sheet.
    filterDialog.addEventListener('keydown', function (e) {
      e.stopPropagation();
    });
    filterDialog.addEventListener('click', function (e) {
      if (e.target === filterDialog) filterDialog.close();
    });
    sheetChips.addEventListener('click', function (e) {
      sheetGroup.onClick(e);
    });
    sheetChips.addEventListener('keydown', function (e) {
      sheetGroup.onKeydown(e);
    });
    document.getElementById('filter-reset').addEventListener('click', function () {
      sheetGroup.reset();
    });
    document.getElementById('filter-done').addEventListener('click', function () {
      filterDialog.close();
    });
    filterDialog.addEventListener('close', function () {
      sheetGroup = null;
      sheetChips.innerHTML = '';
    });
    onCompactFilters(function (compact) {
      if (compact || !filterDialog.open) return;
      const group = sheetGroup;
      filterDialog.close();
      // The close restored the focus to the Filter button, which is hidden now.
      group.focusChosen({ preventScroll: true });
    });
  }

  // The one toast: the answer to the reader's own action, replaced by the next one.
  const TOAST_TTL_MS = 8000;
  const toastEl = document.getElementById('toast');
  const toastAction = document.getElementById('toast-action');
  let toastTimer = null;
  let toastOnAction = null;
  let toastReturnFocus = null;

  function hideToast() {
    clearTimeout(toastTimer);
    toastOnAction = null;
    const hadFocus = toastEl.contains(document.activeElement);
    toastEl.hidden = true;
    if (hadFocus && toastReturnFocus && toastReturnFocus.isConnected) {
      toastReturnFocus.focus({ preventScroll: true });
    }
  }

  function showToast(text, options) {
    const { actionLabel, onAction } = options || {};
    clearTimeout(toastTimer);
    if (!toastEl.contains(document.activeElement)) toastReturnFocus = document.activeElement;
    toastOnAction = onAction || null;
    toastEl.hidden = false;
    toastEl.querySelector('.toast-text').textContent = text;
    toastAction.hidden = !actionLabel;
    toastAction.querySelector('.btn-lbl').textContent = actionLabel || '';
    toastTimer = setTimeout(hideToast, TOAST_TTL_MS);
  }

  function online() {
    return App.stream.isOpen();
  }

  // Every action asks first: without the stream it only says why nothing happens.
  function requireOnline() {
    if (online()) return true;
    showToast('No connection to skipper. Try again when it is back.');
    return false;
  }

  function initToast() {
    toastAction.addEventListener('click', function () {
      const run = toastOnAction;
      hideToast();
      if (run) run();
    });
    document.getElementById('toast-close').addEventListener('click', hideToast);
  }

  // Find (UI_SPEC.md "Find"): answers from the data already in the browser; only a commit asks the server.
  const findDialog = document.getElementById('find-dialog');
  const findInput = document.getElementById('find-input');
  const findList = document.getElementById('find-results');
  let findShown = findResults('', [], []);
  let findHTML = '';
  let findChosen = false;
  let commitAsk = null; // what skipper was asked about a commit; null shows the results
  // The page's announcer is inert while the modal dialog is open, so Find has its own.
  const findAnnounce = document.createElement('div');

  function dropAsk() {
    if (commitAsk) commitAsk.abort.abort();
    commitAsk = null;
    findAnnounce.textContent = ''; // the same text is read again only after a change
  }

  function askCommit(sha) {
    dropAsk();
    const ask = { sha, state: 'asking', abort: new AbortController() };
    commitAsk = ask;
    refreshFind();
    findList.focus(); // the tapped button is gone; the field would raise a phone's keyboard
    let code = 0;
    fetch('/api/v1/commits/' + sha, { signal: ask.abort.signal })
      .then(function (res) {
        code = res.status;
        if (!res.ok) throw new Error('commit lookup failed');
        return res.json();
      })
      .then(function (status) {
        if (ask !== commitAsk) return;
        Object.assign(ask, { state: 'answer', status });
        refreshFind();
        findAnnounce.textContent = commitAnswer(status).sentence;
      })
      .catch(function () {
        if (ask !== commitAsk) return;
        Object.assign(ask, { state: 'error', code });
        refreshFind();
        findAnnounce.textContent = commitAskError(code, sha).text;
      });
  }

  function findHit(button) {
    const list = findShown[button.dataset.find === 'deploy' ? 'deploys' : 'stacks'];
    return list[Number(button.dataset.i)];
  }

  // What names a result across a rebuild, where its position may have moved.
  function findKey(button) {
    const { find: kind, ask, stack } = button.dataset;
    if (ask) return [ask, stack].join(' ');
    if (kind === 'all' || kind === 'ask') return kind;
    const hit = findHit(button);
    return [kind, hit.host, hit.entry ? hit.entry.name : hit.stack, hit.commit, hit.ts].join(' ');
  }

  // Runs on every keystroke and data change while open; unchanged markup is left alone.
  function refreshFind() {
    if (!findDialog.open) return;
    const several = !!(S.peersSnap && S.peersSnap.peers && S.peersSnap.peers.length);
    const rows = App.roster.modelRows().map(function (r) {
      return several ? r : { ...r, host: '' }; // a lone host is named nowhere
    });
    const q = findInput.value.trim();
    const focused = findList.contains(document.activeElement) ? document.activeElement : null;
    const held = focused && focused !== findList ? findKey(focused) : null;
    findShown = findResults(q, rows, App.deploys.loadedDeploys());
    const sha = askableCommit(q);
    const html = commitAsk
      ? commitViewHTML(commitAsk, { host: S.selfHost, several })
      : findResultsHTML(findShown, {
          q,
          loading: !S.rosterKnown,
          absolute: S.absoluteTime,
          multiHost: several,
          hostTag: App.hosts.hostTag,
          ask: sha ? { sha, online: online() } : null,
        });
    if (html === findHTML) return;
    findHTML = html;
    findList.innerHTML = html;
    const buttons = Array.from(findList.querySelectorAll('[data-find], [data-ask]'));
    buttons.forEach(function (button) {
      if (button.dataset.find === 'stack')
        App.panels.populateIcon(button.querySelector('.stack-icon'), findHit(button).entry.name);
    });
    if (held === null) return;
    const again = buttons.find(function (button) {
      return findKey(button) === held;
    });
    (again || (commitAsk ? findList : findInput)).focus();
  }

  function openFind() {
    closeOtherSurfaces(findDialog);
    findInput.value = '';
    findChosen = false;
    dropAsk();
    findDialog.showModal();
    refreshFind();
    findInput.focus();
  }

  function chooseFind(button) {
    const kind = button.dataset.find;
    const q = findInput.value.trim();
    if (kind === 'ask') return askCommit(askableCommit(q));
    const hit = kind === 'all' ? null : findHit(button);
    findChosen = true;
    findDialog.close();
    if (kind === 'all') App.roster.showMatches(q);
    else if (kind === 'stack')
      App.roster.openStack({ stack: hit.entry.name, host: hit.self ? '' : hit.host, tab: '' });
    else {
      switchView('deploys');
      App.deploys.showCommit(hit);
    }
  }

  // The buttons of an answer about a commit.
  function chooseAnswer(button) {
    const { ask, stack } = button.dataset;
    if (ask === 'retry') return askCommit(commitAsk.sha);
    if (ask === 'back') {
      dropAsk();
      refreshFind();
      findInput.focus();
      return;
    }
    findChosen = true;
    findDialog.close();
    App.roster.openStack({ stack, host: '', tab: '' });
  }

  // Arrows walk input and results without wrapping; Enter in the input takes the first.
  function findKeydown(e) {
    // The document's Escape and type-to-search handlers must not see keys typed into the dialog.
    e.stopPropagation();
    const buttons = Array.from(findList.querySelectorAll('[data-find], [data-ask]'));
    const at = buttons.indexOf(document.activeElement);
    const inInput = document.activeElement === findInput;
    if (e.key === 'ArrowDown' && (inInput || at !== -1)) {
      e.preventDefault();
      if (buttons.length) buttons[Math.min(at + 1, buttons.length - 1)].focus();
    } else if (e.key === 'ArrowUp' && at !== -1) {
      e.preventDefault();
      (at === 0 ? findInput : buttons[at - 1]).focus();
    } else if (e.key === 'Enter' && inInput) {
      e.preventDefault();
      if (buttons.length && buttons[0].dataset.find) chooseFind(buttons[0]);
    }
  }

  function initFind() {
    stackSearchBtn.addEventListener('click', openFind);
    findList.tabIndex = -1;
    findAnnounce.className = 'sr-only';
    findAnnounce.setAttribute('aria-live', 'polite');
    findAnnounce.dataset.testid = 'find-announce';
    findDialog.append(findAnnounce);
    findInput.addEventListener('input', function () {
      dropAsk();
      refreshFind();
    });
    // The offer depends on the connection, which no snapshot reports.
    new MutationObserver(refreshFind).observe(
      document.querySelector('[data-testid="conn-indicator"]'),
      { attributeFilter: ['data-state'] },
    );
    findDialog.addEventListener('keydown', findKeydown);
    findDialog.addEventListener('click', function (e) {
      // The content fills the dialog, so a click on the element itself is the backdrop.
      if (e.target === findDialog) findDialog.close();
      const button = e.target.closest('[data-find], [data-ask]');
      if (!button) return;
      if (button.dataset.ask) chooseAnswer(button);
      else chooseFind(button);
    });
    document.getElementById('find-close').addEventListener('click', function () {
      findDialog.close();
    });
    findDialog.addEventListener('close', function () {
      if (findDialog.open) return; // reopened before this event arrived
      dropAsk();
      findList.textContent = '';
      findHTML = '';
      if (!findChosen) stackSearchBtn.focus();
    });
  }

  // Follows the OS until a choice is saved; flips dark/light only within the server-configured palette (ui_theme).
  const themeToggle = document.getElementById('theme-toggle');
  // The pre-paint script already resolved saved choice vs. OS preference.
  let lightTheme = document.documentElement.classList.contains('light');

  function applyTheme() {
    document.documentElement.classList.toggle('light', lightTheme);
    const row = appearanceRow(lightTheme);
    themeToggle.classList.toggle('active', lightTheme);
    document.getElementById('appearance-label').textContent = row.label;
    document.getElementById('appearance-state').textContent = row.state;
  }

  const viewButtons = document.querySelectorAll('#view-toggle button');
  const savedView = store.get('activeView');
  let activeView =
    ['deploys', 'stacks', 'updates', 'logs'].indexOf(savedView) === -1 ? 'now' : savedView;

  function applyView() {
    App.clog.close(); // a container-log panel belongs to its row; drop it on a view switch
    if (activeView !== 'logs') App.logs.exitLogFullscreen(); // it would overlay the new view
    const viewTitle = document.getElementById('view-title');
    if (viewTitle)
      viewTitle.textContent =
        { now: 'Now', stacks: 'Stacks', updates: 'Updates', logs: 'Log' }[activeView] || 'Activity';
    document.body.classList.toggle('view-now', activeView === 'now');
    document.body.classList.toggle('view-logs', activeView === 'logs');
    document.body.classList.toggle('view-updates', activeView === 'updates');
    document.body.classList.toggle('view-stacks', activeView === 'stacks');
    viewButtons.forEach(function (btn) {
      const active = btn.dataset.view === activeView;
      btn.classList.toggle('active', active);
      if (active) btn.setAttribute('aria-current', 'page');
      else btn.removeAttribute('aria-current');
    });
    if (activeView === 'logs') {
      App.logs.connectLogs();
      App.logs.renderLogWindow();
    }
    if (activeView === 'stacks') App.roster.renderRoster();
    if (activeView === 'deploys') App.deploys.schedulePushes();
    if (activeView === 'now') App.now.render();
    if (activeView === 'updates') App.updates.render();
    App.roster.syncDeepLink(); // the hash names a Stacks selection only while Stacks is up
  }

  // One nav node: in the header from 1000 px, else at the end of body (the header would contain a fixed bar).
  const viewTabs = document.getElementById('view-toggle');
  const nowTab = viewTabs.querySelector('[data-view="now"]');

  function placeTabs(wide) {
    const focused = viewTabs.contains(document.activeElement) ? document.activeElement : null;
    if (wide) document.getElementById('tab-slot').appendChild(viewTabs);
    else document.body.insertBefore(viewTabs, document.querySelector('body > script'));
    if (focused) focused.focus({ preventScroll: true });
  }

  function initTabs() {
    if (!window.matchMedia) return;
    const wide = window.matchMedia('(min-width: 1000px)');
    placeTabs(wide.matches);
    wide.addEventListener('change', function (e) {
      placeTabs(e.matches);
    });
  }

  function setNeedCount(need) {
    const { pill, label } = tabNeed(need);
    nowTab.setAttribute('aria-label', label);
    let badge = nowTab.querySelector('.tab-need');
    if (!pill) {
      if (badge) badge.remove();
      return;
    }
    if (!badge) {
      badge = document.createElement('span');
      badge.className = 'tab-need';
      badge.dataset.testid = 'tab-need';
      nowTab.querySelector('.vt-icobox').appendChild(badge);
    }
    badge.textContent = pill;
  }

  // "More": the one control over every setting of this browser or instance.
  const viewOptions = document.getElementById('view-options');
  const moreBtn = document.getElementById('more-btn');

  function setViewOptions(open) {
    if (open) closeOtherSurfaces(viewOptions);
    viewOptions.classList.toggle('open', open);
    moreBtn.setAttribute('aria-expanded', String(open));
    // Focus first option on open, back to More on keyboard close (T2.7).
    manageSurfaceFocus(viewOptions, moreBtn, open);
  }

  // Switch to targetView, then scroll to and flash the stack's newest row; does nothing past the switch if the view has no row.
  // Clears that view's search filter first so the landing row is not hidden.
  // host: a peer's name; empty, absent or this host's own name means the own row.
  function jumpToStack(targetView, stack, host) {
    switchView(targetView);
    if (targetView === 'stacks') App.roster.clearRosterFilter();
    else App.deploys.showSingleDeploys();
    const esc = function (s) {
      return window.CSS && CSS.escape ? CSS.escape(s) : s;
    };
    const peer = host && host !== S.selfHost ? host : '';
    const scope =
      `[data-stack="${esc(stack)}"]` + (peer ? `[data-host="${esc(peer)}"]` : ':not(.peer-row)');
    const target =
      targetView === 'stacks'
        ? App.roster.revealRow(stack, peer)
        : document.getElementById('tbody').querySelector('.event-row' + scope);
    if (!target) return;
    if (target.classList.contains('host-hidden')) {
      App.hosts.showAllHosts();
      if (targetView === 'stacks') App.roster.revealRow(stack, peer);
    }
    flashRow(target);
  }

  function switchView(targetView) {
    if (targetView === activeView) return;
    activeView = targetView;
    store.set('activeView', activeView);
    setViewOptions(false);
    applyView();
  }

  let flash = null;

  function flashRow(target) {
    const current = (flash = { row: target });
    target.scrollIntoView({ behavior: 'smooth', block: 'center' });
    target.classList.remove('jump-target');
    void target.offsetWidth; // restart the animation if it's already landed once
    target.classList.add('jump-target');
    setTimeout(function () {
      current.row.classList.remove('jump-target');
      if (flash === current) flash = null;
    }, 1800);
  }

  // A rebuild replaced the rows; a running flash moves to its row's successor.
  function carryFlash(rows) {
    if (!flash || flash.row.isConnected) return;
    const was = flash.row.dataset;
    const next = Array.prototype.find.call(rows, function (r) {
      const d = r.dataset;
      return d.host === was.host && d.stack === was.stack && d.eventId === was.eventId;
    });
    if (!next) return;
    next.classList.add('jump-target');
    flash.row = next;
  }

  // Global notice bar (P7): at most one notice shows (activeNotice); body[data-notice-active] names it, 'none' when the bar is empty.
  const noticeDue = {};
  const noticeOnShow = {};
  const noticeOnHide = {};
  let shownNotice = null;
  function setNoticeDue(name, due) {
    noticeDue[name] = !!due;
    const active = activeNotice(noticeDue);
    document.querySelectorAll('#notice-bar [data-notice]').forEach(function (el) {
      el.hidden = el.dataset.notice !== active;
    });
    document.body.dataset.noticeActive = active;
    if (active === shownNotice) return;
    if (noticeOnHide[shownNotice]) noticeOnHide[shownNotice]();
    shownNotice = active;
    if (noticeOnShow[active]) noticeOnShow[active]();
  }

  // PWA (ADR-0023)

  // Banner shown once a new worker waits; deduped by worker identity (statechange and on-load reg.waiting can both reach here).
  let promptedWorker = null;
  // Tells a real handover from the first-install clients.claim() (see the controllerchange listener).
  let updateAccepted = false;
  function showUpdateBanner(worker) {
    if (promptedWorker === worker) return;
    promptedWorker = worker;
    const reload = document.getElementById('update-banner-reload');
    const close = document.getElementById('update-banner-close');
    reload.onclick = function () {
      updateAccepted = true;
      reload.disabled = true;
      worker.postMessage({ type: 'SKIP_WAITING' });
    };
    close.onclick = function () {
      setNoticeDue('update', false);
    };
    setNoticeDue('update', true);
  }

  function registerServiceWorker() {
    // Reload on acceptance (here or, via hadController, another tab); a controllerchange with neither is first-install clients.claim().
    const hadController = !!navigator.serviceWorker.controller;
    let reloading = false;
    navigator.serviceWorker.addEventListener('controllerchange', function () {
      if (reloading || (!updateAccepted && !hadController)) return;
      reloading = true;
      window.location.reload();
    });

    navigator.serviceWorker
      .register('/sw.js')
      .then(function (reg) {
        // Already waiting on load: updatefound won't fire.
        if (reg.waiting && navigator.serviceWorker.controller) {
          showUpdateBanner(reg.waiting);
        }
        reg.addEventListener('updatefound', function () {
          const sw = reg.installing;
          if (!sw) return;
          sw.addEventListener('statechange', function () {
            // No controller means first install, which needs no prompt.
            if (sw.state === 'installed' && navigator.serviceWorker.controller) {
              showUpdateBanner(sw);
            }
          });
        });
        // Check now and on refocus, so a long-lived standalone PWA notices a deploy without a reload.
        reg.update().catch(function () {});
        document.addEventListener('visibilitychange', function () {
          if (document.visibilityState === 'visible') reg.update().catch(function () {});
        });
      })
      .catch(function () {});
  }

  function init() {
    window.__uiNotes = [];
    initTabs();

    // Fonts arriving is the one late reflow; timestamped to order stray-click notes against it (T8).
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(function () {
        uiNote('debug', 'fonts: settled');
      });
    }

    // Published before the first connect arms the gate.
    setAnnounceReady(false);

    setInterval(function () {
      if (!S.absoluteTime) {
        document
          .getElementById('tbody')
          .querySelectorAll('.cell-time')
          .forEach(function (cell) {
            const abs = cell.dataset.ts;
            if (abs) cell.textContent = formatTime(abs);
          });
      }
      App.roster.tickPeerRows();
      App.deploys.schedulePushes();
      App.now.render();
      App.updates.render();
      App.detail.tick();
    }, 30000);

    themeToggle.addEventListener('click', function () {
      lightTheme = !lightTheme;
      store.set('colorScheme', lightTheme ? 'light' : 'dark');
      applyTheme();
    });
    if (window.matchMedia) {
      window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', function (e) {
        if (store.get('colorScheme')) return;
        lightTheme = e.matches;
        applyTheme();
      });
    }

    applyTheme();

    // Theme picker: opt-in (data-theme-switcher="on"), local override only; picking the server theme clears it.
    if (document.documentElement.getAttribute('data-theme-switcher') === 'on') {
      const THEME_LABELS = {
        catppuccin: 'Catppuccin',
        nord: 'Nord',
        solarized: 'Solarized',
        gruvbox: 'Gruvbox',
        'rose-pine': 'Rosé Pine',
        flake: 'Flake',
      };
      const serverTheme = document.documentElement.getAttribute('data-server-theme');
      const themeOptions = document.querySelectorAll('.vo-theme-opt');
      const themeNoticeText = document.getElementById('theme-notice-text');
      let themeNoticeTimer = null;

      function markTheme() {
        const current = document.documentElement.getAttribute('data-theme');
        themeOptions.forEach(function (opt) {
          opt.setAttribute('aria-checked', String(opt.dataset.themeChoice === current));
        });
      }
      markTheme();

      // Pure information: it leaves a few seconds after it was seen, so the timer starts only once it shows.
      function startThemeNoticeTimer() {
        clearTimeout(themeNoticeTimer);
        themeNoticeTimer = setTimeout(function () {
          setNoticeDue('theme', false);
        }, 6000);
      }
      noticeOnShow.theme = startThemeNoticeTimer;
      noticeOnHide.theme = function () {
        clearTimeout(themeNoticeTimer);
      };

      function updateThemeNotice() {
        clearTimeout(themeNoticeTimer);
        const override = store.get('themeOverride');
        if (!override || override === serverTheme) {
          setNoticeDue('theme', false);
          return;
        }
        themeNoticeText.textContent =
          'Showing ' +
          (THEME_LABELS[override] || override) +
          ' in this browser — this environment is configured for ' +
          (THEME_LABELS[serverTheme] || serverTheme) +
          '.';
        setNoticeDue('theme', true);
        if (shownNotice === 'theme') startThemeNoticeTimer();
      }

      themeOptions.forEach(function (opt) {
        opt.addEventListener('click', function () {
          const chosen = opt.dataset.themeChoice;
          document.documentElement.setAttribute('data-theme', chosen);
          if (chosen === serverTheme) {
            store.remove('themeOverride');
          } else {
            store.set('themeOverride', chosen);
          }
          markTheme();
          updateThemeNotice();
        });
      });

      document.getElementById('theme-notice-close').addEventListener('click', function () {
        clearTimeout(themeNoticeTimer);
        setNoticeDue('theme', false);
      });

      updateThemeNotice(); // show on load if a saved override already differs from the server theme
    }

    viewButtons.forEach(function (btn) {
      btn.addEventListener('click', function () {
        if (btn.dataset.view === activeView) return;
        activeView = btn.dataset.view;
        store.set('activeView', activeView);
        setViewOptions(false);
        applyView();
      });
    });

    moreBtn.addEventListener('click', function () {
      setViewOptions(!viewOptions.classList.contains('open'));
    });

    initConfirm();
    initFilterSheet();
    initFind();
    initToast();

    registerSurface({
      surface: viewOptions,
      isOpen: function () {
        return viewOptions.classList.contains('open');
      },
      close: function () {
        setViewOptions(false);
      },
      within: [viewOptions, moreBtn],
    });

    fetch('/api/version')
      .then(function (r) {
        return r.json();
      })
      .then(function (d) {
        if (!d || !d.version) return;
        const el = document.getElementById('brand-version');
        if (!el) return;
        const base = d.version === 'dev' ? 'dev' : 'v' + d.version;
        const head = d.branch && d.branch !== 'main' ? d.branch : base;
        const text = d.commit ? head + ' · ' + d.commit : head;
        el.textContent = text;
        document.getElementById('whatsnew-version').textContent = text;
        // The label may be clipped or hidden below 1000px, so the identity also rides the logo tooltip/tap-tip.
        el.title = text;
        const icon = document.querySelector('.brand-icon');
        if (icon) icon.title = text;
      })
      .catch(function () {});

    (function setupTapTips() {
      const tip = document.createElement('div');
      tip.className = 'tap-tip';
      tip.setAttribute('aria-hidden', 'true');
      document.body.appendChild(tip);
      let hideTimer = null;
      function hide() {
        tip.classList.remove('show');
      }
      function flash(el) {
        const text = el.getAttribute('title');
        if (!text) return;
        tip.textContent = text;
        tip.style.left = '-9999px';
        tip.style.top = '0px';
        tip.classList.add('show');
        const r = el.getBoundingClientRect();
        const margin = 6;
        let left = r.left + r.width / 2 - tip.offsetWidth / 2;
        left = Math.max(margin, Math.min(left, window.innerWidth - tip.offsetWidth - margin));
        tip.style.left = left + 'px';
        tip.style.top = r.bottom + 6 + 'px';
        clearTimeout(hideTimer);
        hideTimer = setTimeout(hide, 1600);
      }
      document.addEventListener(
        'pointerdown',
        function (e) {
          if (e.pointerType && e.pointerType !== 'touch') return; // mouse/pen: native tooltip
          const el = e.target.closest && e.target.closest('[title]');
          if (!el) return;
          if (!el.closest('[data-taptip]')) return; // deliberate opt-in, not "any [title]"
          flash(el);
        },
        { passive: true },
      );
      window.addEventListener('scroll', hide, { passive: true });
    })();

    // Failure-tolerant: an insecure context skips it. See docs/user/pwa.md.
    if ('serviceWorker' in navigator) {
      window.addEventListener('load', function () {
        registerServiceWorker();
      });
    }
  }

  return {
    uiNote,
    announceOutcome,
    announceWhenReady,
    armAnnounceGate,
    registerSurface,
    closeOtherSurfaces,
    surfaceOpen: surfaces.anyOpen,
    setNoticeDue,
    onNoticeShow: function (name, fn) {
      noticeOnShow[name] = fn;
    },
    compactFilters,
    onCompactFilters,
    filterGroup,
    manageSurfaceFocus,
    markDrawerToggled,
    trackDrawerSettle,
    trapFocus,
    confirm: confirmAction,
    toast: showToast,
    online,
    requireOnline,
    refreshFind,
    applyView,
    setViewOptions,
    jumpToStack,
    carryFlash,
    switchView,
    flashRow,
    setNeedCount,
    activeView: function () {
      return activeView;
    },
    init,
  };
})();
