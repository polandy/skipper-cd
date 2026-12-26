// app-roster.js — the Stacks view (docs/dev/stack-roster-spec.md), attached as App.roster (ADR-0035).
// App.chrome, App.deploys and App.stream are read at call time; init() order keeps the stacks type-to-search behind the deploys one.
App.roster = (function () {
  const S = App.state;
  const { repoWebURLFor, stackUpdatesFor, stackHealthFor, appLinksMapFor } = App.resolve;
  const {
    toggleAppLinkPopover,
    closeAppLinkPopover,
    populateIcon,
    createAuditPanel,
    historyView,
    createHealthPanel,
    createLogsPanel,
    createSetupPanel,
  } = App.panels;
  const { hostChip, hostTag, hostChipKeydown, applyHostFilter, toggleHostFilterTo } = App.hosts;
  const detail = App.detail;
  const VIEW = DETAIL_VIEW.stacks;

  function liveHealthStatusFor(stack, host) {
    return liveStackHealthStatus(S.peersSnap, S.selfHost, host, S.healthSnap, stack);
  }

  const STATE_FMT = Object.freeze({ clock: clockTime, ago: formatTime });

  // stackState's input for a roster entry on host ('' = local); a peer fans in no queue, autosync or running deploy.
  function stateInput(entry, host) {
    const c = {
      entry: entry,
      health: stackHealthFor(entry.name, host),
      autosyncOn: true,
      deploying: false,
      upcoming: false,
      hostLost: false,
      nowMs: Date.now(),
    };
    if (host) {
      const p = ((S.peersSnap && S.peersSnap.peers) || []).find(function (x) {
        return x.name === host;
      });
      c.hostLost = !!p && (!p.reachable || !!p.stale);
    } else {
      const own = ((S.autosyncSnap && S.autosyncSnap.stacks) || []).find(function (x) {
        return x.name === entry.name;
      });
      c.pending = S.queueByStack[entry.name];
      c.autosyncOn = !own || own.effective;
      c.deploying = App.deploys.isDeploying(entry.name);
      c.upcoming = S.upcomingSnap.indexOf(entry.name) !== -1;
    }
    return c;
  }

  function stateFor(entry, host) {
    return stackState(stateInput(entry, host), STATE_FMT);
  }

  // What a row says about its stack's state: the parts the row renderers take.
  function rowState(entry, host) {
    const c = stateInput(entry, host);
    const summary = stackState(c, STATE_FMT);
    return {
      entry: entry,
      health: entry.disabled ? null : c.health,
      summary: summary,
      sentence: stackStory(c, summary, STATE_FMT).sentence,
    };
  }

  function rowHostTag(host) {
    return host ? hostTag(host) : '';
  }

  // An unchanged node stays, so a poll drops no click on a cell.
  function patchCell(cell, html) {
    const fresh = cell.cloneNode(false);
    fresh.innerHTML = html;
    detail.patchInPlace(cell, fresh);
  }

  // Rewrites the state word, count and second line in place; a row never moves.
  function patchRowState(row, entry, host) {
    const s = rowState(entry, host);
    patchCell(row.querySelector('.roster-state'), rosterStateCellHTML(s.summary));
    patchCell(row.querySelector('.roster-health'), rosterHealthHTML(s.health));
    patchCell(row.querySelector('.roster-note'), rosterNoteHTML(entry, s.summary, s.sentence));
  }

  function ownRows() {
    return allRows.filter(function (row) {
      return !row.classList.contains('peer-row');
    });
  }

  function findOwnRow(name) {
    return ownRows().find(function (row) {
      return row.dataset.stack === name;
    });
  }

  function refreshRosterStates() {
    ownRows().forEach(function (row) {
      const entry = S.rosterSnap.find(function (x) {
        return x.name === row.dataset.stack;
      });
      if (entry) patchRowState(row, entry, '');
    });
    refreshOpenDetail();
  }

  // The verdict follows what the rows follow: autosync, queue, upcoming and deploy events.
  function refreshOpenDetail(stack) {
    detail.refresh(stack);
    App.clog.reattach();
    App.stream.applyRunPhase();
  }

  // Unchanged polls rebuild no peer row, so its ages are patched on the clock tick.
  function tickPeerRows() {
    allRows.forEach(function (row) {
      if (!row.classList.contains('peer-row')) return;
      const d = rowData.get(row);
      const fresh = row.cloneNode(true);
      patchRowState(fresh, d.entry, d.host);
      const when = fresh.querySelector('.roster-when');
      const t = timeLabelPair(rosterLastDeploy(d.entry, false).at, S.absoluteTime);
      when.textContent = t.text;
      if (t.title) when.setAttribute('title', t.title);
      ['.roster-state', '.roster-health', '.roster-note', '.roster-when'].forEach(function (cell) {
        detail.patchInPlace(row.querySelector(cell), fresh.querySelector(cell));
      });
    });
    if (groupsByHost()) tickHostNotes();
    refreshFilter();
  }

  // Only a lost host's note carries an age, and only lost hosts group without rows.
  function tickHostNotes() {
    const heads = Array.from(rosterList.querySelectorAll('.roster-group-head'));
    rosterHostGroups([], App.hosts.selectedHosts()).forEach(function (g) {
      const head = heads.find((el) => el.dataset.group === g.key);
      if (head) head.querySelector('.roster-group-note').textContent = g.note;
    });
  }

  const SORT_KEY = 'rosterSort';
  const GROUP_KEY = 'rosterGroup';
  const FOLDED_KEY = 'rosterFolded';
  const UNFOLDED_KEY = 'rosterUnfolded';
  let allRows = []; // every row node; a folded group's rows are held here, out of the page
  const visitOpen = new Set(); // group ids a detail or a jump opened, never stored
  const headRows = new WeakMap(); // heading → its rows
  let jumpTarget = ''; // row key whose group the next layout opens
  const rowData = new WeakMap(); // row → {entry, host}; host '' is the own one
  const placed = new Map(); // row key → the state the row was last placed by
  // Expanded rows survive the per-poll re-render.
  let orphansOpen = new Set();
  let healthKnown = false; // the first current, non-empty health snapshot arrived; it re-sorts the roster once
  let announcedOrphans = null; // orphaned projects seen so far; null before the first snapshot

  function orphanContainerRow(c) {
    const row = document.createElement('div');
    row.className = 'orphan-cont';
    row.setAttribute('data-testid', 'orphan-cont');
    const dot = document.createElement('span');
    dot.className = 'oc-dot ' + orphanStateClass(c.state);
    // The state is only the dot's colour, so it rides the tap-tip and the accessible name.
    dot.title = c.state || '';
    dot.dataset.taptip = '';
    dot.setAttribute('role', 'img');
    dot.setAttribute('aria-label', c.state || 'unknown');
    const name = document.createElement('span');
    name.className = 'oc-name';
    name.textContent = c.name || c.service || '';
    const image = document.createElement('span');
    image.className = 'oc-image';
    image.textContent = c.image || '';
    image.title = c.image || ''; // ellipsised: the full reference rides the tap-tip
    image.dataset.taptip = '';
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
    k.className = 'eyebrow';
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

  // One fold for every grouping mode.
  const ORPHAN_SCOPE = 'all';
  const ORPHAN_GROUP = 'orphans';
  const ORPHAN_ID = ORPHAN_SCOPE + ':' + ORPHAN_GROUP;

  // A project newly orphaned since the page opened unfolds the group; nothing is stored.
  function unfoldForNewOrphans() {
    if (!S.orphansDetected) return;
    const current = orphanedProjects();
    const seen = announcedOrphans;
    if (seen && current.some((p) => !seen.has(p))) visitOpen.add(ORPHAN_ID);
    announcedOrphans = new Set(current);
  }

  function renderOrphans() {
    const body = document.getElementById('orphans-body');
    body.textContent = '';
    unfoldForNewOrphans();
    const q = (rosterFilter.value || '').trim().toLowerCase();
    S.orphansSnap.forEach(function (o) {
      const conts = o.containers || [];
      const item = document.createElement('div');
      item.className = 'orphan-item';
      item.setAttribute('data-testid', 'orphan-item');
      item.setAttribute('data-project', o.project);
      item.setAttribute('data-class', o.class);

      const row = document.createElement('button');
      row.type = 'button';
      row.className = 'orphan-row';
      const caret = document.createElement('span');
      caret.className = 'orphan-caret';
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
      dir.textContent = o.repo_path || o.working_dir || '';
      dir.title = dir.textContent; // ellipsised: the full path rides the tap-tip
      dir.dataset.taptip = '';
      const meta = document.createElement('span');
      meta.className = 'orphan-meta';
      meta.textContent = orphanMeta(o);
      row.append(caret, tag, name, dir, meta);

      const detail = document.createElement('div');
      detail.className = 'orphan-detail';
      const vols = o.volumes || [];
      const down = orphanDownCommand(o);
      if (o.config_file || vols.length) {
        const facts = document.createElement('div');
        facts.className = 'orphan-facts';
        if (o.config_file) facts.appendChild(orphanFactRow('config', o.config_file));
        if (vols.length)
          facts.appendChild(orphanFactRow('volumes', vols.join(', '), 'never removed'));
        detail.appendChild(facts);
      }
      const why = document.createElement('p');
      why.className = 'orphan-why';
      why.textContent = orphanExplanation(o, S.selfHost);
      detail.appendChild(why);
      if (down) {
        const cmd = document.createElement('code');
        cmd.className = 'orphan-cmd';
        cmd.dataset.testid = 'orphan-remove';
        cmd.textContent = down;
        detail.appendChild(cmd);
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

      item.append(row, detail);
      body.appendChild(item);
    });
    applyOrphansGroup();
  }

  // The heading, fold and visibility of the last group; the heading stays the same node, so it keeps focus.
  function applyOrphansGroup() {
    const q = (rosterFilter.value || '').trim().toLowerCase();
    const matching = q
      ? S.orphansSnap.filter((o) => orphanMatchesQuery(o, q)).length
      : S.orphansSnap.length;
    const folded = rosterGroupFolded(
      ORPHAN_SCOPE,
      ORPHAN_GROUP,
      store.get(FOLDED_KEY),
      store.get(UNFOLDED_KEY),
      narrowing() || visitOpen.has(ORPHAN_ID),
    );
    const head = orphansEl.querySelector('.roster-group-head');
    head.setAttribute('aria-expanded', String(!folded));
    if (narrowing()) head.setAttribute('aria-disabled', 'true');
    else head.removeAttribute('aria-disabled');
    const count = head.querySelector('.roster-group-count');
    count.textContent = String(matching);
    // The orphaned colour only when such a project is present; all-unmanaged stays neutral.
    if (orphanedProjects().length) count.dataset.tone = 'orphaned';
    else delete count.dataset.tone;
    orphansEl.classList.toggle('shown', matching > 0 && rosterChip === 'all' && selfSelected());
    orphansEl.classList.toggle('folded', folded);
  }

  function selfSelected() {
    return App.hosts.selectedHosts().some((h) => h.self);
  }

  function toggleOrphans() {
    if (narrowing()) return;
    const fold = !orphansEl.classList.contains('folded');
    if (fold) visitOpen.delete(ORPHAN_ID);
    const choice = rosterFoldChoice(
      ORPHAN_SCOPE,
      ORPHAN_GROUP,
      fold,
      store.get(FOLDED_KEY),
      store.get(UNFOLDED_KEY),
    );
    store.set(choice.storeKey, choice.value);
    applyOrphansGroup();
  }

  function revealOrphans() {
    App.chrome.switchView(VIEW);
    clearRosterFilter();
    if (!selfSelected()) App.hosts.showAllHosts();
    visitOpen.add(ORPHAN_ID);
    applyOrphansGroup();
    orphansEl.scrollIntoView({ block: 'center' });
  }

  // Every host's rows as nowModel takes them; the host selection does not apply.
  function modelRows() {
    const row = function (entry, peer) {
      const input = stateInput(entry, peer);
      return {
        host: peer || S.selfHost,
        self: !peer,
        entry: entry,
        input: input,
        state: stackState(input, STATE_FMT),
      };
    };
    const rows = S.rosterSnap.map(function (entry) {
      return row(entry, '');
    });
    ((S.peersSnap && S.peersSnap.peers) || []).forEach(function (p) {
      const roster = (p.state && p.state.stacks && p.state.stacks.roster) || [];
      roster.forEach(function (entry) {
        rows.push(row(entry, p.name));
      });
    });
    return rows;
  }

  function renderRoster() {
    const list = document.getElementById('roster-list');
    const focused = focusedInList(list);
    list.textContent = '';
    document.getElementById('roster-empty').innerHTML = emptyStateHTML(
      S.rosterKnown ? 'stacksNone' : 'stacksLoading',
    );
    closeAppLinkPopover();
    S.rosterSnap.forEach(function (entry) {
      const deploying = App.deploys.isDeploying(entry.name);
      const last = rosterLastDeploy(entry, deploying);
      const row = document.createElement('div');
      row.className = entry.disabled ? 'roster-row disabled' : 'roster-row';
      row.dataset.testid = 'roster-row';
      row.dataset.stack = entry.name;
      row.dataset.host = S.selfHost;
      rowData.set(row, { entry: entry, host: '' });
      // UI_SPEC.md "Updates filter": the flag rides the same 'stacks' snapshot.
      if (stackHasUpdate(stackUpdatesFor(entry.name, ''))) row.dataset.updates = '1';
      // Health marker for the severity bar + tint; disabled stacks aren't polled.
      const rowHealth = entry.disabled ? null : S.healthSnap[entry.name];
      if (rowHealth && rowHealth.status) row.dataset.health = rowHealth.status;
      row.innerHTML = tableRowHTML(ROW_KIND.roster, {
        ...rowState(entry, ''),
        host: rowHostTag(S.selfHost),
        stack: entry.name,
        version: rosterVersionCellHTML(
          entry.name,
          rowHealth,
          entry.disabled,
          stackUpdatesFor(entry.name, ''),
        ),
        update: rosterUpdateCellHTML(stackUpdatesFor(entry.name, '')),
        status: rosterStatusHTML(entry, deploying, liveHealthStatusFor(entry.name, '')),
        lastAt: last.at,
        absolute: S.absoluteTime,
        commit: last.commit,
      });
      populateIcon(row.querySelector('.stack-icon'), entry.name);
      list.appendChild(row);
    });
    renderPeerRosterRows(list);
    allRows = Array.from(list.querySelectorAll('.roster-row'));
    // A 'stacks' snapshot lands after every run, so re-open the selection on its rebuilt row.
    detail.reapply(VIEW, allRows);
    App.clog.reattach();
    // Grouping and order are applied at a full render, never on a health poll.
    layoutRows();
    applyHostFilter();
    refreshFilter();
    if (focused) restoreFocus(focused);
    App.stream.applyRunPhase();
    App.chrome.renderUpdateBadge();
    openPendingLink();
  }

  // What a re-render has to give the focus back to: a row's toggle or a group heading.
  function focusedInList(list) {
    const el = document.activeElement;
    if (!list.contains(el)) return null;
    if (el.classList.contains('roster-group-head')) return { group: el.dataset.group };
    if (!el.classList.contains('row-toggle')) return null;
    const row = el.closest('.roster-row');
    return { stack: row.dataset.stack, host: row.dataset.host };
  }

  function restoreFocus(at) {
    if (at.group !== undefined) return focusGroupHead(at.group);
    const row = findRow(at.stack, at.host);
    if (!row) return;
    if (row.isConnected) row.querySelector('.row-toggle').focus({ preventScroll: true });
    else focusHeadOf(row);
  }

  // Peer rows open the same detail panel read-only.
  function renderPeerRosterRows(list) {
    if (!S.peersSnap) return;
    (S.peersSnap.peers || []).forEach(function (p) {
      const roster = (p.state && p.state.stacks && p.state.stacks.roster) || [];
      roster.forEach(function (entry) {
        // deploying=false: deployingRows is the primary's own in-flight set.
        const last = rosterLastDeploy(entry, false);
        const health = stackHealthFor(entry.name, p.name);
        const row = document.createElement('div');
        row.className =
          'roster-row peer-row' +
          (entry.disabled ? ' disabled' : '') +
          (p.stale ? ' peer-stale' : '');
        row.dataset.testid = 'roster-row';
        row.dataset.stack = entry.name;
        row.dataset.host = p.name;
        rowData.set(row, { entry: entry, host: p.name });
        if (stackHasUpdate(stackUpdatesFor(entry.name, p.name))) row.dataset.updates = '1';
        row.dataset.status = entry.last_status || '';
        if (entry.last_commit) row.dataset.commit = entry.last_commit;
        row.innerHTML = tableRowHTML(ROW_KIND.roster, {
          ...rowState(entry, p.name),
          host: rowHostTag(p.name),
          stack: entry.name,
          version: rosterVersionCellHTML(
            entry.name,
            health,
            entry.disabled,
            stackUpdatesFor(entry.name, p.name),
          ),
          update: rosterUpdateCellHTML(stackUpdatesFor(entry.name, p.name)),
          status: rosterStatusHTML(entry, false, liveHealthStatusFor(entry.name, p.name)),
          lastAt: last.at,
          absolute: S.absoluteTime,
          commit: last.commit,
        });
        populateIcon(row.querySelector('.stack-icon'), entry.name);
        list.appendChild(row);
      });
    });
  }

  // Rebuilds only the peer rows, leaving local rows and an open local panel intact.
  function refreshPeerRosterRows() {
    const list = document.getElementById('roster-list');
    const focused = focusedInList(list);
    const openRow = detail.openRow(VIEW);
    const peerOpen = !!openRow && openRow.classList.contains('peer-row');
    const keep = openRow ? Array.from(list.querySelectorAll('.roster-row'), rowKey) : null;
    const own = ownRows();
    list.querySelectorAll('.roster-row.peer-row, .detail-panel.peer-panel').forEach(function (r) {
      r.remove();
    });
    renderPeerRosterRows(list);
    const peers = Array.from(list.querySelectorAll('.roster-row.peer-row'));
    allRows = own.concat(peers);
    if (peerOpen) detail.reapply(VIEW, peers);
    App.chrome.carryFlash(peers);
    App.clog.reattach();
    layoutRows(keep);
    if (focused) restoreFocus(focused);
    openPendingLink();
  }

  function rowKey(row) {
    const d = rowData.get(row);
    return d.host + '/' + d.entry.name;
  }

  // Takes the headings out and returns each row, folded ones too, with the panels trailing it.
  function takeRowBlocks() {
    const blocks = new Map(
      allRows.map(function (row) {
        return [row, [row]];
      }),
    );
    let block = null;
    Array.from(rosterList.children).forEach(function (el) {
      if (el.classList.contains('roster-group-head')) {
        el.remove();
        block = null;
      } else if (el.classList.contains('roster-row')) block = blocks.get(el) || null;
      else if (block) block.push(el);
    });
    return blocks;
  }

  function groupHead(group, folded) {
    const t = document.createElement('template');
    t.innerHTML = rosterGroupHeadHTML(group, folded, narrowing());
    const head = t.content.firstChild;
    headRows.set(
      head,
      group.rows.map((r) => r.row),
    );
    return head;
  }

  // While a text or a chip narrows the list, no group is folded.
  function narrowing() {
    return rosterFilter.value.trim() !== '' || rosterChip !== 'all';
  }

  function groupId(key) {
    return rosterGroup.value + ':' + key;
  }

  // Marks the group of the open detail or of a jump's target as opened for this visit.
  function isGroupFolded(group, openRow) {
    const id = groupId(group.key);
    const targeted = group.rows.some(function (r) {
      return r.row === openRow || r.key === jumpTarget;
    });
    if (targeted) visitOpen.add(id);
    return rosterGroupFolded(
      rosterGroup.value,
      group.key,
      store.get(FOLDED_KEY),
      store.get(UNFOLDED_KEY),
      narrowing() || visitOpen.has(id),
    );
  }

  function groupsByHost() {
    return rosterGroup.value === 'host';
  }

  // Puts the rows under their headings; keep is the order to hold while a detail is open.
  function layoutRows(keep) {
    // Read before the headings and folded rows leave the page.
    const active = document.activeElement;
    const held = focusedInList(rosterList);
    const heldRow = rosterList.contains(active) ? active.closest('.roster-row') : null;
    const blocks = takeRowBlocks();
    const rows = Array.from(blocks.keys(), function (row) {
      const d = rowData.get(row);
      const key = rowKey(row);
      const keptState = keep && rosterGroup.value === 'state' && placed.get(key);
      const state = keptState || stateFor(d.entry, d.host);
      placed.set(key, state);
      return { host: d.host || S.selfHost, self: !d.host, entry: d.entry, state, row, key };
    });
    const at = function (r) {
      const i = keep.indexOf(r.key);
      return i === -1 ? keep.length : i;
    };
    const order = [];
    const take = function (row, hidden) {
      blocks.get(row).forEach(function (el) {
        el.classList.toggle('host-hidden', hidden);
        order.push(el);
      });
      blocks.delete(row);
    };
    const hosts = App.hosts.selectedHosts();
    const groups = rows.length
      ? rosterGroups(rows, rosterGroup.value, rosterSort.value, hosts)
      : [];
    const openRow = detail.openRow(VIEW);
    const away = [];
    groups.forEach(function (g) {
      if (keep) g.rows.sort((a, b) => at(a) - at(b));
      const folded = !!g.title && isGroupFolded(g, openRow);
      if (g.title) order.push(groupHead(g, folded));
      g.rows.forEach(function (r) {
        if (r.key === jumpTarget) jumpTarget = '';
        if (!folded) return take(r.row, false);
        r.row.classList.remove('host-hidden');
        away.push.apply(away, blocks.get(r.row));
        blocks.delete(r.row);
      });
    });
    // What no group took belongs to an unselected host.
    Array.from(blocks.keys()).forEach((row) => take(row, true));
    // A hook log trailing a row goes with its group.
    if (away.some((el) => el.classList.contains('clog-panel'))) App.clog.close();
    away.forEach((el) => el.remove());
    placeNodes(order);
    if (held && held.group !== undefined) focusGroupHead(held.group);
    else if (heldRow && !heldRow.isConnected) focusHeadOf(heldRow);
    App.stream.applyRunPhase(); // a row back from a folded group lacks its running phase
  }

  function focusGroupHead(key) {
    const head = Array.from(rosterList.querySelectorAll('.roster-group-head')).find(
      (el) => el.dataset.group === key,
    );
    // A group that lost its last row has no heading left.
    if (head) head.focus({ preventScroll: true });
    else rosterChips.focusChosen({ preventScroll: true });
  }

  function focusHeadOf(row) {
    const head = Array.from(rosterList.querySelectorAll('.roster-group-head')).find((el) =>
      headRows.get(el).includes(row),
    );
    if (head) head.focus({ preventScroll: true });
  }

  // Opens the group of a jump's or deep link's row and returns that row.
  function revealRow(stack, host) {
    const row = findRow(stack, host);
    if (row && !row.isConnected) {
      jumpTarget = rowKey(row);
      layoutRows();
      refreshFilter();
    }
    return row;
  }

  function toggleGroup(head) {
    if (narrowing()) return;
    const key = head.dataset.group;
    const fold = head.getAttribute('aria-expanded') === 'true';
    if (fold) {
      const open = detail.openRow(VIEW);
      if (open && headRows.get(head).indexOf(open) !== -1) detail.close(VIEW);
      visitOpen.delete(groupId(key));
    }
    const choice = rosterFoldChoice(
      rosterGroup.value,
      key,
      fold,
      store.get(FOLDED_KEY),
      store.get(UNFOLDED_KEY),
    );
    store.set(choice.storeKey, choice.value);
    layoutRows();
    refreshFilter();
    focusGroupHead(key);
  }

  // Moves only what is out of place, so focus and scroll survive.
  function placeNodes(order) {
    const active = document.activeElement;
    order.forEach(function (el, i) {
      if (rosterList.children[i] !== el) {
        rosterList.insertBefore(el, rosterList.children[i] || null);
      }
    });
    if (active !== document.activeElement && rosterList.contains(active)) {
      active.focus({ preventScroll: true });
    }
  }

  const rosterList = document.getElementById('roster-list');
  const stacksView = document.getElementById('stacks-view');
  const rosterBar = document.getElementById('roster-bar');
  const rosterFilterWrap = document.getElementById('roster-filter-wrap');
  const rosterFilter = document.getElementById('roster-filter');
  const rosterFilterClear = document.getElementById('roster-filter-clear');
  const rosterFilterCount = document.getElementById('roster-filter-count');
  const rosterFilterEmpty = document.getElementById('roster-filter-empty');
  const rosterSort = document.getElementById('roster-sort');
  rosterSort.value = store.get(SORT_KEY);
  if (rosterSort.selectedIndex < 0) rosterSort.selectedIndex = 0; // nothing or an unknown value stored
  const rosterGroup = document.getElementById('roster-group');
  rosterGroup.value = store.get(GROUP_KEY);
  if (rosterGroup.selectedIndex < 0) rosterGroup.selectedIndex = 0;
  const rosterChipsEl = document.getElementById('roster-chips');
  const orphansEl = document.getElementById('orphans');

  // The table needs 1000px and the whole width; keep in step with the .two-line rules in app.css.
  const narrow = window.matchMedia(NARROW_QUERY);
  const rosterLayout = stacksView.querySelector('.detail-layout');
  const wide = window.matchMedia(WIDE_QUERY);
  function syncTwoLine() {
    // Below WIDE_QUERY the open detail covers the list, which keeps its own layout.
    const beside = wide.matches && rosterLayout.classList.contains('side-open');
    const two = narrow.matches || beside;
    rosterList.classList.toggle('two-line', two);
    orphansEl.classList.toggle('two-line', two);
  }
  narrow.addEventListener('change', syncTwoLine);
  wide.addEventListener('change', syncTwoLine);
  new MutationObserver(syncTwoLine).observe(rosterLayout, { attributeFilter: ['class'] });
  syncTwoLine();

  // UI_SPEC.md "Stacks view": the chosen chip is deliberately not persisted (a sticky filter hides rows across sessions).
  let rosterChip = 'all';
  const rosterChips = App.chrome.filterGroup({
    view: 'stacks',
    row: rosterChipsEl,
    chips: ROSTER_CHIPS,
    choose: chooseChip,
    reset: showEverything,
    extras: () => (rosterGroup.value !== 'state') + (rosterSort.value !== 'trouble'),
  });

  // The selects exist once: the sheet holds them while there is one chip row.
  function placeSelects(compact) {
    const selects = document.getElementById('roster-selects');
    const focused = selects.contains(document.activeElement);
    if (compact) document.getElementById('filter-sheet-selects').appendChild(selects);
    else rosterBar.insertBefore(selects, document.getElementById('roster-chip-row'));
    if (focused) rosterChips.focusChosen({ preventScroll: true });
  }
  App.chrome.onCompactFilters(placeSelects);
  placeSelects(App.chrome.compactFilters());
  let shownOpenKey = ''; // the open row last left visible, which stays until its detail closes

  // app_links change on the health-poll cadence, far more often than the 'stacks' snapshot that rebuilds the panel.
  function updateAppLinks() {
    const panel = stacksView.querySelector('.detail-panel:not(.peer-panel)');
    if (!panel || panel.dataset.links === linksKey(panel.dataset.stack, '')) return;
    const c = detailContext(panel.dataset.stack, '');
    if (!c) return;
    detail.keepFocus([panel], () => renderHead(panel, c));
    App.stream.applyRunPhase();
  }

  // Patches health/version cells in place; a full re-render at poll cadence would refetch an open panel.
  function updateRosterHealth(stale) {
    if (!healthKnown && !stale && Object.keys(S.healthSnap).length) {
      healthKnown = true;
      if (!detail.openRow(VIEW)) {
        renderRoster();
        return;
      }
    }
    refreshRosterStates();
    ownRows().forEach(function (row) {
      if (row.classList.contains('disabled')) return;
      const h = S.healthSnap[row.dataset.stack];
      const verCell = row.querySelector('.col-version');
      // Versions ride the health snapshot; on connect the roster arrives first.
      if (verCell)
        replaceIfChanged(
          verCell,
          rosterVersionInnerHTML(
            row.dataset.stack,
            h,
            stackUpdatesFor(row.dataset.stack, ''),
            true,
          ),
        );
      patchLastDeployBadge(row);
      // No re-sort, so a row never jumps out from under an open panel.
      if (h && h.status) row.dataset.health = h.status;
      else row.removeAttribute('data-health');
    });
  }

  // A node replaced under a pressed pointer loses the click.
  function replaceIfChanged(el, html) {
    const next = el.cloneNode(false);
    next.innerHTML = html;
    if (next.innerHTML !== el.innerHTML) el.replaceChildren(...next.childNodes);
  }

  // Only the badge is replaced: the cell also holds a running hook's phase.
  function patchLastDeployBadge(row) {
    const name = row.dataset.stack;
    const entry = S.rosterSnap.find(function (x) {
      return x.name === name;
    });
    const badge = row.querySelector('.roster-status [data-testid="status-badge"]');
    if (!entry || !badge || App.deploys.isDeploying(name)) return;
    const health = deployBadgeHealth(entry.last_status, true, liveHealthStatusFor(name, ''));
    if ((badge.dataset.health || '') !== health)
      badge.outerHTML = badgeHTML(entry.last_status, health);
  }

  // Detail panel: docs/dev/ui-redesign-plan.md §3.2

  // detailContext: a stack's roster entry, health and updates on host ('' = local); null once it left the snapshot.
  function detailContext(stack, host) {
    const byName = function (r) {
      return r.name === stack;
    };
    let entry,
      peer = null;
    if (host) {
      const p = ((S.peersSnap && S.peersSnap.peers) || []).find(function (x) {
        return x.name === host;
      });
      entry = ((p && p.state && p.state.stacks && p.state.stacks.roster) || []).find(byName);
      if (entry) {
        peer = {
          entry: entry,
          base: repoWebURLFor(host),
          records: (p.deploys || []).filter(function (rec) {
            return rec.stack === stack;
          }),
        };
      }
    } else {
      entry = S.rosterSnap.find(byName);
    }
    if (!entry) return null;
    return {
      input: stateInput(entry, host),
      stack: stack,
      host: host,
      entry: entry,
      peer: peer,
      health: entry.disabled ? null : stackHealthFor(stack, host),
      updates: stackUpdatesFor(stack, host),
    };
  }

  function linksKey(stack, host) {
    return JSON.stringify(appLinksMapFor(host)[stack] || []);
  }

  function hasContainers(c) {
    return !!(c.health && c.health.services && c.health.services.length);
  }

  // Falls back to the stack's default tab; a Containers default without containers gives Setup.
  function resolveTab(c, tabs, want) {
    if (
      tabs.some(function (x) {
        return x.id === want;
      })
    )
      return want;
    const def = stackDefaultTab(c.entry);
    return def === STACK_TAB.containers && !hasContainers(c) ? STACK_TAB.setup : def;
  }

  // '' offers no switch: a peer's stack, a parked one, or one autosync does not list.
  function autosyncState(c) {
    const own = ((S.autosyncSnap && S.autosyncSnap.stacks) || []).find(function (x) {
      return x.name === c.stack;
    });
    if (c.peer || c.entry.disabled || !own) return '';
    return own.effective ? 'on' : 'off';
  }

  function peerHead(c) {
    if (!c.peer) return undefined;
    const p = ((S.peersSnap && S.peersSnap.peers) || []).find(function (x) {
      return x.name === c.host;
    });
    return { self: S.selfHost, name: c.host, url: p && p.url };
  }

  function renderHead(panel, c) {
    const notice = panel.querySelector('[data-place="peer"]');
    if (notice) notice.remove();
    panel.querySelector('.dp-head').outerHTML = detailHeadHTML({
      autosync: autosyncState(c),
      peer: peerHead(c),
      stack: c.stack,
      host: hostChip(c.host || S.selfHost),
      links: c.entry.disabled ? [] : appLinksMapFor(c.host)[c.stack],
    });
    panel.dataset.links = linksKey(c.stack, c.host);
    populateIcon(panel.querySelector('.dp-head .stack-icon'), c.stack);
  }

  // testid names the button that opened it; a rebuilt panel has a successor.
  function showDifference(stack, host, testid) {
    const c = detailContext(stack, host);
    if (!c || !gitRunningFact(c.input, stackState(c.input, STATE_FMT)).canDiff) return;
    const name = severalHosts() ? host || S.selfHost : '';
    const peer = host && S.peersSnap.peers.find((p) => p.name === host);
    App.panels.openDifference({
      stack: stack,
      host: host,
      entry: c.entry,
      repoBase: c.peer ? c.peer.base : S.repoWebURL,
      peer: peer ? { host: host, url: peer.url } : null,
      ctx: { host: name, fmt: STATE_FMT, nowMs: Date.now() },
      opener: () =>
        testid &&
        document.querySelector(
          `.detail-panel[data-stack="${CSS.escape(stack)}"][data-host="${CSS.escape(host || S.selfHost)}"] [data-testid="${testid}"]`,
        ),
      onClose: syncDeepLink,
    });
    syncDeepLink();
  }

  function paneBody(c, tab) {
    switch (tab) {
      case STACK_TAB.containers:
        return createHealthPanel(c.stack, c.host || undefined, c.entry.deviation);
      case STACK_TAB.history:
        return createAuditPanel(c.stack, c.peer, c.history, c.host);
      case STACK_TAB.logs:
        return createLogsPanel(c.stack, c.host, c.health);
      default:
        return createSetupPanel(
          c.stack,
          setupRows(c.entry, c.peer ? null : c.input.autosyncOn, !c.peer),
          c.peer ? c.peer.base : undefined,
        );
    }
  }

  const STACK_DETAIL_ID = 'stack-detail';

  // body, when given, is kept instead of rebuilt.
  function showTab(panel, c, tabs, tab, body) {
    panel.dataset.tab = tab;
    renderHead(panel, c);
    panel.querySelector('.dp-tabs').outerHTML = tabsHTML(tabs, tab, STACK_DETAIL_ID);
    panel.querySelector('.dp-pane').outerHTML = tabPaneHTML(tabs, tab, STACK_DETAIL_ID);
    panel.querySelector('.dp-pane').appendChild(body || paneBody(c, tab));
  }

  function lostHost(c) {
    if (!c.input.hostLost) return null;
    const p = S.peersSnap.peers.find(function (x) {
      return x.name === c.host;
    });
    return { host: c.host, seenMs: Date.parse(p.last_seen) };
  }

  function fillPanel(panel, c, tabs, tab, body) {
    const state = stackState(c.input, STATE_FMT);
    panel.innerHTML =
      '<div class="dp-head"></div>' +
      stackVerdictHTML({
        stack: c.stack,
        state: state,
        story: stackStory(c.input, state, STATE_FMT),
        pending: c.input.pending,
        peer: !!c.peer,
        lost: lostHost(c),
      }) +
      stackFactsHTML(c.entry, c.health, gitRunningFact(c.input, state), {
        repoBase: c.peer ? c.peer.base : S.repoWebURL,
        nowMs: Date.now(),
      }) +
      '<div class="dp-tabs"></div><div class="dp-pane"></div>';
    showTab(panel, c, tabs, tab, body);
  }

  // A live refresh that changes none of these leaves the panel (focus, scroll) alone.
  // App links are left out: updateAppLinks redraws the head for them.
  function panelInputs(c, tab) {
    return JSON.stringify([
      c.entry,
      c.health,
      c.updates,
      autosyncState(c),
      c.peer ? null : S.queueByStack[c.stack],
      tab,
      c.input.pending,
      c.input.autosyncOn,
      c.input.deploying,
      c.input.upcoming,
      c.input.hostLost,
    ]);
  }

  // opts.tab survives the rebuild a new snapshot triggers.
  detail.registerPane(DETAIL_TAB.overview, {
    openClass: 'audit-open',
    onClose: function () {
      App.clog.closeDetail();
    },
    build: function (row, slot, opts) {
      const host = row.classList.contains('peer-row') ? row.dataset.host : '';
      let c = detailContext(row.dataset.stack, host);
      if (!c) return;
      opts.history = opts.history || historyView();
      c.history = opts.history;
      let tabs = stackTabs(c.entry, c.health);
      const panel = document.createElement('div');
      panel.className = 'detail-panel' + (host ? ' peer-panel' : '');
      panel.dataset.testid = 'detail-panel';
      panel.dataset.kind = 'stack';
      panel.dataset.stack = c.stack;
      panel.dataset.host = host || S.selfHost;
      opts.tab = resolveTab(c, tabs, opts.tab);
      fillPanel(panel, c, tabs, opts.tab);
      let inputs = panelInputs(c, opts.tab);
      slot.onTick(function () {
        const fresh = document.createElement('div');
        fillPanel(fresh, c, tabs, opts.tab);
        detail.patchInPlace(panel, fresh);
        syncLog();
      });
      // The History pane keeps its fetched records across a live re-render.
      slot.onRefresh(function () {
        const fresh = detailContext(c.stack, host);
        if (!fresh) return;
        const freshTabs = stackTabs(fresh.entry, fresh.health);
        const tab = resolveTab(fresh, freshTabs, opts.tab);
        const next = panelInputs(fresh, tab);
        if (next === inputs) return;
        // The History records and an open log survive a live re-render.
        const kept = panel.querySelector('.dp-pane').firstElementChild;
        const keep =
          tab === opts.tab &&
          (tab === STACK_TAB.history ||
            (tab === STACK_TAB.logs &&
              !!kept.querySelector('[data-clog-slot]') &&
              hasContainers(fresh)))
            ? kept
            : null;
        c = fresh;
        c.history = opts.history;
        tabs = freshTabs;
        opts.tab = tab;
        inputs = next;
        fillPanel(panel, c, tabs, tab, keep);
        syncLog();
        App.stream.applyRunPhase();
      });
      // The Logs tab's log follows the tab: opened with it, closed with any other.
      function syncLog() {
        const slotEl = panel.querySelector('[data-clog-slot]');
        if (!slotEl || App.chrome.activeView() !== VIEW) return App.clog.closeTab();
        App.clog.mount(slotEl, opts.logService || '', leaveLog);
      }
      function selectTab(tab, service) {
        if (tab === STACK_TAB.logs) {
          if (tab === opts.tab && App.clog.inTab()) return;
          App.clog.closeHookLog(); // the chosen tab takes the one log panel
        }
        opts.logService = service || '';
        opts.tab = tab;
        inputs = panelInputs(c, tab);
        // Before syncLog: a phone's full-screen log takes the focus itself.
        detail.keepTabFocus(panel, () => showTab(panel, c, tabs, tab));
        syncLog();
        App.stream.applyRunPhase();
        syncDeepLink();
      }
      // A phone closed the full-screen log.
      function leaveLog() {
        selectTab(STACK_TAB.containers);
        panel.querySelector('.dp-tab[data-tab="' + STACK_TAB.containers + '"]').focus();
      }
      panel.addEventListener('click', function (e) {
        const tabBtn = e.target.closest('.dp-tab');
        const logBtn = e.target.closest('.hp-svc .clog-btn, [data-action="verdict-logs"]');
        const sw = e.target.closest('[data-action="setup-autosync"]');
        if (sw) {
          e.stopPropagation();
          App.autosync.toggleStack(sw.dataset.pauseStack, sw.classList.contains('on'), sw);
        } else if (logBtn) {
          e.stopPropagation();
          selectTab(STACK_TAB.logs, logBtn.dataset.clogService);
        } else if (tabBtn) {
          selectTab(tabBtn.dataset.tab);
        }
      });
      panel.addEventListener('keydown', function (e) {
        detail.tabKeydown(panel, e);
      });
      slot.set(panel);
      syncLog();
      App.stream.applyRunPhase();
    },
  });

  function toggleRosterDetail(row, tab) {
    detail.toggle(VIEW, row, tab);
  }

  function showDetail(stack, host, tab, linked) {
    const row = revealRow(stack, host);
    if (!row || detail.isOpen(VIEW, row, tab)) return;
    detail.show(VIEW, row, DETAIL_TAB.overview, { tab: tab }, linked);
  }

  function findRow(stack, host) {
    const want = host || S.selfHost;
    return allRows.find(function (r) {
      return r.dataset.stack === stack && (r.dataset.host || S.selfHost) === want;
    });
  }

  // Deep link: docs/dev/ui-redesign-plan.md Q5
  let pendingLink = null;

  // The one writer of the hash: the open stack on Stacks, the open push on Activity.
  function syncDeepLink() {
    if (pendingLink) return; // the hash still names what is about to open
    const row = detail.openRow(VIEW);
    const panel = stacksView.querySelector('.detail-panel');
    let hash = '';
    if (row && panel && App.chrome.activeView() === VIEW) {
      const host = row.classList.contains('peer-row') ? row.dataset.host : '';
      const c = detailContext(row.dataset.stack, host);
      const tab = panel.dataset.tab;
      const pinned = c && tab !== resolveTab(c, stackTabs(c.entry, c.health));
      const shown = App.panels.differenceShown();
      const link = { host: host, stack: row.dataset.stack, tab: pinned ? tab : '' };
      if (shown && shown.stack === row.dataset.stack && shown.host === host) link.diff = true;
      hash = stackDeepLink(link);
    } else if (App.chrome.activeView() === DETAIL_VIEW.deploys) {
      const push = App.deploys.openPushId();
      if (push) hash = pushDeepLink(push);
    }
    if (hash === location.hash) return;
    history.replaceState(history.state, '', hash || location.pathname + location.search);
  }

  function followDeepLink() {
    const link = parseStackDeepLink(location.hash);
    if (link) openStack(Object.assign(link, { linked: true }));
    const push = parsePushDeepLink(location.hash);
    if (push !== null) App.deploys.showPush(push, true);
  }

  // link: {host, stack, tab, linked}, host '' for this host; linked when the URL itself named it.
  function openStack(link) {
    pendingLink = link;
    App.chrome.switchView(VIEW);
    clearRosterFilter(); // a leftover query could hide the landing row
    openPendingLink();
  }

  function openPendingLink() {
    if (!pendingLink) return;
    const link = pendingLink;
    const row = revealRow(link.stack, link.host);
    if (!row) return;
    pendingLink = null;
    if (row.classList.contains('host-hidden')) App.hosts.showAllHosts();
    showDetail(link.stack, link.host, link.tab || undefined, link.linked);
    App.chrome.flashRow(row);
    if (link.diff) showDifference(link.stack, link.host, '');
    else App.panels.closeDifference();
    syncDeepLink();
  }

  // Skips rows a host filter hides or a lost host left behind, so the badge and chip promise the same.
  function countRosterUpdates() {
    return allRows.filter(function (row) {
      return row.matches('[data-updates="1"]:not(.host-hidden):not(.peer-stale)');
    }).length;
  }

  function severalHosts() {
    return !!(S.peersSnap && S.peersSnap.peers && S.peersSnap.peers.length);
  }

  function rowItem(row, q) {
    const peer = row.classList.contains('peer-row');
    const host = peer ? row.dataset.host : '';
    const c = detailContext(row.dataset.stack, host);
    const state = stateFor(c.entry, host);
    // With one host its name is shown nowhere, so it is not searched.
    const name = severalHosts() ? host || S.selfHost : '';
    return {
      cat: state.cat,
      compare: state.compare,
      update: row.dataset.updates === '1',
      found: findMatchesStack(c.entry, c.health, name, q, state.compare),
    };
  }

  // keepOpenRow: a data refresh never hides the row whose detail is being read; a choice of the viewer does.
  function applyRosterFilter(keepOpenRow) {
    const text = (rosterFilter.value || '').trim();
    const q = text.toLowerCase();
    rosterFilterWrap.classList.toggle('has-value', q.length > 0);
    const openRow = detail.openRow(VIEW);
    const openKey = openRow
      ? (openRow.classList.contains('peer-row') ? openRow.dataset.host : '') +
        '/' +
        openRow.dataset.stack
      : '';
    const linger = keepOpenRow && openKey === shownOpenKey ? openRow : null;
    // A choice of the viewer groups anew; a data refresh leaves every row where it is.
    if (!keepOpenRow) layoutRows();
    const items = [];
    const seen = new Set();
    let shown = 0;
    allRows.forEach(function (row) {
      const item = rowItem(row, q);
      const visible = (item.found && rosterChipMatches(rosterChip, item)) || row === linger;
      row.classList.toggle('filtered-out', !visible);
      if (row.classList.contains('host-hidden')) return;
      items.push(item);
      if (visible) {
        shown++;
        seen.add(row);
      }
    });
    // A trailing panel shares its row's visibility.
    let owner = null;
    Array.from(rosterList.children).forEach(function (el) {
      if (el.classList.contains('roster-row')) owner = el;
      else if (el.classList.contains('roster-group-head')) owner = null;
      else if (owner) el.classList.toggle('filtered-out', owner.classList.contains('filtered-out'));
    });
    shownOpenKey = openRow && !openRow.classList.contains('filtered-out') ? openKey : '';
    if (!keepOpenRow) renderOrphans();
    else applyOrphansGroup();
    const total = items.length;
    const narrowed = narrowing();
    rosterList.querySelectorAll('.roster-group-head').forEach(function (head) {
      const count = headRows.get(head).filter(function (row) {
        return seen.has(row);
      }).length;
      head.querySelector('.roster-group-count').textContent = count;
      head.classList.toggle('filtered-out', narrowed && !count);
    });
    rosterFilterCount.textContent = narrowed ? rosterCountLine(shown, total) : '';
    // An orphan the text finds is on screen, so the list is not without a match.
    const orphanHit =
      rosterChip === 'all' &&
      selfSelected() &&
      !!q &&
      S.orphansSnap.some(function (o) {
        return orphanMatchesQuery(o, q);
      });
    const none = narrowed && total > 0 && shown === 0 && !orphanHit;
    rosterFilterEmpty.hidden = !none;
    if (none) {
      const words = rosterNoMatch(text);
      rosterFilterEmpty.innerHTML = emptyHTML('filtered', words.text, words.sub, words.action);
    }
    rosterBar.hidden = !allRows.length;
    rosterChips.render(
      allRows.length ? rosterChipsHTML(rosterChipCounts(items), rosterChip) : '',
      rosterChip,
    );
    App.chrome.renderUpdateBadge();
    App.chrome.refreshFind();
    detail.relayout();
  }

  // After any snapshot or host choice: counts follow and rows leave or join the chosen chip.
  function refreshFilter() {
    applyRosterFilter(true);
  }

  function chooseChip(chip) {
    rosterChip = chip;
    applyRosterFilter();
  }

  function clearRosterFilter() {
    rosterFilter.value = '';
    chooseChip('all');
  }

  // Find's "All matches": every host's, so a host selection that hides one is dropped.
  function showMatches(text) {
    App.chrome.switchView(VIEW);
    rosterFilter.value = text;
    chooseChip('all');
    if (rosterList.querySelector('.roster-row.host-hidden:not(.filtered-out)'))
      App.hosts.showAllHosts();
  }

  // The update badge's landing (UI_SPEC.md "Updates filter"): Has update chosen, query cleared.
  function presetRosterUpdateFilter() {
    rosterFilter.value = '';
    chooseChip('update');
  }

  // The sheet's reset; the search text stays.
  function showEverything() {
    rosterSort.value = 'trouble';
    rosterGroup.value = 'state';
    store.set(SORT_KEY, rosterSort.value);
    store.set(GROUP_KEY, rosterGroup.value);
    rosterChip = 'all';
    renderRoster();
  }

  // Every retry button asks first; only the confirm sends the request.
  function askRetry(btn) {
    if (!App.chrome.requireOnline()) return;
    const stack = btn.dataset.retryStack;
    const entry = S.rosterSnap.find(function (x) {
      return x.name === stack;
    }) || { name: stack };
    const host = S.peersSnap && S.peersSnap.peers && S.peersSnap.peers.length ? S.selfHost : '';
    const panel = btn.closest('.detail-panel');
    const home =
      `.detail-panel[data-kind="${panel.dataset.kind}"][data-stack="${CSS.escape(stack)}"] ` +
      `[data-retry-stack="${CSS.escape(stack)}"]`;
    btn.focus(); // Safari does not focus a clicked button; the dialog returns focus to it
    App.chrome.confirm(retryConfirm(entry, host), function () {
      const target = document.querySelector(home) || btn;
      // The busy label is shorter; keep the width. An unrendered old button measures 0.
      target.style.minWidth = target.offsetWidth + 'px';
      retryHeld(target);
    });
  }

  // A refusal shows in retry-msg and re-enables the button; otherwise it stays disabled until the next snapshot rebuilds the panel.
  function retryHeld(btn) {
    if (!App.chrome.requireOnline()) return; // lost while the dialog was open
    const stack = btn.dataset.retryStack;
    const line = btn.closest('.dp-v');
    const msg = line && line.querySelector('[data-testid="retry-msg"]');
    const label = btn.querySelector('.btn-lbl');
    function busy(on) {
      btn.disabled = on;
      btn.toggleAttribute('aria-busy', on);
      label.textContent = on ? RETRY_BUSY_LABEL : RETRY_LABEL;
    }
    function refused(text) {
      if (msg) msg.textContent = text;
      App.chrome.announceOutcome(text);
      busy(false);
    }
    App.chrome.uiNote('debug', 'retry: requesting', stack);
    App.stream.expectStacks(); // the next snapshot ends the busy state, changed or not
    if (msg) msg.textContent = '';
    busy(true);
    fetch('/api/stacks/' + encodeURIComponent(stack) + '/retry', { method: 'POST' })
      .then(function (r) {
        if (r.ok) return;
        App.chrome.uiNote('warn', 'retry: refused for', stack, '— HTTP', r.status);
        return r
          .text()
          .catch(function () {
            return '';
          })
          .then(function (body) {
            refused(retryRefusalText(r.status, r.headers.get('Content-Type'), body));
          });
      })
      .catch(function (err) {
        App.chrome.uiNote('warn', 'retry: request for', stack, 'did not reach the server —', err);
        refused(retryRefusalText(0, '', ''));
      });
  }

  // Live in-flight → settled update of one row; keeps an open history panel alive.
  function refreshRosterRow(name) {
    const row = findOwnRow(name);
    if (!row) return;
    const entry = S.rosterSnap.find(function (x) {
      return x.name === name;
    });
    const cell = row.querySelector('.roster-status');
    if (entry && cell) {
      patchRowState(row, entry, '');
      const health = liveHealthStatusFor(name, '');
      cell.innerHTML = rosterStatusHTML(entry, App.deploys.isDeploying(name), health);
    }
    refreshOpenDetail(name);
    refreshFilter();
  }

  // Kept as calls so the chrome never reads this view's elements or state.
  function updateFilterPresetActive() {
    return updatePresetActive(rosterChip === 'update', rosterFilter.value);
  }

  function openDifferenceFrom(btn) {
    const panel = btn.closest('.detail-panel');
    const host = panel.classList.contains('peer-panel') ? panel.dataset.host : '';
    btn.focus(); // Safari does not focus a clicked button
    showDifference(panel.dataset.stack, host, btn.dataset.testid);
  }

  function onListClick(e) {
    if (e.target.closest('.sha-link')) return;

    // Host chip: toggle quick-filter; before the panel logic so it works on panel heads too.
    const hostChip = e.target.closest('.host-chip[data-size="inline"]');
    if (hostChip) {
      const r = hostChip.closest('[data-host]');
      if (r) toggleHostFilterTo(r.dataset.host);
      return;
    }

    const act = e.target.closest('[data-action]');
    if (act) {
      switch (act.dataset.action) {
        case 'back':
        case 'close':
          detail.dismiss(VIEW);
          break;
        case 'autosync':
          App.autosync.toggleStack(
            act.closest('.detail-panel').dataset.stack,
            act.dataset.enabled === 'true',
            act,
          );
          break;
        case 'verdict-diff':
          openDifferenceFrom(act);
          break;
        case 'verdict-resume':
          App.autosync.askResumeStack(act.dataset.stack, act);
          break;
        // Retry a held change (ADR-0062).
        case 'verdict-retry':
          askRetry(act);
          break;
        case 'app':
          // A single link is an anchor that navigates on its own.
          if (act.tagName === 'BUTTON') toggleAppLinkPopover(act.closest('.link-wrap'));
          break;
      }
      return;
    }
    if (e.target.closest('.link-pop a')) {
      closeAppLinkPopover();
      return;
    }
    const fromFact = e.target.closest('[data-testid="git-running-diff"]');
    if (fromFact) {
      openDifferenceFrom(fromFact);
      return;
    }
    // Hook-log icon: a .clog-btn, so match it before the container-logs handler.
    const hookLog = e.target.closest('.hook-log-btn');
    if (hookLog) {
      App.clog.openHookLog(hookLog, hookLog.dataset.hookLog);
      return;
    }
    const head = e.target.closest('.roster-group-head');
    if (head) {
      toggleGroup(head);
      return;
    }
    const row = e.target.closest('.roster-row');
    if (!row || !rosterList.contains(row)) return;
    toggleRosterDetail(row, DETAIL_TAB.overview);
  }
  function init() {
    orphansEl.insertAdjacentHTML(
      'afterbegin',
      rosterGroupHeadHTML(
        {
          key: ORPHAN_GROUP,
          title: 'Running, but not in Git',
          note: 'skipper does not touch them',
          tone: '',
          rows: [],
          testid: 'orphans-head',
          countTestid: 'orphans-count',
        },
        false,
        false,
      ),
    );
    orphansEl.querySelector('.roster-group-head').addEventListener('click', toggleOrphans);

    detail.onChange(function (view) {
      if (view !== VIEW) return syncDeepLink();
      pendingLink = null; // a selection of the viewer's own wins over a waiting link
      // A row kept for its open detail goes now; its focus moves to the chip.
      const focused = rosterList.contains(document.activeElement) ? document.activeElement : null;
      refreshFilter();
      if (focused && focused.closest('.filtered-out')) rosterChips.focusChosen();
      syncDeepLink();
    });
    window.addEventListener('hashchange', followDeepLink);

    // The side column takes the list's delegation so the panel works in either place.
    [rosterList, document.getElementById('roster-side')].forEach(function (host) {
      host.addEventListener('keydown', hostChipKeydown);
      host.addEventListener('keydown', function (e) {
        detail.rowKeydown(VIEW, e);
      });
      host.addEventListener('click', onListClick);
    });

    rosterFilter.addEventListener('input', function () {
      applyRosterFilter();
    });

    rosterFilter.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') {
        e.stopPropagation();
        if (rosterFilter.value || rosterChip !== 'all')
          clearRosterFilter(); // first Esc clears query and chip together
        else rosterFilter.blur();
      }
    });

    rosterFilterEmpty.addEventListener('click', function (e) {
      if (!e.target.closest('[data-empty-action]')) return;
      clearRosterFilter();
      rosterFilter.focus();
    });

    rosterFilterClear.addEventListener('click', function () {
      clearRosterFilter();
      rosterFilter.focus();
    });

    rosterSort.addEventListener('change', function () {
      store.set(SORT_KEY, rosterSort.value);
      renderRoster();
    });
    rosterGroup.addEventListener('change', function () {
      store.set(GROUP_KEY, rosterGroup.value);
      renderRoster();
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
      if (App.chrome.activeView() !== 'stacks' || !S.rosterSnap.length) return;
      if (e.key === 'Escape') {
        if (rosterFilter.value || rosterChip !== 'all') clearRosterFilter();
        return;
      }
      if (e.key.length === 1 && e.key !== ' ') {
        rosterFilter.focus();
        rosterFilter.value += e.key;
        applyRosterFilter();
        e.preventDefault();
      }
    });
  }

  return {
    askRetry,
    retryHeld,
    renderOrphans,
    renderRoster,
    refreshPeerRosterRows,
    tickPeerRows,
    layoutRows,
    groupsByHost,
    refreshFilter,
    showDetail,
    syncDeepLink,
    followDeepLink,
    openStack,
    revealOrphans,
    modelRows,
    revealRow,
    allRows: () => allRows,
    updateAppLinks,
    updateRosterHealth,
    refreshRosterStates,
    refreshRosterRow,
    clearRosterFilter,
    presetRosterUpdateFilter,
    countRosterUpdates,
    showMatches,
    updateFilterPresetActive,
    init,
  };
})();
