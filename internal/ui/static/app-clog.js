// app-clog.js — the container-logs panel (ADR-0037): live `docker compose logs` over /api/container-logs, one open at a time, trailing the row/line it opened from. Attached as App.clog (ADR-0035); reads App.resolve and App.logs.
App.clog = (function () {
  const { healthMapFor } = App.resolve;
  const CLOG_ICONS = {
    search: iconHTML('action-search'),
    wrap: iconHTML('action-wrap'),
    scroll: iconHTML('action-scroll'),
    fs: iconHTML('action-fs'),
    filter: iconHTML('action-filter'),
  };
  let panel = null,
    es = null,
    btn = null,
    body = null,
    key = null;
  let selected = [],
    curStack = '',
    curHost = '';
  // 'container' streams docker compose logs; 'skipper' streams /api/logs filtered to the stack (ADR-0038).
  let mode = 'container';
  let follow = true,
    paused = false,
    query = '',
    tail = 200;
  let phone = false; // opened at phone width: leaving full screen closes the panel
  let fsHolder = null; // marks the panel's row spot while it is fullscreen in <body>
  let scope = null; // the view the panel was opened in, where reattach looks for its button
  let tabExit = null; // set while the log fills a stack page's Logs tab; called when a phone closes it
  let owner = null; // the stack detail panel a hook log was opened from

  function toBottom() {
    if (body) body.scrollTop = body.scrollHeight;
  }
  function setStat(text, cls) {
    const s = panel && panel.querySelector('.clog-stat');
    if (s) {
      s.textContent = text;
      s.className = 'clog-stat' + (cls ? ' ' + cls : '');
    }
  }

  // The live/pause pill must follow a stream error, or a closed stream keeps a green "live" and its toggle would resurrect "live · streaming".
  function applyStreamError(readyState) {
    if (!panel) return;
    const s = clogStreamStatus(readyState);
    setStat(s.text, s.cls);
    const live = panel.querySelector('.clog-live');
    if (!live) return;
    live.classList.toggle('dead', s.closed);
    live.querySelector('.clog-ltxt').textContent = s.closed ? 'closed' : paused ? 'paused' : 'live';
  }

  function servicesFor() {
    const h = healthMapFor(curHost)[curStack];
    return (h && h.services) || [];
  }
  // Fewer than two services: nothing to filter (container mode only, never hooks).
  function hasServiceFilter() {
    return mode === 'container' && servicesFor().length >= 2;
  }

  function scopeText() {
    if (!selected.length) return curStack + ' · all services';
    if (selected.length === 1) return curStack + ' / ' + selected[0];
    if (selected.length <= 3) return curStack + ' / ' + selected.join(' + ');
    return curStack + ' / ' + selected.length + ' services';
  }

  function svcRowHTML() {
    if (!hasServiceFilter()) return '';
    return clogSvcsHTML(servicesFor(), selected);
  }

  function syncChips() {
    if (!panel) return;
    panel.querySelectorAll('.clog-svcs .clog-chip').forEach(function (x) {
      const svc = x.dataset.svc;
      x.classList.toggle(
        'active',
        svc === '' ? selected.length === 0 : selected.indexOf(svc) !== -1,
      );
    });
    const sc = panel.querySelector('.clog-scope');
    if (sc) sc.textContent = '· ' + scopeText();
  }

  // Everything is escaped — no HTML from the child.
  function decorate(data) {
    let svc = '',
      rest = data;
    if (selected.length !== 1) {
      // merged + multi keep the compose prefix; a single service drops it
      const m = rest.match(/^([^|]{1,60}?)\s+\|\s?(.*)$/);
      if (m) {
        svc = m[1];
        rest = m[2];
      }
    }
    let ts = '';
    const t = rest.match(/^(\S+)\s([\s\S]*)$/);
    if (t && /^\d{4}-\d\d-\d\dT[\d:.]+/.test(t[1])) {
      ts = t[1];
      rest = t[2];
    }
    let cls = '';
    if (/error|fatal|panic|\bfail/i.test(rest)) cls = 'clog-err';
    else if (/warn/i.test(rest)) cls = 'clog-warn';
    let html = '';
    if (svc) html += '<span class="clog-svc">' + escapeHtml(svc) + ' |</span> ';
    if (ts) html += '<span class="clog-ts">' + escapeHtml(ts) + '</span> ';
    html += cls ? '<span class="' + cls + '">' + escapeHtml(rest) + '</span>' : escapeHtml(rest);
    return html;
  }

  function highlight(root, q) {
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
  function filterLine(ln) {
    if (ln.dataset.orig == null) ln.dataset.orig = ln.innerHTML;
    ln.innerHTML = ln.dataset.orig;
    ln.classList.remove('clog-out', 'clog-hit');
    if (!logLineVisible(ln.textContent, query)) {
      ln.classList.add('clog-out');
      return;
    }
    if (query) {
      ln.classList.add('clog-hit');
      highlight(ln, query);
    }
  }
  function applySearch(q) {
    query = q;
    let n = 0;
    body.querySelectorAll('.clog-ln').forEach(function (ln) {
      filterLine(ln);
      if (q && !ln.classList.contains('clog-out')) n++;
    });
    const hits = panel.querySelector('.clog-hits');
    if (hits) hits.textContent = q ? n + (n === 1 ? ' hit' : ' hits') : '';
    if (follow) toBottom();
  }

  function appendLine(data) {
    if (paused) return;
    const ln = document.createElement('span');
    ln.className = 'clog-ln';
    ln.innerHTML = decorate(data);
    if (query) filterLine(ln);
    body.appendChild(ln);
    while (body.children.length > 3000) body.removeChild(body.firstChild);
    if (query) {
      const hits = panel.querySelector('.clog-hits');
      if (hits) hits.textContent = body.querySelectorAll('.clog-ln.clog-hit').length + ' hits';
    }
    if (follow) toBottom();
  }

  function appendSkipperLine(entry) {
    if (paused) return;
    const ln = App.logs.renderLogLine(entry);
    ln.classList.add('clog-ln');
    if (query) filterLine(ln);
    body.appendChild(ln);
    while (body.children.length > 3000) body.removeChild(body.firstChild);
    if (query) {
      const hits = panel.querySelector('.clog-hits');
      if (hits) hits.textContent = body.querySelectorAll('.clog-ln.clog-hit').length + ' hits';
    }
    if (follow) toBottom();
  }

  function connect() {
    if (es) {
      es.close();
      es = null;
    }
    setStat('live · streaming', paused ? 'paused' : '');
    if (mode === 'skipper') {
      es = new EventSource('/api/logs');
      es.addEventListener('log', function (ev) {
        if (!panel || !panel.isConnected) {
          close();
          return;
        }
        let entry;
        try {
          entry = JSON.parse(ev.data);
        } catch (_) {
          return;
        }
        if (((entry.attrs && entry.attrs.stack) || '') !== curStack) return;
        appendSkipperLine(entry);
      });
      es.onerror = function (ev) {
        applyStreamError(ev.target.readyState);
      };
      es.onopen = function () {
        if (panel) setStat(paused ? 'paused' : 'live · streaming', paused ? 'paused' : '');
      };
      return;
    }
    // A peer's logs stream through the primary's proxy (cross-origin, ADR-0048); a local stack hits the endpoint directly.
    let url = curHost
      ? '/api/peers/' +
        encodeURIComponent(curHost) +
        '/container-logs/' +
        encodeURIComponent(curStack)
      : '/api/container-logs/' + encodeURIComponent(curStack);
    url += '?tail=' + tail;
    if (selected.length) url += '&services=' + selected.map(encodeURIComponent).join(',');
    es = new EventSource(url);
    es.onmessage = function (ev) {
      if (!panel || !panel.isConnected) {
        close();
        return;
      }
      appendLine(ev.data);
    };
    es.onerror = function (ev) {
      applyStreamError(ev.target.readyState);
    };
    es.onopen = function () {
      if (panel) setStat(paused ? 'paused' : 'live · streaming', paused ? 'paused' : '');
    };
  }

  function buildPanel(scope) {
    const el = document.createElement('div');
    el.className = 'clog-panel';
    el.dataset.testid = 'clog-panel';
    el.innerHTML =
      '<div class="clog-head" data-taptip>' +
      '<span class="clog-title">' +
      CLOG_ICON +
      ' logs <span class="clog-scope">· ' +
      escapeHtml(scope) +
      '</span></span>' +
      '<span class="clog-live" data-testid="clog-live" role="button" tabindex="0"' +
      titleAttr('Live — click to pause') +
      '><span class="clog-dot"></span><span class="clog-ltxt">live</span></span>' +
      '<span class="clog-grow"></span>' +
      btnHTML('Search in log', {
        variant: 'ghost',
        size: 'sm',
        icon: CLOG_ICONS.search,
        iconOnly: true,
        attrs: ' data-clog="search" aria-pressed="false"' + titleAttr('Search in log'),
      }) +
      (hasServiceFilter()
        ? btnHTML('Filter by service', {
            variant: 'ghost',
            size: 'sm',
            icon: CLOG_ICONS.filter,
            iconOnly: true,
            attrs: ' data-clog="svcfilter" aria-pressed="false"' + titleAttr('Filter by service'),
          })
        : '') +
      btnHTML('Wrap long lines', {
        variant: 'ghost',
        size: 'sm',
        icon: CLOG_ICONS.wrap,
        iconOnly: true,
        attrs: ' data-clog="wrap" aria-pressed="true"' + titleAttr('Wrap long lines'),
      }) +
      btnHTML('Auto-scroll — follow the tail', {
        variant: 'ghost',
        size: 'sm',
        icon: CLOG_ICONS.scroll,
        iconOnly: true,
        attrs:
          ' data-clog="scroll" aria-pressed="true"' + titleAttr('Auto-scroll — follow the tail'),
      }) +
      '<span class="clog-tail" data-testid="clog-tail">' +
      '<button data-tail="50" type="button">50</button>' +
      '<button data-tail="200" class="active" type="button">200</button>' +
      '<button data-tail="1000" type="button">1000</button>' +
      '</span>' +
      btnHTML('Fullscreen', {
        variant: 'ghost',
        size: 'sm',
        icon: CLOG_ICONS.fs,
        iconOnly: true,
        attrs: ' data-clog="fs" aria-pressed="false"' + titleAttr('Fullscreen'),
      }) +
      '</div>' +
      svcRowHTML() +
      '<div class="clog-search clog-hide" data-testid="clog-search"><span class="clog-sic">' +
      CLOG_ICONS.search +
      '</span>' +
      '<input type="text" placeholder="Search in log…" autocomplete="off" spellcheck="false" aria-label="Search in log"><span class="clog-hits"></span></div>' +
      '<div class="clog-body wrap" data-testid="clog-body"></div>' +
      '<div class="clog-foot"><span class="clog-stat">live · streaming</span></div>';
    return el;
  }

  function wire() {
    const live = panel.querySelector('.clog-live');
    live.addEventListener('click', function () {
      if (this.classList.contains('dead')) return;
      paused = !paused;
      this.classList.toggle('paused', paused);
      this.querySelector('.clog-ltxt').textContent = paused ? 'paused' : 'live';
      setStat(paused ? 'paused' : 'live · streaming', paused ? 'paused' : '');
    });
    live.addEventListener('keydown', function (e) {
      if (e.key === 'Enter' || e.key === ' ') {
        e.preventDefault();
        live.click();
      }
    });
    panel.querySelectorAll('[data-clog]').forEach(function (b) {
      b.addEventListener('click', function () {
        const k = b.dataset.clog;
        if (k === 'wrap') {
          press(b, body.classList.toggle('wrap'));
        } else if (k === 'scroll') {
          follow = b.getAttribute('aria-pressed') !== 'true';
          press(b, follow);
          if (follow) toBottom();
        } else if (k === 'fs') {
          if (phone) leave();
          else fullscreen(!panel.classList.contains('clog-fullscreen'));
        } else if (k === 'svcfilter') {
          const row = panel.querySelector('.clog-svcs');
          if (row) press(b, row.classList.toggle('clog-hide') === false);
        } else if (k === 'search') {
          const box = panel.querySelector('.clog-search');
          const show = box.classList.toggle('clog-hide') === false;
          press(b, show);
          const inp = box.querySelector('input');
          if (show) inp.focus();
          else {
            inp.value = '';
            applySearch('');
          }
        }
      });
    });
    panel.querySelector('.clog-search input').addEventListener('input', function () {
      applySearch(this.value.trim());
    });
    panel.querySelectorAll('.clog-tail button').forEach(function (b) {
      b.addEventListener('click', function () {
        panel.querySelectorAll('.clog-tail button').forEach(function (x) {
          x.classList.remove('active');
        });
        b.classList.add('active');
        tail = parseInt(b.dataset.tail, 10) || 200;
        body.innerHTML = '';
        connect();
      });
    });
    // Service chips toggle the selected set ("all" clears it); each change re-pulls the backlog at the new scope.
    panel.querySelectorAll('.clog-svcs .clog-chip').forEach(function (c) {
      c.addEventListener('click', function () {
        const svc = c.dataset.svc;
        if (svc === '') {
          selected = [];
        } else {
          const i = selected.indexOf(svc);
          if (i === -1) selected.push(svc);
          else selected.splice(i, 1);
        }
        syncChips();
        body.innerHTML = '';
        connect();
      });
    });
  }

  function press(b, on) {
    b.setAttribute('aria-pressed', on ? 'true' : 'false');
  }

  // <main> is its own stacking context (z-index:1), so a high z-index can't lift a fullscreen overlay above the sticky header; reparent to <body>, leaving a placeholder for exit.
  function fullscreen(on) {
    const b = panel.querySelector('[data-clog="fs"]');
    if (on) {
      if (!fsHolder) {
        fsHolder = document.createComment('clog-fs');
        panel.before(fsHolder);
        document.body.appendChild(panel);
      }
      panel.classList.add('clog-fullscreen');
      if (b) press(b, true);
      toBottom();
      return;
    }
    panel.classList.remove('clog-fullscreen');
    if (b) press(b, false);
    if (fsHolder && fsHolder.parentNode) {
      fsHolder.replaceWith(panel);
      fsHolder = null;
    } else if (fsHolder) {
      fsHolder = null;
      close(); // the row was re-rendered away while fullscreen → tear down
    }
  }

  // There is no readable inline size on a phone, so the panel starts full screen.
  function fitPhone() {
    phone = window.matchMedia(PHONE_QUERY).matches;
    if (!phone) return;
    fullscreen(true);
    const b = panel.querySelector('[data-clog="fs"]');
    b.innerHTML = iconHTML('action-close');
    b.removeAttribute('aria-pressed'); // it closes, it does not toggle
    b.title = 'Close full screen';
    b.setAttribute('aria-label', 'Close full screen');
    b.focus(); // Escape must not reach the row detail behind the overlay
  }

  function leave() {
    const opener = btn;
    const back = tabExit;
    close();
    if (back) back();
    else if (opener && opener.isConnected) opener.focus();
  }

  // One press closes a phone panel, so an open search takes the first one.
  function closeSearch() {
    const b = panel.querySelector('[data-clog="search"]');
    if (b.getAttribute('aria-pressed') !== 'true') return false;
    b.click();
    b.focus();
    return true;
  }

  const VIEW_ROOTS = '#deploy-table, #stacks-view';

  // In a Stacks detail panel the logs open under the verdict, keeping the head in view.
  function anchorFor(button) {
    const dpanel = button.closest('.detail-panel');
    return (
      (dpanel && dpanel.querySelector('[data-clog-slot]')) ||
      button.closest('.hp-svc') ||
      (dpanel && dpanel.querySelector('.dp-verdict')) ||
      button.closest('.event-row') ||
      button.closest('.roster-row') ||
      button
    );
  }

  function buttonFor() {
    const want = key.split('\n');
    // A tab's log follows its slot whatever services it was opened with.
    if (tabExit)
      return Array.prototype.find.call(scope.querySelectorAll('[data-clog-slot]'), function (s) {
        return s.dataset.clogHost === want[0] && s.dataset.clogStack === want[1];
      });
    return Array.prototype.find.call(
      scope.querySelectorAll('[data-clog-stack]:not(.hook-log-btn)'),
      function (b) {
        return (
          (b.dataset.clogHost || '') === want[0] &&
          b.dataset.clogStack === want[1] &&
          (b.dataset.clogService || '') === want[2]
        );
      },
    );
  }

  // A hook log stays below the detail panel it was opened from, and goes with it.
  function followOwner() {
    const home = Array.prototype.find.call(
      document.querySelectorAll('.detail-panel[data-kind="stack"]'),
      function (p) {
        return p.dataset.stack === owner.stack && p.dataset.host === owner.host;
      },
    );
    const spot = fsHolder || panel;
    if (!home) close();
    else if (spot.previousElementSibling !== home) home.after(spot);
  }

  function reattach() {
    if (!panel) return;
    if (mode === 'skipper') {
      if (owner) followOwner();
      return;
    }
    const spot = fsHolder || panel;
    if (spot.isConnected) return;
    const next = buttonFor();
    if (!next) {
      close();
      return;
    }
    btn.classList.remove('on');
    btn = next;
    btn.classList.add('on');
    anchorFor(next).after(spot);
  }

  // Fills a stack page's Logs tab; a log already showing this stack stays, stream untouched.
  function mount(slot, service, onExit) {
    if (panel && mode === 'skipper') return;
    const host = slot.dataset.clogHost;
    if (tabExit && curStack === slot.dataset.clogStack && curHost === host) {
      tabExit = onExit;
      reattach();
      return;
    }
    close();
    open(slot, slot.dataset.clogStack, service, host);
    tabExit = onExit;
  }

  function open(button, stack, service, host) {
    const newKey = (host || '') + '\n' + stack + '\n' + (service || '');
    if (key === newKey) {
      close();
      return;
    }
    close();
    btn = button;
    key = newKey;
    curStack = stack;
    selected = service ? [service] : [];
    curHost = host || '';
    mode = 'container';
    follow = true;
    paused = false;
    query = '';
    btn.classList.add('on');
    scope = button.closest(VIEW_ROOTS) || document;
    panel = buildPanel(scopeText());
    anchorFor(button).after(panel);
    body = panel.querySelector('.clog-body');
    wire();
    fitPhone();
    connect();
  }

  // Open this stack's hook log inline in skipper mode (ADR-0038); a second click closes it.
  function openHookLog(button, stack) {
    const newKey = `${stack}\n#hook`;
    if (key === newKey) {
      close();
      return;
    }
    close();
    btn = button;
    key = newKey;
    curStack = stack;
    selected = [];
    curHost = '';
    mode = 'skipper';
    follow = true;
    paused = false;
    query = '';
    if (btn) btn.classList.add('on');
    panel = buildPanel(`${stack} · deploy hook`);
    const home = button.closest('.detail-panel[data-kind="stack"]');
    owner = home && { stack: home.dataset.stack, host: home.dataset.host };
    const anchor =
      button.closest('.detail-panel') ||
      button.closest('.event-row') ||
      button.closest('.roster-row') ||
      button;
    anchor.after(panel);
    body = panel.querySelector('.clog-body');
    wire();
    // /api/logs replays its own backlog and has no tail param — hide the selector.
    const tailSel = panel.querySelector('.clog-tail');
    if (tailSel) tailSel.style.display = 'none';
    fitPhone();
    connect();
  }

  function close() {
    if (es) {
      es.close();
      es = null;
    }
    if (fsHolder) {
      if (fsHolder.parentNode) fsHolder.remove();
      fsHolder = null;
    }
    if (panel) {
      panel.remove();
      panel = null;
    }
    if (btn) {
      btn.classList.remove('on');
      btn = null;
    }
    body = null;
    key = null;
    scope = null;
    phone = false;
    tabExit = null;
    owner = null;
    query = '';
    mode = 'container';
    curHost = '';
    selected = [];
  }

  // Capture phase + stopImmediatePropagation so it wins over the deploys/stacks type-to-search.
  document.addEventListener(
    'keydown',
    function (e) {
      if (!panel) return;
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey) return;
      const input = panel.querySelector('.clog-search input');
      if (e.target === input) return;
      const tag = (e.target && e.target.tagName) || '';
      if (
        tag === 'INPUT' ||
        tag === 'TEXTAREA' ||
        tag === 'SELECT' ||
        (e.target && e.target.isContentEditable)
      )
        return;
      if (e.key === 'Escape' || e.key.length !== 1 || e.key === ' ') return;
      const box = panel.querySelector('.clog-search');
      const searchBtn = panel.querySelector('[data-clog="search"]');
      if (box.classList.contains('clog-hide')) {
        box.classList.remove('clog-hide');
        if (searchBtn) press(searchBtn, true);
      }
      input.focus();
      input.value += e.key; // focus mid-keydown doesn't reliably route the char
      applySearch(input.value.trim());
      e.preventDefault();
      e.stopImmediatePropagation();
    },
    true,
  );

  return {
    toggle: function (button) {
      open(
        button,
        button.dataset.clogStack,
        button.dataset.clogService || '',
        button.dataset.clogHost || '',
      );
    },
    openHookLog: function (button, stack) {
      openHookLog(button, stack);
    },
    close: close,
    mount: mount,
    // Closes the log only when a Logs tab holds it.
    closeTab: function () {
      if (tabExit) close();
    },
    // A closed detail takes its tab's log and its hook log along.
    closeDetail: function () {
      if (tabExit || owner) close();
    },
    closeHookLog: function () {
      if (mode === 'skipper') close();
    },
    inTab: function () {
      return !!tabExit;
    },
    reattach: reattach,
    escape: function () {
      if (panel && phone) {
        if (!closeSearch()) leave();
        return true;
      }
      if (panel && panel.classList.contains('clog-fullscreen')) {
        fullscreen(false);
        return true;
      }
      // An embedded log has nothing to close to: Escape goes on to the page.
      if (panel && !tabExit) {
        close();
        return true;
      }
      return false;
    },
  };
})();
