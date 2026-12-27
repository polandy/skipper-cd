// app-needs.js — what each update needs: the Updates list's word and part, the stack page's line, the steps view. Attached as App.needs.
App.needs = (function () {
  const S = App.state;
  const { updatesFor, updateNotesFor } = App.resolve;
  const dialog = document.getElementById('needs-dialog');
  const body = document.getElementById('needs-body');
  const tickError = document.getElementById('needs-tick-error');
  const ticks = new Map(); // key of view and step → {want, saved, open, chain} while a request runs
  const COPIED_MS = 8000; // the toast's time
  // {key, host, stack, service, opener, record, sig, seq} while the view is open.
  let shown = null;
  let linked = null; // a link from the URL that waits for its host's snapshot
  let voiced = { key: '', sentence: '' };
  const pressed = new Set(); // keys whose button waits for the next state
  const noModel = new Set(); // keys the server answered 409 for
  let failure = null; // {key, text} of a read that did not start
  let seenNotes = null; // the summary the pressed keys were last checked against

  // '' is this host before the peers snapshot named it.
  const isSelf = (host) => !host || host === S.selfHost;
  const keyOf = (host, stack, service) => [host, stack, service].join('/');

  function parseKey(key) {
    const parts = key.split('/');
    const service = parts.pop();
    const stack = parts.pop();
    return { key, host: parts.join('/'), stack, service };
  }

  function parseLink(hash) {
    const m = /^#updates\/(?:([^/]+)\/)?([^/]+)\/([^/]+)\/needs$/.exec(hash);
    if (!m) return null;
    try {
      const [host, stack, service] = m.slice(1).map((p) => decodeURIComponent(p || ''));
      return { host, stack, service };
    } catch {
      return null; // a malformed %-escape
    }
  }

  const hashFor = (v) =>
    '#updates/' +
    (isSelf(v.host) ? [] : [v.host]).concat(v.stack, v.service).map(encodeURIComponent).join('/') +
    '/needs';

  const pick = (snap, stack, service) =>
    ((snap && snap.stacks && snap.stacks[stack]) || {})[service] || null;
  const lineFor = (host, stack, service) => pick(updateNotesFor(host), stack, service);

  const hasModel = (host) => isSelf(host) && !!(updateNotesFor(host) || {}).model;

  function viewFor(host, stack, service) {
    const view = needsView(lineFor(host, stack, service), hasModel(host));
    // A peer's reading cannot be started or stopped from here.
    if (view && !isSelf(host)) view.action.run = null;
    return view;
  }

  const askState = (key) => ({ busy: pressed.has(key), noModel: noModel.has(key) });

  // Adds the word to every openable entry and the part to the opened one; model is updatesModel's.
  function decorate(root, model) {
    if (failure) {
      const first = root.querySelector('.up-group');
      if (first)
        first.insertAdjacentHTML(
          'beforebegin',
          `<p class="notice" data-tone="warn">${escapeHtml(failure.text)}</p>`,
        );
    }
    root.querySelectorAll('.up-group').forEach(function (section) {
      const group = model.groups.find((g) => g.key === section.dataset.group);
      section.querySelectorAll('.up-entry').forEach(function (el) {
        const versions = el.querySelector('.up-versions');
        const { host, stack, service } = el.dataset;
        if (!versions || !updateNotesFor(host)) return;
        const entry = group.entries.find(
          (e) => e.host === host && e.stack === stack && e.service === service,
        );
        const line = lineFor(host, stack, service);
        // The record describes one target; a service's other entry says nothing.
        const view = line && line.target === entry.target ? viewFor(host, stack, service) : null;
        versions.insertAdjacentHTML(
          'afterend',
          `<span class="up-needs">${needsWordHTML(view)}</span>`,
        );
        const opened = el.querySelector('.up-body');
        if (!view || !opened) return;
        const key = keyOf(host, stack, service);
        opened.insertAdjacentHTML('afterbegin', needsPartHTML(view, key, askState(key)));
        if (voiced.key === key && voiced.sentence !== view.sentence)
          App.chrome.announceOutcome(view.sentence);
        voiced = { key, sentence: view.sentence };
      });
    });
  }

  // The stack page's line for one service; '' unless a record describes one of its updates.
  function serviceLine(host, stack, service, upd, rowless) {
    const line = lineFor(host, stack, service);
    if (!describesUpdate(line, upd)) return '';
    return needsLineHTML(viewFor(host, stack, service), keyOf(host || S.selfHost, stack, service), {
      service,
      target: line.target,
      rowless,
    });
  }

  function openerFor(key) {
    return Array.from(document.querySelectorAll(`[data-needs-open="${CSS.escape(key)}"]`)).find(
      (el) => el.getClientRects().length > 0,
    );
  }

  const signature = (line) =>
    JSON.stringify(line ? [line.target, line.state, line.steps, line.done] : null);
  const shownLine = () => lineFor(shown.host, shown.stack, shown.service);

  // Head and verdict line, both from the snapshots, so they stand before the record arrives.
  function paintFrame() {
    const { host, stack, service, record } = shown;
    const view = viewFor(host, stack, service);
    const running = record
      ? record.running
      : (pick(updatesFor(host), stack, service) || {}).running;
    const target = record ? record.target : (lineFor(host, stack, service) || {}).target;
    document.getElementById('needs-what').textContent =
      `${stack} · ${service}` + (running && target ? ` ${running} → ${target}` : '');
    const verdict = document.getElementById('needs-verdict');
    const path = record ? needsPathHTML(record) : '';
    const t = document.createElement('template');
    t.innerHTML =
      (view ? `${needsWordHTML(view)} <span>${escapeHtml(view.by)}</span>` : '') +
      (path ? `<p>${path}</p>` : '');
    if (verdict.innerHTML !== t.innerHTML) verdict.innerHTML = t.innerHTML;
  }

  // A live region of its own, so a repaint of the steps never voices them.
  function paintStatus(text) {
    const status = document.getElementById('needs-status');
    if (status.textContent !== text) status.textContent = text;
  }

  // How to find the focused element again after a repaint.
  function finderOf(inner, el) {
    const all = (selector) => Array.from(inner.querySelectorAll(selector));
    if (el.dataset.step) return () => stepBox(el.dataset.step);
    if (el.tagName === 'SUMMARY')
      return () => all('summary').find((s) => s.textContent === el.textContent);
    if (el.hasAttribute('data-needs-run')) return () => inner.querySelector('[data-needs-run]');
    if (!el.hasAttribute('href')) return () => null;
    // A step and the release list may link to the same address.
    const same = () => all('a').filter((a) => a.href === el.href);
    const nth = same().indexOf(el);
    return () => same()[nth];
  }

  // Never shorter than before and never scrolled away from what is being read.
  function paintSteps(html) {
    const inner = document.getElementById('needs-steps');
    const top = body.scrollTop;
    const folds = Array.from(
      inner.querySelectorAll('details[open] > summary'),
      (s) => s.textContent,
    );
    inner.style.minHeight = inner.offsetHeight + 'px';
    const block = inner.querySelector('.needs-model');
    const tall = block ? block.offsetHeight : 0;
    const active = inner.contains(document.activeElement) ? document.activeElement : null;
    const find = active && finderOf(inner, active);
    inner.innerHTML = html;
    const next = inner.querySelector('.needs-model');
    if (next && tall) next.style.minHeight = tall + 'px';
    inner.querySelectorAll('details > summary').forEach(function (s) {
      if (folds.indexOf(s.textContent) !== -1) s.parentElement.open = true;
    });
    body.scrollTop = top;
    if (!find) return;
    (find() || document.getElementById('needs-title')).focus({ preventScroll: true });
  }

  function paintRecord() {
    const line = shownLine();
    const model = hasModel(shown.host);
    paintStatus(needsStatusText(shown.record, model, Date.now(), line));
    paintSteps(
      needsStepsHTML(shown.record, {
        hasModel: model,
        line,
        ask: askState(shown.key),
        failure: failure && failure.key === shown.key ? failure.text : '',
      }),
    );
  }

  const stepBox = (id) => body.querySelector(`input[data-step="${CSS.escape(id)}"]`);

  function paintTickError(text) {
    tickError.innerHTML = text ? window.noticeHTML(text, { tone: 'danger' }) : '';
  }

  function setDone(record, id, done) {
    record.done = (record.done || []).filter((d) => d !== id).concat(done ? [id] : []);
  }

  function postTick({ stack, service }, id, done) {
    const path = [stack, service, 'steps', id].map(encodeURIComponent).join('/');
    return fetch('/api/update-notes/' + path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ done }),
    }).then(async function (r) {
      if (r.ok) return;
      const answer = await r.json().catch(() => ({}));
      throw new Error(answer.error || r.statusText || 'HTTP ' + r.status);
    });
  }

  // Requests of one box run in order; only the last one's failure puts the box back.
  function tick(box) {
    const view = shown;
    const id = box.dataset.step;
    const key = view.key + '/' + id;
    const t = ticks.get(key) || { saved: !box.checked, open: 0, chain: Promise.resolve() };
    ticks.set(key, t);
    t.want = box.checked;
    t.open++;
    setDone(view.record, id, t.want);
    paintTickError('');
    const done = t.want;
    t.chain = t.chain
      .then(() => postTick(view, id, done))
      .then(
        () => ((t.saved = done), null),
        (err) => err,
      )
      .then(function (err) {
        if (--t.open) return;
        ticks.delete(key);
        if (!err) return;
        const text = `The tick could not be saved: ${err.message}.`;
        if (!shown || shown.key !== view.key) return App.chrome.toast(text);
        paintTickError(text);
        if (shown.record) setDone(shown.record, id, t.saved);
        const current = stepBox(id);
        if (current) current.checked = t.saved;
      });
  }

  function paintFailure(reason) {
    paintSteps(
      `<p>The steps could not be loaded: ${escapeHtml(reason)}.</p>` +
        btnHTML('Try again', { attrs: ' data-needs-reload' }),
    );
  }

  function paintPeer() {
    const view = viewFor(shown.host, shown.stack, shown.service);
    const line = lineFor(shown.host, shown.stack, shown.service);
    const peer = S.peersSnap && S.peersSnap.peers.find((p) => p.name === shown.host);
    const url = (peer && httpURL(peer.url)) || '';
    paintSteps(
      `<p>${escapeHtml(view ? view.sentence : '')}</p>` +
        (line && line.steps ? `<p>Tick this on ${escapeHtml(shown.host)}.</p>` : '') +
        (url
          ? btnHTML('Open ' + shown.host, {
              href: url.replace(/\/$/, '') + '/' + hashFor({ ...shown, host: S.selfHost }),
              attrs: ' target="_blank" rel="noopener noreferrer"',
            })
          : ''),
    );
  }

  function load() {
    if (!isSelf(shown.host)) return paintPeer();
    const view = shown;
    const seq = (view.seq = (view.seq || 0) + 1);
    const path = [view.stack, view.service].map(encodeURIComponent).join('/');
    const current = () => shown === view && view.seq === seq;
    fetch('/api/v1/update-notes/' + path)
      .then(function (r) {
        if (!r.ok) throw new Error(r.statusText || 'HTTP ' + r.status);
        return r.json();
      })
      .then(function (record) {
        if (!current()) return;
        view.record = record;
        // A tick still on its way wins over a record read before it was saved.
        ticks.forEach(function (t, key) {
          if (key.startsWith(view.key + '/'))
            setDone(record, key.slice(view.key.length + 1), t.want);
        });
        paintFrame();
        paintRecord();
        document.getElementById('needs-copy').disabled = false;
      })
      .catch(function (err) {
        if (current()) paintFailure(err.message);
      });
  }

  function open(target, opener) {
    const host = target.host || S.selfHost;
    const key = keyOf(host, target.stack, target.service);
    App.chrome.closeOtherSurfaces(dialog);
    shown = { ...target, host, key, opener };
    shown.sig = signature(lineFor(host, target.stack, target.service));
    document.getElementById('needs-verdict').innerHTML = '';
    paintStatus('');
    const steps = document.getElementById('needs-steps');
    steps.style.minHeight = '';
    steps.innerHTML = '<p>Loading the steps…</p>';
    const copy = document.getElementById('needs-copy');
    copy.hidden = !isSelf(host);
    copy.disabled = true;
    copy.querySelector('.btn-lbl').textContent = 'Copy as text';
    paintTickError('');
    paintFrame();
    if (!dialog.open) dialog.showModal();
    body.scrollTop = 0;
    document.getElementById('needs-title').focus();
    history.replaceState(history.state, '', hashFor(shown));
    load();
  }

  function closed() {
    if (!shown) return;
    const { opener, key } = shown;
    shown = null;
    if (parseLink(location.hash)) {
      history.replaceState(history.state, '', location.pathname + location.search);
      App.roster.syncDeepLink();
    }
    const back = opener && opener.isConnected ? opener : openerFor(key);
    if (back) back.focus({ preventScroll: true });
  }

  function close() {
    if (dialog.open) dialog.close();
    closed();
  }

  // A peer's link waits for that peer: until then its data would read as this host's.
  const knows = (host) =>
    !host || (!!S.peersSnap && (isSelf(host) || S.peersSnap.peers.some((p) => p.name === host)));

  // A new summary that names a pressed update ends the wait for it.
  function release() {
    const summary = S.updateNotes;
    if (summary === seenNotes) return;
    seenNotes = summary;
    // A 409 means no model; a state that names one outdates it.
    let freed = !!(summary && summary.model) && noModel.size > 0;
    if (freed) noModel.clear();
    pressed.forEach(function (key) {
      const { stack, service } = parseKey(key);
      if (!pick(summary, stack, service)) return;
      pressed.delete(key);
      freed = true;
    });
    if (freed) refresh();
  }

  function refresh() {
    App.updates.render();
    if (shown && shown.record) paintRecord();
  }

  // Runs after every snapshot the view reads.
  function sync() {
    release();
    if (linked && S.rosterKnown && knows(linked.host)) {
      const link = linked;
      linked = null;
      App.chrome.switchView('updates');
      open(link, null);
    }
    if (!shown) return;
    // A rebuild of the Stacks view rewrites the hash.
    if (location.hash !== hashFor(shown)) history.replaceState(history.state, '', hashFor(shown));
    const line = shownLine();
    const sig = signature(line);
    const changed = sig !== shown.sig;
    shown.sig = sig;
    paintFrame();
    if (line && line.state === 'reading' && shown.record) paintRecord();
    if (changed) load();
  }

  function copyText() {
    const button = document.getElementById('needs-copy');
    const label = button.querySelector('.btn-lbl');
    // Absent on plain http:// other than localhost.
    const written = navigator.clipboard
      ? navigator.clipboard.writeText(needsText(shown.record))
      : Promise.reject(new Error('no clipboard'));
    written.then(
      function () {
        label.textContent = 'Copied';
        App.chrome.toast('Copied the text.');
        setTimeout(() => (label.textContent = 'Copy as text'), COPIED_MS);
      },
      () => App.chrome.toast('Could not copy the text.'),
    );
  }

  function run(button) {
    if (button.getAttribute('aria-disabled') === 'true') return;
    const holder = button.closest('[data-needs-key]');
    const key = holder ? holder.dataset.needsKey : shown.key;
    const { stack, service } = parseKey(key);
    const stop = button.dataset.needsRun === 'stop';
    const path = [stack, service].map(encodeURIComponent).join('/');
    const failed = function (status, reason) {
      pressed.delete(key);
      if (stop) App.chrome.toast(`Could not stop the reading: ${reason}.`);
      else if (status === 409) noModel.add(key);
      else failure = { key, text: `The read could not be started: ${reason}.` };
      refresh();
      // The button that was focused is gone with a 409.
      if (status === 409 && !stop)
        (openerFor(key) || document.getElementById('needs-title')).focus();
    };
    pressed.add(key);
    failure = null;
    button.setAttribute('aria-disabled', 'true');
    fetch(`/api/update-notes/${path}/${stop ? 'cancel' : 'read'}`, { method: 'POST' }).then(
      (r) => r.ok || failed(r.status, r.statusText || 'HTTP ' + r.status),
      (err) => failed(0, err.message),
    );
  }

  // The release-notes lines of a question before a deploy, one per bumped service with a line.
  function confirmNotes({ stack, changes }) {
    return changes.flatMap(function ({ service, running, target }) {
      const line = lineFor(S.selfHost, stack, service);
      if (!line || line.target !== target) return [];
      const text = needsConfirmLine(line, service, running, target);
      return text ? [{ stack, service, text }] : [];
    });
  }

  function onClick(e) {
    const opener = e.target.closest('[data-needs-open]');
    if (opener) return open(parseKey(opener.dataset.needsOpen), opener);
    const runner = e.target.closest('[data-needs-run]');
    if (runner) run(runner);
  }

  function followLink() {
    const link = parseLink(location.hash);
    if (!link) return close();
    linked = link;
    sync();
  }

  // Runs before the first applyView(), which rewrites the hash.
  function init() {
    linked = parseLink(location.hash);
    window.addEventListener('hashchange', followLink);
    document.addEventListener('click', onClick);
    // As the confirm dialog: the document's key handlers must not see keys typed here.
    dialog.addEventListener('keydown', (e) => e.stopPropagation());
    dialog.addEventListener('click', function (e) {
      // The content fills the dialog, so a click on the element itself is the backdrop.
      if (e.target === dialog) close();
      else if (e.target.closest('[data-needs-reload]')) {
        document.getElementById('needs-title').focus();
        paintSteps('<p>Loading the steps…</p>');
        load();
      }
    });
    dialog.addEventListener(
      'change',
      (e) => e.target.matches('input[data-step]') && tick(e.target),
    );
    // Left to the browser, Escape hides the view before the queued close event clears the address.
    dialog.addEventListener('cancel', function (e) {
      e.preventDefault();
      close();
    });
    // The net for other ways out; queued, so a view reopened meanwhile stays.
    dialog.addEventListener('close', () => dialog.open || closed());
    document.getElementById('needs-close').addEventListener('click', close);
    document.getElementById('needs-copy').addEventListener('click', copyText);
    document.getElementById('needs-stack').addEventListener('click', function () {
      const { stack, host } = shown;
      shown.opener = null;
      shown.key = '';
      close();
      App.roster.openStack({ stack, host: isSelf(host) ? '' : host, tab: '' });
    });
  }

  return { init, sync, decorate, serviceLine, open, confirmNotes };
})();
