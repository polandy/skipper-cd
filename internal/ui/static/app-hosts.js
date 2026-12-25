// app-hosts.js — multi-host surface (ADR-0048, docs/dev/multi-host-spec.md): peer rows, host chips/colours, Hosts drawer and filter. Attached as App.hosts (ADR-0035).
// Inert on a single-host instance (S.peersSnap null). App.chrome/deploys/roster are read at call time; applyPeers() runs after the dispatcher stores a peers snapshot.
App.hosts = (function () {
  const S = App.state;
  const { repoWebURLFor } = App.resolve;
  const { CHECK_ICON, populateIcon } = App.panels;
  const tbody = document.getElementById('tbody');

  // hostSelected: in-view host names, null = all; persisted (localStorage hostFilter), restored once on the first peers snapshot and reconciled so a vanished host can't strand the view.
  let hostColors = {};
  let hostSelected = null;
  let hostFilterRestored = false;

  function hostList() {
    return buildHostList(S.peersSnap, S.selfHost);
  }

  function isHostSelected(name) {
    return hostSelected === null || hostSelected.has(name);
  }

  function recomputeHostColors() {
    if (!S.peersSnap) {
      hostColors = {};
      return;
    }
    hostColors = assignHostColors(
      hostList().map(function (h) {
        return h.name;
      }),
    );
  }

  function hostChip(hostName) {
    return hostChipHTML(hostName, hostColors[hostName]);
  }
  function hostTag(hostName) {
    return hostTagHTML(hostName, hostColors[hostName]);
  }
  // Keyboard activation of a focused host chip (T2.10).
  function hostChipKeydown(e) {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const chip = e.target.closest && e.target.closest('.host-chip[data-size="inline"]');
    if (!chip) return;
    e.preventDefault();
    const r = chip.closest('[data-host]');
    if (r) toggleHostFilterTo(r.dataset.host);
  }

  const peerRecords = new WeakMap();

  function createPeerRow(rec, hostName, stale) {
    const row = document.createElement('div');
    row.className = rowClass(true) + ' peer-row' + (stale ? ' peer-stale' : '');
    row.dataset.testid = 'deploy-row';
    row.dataset.stack = rec.stack;
    row.dataset.status = rec.status;
    row.dataset.host = hostName;
    if (rec.id) row.dataset.eventId = String(rec.id);
    if (rec.commit_sha) row.dataset.commit = rec.commit_sha;
    row.innerHTML = tableRowHTML(ROW_KIND.deploy, {
      host: hostChip(hostName),
      stack: rec.stack,
      cause: deployRowCause(rec.status, rec.error),
      ts: rec.timestamp,
      absolute: S.absoluteTime,
      // Audit records carry no changes; the empty cell keeps the grid aligned.
      version: '',
      // A peer's record collapses repeats like ours (ADR-0056); without the count its row reads as a one-off.
      state: badgeHTML(rec.status) + repeatNoteHTML(rec),
      durationMs: rec.duration_ms,
      commit: rec.commit_sha || '',
      repoBase: repoWebURLFor(hostName),
    });
    populateIcon(row.querySelector('.stack-icon'), rec.stack);
    peerRecords.set(row, rec);
    return row;
  }

  function peerRecord(row) {
    return peerRecords.get(row);
  }

  // Peer rows interleave into the local rows by timestamp; an open peer detail re-opens on its rebuilt row.
  function renderPeerRows() {
    const openRow = App.detail.openRow(DETAIL_VIEW.deploys);
    const peerOpen = !!openRow && openRow.classList.contains('peer-row');
    tbody.querySelectorAll('.peer-row, .detail-panel.peer-panel').forEach(function (r) {
      r.remove();
    });
    const items = [];
    ((S.peersSnap && S.peersSnap.peers) || []).forEach(function (p) {
      (p.deploys || []).forEach(function (rec) {
        if (rec.status === STATUS.SKIPPED) return;
        items.push({ rec: rec, host: p.name, stale: !!p.stale });
      });
    });
    // Newest first, so each insert-above-first-older builds a correct merge.
    items.sort(function (a, b) {
      return a.rec.timestamp < b.rec.timestamp ? 1 : a.rec.timestamp > b.rec.timestamp ? -1 : 0;
    });
    if (items.length) App.deploys.showTable();
    items.forEach(function (it) {
      App.deploys.insertRowByTime(createPeerRow(it.rec, it.host, it.stale), it.rec.timestamp);
    });
    App.deploys.refreshBadgeHealth(); // rebuilt peer rows start plain
    if (peerOpen) App.detail.reapply(DETAIL_VIEW.deploys, tbody.querySelectorAll('.peer-row'));
    App.chrome.carryFlash(tbody.querySelectorAll('.peer-row'));
    App.clog.reattach();
  }

  // A deploy row leads with the filter chip.
  function setLeadingHost(cell, markup) {
    const existing = cell.querySelector('.host-chip');
    if (existing) existing.remove();
    cell.insertAdjacentHTML('afterbegin', markup);
  }

  // Local rows painted before the first peers snapshot lack the host dot/data-host; fill them in.
  function retagLocalRows() {
    tbody.querySelectorAll('.event-row[data-stack]:not(.peer-row)').forEach(function (row) {
      row.dataset.host = S.selfHost;
      const cell = row.querySelector('.cell-stack');
      if (cell) setLeadingHost(cell, S.selfHost ? hostChip(S.selfHost) : '');
    });
    App.roster.allRows().forEach(function (row) {
      if (row.classList.contains('peer-row')) return;
      row.dataset.host = S.selfHost;
      const cell = row.querySelector('.roster-host');
      if (cell) cell.innerHTML = S.selfHost ? hostTag(S.selfHost) : '';
    });
  }

  function renderHosts() {
    const btn = document.getElementById('hosts-btn');
    const hosts = hostList();
    const hasPeers = !!(S.peersSnap && (S.peersSnap.peers || []).length);
    btn.classList.toggle('enabled', hasPeers);
    if (!hasPeers) return;

    const selCount = hosts.filter(function (h) {
      return isHostSelected(h.name);
    }).length;
    document.getElementById('hosts-count').textContent = selCount + '/' + hosts.length;
    btn.classList.toggle('filtered', hostFilterActive(selCount, hosts.length));
    const anyOffline = hosts.some(function (h) {
      return !h.self && !h.reachable;
    });
    btn.classList.toggle('has-offline', anyOffline);
    document.getElementById('hosts-sub').textContent = anyOffline
      ? 'Some hosts are unreachable — showing last-known data.'
      : 'Filter the merged view by host.';

    const list = document.getElementById('hosts-list');
    const rows = hosts.map(function (h) {
      const reach = hostReachability(h);
      const row = document.createElement('div');
      row.className = 'host-row' + (isHostSelected(h.name) ? ' selected' : '');
      row.dataset.host = h.name;
      row.dataset.testid = 'host-row';
      // Keyboard-operable checkbox (T2.10); the check glyph is decorative.
      row.setAttribute('role', 'checkbox');
      row.tabIndex = 0;
      row.setAttribute('aria-checked', String(isHostSelected(h.name)));
      row.setAttribute(
        'aria-label',
        h.name + (h.self ? ' (this host)' : '') + (reach.label ? ', ' + reach.title : ''),
      );
      const slot = hostColors[h.name];
      const link =
        !h.self && httpURL(h.url)
          ? '<a class="host-link" href="' +
            escapeAttr(h.url) +
            '" target="_blank" rel="noopener"' +
            titleAttr('Open ' + h.name + ' UI') +
            ' aria-label="' +
            escapeAttr('Open ' + h.name + ' UI') +
            '" data-testid="host-link">' +
            LINK_ICON +
            '</a>'
          : '';
      const selfBadge = h.self ? '<span class="hr-self">self</span>' : '';
      row.innerHTML =
        '<span class="host-check">' +
        CHECK_ICON +
        '</span>' +
        '<span class="hr-name">' +
        hostTagHTML(h.name, slot) +
        selfBadge +
        '</span>' +
        (reach.label
          ? '<span class="hr-reach ' +
            reach.dot +
            '" data-testid="host-reach">' +
            reach.label +
            '</span>'
          : '') +
        '<span class="host-dot ' +
        reach.dot +
        '"' +
        titleAttr(reach.title) +
        '></span>' +
        '<span class="host-link-slot">' +
        link +
        '</span>';
      return row;
    });
    syncHostRows(list, rows);
  }

  // An unchanged row stays in place: replacing it under a pressed pointer drops the click.
  function syncHostRows(list, rows) {
    rows.forEach(function (row, i) {
      const current = list.children[i];
      if (!current) list.appendChild(row);
      else if (!current.isEqualNode(row)) current.replaceWith(row);
    });
    while (list.children.length > rows.length) list.lastElementChild.remove();
  }

  // The hosts whose rows the Stacks view groups, this host first.
  function selectedHosts() {
    const peers = (S.peersSnap && S.peersSnap.peers) || [];
    return hostList()
      .map(function (h) {
        const p = peers.find(function (x) {
          return !h.self && x.name === h.name;
        });
        return p ? { ...h, last_seen: p.last_seen } : h;
      })
      .filter(function (h) {
        return isHostSelected(h.name);
      });
  }

  // Carries each row's visibility onto its trailing panels, like the stack filter.
  function hostHideRows(container) {
    let visible = true;
    Array.prototype.forEach.call(container.children, function (el) {
      const tid = el.dataset && el.dataset.testid;
      if (tid === 'deploy-row') visible = isHostSelected(el.dataset.host);
      el.classList.toggle('host-hidden', !visible);
    });
  }

  function applyHostFilter() {
    const table = document.getElementById('deploy-table');
    const stacksView = document.getElementById('stacks-view');
    const banner = document.getElementById('host-stale-banner');
    if (!S.peersSnap || !(S.peersSnap.peers || []).length) {
      table.classList.remove('show-hosts', 'host-filter-active');
      stacksView.classList.remove('show-hosts', 'host-column', 'host-filter-active');
      banner.hidden = true;
      return;
    }
    // Dots stay visible with peers configured: they are the click target to clear the filter.
    table.classList.add('show-hosts');
    stacksView.classList.add('show-hosts');

    // While filtering, highlight the single-host dots so a re-click clears it.
    const hosts = hostList();
    const selected = hosts.filter(function (h) {
      return isHostSelected(h.name);
    }).length;
    const active = hostFilterActive(selected, hosts.length);
    // The Host column says something only with more than one host in view.
    stacksView.classList.toggle('host-column', selected > 1 && !App.roster.groupsByHost());
    table.classList.toggle('host-filter-active', active);
    stacksView.classList.toggle('host-filter-active', active);

    hostHideRows(tbody);
    App.detail.relayout();
    App.deploys.scheduleRefold();
    App.chrome.renderUpdateBadge();

    const staleSel = (S.peersSnap.peers || []).filter(function (p) {
      return isHostSelected(p.name) && (p.stale || !p.reachable);
    });
    if (staleSel.length) {
      const names = staleSel
        .map(function (p) {
          return p.name;
        })
        .join(', ');
      const text =
        staleSel.length === 1
          ? names + ' is unreachable — showing its last-known deploys.'
          : names + ' are unreachable — showing last-known deploys.';
      const textEl = document.getElementById('host-stale-text');
      // A local notice is voiced through the announcer, once per change.
      if (banner.hidden || textEl.textContent !== text) App.chrome.announceOutcome(text);
      textEl.textContent = text;
      banner.hidden = false;
    } else {
      banner.hidden = true;
    }
    renderHosts();

    // "All hosts" clears the key so a reload behaves like a fresh instance.
    if (hostSelected === null) store.remove('hostFilter');
    else store.set('hostFilter', Array.from(hostSelected).join(','));
  }

  function toggleHostFilterTo(name) {
    if (!name) return;
    const isolated = hostSelected !== null && hostSelected.size === 1 && hostSelected.has(name);
    hostSelected = isolated ? null : new Set([name]);
    renderPeerRows();
    App.roster.refreshPeerRosterRows();
    App.roster.layoutRows();
    applyHostFilter();
    App.deploys.refilterDeploys();
    App.roster.refreshFilter();
  }

  // Local rows insert at the top, so replayed or live deploys land above merged peer rows; re-slot by timestamp, coalesced to one pass per frame.
  let peerReflowScheduled = false;
  function schedulePeerReflow() {
    if (!S.peersSnap || peerReflowScheduled) return;
    peerReflowScheduled = true;
    setTimeout(function () {
      peerReflowScheduled = false;
      renderPeerRows();
      applyHostFilter();
      App.deploys.refilterDeploys();
    }, 0);
  }

  function applyPeers() {
    if (!hostFilterRestored && S.peersSnap) {
      hostFilterRestored = true; // once only — later refreshes must not override interactive picks
      const saved = (store.get('hostFilter') || '').split(',').filter(Boolean);
      const restored = reconcileHostFilter(
        saved,
        hostList().map(function (h) {
          return h.name;
        }),
      );
      hostSelected = restored ? new Set(restored) : null;
    }
    recomputeHostColors();
    retagLocalRows();
    renderPeerRows();
    App.roster.refreshPeerRosterRows();
    applyHostFilter();
    App.deploys.refilterDeploys();
    App.roster.refreshFilter();
    App.chrome.renderHealthAttention();
  }

  const hostsBtn = document.getElementById('hosts-btn');
  const hostsDrawer = document.getElementById('hosts-drawer');

  function setHostsDrawer(open) {
    if (open) App.chrome.closeOtherSurfaces(hostsDrawer);
    hostsDrawer.classList.toggle('open', open);
    hostsBtn.classList.toggle('open', open);
    hostsBtn.setAttribute('aria-expanded', String(open));
    hostsDrawer.dataset.settled = 'false'; // geometry moves until the transition ends (trackDrawerSettle)
    App.chrome.manageSurfaceFocus(hostsDrawer, hostsBtn, open);
  }

  function showAllHosts() {
    hostSelected = null;
    App.roster.layoutRows();
    applyHostFilter();
    App.deploys.refilterDeploys();
    App.roster.refreshFilter();
  }

  // Deselecting the last host is a no-op: an empty merged feed is never useful.
  function toggleHost(name) {
    const hosts = hostList().map(function (h) {
      return h.name;
    });
    if (hostSelected === null) hostSelected = new Set(hosts);
    if (hostSelected.has(name)) {
      if (hostSelected.size <= 1) return;
      hostSelected.delete(name);
    } else {
      hostSelected.add(name);
    }
    if (hostSelected.size === hosts.length) hostSelected = null;
    renderPeerRows();
    App.roster.layoutRows();
    applyHostFilter();
    App.deploys.refilterDeploys();
    App.roster.refreshFilter();
  }

  function init() {
    App.chrome.trackDrawerSettle(hostsDrawer);
    App.chrome.trapFocus(hostsDrawer);

    hostsBtn.addEventListener('click', function () {
      setHostsDrawer(!hostsDrawer.classList.contains('open'));
    });

    hostsDrawer.addEventListener('click', function (e) {
      if (e.target.closest('.host-link')) return;
      const row = e.target.closest('.host-row');
      if (row) toggleHost(row.dataset.host);
    });

    // toggleHost rebuilds the list; re-focus the host's fresh row (T2.10).
    hostsDrawer.addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      if (e.target.closest('.host-link')) return;
      const row = e.target.closest('.host-row');
      if (!row) return;
      e.preventDefault();
      const host = row.dataset.host;
      toggleHost(host);
      const again = hostsDrawer.querySelector(
        '.host-row[data-host="' + (window.CSS && CSS.escape ? CSS.escape(host) : host) + '"]',
      );
      if (again) again.focus();
    });

    document.getElementById('hosts-all-btn').addEventListener('click', showAllHosts);

    App.chrome.registerSurface({
      surface: hostsDrawer,
      isOpen: function () {
        return hostsDrawer.classList.contains('open');
      },
      close: function () {
        setHostsDrawer(false);
      },
      within: [hostsDrawer, hostsBtn],
    });
  }

  return {
    hostChip,
    hostTag,
    showAllHosts,
    peerRecord,
    hostChipKeydown,
    applyHostFilter,
    selectedHosts,
    toggleHostFilterTo,
    schedulePeerReflow,
    applyPeers,
    init,
  };
})();
