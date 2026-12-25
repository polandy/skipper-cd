// app-logs.js — the Logs view (skipper log stream, bounded buffer with sliding window, quick filters, "N new lines" pill, inline search/wrap/fullscreen), attached as App.logs (ADR-0035).
// The stream connects lazily on first activation and stays open; the connection indicator stays bound to /api/events.
// Loads before the stream: App.chrome, App.panels and App.stream are read at call time; init()/initControls() order keeps listener registration order.
App.logs = (function () {
  // Hooks into the Logs panel's wiring set up further down; declared first so no earlier call hits them uninitialised.
  let logSearchApply = function () {};
  let logSearchClear = function () {};
  // A view switch calls this: fullscreen is a viewport-filling overlay that would cover whichever view the viewer moved to.
  let exitLogFullscreen = function () {};

  const logPane = document.getElementById('log-pane');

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
  let logVisible = logPageSize; // number of newest shown rows currently rendered
  let pausedView = null; // the view as it was when paused, for a render during the pause
  let logSource = null;

  // Severity threshold + kind set + stack set, persisted per browser so a narrowed view survives reload and PWA relaunch.
  const LOG_FILTERS_KEY = 'logQuickFilters';
  let logFilters = parseLogFilters(store.get(LOG_FILTERS_KEY));
  // Lines that arrived while the reader was further up, so the pill can offer a jump without moving the viewport.
  let pendingLogLines = 0;

  function renderLogLine(entry, count, first) {
    const line = document.createElement('div');
    line.className = 'log-line';
    line.dataset.testid = 'log-line';
    line.dataset.level = logLineLevel(entry);
    // The level the severity chips test, which may differ from the record's (outcome lines).
    const facets = logFacets(entry);
    line.dataset.sev = facets.level;
    if (!logMatchesFilters(facets, logFilters)) line.classList.add('log-out');
    fillLogLine(line, entry, count || 1, first);
    return line;
  }

  function fillLogLine(line, entry, count, first) {
    line.logEntry = entry;
    line.logFirst = first || entry.time;
    if (count > 1) line.dataset.count = String(count);
    line.innerHTML = logLineHTML(entry, count, line.logFirst);
    // A changed file carries its diff on the record (as the console prints it); the capture layer already clamped it.
    const attrs = entry.attrs || {};
    if (attrs.diff) line.insertAdjacentHTML('beforeend', logDiffBlockHTML(attrs.diff));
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

  // The hook log renders the same lines, but the Logs view's filters do not apply to it.
  function renderHookLogLine(entry) {
    const line = renderLogLine(entry);
    line.classList.remove('log-out');
    return line;
  }

  // Outside the lines' markup, so a repaint re-appends the same element.
  const noMatch = document.createElement('div');
  noMatch.className = 'empty-slot';
  noMatch.dataset.testid = 'log-show-all';
  const noMatchText = EMPTY_STATES.logNoMatch;
  noMatch.innerHTML = emptyHTML(noMatchText.kind, noMatchText.text, '', 'Show everything');
  noMatch.hidden = true;
  logPane.appendChild(noMatch);

  // Call after anything that changes which lines are visible.
  function syncNoMatch() {
    noMatch.hidden =
      !logPane.querySelector('.log-line') ||
      !!logPane.querySelector('.log-line:not(.log-out):not(.clog-out)');
  }

  // One line height of slack, so a pane a pixel off the bottom still reads as at the end.
  const SCROLL_EDGE_PX = 40;

  function logAtEnd() {
    return logPane.scrollHeight - logPane.scrollTop - logPane.clientHeight <= SCROLL_EDGE_PX;
  }

  // A resize moves the end without a scroll, so where the reader was has to be remembered.
  let notedAtEnd = true;
  let notedTop = 0;
  let paneSize = '';

  function currentPaneSize() {
    return logPane.clientWidth + 'x' + logPane.clientHeight;
  }

  // At an unchanged offset under a not yet handled size, the pane moved and the reader did not.
  function readerAtEnd() {
    const moved = paneSize !== currentPaneSize() && logPane.scrollTop === notedTop;
    return logAtEnd() || (moved && notedAtEnd);
  }

  function noteReader(atEnd) {
    notedAtEnd = atEnd;
    notedTop = logPane.scrollTop;
    // Scroll anchoring would shift a reader at the end while a resize re-wraps the lines.
    logPane.classList.toggle('at-end', atEnd);
  }

  function noteEnd() {
    noteReader(readerAtEnd());
  }

  // Never smooth: a line arriving mid-scroll would find the pane not at the end.
  function scrollToNewest() {
    logPane.scrollTop = logPane.scrollHeight;
    noteReader(true);
    clearPendingLines();
  }

  const logQuickBar = document.getElementById('log-quick-bar');
  const logQuickCount = document.getElementById('log-quick-count');
  const logStackChips = document.getElementById('log-stack-chips');
  const logStackSep = document.getElementById('log-stack-sep');
  const logNewPill = document.getElementById('log-newpill');

  function persistLogFilters() {
    try {
      store.set(LOG_FILTERS_KEY, JSON.stringify(logFilters));
    } catch (_) {
      // Private mode / quota: the filter still applies for this session.
    }
  }

  // Counts log lines, so a folded row counts as the lines it stands for.
  function updateLogQuickCount() {
    if (!logFiltersActive(logFilters)) {
      logQuickCount.textContent = '';
      return;
    }
    let shown = 0;
    let all = 0;
    logPane.querySelectorAll('.log-line').forEach(function (line) {
      const n = Number(line.dataset.count || 1);
      all += n;
      if (!line.classList.contains('log-out')) shown += n;
    });
    logQuickCount.textContent = shown + ' of ' + all;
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

  // For a change that re-lays out the pane: a reader at the end stays there.
  function keepAtEnd(change) {
    const atEnd = logAtEnd();
    change();
    if (atEnd) scrollToNewest();
    else if (logAtEnd()) clearPendingLines();
  }

  // One entry point for every filter change.
  function setLogFilters(next) {
    keepAtEnd(function () {
      logFilters = next;
      persistLogFilters();
      renderLogQuickChips();
      // A filter change decides what folds, so the window is rendered again.
      repaintLogWindow();
    });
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

  // The diff/files panel (or load error) opened below a line, if any.
  function panelBelow(line) {
    const next = line.nextElementSibling;
    if (!next) return null;
    const isPanel =
      next.classList.contains('diff-panel') ||
      next.classList.contains('files-list') ||
      next.dataset.testid === 'load-error';
    return isPanel ? next : null;
  }

  // Also removes the panel opened below the line, so trimming never orphans one.
  function removeLogLine(line) {
    const panel = panelBelow(line);
    if (panel) panel.remove();
    line.remove();
  }

  // Drops from the older (top) edge; dropped entries stay in the buffer so scrolling back reveals them.
  function trimLogDom() {
    const lines = Array.from(logPane.querySelectorAll('.log-line'));
    const shown = lines.map(function (line) {
      return !line.classList.contains('log-out');
    });
    const over = logWindowDrop(shown, logVisible, maxLogBuffer + maxPinnedLog);
    for (let i = 0; i < over; i++) {
      removeLogLine(lines[i]);
    }
  }

  // The newest `size` shown rows and the hidden ones between them.
  function lastLogRows(rows, size) {
    const shown = rows.map(function (row) {
      return logQuickVisible(row.entry, logFilters);
    });
    return rows.slice(logWindowDrop(shown, size, maxLogBuffer + maxPinnedLog));
  }

  // Rebuilding the pane drops the elements, so open panels and a focused stack prefix are carried over.
  function paintLogRows(view) {
    const panels = new Map();
    logPane.querySelectorAll('.log-diff-pill').forEach(function (pill) {
      const panel = panelBelow(pill.closest('.log-line'));
      if (panel) panels.set(pill.dataset.eventId, panel);
    });
    const focused = document.activeElement.closest('#log-pane .log-stack');
    const focusedEntry = focused && focused.closest('.log-line').logEntry;

    logPane.innerHTML = '';
    if (view.length === 0) {
      const empty = document.createElement('div');
      empty.className = 'empty-slot';
      empty.id = 'log-empty';
      empty.innerHTML = emptyStateHTML('logLoading');
      logPane.append(empty, noMatch);
      syncNoMatch();
      return;
    }
    const frag = document.createDocumentFragment();
    lastLogRows(logWindowRows(view, logFilters), logVisible).forEach(function (row) {
      frag.appendChild(renderLogLine(row.entry, row.count, row.first));
    });
    logPane.append(noMatch, frag);
    logPane.querySelectorAll('.log-diff-pill').forEach(function (pill) {
      const panel = panels.get(pill.dataset.eventId);
      if (panel) pill.closest('.log-line').after(panel);
    });
    updateLogQuickCount();
    logSearchApply();
    syncNoMatch();
    if (focusedEntry) refocusStackPrefix(focusedEntry);
  }

  // The row for that entry, or the folded row that now stands for it.
  function refocusStackPrefix(entry) {
    const line = Array.from(logPane.querySelectorAll('.log-line')).find(function (l) {
      return l.logEntry.id >= entry.id && sameLogLine(l.logEntry, entry);
    });
    const prefix = line && line.querySelector('.log-stack');
    if (prefix) prefix.focus({ preventScroll: true });
  }

  // Keeps the reading position by holding the distance to the newest line.
  function repaintLogWindow() {
    const fromBottom = logPane.scrollHeight - logPane.scrollTop;
    paintLogRows(pausedView || logView());
    logPane.scrollTop = logPane.scrollHeight - fromBottom;
  }

  function renderLogWindow() {
    pausedView = logsPaused ? logView().slice() : null;
    paintLogRows(pausedView || logView());
    scrollToNewest();
  }

  // Inserts above the rendered lines, which keep their elements (text selection, focus).
  function loadMoreLogs() {
    const first = logPane.querySelector('.log-line');
    if (!first) return;
    const rows = logWindowRows(pausedView || logView(), logFilters).filter(function (row) {
      return row.entry.id < first.logEntry.id;
    });
    const older = lastLogRows(rows, logPageSize);
    if (older.length === 0) return;
    const shownOlder = older.filter(function (row) {
      return logQuickVisible(row.entry, logFilters);
    });
    logVisible = Math.max(
      logVisible,
      logPane.querySelectorAll('.log-line:not(.log-out)').length + shownOlder.length,
    );
    const fromBottom = logPane.scrollHeight - logPane.scrollTop;
    const frag = document.createDocumentFragment();
    older.forEach(function (row) {
      frag.appendChild(renderLogLine(row.entry, row.count, row.first));
    });
    first.before(frag);
    updateLogQuickCount();
    logSearchApply();
    syncNoMatch();
    logPane.scrollTop = logPane.scrollHeight - fromBottom;
  }

  // Grows the last shown row if the entry repeats it, and reports whether it did.
  function foldIntoLastRow(entry) {
    const shown = logPane.querySelectorAll('.log-line:not(.log-out)');
    const last = shown[shown.length - 1];
    if (!last || foldLogLines([last.logEntry, entry]).length !== 1) return false;
    const hadFocus = last.contains(document.activeElement);
    fillLogLine(last, entry, Number(last.dataset.count || 1) + 1, last.logFirst);
    delete last.dataset.origHtml;
    // Behind any hidden lines, where a full render puts it and trimming reaches it last.
    if (last.nextElementSibling) logPane.appendChild(last);
    if (hadFocus) refocusStackPrefix(entry);
    return true;
  }

  function appendNewestToDom(entry) {
    const atEnd = readerAtEnd();
    const empty = logPane.querySelector('#log-empty');
    if (empty) empty.remove();
    const visible = logQuickVisible(entry, logFilters);
    if (!visible || !foldIntoLastRow(entry)) {
      logPane.appendChild(renderLogLine(entry));
      trimLogDom();
    }
    logSearchApply();
    syncNoMatch();
    if (atEnd) {
      scrollToNewest();
    } else if (visible) {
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
      const existing = panelBelow(pill.closest('.log-line'));
      if (existing) {
        existing.remove();
        return;
      }
      // A re-render may replace the line while the fetch is pending, so look it up on arrival.
      function attach(panel) {
        const current = Array.from(logPane.querySelectorAll('.log-diff-pill')).find(function (p) {
          return p.dataset.eventId === pill.dataset.eventId;
        });
        if (current) current.closest('.log-line').after(panel);
      }
      function openLogDiff() {
        App.panels.fetchDiffs(pill.dataset.eventId, function (diffs, commits, err) {
          if (err) {
            // Fetch failed: show a load-error with a retry instead of the genuine "No diff recorded" line (T4.16).
            attach(
              App.panels.createLoadError("Couldn't load the diff.", function (le) {
                le.remove();
                openLogDiff();
              }),
            );
          } else if (diffs && Object.keys(diffs).length > 0) {
            attach(App.panels.renderDiffPanel(diffs, commits));
          } else {
            const note = document.createElement('div');
            note.className = 'files-list';
            note.textContent = 'No diff recorded for this deploy.';
            attach(note);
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

    noMatch.addEventListener('click', function (e) {
      if (!e.target.closest('[data-empty-action]')) return;
      logSearchClear();
      setLogFilters(Object.assign({}, NO_LOG_FILTERS));
      // The button is hidden now; hand the focus to the chip that describes the result.
      logQuickBar.querySelector('[data-sev="ALL"]').focus();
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

    logNewPill.addEventListener('click', scrollToNewest);

    logsLive.addEventListener('click', function () {
      logsPaused = !logsPaused;
      logsLive.classList.toggle('paused', logsPaused);
      logsLive.querySelector('.clog-ltxt').textContent = logsPaused ? 'paused' : 'live';
      if (logsPaused) {
        pausedView = logView().slice();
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
      if (logAtEnd()) clearPendingLines();
      noteEnd();
    });

    // Content that changes without a scroll (a diff panel opening) moves the end too.
    new MutationObserver(noteEnd).observe(logPane, {
      childList: true,
      subtree: true,
      attributes: true,
    });
    new ResizeObserver(function () {
      paneSize = currentPaneSize();
      if (notedAtEnd) scrollToNewest();
      else noteEnd();
    }).observe(logPane);
  }

  // The view is one big clog-panel with search/wrap/fullscreen inline in its header; fullscreen fills below the header so it stays reachable.
  function initControls() {
    const view = document.getElementById('log-view');
    const wrapBtn = document.getElementById('log-wrap');
    const fsBtn = document.getElementById('log-fs');
    const searchBtn = document.getElementById('log-search-open');
    const wrap = document.getElementById('log-filter-wrap');
    const input = document.getElementById('log-filter');
    const count = document.getElementById('log-filter-count');

    function highlightLine(root, q) {
      const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, null),
        ns = [];
      while (w.nextNode()) ns.push(w.currentNode);
      ns.forEach(function (n) {
        const text = n.nodeValue,
          ranges = matchRanges(text, q);
        if (!ranges.length) return;
        const frag = document.createDocumentFragment();
        let pos = 0;
        ranges.forEach(function (r) {
          if (r.start > pos) frag.appendChild(document.createTextNode(text.slice(pos, r.start)));
          const mk = document.createElement('mark');
          mk.textContent = text.slice(r.start, r.end);
          frag.appendChild(mk);
          pos = r.end;
        });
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
      syncNoMatch();
    }
    function revealLogFilter(on) {
      wrap.classList.toggle('revealed', on);
      searchBtn.setAttribute('aria-pressed', String(on));
    }
    function clearLogFilter(hide) {
      input.value = '';
      keepAtEnd(applyLogSearch);
      if (hide) {
        revealLogFilter(false);
        input.blur();
      }
    }
    logSearchClear = function () {
      clearLogFilter(true);
    };
    logSearchApply = function () {
      if (wrap.classList.contains('revealed') && input.value.trim()) applyLogSearch();
    };

    input.addEventListener('input', function () {
      keepAtEnd(applyLogSearch);
    });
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
    // Clicking again closes it and clears the query.
    function toggleLogSearch() {
      if (wrap.classList.contains('revealed')) {
        clearLogFilter(true);
        return;
      }
      revealLogFilter(true);
      input.focus();
    }
    searchBtn.addEventListener('click', toggleLogSearch);

    wrapBtn.addEventListener('click', function () {
      keepAtEnd(function () {
        wrapBtn.setAttribute('aria-pressed', String(logPane.classList.toggle('wrap')));
      });
    });

    // Leaving full screen starts at the end.
    function setLogFullscreen(on) {
      const left = !on && view.classList.contains('clog-fullscreen');
      view.classList.toggle('clog-fullscreen', on);
      fsBtn.setAttribute('aria-pressed', String(on));
      if (left) scrollToNewest();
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
        keepAtEnd(applyLogSearch);
        e.preventDefault();
      }
    });
  }

  return {
    renderLogLine: renderHookLogLine,
    handleDiffToggle,
    renderLogWindow,
    connectLogs,
    resume,
    renderLogQuickChips,
    // Bound by initControls, so wrapped rather than captured at return.
    exitLogFullscreen: function () {
      exitLogFullscreen();
    },
    init,
    initControls,
  };
})();
