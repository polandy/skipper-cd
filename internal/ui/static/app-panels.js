// app-panels.js — bound row panels (diff, files, heal, deploy history ADR-0033, containers/health ADR-0027/0031, setup, logs tab) plus the app-link popover and stack icon that open them (docs/dev/ui-design-concept.md).
// Attached as App.panels (ADR-0035); loads before every view and reads only the store and per-host resolvers.
App.panels = (function () {
  const S = App.state;
  const { healthMapFor, healthwatchMapFor, repoWebURLFor, updatesFor, stackUpdatesFor } =
    App.resolve;

  // Open app-link popover's wrapper (one at a time); a stale reference fails .contains() and self-clears.
  let openLinkWrap = null;

  const CHECK_ICON = iconHTML('action-check');

  // Closes whichever popover was open, including wrap itself (a second click closes).
  function toggleAppLinkPopover(wrap) {
    const wasOpen = wrap === openLinkWrap;
    closeAppLinkPopover();
    if (!wasOpen) {
      wrap.classList.add('open');
      openLinkWrap = wrap;
    }
  }
  function closeAppLinkPopover() {
    if (openLinkWrap) openLinkWrap.classList.remove('open');
    openLinkWrap = null;
  }
  // A re-render drops an open popover without closing it.
  function appLinkPopoverOpen() {
    return !!openLinkWrap && openLinkWrap.isConnected;
  }

  // The log view shows only the local repo's deploys.
  function renderDiffPanel(diffs, commits) {
    const el = document.createElement('div');
    el.className = 'diff-panel';
    el.dataset.testid = 'diff-panel';
    el.innerHTML = diffPanelHTML(diffs, commits, null, S.repoWebURL);
    return el;
  }

  // Warn notice, not danger (T4.16): the deploy is fine, only the panel fetch failed. onRetry re-runs the caller's fetch; the announcer voices it.
  // words: an optional second line and the button's own label.
  function createLoadError(message, onRetry, words) {
    const { sub, label, quiet } = words || {};
    const tmp = document.createElement('div');
    tmp.innerHTML = noticeHTML(message, {
      tone: 'warn',
      testid: 'load-error',
      action: btnHTML(label || 'Retry', {
        tone: 'warn',
        icon: iconHTML('action-retry'),
        attrs: ` data-testid="load-retry" aria-label="${escapeAttr(label || 'Retry loading')}"`,
      }),
    });
    const el = tmp.firstChild;
    const text = el.querySelector('.notice-text');
    if (sub) {
      const line = document.createElement('span');
      line.dataset.noticeSub = '';
      line.textContent = sub;
      text.appendChild(line);
    }
    if (!quiet) App.chrome.announceOutcome(message);
    const btn = el.querySelector('[data-testid="load-retry"]');
    btn.addEventListener('click', function () {
      if (btn.disabled) return;
      btn.disabled = true;
      btn.setAttribute('aria-busy', 'true');
      text.textContent = RETRY_BUSY_LABEL;
      onRetry(el);
    });
    return el;
  }

  const diffCache = {};

  // callback(diffs, commits, err): err separates a real fetch failure (T4.16) from a legitimate "no diff recorded".
  function fetchDiffs(eventId, callback) {
    if (diffCache[eventId]) {
      callback(diffCache[eventId].diffs, diffCache[eventId].commits, false);
      return;
    }
    fetch('/api/events/' + eventId + '/diffs')
      .then(function (r) {
        if (r.ok) return r.json();
        if (r.status === 404) return null; // genuine no-diff; anything else is a load error
        throw new Error('HTTP ' + r.status);
      })
      .then(function (data) {
        if (data && data.diffs) {
          diffCache[eventId] = { diffs: data.diffs, commits: data.commits || null };
          callback(data.diffs, diffCache[eventId].commits, false);
        } else if (data) {
          callback({}, data.commits || null, false); // kept, but no file diff recorded
        } else {
          callback(null, null, false);
        }
      })
      .catch(function () {
        callback(null, null, true);
      });
  }

  // host names a peer, '' this one; a peer's diff goes through the primary's proxy. Same callback as fetchDiffs.
  function fetchDeployDiff(host, eventId, callback) {
    if (!host) {
      fetchDiffs(eventId, callback);
      return;
    }
    fetch(
      '/api/peers/' +
        encodeURIComponent(host) +
        '/events/' +
        encodeURIComponent(eventId) +
        '/diffs',
    )
      .then(function (r) {
        if (r.ok) return r.json();
        if (r.status === 404) return null;
        throw new Error('HTTP ' + r.status);
      })
      .then(function (data) {
        if (data) callback(data.diffs || {}, data.commits || null, false);
        else callback(null, null, false);
      })
      .catch(function () {
        callback(null, null, true);
      });
  }

  // The one difference view; `shown` is what it is open for, or null.
  const diffDialog = document.getElementById('diff-dialog');
  const diffBody = document.getElementById('diff-body');
  let shown = null;

  // view: stack, host ('' = this one), entry, repoBase, peer ({host, url} or null), ctx, opener, onClose.
  function openDifference(view) {
    App.chrome.closeOtherSurfaces(diffDialog);
    shown = view;
    document.getElementById('diff-title').textContent = view.stack + ': Git and running';
    const load = !!view.entry.pending_change && !view.peer;
    paintDifference(view, null, load ? 'loading' : 'ready');
    if (!diffDialog.open) diffDialog.showModal();
    diffBody.scrollTop = 0;
    document.getElementById('diff-done').focus();
    if (load) loadDifference(view);
  }

  function paintDifference(view, detail, state) {
    diffBody.innerHTML = differenceHTML(differenceModel(view.entry, detail, view.ctx), state, {
      repoBase: view.repoBase,
      peer: view.peer,
    });
    diffBody.querySelectorAll('.diff-file-header').forEach(function (h) {
      h.tabIndex = 0;
      h.setAttribute('role', 'button');
      h.setAttribute('aria-expanded', String(h.classList.contains('expanded')));
    });
  }

  // An answer for a view that was closed or replaced meanwhile is dropped.
  function loadDifference(view) {
    fetch('/api/v1/stacks/' + encodeURIComponent(view.stack) + '/pending')
      .then(function (r) {
        if (r.ok) return r.json();
        if (r.status === 404) return null;
        throw new Error('HTTP ' + r.status);
      })
      .then(function (detail) {
        if (shown !== view) return;
        paintDifference(view, detail, detail ? 'ready' : 'gone');
      })
      .catch(function () {
        if (shown !== view) return;
        paintDifference(view, null, 'error');
        diffBody.querySelector('[data-testid="diff-state"]').appendChild(
          createLoadError(
            'Could not load what would change.',
            function () {
              document.getElementById('diff-done').focus(); // the busy button drops focus
              loadDifference(view);
            },
            { label: 'Try again' },
          ),
        );
      });
  }

  const differenceShown = () => shown;

  function closeDifference() {
    if (diffDialog.open) diffDialog.close();
  }

  // Only for a view that is no longer open.
  function differenceClosed() {
    if (!shown) return;
    const view = shown;
    shown = null;
    diffBody.innerHTML = '';
    const opener = view.opener();
    if (opener) opener.focus({ preventScroll: true });
    view.onClose();
  }

  // The reader's own way out: the dialog, the focus and the address change in one step.
  function dismissDifference() {
    closeDifference();
    differenceClosed();
  }

  function initDifference() {
    // As the confirm dialog: the document's key handlers must not see keys typed here.
    diffDialog.addEventListener('keydown', function (e) {
      e.stopPropagation();
      if ((e.key === 'Enter' || e.key === ' ') && e.target.matches('.diff-file-header')) {
        e.preventDefault();
        e.target.click();
      }
    });
    diffDialog.addEventListener('click', function (e) {
      // The content fills the dialog, so a click on the element itself is the backdrop.
      if (e.target === diffDialog) dismissDifference();
      else if (App.logs.handleDiffToggle(e.target)) {
        const header = e.target.closest('.diff-file-header');
        if (header) header.setAttribute('aria-expanded', header.matches('.expanded'));
      }
    });
    document.getElementById('diff-close').addEventListener('click', dismissDifference);
    document.getElementById('diff-done').addEventListener('click', dismissDifference);
    diffDialog.addEventListener('cancel', function (e) {
      e.preventDefault();
      dismissDifference();
    });
    // The net for closeDifference; queued, so a view reopened meanwhile stays.
    diffDialog.addEventListener('close', () => diffDialog.open || differenceClosed());
  }

  function hookPhaseNode(hr) {
    const phase = document.createElement('span');
    phase.className = 'hook-phase';
    phase.dataset.testid = 'hook-phase';
    phase.innerHTML = hookPhaseHTML(hr);
    return phase;
  }

  function rolloutPhaseNode(rr) {
    const phase = document.createElement('span');
    phase.className = 'rollout-phase';
    phase.dataset.testid = 'rollout-phase';
    phase.innerHTML = rolloutPhaseHTML(rr);
    return phase;
  }

  function iconURL(stack) {
    return '/api/icons/' + encodeURIComponent(stack);
  }

  // Falls back to a monogram if the image request fails.
  // Chips built before the first stacks snapshot (history replays first) wait for it, so no_icon can veto the request.
  const pendingIcons = [];

  function flushPendingIcons() {
    pendingIcons.splice(0).forEach(function (p) {
      if (p.chip.isConnected) populateIcon(p.chip, p.stack);
    });
  }

  function populateIcon(chip, stack) {
    if (!chip) return;
    if (!S.rosterKnown) {
      iconFallback(chip, stack);
      pendingIcons.push({ chip: chip, stack: stack });
      return;
    }
    // The stacks snapshot flags stacks known to have no icon: no request, no 404.
    const entry = S.rosterSnap.find(function (r) {
      return r.name === stack;
    });
    if (entry && entry.no_icon) {
      iconFallback(chip, stack);
      return;
    }
    chip.classList.remove('mono');
    chip.textContent = '';
    const img = document.createElement('img');
    img.alt = '';
    img.loading = 'lazy';
    img.addEventListener('error', function () {
      iconFallback(chip, stack);
    });
    img.src = iconURL(stack);
    chip.appendChild(img);
  }

  function iconFallback(chip, stack) {
    chip.classList.add('mono');
    chip.textContent = (stack || '?').charAt(0);
  }

  // Counter for raw-list ids (see the fold toggle); panels rebuild on each open, so it only grows.
  let auditHistorySeq = 0;

  // Not cached: history grows with every deploy. err is true on a real fetch failure (T4.16), not an empty history.
  function fetchAudit(stack, callback) {
    fetch('/api/audit?stack=' + encodeURIComponent(stack))
      .then(function (r) {
        if (r.ok) return r.json();
        if (r.status === 404) return [];
        throw new Error('HTTP ' + r.status);
      })
      .then(function (records) {
        callback(records || [], false);
      })
      .catch(function () {
        callback(null, true);
      });
  }

  const DIFF_LOAD_ERROR = 'Could not load what changed.';

  // What one open stack detail keeps of its History tab across rebuilds: the open entry, the unfolded list, fetched diffs.
  function historyView() {
    return { open: '', raw: false, diffs: {}, expanded: {}, records: [], panels: [] };
  }

  // Returns the panel at once with a loading line; the closed-while-loading guard keeps a slow fetch from resurrecting it. A peer passes {records, base} (no fetch).
  function createAuditPanel(stack, peer, view, host) {
    const el = document.createElement('div');
    el.className = 'audit-panel';
    el.dataset.testid = 'audit-panel';
    el.dataset.auditFor = stack;
    el.innerHTML =
      `<div class="ap-head"><span class="ap-count"></span></div>` +
      emptyStateHTML('historyLoading');
    const ctx = { stack: stack, host: host, view: view, base: peer ? peer.base : S.repoWebURL };
    view.panels = view.panels.filter(function (p) {
      return p.el.isConnected;
    });
    view.panels.push({ el: el, ctx: ctx });
    el.addEventListener('click', function (e) {
      onHistoryClick(e, el, ctx);
    });
    if (peer) {
      renderAuditRecords(el, ctx, peer.records, false);
      return el;
    }
    fetchAudit(stack, function (records, err) {
      if (!el.parentNode) return;
      renderAuditRecords(el, ctx, records, err);
    });
    return el;
  }

  function onHistoryClick(e, el, ctx) {
    const view = ctx.view;
    const header = e.target.closest('.diff-file-header');
    if (header) {
      const at = Array.from(header.closest('.ar-body').querySelectorAll('.diff-file-header'));
      const files = (view.expanded[view.open] = view.expanded[view.open] || {});
      files[at.indexOf(header)] = header.classList.toggle('expanded');
      return;
    }
    const toggle = e.target.closest('[data-fold-toggle]');
    const fold = e.target.closest('.ar-fold');
    const entry = e.target.closest('[data-entry]');
    if (toggle || fold) {
      e.stopPropagation(); // the document's fold delegate would toggle a second time
      view.raw = fold ? true : !view.raw;
      paintHistory(el, ctx);
      // The tapped fold line is hidden now: land on the run it stood for.
      if (fold)
        el.querySelector('.ap-raw [data-entry="' + CSS.escape(fold.dataset.first) + '"]').focus();
      return;
    }
    if (!entry) return;
    const key = entry.dataset.entry;
    view.open = view.open === key ? '' : key;
    const rec = openRecord(view);
    const diff = view.diffs[key];
    if (rec && rec.id && rec.changed_files && (!diff || diff.state === 'error')) {
      loadHistoryDiff(ctx, rec);
    } else {
      repaintHistory(view);
    }
  }

  function openRecord(view) {
    return view.records.find(function (r) {
      return historyEntryKey(r) === view.open;
    });
  }

  function loadHistoryDiff(ctx, rec) {
    const view = ctx.view;
    const key = historyEntryKey(rec);
    view.diffs[key] = { state: 'loading' };
    repaintHistory(view);
    fetchDeployDiff(ctx.host, rec.id, function (diffs, commits, err) {
      if (err) {
        view.diffs[key] = { state: 'error' };
        App.chrome.announceOutcome(DIFF_LOAD_ERROR);
      } else if (diffs) {
        view.diffs[key] = { state: 'ok', diffs: diffs, commits: commits };
      } else {
        view.diffs[key] = { state: 'gone' };
      }
      repaintHistory(view);
    });
  }

  function repaintHistory(view) {
    view.panels.forEach(function (p) {
      if (p.el.isConnected) paintHistory(p.el, p.ctx);
    });
  }

  // Puts the fold state and the one opened body into the rendered entries; the entry buttons stay, so focus does.
  function paintHistory(el, ctx) {
    const view = ctx.view;
    const hist = el.querySelector('.ap-history');
    if (hist) {
      hist.classList.toggle('show-raw', view.raw);
      const btn = hist.querySelector('[data-fold-toggle]');
      btn.setAttribute('aria-expanded', String(view.raw));
      btn.querySelector('.btn-lbl').textContent = view.raw
        ? btn.dataset.foldLabel
        : btn.dataset.label;
    }
    el.querySelectorAll('.ar-body').forEach(function (b) {
      b.remove();
    });
    el.querySelectorAll('[data-entry]').forEach(function (b) {
      b.setAttribute('aria-expanded', 'false');
    });
    const rec = openRecord(view);
    if (!rec) return;
    const list = hist ? hist.querySelector(view.raw ? '.ap-raw' : '.ap-folded') : el;
    const entry = list.querySelector('[data-entry="' + CSS.escape(view.open) + '"]');
    if (!entry) return; // folded away
    entry.setAttribute('aria-expanded', 'true');
    const fetchable = rec.id && rec.changed_files;
    const diff = fetchable ? view.diffs[view.open] : undefined;
    const html = historyDetailHTML(rec, {
      repoBase: ctx.base,
      drift: ctx.host ? [] : App.deploys.healDrift(rec.id),
      diff: diff,
    });
    if (!html) return;
    const body = document.createElement('div');
    body.className = 'ar-body';
    body.dataset.testid = 'history-detail';
    body.innerHTML = html;
    if (diff && diff.state === 'error') {
      body.querySelector('.ar-diff').appendChild(
        createLoadError(
          DIFF_LOAD_ERROR,
          function () {
            entry.focus({ preventScroll: true }); // the repaint drops this button
            loadHistoryDiff(ctx, rec);
          },
          { label: 'Try again', quiet: true },
        ),
      );
    }
    const files = view.expanded[view.open] || {};
    body.querySelectorAll('.diff-file-header').forEach(function (h, i) {
      if (i in files) h.classList.toggle('expanded', files[i]);
    });
    entry.after(body);
  }

  // The Logs tab: the slot App.clog.mount fills, or why there is nothing to read.
  function createLogsPanel(stack, host, health) {
    const el = document.createElement('div');
    el.dataset.testid = 'logs-tab';
    const none =
      !health || health.status === 'unknown'
        ? 'Container state not known.'
        : 'No container to read a log from.';
    el.innerHTML = health?.services?.length
      ? `<div data-clog-slot data-clog-stack="${escapeAttr(stack)}" data-clog-host="${escapeAttr(host)}"></div>`
      : emptyHTML('none', none);
    return el;
  }

  // The Setup tab; data rides the `stacks` snapshot (no fetch).
  function createSetupPanel(stack, rows, base) {
    const el = document.createElement('div');
    el.className = 'dp-setup';
    el.innerHTML = setupHTML(stack, rows, base === undefined ? S.repoWebURL : base);
    return el;
  }

  function renderAuditRecords(el, ctx, records, err) {
    // Fetch failed: warn notice with retry (T4.16); :has(> .notice) flattens the panel bar.
    if (err) {
      el.innerHTML = '';
      el.appendChild(
        createLoadError("Couldn't load deploy history.", function () {
          el.innerHTML =
            '<div class="ap-head"><span class="ap-count"></span></div>' +
            emptyStateHTML('historyLoading');
          fetchAudit(ctx.stack, function (recs, e) {
            if (!el.parentNode) return;
            renderAuditRecords(el, ctx, recs, e);
          });
        }),
      );
      return;
    }
    ctx.view.records = records;
    ctx.view.open = keptEntry(ctx.view.open, records);
    const count = el.querySelector('.ap-count');
    if (count) count.textContent = auditCountText(records.length);
    if (!records.length) {
      const empty = el.querySelector('.empty');
      if (empty) empty.outerHTML = emptyStateHTML('historyNone');
      return;
    }
    // aria-controls needs a document-unique id: several rows can hold an open history, so the stack name won't do.
    const body = auditRowsHTML(records, S.absoluteTime, { id: 'a' + ++auditHistorySeq });
    const head = el.querySelector('.ap-head');
    el.innerHTML = '';
    if (head) el.appendChild(head);
    el.insertAdjacentHTML('beforeend', body);
    paintHistory(el, ctx);
    const open = openRecord(ctx.view);
    if (open && open.id && open.changed_files && !ctx.view.diffs[ctx.view.open]) {
      loadHistoryDiff(ctx, open);
    }
  }

  // A counter, not stack+service: one service can hold an open panel on two surfaces, and ids must be document-unique.
  let healthHistorySeq = 0;

  // host omitted or the primary = live local snapshot; a peer name reads its fanned-in health (ADR-0048), and its log button streams via the peer-logs proxy.
  function createHealthPanel(stack, host, deviation) {
    const el = document.createElement('div');
    el.className = 'health-panel';
    el.dataset.testid = 'health-panel';
    el.dataset.healthFor = stack;
    if (host) el.dataset.host = host;
    const h = healthMapFor(host)[stack];
    const status = (h && h.status) || 'unknown';
    el.dataset.health = status; // drives the shared --hc colour (variant A)
    // The stack's update-check map (ADR-0054).
    const upd = stackUpdatesFor(stack, host) || {};
    const updMeta = updateCheckMetaHTML(
      Object.keys(upd).length,
      (updatesFor(host) || {}).checked_at,
      Date.now(),
      ((updatesFor(host) || {}).failed || {})[stack],
    );
    const head =
      `<div class="health-panel-head">` +
      `<span class="hp-head-label">Health</span>` +
      `<span class="hp-head-who">${escapeHtml(stack)}</span>` +
      updMeta +
      (Object.keys(upd).length
        ? btnHTML('See updates', { size: 'sm', attrs: ' data-action="see-updates"' })
        : '') +
      `<span class="hp-head-pill"><span class="hdot"></span>${escapeHtml(status)}</span>` +
      `</div>`;
    const svcs = (h && h.services) || [];
    const changed = changedServices(deviation, svcs);
    const needs = (service, rowless) =>
      App.needs.serviceLine(host, stack, service, upd[service], rowless);
    // Updated services without a container still say what they need, named unless the difference row does.
    const needsRowless = Object.keys(upd)
      .filter((service) => !svcs.some((s) => s.name === service))
      .filter((service) => !changed.rowless.some((r) => r.service === service))
      .sort()
      .map((service) => needs(service, true));
    const rowless = changed.rowless
      .map((r) => svcRowlessHTML(r.service, r.items) + needs(r.service, false))
      .concat(needsRowless)
      .join('');
    if (!svcs.length) {
      el.innerHTML = head + (rowless || emptyStateHTML('servicesNone'));
      return el;
    }
    // Versions get a column only when the snapshot carries images; otherwise an empty column indents every line.
    const withVersions = svcs.some(function (s) {
      return !!s.image;
    });
    if (withVersions) el.classList.add('has-versions');
    el.innerHTML =
      head +
      svcs
        .map(function (s, i) {
          // After the service's last container, so replicas get one line.
          const line = svcs.slice(i + 1).some((o) => o.name === s.name)
            ? ''
            : svcChangedHTML(s.name, changed.lines[s.name]) + needs(s.name, false);
          // One status per line (backend class, healthClass fallback); the raw `health:` value is never shown, it duplicates the status.
          const st = s.status || healthClass(s);
          // Health watch: current phase age + status timeline (ADR-0031).
          const phases = (healthwatchMapFor(host)[stack] || {})[s.name];
          const age =
            phases && phases.length
              ? ` <span class="hp-for">· ${escapeHtml(phaseDuration(Date.now() - new Date(phases[0].since).getTime()))}</span>`
              : '';
          // On-demand services are labelled so their stopped state reads as intended idle.
          const state = s.on_demand ? s.state + ' · on-demand' : s.state;
          const svcTitle = s.on_demand
            ? tapTipAttr(
                'on-demand container: stopped by skipper after the deploy, started by the scheduler on request',
              )
            : '';
          // Same version chip as Deploys/roster; an empty cell without an image keeps lines aligned.
          const ver = withVersions
            ? `<span class="hp-ver" data-testid="health-version">${s.image ? serviceVersionHTML(s.name, s.image, false, upd[s.name]) : ''}</span>`
            : '';
          return (
            `<div class="hp-svc" data-testid="health-service"${svcTitle}>` +
            `<span class="hp-name">${escapeHtml(s.name)}</span>` +
            ver +
            `<span class="hp-state">${escapeHtml(state)}</span>` +
            `<span class="hp-status" data-health="${escapeAttr(st)}"><span class="hdot"></span>${escapeHtml(st)}${age}</span>` +
            clogBtnHTML(stack, s.name, host) +
            `</div>` +
            line +
            healthHistoryHTML(phases, repoWebURLFor(host), Date.now(), {
              onDemand: !!s.on_demand,
              id: 'h' + ++healthHistorySeq,
            })
          );
        })
        .join('') +
      rowless;
    return el;
  }

  function init() {
    initDifference();
    document.addEventListener('click', function (e) {
      if (openLinkWrap && !openLinkWrap.contains(e.target)) closeAppLinkPopover();
    });
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') {
        closeAppLinkPopover();
      }
    });

    // Fold toggle: one delegated listener covers every surface (rows, roster card, peer detail); panels rebuild on each open and sit outside any row, so no row-toggle handler sees the click.
    document.addEventListener('click', function (e) {
      const btn = e.target.closest && e.target.closest('[data-fold-toggle]');
      if (!btn) return;
      const hist = btn.closest('.hp-history, .ap-history');
      if (!hist) return;
      const raw = hist.classList.toggle('show-raw');
      btn.setAttribute('aria-expanded', String(raw));
      btn.querySelector('.btn-lbl').textContent = raw ? btn.dataset.foldLabel : btn.dataset.label;
    });
  }

  return {
    CHECK_ICON,
    toggleAppLinkPopover,
    closeAppLinkPopover,
    appLinkPopoverOpen,
    renderDiffPanel,
    createLoadError,
    openDifference,
    closeDifference,
    differenceShown,
    fetchDiffs,
    fetchDeployDiff,
    historyView,
    hookPhaseNode,
    rolloutPhaseNode,
    populateIcon,
    flushPendingIcons,
    createAuditPanel,
    createLogsPanel,
    createSetupPanel,
    createHealthPanel,
    init,
  };
})();
