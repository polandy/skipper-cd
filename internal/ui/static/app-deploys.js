// Deploys view (ADR-0035). Other views and the chrome are read at call time; init() runs after the surface registry exists.
// Its type-to-search keydown must register after the panels' Escape handler and before the roster's (see bootstrap order).
App.deploys = (function () {
  const S = App.state;
  const { createLoadError, fetchDeployDiff, populateIcon } = App.panels;
  const { hostChip, hostChipKeydown, toggleHostFilterTo, peerRecord } = App.hosts;
  const { healthMapFor, repoWebURLFor } = App.resolve;
  const detail = App.detail;
  const VIEW = DETAIL_VIEW.deploys;

  const tbody = document.getElementById('tbody');
  const table = document.getElementById('deploy-table');
  const emptyState = document.getElementById('empty-state');
  const loadingState = document.getElementById('loading-state');

  const deployStatus = document.getElementById('deploy-status');
  const deployText = document.getElementById('deploy-line-text');
  const runOpen = document.getElementById('run-open');
  const runDrawer = document.getElementById('run-drawer');
  const runSub = document.getElementById('run-sub');
  const runCount = document.getElementById('run-count');
  const runList = document.getElementById('run-list');
  const deployingRows = {};
  const rowEvents = new WeakMap();
  function isDeploying(stack) {
    return !!deployingRows[stack];
  }
  // Keyed by stack so a pending row is replaced, not duplicated.
  const queuedRows = {};
  let hasRows = false;

  // Deploy list starts as a skeleton (T4.17); flips once rows arrive or a snapshot confirms none.
  let initialStateSettled = false;
  // The replay has ended; rows alone settle the list before that.
  let replayed = false;

  let mode = activityMode(store.get('activityMode'));
  // id -> deploy event, what this host's pushes are built from.
  const pushStore = new Map();

  function showTable() {
    if (!hasRows) {
      hasRows = true;
      initialStateSettled = true; // rows arrived — the initial picture is known
      table.style.display = '';
      emptyState.style.display = 'none';
      loadingState.style.display = 'none';
      App.stream.clearOfflineNotice(); // after the flag, so it does not restore the skeleton
    }
  }

  // Runs once on the first applied snapshot. A failed snapshot does not settle, so an outage never masquerades as "no deployments".
  function settleInitialState() {
    replayed = true;
    schedulePushes();
    if (initialStateSettled) return;
    initialStateSettled = true;
    loadingState.style.display = 'none';
    App.stream.clearOfflineNotice();
    if (!hasRows && !openPushId()) emptyState.style.display = '';
  }

  function pendingReason(stack) {
    const item = S.queueByStack[stack];
    return item && item.reason;
  }

  // The row's own copy of what changed, so the Changes column rebuilds without the event; idempotent across re-emits, deletes included.
  function stashChanges(row, evt) {
    if (evt.image_changes && evt.image_changes.length) {
      row.dataset.imageChanges = JSON.stringify(evt.image_changes);
    } else {
      delete row.dataset.imageChanges;
    }
    if (evt.file_changes && evt.file_changes.length) {
      row.dataset.fileChanges = JSON.stringify(evt.file_changes);
    } else {
      delete row.dataset.fileChanges;
    }
  }

  function stashedChangeCellHTML(row) {
    const images = row.dataset.imageChanges ? JSON.parse(row.dataset.imageChanges) : null;
    const files = row.dataset.fileChanges ? JSON.parse(row.dataset.fileChanges) : null;
    return changeCellHTML(images, files);
  }

  // Entrance plays once: leaving `new-row` on replays it on view switch/filter and a mid-animation row has no stable geometry. Cancelled counts too.
  function dropEntranceOnceSettled(row) {
    const settle = (e) => {
      if (e.target !== row) return;
      row.classList.remove('new-row');
      row.removeEventListener('animationend', settle);
      row.removeEventListener('animationcancel', settle);
    };
    row.addEventListener('animationend', settle);
    row.addEventListener('animationcancel', settle);
  }

  function createRow(evt, isHistory) {
    const row = document.createElement('div');
    row.className = rowClass(isHistory);
    if (!isHistory) dropEntranceOnceSettled(row);
    row.dataset.testid = 'deploy-row';
    row.dataset.stack = evt.stack;
    row.dataset.status = evt.status;
    row.dataset.eventId = evt.id;
    row.dataset.host = S.selfHost; // local rows belong to the primary host
    if (evt.has_diffs) row.dataset.hasDiffs = '1';

    if (evt.status !== STATUS.HEALED) {
      stashChanges(row, evt);
    }
    const delta = stashedChangeCellHTML(row);
    row.innerHTML = tableRowHTML(ROW_KIND.deploy, {
      host: hostChip(S.selfHost),
      stack: evt.stack,
      cause: deployRowCause(evt.status, evt.error, pendingReason(evt.stack)),
      ts: evt.timestamp,
      absolute: S.absoluteTime,
      version: delta,
      state: badgeHTML(evt.status) + repeatNoteHTML(evt),
      durationMs: evt.duration_ms,
      commit: '',
      repoBase: S.repoWebURL,
    });

    if (evt.commit) setRowCommit(row, evt.commit);
    populateIcon(row.querySelector('.stack-icon'), evt.stack);
    rowEvents.set(row, evt);
    return row;
  }

  function updateDeployingIndicator() {
    const active = Object.keys(deployingRows);
    const up = S.upcomingSnap;
    // `up` alone holds the line between two stacks of one run.
    const running = active.length > 0 || up.length > 0;
    let refocus = false;
    if (!running) {
      const at = document.activeElement;
      refocus = deployStatus.contains(at) || runDrawer.contains(at);
    }
    deployStatus.dataset.state = running ? 'deploying' : 'idle';
    deployStatus.hidden = !running;
    const text = runLine(active, up);
    if (deployText.textContent !== text) deployText.textContent = text;
    if (!running) setRunDrawer(false); // nothing running; close the panel if open
    // The opener is gone with the line, so the focus goes to the active tab.
    if (refocus) document.querySelector('#view-toggle [aria-current="page"]').focus();
    renderRunPanel();
  }

  function renderRunPanel() {
    const active = Object.keys(deployingRows);
    const up = S.upcomingSnap;
    runSub.innerHTML = runSummaryHTML(active, up);
    const total = active.length + up.length;
    runCount.textContent = total ? total : '';
    runList.innerHTML = runListHTML(active, up);
  }

  function setRunDrawer(open) {
    if (open) App.chrome.closeOtherSurfaces(runDrawer);
    runDrawer.classList.toggle('open', open);
    runOpen.setAttribute('aria-expanded', String(open));
    App.chrome.manageSurfaceFocus(runDrawer, runOpen, open);
  }

  function refreshPendingCauses() {
    Object.keys(queuedRows).forEach(function (stack) {
      const row = queuedRows[stack];
      const evt = rowEvents.get(row);
      setCauseLine(row, deployRowCause(row.dataset.status, evt && evt.error, pendingReason(stack)));
    });
  }

  function setRowCommit(row, sha) {
    if (row.dataset.commit === sha) return;
    row.dataset.commit = sha;
    renderRowCommit(row);
  }

  function renderRowCommit(row) {
    const when = row.querySelector('.cell-when');
    const old = when.querySelector('.cell-sha');
    if (old) old.remove();
    when.insertAdjacentHTML('beforeend', deployShaHTML(row.dataset.commit, S.repoWebURL));
  }

  function setCauseLine(row, text) {
    const who = row.querySelector('.cell-who');
    const old = who.querySelector('.cell-cause');
    if (old) old.remove();
    if (!text) return;
    const line = document.createElement('span');
    line.className = 'cell-cause';
    line.dataset.testid = 'cause-line';
    line.title = text;
    line.textContent = text;
    who.appendChild(line);
  }

  // Also drops its open detail so a drained row never strands a panel.
  function removeQueuedRow(stack) {
    const row = queuedRows[stack];
    if (!row) return;
    detail.closeIf(VIEW, row);
    row.remove();
    delete queuedRows[stack];
  }

  // A repeat collapses into the event it absorbed (ADR-0056): the incoming row replaces the one on screen; the caller drops it.
  function supersededRow(evt) {
    if (!evt.supersedes_id) return null;
    return tbody.querySelector(
      '.event-row:not(.peer-row)[data-event-id="' + evt.supersedes_id + '"]',
    );
  }

  function replaceRow(prev, row) {
    if (!prev) return;
    detail.rebind(VIEW, prev, row);
    prev.remove();
  }

  const seenEventIds = new Set();

  function handleEvent(evt, isHistory) {
    handleEventRow(evt, isHistory);
    scheduleRefold();
  }

  function handleEventRow(evt, isHistory) {
    if (!seenEventIds.has(evt.id)) storePushEvent(pushStore, evt);
    // Skipped is live-only noise; held repeats the failure row every tick, the roster carries the hold (ADR-0062).
    if (evt.status === STATUS.SKIPPED || evt.status === STATUS.HELD) return;

    // A replay after a reconnect without Last-Event-ID repeats events already ingested; a settled row keeps only its terminal id, so the DOM cannot tell.
    if (seenEventIds.has(evt.id)) return;
    seenEventIds.add(evt.id);

    showTable();

    // Voiced to screen readers only after the replay gate opens (T2.8).
    App.chrome.announceOutcome(deployAnnouncement(evt.status, evt.stack));

    if (evt.status === STATUS.QUEUED || evt.status === STATUS.BLOCKED) {
      // Pending states re-emitted every tick (queued; blocked by depends_on, ADR-0032): collapse to one live row per stack.
      removeQueuedRow(evt.stack);
      const qrow = createRow(evt, isHistory);
      tbody.insertBefore(qrow, tbody.firstChild);
      queuedRows[evt.stack] = qrow;
      return;
    }

    removeQueuedRow(evt.stack);
    const prev = supersededRow(evt);

    if (evt.status === STATUS.DEPLOYING) {
      const row = createRow(evt, isHistory);
      tbody.insertBefore(row, tbody.firstChild);
      replaceRow(prev, row);
      deployingRows[evt.stack] = row;
      updateDeployingIndicator();
      return;
    }

    if (
      (evt.status === STATUS.SUCCESS ||
        evt.status === STATUS.FAILED ||
        evt.status === STATUS.ROLLED_BACK ||
        evt.status === STATUS.ROLLED_BACK_UNHEALTHY) &&
      deployingRows[evt.stack]
    ) {
      const existing = deployingRows[evt.stack];
      // Never re-add `new-row`: it would replay as the deploy settles.
      if (isHistory) existing.classList.remove('new-row');
      existing.dataset.status = evt.status;
      existing.dataset.eventId = evt.id;
      if (evt.has_diffs) existing.dataset.hasDiffs = '1';
      if (evt.commit) setRowCommit(existing, evt.commit);
      // Only the terminal event knows this success retries a rollback.
      existing.querySelector('.status-cell').innerHTML =
        badgeHTML(evt.status) + repeatNoteHTML(evt);
      existing.querySelector('.cell-when').outerHTML = deployWhenHTML({
        ts: evt.timestamp,
        absolute: S.absoluteTime,
        durationMs: evt.duration_ms,
        commit: existing.dataset.commit,
        repoBase: S.repoWebURL,
      });
      setCauseLine(existing, deployRowCause(evt.status, evt.error));
      // Only the terminal event carries image_changes; fill the column as the row settles.
      stashChanges(existing, evt);
      const versionCell = existing.querySelector('.col-version');
      if (versionCell) versionCell.innerHTML = stashedChangeCellHTML(existing);
      rowEvents.set(existing, evt);
      detail.rebind(VIEW, existing, existing); // an open detail shows the outcome
      replaceRow(prev, existing);
      delete deployingRows[evt.stack];
      updateDeployingIndicator();
      return;
    }

    const row = createRow(evt, isHistory);
    tbody.insertBefore(row, tbody.firstChild);
    replaceRow(prev, row);
  }

  // Brings every success badge in line with the health snapshot; only the newest of a stack can be marked.
  function refreshBadgeHealth() {
    schedulePushes();
    const rows = Array.from(tbody.querySelectorAll(':scope > [data-testid="deploy-row"]'));
    const newest = newestTerminalDeploys(
      rows.map(function (row) {
        return { stack: row.dataset.stack, host: row.dataset.host, status: row.dataset.status };
      }),
    );
    rows.forEach(function (row, i) {
      if (row.dataset.status !== STATUS.SUCCESS) return;
      const health = deployBadgeHealth(
        row.dataset.status,
        newest[i],
        liveStackHealthStatus(
          S.peersSnap,
          S.selfHost,
          row.dataset.host,
          S.healthSnap,
          row.dataset.stack,
        ),
      );
      const badge = row.querySelector('[data-testid="status-badge"]');
      if ((badge.dataset.health || '') !== health)
        badge.outerHTML = badgeHTML(row.dataset.status, health);
    });
  }

  // ISO timestamps compare lexicographically, so string compare is chronological.
  function insertRowByTime(row, ts) {
    const rows = tbody.querySelectorAll('.event-row');
    for (let i = 0; i < rows.length; i++) {
      const cell = rows[i].querySelector('.cell-time');
      const ets = cell ? cell.dataset.ts : '';
      if (ets && ets < ts) {
        tbody.insertBefore(row, rows[i]);
        return;
      }
    }
    tbody.appendChild(row);
  }

  // A fold's key is its oldest member's event id, which new rows on top leave alone.
  const expandedFolds = new Set();

  function deployRowChangeKind(row) {
    if (row.dataset.imageChanges) return 'image';
    return row.dataset.fileChanges ? 'files' : 'none';
  }

  function rowTimestamp(row) {
    const cell = row.querySelector('.cell-time');
    return cell ? cell.dataset.ts : '';
  }

  function foldLineInfo(run, rows, nowMs) {
    const lead = rows[run.lead];
    const oldest = rows[run.members[run.members.length - 1]];
    const label = deployFoldLabel(
      run.members.length,
      lead.status,
      lead.stack,
      rowTimestamp(oldest.el),
      rowTimestamp(lead.el),
      nowMs,
    );
    return { label: label, status: lead.status };
  }

  function refoldDeploys() {
    tbody.querySelectorAll('.day-sep, .fold-row').forEach(function (el) {
      el.remove();
    });
    const nowMs = Date.now();
    const all = tbody.querySelectorAll(':scope > [data-testid="deploy-row"]');
    all.forEach(function (el) {
      el.classList.remove('fold-hidden');
    });
    const rows = [];
    all.forEach(function (el) {
      if (el.classList.contains('filtered-out') || el.classList.contains('host-hidden')) return;
      rows.push({
        el: el,
        stack: el.dataset.stack,
        host: el.dataset.host,
        status: el.dataset.status,
        kind: deployRowChangeKind(el),
        key: el.dataset.eventId || '',
        open: detail.isOpen(VIEW, el),
      });
    });
    const runs = foldDeployRows(rows, expandedFolds);
    runs.forEach(function (run) {
      const info = foldLineInfo(run, rows, nowMs);
      const line = document.createElement('button');
      line.type = 'button';
      line.className = 'fold-row';
      line.dataset.testid = 'deploy-fold';
      line.dataset.status = info.status;
      line.dataset.foldKey = run.key;
      line.setAttribute('aria-expanded', run.expanded ? 'true' : 'false');
      line.title = run.expanded ? 'Fold these deploys again' : 'Show these deploys';
      line.textContent = info.label;
      rows[run.members[0]].el.before(line);
      if (!run.expanded) {
        run.members.forEach(function (m) {
          rows[m].el.classList.add('fold-hidden');
        });
      }
    });
    let day = '';
    rows.forEach(function (r) {
      if (r.el.classList.contains('fold-hidden')) return;
      const ts = rowTimestamp(r.el);
      if (!ts || deployDayKey(ts) === day) return;
      day = deployDayKey(ts);
      const sep = document.createElement('div');
      sep.className = 'day-sep';
      sep.dataset.testid = 'deploy-day';
      sep.textContent = deployDayLabel(ts, nowMs);
      r.el.before(sep);
    });
  }

  let refoldQueued = false;
  function scheduleRefold() {
    if (refoldQueued) return;
    refoldQueued = true;
    queueMicrotask(function () {
      refoldQueued = false;
      refoldDeploys();
    });
  }

  function toggleFold(line) {
    const key = line.dataset.foldKey;
    if (expandedFolds.has(key)) expandedFolds.delete(key);
    else expandedFolds.add(key);
    refoldDeploys();
  }

  const timeModeBtn = document.getElementById('time-mode');

  function setTimeCell(cell, ts) {
    const t = timeLabelPair(ts, S.absoluteTime);
    cell.textContent = t.text;
    cell.title = t.title;
  }

  function applyTimeMode() {
    timeModeBtn.classList.toggle('active', S.absoluteTime);
    timeModeBtn.setAttribute('aria-checked', String(S.absoluteTime));
    renderTimeExample();
    tbody.querySelectorAll('.cell-time').forEach(function (cell) {
      const ts = cell.dataset.ts;
      if (!ts) return;
      setTimeCell(cell, ts);
    });
    schedulePushes();
  }

  function renderTimeExample() {
    const newest = loadedDeploys().reduce(function (max, d) {
      return !d.host && (!max || Date.parse(d.ts) > Date.parse(max)) ? d.ts : max;
    }, '');
    document.getElementById('time-example').textContent = exactTimesState(S.absoluteTime, newest);
  }

  // Type-to-search by stack name or commit id; the bar is always shown.
  const deployFilterWrap = document.getElementById('deploy-filter-wrap');
  const deployFilter = document.getElementById('deploy-filter');
  const deployFilterClear = document.getElementById('deploy-filter-clear');
  const deployFilterCount = document.getElementById('deploy-filter-count');
  const deployFilterEmpty = document.getElementById('deploy-filter-empty');
  const answerChipsEl = document.getElementById('answer-chips');

  // Deliberately not persisted: a sticky exclusion filter silently hides rows across sessions (as Logs severity chips did).
  let answerChip = 'all';
  const answerFilter = App.chrome.filterGroup({
    view: 'activity',
    row: answerChipsEl,
    chips: PUSH_CHIPS,
    choose: chooseAnswerChip,
    reset: () => chooseAnswerChip('all'),
  });

  function rowChipCounts() {
    const rows = Array.from(tbody.querySelectorAll('.event-row[data-status]'));
    return statusChipCounts(rows.map((row) => row.dataset.status));
  }

  function renderAnswerChips(counts) {
    answerFilter.render(answerChipsHTML(counts, answerChip), answerChip);
  }

  function chooseAnswerChip(chip) {
    answerChip = chip;
    applyDeployFilter();
  }

  function filterQuery() {
    return (deployFilter.value || '').trim().toLowerCase();
  }

  function applyDeployFilter() {
    const q = filterQuery();
    deployFilterWrap.classList.toggle('has-value', q.length > 0);
    if (mode === ACTIVITY_MODE.pushes) renderPushes();
    else filterRows(q);
  }

  function filterRows(q) {
    let total = 0,
      shown = 0,
      visible = false;
    const kids = tbody.children;
    for (let i = 0; i < kids.length; i++) {
      const el = kids[i];
      if (el.dataset && el.dataset.testid === 'deploy-row') {
        total++;
        visible =
          deployMatchesQuery(el.dataset.stack, el.dataset.commit, q) &&
          statusChips(el.dataset.status).includes(answerChip);
        if (visible) shown++;
      }
      el.classList.toggle('filtered-out', !visible);
    }
    const chosen = answerChip !== 'all';
    const narrowing = q.length > 0 || chosen;
    deployFilterCount.textContent = narrowing ? shown + '/' + total : '';
    // A chosen chip can lose its last row, so it needs the note even with no rows left.
    const none = shown === 0 && (chosen || (narrowing && total > 0));
    deployFilterEmpty.hidden = !none;
    if (none) {
      deployFilterEmpty.innerHTML = chosen
        ? emptyStateHTML('deploysNoMatch')
        : emptyHTML('filtered', filterEmptyText(deployFilter.value.trim()), '', 'Clear filters');
    }
    renderAnswerChips(rowChipCounts());
    detail.relayout(); // a side panel follows its row out of view
    scheduleRefold();
  }

  function refilterDeploys() {
    if (mode === ACTIVITY_MODE.pushes) {
      schedulePushes();
    } else if (deployFilterWrap.classList.contains('has-value') || answerChip !== 'all') {
      applyDeployFilter();
    } else {
      renderAnswerChips(rowChipCounts());
      scheduleRefold();
    }
    App.chrome.refreshFind(); // an open dialog lists what the event brought
  }

  function clearDeployFilter() {
    deployFilter.value = '';
    answerChip = 'all'; // Esc/clear drops the chip with the query
    applyDeployFilter();
  }

  const pushList = document.getElementById('push-list');
  const pushLimit = document.getElementById('push-limit');
  const pushEmpty = document.getElementById('push-empty');
  const modeSelect = document.getElementById('activity-mode');
  const pushNodeHTML = new WeakMap();
  let shownPushes = new Map(); // data-push -> entry
  const pushView = document.getElementById('push-view');
  const deploySide = document.getElementById('deploy-side');
  const PUSH_DIFF_ERROR = 'Could not load what changed.';
  let redrawPushPage = null;

  // The events of every host in view; a peer's queue is not known here.
  function pushFeeds(everyHost) {
    const own = {
      host: S.selfHost,
      events: Array.from(pushStore.values()),
      waiting: S.queueKnown ? S.queueByStack : null,
    };
    const peers = (S.peersSnap && S.peersSnap.peers) || [];
    if (!peers.length) return [own];
    const selected = App.hosts.selectedHosts();
    const inView = everyHost
      ? peers
      : peers.filter((p) => selected.some((h) => !h.self && h.name === p.name));
    const feeds = inView.map((p) => ({
      host: p.name,
      events: (p.deploys || []).map((rec, i) => pushEventFromRecord(rec, -1 - i)),
      waiting: null,
    }));
    return everyHost || selected.some((h) => h.self) ? [own].concat(feeds) : feeds;
  }

  // everyHost ignores the Hosts selection: the page and Now show any push.
  function answeredPushes(everyHost) {
    const all = pushFeeds(everyHost).flatMap(function (feed) {
      const health = healthMapFor(feed.host);
      const newest = newestDeploys(feed.events);
      return pushesFrom(feed.events, feed.host, feed.waiting).map((entry) => ({
        entry: entry,
        answer: pushAnswer(entry, health, newest),
      }));
    });
    return all.sort((a, b) => Date.parse(b.entry.at) - Date.parse(a.entry.at));
  }

  let pushesQueued = false;
  function schedulePushes() {
    if (pushesQueued) return;
    pushesQueued = true;
    queueMicrotask(function () {
      pushesQueued = false;
      renderPushes();
    });
  }

  function renderPushes() {
    if (mode !== ACTIVITY_MODE.pushes || App.chrome.activeView() !== 'deploys') return;
    if (redrawPushPage) redrawPushPage();
    const all = answeredPushes();
    const q = filterQuery();
    const shown = all.filter(
      (p) => answerChips(p.answer).includes(answerChip) && pushMatchesQuery(p.entry, q),
    );
    const narrowing = q.length > 0 || answerChip !== 'all';
    deployFilterCount.textContent = narrowing ? shown.length + '/' + all.length : '';
    renderAnswerChips(answerChipCounts(all.map((p) => p.answer)));
    pushLimit.hidden = shown.length === 0;
    pushEmpty.hidden = shown.length > 0;
    const filtered = answerChip !== 'all' || (narrowing && all.length > 0);
    // With no row at all the page placeholder says it.
    const empty =
      shown.length || !hasRows ? '' : emptyStateHTML(filtered ? 'deploysNoMatch' : 'pushesNone');
    if (pushEmpty.innerHTML !== empty) pushEmpty.innerHTML = empty;
    patchPushList(shown);
    markOpenPush();
  }

  function pushParts(shown) {
    const peers = (S.peersSnap && S.peersSnap.peers) || [];
    const colors = peers.length
      ? assignHostColors(buildHostList(S.peersSnap, S.selfHost).map((h) => h.name))
      : {};
    const opts = {
      multiHost: peers.length > 0,
      hostSlot: (host) => colors[host],
      absolute: S.absoluteTime,
    };
    const nowMs = Date.now();
    const parts = [];
    let day = '';
    shown.forEach(function (p) {
      const at = p.entry.at;
      if (deployDayKey(at) !== day) {
        day = deployDayKey(at);
        const label = escapeHtml(deployDayLabel(at, nowMs));
        parts.push({
          key: 'day ' + day,
          html: `<div class="day-sep" data-testid="deploy-day">${label}</div>`,
        });
      }
      parts.push({
        key: p.entry.id,
        html: pushEntryHTML(p.entry, p.answer, opts),
      });
    });
    return parts;
  }

  function pushNode(part) {
    const template = document.createElement('template');
    template.innerHTML = part.html;
    const node = template.content.firstElementChild;
    node.dataset.key = part.key;
    pushNodeHTML.set(node, part.html);
    return node;
  }

  // An unchanged node stays in place, so a press on it is not lost; focus follows its entry.
  function patchPushList(shown) {
    const held = pushList.contains(document.activeElement)
      ? document.activeElement.dataset.push
      : null;
    const old = new Map(Array.from(pushList.children, (n) => [n.dataset.key, n]));
    const nodes = pushParts(shown).map(function (part) {
      const node = old.get(part.key);
      return node && pushNodeHTML.get(node) === part.html ? node : pushNode(part);
    });
    const kept = new Set(nodes);
    old.forEach(function (node) {
      if (!kept.has(node)) node.remove();
    });
    nodes.forEach(function (node, i) {
      if (pushList.children[i] !== node) pushList.insertBefore(node, pushList.children[i] || null);
    });
    shownPushes = new Map(shown.map((p) => [p.entry.id, p.entry]));
    if (held === null || pushList.contains(document.activeElement)) return;
    const again = nodes.find((n) => n.dataset.push === held);
    if (again) again.focus({ preventScroll: true });
    else answerFilter.focusChosen({ preventScroll: true });
  }

  function renderEmptyPlaceholder() {
    const words =
      mode === ACTIVITY_MODE.pushes ? EMPTY_STATES.pushesNone : EMPTY_STATES.deploysNone;
    emptyState.querySelector('.empty-main').textContent = words.text;
    emptyState.querySelector('.empty-sub').textContent = words.sub;
  }

  function showMode(next) {
    mode = next;
    modeSelect.value = mode;
    table.dataset.mode = mode;
    renderEmptyPlaceholder();
  }

  function setMode(next) {
    // What the open detail hangs on is about to be hidden.
    if (next !== mode && detail.openRow(VIEW)) detail.dismiss(VIEW);
    showMode(next);
    store.set('activityMode', mode);
    const counts =
      mode === ACTIVITY_MODE.pushes
        ? answerChipCounts(answeredPushes().map((p) => p.answer))
        : rowChipCounts();
    answerChip = keptAnswerChip(answerChip, counts);
    applyDeployFilter();
  }

  // The list of rows with nothing hiding one: where a push tap and a Now jump land.
  function showSingleDeploys() {
    deployFilter.value = '';
    answerChip = 'all';
    setMode(ACTIVITY_MODE.deploys);
  }

  function openPushId() {
    const row = detail.openRow(VIEW);
    return (row && row.dataset.push) || '';
  }

  // The page hangs on its own anchor: a list entry is replaced or filtered away while it is open.
  function openPushPage(id, linked) {
    if (openPushId() === id) return;
    const anchor = document.createElement('div');
    anchor.dataset.push = id;
    pushView.append(anchor);
    detail.show(VIEW, anchor, DETAIL_TAB.push, {}, linked);
  }

  // Where the Now card and a deep link land.
  function showPush(id, linked) {
    App.chrome.switchView(VIEW);
    if (openPushId() !== id) detail.close(VIEW);
    if (mode !== ACTIVITY_MODE.pushes) setMode(ACTIVITY_MODE.pushes);
    openPushPage(id, linked);
  }

  function openPush(entry) {
    const stack = entry.items[0].stack;
    const own = entry.host === S.selfHost;
    if (entry.kind === PUSH_KIND.push || entry.kind === PUSH_KIND.nothing) {
      if (openPushId() === entry.id) detail.dismiss(VIEW);
      else openPushPage(entry.id);
    } else if (entry.kind === PUSH_KIND.heal) {
      App.roster.openStack({ stack: stack, host: own ? '' : entry.host, tab: '' });
    } else if (own && S.orphansSnap.some((o) => o.project === stack)) {
      App.roster.revealOrphans();
    } else {
      App.chrome.switchView('stacks');
    }
  }

  function markOpenPush() {
    const id = openPushId();
    Array.from(pushList.querySelectorAll('[data-push]'), function (node) {
      if (node.dataset.push === id) node.setAttribute('aria-current', 'true');
      else node.removeAttribute('aria-current');
    });
  }

  // With no deploy row the table is hidden, and the page sits in it.
  function showTableForPage(open) {
    if (hasRows) return;
    table.style.display = open ? '' : 'none';
    emptyState.style.display = open || !initialStateSettled ? 'none' : '';
  }

  function pushPageModel(id, view) {
    const found = answeredPushes(true).find(
      (p) =>
        p.entry.id === id &&
        (p.entry.kind === PUSH_KIND.push || p.entry.kind === PUSH_KIND.nothing),
    );
    if (!found) {
      return { state: pushDecided(id, replayed, !!S.peersSnap) ? 'gone' : 'loading' };
    }
    const entry = found.entry;
    const own = entry.host === S.selfHost;
    const peers = (S.peersSnap && S.peersSnap.peers) || [];
    const failed = entry.items.find((i) => AUDIT_BAD_STATUSES.includes(i.status) && pushHasDiff(i));
    if (!view.autoOpened && replayed && failed) {
      view.autoOpened = true;
      view.open.add(failed.stack);
    }
    return {
      state: 'ok',
      entry: entry,
      answer: found.answer,
      sentence: pushSentence(found.answer.key, entry, healthMapFor(entry.host)),
      head: entry.head,
      repoBase: own ? S.repoWebURL : repoWebURLFor(entry.host),
      host: peers.length ? entry.host : '',
      slot: assignHostColors(buildHostList(S.peersSnap, S.selfHost).map((h) => h.name))[entry.host],
      at: entry.at,
      absolute: S.absoluteTime,
      items: entry.items.map(function (item) {
        const queued = own && S.queueByStack[item.stack];
        const open = view.open.has(item.stack) && pushHasDiff(item);
        return {
          stack: item.stack,
          status: item.status,
          link: !isPseudoStack(item.stack),
          reason:
            WAITING_STATUSES.includes(item.status) && queued && queued.reason
              ? deployRowCause(item.status, item.error, queued.reason)
              : '',
          error: AUDIT_BAD_STATUSES.includes(item.status) ? item.error || '' : '',
          expanded: view.expanded.has(item.stack),
          files: pushHasDiff(item) ? changedFileCount(item) : 0,
          open: open,
          diff: open ? view.diffs[item.id] || { state: 'loading' } : undefined,
        };
      }),
      commits: pushCommits(entry.items.map((i) => view.diffs[i.id] && view.diffs[i.id].commits)),
    };
  }

  // Replaces only the blocks that changed, so an opened diff and the focus stay.
  function paintPushPage(panel, blocks) {
    const active = panel.contains(document.activeElement) ? document.activeElement : null;
    const old = new Map(Array.from(panel.children, (n) => [n.dataset.key, n]));
    const nodes = blocks.map(function (block) {
      const node = old.get(block.key);
      if (node && pushNodeHTML.get(node) === block.html) return node;
      const template = document.createElement('template');
      template.innerHTML = block.html;
      const made = template.content.firstElementChild;
      made.dataset.key = block.key;
      pushNodeHTML.set(made, block.html);
      return made;
    });
    old.forEach(function (node) {
      if (!nodes.includes(node)) node.remove();
    });
    nodes.forEach(function (node, i) {
      if (panel.children[i] !== node) panel.insertBefore(node, panel.children[i] || null);
    });
    if (!active || panel.contains(active)) return;
    const { action, stack } = active.dataset;
    const again =
      action &&
      panel.querySelector(
        `[data-action="${action}"]` + (stack ? `[data-stack="${CSS.escape(stack)}"]` : ''),
      );
    (again || panel).focus({ preventScroll: true });
  }

  detail.registerPane(DETAIL_TAB.push, {
    openClass: 'push-open',
    toggleOf: function (row) {
      const entry = pushList.querySelector(`button[data-push="${CSS.escape(row.dataset.push)}"]`);
      // Search or chip can hide the entry while its page is open.
      return entry || { focus: () => answerFilter.focusChosen() };
    },
    onClose: function (row) {
      row.remove();
      redrawPushPage = null;
      deploySide.setAttribute('aria-label', 'Deploy detail');
      showTableForPage(false);
    },
    build: function (row, slot) {
      const id = row.dataset.push;
      const view = { open: new Set(), expanded: new Set(), diffs: {}, autoOpened: false };
      let model = null;
      const panel = document.createElement('div');
      panel.className = 'detail-panel';
      panel.dataset.testid = 'push-page';
      panel.dataset.kind = 'push';
      panel.tabIndex = -1;

      const render = function () {
        model = pushPageModel(id, view);
        paintPushPage(panel, pushPageBlocks(model));
        if (model.state !== 'ok') return;
        model.entry.items.forEach(function (item) {
          if (!view.open.has(item.stack) || !pushHasDiff(item)) return;
          const state = view.diffs[item.id];
          if (!state) load(item);
          else if (state.state === 'error') offerRetry(item);
        });
      };

      const load = function (item) {
        const host = model.entry.host === S.selfHost ? '' : model.entry.host;
        view.diffs[item.id] = { state: 'loading' };
        fetchDeployDiff(host, item.id, function (diffs, commits, err) {
          if (!slot.live()) return; // closed or replaced while loading
          if (err) {
            view.diffs[item.id] = { state: 'error' };
            App.chrome.announceOutcome(PUSH_DIFF_ERROR);
          } else {
            view.diffs[item.id] = diffs
              ? { state: 'ok', diffs: diffs, commits: commits }
              : { state: 'gone' };
          }
          render();
        });
      };

      const offerRetry = function (item) {
        const own = `[data-stack="${CSS.escape(item.stack)}"]`;
        const slotEl = panel.querySelector(`.push-item${own} .ar-diff`);
        if (slotEl.firstChild) return;
        const retry = function () {
          panel.querySelector(`[data-action="push-diff"]${own}`).focus({ preventScroll: true });
          delete view.diffs[item.id];
          render();
        };
        slotEl.append(createLoadError(PUSH_DIFF_ERROR, retry, { label: 'Try again', quiet: true }));
      };

      panel.addEventListener('click', function (e) {
        const act = e.target.closest('[data-action]');
        if (!act) return;
        const stack = act.dataset.stack;
        const flip = function (set) {
          if (!set.delete(stack)) set.add(stack);
          render();
        };
        if (act.dataset.action === 'push-diff') flip(view.open);
        else if (act.dataset.action === 'output-more') flip(view.expanded);
        else if (act.dataset.action === 'push-stack') showInStacks(stack, model.entry.host, null);
      });

      redrawPushPage = render;
      deploySide.setAttribute('aria-label', 'Push detail');
      showTableForPage(true);
      slot.onRefresh(render);
      render();
      slot.set(panel);
    },
  });

  // The rendered deploys of this host and its peers, as Find reads them.
  function loadedDeploys() {
    return Array.from(tbody.querySelectorAll('[data-testid="deploy-row"]'), function (row) {
      const time = row.querySelector('.cell-time');
      return {
        row: row,
        stack: row.dataset.stack,
        host: row.classList.contains('peer-row') ? row.dataset.host : '',
        commit: row.dataset.commit || '',
        status: row.dataset.status,
        ts: (time && time.dataset.ts) || '',
      };
    });
  }

  // Find's landing: the short commit in the field, nothing else hiding the chosen row.
  function showCommit(hit) {
    showSingleDeploys();
    deployFilter.value = hit.commit.slice(0, 7);
    applyDeployFilter();
    if (hit.row.classList.contains('host-hidden')) App.hosts.showAllHosts();
  }

  // Open rollback verdict action (UI_SPEC.md "Rollback linkage"): flash the row if still rendered (local only, event ids are per host), else open Stacks history.
  function openRollbackFor(stack, host, rollbackId) {
    if (rollbackId && host === S.selfHost) {
      const escaped = window.CSS && CSS.escape ? CSS.escape(rollbackId) : rollbackId;
      const target = tbody.querySelector(`.event-row:not(.peer-row)[data-event-id="${escaped}"]`);
      if (target) {
        App.chrome.flashRow(target);
        return;
      }
    }
    showInStacks(stack, host, STACK_TAB.history);
  }

  function initialStateIsSettled() {
    return initialStateSettled;
  }
  function applyQueueSnapshot() {
    const gone = Object.keys(queuedRows).filter((stack) => !S.queueByStack[stack]);
    gone.forEach(removeQueuedRow);
    refreshPendingCauses();
    schedulePushes();
    if (gone.length) refilterDeploys(); // the chip counts lose the drained rows
  }
  function init() {
    runOpen.addEventListener('click', function () {
      setRunDrawer(!runDrawer.classList.contains('open'));
    });

    App.chrome.trapFocus(runDrawer); // asDrawer/hostsDrawer are trapped in their own sections (declared later)

    App.chrome.registerSurface({
      surface: runDrawer,
      isOpen: function () {
        return runDrawer.classList.contains('open');
      },
      close: function () {
        setRunDrawer(false);
      },
      within: [runDrawer, runOpen],
    });

    timeModeBtn.addEventListener('click', function () {
      S.absoluteTime = !S.absoluteTime;
      store.set('timeMode', S.absoluteTime ? 'absolute' : 'relative');
      applyTimeMode();
      // Not in applyTimeMode: its setup-time call runs before the roster block initializes (TDZ).
      if (App.chrome.activeView() === 'stacks') App.roster.renderRoster();
    });
    // Deploys arrive and age while the page is open.
    document.getElementById('more-btn').addEventListener('click', renderTimeExample);

    showMode(mode);
    // Beside the push list, as beside the rows.
    tbody.closest('.detail-layout').prepend(pushView);
    detail.onChange(function (view) {
      if (view === VIEW) markOpenPush();
    });
    modeSelect.addEventListener('change', function () {
      setMode(activityMode(modeSelect.value));
    });
    pushList.addEventListener('click', function (e) {
      const node = e.target.closest('button[data-push]');
      if (node) openPush(shownPushes.get(node.dataset.push));
    });

    applyTimeMode();

    deployFilter.addEventListener('input', applyDeployFilter);

    deployFilter.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape') return;
      e.stopPropagation();
      // First Esc clears query and chip together, the second leaves the field.
      if (deployFilter.value || answerChip !== 'all') clearDeployFilter();
      else deployFilter.blur();
    });

    [deployFilterEmpty, pushEmpty].forEach(function (slot) {
      slot.addEventListener('click', function (e) {
        if (!e.target.closest('[data-empty-action]')) return;
        clearDeployFilter();
        deployFilter.focus();
      });
    });

    deployFilterClear.addEventListener('click', function () {
      clearDeployFilter();
      deployFilter.focus();
    });

    document.addEventListener('keydown', function (e) {
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
      const tag = (e.target && e.target.tagName) || '';
      if (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        (e.target && e.target.isContentEditable)
      )
        return;
      if (App.chrome.activeView() !== 'deploys') return;
      // Inside the page rowKeydown closes it; its entry and a deep link's focus are outside.
      const onList = e.target === document.body || pushView.contains(e.target);
      if (e.key === 'Escape' && openPushId() && onList) {
        e.preventDefault();
        detail.dismiss(VIEW);
        return;
      }
      if (!hasRows) return;
      if (e.key === 'Escape') {
        clearDeployFilter();
        return;
      }
      if (e.key.length === 1 && e.key !== ' ') {
        deployFilter.focus();
        deployFilter.value += e.key; // focus mid-keydown doesn't reliably route the char
        applyDeployFilter();
        e.preventDefault();
      }
    });

    [tbody, document.getElementById('deploy-side')].forEach(function (host) {
      host.addEventListener('keydown', hostChipKeydown); // T2.10 keyboard host chip
      host.addEventListener('keydown', function (e) {
        detail.rowKeydown(VIEW, e);
      });
      host.addEventListener('click', onListClick);
    });
  }

  function onListClick(e) {
    const fold = e.target.closest('.fold-row');
    if (fold) {
      toggleFold(fold);
      return;
    }
    if (e.target.closest('.sha-link')) return; // the commit link opens the forge; no panel toggle
    // Before any panel logic so a chip tap never opens the diff panel.
    const hostChip = e.target.closest('.host-chip[data-size="inline"]');
    if (hostChip) {
      const r = hostChip.closest('[data-host]');
      if (r) toggleHostFilterTo(r.dataset.host);
      return;
    }

    if (App.logs.handleDiffToggle(e.target)) return;

    const act = e.target.closest('.detail-panel [data-action]');
    if (act) {
      deployPanelAction(act);
      return;
    }
    if (e.target.closest('.detail-panel')) return;

    // A .clog-btn: match before the container-logs handler.
    const hookLog = e.target.closest('.hook-log-btn');
    if (hookLog) {
      App.clog.openHookLog(hookLog, hookLog.dataset.hookLog);
      return;
    }

    const row = e.target.closest('.event-row');
    if (row) detail.toggle(VIEW, row, DETAIL_TAB.deploy, { tab: null });
  }
  function deployPanelAction(act) {
    const panel = act.closest('.detail-panel');
    switch (act.dataset.action) {
      case 'jump':
        showInStacks(act.dataset.jumpStack, panel.dataset.host, null);
        break;
      case 'back':
      case 'close':
        detail.dismiss(VIEW);
        break;
      case 'logs':
        App.clog.toggle(act);
        break;
      case 'rollback':
        openRollbackFor(panel.dataset.stack, panel.dataset.host, act.dataset.rollbackId);
        break;
    }
  }

  function showInStacks(stack, host, tab) {
    detail.leave(VIEW, function () {
      App.chrome.jumpToStack(DETAIL_VIEW.stacks, stack, host);
      App.roster.showDetail(stack, host, tab);
    });
  }

  function eventFor(row) {
    return row.classList.contains('peer-row') ? peerRecord(row) : rowEvents.get(row);
  }

  // The drifted services of a local heal event, for the History tab; [] once the event left the list.
  function healDrift(id) {
    const row = id && tbody.querySelector(`.event-row:not(.peer-row)[data-event-id="${id}"]`);
    const evt = row && rowEvents.get(row);
    return (evt && evt.heal_drift) || [];
  }

  // Whether this event's hold still stands: the stack's current hold is the one this event recorded.
  function holdFor(evt) {
    const entry = S.rosterSnap.find(function (e) {
      return e.name === evt.stack;
    });
    const h = entry && entry.held;
    const same =
      h && h.status === evt.status && (!h.commit || !evt.commit_sha || h.commit === evt.commit_sha);
    return same ? HOLD.active : HOLD.released;
  }

  detail.registerPane(DETAIL_TAB.deploy, {
    openClass: 'audit-open',
    build: function (row, slot, opts) {
      const evt = eventFor(row);
      if (!evt) return;
      const peer = row.classList.contains('peer-row');
      const host = row.dataset.host;
      const logHost = peer ? host : '';
      const repoBase = peer ? repoWebURLFor(host) : S.repoWebURL;
      let health = healthMapFor(logHost)[evt.stack];
      const d = {
        diffs: null,
        commits: [],
        loading: false,
        error: null,
        expanded: false,
        repoBase: repoBase,
      };
      const panel = document.createElement('div');
      panel.className = 'detail-panel' + (peer ? ' peer-panel' : '');
      panel.dataset.testid = 'detail-panel';
      panel.dataset.kind = 'deploy';
      panel.dataset.stack = evt.stack;
      panel.dataset.host = peer ? host : S.selfHost;
      panel.dataset.status = evt.status;

      // Shown is the markup last rendered, so an unchanged refresh keeps focus and scroll.
      let shown = '';
      const render = function (tick) {
        const tabs = deployTabs(evt, { commits: d.commits.length });
        const offered = function (t) {
          return tabs.some(function (x) {
            return x.id === t;
          });
        };
        if (!offered(opts.tab)) opts.tab = tabs.length ? tabs[0].id : null;
        const html = deployPanelHTML(evt, {
          host: hostChip(host),
          logs: !!(health && health.services && health.services.length),
          logHost: logHost,
          jump: !isPseudoStack(evt.stack),
          nowMs: Date.now(),
          repoBase: repoBase,
          commits: d.commits,
          queueReason: pendingReason(evt.stack),
          hold: peer ? undefined : holdFor(evt),
          tab: opts.tab,
        });
        const loadError = opts.tab === DEPLOY_TAB.changes && d.error;
        const paneHTML = loadError ? '' : deployPaneHTML(opts.tab, evt, d);
        const next = html + '\0' + (loadError ? d.error : paneHTML);
        if (next === shown) return;
        shown = next;
        panel.dataset.tab = opts.tab || '';
        const target = tick ? document.createElement('div') : panel;
        target.innerHTML = html;
        const pane = target.querySelector('.dp-pane');
        if (loadError) pane.appendChild(createLoadError(d.error, loadDiff));
        else pane.innerHTML = paneHTML;
        if (tick) return detail.patchInPlace(panel, target);
        populateIcon(panel.querySelector('.dp-head .stack-icon'), evt.stack);
        App.clog.reattach(); // an open log sat in the replaced nodes
      };

      const loadDiff = function () {
        d.loading = true;
        d.error = null;
        detail.keepFocus([panel], render);
        fetchDeployDiff(logHost, evt.id, function (diffs, commits, err) {
          if (!slot.live()) return; // closed or replaced while loading
          d.loading = false;
          if (err)
            d.error = peer
              ? 'Couldn’t reach ' + host + ' for the diff.'
              : "Couldn't load the diff.";
          d.diffs = diffs;
          d.commits = commits || [];
          detail.keepFocus([panel], render);
        });
      };

      panel.addEventListener('click', function (e) {
        const retryB = e.target.closest('[data-retry-stack]');
        if (retryB) {
          App.roster.askRetry(retryB);
          return;
        }
        const tabBtn = e.target.closest('.dp-tab');
        if (tabBtn) {
          opts.tab = tabBtn.dataset.tab;
          d.expanded = false;
          detail.keepTabFocus(panel, render);
          return;
        }
        if (e.target.closest('[data-action="output-more"]')) {
          d.expanded = !d.expanded;
          render();
          panel.querySelector('[data-action="output-more"]').focus();
        }
      });
      panel.addEventListener('keydown', function (e) {
        detail.tabKeydown(panel, e);
      });

      slot.onRefresh(function () {
        health = healthMapFor(logHost)[evt.stack];
        render();
      });
      slot.onTick(function () {
        render(true);
      });
      slot.set(panel);
      const hasDiff = peer ? !!evt.id && changedFileCount(evt) > 0 : !!evt.has_diffs;
      if (hasDiff) loadDiff();
      else render();
    },
  });

  // The forge URL arrives after the replayed rows.
  function relinkRowCommits() {
    tbody.querySelectorAll('[data-commit]:not(.peer-row)').forEach(renderRowCommit);
  }

  return {
    relinkRowCommits,
    isDeploying,
    showTable,
    settleInitialState,
    initialStateIsSettled,
    updateDeployingIndicator,
    setRunDrawer,
    applyQueueSnapshot,
    healDrift,
    handleEvent,
    insertRowByTime,
    refreshBadgeHealth,
    refilterDeploys,
    scheduleRefold,
    loadedDeploys,
    showCommit,
    showSingleDeploys,
    schedulePushes,
    showPush,
    openPushId,
    latestPushes: () => answeredPushes(true),
    init,
  };
})();
