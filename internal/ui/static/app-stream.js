// app-stream.js — the /api/events SSE connection and the state dispatcher that writes App.state (applyState / applyPeers / applyRunPhase), the offline notice, the stream wake-up and the bootstrap. Attached as App.stream (ADR-0035).
// Loads last: views are attached, so the dispatcher imports what it routes to at load; views read App.stream at call time.
App.stream = (function () {
  // S is the store every view reads and only this dispatcher writes.
  const S = App.state;
  const chrome = App.chrome;
  const { armAnnounceGate } = chrome;
  const autosync = App.autosync;
  const logs = App.logs;
  const roster = App.roster;
  const { renderRoster, updateAppLinks, updateRosterHealth, refreshRosterRow } = roster;
  const deploys = App.deploys;
  const {
    isDeploying,
    settleInitialState,
    initialStateIsSettled,
    updateDeployingIndicator,
    applyQueueSnapshot,
    handleEvent,
    refilterDeploys,
  } = deploys;
  const hosts = App.hosts;
  const { schedulePeerReflow } = hosts;
  const panels = App.panels;
  const { createLoadError, hookPhaseNode, rolloutPhaseNode } = panels;
  const loadingState = document.getElementById('loading-state');
  const connText = document.getElementById('conn-text');
  const offlineBanner = document.getElementById('offline-banner');
  const offlineBannerText = document.getElementById('offline-banner-text');

  function setConnState(state) {
    connText.textContent = state;
    connText.parentElement.dataset.state = state;
  }

  // Written once per loss: the banner is a live region and its text holds while it is up.
  function showOfflineBanner() {
    if (!initialStateIsSettled() || !offlineBanner.hidden) return;
    const text = `No connection to skipper. You see the state of ${clockTime(S.lastStreamAt)}. Trying again every few seconds; actions are off until then.`;
    offlineBanner.hidden = false;
    // Filled a task later: a live region announces a change, not what it appears with.
    setTimeout(function () {
      if (!offlineBanner.hidden) offlineBannerText.textContent = text;
    }, 0);
  }

  function deployingCells(stack) {
    const cells = [];
    const drow = Array.from(
      document.getElementById('tbody').querySelectorAll('.event-row[data-stack]'),
    ).find(function (r) {
      return r.dataset.stack === stack;
    });
    if (drow && drow.dataset.status === STATUS.DEPLOYING) {
      const cell = drow.querySelector('.status-cell');
      if (cell) cells.push(cell);
    }
    const rlist = document.getElementById('roster-list');
    if (rlist && isDeploying(stack)) {
      const rrow = Array.from(
        rlist.querySelectorAll('.roster-row[data-stack]:not(.peer-row)'),
      ).find(function (r) {
        return r.dataset.stack === stack;
      });
      const rcell = rrow && rrow.querySelector('.roster-status');
      if (rcell) cells.push(rcell);
    }
    return cells;
  }

  // Paints the deploying row's sub-step (running hook or rolled service) in both views from S.hookRunSnap / S.rolloutRunSnap.
  // Re-render paths must call this again: replacing a head, cell or row drops the hook/rollout pulse.
  function applyRunPhase() {
    document.querySelectorAll('.hook-phase, .rollout-phase').forEach(function (n) {
      n.remove();
    });
    document.querySelectorAll('[data-hook-active]').forEach(function (b) {
      b.removeAttribute('data-hook-active');
    });
    // The Setup rows of the open own stack carry the live sub-state too.
    const setupRow = function (stack, row) {
      return document.querySelector(
        `#stacks-view .detail-panel:not(.peer-panel)[data-stack="${CSS.escape(stack)}"] [data-row="${CSS.escape(row)}"] dd`,
      );
    };
    const rr = S.rolloutRunSnap;
    if (rr && rr.stack) {
      deployingCells(rr.stack).forEach(function (cell) {
        cell.appendChild(rolloutPhaseNode(rr));
      });
      const row = isDeploying(rr.stack) && setupRow(rr.stack, 'rollout');
      if (row) row.appendChild(rolloutPhaseNode(rr));
    }
    const hr = S.hookRunSnap;
    if (!hr || !hr.stack) return;
    deployingCells(hr.stack).forEach(function (cell) {
      cell.appendChild(hookPhaseNode(hr));
    });
    // The roster row has no hooks control; the pulse rides the open detail's Setup tab and row.
    if (!isDeploying(hr.stack)) return;
    const tab = document.querySelector(
      `#stacks-view .detail-panel:not(.peer-panel)[data-stack="${CSS.escape(hr.stack)}"] .dp-tab[data-tab="setup"]`,
    );
    if (tab) tab.dataset.hookActive = '1';
    const row = setupRow(hr.stack, hr.phase);
    if (!row) return;
    row.appendChild(hookPhaseNode(hr));
    row.closest('[data-row]').dataset.hookActive = '1';
  }

  function refreshDetail(stack) {
    App.detail.refresh(stack);
    App.clog.reattach(); // an open log sat in the replaced nodes
    applyRunPhase();
  }

  // A fatal stream error (non-2xx, bad content-type) leaves EventSource CLOSED for good, so retry ourselves with a capped backoff that onopen resets.
  const eventsReconnect = makeReconnector(
    function () {
      connect();
    },
    setTimeout,
    clearTimeout,
  );

  function applyPeers(d) {
    // A rebuild of unchanged peer rows would drop a click that spans it.
    const unchanged = samePeersView(S.peersSnap, d || null);
    S.peersSnap = d || null;
    if (unchanged) return;
    S.selfHost = (S.peersSnap && S.peersSnap.self) || '';
    hosts.applyPeers();
    roster.renderOrphans(); // the explanation names this host
  }

  // The 'stacks' snapshot on screen; every autosync change republishes it, mostly unchanged.
  let stacksShown = '';

  function expectStacks() {
    stacksShown = '';
  }

  // Snapshots are full replacements, so applying one is idempotent; 'deploy' is not here — deploy events are the append-style history.
  function applyState(name, d) {
    switch (name) {
      case 'autosync':
        autosync.applyAutosyncSnapshot(d);
        roster.refreshRosterStates();
        roster.layoutRows(); // the state decides the group; an unchanged 'stacks' brings no render
        roster.refreshFilter();
        break;
      case 'queue':
        S.queueSnap = d;
        S.queueKnown = true;
        S.queueByStack = {};
        (S.queueSnap.pending || []).forEach(function (it) {
          S.queueByStack[it.stack] = it;
        });
        applyQueueSnapshot();
        autosync.renderAutosync();
        roster.refreshRosterStates();
        roster.layoutRows();
        roster.refreshFilter();
        autosync.queueArrived();
        break;
      case 'upcoming':
        S.upcomingSnap = (d && d.upcoming) || [];
        updateDeployingIndicator();
        roster.refreshRosterStates();
        roster.refreshFilter();
        break;
      case 'hookrun':
        S.hookRunSnap = d || {};
        refreshDetail();
        break;
      case 'rolloutrun':
        S.rolloutRunSnap = d || {};
        applyRunPhase();
        break;
      case 'health':
        S.healthSnap = (d && d.stacks) || {};
        updateRosterHealth(!!(d && d.stale));
        deploys.refreshBadgeHealth();
        roster.refreshFilter();
        refreshDetail();
        break;
      case 'healthwatch':
        S.healthwatchSnap = (d && d.stacks) || {};
        break;
      case 'stacks': {
        // A rebuild would drop the nodes under the pointer and the focus.
        const next = JSON.stringify(d);
        if (next === stacksShown) break;
        stacksShown = next;
        S.rosterSnap = (d && d.roster) || [];
        S.failingSnap = (d && d.failing) || [];
        S.rosterKnown = true;
        App.panels.flushPendingIcons();
        S.repoWebURL = (d && d.repo_web_url) || '';
        deploys.relinkRowCommits();
        S.updatesSnap = (d && d.updates) || null;
        S.updateNotes = (d && d.update_notes) || null;
        renderRoster();
        App.updates.render();
        refreshDetail();
        App.needs.sync();
        break;
      }
      case 'app_links':
        S.appLinksSnap = (d && d.stacks) || {};
        updateAppLinks();
        break;
      case 'orphans':
        S.orphansDetected = Array.isArray(d && d.orphans);
        S.orphansSnap = S.orphansDetected ? d.orphans : [];
        roster.renderOrphans();
        roster.refreshFilter();
        break;
      case 'peers':
        applyPeers(d);
        autosync.renderAutosync(); // the pause banner names the host only with peers
        App.updates.render();
        App.needs.sync();
        break;
    }
  }

  // Module-level so the wake-up path (resumeStreams) can tell a surviving stream from a dead one.
  let eventsSource = null;
  let lastEventId = 0; // resumes a stream the page reopens; a browser-opened reconnect sends no header

  const STREAM_OFFLINE_MSG = 'skipper did not answer';
  const STREAM_OFFLINE_SUB = 'Your stacks keep running either way; only this view is blind.';

  // After repeated failures the skeleton stops promising a connection (its spinner would sit on "Connecting…" forever); reuses the load-error component, whose Retry reconnects at once.
  let offlineNotice = null;

  function showOfflineNotice() {
    if (initialStateIsSettled()) return;
    if (offlineNotice) offlineNotice.remove();
    offlineNotice = createLoadError(STREAM_OFFLINE_MSG, resumeStreams, {
      sub: STREAM_OFFLINE_SUB,
      label: 'Try again',
    });
    // Under the title, where every view shows it; never inside the aria-hidden skeleton, which would hide its button from assistive tech.
    loadingState.style.display = 'none';
    document.getElementById('view-title').after(offlineNotice);
  }

  function clearOfflineNotice() {
    if (!offlineNotice) return;
    offlineNotice.remove();
    offlineNotice = null;
    if (!initialStateIsSettled()) loadingState.style.display = '';
  }

  // The stream carries its own baseline (subscribe, current state, deltas); a second channel would reopen the gap a change can vanish into (ADR-0039).
  function connect() {
    setConnState('connecting');
    armAnnounceGate(); // re-hydrate silently; the replay burst must not announce (T2.8)
    S.autosyncVersion = null; // the version restarts with the server; the baseline re-seeds it
    openStream();
  }

  function openStream() {
    // Drop any previous stream first: one a suspension left behind can still hold a connection, and reopening over it would leak one.
    if (eventsSource) eventsSource.close();
    const es = new EventSource(
      lastEventId ? '/api/events?lastEventId=' + lastEventId : '/api/events',
    );
    eventsSource = es; // the wake-up path reads its readyState; handlers keep `es`

    es.onopen = function () {
      eventsReconnect.reset();
      clearOfflineNotice();
      offlineBanner.hidden = true;
      offlineBannerText.textContent = '';
      setConnState('connected');
      App.now.render();
      App.updates.render();
    };

    function on(name, handle) {
      es.addEventListener(name, function (e) {
        S.lastStreamAt = Date.now();
        handle(e);
        App.now.render();
      });
    }

    on('deploy', function (e) {
      const evt = JSON.parse(e.data);
      if (evt.id > lastEventId) lastEventId = evt.id;
      handleEvent(evt, false);
      deploys.refreshBadgeHealth();
      refilterDeploys();
      schedulePeerReflow();
      if (chrome.activeView() === 'stacks') refreshRosterRow(evt.stack);
      refreshDetail(evt.stack);
    });

    // End-of-replay marker (T4.17): if the replay was empty this reveals the genuine-empty state (settleInitialState is one-shot).
    on('synced', function () {
      settleInitialState();
    });

    [
      'autosync',
      'queue',
      'upcoming',
      'hookrun',
      'rolloutrun',
      'health',
      'healthwatch',
      'stacks',
      'app_links',
      'orphans',
      'peers',
    ].forEach(function (name) {
      on(name, function (e) {
        applyState(name, JSON.parse(e.data));
      });
    });

    es.onerror = function () {
      eventsReconnect.failed();
      if (eventsReconnect.isOffline()) showOfflineNotice();
      showOfflineBanner();
      setConnState('reconnecting');
      // CLOSED: the browser gave up, so schedule our own reconnect; CONNECTING: it is retrying, let onopen recover.
      if (es.readyState === EventSource.CLOSED) eventsReconnect.schedule();
      App.now.render();
      App.updates.render();
    };
  }

  // A frozen background tab (PWA, locked phone) drops the retry timer, leaving `reconnecting` stuck; wake-up and `online` drive the reconnect directly.

  function streamIsOpen(src) {
    return src !== null && src.readyState === EventSource.OPEN;
  }

  function isOpen() {
    return streamIsOpen(eventsSource);
  }

  function offlineNoticeShown() {
    return offlineNotice !== null;
  }

  function resumeStreams() {
    eventsReconnect.resume(streamIsOpen(eventsSource));
    logs.resume();
  }

  function init() {
    document.addEventListener('visibilitychange', function () {
      if (document.visibilityState === 'visible') resumeStreams();
    });
    window.addEventListener('online', resumeStreams);
  }

  return {
    init,
    connect,
    isOpen,
    offlineNoticeShown,
    streamIsOpen,
    applyRunPhase,
    clearOfflineNotice,
    expectStacks,
  };
})();

// Bootstrap: each init() registers document-level listeners, so this order decides who sees a key first.
(function boot() {
  const { chrome, panels, deploys, roster, autosync, hosts, logs, clog, stream, whatsnew } = App;
  // The chrome first, so every view can register its surfaces with it.
  chrome.init();
  panels.init();
  // The deploys table and its run drawer, once the surface registry exists.
  deploys.init();
  // The Stacks view — its type-to-search stays behind the deploys one.
  roster.init();
  autosync.init();
  hosts.init();
  logs.init();
  App.now.init();
  App.updates.init();
  App.needs.init();
  whatsnew.init();
  App.detail.init();
  stream.init();
  logs.renderLogQuickChips(); // paint the persisted filter before the first lines land
  roster.followDeepLink();
  chrome.applyView();
  stream.connect();
  // The Logs view's document-level key handler keeps its place in line.
  logs.initControls();
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && !clog.escape()) whatsnew.escape(e);
  });
})();
