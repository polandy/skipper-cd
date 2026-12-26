// app-now.js — the Now page: the headline, the stacks that need a look, and the hosts card. Attached as App.now (ADR-0035).
App.now = (function () {
  const S = App.state;
  const view = document.getElementById('now-view');
  const FMT = Object.freeze({
    clock: clockTime,
    seen: (ms) => seenTime(ms, Date.now()),
    ago: formatTime,
  });
  let shown = '';

  function currentModel(onNow) {
    const deploying = S.rosterSnap
      .map(function (e) {
        return e.name;
      })
      .concat(PSEUDO_STACKS)
      .some(App.deploys.isDeploying);
    return nowModel(
      App.roster.modelRows(),
      S.orphansSnap,
      buildHostList(S.peersSnap, S.selfHost),
      { connected: App.stream.isOpen(), asOfMs: S.lastStreamAt, deploying: deploying },
      FMT,
      nowFailures(S.selfHost, S.failingSnap, S.peersSnap),
      onNow ? App.deploys.latestPushes() : [],
    );
  }

  function pageHTML(model) {
    const hosts = model.hostsCard.lines.length;
    const card = nowHostsCardHTML(model.hostsCard);
    if (model.empty) return nowEmptyHTML() + (hosts > 1 ? card : '');
    const groups = model.groups.map(function (g) {
      return nowGroupHTML(g, hosts > 1);
    });
    const latest = nowLatestPushHTML(model.latestPush, S.absoluteTime);
    return nowHeadHTML(model) + latest + groups.join('') + card;
  }

  // What a re-render finds the focused control by.
  function focusKey(el) {
    return [el.dataset.testid, el.dataset.kind, el.dataset.host, el.dataset.stack].join('\n');
  }

  function write(html, iconKey) {
    // A rewrite of an unchanged page would drop a click that spans it.
    if (shown === html + iconKey) return;
    shown = html + iconKey;
    const focused = view.contains(document.activeElement) ? focusKey(document.activeElement) : '';
    view.innerHTML = html;
    view.querySelectorAll('.now-entry').forEach(function (entry) {
      App.panels.populateIcon(entry.querySelector('.stack-icon'), entry.dataset.stack);
    });
    if (!focused) return;
    const again = Array.from(view.querySelectorAll('button')).find(function (b) {
      return focusKey(b) === focused;
    });
    if (again) again.focus({ preventScroll: true });
  }

  // Runs on every update: the Now tab's count follows on all views.
  function render() {
    const onNow = App.chrome.activeView() === 'now';
    // Before the first snapshot there is nothing to compute; the load error speaks for itself.
    if (!S.rosterKnown) {
      if (onNow) write(App.stream.offlineNoticeShown() ? '' : nowLoadingHTML(), '');
      return;
    }
    const model = currentModel(onNow);
    const need = model.groups.find((g) => g.key === 'need');
    App.chrome.setNeedCount(need ? need.entries.length : 0);
    if (!onNow) return;
    const icons = S.rosterSnap.map(function (e) {
      return e.icon || '';
    });
    write(pageHTML(model), icons.join());
  }

  function onClick(e) {
    if (e.target.closest('[data-testid="now-open-stacks"]')) {
      App.chrome.switchView('stacks');
      return;
    }
    const latest = e.target.closest('[data-testid="now-latest-push"]');
    if (latest) {
      App.deploys.showPush(latest.dataset.push);
      return;
    }
    const entry = e.target.closest('.now-entry');
    if (!entry) return;
    if (entry.dataset.kind === 'orphan') {
      App.roster.revealOrphans();
      return;
    }
    const host = entry.dataset.host === S.selfHost ? '' : entry.dataset.host;
    if (entry.dataset.kind === 'failure') {
      App.chrome.jumpToStack('deploys', entry.dataset.stack, host);
      return;
    }
    App.roster.openStack({ host: host, stack: entry.dataset.stack, tab: '' });
  }

  function init() {
    view.addEventListener('click', onClick);
  }

  return { init, render };
})();
