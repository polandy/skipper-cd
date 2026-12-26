// app-needs.js — what each update needs: the Updates list's word and part, the stack page's line, the steps view. Attached as App.needs.
App.needs = (function () {
  const S = App.state;
  const { updatesFor, updateNotesFor } = App.resolve;
  const dialog = document.getElementById('needs-dialog');
  const body = document.getElementById('needs-body');
  const COPIED_MS = 8000; // the toast's time
  // {key, host, stack, service, opener, record, sig, seq} while the view is open.
  let shown = null;
  let linked = null; // a link from the URL that waits for its host's snapshot
  let voiced = { key: '', sentence: '' };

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

  // Adds the word to every openable entry and the part to the opened one; model is updatesModel's.
  function decorate(root, model) {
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
        opened.insertAdjacentHTML('afterbegin', needsPartHTML(view, key));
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

  // Never shorter than before and never scrolled away from what is being read.
  function paintSteps(html) {
    const inner = document.getElementById('needs-steps');
    const top = body.scrollTop;
    const folds = Array.from(
      inner.querySelectorAll('details[open] > summary'),
      (s) => s.textContent,
    );
    inner.style.minHeight = inner.offsetHeight + 'px';
    inner.innerHTML = html;
    inner.querySelectorAll('input[data-step]').forEach(function (box) {
      box.disabled = true; // ticking is not built yet
    });
    inner.querySelectorAll('details > summary').forEach(function (s) {
      if (folds.indexOf(s.textContent) !== -1) s.parentElement.open = true;
    });
    body.scrollTop = top;
  }

  function paintFailure(reason) {
    paintSteps(
      `<p>The steps could not be loaded: ${escapeHtml(reason)}.</p>` +
        btnHTML('Try again', { attrs: ' data-needs-reload' }),
    );
  }

  function paintPeer() {
    const view = viewFor(shown.host, shown.stack, shown.service);
    const peer = S.peersSnap && S.peersSnap.peers.find((p) => p.name === shown.host);
    const url = (peer && httpURL(peer.url)) || '';
    paintSteps(
      `<p>${escapeHtml(view ? view.sentence : '')}</p>` +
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
        paintFrame();
        paintSteps(needsStepsHTML(record, { hasModel: hasModel(view.host), nowMs: Date.now() }));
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
    body.innerHTML =
      '<div><div id="needs-verdict"></div>' +
      '<div id="needs-steps" class="needs-steps"><p>Loading the steps…</p></div></div>';
    const copy = document.getElementById('needs-copy');
    copy.hidden = !isSelf(host);
    copy.disabled = true;
    copy.querySelector('.btn-lbl').textContent = 'Copy as text';
    paintFrame();
    if (!dialog.open) dialog.showModal();
    body.scrollTop = 0;
    document.getElementById('needs-title').focus();
    history.replaceState(history.state, '', hashFor(shown));
    load();
  }

  // Also the way out for Escape and the backdrop, through the dialog's close event.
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

  // Runs after every snapshot the view reads.
  function sync() {
    if (linked && S.rosterKnown && knows(linked.host)) {
      const link = linked;
      linked = null;
      App.chrome.switchView('updates');
      open(link, null);
    }
    if (!shown) return;
    // A rebuild of the Stacks view rewrites the hash.
    if (location.hash !== hashFor(shown)) history.replaceState(history.state, '', hashFor(shown));
    const sig = signature(lineFor(shown.host, shown.stack, shown.service));
    const changed = sig !== shown.sig;
    shown.sig = sig;
    paintFrame();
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
    const { stack, service } = parseKey(button.closest('[data-needs-key]').dataset.needsKey);
    const stop = button.dataset.needsRun === 'stop';
    const path = [stack, service].map(encodeURIComponent).join('/');
    const failed = (reason) =>
      App.chrome.toast(`Could not ${stop ? 'stop' : 'start'} the reading: ${reason}.`);
    fetch(`/api/update-notes/${path}/${stop ? 'cancel' : 'read'}`, { method: 'POST' }).then(
      (r) => r.ok || failed(r.statusText || 'HTTP ' + r.status),
      (err) => failed(err.message),
    );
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
    // The close event is queued: a view reopened meanwhile stays.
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

  return { init, sync, decorate, serviceLine };
})();
