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
  const asFilter = document.getElementById('autosync-filter');
  const asFilterWrap = document.getElementById('autosync-filter-wrap');
  const asFilterClear = document.getElementById('autosync-filter-clear');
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

  // A waiting change deploys on resume, so that asks first.
  function askResumeStack(stack) {
    const pending = S.queueByStack[stack];
    if (!pending) return resumeStack(stack);
    const entry = (S.rosterSnap || []).find(function (e) {
      return e.name === stack;
    });
    // The dialog closes the drawer, so the focus returns to More.
    moreBtn.focus();
    App.chrome.confirm(resumeStackConfirm(entry, pending), function () {
      resumeStack(stack);
    });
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

  // Patches in place when rows and order are unchanged: a snapshot landing between mousedown and mouseup on a replaced switch makes the click fire on the common ancestor, and the toggle is lost.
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
    opener.focus();
    App.chrome.confirm(pauseAllConfirm(peerHost(), ownOnCount(S.autosyncSnap)), function () {
      autosyncPost('global', '', false);
    });
  }

  function resumeAll(opener) {
    const waiting = waitingForGlobal(S.queueSnap.pending, autosyncStacks());
    const send = function () {
      autosyncPost('global', '', true);
    };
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
    const query = (asFilter.value || '').trim().toLowerCase();
    asFilterWrap.classList.toggle('has-value', query.length > 0);
    const stacks = autosyncStacks();
    const list = stacks.filter(function (s) {
      return s.name.toLowerCase().indexOf(query) !== -1;
    });
    if (list.length === 0) {
      asStackList.dataset.rowKey = '';
      asStackList.innerHTML = stacks.length
        ? emptyHTML('filtered', filterEmptyText(asFilter.value.trim(), []), '', 'Clear filters')
        : emptyStateHTML('stacksNone');
      return;
    }
    renderRowList(
      asStackList,
      list.map(function (s) {
        return { stack: s, pos: null };
      }),
    );
  }

  function renderAutosync() {
    renderAutosyncBtn();
    renderGlobal();
    renderQueueList();
    renderStackList();
    renderSub();
    renderBanner();
  }

  function setDrawer(open) {
    if (open) App.chrome.closeOtherSurfaces(asDrawer);
    asDrawer.classList.toggle('open', open);
    asBtn.classList.toggle('open', open);
    asBtn.setAttribute('aria-expanded', String(open));
    // data-settled marks the end of the max-height transition (a transient scrollbar re-wraps text) so tests can wait for the drawer to stop moving (T8).
    asDrawer.dataset.settled = 'false';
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
    const stack = sw.getAttribute('data-stack');
    if (sw.classList.contains('on')) pauseStack(stack);
    else askResumeStack(stack);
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
        asGlobalSw.click();
      }
    });

    document.getElementById('pause-banner-resume').addEventListener('click', function (e) {
      resumeAll(e.currentTarget);
    });

    asDrawer.addEventListener('click', function (e) {
      toggleFromEvent(e);
    });
    asDrawer.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        if (toggleFromEvent(e)) e.preventDefault();
      }
    });

    asFilter.addEventListener('input', renderStackList);
    asFilter.addEventListener('keydown', function (e) {
      if (e.key === 'Escape' && asFilter.value) {
        e.stopPropagation();
        asFilter.value = '';
        renderStackList();
      }
    });
    asStackList.addEventListener('click', function (e) {
      if (!e.target.closest('[data-empty-action]')) return;
      asFilter.value = '';
      renderStackList();
      asFilter.focus();
    });
    asFilterClear.addEventListener('click', function () {
      asFilter.value = '';
      renderStackList();
      asFilter.focus();
    });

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

  return { applyAutosyncSnapshot, renderAutosync, setDrawer, init };
})();
