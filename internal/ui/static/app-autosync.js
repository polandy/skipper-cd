// app-autosync.js — autosync control and drawer (docs/dev/autosync-spec.md, ADR-0016), attached as App.autosync (ADR-0035).
// State comes from the 'autosync' and 'queue' SSE events; toggles POST /api/autosync and the server's 'autosync' event syncs other tabs. App.chrome/App.deploys are read at call time.
App.autosync = (function () {
  const S = App.state;

  const asBtn = document.getElementById('autosync-btn');
  const asStateEl = document.getElementById('autosync-state');
  // More holds the Autosync row, so it carries the count and takes the drawer's focus back.
  const moreBtn = document.getElementById('more-btn');
  const asCountEl = document.getElementById('autosync-count');
  const asDrawer = document.getElementById('autosync-drawer');
  const asSub = document.getElementById('autosync-sub');
  const asGlobalSw = document.getElementById('autosync-global-sw');
  const asGlobalNote = document.getElementById('autosync-global-note');
  const asQueueList = document.getElementById('autosync-queue-list');
  const asStackList = document.getElementById('autosync-stack-list');
  const asQCount = document.getElementById('autosync-qcount');
  const pauseBanner = document.getElementById('pause-banner');
  const pauseText = document.getElementById('pause-banner-text');

  function autosyncStacks() {
    return (S.autosyncSnap && S.autosyncSnap.stacks) || [];
  }

  function stackByName(name) {
    return autosyncStacks().filter(function (s) {
      return s.name === name;
    })[0];
  }

  function anyPaused() {
    if (!S.autosyncSnap) return false;
    if (!S.autosyncSnap.global) return true;
    return autosyncStacks().some(function (s) {
      return !s.effective;
    });
  }

  // Resolves to whether the server took the write; the switch only ever shows server state.
  function autosyncPost(scope, stack, enabled) {
    const what = scope === 'stack' ? scope + ' ' + stack : scope;
    // Recorded before the request: marks that the click reached this handler, so an empty note buffer on a failed toggle means it never got here (T8).
    App.chrome.uiNote('debug', 'autosync: toggling', what, '->', enabled);
    return fetch('/api/autosync', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ scope: scope, stack: stack, enabled: enabled }),
    })
      .then(function (r) {
        if (!r.ok) {
          App.chrome.uiNote('warn', 'autosync: toggle refused for', what, '— HTTP', r.status);
          return false;
        }
        return r.json().then(function (snap) {
          applyAutosyncSnapshot(snap);
          return true;
        });
      })
      .catch(function (err) {
        App.chrome.uiNote('warn', 'autosync: toggle for', what, 'did not reach the server —', err);
        return false;
      });
  }

  // Writes one stack's switch and tells the reader what happened.
  function writeStack(stack, enabled, text, options) {
    if (!App.chrome.requireOnline()) return;
    autosyncPost('stack', stack, enabled).then(function (accepted) {
      if (accepted) App.chrome.toast(text, options);
      else App.chrome.toast(`Autosync for ${stack} could not be changed. Try again.`);
    });
  }

  function resumeStack(stack) {
    writeStack(stack, true, `${stack} deploys by itself again.`);
  }

  // Harmless, so sent at once with an Undo instead of a question.
  function pauseStack(stack) {
    writeStack(stack, false, `${stack} is paused. Pushes for it wait.`, {
      actionLabel: 'Undo',
      onAction: function () {
        resumeStack(stack);
      },
    });
  }

  // A resume pressed before the first queue snapshot, run once that arrives.
  let heldResume = null;

  function holdUntilQueue(resume) {
    if (App.chrome.requireOnline()) heldResume = resume;
  }

  function queueArrived() {
    const resume = heldResume;
    heldResume = null;
    if (resume) resume();
  }

  // A waiting change deploys on resume, so that asks first.
  function askResumeStack(stack, opener) {
    const pending = waitingChanges(S.queueSnap.pending, S.rosterSnap).find(function (it) {
      return it.stack === stack;
    });
    if (!pending && !S.queueKnown) return holdUntilQueue(() => askResumeStack(stack, opener));
    if (!pending) return resumeStack(stack);
    if (!App.chrome.requireOnline()) return;
    const entry = (S.rosterSnap || []).find(function (e) {
      return e.name === stack;
    });
    opener.focus();
    App.chrome.confirm(resumeStackConfirm(entry, pending), function () {
      resumeStack(stack);
    });
  }

  // The two flows of one stack's switch; opener gets the focus back after the question.
  function toggleStack(stack, on, opener) {
    if (on) pauseStack(stack);
    else askResumeStack(stack, opener);
  }

  // Installs a snapshot unless older than the applied one: the POST response and SSE broadcast can overtake each other and snap a switch back (docs/dev/autosync-spec.md, "Snapshot ordering").
  function applyAutosyncSnapshot(snap) {
    if (!snapshotIsFresh(S.autosyncVersion, snap)) {
      App.chrome.uiNote(
        'debug',
        'autosync: dropped a stale snapshot',
        snap.version,
        '<',
        S.autosyncVersion,
      );
      return;
    }
    S.autosyncSnap = snap;
    if (typeof snap.version === 'number') S.autosyncVersion = snap.version;
    renderAutosync();
  }

  // Patches cells without touching row or switch nodes — see renderRowList.
  function patchStackRow(row, s, pos) {
    const item = S.queueByStack[s.name];
    const qpos = row.querySelector('.qpos');
    qpos.className = pos !== null ? 'qpos' : 'qpos blank';
    qpos.textContent = autosyncPosText(pos, item);
    row.querySelector('.stack-name').innerHTML =
      escapeHtml(s.name) + autosyncReasonChipHTML(s, item);
    row.querySelector('.stack-detail').innerHTML = autosyncDetailHTML(s, item, Date.now());
    const sw = row.querySelector('.sw');
    sw.classList.toggle('on', s.effective);
    sw.setAttribute('aria-checked', String(s.effective));
    sw.title = autosyncSwitchTitle(s);
  }

  // Patches in place when rows and order are unchanged, so the switch nodes stay.
  function renderRowList(el, rows) {
    const key = rows
      .map(function (r) {
        return r.stack.name;
      })
      .join('\n');
    if (el.dataset.rowKey === key && el.children.length === rows.length) {
      rows.forEach(function (r, i) {
        patchStackRow(el.children[i], r.stack, r.pos);
      });
      return;
    }
    el.dataset.rowKey = key;
    const now = Date.now();
    el.innerHTML = rows
      .map(function (r) {
        return autosyncRowHTML(r.stack, r.pos, S.queueByStack[r.stack.name], now);
      })
      .join('');
  }

  function renderAutosyncBtn() {
    const count = S.queueSnap.count || 0;
    moreBtn.classList.toggle('has-pending', count > 0);
    asBtn.classList.toggle('paused', anyPaused());
    asStateEl.textContent = autosyncRowState(S.autosyncSnap, count);
    if (S.autosyncSnap) asBtn.dataset.global = String(S.autosyncSnap.global);
    asCountEl.textContent = count;
    moreBtn.title =
      count > 0 ? `${count} stack${count === 1 ? '' : 's'} queued — autosync paused` : 'More';
  }

  function renderSub() {
    const paused = autosyncStacks().filter(function (s) {
      return !s.effective;
    }).length;
    const q = S.queueSnap.count || 0;
    if (q === 0 && paused === 0) asSub.textContent = 'All stacks in sync.';
    else if (q === 0)
      asSub.textContent = `${paused} stack${paused === 1 ? '' : 's'} paused · nothing waiting.`;
    else
      asSub.innerHTML = `<b>${q}</b> update${q === 1 ? '' : 's'} waiting · ${paused} stack${paused === 1 ? '' : 's'} paused.`;
  }

  // The first snapshot arms the switch; until then (data-ready="false") it is inert (pointer-events off in CSS), as a click could not compute the opposite value.
  function renderGlobal() {
    if (!S.autosyncSnap) return;
    asDrawer.dataset.ready = 'true';
    asGlobalSw.removeAttribute('aria-disabled');
    asGlobalSw.classList.toggle('on', S.autosyncSnap.global);
    asGlobalSw.setAttribute('aria-checked', String(S.autosyncSnap.global));
    asGlobalNote.textContent = S.autosyncSnap.global
      ? 'on · deploys apply automatically'
      : 'off · stacks pause unless individually enabled';
  }

  function peerHost() {
    return S.peersSnap && S.peersSnap.peers && S.peersSnap.peers.length ? S.selfHost : '';
  }

  function renderBanner() {
    const text = pauseBannerText(S.autosyncSnap, peerHost());
    pauseBanner.hidden = !text;
    // A live region: rewriting the same text would announce it again.
    if (pauseText.textContent !== text) pauseText.textContent = text;
  }

  // opener gets the focus back after the dialog; Safari does not focus a clicked control itself.
  function askPauseAll(opener) {
    if (!App.chrome.requireOnline()) return;
    opener.focus();
    App.chrome.confirm(pauseAllConfirm(peerHost(), ownOnCount(S.autosyncSnap)), function () {
      if (App.chrome.requireOnline()) autosyncPost('global', '', false);
    });
  }

  function resumeAll(opener) {
    if (!App.chrome.requireOnline()) return;
    const changes = waitingChanges(S.queueSnap.pending, S.rosterSnap);
    const waiting = waitingForGlobal(changes, autosyncStacks());
    const send = function () {
      if (App.chrome.requireOnline()) autosyncPost('global', '', true);
    };
    if (waiting.length === 0 && !S.queueKnown) return holdUntilQueue(() => resumeAll(opener));
    if (waiting.length === 0) return send();
    opener.focus();
    App.chrome.confirm(resumeAllConfirm(peerHost(), waiting), send);
  }

  function renderQueueList() {
    const pending = S.queueSnap.pending || [];
    asQCount.textContent = pending.length ? `(${pending.length})` : '';
    if (pending.length === 0) {
      asQueueList.dataset.rowKey = '';
      asQueueList.innerHTML = emptyStateHTML('queueNone');
      return;
    }
    renderRowList(
      asQueueList,
      pending.map(function (it) {
        const s = stackByName(it.stack) || {
          name: it.stack,
          effective: false,
          overridden: false,
          config: null,
        };
        return { stack: s, pos: it.position };
      }),
    );
  }

  function renderStackList() {
    const stacks = autosyncStacks();
    if (stacks.length === 0) {
      asStackList.dataset.rowKey = '';
      asStackList.innerHTML = emptyStateHTML('stacksNone');
      return;
    }
    renderRowList(
      asStackList,
      stacks.map(function (s) {
        return { stack: s, pos: null };
      }),
    );
  }

  // The press a finger or button holds on a stack's switch; the drawer stands still until it ends (UI_SPEC.md "Autosync").
  let heldPress = null;
  let redrawDue = false;

  // Wobble a browser still takes for a tap, in px.
  const TAP_SLOP = 15;

  // A moving drawer scrolls every frame, so this long without a scroll event means it stopped (older Safari has no scrollend).
  const SCROLL_QUIET_MS = 150;
  let scrollTimer = null;

  function noteScroll() {
    clearTimeout(scrollTimer);
    scrollTimer = setTimeout(function () {
      scrollTimer = null;
    }, SCROLL_QUIET_MS);
  }

  function startPress(e) {
    if (heldPress) releaseAfterClick();
    const sw = e.target.closest('#autosync-drawer .sw[data-stack]');
    if (sw && e.isPrimary && e.button === 0)
      heldPress = { sw: sw, touch: null, stopsScroll: scrollTimer !== null };
  }

  // A mouse click follows in the same task as its pointerup, so the redraw waits for the next one.
  function releaseAfterClick() {
    const press = heldPress;
    if (!press) return;
    const nextTask = new MessageChannel();
    nextTask.port1.onmessage = function () {
      nextTask.port1.close();
      if (heldPress === press) endPress();
    };
    nextTask.port2.postMessage(null);
  }

  function endPress() {
    heldPress = null;
    if (redrawDue) renderDrawer();
  }

  function startTouch(e) {
    if (heldPress) heldPress.touch = e.changedTouches[0];
  }

  // The browser sends a tap's click in a later task, when the rows may have moved, so the press acts here instead.
  function endTouch(e) {
    if (!heldPress || !heldPress.touch) return;
    const sw = heldPress.sw;
    const from = heldPress.touch;
    const to = e.changedTouches[0];
    e.preventDefault();
    if (heldPress.stopsScroll) return;
    const still = Math.hypot(to.clientX - from.clientX, to.clientY - from.clientY) <= TAP_SLOP;
    if (!still && document.elementFromPoint(to.clientX, to.clientY) !== sw) return;
    sw.focus({ preventScroll: true });
    sw.click();
  }

  function switchIn(list, stack) {
    return Array.from(list.querySelectorAll('.sw')).find(function (sw) {
      return sw.dataset.stack === stack;
    });
  }

  // Draws the lists; a focused switch that was replaced hands the focus to its successor.
  function renderLists() {
    const focused = document.activeElement;
    const list = [asQueueList, asStackList].find(function (el) {
      return el.contains(focused);
    });
    renderQueueList();
    renderStackList();
    if (!list || focused.isConnected) return;
    const stack = focused.dataset.stack;
    const next = switchIn(list, stack) || switchIn(asStackList, stack) || asGlobalSw;
    next.focus({ preventScroll: true });
  }

  function renderDrawer() {
    redrawDue = !!heldPress;
    if (redrawDue) return;
    renderGlobal();
    renderLists();
    renderSub();
  }

  function renderAutosync() {
    renderAutosyncBtn();
    renderDrawer();
    renderBanner();
    // The stack panel's Pause/Resume follows the same snapshots.
    App.detail.refresh();
  }

  function setDrawer(open) {
    if (open) App.chrome.closeOtherSurfaces(asDrawer);
    asDrawer.classList.toggle('open', open);
    asBtn.classList.toggle('open', open);
    asBtn.setAttribute('aria-expanded', String(open));
    // data-settled marks the end of the max-height transition (a transient scrollbar re-wraps text) so tests can wait for the drawer to stop moving (T8).
    App.chrome.markDrawerToggled(asDrawer);
    // Always open at the top: a leftover scroll offset would hide the global switch.
    if (open) asDrawer.scrollTop = 0;
    App.chrome.manageSurfaceFocus(asDrawer, moreBtn, open);
  }

  // Compact record of where a stray click landed vs. the switch it should have hit; `loading` fonts mark a mid-shift layout. Synchronous reads, so they can't perturb the race (T8).
  function missGeometry(e, sw) {
    let s = '[';
    if (typeof e.clientX === 'number') s += 'at ' + e.clientX + ',' + e.clientY + ' ';
    if (sw) {
      const r = sw.getBoundingClientRect();
      s += 'sw ' + Math.round(r.left) + ',' + Math.round(r.top);
      s += ' ' + Math.round(r.width) + 'x' + Math.round(r.height) + ' ';
    }
    return s + 'fonts ' + (document.fonts ? document.fonts.status : 'n/a') + ']';
  }

  function toggleFromEvent(e) {
    const target = e.target;
    const sw = target.closest ? target.closest('.sw[data-stack]') : null;
    if (!sw) {
      // Note only clicks inside a stack row that missed its switch, or anywhere while fonts load; other drawer surface would evict the diagnostics (T8).
      const row = target.closest ? target.closest('.stack-row') : null;
      if (row && row.querySelector('.sw[data-stack]')) {
        App.chrome.uiNote(
          'debug',
          'autosync: click inside row',
          row.getAttribute('data-stack'),
          'missed its switch — hit',
          String(target.className || target.nodeName),
          missGeometry(e, row.querySelector('.sw[data-stack]')),
        );
      } else if (document.fonts && document.fonts.status === 'loading') {
        App.chrome.uiNote(
          'debug',
          'autosync: stray click while fonts were loading — hit',
          String(target.className || target.nodeName),
          missGeometry(e, asStackList.querySelector('.sw[data-stack]')),
        );
      }
      return false;
    }
    // The dialog closes the drawer, so the focus returns to More.
    toggleStack(sw.getAttribute('data-stack'), sw.classList.contains('on'), moreBtn);
    return true;
  }

  function init() {
    App.chrome.trackDrawerSettle(asDrawer);
    App.chrome.trapFocus(asDrawer);

    asBtn.addEventListener('click', function () {
      setDrawer(!asDrawer.classList.contains('open'));
    });

    asGlobalSw.addEventListener('click', function () {
      if (!S.autosyncSnap) return;
      // The dialog closes the drawer, so the focus returns to More.
      if (S.autosyncSnap.global) askPauseAll(moreBtn);
      else resumeAll(moreBtn);
    });
    asGlobalSw.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        if (!e.repeat) asGlobalSw.click();
      }
    });

    document.getElementById('pause-banner-resume').addEventListener('click', function (e) {
      resumeAll(e.currentTarget);
    });

    asDrawer.addEventListener('click', function (e) {
      toggleFromEvent(e);
    });
    asDrawer.addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      // A held key repeats; only its first press counts.
      if (e.repeat && e.target.closest('.sw[data-stack]')) e.preventDefault();
      else if (toggleFromEvent(e)) e.preventDefault();
    });
    // On the document in the capture phase: a press can end anywhere.
    ['pointerup', 'pointercancel', 'contextmenu'].forEach(function (type) {
      document.addEventListener(type, releaseAfterClick, true);
    });
    // A press that ends in another window sends no pointerup here.
    window.addEventListener('blur', releaseAfterClick);
    document.addEventListener('pointerdown', startPress, true);
    asDrawer.addEventListener('scroll', noteScroll, { passive: true });
    asDrawer.addEventListener('touchstart', startTouch, { passive: true });
    asDrawer.addEventListener('touchend', endTouch);

    App.chrome.registerSurface({
      surface: asDrawer,
      isOpen: function () {
        return asDrawer.classList.contains('open');
      },
      close: function () {
        setDrawer(false);
      },
      within: [asDrawer, asBtn, moreBtn],
    });

    renderAutosync();
  }

  return {
    applyAutosyncSnapshot,
    renderAutosync,
    setDrawer,
    askResumeStack,
    toggleStack,
    queueArrived,
    init,
  };
})();
