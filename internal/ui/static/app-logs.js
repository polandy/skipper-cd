// app-logs.js — the Logs view (skipper log stream, bounded buffer with sliding window, quick filters, "N new lines" pill, follow mode, inline search/wrap/fullscreen), attached as App.logs (ADR-0035 amendment).
// The stream connects lazily on first activation and stays open; the connection indicator stays bound to /api/events.
// Loads before the stream: App.chrome, App.panels and App.stream are read at call time; init()/initControls() order keeps listener registration order.
App.logs = (function () {
  // Hooks into the Logs panel's wiring set up further down; declared first so no earlier call hits them uninitialised.
  let logSearchIsOpen = function () {
    return false;
  };
  let logSearchToggle = function () {};
  let logSearchApply = function () {};
  // A view switch calls this: fullscreen is a viewport-filling overlay that would cover whichever view the viewer moved to.
  let exitLogFullscreen = function () {};

  const logPane = document.getElementById('log-pane');
  const followBtn = document.getElementById('follow-logs');

  // Bounded client-side buffer (the backend replays at most its own ring on connect) with a sliding render window, chronological with the newest line at the bottom like `journalctl -f`; the window starts at logPageSize and grows by it on each scroll to the top edge.
  const logPageSize = 500;
  const maxLogBuffer = 2000;
  // Outcome lines kept past buffer eviction (mirrors internal/logbuf's pinned set), so a busy run can't push a deploy's outcome line out before it is read.
  const maxPinnedLog = 50;
  const logEntries = []; // chronological, oldest → newest
  const pinnedLogEntries = []; // narrated outcome lines, exempt from eviction

  // The render window reads this merged view (evicted outcome lines back in chronological position), never logEntries directly.
  function logView() {
    return mergeLogView(pinnedLogEntries, logEntries);
  }
  let logVisible = logPageSize; // number of newest entries currently rendered
  let followLogs = localStorage.getItem('followLogs') !== 'false';
  let logSource = null;

  // Severity threshold + kind set + stack set, persisted per browser so a narrowed view survives reload and PWA relaunch.
  const LOG_FILTERS_KEY = 'logQuickFilters';
  let logFilters = parseLogFilters(localStorage.getItem(LOG_FILTERS_KEY));
  // Lines that arrived while auto-scroll was off, so the pill can offer a jump without moving the viewport.
  let pendingLogLines = 0;

  function renderLogLine(entry) {
    const line = document.createElement('div');
    line.className = 'log-line';
    line.dataset.testid = 'log-line';
    line.dataset.level = logLineLevel(entry);
    // The quick filters test these facets; stashing them makes a re-filter a DOM walk, not a second pass over the buffer.
    const facets = logFacets(entry);
    line.dataset.sev = facets.level;
    line.dataset.kind = facets.kind;
    if (facets.stack) line.dataset.stack = facets.stack;
    if (!logMatchesFilters(facets, logFilters)) line.classList.add('log-out');
    line.innerHTML = logLineHTML(entry);
    // A changed file carries its diff on the record (as the console prints it); the capture layer already clamped it.
    const attrs = entry.attrs || {};
    if (attrs.diff) line.insertAdjacentHTML('beforeend', logDiffBlockHTML(attrs.diff));
    return line;
  }

  // Handles the per-file header and "N commits" pill collapse controls of every diff panel (deploy table or log view); returns true when it consumed the click.
  function handleDiffToggle(target) {
    const fileHeader = target.closest('.diff-file-header');
    if (fileHeader) {
      fileHeader.classList.toggle('expanded');
      return true;
    }
    const cpill = target.closest('.commits-pill');
    if (cpill) {
      const chead = cpill.closest('.diff-head');
      const clist = chead && chead.querySelector('.diff-commit-list');
      if (clist) clist.classList.toggle('expanded');
      return true;
    }
    return false;
  }

  function scrollToNewest() {
    logPane.scrollTop = logPane.scrollHeight;
    clearPendingLines();
  }

  const logQuickBar = document.getElementById('log-quick-bar');
  const logQuickCount = document.getElementById('log-quick-count');
  const logStackChips = document.getElementById('log-stack-chips');
  const logStackSep = document.getElementById('log-stack-sep');
  const logNewPill = document.getElementById('log-newpill');

  function persistLogFilters() {
    try {
      localStorage.setItem(LOG_FILTERS_KEY, JSON.stringify(logFilters));
    } catch (_) {
      // Private mode / quota: the filter still applies for this session.
    }
  }

  // `.log-out` is the quick filters' own hide class, separate from the in-log search's: a line stays hidden while either excludes it.
  function applyLogQuickFilters() {
    logPane.querySelectorAll('.log-line').forEach(function (line) {
      const facets = {
        level: line.dataset.sev,
        kind: line.dataset.kind,
        stack: line.dataset.stack || '',
      };
      line.classList.toggle('log-out', !logMatchesFilters(facets, logFilters));
    });
    updateLogQuickCount();
  }

  function updateLogQuickCount() {
    const lines = logPane.querySelectorAll('.log-line');
    if (!logFiltersActive(logFilters)) {
      logQuickCount.textContent = '';
      return;
    }
    const shown = logPane.querySelectorAll('.log-line:not(.log-out)').length;
    logQuickCount.textContent = shown + ' of ' + lines.length;
  }

  function renderLogQuickChips() {
    logQuickBar.querySelectorAll('[data-sev]').forEach(function (b) {
      const on = b.dataset.sev === logFilters.sev;
      b.classList.toggle('active', on);
      b.setAttribute('aria-pressed', String(on));
    });
    logQuickBar.querySelectorAll('[data-kind]').forEach(function (b) {
      const on = logFilters.kinds.indexOf(b.dataset.kind) !== -1;
      b.classList.toggle('active', on);
      b.setAttribute('aria-pressed', String(on));
    });
    logStackChips.textContent = '';
    logFilters.stacks.forEach(function (name) {
      const chip = document.createElement('button');
      chip.type = 'button';
      chip.className = 'clog-chip active stack-chip';
      chip.dataset.testid = 'log-stack-chip';
      chip.dataset.stack = name;
      chip.title = 'Remove this stack filter';
      chip.append(name);
      const x = document.createElement('span');
      x.className = 'chip-x';
      x.setAttribute('aria-hidden', 'true');
      x.textContent = '×';
      chip.appendChild(x);
      logStackChips.appendChild(chip);
    });
    logStackSep.hidden = logFilters.stacks.length === 0;
  }

  // One entry point for every filter change; following the tail keeps following it.
  function setLogFilters(next) {
    logFilters = next;
    persistLogFilters();
    renderLogQuickChips();
    applyLogQuickFilters();
    if (followLogs) scrollToNewest();
  }

  function toggleLogStackFilter(name) {
    const stacks = logFilters.stacks.slice();
    const i = stacks.indexOf(name);
    if (i === -1) stacks.push(name);
    else stacks.splice(i, 1);
    setLogFilters(Object.assign({}, logFilters, { stacks: stacks }));
  }

  function countPendingLine() {
    pendingLogLines++;
    logNewPill.textContent =
      '↓ ' + pendingLogLines + (pendingLogLines === 1 ? ' new line' : ' new lines');
    logNewPill.hidden = false;
  }

  function clearPendingLines() {
    pendingLogLines = 0;
    logNewPill.hidden = true;
  }

  // The one place follow changes. keepScroll is for the scroll handler itself: re-jumping from inside a scroll event would fight the user.
  function setFollowLogs(on, opts) {
    if (followLogs === on) return;
    followLogs = on;
    localStorage.setItem('followLogs', String(followLogs));
    if (opts && opts.keepScroll) {
      followBtn.classList.toggle('on', followLogs);
      followBtn.setAttribute('aria-pressed', String(followLogs));
      clearPendingLines();
      return;
    }
    applyFollow();
  }

  // Also removes any diff/files panel opened below the line, so trimming never orphans a panel.
  function removeLogLine(line) {
    const next = line.nextElementSibling;
    if (next && (next.classList.contains('diff-panel') || next.classList.contains('files-list'))) {
      next.remove();
    }
    line.remove();
  }

  // Drops from the older (top) edge; dropped entries stay in the buffer so scrolling back reveals them.
  function trimLogDom() {
    const lines = logPane.querySelectorAll('.log-line');
    const over = lines.length - logVisible;
    for (let i = 0; i < over; i++) {
      removeLogLine(lines[i]);
    }
  }

  function renderLogWindow() {
    logPane.innerHTML = '';
    const view = logView();
    if (view.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'log-empty';
      empty.id = 'log-empty';
      empty.textContent = 'Awaiting log output...';
      logPane.appendChild(empty);
      return;
    }
    const count = Math.min(logVisible, view.length);
    const slice = view.slice(view.length - count);
    const frag = document.createDocumentFragment();
    slice.forEach(function (e) {
      frag.appendChild(renderLogLine(e));
    });
    logPane.appendChild(frag);
    applyLogQuickFilters();
    scrollToNewest();
    logSearchApply();
  }

  // Preserves the reading position; no-op once the whole buffer is rendered.
  function loadMoreLogs() {
    const view = logView();
    const have = Math.min(logVisible, view.length);
    const target = Math.min(logVisible + logPageSize, view.length);
    if (target <= have) return;
    logVisible = target;
    const older = view.slice(view.length - target, view.length - have);
    const frag = document.createDocumentFragment();
    older.forEach(function (e) {
      frag.appendChild(renderLogLine(e));
    });
    const prevHeight = logPane.scrollHeight,
      prevTop = logPane.scrollTop;
    logPane.insertBefore(frag, logPane.firstChild);
    logPane.scrollTop = prevTop + (logPane.scrollHeight - prevHeight);
    applyLogQuickFilters();
  }

  function appendNewestToDom(entry) {
    const empty = logPane.querySelector('.log-empty');
    if (empty) empty.remove();
    const node = renderLogLine(entry);
    logPane.appendChild(node);
    trimLogDom();
    logSearchApply();
    if (followLogs) {
      scrollToNewest();
    } else if (!node.classList.contains('log-out')) {
      // Reading history: don't move the viewport, but count lines that survive the quick filters (offering a jump to hidden arrivals is worse than silence).
      countPendingLine();
    }
    updateLogQuickCount();
  }

  function pushLog(entry) {
    logEntries.push(entry);
    const overflow = logEntries.length - maxLogBuffer;
    if (overflow > 0) logEntries.splice(0, overflow);
    // A reconnect can replay held lines; the ID guard keeps the pinned set strictly increasing.
    if (
      isLogOutcome(entry) &&
      (!pinnedLogEntries.length || pinnedLogEntries[pinnedLogEntries.length - 1].id < entry.id)
    ) {
      pinnedLogEntries.push(entry);
      const over = pinnedLogEntries.length - maxPinnedLog;
      if (over > 0) pinnedLogEntries.splice(0, over);
    }
    // While hidden or paused we only buffer; the pane is rebuilt on reactivation or unpause.
    if (App.chrome.activeView() === 'logs' && !logsPaused) appendNewestToDom(entry);
  }

  // Pausing freezes the pane without dropping anything: pushLog keeps buffering and unpausing rebuilds the window.
  const logsLive = document.getElementById('logs-live');
  const logsStat = document.getElementById('logs-stat');
  let logsPaused = false;

  function setLogsStat(text, cls) {
    logsStat.textContent = text;
    logsStat.className = 'clog-stat' + (cls ? ' ' + cls : '');
  }

  // One line height of slack, so a pane a pixel off the bottom still reads as at the tail.
  const SCROLL_EDGE_PX = 40;

  // Like /api/events, EventSource gives up for good on a fatal error (non-2xx / bad content-type, readyState CLOSED); this stream has no connection indicator, so recover silently with our own capped backoff.
  const logsReconnect = makeReconnector(
    function () {
      connectLogs();
    },
    setTimeout,
    clearTimeout,
  );

  function connectLogs() {
    if (logSource) return;
    logSource = new EventSource('/api/logs');
    logSource.addEventListener('log', function (e) {
      pushLog(JSON.parse(e.data));
    });
    logSource.onopen = function () {
      logsReconnect.reset();
      setLogsStat(logsPaused ? 'paused' : 'live · streaming', logsPaused ? 'paused' : '');
    };
    logSource.onerror = function () {
      // CONNECTING: the browser is retrying (Last-Event-ID replays the gap); CLOSED: it gave up, so retry ourselves.
      if (logSource.readyState === EventSource.CLOSED) {
        logSource = null;
        setLogsStat('reconnecting…', 'err');
        logsReconnect.schedule();
      }
    };
  }

  function applyFollow() {
    followBtn.classList.toggle('on', followLogs);
    followBtn.setAttribute('aria-pressed', String(followLogs));
    if (followLogs) scrollToNewest();
    else clearPendingLines(); // the pill only speaks for an armed-then-disarmed follow
  }

  // Drops a stream a tab suspension killed even when Logs is inactive: connectLogs treats a non-null handle as connected, so a dead one would leave the view silent. Reconnecting stays view-gated (applyView connects on arrival).
  function resume() {
    const open = App.stream.streamIsOpen;
    if (logSource && !open(logSource)) {
      logSource.close();
      logSource = null;
    }
    if (App.chrome.activeView() === 'logs') logsReconnect.resume(open(logSource));
  }

  function init() {
    // Diff pill: same fetch/render/toggle as the deploy table's files pill, anchored below the log line.
    logPane.addEventListener('click', function (e) {
      if (handleDiffToggle(e.target)) return;

      const pill = e.target.closest('.log-diff-pill');
      if (!pill) return;
      const line = pill.closest('.log-line');
      const existing = line.nextElementSibling;
      if (
        existing &&
        (existing.classList.contains('diff-panel') ||
          existing.classList.contains('files-list') ||
          existing.classList.contains('load-error'))
      ) {
        existing.remove();
        return;
      }
      function openLogDiff() {
        App.panels.fetchDiffs(pill.dataset.eventId, function (diffs, commits, err) {
          if (err) {
            // Fetch failed: show a load-error with a retry instead of the genuine "No diff recorded" line (T4.16).
            line.after(
              App.panels.createLoadError("Couldn't load the diff.", function (le) {
                le.remove();
                openLogDiff();
              }),
            );
          } else if (diffs && Object.keys(diffs).length > 0) {
            line.after(App.panels.renderDiffPanel(diffs, commits));
          } else {
            const note = document.createElement('div');
            note.className = 'files-list';
            note.textContent = 'No diff recorded for this deploy.';
            line.after(note);
          }
        });
      }
      openLogDiff();
    });

    logQuickBar.addEventListener('click', function (e) {
      const chip = e.target.closest('.clog-chip');
      if (!chip) return;
      if (chip.dataset.sev) {
        setLogFilters(Object.assign({}, logFilters, { sev: chip.dataset.sev }));
        return;
      }
      if (chip.dataset.kind) {
        const kinds = logFilters.kinds.slice();
        const i = kinds.indexOf(chip.dataset.kind);
        if (i === -1) kinds.push(chip.dataset.kind);
        else kinds.splice(i, 1);
        setLogFilters(Object.assign({}, logFilters, { kinds: kinds }));
        return;
      }
      if (chip.dataset.stack) toggleLogStackFilter(chip.dataset.stack);
    });

    logPane.addEventListener('click', function (e) {
      const prefix = e.target.closest('.log-stack');
      if (!prefix) return;
      e.stopPropagation();
      toggleLogStackFilter(prefix.dataset.stack);
    });

    logPane.addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      const prefix = e.target.closest('.log-stack');
      if (!prefix) return;
      e.preventDefault();
      toggleLogStackFilter(prefix.dataset.stack);
    });

    logNewPill.addEventListener('click', function () {
      setFollowLogs(true);
    });

    logsLive.addEventListener('click', function () {
      logsPaused = !logsPaused;
      logsLive.classList.toggle('paused', logsPaused);
      logsLive.querySelector('.clog-ltxt').textContent = logsPaused ? 'paused' : 'live';
      if (logsPaused) {
        setLogsStat('paused', 'paused');
        return;
      }
      setLogsStat('live · streaming');
      renderLogWindow();
    });

    logsLive.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        logsLive.click();
      }
    });

    logPane.addEventListener('scroll', function () {
      if (logPane.scrollTop <= SCROLL_EDGE_PX) loadMoreLogs();
      const atTail =
        logPane.scrollTop + logPane.clientHeight >= logPane.scrollHeight - SCROLL_EDGE_PX;
      // Scrolling away from the tail disengages follow (else every line yanks the viewport back); scrolling back re-arms it.
      if (atTail !== followLogs) setFollowLogs(atTail, { keepScroll: true });
    });

    followBtn.addEventListener('click', function () {
      setFollowLogs(!followLogs);
    });
  }

  // The view is one big clog-panel with search/wrap/auto-scroll/fullscreen inline in its header (no logs group in the view-options popover); fullscreen fills below the header so it stays reachable.
  function initControls() {
    const view = document.getElementById('log-view');
    const wrapBtn = document.getElementById('log-wrap');
    const fsBtn = document.getElementById('log-fs');
    const searchBtn = document.getElementById('log-search-open');
    const wrap = document.getElementById('log-filter-wrap');
    const input = document.getElementById('log-filter');
    const count = document.getElementById('log-filter-count');

    function highlightLine(line, q) {
      const ql = q.toLowerCase();
      const w = document.createTreeWalker(line, NodeFilter.SHOW_TEXT, null),
        ns = [];
      while (w.nextNode()) ns.push(w.currentNode);
      ns.forEach(function (n) {
        const text = n.nodeValue,
          low = text.toLowerCase();
        let idx = low.indexOf(ql);
        if (idx < 0) return;
        const frag = document.createDocumentFragment();
        let pos = 0;
        while (idx >= 0) {
          if (idx > pos) frag.appendChild(document.createTextNode(text.slice(pos, idx)));
          const mk = document.createElement('mark');
          mk.textContent = text.slice(idx, idx + q.length);
          frag.appendChild(mk);
          pos = idx + q.length;
          idx = low.indexOf(ql, pos);
        }
        if (pos < text.length) frag.appendChild(document.createTextNode(text.slice(pos)));
        n.parentNode.replaceChild(frag, n);
      });
    }
    function applyLogSearch() {
      const q = input.value.trim();
      wrap.classList.toggle('has-value', q.length > 0);
      let n = 0;
      logPane.querySelectorAll('.log-line').forEach(function (line) {
        if (line.dataset.origHtml == null) line.dataset.origHtml = line.innerHTML;
        line.innerHTML = line.dataset.origHtml;
        line.classList.remove('clog-out');
        if (!logLineVisible(line.textContent, q)) {
          line.classList.add('clog-out');
          return;
        }
        // A line the quick filters exclude isn't on screen, so it must not count as a hit.
        if (q && !line.classList.contains('log-out')) {
          n++;
          highlightLine(line, q);
        }
      });
      count.textContent = q ? n + (n === 1 ? ' hit' : ' hits') : '';
    }
    function revealLogFilter(on) {
      wrap.classList.toggle('revealed', on);
      searchBtn.classList.toggle('on', on);
      App.chrome.syncStackSearchBtn(); // the header magnifier opens this same bar
    }
    function clearLogFilter(hide) {
      input.value = '';
      applyLogSearch();
      if (hide) {
        revealLogFilter(false);
        input.blur();
      }
    }
    logSearchApply = function () {
      if (wrap.classList.contains('revealed') && input.value.trim()) applyLogSearch();
    };

    input.addEventListener('input', applyLogSearch);
    input.addEventListener('keydown', function (e) {
      if (e.key !== 'Escape') return;
      e.stopPropagation();
      if (input.value) clearLogFilter(false);
      else {
        revealLogFilter(false);
        input.blur();
      }
    });
    input.addEventListener('blur', function () {
      if (!input.value) revealLogFilter(false);
    });
    // Clicking again closes it and clears the query; the header magnifier drives the same toggle.
    function toggleLogSearch() {
      if (wrap.classList.contains('revealed')) {
        clearLogFilter(true);
        return;
      }
      revealLogFilter(true);
      input.focus();
    }
    logSearchToggle = toggleLogSearch;
    logSearchIsOpen = function () {
      return wrap.classList.contains('revealed');
    };
    searchBtn.addEventListener('click', toggleLogSearch);

    wrapBtn.addEventListener('click', function () {
      wrapBtn.classList.toggle('on', logPane.classList.toggle('wrap'));
    });

    function setLogFullscreen(on) {
      view.classList.toggle('clog-fullscreen', on);
      fsBtn.classList.toggle('on', on);
    }
    exitLogFullscreen = function () {
      setLogFullscreen(false);
    };
    fsBtn.addEventListener('click', function () {
      setLogFullscreen(!view.classList.contains('clog-fullscreen'));
    });

    // Type-to-search: a printable key reveals and seeds the filter; Esc exits fullscreen, then the filter.
    document.addEventListener('keydown', function (e) {
      if (
        App.chrome.activeView() !== 'logs' ||
        e.defaultPrevented ||
        e.metaKey ||
        e.ctrlKey ||
        e.altKey
      )
        return;
      if (e.target === input) return;
      const tag = (e.target && e.target.tagName) || '';
      if (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        (e.target && e.target.isContentEditable)
      )
        return;
      if (e.key === 'Escape') {
        if (view.classList.contains('clog-fullscreen')) setLogFullscreen(false);
        else if (wrap.classList.contains('revealed')) clearLogFilter(true);
        return;
      }
      if (e.key.length === 1 && e.key !== ' ') {
        revealLogFilter(true);
        input.focus();
        input.value += e.key;
        applyLogSearch();
        e.preventDefault();
      }
    });
  }

  return {
    renderLogLine,
    handleDiffToggle,
    renderLogWindow,
    connectLogs,
    resume,
    renderLogQuickChips,
    applyFollow,
    // Bound by initControls, so wrapped rather than captured at return.
    logSearchIsOpen: function () {
      return logSearchIsOpen();
    },
    logSearchToggle: function () {
      logSearchToggle();
    },
    exitLogFullscreen: function () {
      exitLogFullscreen();
    },
    init,
    initControls,
  };
})();
