// app-updates.js — the Updates view and its tab count: what each available update asks of the reader. Attached as App.updates (ADR-0035).
App.updates = (function () {
  const S = App.state;
  const { updatesFor } = App.resolve;
  const view = document.getElementById('updates-view');
  const tab = document.querySelector('#view-toggle [data-view="updates"]');
  const FMT = Object.freeze({ ago: formatTime });
  let openKey = '';
  let shown = '';

  function hostData() {
    const hosts = buildHostList(S.peersSnap, S.selfHost);
    const rosters = { [S.selfHost]: S.rosterSnap };
    ((S.peersSnap && S.peersSnap.peers) || []).forEach(function (p) {
      rosters[p.name] = (p.state && p.state.stacks && p.state.stacks.roster) || [];
    });
    const perHost = hosts.map(function (h) {
      return {
        host: h.name,
        self: h.self,
        reachable: !nowHostLost(h),
        updates: updatesFor(h.name),
      };
    });
    return { perHost, rosters };
  }

  function setCount(n) {
    const { pill, label } = tabUpdates(n);
    tab.setAttribute('aria-label', label);
    let badge = tab.querySelector('.tab-need');
    if (!pill) {
      if (badge) badge.remove();
      return;
    }
    if (!badge) {
      badge = document.createElement('span');
      badge.className = 'tab-need';
      badge.dataset.testid = 'tab-updates';
      badge.dataset.tone = 'queued';
      tab.querySelector('.vt-icobox').appendChild(badge);
    }
    badge.textContent = pill;
  }

  function pageHTML(model, perHost) {
    const colors = assignHostColors(
      perHost.map(function (h) {
        return h.host;
      }),
    );
    const groups = model.groups.map(function (g) {
      return updateGroupHTML(g, {
        multiHost: perHost.length > 1,
        hostSlot: (host) => colors[host],
        isOpen: (e) => updateKey(e.host, e.stack, e.service, g.key) === openKey,
      });
    });
    const lost = perHost
      .filter(function (h) {
        return !h.reachable;
      })
      .map(function (h) {
        return `<p class="up-lost">${escapeHtml(h.host)} is not reachable; its updates are not shown.</p>`;
      });
    return updateHeadHTML(model) + groups.join('') + lost.join('');
  }

  const needsControl = (el) =>
    (el.dataset.needsOpen && 'needs-open') || (el.dataset.needsRun && 'needs-run') || '';

  // What a re-render finds the focused control by.
  function focusKey(el) {
    const entry = el.closest('.up-entry');
    const group = el.closest('.up-group');
    return [
      group && group.dataset.group,
      entry && entry.dataset.host,
      entry && entry.dataset.stack,
      entry && entry.dataset.service,
      // An entry line's text moves with its versions, a needs button's with the state.
      el.classList.contains('up-line') ? '' : needsControl(el) || el.textContent,
    ].join('\n');
  }

  function write(page, model) {
    const next = document.createElement('template');
    next.innerHTML = page;
    if (model) App.needs.decorate(next.content, model);
    const html = next.innerHTML;
    // A rewrite of an unchanged page would drop a click that spans it.
    if (shown === html) return;
    shown = html;
    const focused = view.contains(document.activeElement) ? focusKey(document.activeElement) : '';
    view.innerHTML = html;
    if (!focused) return;
    const again = Array.from(view.querySelectorAll('button, a')).find(function (el) {
      return focusKey(el) === focused;
    });
    if (again) again.focus({ preventScroll: true });
  }

  function currentModel(data) {
    return updatesModel(data.perHost, data.rosters, Date.now(), FMT);
  }

  // Runs on every snapshot: the tab's count follows on all views.
  function render() {
    const onView = App.chrome.activeView() === 'updates';
    if (!S.rosterKnown) {
      if (onView) write(App.stream.offlineNoticeShown() ? '' : nowLoadingHTML());
      return;
    }
    const data = hostData();
    const model = currentModel(data);
    setCount(updatesCount(model));
    if (onView) write(pageHTML(model, data.perHost), model);
  }

  // The stack page's way in: that stack's first entry, opened.
  function openStack(stack, host) {
    openKey = firstUpdateKey(currentModel(hostData()), host || S.selfHost, stack);
    App.chrome.switchView('updates');
    const line = view.querySelector('.up-line[aria-expanded="true"]');
    if (!line) return;
    line.focus({ preventScroll: true });
    line.scrollIntoView({ block: 'center' });
  }

  function copyTag(tag) {
    // Absent on plain http:// other than localhost.
    const written = navigator.clipboard
      ? navigator.clipboard.writeText(tag)
      : Promise.reject(new Error('no clipboard'));
    written.then(
      () => App.chrome.toast(`Copied: ${tag}`),
      () => App.chrome.toast(`Could not copy. The tag is ${tag}.`),
    );
  }

  function toggle(line) {
    const entry = line.closest('.up-entry');
    const key = updateKey(
      entry.dataset.host,
      entry.dataset.stack,
      entry.dataset.service,
      line.closest('.up-group').dataset.group,
    );
    openKey = openKey === key ? '' : key;
    render();
  }

  function onClick(e) {
    const copy = e.target.closest('[data-copy]');
    if (copy) return copyTag(copy.dataset.copy);
    const open = e.target.closest('[data-action="open-stack"]');
    if (open) {
      const { stack, host } = open.dataset;
      return App.roster.openStack({ stack, host: host === S.selfHost ? '' : host, tab: '' });
    }
    const line = e.target.closest('.up-line');
    if (line) toggle(line);
  }

  function init() {
    view.addEventListener('click', onClick);
  }

  return { init, render, openStack };
})();
