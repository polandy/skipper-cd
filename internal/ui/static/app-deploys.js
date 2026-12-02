// Deploys view (ADR-0035 amendment). Other views and the chrome are read at call time; init() runs after the surface registry exists.
// Its type-to-search keydown must register after the panels' Escape handler and before the roster's (see bootstrap order).
App.deploys = (function () {
  const S = App.state;
  const { createLoadError, fetchDiffs, populateIcon } = App.panels;
  const { hostChip, hostChipKeydown, toggleHostFilterTo, peerRecord } = App.hosts;
  const { healthMapFor, repoWebURLFor } = App.resolve;
  const detail = App.detail;
  const VIEW = DETAIL_VIEW.deploys;

  const tbody = document.getElementById('tbody');
  const table = document.getElementById('deploy-table');
  const emptyState = document.getElementById('empty-state');
  const loadingState = document.getElementById('loading-state');

  const deployStatus = document.getElementById('deploy-status');
  const dsActive = deployStatus.querySelector('.ds-active');
  const dsNext = document.getElementById('deploy-next');
  const dsCount = document.getElementById('deploy-count');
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

  // Expanded rows survive the per-poll re-render.
  let orphansOpen = new Set();
  let orphansSectionOpen = false; // the user's manual toggle of the section header
  let announcedOrphans = new Set(); // orphaned projects already surfaced, so a manual close sticks

  function orphanContainerRow(c) {
    const row = document.createElement('div');
    row.className = 'orphan-cont';
    row.setAttribute('data-testid', 'orphan-cont');
    const dot = document.createElement('span');
    dot.className = 'oc-dot ' + orphanStateClass(c.state);
    dot.title = c.state || '';
    const name = document.createElement('span');
    name.className = 'oc-name';
    name.textContent = c.name || c.service || '';
    const image = document.createElement('span');
    image.className = 'oc-image';
    image.textContent = c.image || '';
    image.title = c.image || '';
    row.append(dot, name, image);
    if (c.ports) {
      const ports = document.createElement('span');
      ports.className = 'oc-ports';
      ports.textContent = c.ports;
      row.appendChild(ports);
    }
    const status = document.createElement('span');
    status.className = 'oc-status';
    status.textContent = c.status || c.state || '';
    row.appendChild(status);
    return row;
  }

  function orphanFactRow(key, val, note) {
    const line = document.createElement('div');
    line.className = 'of-line';
    const k = document.createElement('span');
    k.className = 'of-key';
    k.textContent = key;
    const v = document.createElement('span');
    v.className = 'of-val';
    v.textContent = val;
    line.append(k, v);
    if (note) {
      const n = document.createElement('span');
      n.className = 'of-note';
      n.textContent = note;
      line.appendChild(n);
    }
    return line;
  }

  // Orphaned = once deployed by skipper; unmanaged projects are inventory, not news.
  function orphanedProjects() {
    return S.orphansSnap
      .filter(function (o) {
        return o.class === 'orphaned';
      })
      .map(function (o) {
        return o.project;
      });
  }

  // A newly appearing orphan opens the section once; tracked per project so a manual close sticks.
  function openSectionForNewOrphans() {
    const current = orphanedProjects();
    const fresh = current.some(function (p) {
      return !announcedOrphans.has(p);
    });
    announcedOrphans = new Set(current);
    if (fresh) orphansSectionOpen = true;
  }

  function renderOrphans() {
    const wrap = document.getElementById('orphans');
    const body = document.getElementById('orphans-body');
    const count = document.getElementById('orphans-count');
    body.textContent = '';
    const orphaned = orphanedProjects();
    openSectionForNewOrphans(orphaned);
    // Orphaned colour only when one is present; all-unmanaged stays muted.
    count.classList.toggle('has-orphaned', orphaned.length > 0);
    const q = (deployFilter.value || '').trim().toLowerCase();
    count.textContent = String(
      q
        ? S.orphansSnap.filter(function (o) {
            return orphanMatchesQuery(o, q);
          }).length
        : S.orphansSnap.length,
    );
    if (!S.orphansSnap.length) {
      wrap.classList.remove('shown');
      return;
    }
    S.orphansSnap.forEach(function (o) {
      const conts = o.containers || [];
      const item = document.createElement('div');
      item.className = 'orphan-item';
      item.setAttribute('data-testid', 'orphan-item');
      item.setAttribute('data-project', o.project);
      item.setAttribute('data-class', o.class);

      const row = document.createElement(conts.length ? 'button' : 'div');
      row.className = 'orphan-row';
      const caret = document.createElement('span');
      caret.className = 'orphan-caret' + (conts.length ? '' : ' blank');
      caret.textContent = '▶';
      caret.setAttribute('aria-hidden', 'true');
      const tag = document.createElement('span');
      tag.className = 'orphan-tag ' + (o.class === 'orphaned' ? 'orphaned' : 'unmanaged');
      tag.textContent = o.class;
      const name = document.createElement('span');
      name.className = 'orphan-name';
      name.textContent = o.project;
      const dir = document.createElement('span');
      dir.className = 'orphan-dir';
      dir.textContent = o.working_dir || '';
      dir.title = o.working_dir || '';
      const meta = document.createElement('span');
      meta.className = 'orphan-meta';
      meta.textContent = orphanMeta(o);
      row.append(caret, tag, name, dir, meta);

      const detail = document.createElement('div');
      detail.className = 'orphan-detail';
      const vols = o.volumes || [];
      if (o.config_file || vols.length) {
        const facts = document.createElement('div');
        facts.className = 'orphan-facts';
        if (o.config_file) facts.appendChild(orphanFactRow('config', o.config_file));
        if (vols.length)
          facts.appendChild(orphanFactRow('volumes', vols.join(', '), 'kept on prune'));
        detail.appendChild(facts);
      }
      const anyContMatch =
        q &&
        conts.some(function (c) {
          return containerMatchesQuery(c, q);
        });
      conts.forEach(function (c) {
        const crow = orphanContainerRow(c);
        if (anyContMatch && !containerMatchesQuery(c, q)) crow.classList.add('filtered-out');
        detail.appendChild(crow);
      });

      // A non-matching orphan is hidden during search; a matching one auto-expands.
      const orphanMatch = !q || orphanMatchesQuery(o, q);
      item.classList.toggle('filtered-out', !orphanMatch);

      if (conts.length) {
        const startOpen = orphansOpen.has(o.project) || (!!q && orphanMatch);
        item.classList.toggle('open', startOpen);
        row.setAttribute('aria-expanded', startOpen ? 'true' : 'false');
        row.addEventListener('click', function () {
          const open = item.classList.toggle('open');
          row.setAttribute('aria-expanded', open ? 'true' : 'false');
          if (open) {
            orphansOpen.add(o.project);
          } else {
            orphansOpen.delete(o.project);
          }
        });
      }

      item.append(row, detail);
      body.appendChild(item);
    });
    wrap.classList.add('shown');
    applyOrphansSectionOpen();
  }

  function applyOrphansSectionOpen() {
    const q = (deployFilter.value || '').trim().toLowerCase();
    const searchOpen =
      !!q &&
      S.orphansSnap.some(function (o) {
        return orphanMatchesQuery(o, q);
      });
    const open = orphansSectionOpen || searchOpen;
    document.getElementById('orphans').classList.toggle('open', open);
    document.getElementById('orphans-head').setAttribute('aria-expanded', open ? 'true' : 'false');
  }

  // Deploy list starts as a skeleton (T4.17); flips once rows arrive or a snapshot confirms none.
  let initialStateSettled = false;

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
    if (initialStateSettled) return;
    initialStateSettled = true;
    loadingState.style.display = 'none';
    App.stream.clearOfflineNotice();
    if (!hasRows) emptyState.style.display = '';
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
    const delta = S.imageDeltaOn ? stashedChangeCellHTML(row) : '';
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

    populateIcon(row.querySelector('.stack-icon'), evt.stack);
    rowEvents.set(row, evt);
    return row;
  }

  function updateDeployingIndicator() {
    const active = Object.keys(deployingRows);
    const up = S.upcomingSnap;
    if (active.length > 0) {
      deployStatus.className = 'deploy-status active';
      dsActive.textContent = active.join(', ');
      dsNext.innerHTML = up.length ? nextTrailHTML(up) : '';
      dsCount.textContent = up.length ? '+' + up.length : '';
    } else {
      deployStatus.className = 'deploy-status';
      dsActive.textContent = 'idle';
      dsNext.innerHTML = '';
      dsCount.textContent = '';
      setRunDrawer(false); // nothing running; close the panel if open
    }
    const label = deployStatusLabel(active, up);
    deployStatus.title = label;
    deployStatus.setAttribute('aria-label', label);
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
    deployStatus.setAttribute('aria-expanded', String(open));
    App.chrome.manageSurfaceFocus(runDrawer, deployStatus, open);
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
    const when = row.querySelector('.cell-when');
    const old = when.querySelector('.cell-sha');
    if (old) old.remove();
    when.insertAdjacentHTML('beforeend', deployShaHTML(sha, S.repoWebURL));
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
      if (versionCell)
        versionCell.innerHTML = S.imageDeltaOn ? stashedChangeCellHTML(existing) : '';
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

  const timeModeBtns = [
    document.getElementById('time-mode'),
    document.getElementById('roster-time-mode'),
  ];

  function setTimeCell(cell, ts) {
    const t = timeLabelPair(ts, S.absoluteTime);
    cell.textContent = t.text;
    cell.title = t.title;
  }

  function applyTimeMode() {
    timeModeBtns.forEach(function (btn) {
      if (!btn) return;
      btn.classList.toggle('active', S.absoluteTime);
      btn.title = S.absoluteTime ? 'Switch to relative time' : 'Switch to absolute time';
    });
    tbody.querySelectorAll('.cell-time').forEach(function (cell) {
      const ts = cell.dataset.ts;
      if (!ts) return;
      setTimeCell(cell, ts);
    });
  }

  // Collapses the column when off (an empty one keeps taking width) and fills/empties rendered cells from the stash so the toggle is live.
  const imageDeltaBtn = document.getElementById('image-delta-toggle');
  const deployTable = document.getElementById('deploy-table');

  function applyImageDelta() {
    if (imageDeltaBtn) {
      imageDeltaBtn.classList.toggle('active', S.imageDeltaOn);
      imageDeltaBtn.title = S.imageDeltaOn ? 'Hide the Changes column' : 'Show the Changes column';
    }
    if (deployTable) deployTable.classList.toggle('no-version', !S.imageDeltaOn);
    tbody.querySelectorAll('.event-row[data-stack]').forEach(function (row) {
      const cell = row.querySelector('.col-version');
      if (!cell) return;
      cell.innerHTML = S.imageDeltaOn ? stashedChangeCellHTML(row) : '';
    });
  }

  // Type-to-search by stack name: no header control, the bar folds down on the first keystroke.
  const deployFilterWrap = document.getElementById('deploy-filter-wrap');
  const deployFilter = document.getElementById('deploy-filter');
  const deployFilterClear = document.getElementById('deploy-filter-clear');
  const deployFilterCount = document.getElementById('deploy-filter-count');
  const deployFilterEmpty = document.getElementById('deploy-filter-empty');
  const deployStatusFilterEl = document.getElementById('deploy-status-filter');

  // Deliberately not persisted: a sticky exclusion filter silently hides rows across sessions (as Logs severity chips did).
  let deployStatusFilter = [];

  // Counts per present status; an active status that aged out stays at 0 so it remains clearable.
  function renderDeployStatusChips() {
    const counts = {};
    tbody.querySelectorAll('.event-row[data-status]').forEach(function (row) {
      const s = row.dataset.status;
      if (s) counts[s] = (counts[s] || 0) + 1;
    });
    deployStatusFilter.forEach(function (s) {
      if (counts[s] === undefined) counts[s] = 0;
    });
    deployStatusFilterEl.innerHTML = deployStatusChipsHTML(counts, deployStatusFilter);
  }

  function applyDeployFilter() {
    const q = (deployFilter.value || '').trim().toLowerCase();
    const statuses = deployStatusFilter;
    deployFilterWrap.classList.toggle('has-value', q.length > 0);
    let total = 0,
      shown = 0,
      visible = false;
    const kids = tbody.children;
    for (let i = 0; i < kids.length; i++) {
      const el = kids[i];
      if (el.dataset && el.dataset.testid === 'deploy-row') {
        total++;
        visible =
          el.dataset.stack.toLowerCase().indexOf(q) !== -1 &&
          (statuses.length === 0 || statuses.indexOf(el.dataset.status) !== -1);
        if (visible) shown++;
      }
      el.classList.toggle('filtered-out', !visible);
    }
    renderOrphans();
    if (q) {
      for (let j = 0; j < S.orphansSnap.length; j++) {
        total++;
        if (orphanMatchesQuery(S.orphansSnap[j], q)) shown++;
      }
    }
    const narrowing = q.length > 0 || statuses.length > 0;
    deployFilterCount.textContent = narrowing ? shown + '/' + total : '';
    const none = narrowing && total > 0 && shown === 0;
    deployFilterEmpty.classList.toggle('show', none);
    // "No stack matches" would blame the name query for rows the chips hid.
    if (statuses.length > 0) {
      deployFilterEmpty.textContent = 'Nothing matches the active filters.';
    } else {
      deployFilterEmpty.innerHTML = 'No stack matches “<span id="deploy-filter-empty-q"></span>”.';
      document.getElementById('deploy-filter-empty-q').textContent = q;
    }
    renderDeployStatusChips();
    detail.relayout(); // a side panel follows its row out of view
    scheduleRefold();
  }

  function refilterDeploys() {
    if (deployFilterWrap.classList.contains('has-value') || deployStatusFilter.length > 0) {
      applyDeployFilter();
    } else {
      if (deployFilterWrap.classList.contains('revealed')) renderDeployStatusChips();
      scheduleRefold();
    }
  }

  function revealDeployFilter(on) {
    deployFilterWrap.classList.toggle('revealed', on);
    if (on) renderDeployStatusChips();
    App.chrome.syncStackSearchBtn();
  }

  function clearDeployFilter(hide) {
    deployFilter.value = '';
    deployStatusFilter = []; // Esc/clear drops the chips with the query
    applyDeployFilter();
    if (hide) {
      revealDeployFilter(false);
      deployFilter.blur();
    }
  }

  function presetDeployStatusFilter(statuses) {
    deployFilter.value = '';
    deployStatusFilter = statuses.slice();
    revealDeployFilter(true);
    applyDeployFilter();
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
    Object.keys(queuedRows).forEach(function (stack) {
      if (!S.queueByStack[stack]) removeQueuedRow(stack);
    });
    refreshPendingCauses();
  }
  function applyOrphansSnapshot() {
    if (deployFilterWrap.classList.contains('has-value')) applyDeployFilter();
    else renderOrphans();
  }
  function filterRevealed() {
    return deployFilterWrap.classList.contains('revealed');
  }
  function openFilter() {
    revealDeployFilter(true);
    deployFilter.focus();
  }
  function incidentPresetIsActive(statuses) {
    return incidentPresetActive(deployStatusFilter, deployFilter.value, statuses);
  }

  function init() {
    (function () {
      document.getElementById('orphans-head').addEventListener('click', function () {
        orphansSectionOpen = !orphansSectionOpen;
        applyOrphansSectionOpen();
      });
    })();

    deployStatus.addEventListener('click', function () {
      if (!deployStatus.classList.contains('active')) return; // only openable during a run
      setRunDrawer(!runDrawer.classList.contains('open'));
    });

    deployStatus.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        deployStatus.click();
      }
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
      within: [runDrawer, deployStatus],
    });

    timeModeBtns.forEach(function (btn) {
      if (!btn) return;
      btn.addEventListener('click', function () {
        S.absoluteTime = !S.absoluteTime;
        localStorage.setItem('timeMode', S.absoluteTime ? 'absolute' : 'relative');
        applyTimeMode();
        // Not in applyTimeMode: its setup-time call runs before the roster block initializes (TDZ).
        if (App.chrome.activeView() === 'stacks') App.roster.renderRoster();
      });
    });

    applyTimeMode();

    if (imageDeltaBtn) {
      imageDeltaBtn.addEventListener('click', function () {
        S.imageDeltaOn = !S.imageDeltaOn;
        // Store only the off choice so a first-time visitor gets the default.
        if (S.imageDeltaOn) localStorage.removeItem('imageDelta');
        else localStorage.setItem('imageDelta', 'off');
        applyImageDelta();
      });
    }

    applyImageDelta();

    deployStatusFilterEl.addEventListener('click', function (e) {
      const chip = e.target.closest('.status-chip');
      if (!chip) return;
      const s = chip.dataset.status;
      const i = deployStatusFilter.indexOf(s);
      if (i === -1) deployStatusFilter.push(s);
      else deployStatusFilter.splice(i, 1);
      applyDeployFilter();
    });

    deployFilter.addEventListener('input', applyDeployFilter);

    deployFilter.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') {
        e.stopPropagation();
        if (deployFilter.value || deployStatusFilter.length > 0)
          clearDeployFilter(false); // first Esc clears query and chips together
        else {
          revealDeployFilter(false);
          deployFilter.blur();
        } // second Esc folds away
      }
    });

    deployFilter.addEventListener('blur', function (e) {
      // A chip click blurs the input first; folding here would take the chip with it.
      if (e.relatedTarget && deployStatusFilterEl.contains(e.relatedTarget)) return;
      // Folding with chips active would leave rows hidden by an off-screen filter.
      if (!deployFilter.value && deployStatusFilter.length === 0) revealDeployFilter(false);
    });

    deployFilterClear.addEventListener('click', function () {
      clearDeployFilter(false);
      deployFilter.focus();
    });

    // Mobile entry: the "Search stacks" row reveals and focuses the filter; hidden on desktop.
    // setViewOptions is hoisted from further down this scope; keep it a function declaration.
    document.getElementById('deploy-search-open').addEventListener('click', function () {
      App.chrome.setViewOptions(false);
      revealDeployFilter(true);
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
      if (App.chrome.activeView() !== 'deploys' || !hasRows) return;
      if (e.key === 'Escape') {
        if (deployFilterWrap.classList.contains('revealed')) clearDeployFilter(true);
        return;
      }
      if (e.key.length === 1 && e.key !== ' ') {
        revealDeployFilter(true);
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
    const hostChip = e.target.closest('.host-mono');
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
      case 'close':
        detail.close(VIEW);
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
    App.chrome.jumpToStack(DETAIL_VIEW.stacks, stack);
    App.roster.showDetail(stack, host, tab);
  }

  function eventFor(row) {
    return row.classList.contains('peer-row') ? peerRecord(row) : rowEvents.get(row);
  }

  // A peer's diff goes through the primary's proxy; a 404 (evicted event) is no diff, not an error.
  function loadDeployDiff(row, evt, cb) {
    if (!row.classList.contains('peer-row')) {
      fetchDiffs(evt.id, cb);
      return;
    }
    const host = row.dataset.host;
    fetch(
      '/api/peers/' + encodeURIComponent(host) + '/events/' + encodeURIComponent(evt.id) + '/diffs',
    )
      .then(function (r) {
        if (r.ok) return r.json();
        if (r.status >= 500) throw new Error('unreachable');
        return null;
      })
      .then(function (data) {
        cb((data && data.diffs) || null, null, null);
      })
      .catch(function (err) {
        cb(null, null, err);
      });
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
      const render = function () {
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
          tab: opts.tab,
        });
        const loadError = opts.tab === DEPLOY_TAB.changes && d.error;
        const paneHTML = loadError ? '' : deployPaneHTML(opts.tab, evt, d);
        const next = html + '\0' + (loadError ? d.error : paneHTML);
        if (next === shown) return;
        shown = next;
        panel.dataset.tab = opts.tab || '';
        panel.innerHTML = html;
        populateIcon(panel.querySelector('.dp-head .stack-icon'), evt.stack);
        const pane = panel.querySelector('.dp-pane');
        if (loadError) pane.appendChild(createLoadError(d.error, loadDiff));
        else pane.innerHTML = paneHTML;
      };

      const loadDiff = function () {
        d.loading = true;
        d.error = null;
        render();
        loadDeployDiff(row, evt, function (diffs, commits, err) {
          if (!slot.live()) return; // closed or replaced while loading
          d.loading = false;
          if (err)
            d.error = peer
              ? 'Couldn’t reach ' + host + ' for the diff.'
              : "Couldn't load the diff.";
          d.diffs = diffs;
          d.commits = commits || [];
          if (!peer && d.commits.length) setRowCommit(row, d.commits[0].sha);
          render();
        });
      };

      panel.addEventListener('click', function (e) {
        const tabBtn = e.target.closest('.dp-tab');
        if (tabBtn) {
          opts.tab = tabBtn.dataset.tab;
          d.expanded = false;
          render();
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
      slot.set(panel);
      const hasDiff = peer ? !!evt.id && changedFileCount(evt) > 0 : !!evt.has_diffs;
      if (hasDiff) loadDiff();
      else render();
    },
  });

  return {
    isDeploying,
    showTable,
    settleInitialState,
    initialStateIsSettled,
    updateDeployingIndicator,
    setRunDrawer,
    applyQueueSnapshot,
    applyOrphansSnapshot,
    handleEvent,
    insertRowByTime,
    refilterDeploys,
    scheduleRefold,
    clearDeployFilter,
    presetDeployStatusFilter,
    filterRevealed,
    openFilter,
    incidentPresetIsActive,
    init,
  };
})();
