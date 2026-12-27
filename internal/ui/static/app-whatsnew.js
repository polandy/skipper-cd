// What's new: the line shown once after an update and the list behind it (docs/dev/whatsnew-spec.md). Attached as App.whatsnew.
/* global App, document, fetch, store, whatsNewView */
App.whatsnew = (function () {
  const SEEN_KEY = 'whatsNewSeen';
  const root = document.documentElement;
  const strip = document.getElementById('whatsnew-notice');
  const openBtn = document.getElementById('whatsnew-open');
  const moreBtn = document.getElementById('more-btn');
  const dialog = document.getElementById('whatsnew-dialog');
  const title = document.getElementById('whatsnew-title');
  const body = document.getElementById('whatsnew-body');

  let due = false; // the line is not yet closed or read
  let all = false; // the open dialog shows the full list
  let answer = null;
  let announced = false;
  let underEscape = false; // nothing lay over the line when Escape went down

  function load() {
    return fetch('/api/whatsnew?seen=' + encodeURIComponent(store.get(SEEN_KEY) || ''))
      .then(function (r) {
        if (!r.ok) throw new Error('HTTP ' + r.status);
        return r.json();
      })
      .then(function (a) {
        answer = a;
        if (!a.releases.length && a.seen) store.set(SEEN_KEY, a.seen);
      });
  }

  function markSeen() {
    if (!due) return;
    due = false;
    store.set(SEEN_KEY, root.dataset.version);
    App.chrome.setNoticeDue('whatsnew', false);
  }

  function closeStrip() {
    const focused = strip.contains(document.activeElement);
    markSeen();
    if (focused) moreBtn.focus({ preventScroll: true });
  }

  function paint() {
    const view = whatsNewView(answer, all);
    title.textContent = view.title;
    document.getElementById('whatsnew-sub').textContent = view.sub;
    body.innerHTML = view.html;
    body.scrollTop = 0;
    title.focus({ preventScroll: true });
    if (answer) markSeen();
  }

  function loadList() {
    load()
      .then(function () {
        if (dialog.open) paint();
      })
      .catch(function () {
        body.replaceChildren(
          App.panels.createLoadError(
            'Couldn’t load what’s new.',
            function () {
              title.focus({ preventScroll: true }); // the busy button drops focus
              loadList();
            },
            { label: 'Try again', quiet: true },
          ),
        );
      });
  }

  function open(everything) {
    App.chrome.closeOtherSurfaces(dialog);
    all = everything;
    dialog.showModal();
    paint();
    if (!answer) loadList();
  }

  function init() {
    due = root.hasAttribute('data-whatsnew-due');
    App.chrome.onNoticeShow('whatsnew', function () {
      if (announced) return;
      App.chrome.announceWhenReady(function () {
        if (strip.hidden) return '';
        announced = true;
        return strip.querySelector('.notice-text').textContent;
      });
    });
    App.chrome.setNoticeDue('whatsnew', due);
    root.removeAttribute('data-whatsnew-due'); // from here on the notice bar decides

    openBtn.addEventListener('click', () => open(false));
    document.getElementById('whatsnew-close').addEventListener('click', closeStrip);
    document.getElementById('whatsnew-btn').addEventListener('click', () => open(true));
    body.addEventListener('click', function (e) {
      if (!e.target.closest('[data-whatsnew-all]')) return;
      all = true;
      paint();
    });
    // As the confirm dialog: the document's key handlers must not see keys typed here.
    dialog.addEventListener('keydown', (e) => e.stopPropagation());
    dialog.addEventListener('click', function (e) {
      // The content fills the dialog, so a click on the element itself is the backdrop.
      if (e.target === dialog) dialog.close();
    });
    for (const id of ['whatsnew-x', 'whatsnew-done']) {
      document.getElementById(id).addEventListener('click', () => dialog.close());
    }
    dialog.addEventListener('close', function () {
      (strip.hidden ? moreBtn : openBtn).focus({ preventScroll: true });
    });
    // Captured first: by the time escape() runs, the key has already closed what lay on top.
    document.addEventListener(
      'keydown',
      function (e) {
        if (e.key !== 'Escape') return;
        underEscape =
          !App.chrome.surfaceOpen() && !App.panels.appLinkPopoverOpen() && onTop();
      },
      true,
    );

    const settled = () => root.setAttribute('data-whatsnew-ready', '1');
    if (!root.dataset.version || store.get(SEEN_KEY) === root.dataset.version) return settled();
    load()
      .catch((err) => App.chrome.uiNote('warn', 'what’s new did not load:', err))
      .then(settled);
  }

  function onTop() {
    const box = strip.getBoundingClientRect();
    const hit = document.elementFromPoint(box.left + box.width / 2, box.top + box.height / 2);
    return !strip.hidden && strip.contains(hit);
  }

  // The last taker of Escape: a field being typed in and whatever lies over the line come first.
  function escape(e) {
    if (!underEscape || e.defaultPrevented || e.target.closest('input, select, textarea')) return;
    closeStrip();
  }

  return { init, escape };
})();
