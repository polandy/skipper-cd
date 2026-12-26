// Plain scripts share state via one App namespace, not module scope (ADR-0035).

window.App = {
  state: {
    absoluteTime: store.get('timeMode') === 'absolute',

    autosyncSnap: null, // GET /api/autosync shape
    autosyncVersion: null, // version of the applied snapshot
    queueSnap: { count: 0, pending: [] }, // GET /api/queue shape
    queueByStack: {}, // stack name -> pending item
    queueKnown: false, // the first queue snapshot arrived

    // Stacks that deploy after the current one, in deploy order.
    upcomingSnap: [],

    // stack name -> { status, services } (ADR-0027).
    healthSnap: {},

    // stack -> service -> phases (newest first, <= 10); empty when the watchdog is off (ADR-0031).
    healthwatchSnap: {},

    // Inventory of every declared stack, not an event log (docs/dev/stack-roster-spec.md).
    rosterSnap: [],
    failingSnap: [], // phases and excluded stacks that fail now, this host's
    rosterKnown: false, // the first stacks snapshot arrived; icon requests wait for it
    lastStreamAt: 0, // epoch ms of the last event stream message

    // {stacks, checked_at} (ADR-0054), or null while the check is disabled or has not run.
    updatesSnap: null,

    // {stacks, model} of update_notes, or null without a record and a model.
    updateNotes: null,

    // Forge browse URL or ''; local set only, a peer's SHAs use that peer's own (may be another forge).
    repoWebURL: '',

    // stack name -> hostnames (docs/dev/traefik-app-links-spec.md).
    appLinksSnap: {},

    // Compose projects the discovered set no longer accounts for (ADR-0036).
    orphansSnap: [],
    orphansDetected: false, // false while the server sends null instead of a list

    // Currently-executing deploy hook, {} when none (ADR-0038).
    hookRunSnap: {},

    // Service a rollout is cutting over, {} when none (ADR-0040).
    rolloutRunSnap: {},

    // {self, peers:[{name,url,reachable,stale,last_seen,state,deploys}]}; null hides the multi-host surface (ADR-0048).
    peersSnap: null,
    // The primary's own host label, the identity every local row is tagged with.
    selfHost: '',
  },
};

// Per-host resolvers: self reads the live snapshot, a peer its fanned-in state (ADR-0048).
(function () {
  const S = App.state;

  function healthMapFor(host) {
    return resolveHealthMap(S.peersSnap, S.selfHost, host, S.healthSnap);
  }
  function healthwatchMapFor(host) {
    return resolveHealthwatchMap(S.peersSnap, S.selfHost, host, S.healthwatchSnap);
  }
  function appLinksMapFor(host) {
    return resolveAppLinksMap(S.peersSnap, S.selfHost, host, S.appLinksSnap);
  }
  function repoWebURLFor(host) {
    return resolveRepoWebURL(S.peersSnap, S.selfHost, host, S.repoWebURL);
  }
  function updatesFor(host) {
    return resolveUpdates(S.peersSnap, S.selfHost, host, S.updatesSnap);
  }
  function updateNotesFor(host) {
    const p = resolvePeerView(S.peersSnap, S.selfHost, host);
    if (!p) return S.updateNotes;
    return (p.state && p.state.stacks && p.state.stacks.update_notes) || null;
  }
  function stackUpdatesFor(stack, host) {
    const u = updatesFor(host);
    return (u && u.stacks && u.stacks[stack]) || null;
  }
  function stackHealthFor(stack, host) {
    return healthMapFor(host)[stack];
  }

  App.resolve = {
    healthMapFor,
    healthwatchMapFor,
    appLinksMapFor,
    repoWebURLFor,
    updatesFor,
    updateNotesFor,
    stackUpdatesFor,
    stackHealthFor,
  };
})();
