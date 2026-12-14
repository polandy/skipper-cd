// app-panels.js — bound row panels (diff, files, heal, deploy history ADR-0033, containers/health ADR-0027/0031, hooks ADR-0038, watched files) plus the app-link popover and stack icon that open them (docs/dev/ui-design-concept.md).
// Attached as App.panels (ADR-0035); loads before every view and reads only the store and per-host resolvers.
App.panels = (function () {
  const S = App.state;
  const { healthMapFor, healthwatchMapFor, repoWebURLFor, updatesFor, stackUpdatesFor } =
    App.resolve;

  // Open app-link popover's wrapper (one at a time); a stale reference fails .contains() and self-clears.
  let openLinkWrap = null;

  const CHECK_ICON =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M5 13l4 4L19 7"/></svg>';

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

  // The log view shows only the local repo's deploys.
  function renderDiffPanel(diffs, commits) {
    const el = document.createElement('div');
    el.className = 'diff-panel';
    el.dataset.testid = 'diff-panel';
    el.innerHTML = diffPanelHTML(diffs, commits, null, S.repoWebURL);
    return el;
  }

  // Amber, not red, "couldn't load" line (T4.16): the deploy is fine, only the panel fetch failed. onRetry re-runs the caller's fetch.
  function createLoadError(message, onRetry) {
    const el = document.createElement('div');
    el.className = 'load-error';
    el.dataset.testid = 'load-error';
    el.innerHTML =
      '<svg class="le-ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true">' +
      '<path d="M12 8v5"/><circle cx="12" cy="16.6" r="1" fill="currentColor" stroke="none"/>' +
      '<path d="M10.3 3.9 2.7 17a2 2 0 0 0 1.7 3h15.2a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z" stroke-linejoin="round"/>' +
      '</svg>' +
      '<span class="le-msg">' +
      escapeHtml(message) +
      '</span>' +
      btnHTML('Retry', {
        tone: 'warn',
        icon: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/></svg>',
        attrs: ' data-testid="load-retry" aria-label="Retry loading"',
      });
    const btn = el.querySelector('[data-testid="load-retry"]');
    btn.addEventListener('click', function () {
      if (btn.disabled) return;
      btn.disabled = true;
      btn.setAttribute('aria-busy', 'true');
      el.querySelector('.le-msg').textContent = RETRY_BUSY_LABEL;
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
        } else {
          callback(null, null, false);
        }
      })
      .catch(function () {
        callback(null, null, true);
      });
  }

  function hooksFor(stack) {
    const e = S.rosterSnap.find(function (r) {
      return r.name === stack;
    });
    return e && e.hooks ? e.hooks : null;
  }
  function rolloutFor(stack) {
    const e = S.rosterSnap.find(function (r) {
      return r.name === stack;
    });
    return e && e.rollout ? e.rollout : null;
  }
  // hooks is optional: a peer's panel passes the peer's roster entry hooks.
  function createHooksPanel(stack, hooks) {
    hooks = hooks || hooksFor(stack) || {};
    const group = function (title, cmds) {
      if (!cmds || !cmds.length) return '';
      const lines = cmds
        .map(function (c) {
          return `<div class="hooks-cmd" data-testid="hooks-cmd"><span class="hk-prompt">$</span> ${escapeHtml(c)}</div>`;
        })
        .join('');
      return `<div class="hooks-group"><div class="hk-title">${title}<span class="hk-num">${cmds.length}</span></div>${lines}</div>`;
    };
    const panel = document.createElement('div');
    panel.className = 'hooks-panel bound';
    panel.dataset.testid = 'hooks-panel';
    panel.innerHTML =
      `<div class="hooks-head"><span class="hk-stack">${escapeHtml(stack)}</span><span class="hk-label">deploy hooks</span></div>` +
      group('pre_deploy', hooks.pre_deploy) +
      group('post_deploy', hooks.post_deploy);
    return panel;
  }

  // The services a zero-downtime rollout cuts over (ADR-0040); rollout is optional like hooks.
  function createRolloutPanel(stack, rollout) {
    rollout = rollout || rolloutFor(stack) || {};
    const panel = document.createElement('div');
    panel.className = 'rollout-panel bound';
    panel.dataset.testid = 'rollout-panel';
    panel.innerHTML = rolloutPanelHTML(stack, rollout);
    return panel;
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

  // Returns the panel at once with a loading line; the closed-while-loading guard keeps a slow fetch from resurrecting it. A peer passes {records, base} (no fetch).
  function createAuditPanel(stack, peer) {
    const el = document.createElement('div');
    el.className = 'audit-panel';
    el.dataset.testid = 'audit-panel';
    el.dataset.auditFor = stack;
    el.innerHTML =
      `<div class="ap-head"><span class="ap-count"></span></div>` +
      emptyStateHTML('historyLoading');
    if (peer) {
      renderAuditRecords(el, stack, peer.records, false, peer.base);
      return el;
    }
    fetchAudit(stack, function (records, err) {
      if (!el.parentNode) return;
      renderAuditRecords(el, stack, records, err);
    });
    return el;
  }

  // Change-detection panel: the input files whose hashes decide a redeploy, and the commit nothing changed since. Data rides the `stacks` snapshot (no fetch); a peer passes {entry, base}.
  function createWatchedPanel(stack, peer) {
    const entry = peer
      ? peer.entry
      : S.rosterSnap.find(function (r) {
          return r.name === stack;
        }) || {};
    const el = document.createElement('div');
    el.className = 'watched-panel';
    el.dataset.testid = 'watched-panel';
    el.dataset.watchedFor = stack;
    el.innerHTML = watchedPanelHTML(entry, peer ? peer.base : S.repoWebURL);
    return el;
  }

  function renderAuditRecords(el, stack, records, err, base) {
    // Fetch failed: amber load-error with retry (T4.16); :has(> .load-error) flattens the panel bar.
    if (err) {
      el.innerHTML = '';
      el.appendChild(
        createLoadError("Couldn't load deploy history.", function () {
          el.innerHTML =
            '<div class="ap-head"><span class="ap-count"></span></div>' +
            emptyStateHTML('historyLoading');
          fetchAudit(stack, function (recs, e) {
            if (!el.parentNode) return;
            renderAuditRecords(el, stack, recs, e);
          });
        }),
      );
      return;
    }
    const count = el.querySelector('.ap-count');
    if (count) count.textContent = auditCountText(records.length);
    if (!records.length) {
      const empty = el.querySelector('.empty');
      if (empty) empty.outerHTML = emptyStateHTML('historyNone');
      return;
    }
    // aria-controls needs a document-unique id: several rows can hold an open history, so the stack name won't do.
    const body = auditRowsHTML(records, base === undefined ? S.repoWebURL : base, S.absoluteTime, {
      id: 'a' + ++auditHistorySeq,
    });
    const head = el.querySelector('.ap-head');
    el.innerHTML = '';
    if (head) el.appendChild(head);
    el.insertAdjacentHTML('beforeend', body);
  }

  // A counter, not stack+service: one service can hold an open panel on two surfaces, and ids must be document-unique.
  let healthHistorySeq = 0;

  // host omitted or the primary = live local snapshot; a peer name reads its fanned-in health (ADR-0048), and its log button streams via the peer-logs proxy.
  function createHealthPanel(stack, host) {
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
    );
    const head =
      `<div class="health-panel-head">` +
      `<span class="hp-head-label">Health</span>` +
      `<span class="hp-head-who">${escapeHtml(stack)}</span>` +
      updMeta +
      `<span class="hp-head-pill"><span class="hdot"></span>${escapeHtml(status)}</span>` +
      `</div>`;
    const svcs = (h && h.services) || [];
    if (!svcs.length) {
      el.innerHTML = head + emptyStateHTML('servicesNone');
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
        .map(function (s) {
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
            ? ' title="on-demand container: stopped by skipper after the deploy, started by the scheduler on request"'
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
            healthHistoryHTML(phases, repoWebURLFor(host), Date.now(), {
              onDemand: !!s.on_demand,
              id: 'h' + ++healthHistorySeq,
            })
          );
        })
        .join('');
    return el;
  }

  function init() {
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
    renderDiffPanel,
    createLoadError,
    fetchDiffs,
    createHooksPanel,
    createRolloutPanel,
    hookPhaseNode,
    rolloutPhaseNode,
    populateIcon,
    flushPendingIcons,
    createAuditPanel,
    createWatchedPanel,
    createHealthPanel,
    init,
  };
})();
