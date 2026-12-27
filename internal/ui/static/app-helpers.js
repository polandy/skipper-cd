// Pure, DOM-free helpers: a plain <script> in the browser, require()'d under `node --test` (ADR-0035). No DOM, no module state.

function formatDuration(ms) {
  if (!ms || ms <= 0) return '—';
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return m + 'm ' + rem + 's';
}

function formatTime(ts) {
  const d = new Date(ts);
  const now = new Date();
  const diffS = Math.floor((now - d) / 1000);
  if (diffS < 5) return 'just now';
  if (diffS < 60) return diffS + 's ago';
  if (diffS < 3600) return Math.floor(diffS / 60) + 'm ago';
  if (diffS < 86400) return Math.floor(diffS / 3600) + 'h ago';
  return Math.floor(diffS / 86400) + 'd ago';
}

function fullTime(ts) {
  return new Date(ts).toLocaleString();
}

// timeLabelPair: the chosen time rendering as text, the other as its title.
function timeLabelPair(ts, absolute) {
  if (!ts) return { text: '', title: '' };
  const rel = formatTime(ts);
  const abs = fullTime(ts);
  return absolute ? { text: abs, title: rel } : { text: rel, title: abs };
}

// The Autosync row's state in More; empty before the first snapshot. Paused means the global switch is off.
function autosyncRowState(snap, waiting) {
  if (!snap) return '';
  const state = snap.global ? 'On' : 'Paused';
  return waiting > 0 ? `${state} · ${waiting} waiting` : state;
}

// The appearance row names the scheme it switches to, and the one in use.
function appearanceRow(light) {
  return light
    ? { label: 'Dark appearance', state: 'Now: light' }
    : { label: 'Light appearance', state: 'Now: dark' };
}

// The Exact times row's example; ts is the newest deploy of this host, empty without one.
function exactTimesState(absolute, ts) {
  const state = absolute ? 'On' : 'Off';
  return ts ? `${state}: ${timeLabelPair(ts, absolute).text}` : state;
}

// Only for a real past deploy, never while one is in flight or for a parked stack.
function rosterLastDeploy(entry, deploying) {
  const shown = !entry.disabled && !deploying && !!entry.last_status;
  return {
    at: shown ? entry.last_at || '' : '',
    commit: shown ? entry.last_commit || '' : '',
  };
}

// events.Status in internal/events; compare against it, never a bare string.
const STATUS = Object.freeze({
  DEPLOYING: 'deploying',
  SUCCESS: 'success',
  FAILED: 'failed',
  SKIPPED: 'skipped',
  ROLLED_BACK: 'rolled_back',
  ROLLED_BACK_UNHEALTHY: 'rolled_back_unhealthy',
  QUEUED: 'queued',
  HEALED: 'healed',
  HEAL_EXHAUSTED: 'heal_exhausted',
  BLOCKED: 'blocked',
  HELD: 'held',
  REMOVED: 'removed',
});

const DETAIL_VIEW = Object.freeze({ deploys: 'deploys', stacks: 'stacks' });

const DETAIL_TAB = Object.freeze({
  deploy: 'deploy',
  overview: 'overview',
  push: 'push',
});

// List navigation: arrows step one row and stop at the ends, Home/End jump; -1 for any other key.
function rowKeyIndex(key, index, count) {
  if (index < 0 || index >= count) return -1;
  switch (key) {
    case 'ArrowDown':
      return Math.min(index + 1, count - 1);
    case 'ArrowUp':
      return Math.max(index - 1, 0);
    case 'Home':
      return 0;
    case 'End':
      return count - 1;
    default:
      return -1;
  }
}

// ARIA tabs pattern: arrows wrap, Home/End jump; -1 for a non-tab-strip key.
function tabKeyIndex(key, index, count) {
  if (index < 0 || index >= count) return -1;
  switch (key) {
    case 'ArrowRight':
      return (index + 1) % count;
    case 'ArrowLeft':
      return (index - 1 + count) % count;
    case 'Home':
      return 0;
    case 'End':
      return count - 1;
    default:
      return -1;
  }
}

function detailSelection(view, row, tab) {
  return {
    view: view,
    host: row.host || '',
    stack: row.stack || '',
    eventId: row.eventId || '',
    tab: tab,
  };
}

// How the selection finds its row again after the view rebuilt it.
function detailMatchesRow(sel, row) {
  return (
    !!sel &&
    sel.stack === (row.stack || '') &&
    sel.host === (row.host || '') &&
    sel.eventId === (row.eventId || '')
  );
}

function stackDeepLink(link) {
  let h = '#' + DETAIL_VIEW.stacks + '/';
  if (link.host) h += encodeURIComponent(link.host) + '/';
  h += encodeURIComponent(link.stack);
  const query = [];
  if (link.tab) query.push('tab=' + encodeURIComponent(link.tab));
  if (link.diff) query.push('diff=1');
  return query.length ? h + '?' + query.join('&') : h;
}

// Links written before Setup took over these tabs still open it.
const RETIRED_TABS = Object.freeze(['triggers', 'hooks', 'rollout']);

function currentTab(tab) {
  return RETIRED_TABS.indexOf(tab) === -1 ? tab : STACK_TAB.setup;
}

function parseStackDeepLink(hash) {
  const full = hash || '';
  // `diff=1` is the open difference view; it is always the last parameter.
  const diff = /[?&]diff=1$/.test(full);
  const rest = diff ? full.slice(0, -'?diff=1'.length) : full;
  const m = /^#stacks\/([^/?]+)(?:\/([^/?]+))?(?:\?tab=([^&]+))?$/.exec(rest);
  if (!m) return null;
  try {
    const a = decodeURIComponent(m[1]);
    const b = m[2] === undefined ? '' : decodeURIComponent(m[2]);
    const link = {
      host: b ? a : '',
      stack: b || a,
      tab: m[3] ? currentTab(decodeURIComponent(m[3])) : '',
    };
    if (diff) link.diff = true;
    return link;
  } catch {
    return null; // a malformed %-escape
  }
}

function classifyDiffLine(line) {
  if (
    line.startsWith('+++') ||
    line.startsWith('---') ||
    line.startsWith('diff ') ||
    line.startsWith('index ')
  )
    return 'diff-meta';
  if (line.startsWith('@@')) return 'diff-hunk';
  if (line.startsWith('+')) return 'diff-add';
  if (line.startsWith('-')) return 'diff-del';
  return '';
}

function shortSHA(sha) {
  return (sha || '').slice(0, 7);
}

// Shorter queries are name searches only.
const MIN_COMMIT_QUERY = 4;

function deployMatchesQuery(stack, commit, q) {
  const needle = q.toLowerCase();
  if (stack.toLowerCase().includes(needle)) return true;
  return (
    needle.length >= MIN_COMMIT_QUERY &&
    /^[0-9a-f]+$/.test(needle) &&
    (commit || '').startsWith(needle)
  );
}

const COMMIT_PATH = '/commit/';

// The scheme check keeps a hostile base ('javascript:…') out of an href; '' renders the SHA as plain text.
function commitURL(base, sha) {
  const b = (base || '').replace(/\/+$/, '');
  if (!b || !sha) return '';
  if (!/^https?:\/\//i.test(b)) return '';
  return b + COMMIT_PATH + sha;
}

// Only an http(s) URL may reach an href; anything else ('javascript:…') yields ''.
function httpURL(url) {
  return /^https?:\/\//i.test(url || '') ? url : '';
}

// The tag follows the last ':' after the last '/' (an earlier ':' is a registry host:port).
function parseImageRef(ref) {
  const r = ref || '';
  let rest = r;
  let digest = '';
  const at = r.indexOf('@');
  if (at !== -1) {
    digest = r.slice(at + 1).replace(/^sha256:/, '');
    rest = r.slice(0, at);
  }
  let tag = '';
  const colon = rest.lastIndexOf(':');
  if (colon > rest.lastIndexOf('/')) tag = rest.slice(colon + 1);
  return { tag: tag, digest: digest };
}

// Tag, else short digest, else the reference unchanged.
function shortImageTag(ref) {
  if (!ref) return '';
  const { tag, digest } = parseImageRef(ref);
  if (tag) return tag;
  if (digest) return digest.slice(0, 8);
  return ref;
}

function imageRepoName(ref) {
  const repo = (ref || '').split('@')[0];
  const slash = repo.lastIndexOf('/');
  const base = slash === -1 ? repo : repo.slice(slash + 1);
  const colon = base.lastIndexOf(':');
  return colon === -1 ? base : base.slice(0, colon);
}

// The lead service is the one whose name or image repo mentions the stack name, shortest first; no match gives service '' and only the count.
// A service with an update (ADR-0054) outranks the lead, so the Has update chip count matches the rows.
function rosterVersion(stack, services, updates) {
  const all = (services || []).filter(function (s) {
    return s && s.name;
  });
  if (
    !all.some(function (s) {
      return s.image;
    })
  ) {
    return null;
  }
  const pick = updatedService(all, updates) || leadService(stack, all);
  return {
    service: pick ? pick.name : '',
    image: pick ? pick.image : '',
    more: all.length - (pick ? 1 : 0),
  };
}

// updateFacts splits an update into the applicable tag and the major beyond it; an older peer sends latest without a level.
function updateFacts(upd) {
  const u = upd || {};
  if (!u.level) return { near: u.latest || '', level: '', major: '', rebuilt: !!u.rebuilt };
  return {
    near: u.in_major || '',
    level: u.in_major ? u.level : '',
    major: u.latest === u.in_major ? '' : u.latest,
    rebuilt: !!u.rebuilt,
  };
}

// The Stacks Update cell's order: patch, minor, a level-less near update, rebuild, major.
const UPDATE_RANK = Object.freeze({ patch: 0, minor: 1, near: 2, rebuilt: 3, major: 4 });

// One service's update in words; null when nothing is on offer.
function serviceUpdate(upd) {
  const { near, level, major, rebuilt } = updateFacts(upd);
  const found = [];
  if (near) {
    const rank = level ? UPDATE_RANK[level] : UPDATE_RANK.near;
    found.push({ rank: rank, level: level, text: level ? level + ' ' + near : near });
  } else if (rebuilt) {
    found.push({ rank: UPDATE_RANK.rebuilt, level: 'rebuilt', text: 'rebuilt' });
  }
  if (major) found.push({ rank: UPDATE_RANK.major, level: 'major', text: 'major ' + major });
  if (!found.length) return null;
  const all = found.map(function (f) {
    return f.text;
  });
  return Object.assign({}, found[0], { all: all.join(', ') });
}

// Services with an update: nearest first, then by name.
function rankedUpdates(updates) {
  return Object.keys(updates || {})
    .map(function (name) {
      const u = serviceUpdate(updates[name]);
      return u && Object.assign({ service: name }, u);
    })
    .filter(Boolean)
    .sort(function (a, b) {
      return a.rank - b.rank || a.service.localeCompare(b.service);
    });
}

// The update a stack's row names; title lists every service with its update. null without one.
function stackUpdate(updates) {
  const ranked = rankedUpdates(updates);
  if (!ranked.length) return null;
  const title = ranked
    .slice()
    .sort(function (a, b) {
      return a.service.localeCompare(b.service);
    })
    .map(function (u) {
      return u.service + ': ' + u.all;
    });
  const top = ranked[0];
  return { service: top.service, level: top.level, text: top.text, title: title.join('\n') };
}

// The service the Update cell names, so the Version cell beside it speaks of the same one; null when none runs an image.
function updatedService(services, updates) {
  let found = null;
  rankedUpdates(updates).some(function (u) {
    found = services.find(function (s) {
      return s.name === u.service && s.image;
    });
    return !!found;
  });
  return found || null;
}

function leadService(stack, services) {
  const key = (stack || '').toLowerCase();
  const named = services.filter(function (s) {
    return s.image;
  });
  if (!key || !named.length) return null;
  const exact = named.filter(function (s) {
    return s.name.toLowerCase() === key;
  });
  if (exact.length) return exact[0];
  const mentions = named.filter(function (s) {
    return (
      s.name.toLowerCase().indexOf(key) !== -1 ||
      imageRepoName(s.image).toLowerCase().indexOf(key) !== -1
    );
  });
  if (mentions.length) {
    // Shortest name wins, then alphabetical; `compose ps` order would crown `database` for immich.
    return mentions.slice().sort(function (a, b) {
      return a.name.length - b.name.length || a.name.localeCompare(b.name);
    })[0];
  }
  return named.length === 1 ? named[0] : null;
}

// A same-tag rebuild returns the shared tag as `tag` context, since the digests alone would hide that the tag matches.
// Returns { from, to, tag }.
function imageDelta(oldRef, newRef) {
  const a = parseImageRef(oldRef);
  const b = parseImageRef(newRef);
  if (a.tag && b.tag && a.tag !== b.tag) return { from: a.tag, to: b.tag, tag: '' };
  if (a.digest !== b.digest && (a.digest || b.digest)) {
    return {
      from: a.digest.slice(0, 8) || shortImageTag(oldRef),
      to: b.digest.slice(0, 8) || shortImageTag(newRef),
      tag: a.tag === b.tag ? a.tag : '',
    };
  }
  return { from: shortImageTag(oldRef), to: shortImageTag(newRef), tag: '' };
}

function statusText(status) {
  if (status === STATUS.ROLLED_BACK) return 'rolled back';
  if (status === STATUS.ROLLED_BACK_UNHEALTHY) return 'rolled back · unhealthy';
  if (status === STATUS.HEAL_EXHAUSTED) return 'self-heal failed';
  return status || '';
}

// The Retry button and its progress form.
const RETRY_LABEL = 'Retry once…';
const RETRY_BUSY_LABEL = 'Retrying…';

// What a failure does, by the roster entry's rollback policy; again is ' again' for a retry.
const ROLLBACK_POINTS = Object.freeze({
  always: (again) =>
    `If it fails${again}, skipper puts the old version back and holds the change${again}.`,
  never: (again) =>
    `If it fails${again}, the new version stays running. skipper does not roll this stack back.`,
  patch_only: (again) =>
    `If it fails${again}, skipper puts the old version back only if the change is a patch update; otherwise the new version stays running. Either way the change is held${again}.`,
});

function rollbackPoint(rollback, again) {
  return Object.prototype.hasOwnProperty.call(ROLLBACK_POINTS, rollback)
    ? ROLLBACK_POINTS[rollback](again)
    : '';
}

// A change that failed before it started backs off and holds without a rollback (ADR-0064).
const RETRY_PRE_START_POINT =
  'If it fails before it starts again, nothing changes; after the third failed attempt the change is held.';

function preDeployPoint(hooks) {
  const pre = (hooks && hooks.pre_deploy) || [];
  const more = pre.length > 1 ? ' and ' + (pre.length - 1) + ' more' : '';
  return pre.length
    ? 'Before the deploy this runs: ' + pre[0] + more
    : 'Nothing runs before the deploy: this stack has no pre_deploy hook, so no backup is taken.';
}

// What a deploy of this roster entry runs first and does on a failure.
function deployPoints(entry) {
  const points = [preDeployPoint(entry.hooks)];
  const failure =
    entry.held && entry.held.attempts
      ? RETRY_PRE_START_POINT
      : rollbackPoint(entry.rollback, ' again');
  if (failure) points.push(failure);
  return points;
}

const NO_UNDO_POINT = 'It cannot be undone from here. To go back, revert the commit in Git.';

const SOME_STAY = 'some changes stay until their container is recreated.';
// What a deploy does to the host changes, by how many of them it cannot put back (`stays`).
const PUT_BACK = Object.freeze({
  none: {
    cost: 'The next deploy of this stack puts the deployed version back without asking.',
    todo: 'To keep the change, put it into Git. To drop it, do nothing',
    off: 'the next deploy of this stack puts the deployed version back.',
    both: 'Applying the change also puts back what was changed on the host.',
    point: 'It also replaces what was changed on the host.',
  },
  some: {
    cost:
      'The next deploy of this stack puts the deployed version back without asking, but ' +
      SOME_STAY,
    todo: 'To keep the changes, put them into Git. To drop them, recreate their containers on the host',
    off: 'the next deploy of this stack puts the deployed version back, but ' + SOME_STAY,
    both: 'Applying the change also puts back what was changed on the host, but ' + SOME_STAY,
    point: 'It also replaces what was changed on the host; ' + SOME_STAY,
  },
  one: {
    cost: 'A deploy of this stack does not necessarily put it back: it stays until the container is recreated.',
    todo: 'To keep the change, put it into Git. To drop it, recreate the container on the host',
    off: 'a deploy of this stack does not necessarily put it back: it stays until the container is recreated.',
    both: 'Applying the change does not necessarily put back what was changed on the host: it stays until the container is recreated.',
    point: '',
  },
  all: {
    cost: 'A deploy of this stack does not necessarily put them back: they stay until their container is recreated.',
    todo: 'To keep the changes, put them into Git. To drop them, recreate their containers on the host',
    off: 'a deploy of this stack does not necessarily put them back: they stay until their container is recreated.',
    both: 'Applying the change does not necessarily put back what was changed on the host: those changes stay until their container is recreated.',
    point: '',
  },
});

function putBack(entry) {
  const items = entry.deviation.items;
  const staying = items.filter((i) => i.stays).length;
  if (!staying) return PUT_BACK.none;
  if (staying < items.length) return PUT_BACK.some;
  return PUT_BACK[staying === 1 ? 'one' : 'all'];
}

function hostChangePoints(entry) {
  const point = hasDeviation(entry) && putBack(entry).point;
  return point ? [point] : [];
}

// `nginx:1.27` → `1.27`; full refs when the tags alone would not tell the two apart.
function imageChangeText(change) {
  let from = shortImageTag(change.old);
  let to = shortImageTag(change.new);
  if (from === to) [from, to] = [change.old, change.new];
  return change.service + ' ' + (from || 'none') + ' → ' + (to || 'none');
}

function waitingChangeLead(entry) {
  const change = entry && entry.pending_change;
  const parts = [];
  const { commit, image_changes: images = [] } = change || {};
  if (commit) parts.push('commit ' + shortSHA(commit));
  if (images.length) parts.push(imageChangeText(images[0]));
  const named = parts.length ? ' (' + parts.join(', ') + ')' : '';
  return 'Its waiting change' + named + ' deploys at once.';
}

// The tags a waiting change moves, for the release-notes line of a question; absent without one.
function waitingBumps(stack, entry) {
  const images = (entry && entry.pending_change && entry.pending_change.image_changes) || [];
  const changes = images
    .map((c) => ({
      service: c.service,
      running: shortImageTag(c.old),
      target: shortImageTag(c.new),
    }))
    .filter((c) => c.running && c.target && c.running !== c.target);
  return changes.length ? { bumps: { stack, changes } } : {};
}

// The question asked before a retry; host is '' on a single-host instance.
function retryConfirm(entry, host) {
  const stack = entry.name;
  const commit = entry.held && entry.held.commit;
  const what = commit ? 'commit ' + commit.slice(0, 7) + ' to ' + stack : stack;
  return {
    title: 'Retry ' + stack + ' once?',
    lead: 'skipper deploys ' + what + onHost(host) + ' again, exactly as it is in Git.',
    points: [...deployPoints(entry), ...hostChangePoints(entry), NO_UNDO_POINT],
    okLabel: 'Retry once',
    ...waitingBumps(stack, entry),
  };
}

// Asked before a stack with a waiting change resumes; entry is its roster entry, if known.
function resumeStackConfirm(entry, pending) {
  return {
    title: 'Resume ' + pending.stack + '?',
    lead: waitingChangeLead(entry),
    points: [...(entry ? [...deployPoints(entry), ...hostChangePoints(entry)] : []), NO_UNDO_POINT],
    okLabel: 'Resume and deploy',
    ...waitingBumps(pending.stack, entry),
  };
}

// The host named in the autosync texts is '' on a single-host instance.
function onHost(host) {
  return host ? ' on ' + host : '';
}

// Stacks that deploy while global autosync is off: a session override wins over the config.
function ownOnCount(snap) {
  return ((snap && snap.stacks) || []).filter(function (s) {
    return s.overridden ? s.effective : s.config === true;
  }).length;
}

// The `stacks` state can name a change before `queue` does; a held or blocked one does not deploy on resume.
function waitingChanges(queued, roster) {
  const items = [...(queued || [])];
  const known = new Set(items.map((it) => it.stack));
  for (const entry of roster || []) {
    const kind = entry.pending_change && entry.pending_change.kind;
    if ((kind === 'paused' || kind === 'waiting') && !known.has(entry.name)) {
      items.push({ stack: entry.name });
    }
  }
  return items;
}

// The waiting stacks a global resume deploys; the queue's reason can be stale, so the snapshot decides.
function waitingForGlobal(pending, stacks) {
  const ownOff = new Set(
    (stacks || [])
      .filter(function (s) {
        return s.overridden ? !s.effective : s.config === false;
      })
      .map(function (s) {
        return s.name;
      }),
  );
  return (pending || [])
    .map(function (it) {
      return it.stack;
    })
    .filter(function (name) {
      return !ownOff.has(name);
    });
}

function pauseAllConfirm(host, own) {
  return {
    title: 'Pause all deploys' + onHost(host) + '?',
    lead: 'Autosync goes off for every stack' + onHost(host) + '.',
    points: [
      own > 0
        ? 'Pushes are still received and collected. Only stacks that are switched on by themselves (' +
          own +
          ') still deploy.'
        : 'Pushes are still received and collected, but nothing deploys.',
      'A deploy that is running right now still finishes.',
      'A banner stays on every page until you resume. The pause ends by itself when skipper restarts.',
    ],
    okLabel: 'Pause all',
  };
}

const RESUME_NAMES_MAX = 5;

function resumeAllConfirm(host, pendingStacks) {
  const n = pendingStacks.length;
  const rest = n - RESUME_NAMES_MAX;
  const names =
    pendingStacks.slice(0, RESUME_NAMES_MAX).join(', ') +
    (rest > 0 ? ' and ' + rest + ' more' : '');
  const what = n === 1 ? '1 waiting change deploys' : n + ' waiting changes deploy';
  return {
    title: 'Resume all deploys' + onHost(host) + '?',
    lead: 'Autosync goes on again for every stack that is not paused by itself.',
    points: [what + ' at once: ' + names + '.', NO_UNDO_POINT],
    okLabel: 'Resume and deploy',
  };
}

// '' while global autosync is on or no snapshot has arrived.
function pauseBannerText(snap, host) {
  if (!snap || snap.global) return '';
  const fromConfig = snap.global_config === false && !snap.global_overridden;
  const state = fromConfig ? 'off in the config' : 'paused';
  const what = ownOnCount(snap)
    ? 'only stacks switched on by themselves deploy'
    : 'nothing deploys';
  return `Autosync is ${state}${onHost(host)}. Pushes are collected, ${what}.`;
}

// Every empty and loading state's words, one place (P3). Main line is a sentence; loading ends in …
const EMPTY_STATES = Object.freeze({
  deploysNone: { kind: 'none', text: 'No deploys yet.', sub: 'Deploys land here as you push.' },
  deploysNoMatch: { kind: 'filtered', text: 'Nothing in this filter', action: 'Show all' },
  pushesNone: {
    kind: 'none',
    text: 'No push yet',
    sub: 'Every push to the deploy repo appears here with one answer: is it live?',
  },
  stacksNone: {
    kind: 'none',
    text: 'The list is empty',
    sub: 'Every stack skipper finds in your deploy repo appears here, on every host, healthy or not.',
  },
  stacksLoading: { kind: 'loading', text: 'Loading the state of your stacks…' },
  nowEmpty: {
    kind: 'none',
    text: 'skipper runs, but it has no stack yet',
    sub: 'It is connected and found no stack in the deploy repo. A stack is a folder with a docker-compose.yml in it.',
  },
  nowLoading: { kind: 'loading', text: 'Loading the state of your stacks…' },
  queueNone: { kind: 'none', text: 'Nothing queued.', sub: 'Resumed deploys apply immediately.' },
  runNone: { kind: 'none', text: 'Nothing deploying.' },
  historyNone: {
    kind: 'none',
    text: 'No deploys yet.',
    sub: 'Deploys of this stack are listed here.',
  },
  historyLoading: { kind: 'loading', text: 'Loading history…' },
  pushLoading: { kind: 'loading', text: 'Loading this push…' },
  pushGone: {
    kind: 'none',
    text: 'This push is no longer in the list. Older outcomes are in each stack’s History.',
  },
  servicesNone: { kind: 'none', text: 'No services reported.' },
  logLoading: { kind: 'loading', text: 'Awaiting log output…' },
  logNoMatch: { kind: 'filtered', text: 'No line matches.' },
});

// The Stacks view's state chips in their order (UI_SPEC.md "Stacks view").
const ROSTER_CHIPS = Object.freeze([
  ['all', 'All'],
  ['need', 'Needs you'],
  ['wait', 'Waiting'],
  ['ok', 'Healthy'],
  ['update', 'Has update'],
  ['changed', 'Changed on host'],
  ['idle', 'Not deployed'],
  ['stale', 'Last known'],
]);

// item is one row: its state category, compare word and whether an update waits; look counts as ok.
function rosterChipMatches(chip, item) {
  if (chip === 'all') return true;
  if (chip === 'stale' || item.cat === 'stale') return chip === item.cat;
  if (chip === 'update') return item.update;
  if (chip === 'changed') return item.compare === 'different';
  return (item.cat === 'look' ? 'ok' : item.cat) === chip;
}

function rosterChipCounts(items) {
  const counts = {};
  ROSTER_CHIPS.forEach(function (c) {
    counts[c[0]] = items.filter(function (item) {
      return rosterChipMatches(c[0], item);
    }).length;
  });
  return counts;
}

function rosterCountLine(shown, total) {
  return `Showing ${shown} of ${total} ${total === 1 ? 'stack' : 'stacks'}`;
}

// The chips the one-line row below 1000 px keeps, of the Stacks and Activity lists.
const PRIMARY_CHIPS = Object.freeze(['all', 'need', 'wait', 'problems', 'waiting']);

function isSecondaryChip(id) {
  return !PRIMARY_CHIPS.includes(id);
}

// The Filter button's label (UI_SPEC.md "Stacks view"); only Stacks has extras.
function filterButtonLabel(view, chipLabel, isSecondary, extras) {
  const base = isSecondary ? `Filter: ${chipLabel}` : 'Filter';
  return view === 'stacks' && extras > 0 ? `${base} +${extras}` : base;
}

// The Stacks view's filtered empty state; query is the typed text, '' when only a chip narrows.
function rosterNoMatch(query) {
  return {
    text: 'No stack matches.',
    sub: query
      ? `Nothing fits “${query}” in this filter. The search looks at names, images, versions and commits.`
      : 'No stack is in this state right now.',
    action: 'Show all stacks',
  };
}

// The words for a search that matches no row while no answer chip narrows.
function filterEmptyText(query) {
  return query ? 'Nothing matches “' + query + '”.' : 'Nothing matches.';
}

// The phone breakpoint; keep in step with the 700px media queries in app.css.
const PHONE_QUERY = '(max-width: 700px)';
// From here the open detail sits beside the list; keep in step with app.css.
const WIDE_QUERY = '(min-width: 1200px)';
// Below the Stacks table's width; 1000px itself belongs to the table.
const NARROW_QUERY = '(max-width: 999.98px)';

// The icon registry (K18): inner SVG content on a 24×24 grid, named <group>-<meaning>; the two worst terminal states share the warning triangle by design (T3.14).
const ICONS = Object.freeze({
  'status-success': '<path d="M5 12.5l4.5 4.5L19 7.5"/>',
  'status-failed': '<path d="M7 7l10 10M17 7L7 17"/>',
  'status-rolled_back': '<path d="M8.5 5.5 4 10l4.5 4.5"/><path d="M4 10h9a6.5 6.5 0 0 1 0 13H8"/>',
  'status-rolled_back_unhealthy':
    '<path d="M12 4.5 21 19.5H3z"/><path d="M12 10v4.5"/><path d="M12 17.4h.01"/>',
  'status-healed': '<path d="M12 6.5v11M6.5 12h11"/>',
  'status-heal_exhausted':
    '<path d="M12 4.5 21 19.5H3z"/><path d="M12 10v4.5"/><path d="M12 17.4h.01"/>',
  'status-queued': '<circle cx="12" cy="12" r="8"/><path d="M12 7.5V12l3.2 2"/>',
  'status-blocked': '<circle cx="12" cy="12" r="8"/><path d="M6.3 6.3l11.4 11.4"/>',
  'status-removed': '<circle cx="12" cy="12" r="8"/><path d="M8 12h8"/>',
  'status-held': '<circle cx="12" cy="12" r="8"/><path d="M10 9v6M14 9v6"/>',
  'action-search': '<circle cx="11" cy="11" r="7"/><path d="M21 21l-4-4"/>',
  'action-wrap':
    '<path d="M4 6h16"/><path d="M4 12h13a3 3 0 0 1 0 6h-4"/><path d="M16 15l-3 3 3 3"/><path d="M4 18h6"/>',
  'action-scroll': '<path d="M12 4v11"/><path d="M8 11l4 4 4-4"/><path d="M5 20h14"/>',
  'action-fs':
    '<path d="M8 3H5a2 2 0 0 0-2 2v3"/><path d="M16 3h3a2 2 0 0 1 2 2v3"/><path d="M8 21H5a2 2 0 0 1-2-2v-3"/><path d="M16 21h3a2 2 0 0 0 2-2v-3"/>',
  'action-filter': '<path d="M3 4h18l-7 8v6l-4 2v-8z"/>',
  'action-logs':
    '<path d="M5 6h14M5 11h14M5 16h9"/><circle cx="17" cy="16" r="1.4" fill="currentColor" stroke="none"/>',
  'action-link':
    '<path d="M14 4h6v6M10 14L20 4M18 13v6a1 1 0 01-1 1H5a1 1 0 01-1-1V6a1 1 0 011-1h6"/>',
  'action-close': '<path d="M6 6l12 12M18 6L6 18"/>',
  'action-back': '<path d="M19 12H5"/><path d="m12 19-7-7 7-7"/>',
  'action-pause': '<path d="M9 5v14M15 5v14"/>',
  'action-play': '<path d="M7 5l12 7-12 7z"/>',
  'action-jump': '<circle cx="12" cy="12" r="9"/><path d="M15.45 8.55l-2.1 4.8-4.8 2.1 2.1-4.8z"/>',
  'action-check': '<path d="M5 13l4 4L19 7"/>',
  'action-retry': '<path d="M3 12a9 9 0 1 0 3-6.7L3 8"/><path d="M3 3v5h5"/>',
  'action-chevron': '<path d="M7.2 2.4l9.6 9.6-9.6 9.6"/>',
  'meta-author': '<circle cx="12" cy="8" r="4"/><path d="M4 21a8 8 0 0 1 16 0"/>',
  'meta-time': '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>',
  'meta-commit': '<circle cx="12" cy="12" r="3.2"/><path d="M12 3v5.8M12 15.2V21"/>',
  'run-ship':
    '<path d="M4 13h16l-2 4H6z"/><rect x="7.5" y="8" width="3.5" height="4" rx="0.5" stroke-width="1.7"/><rect x="13" y="8" width="3.5" height="4" rx="0.5" stroke-width="1.7"/><path d="M3 20q2-1.6 4 0t4 0 4 0 4 0"/>',
  'notice-info': '<circle cx="12" cy="12" r="9"/><path d="M12 11v5"/><path d="M12 7.5h.01"/>',
  'notice-warn':
    '<path d="M12 8v5"/><path d="M12 16.5h.01"/><path d="M10.3 3.9 2.7 17a2 2 0 0 0 1.7 3h15.2a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z"/>',
  'notice-ok': '<circle cx="12" cy="12" r="9"/><path d="m8 12 3 3 5-6"/>',
});

// Inline <svg> in currentColor from the registry; the context sets the size through cls. '' for an unknown name.
function iconHTML(name, cls) {
  const paths = Object.prototype.hasOwnProperty.call(ICONS, name) ? ICONS[name] : '';
  if (!paths) return '';
  return (
    // eslint-disable-next-line no-restricted-syntax -- the one place an <svg is written
    '<svg' +
    (cls ? ' class="' + cls + '"' : '') +
    ' viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" ' +
    'stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    paths +
    '</svg>'
  );
}

// The badge icon of a status; '' for statuses with none (deploying keeps its spinner).
function statusIcon(status) {
  return iconHTML('status-' + status, 'badge-ico');
}

// One label per status (glossary): the audit views read the same text.
function auditStatusLabel(status) {
  return statusText(status);
}

function auditCountText(n) {
  if (!n) return '';
  return n + (n === 1 ? ' deploy' : ' deploys');
}

// The status rides `data-status`, not the class list.
function rowClass(isHistory) {
  return isHistory ? 'event-row' : 'event-row new-row';
}

// Shared by the line's class and the renderer so the two cannot disagree.
function logLineLevel(entry) {
  const attrs = entry.attrs || {};
  return attrs.cmd && attrs.stream ? 'cmd' : entry.level;
}

// WARN and ERROR are thresholds (that level and worse); an exact match hid a rollback's WARN outcome behind a sticky `errors` chip.
const LOG_SEVERITY_FILTERS = ['ALL', 'WARN', 'ERROR'];

const LOG_LEVEL_RANK = { DEBUG: 0, INFO: 1, WARN: 2, ERROR: 3 };

// Exempt from client-buffer eviction, mirroring internal/logbuf's pinned set. Duplicated by hand: a drifted message stops being pinned, never hidden.
const LOG_OUTCOME_MESSAGES = [
  'deploy complete',
  'deploy failed',
  'deploy failed but rolled back',
  'deploy failed, rollback ran but stack is still unhealthy',
  'self-heal exhausted: stack still degraded after repeated redeploys',
  'run complete',
];

// Bad outcomes the severity axis treats as errors-tier whatever level they were logged at (a rollback is WARN).
const LOG_OUTCOME_ERROR_MESSAGES = [
  'deploy failed',
  'deploy failed but rolled back',
  'deploy failed, rollback ran but stack is still unhealthy',
  'self-heal exhausted: stack still degraded after repeated redeploys',
];

// Mirrors internal/logbuf. A run summary counts only with a real outcome, else the no-op `run complete` per tick would flood the pinned set.
function isLogOutcome(entry) {
  if (LOG_OUTCOME_MESSAGES.indexOf(entry.msg) === -1) return false;
  if (entry.msg !== 'run complete') return true;
  const a = entry.attrs || {};
  return (
    Number(a.deployed) > 0 ||
    Number(a.failed) > 0 ||
    Number(a.rolled_back) > 0 ||
    Number(a.rolled_back_unhealthy) > 0
  );
}

// Display-layer lift to ERROR for failure/rollback outcome lines; core log levels stay untouched.
function logFilterSeverity(entry) {
  if (LOG_OUTCOME_ERROR_MESSAGES.indexOf(entry.msg) !== -1) return 'ERROR';
  if (entry.msg === 'run complete') {
    const a = entry.attrs || {};
    if (Number(a.failed) > 0 || Number(a.rolled_back) > 0 || Number(a.rolled_back_unhealthy) > 0) {
      return 'ERROR';
    }
  }
  return entry.level;
}

// Whether a stack's update map (service → {latest, rebuilt}, ADR-0054) advertises anything; drives the updates-only filter.
function stackHasUpdate(updates) {
  return !!(updates && Object.keys(updates).length > 0);
}

// Pinned entries older than the ring's first (IDs are monotonic), then the ring; mirrors internal/logbuf's replay merge.
function mergeLogView(pinned, ring) {
  if (!pinned.length) return ring;
  const start = ring.length ? ring[0].id : Infinity;
  return pinned
    .filter(function (e) {
      return e.id < start;
    })
    .concat(ring);
}

// Duplicated from internal/deploy by hand (display layer); a drifted message stops matching the filter, never hidden from the unfiltered view.
const LOG_DEPLOY_MESSAGES = [
  'deploying stack',
  'deploy complete',
  'deploy failed',
  'deploy failed but rolled back',
  'deploy failed, rollback ran but stack is still unhealthy',
  'deploy deferred: autosync paused',
  'deploy deferred: waiting for queued dependency',
  'deploy blocked by failed dependency',
  'rolling back with previous compose file',
  'rollback successful, old containers restored',
  'rollback failed',
  'rollback ran but the restored version is still unhealthy',
  'running deploy hook',
  'file changed',
  'run complete',
  'nixos-rebuild complete',
  'nixos-rebuild failed, aborting all stack deploys',
  'self-heal: restoring stack to its deployed version',
];

// Mirrors internal/prettylog's narrative; message strings duplicated by hand, a drifted one falls back to raw rendering.

// Parts: glyph + tone, stack, text (+ tone), segments (toned words, run summary) and dim detail; null without a narrative.
function logNarrative(entry) {
  const a = entry.attrs || {};
  const stack = a.stack || '';
  switch (entry.msg) {
    case 'webhook accepted, starting deploy in background':
      return { glyph: '⇢', tone: 'accent', text: 'webhook received, deploying' };
    case 'starting deploy run':
      return { glyph: '⇢', tone: 'accent', text: 'run starting', dim: '· ' + a.stacks + ' stacks' };
    case 'pulling latest commits':
    case 'cloning repository':
      return {
        glyph: '⇢',
        tone: 'accent',
        text: 'sync',
        dim: a.branch ? 'branch=' + a.branch : '',
      };
    case 'deploying stack':
      return { glyph: '▸', tone: 'accent', stack: stack, dim: changeSummary(a.changed_files) };
    case 'running deploy hook':
      return { glyph: '↳', tone: '', dim: a.phase + ' [' + (Number(a.index) + 1) + ']' };
    case 'file changed':
      return { glyph: '↳', tone: '', dim: a.file, diff: a.diff || '' };
    case 'deploy complete':
      return { glyph: '✓', tone: 'ok', stack: stack, text: 'deployed', textTone: 'ok' };
    case 'deploy failed':
      return {
        glyph: '✗',
        tone: 'bad',
        stack: stack,
        text: 'failed',
        textTone: 'bad',
        dim: errDetail(a),
      };
    case 'deploy failed but rolled back':
      return {
        glyph: '↺',
        tone: 'roll',
        stack: stack,
        text: 'rolled back',
        textTone: 'roll',
        dim: errDetail(a),
      };
    case 'deploy failed, rollback ran but stack is still unhealthy':
      return {
        glyph: '↺',
        tone: 'bad',
        stack: stack,
        text: 'rolled back · still unhealthy',
        textTone: 'bad',
        dim: errDetail(a),
      };
    case 'skipping stack, no changes detected':
      return { glyph: '▪', tone: '', stack: stack, dim: 'unchanged, skipped' };
    case 'deploy deferred: autosync paused':
      return {
        glyph: '▪',
        tone: 'warn',
        stack: stack,
        text: 'deferred · autosync paused',
        textTone: 'warn',
      };
    case 'self-heal: restoring stack to its deployed version':
      return { glyph: '⟲', tone: 'ok', stack: stack, text: 'self-heal: restoring', textTone: 'ok' };
    case 'multi-host fan-in enabled':
      return {
        glyph: '⇢',
        tone: 'accent',
        text: 'multi-host fan-in',
        dim: '· ' + a.peers + ' peers · poll ' + a.poll_interval_seconds + 's',
      };
    case 'peer unreachable':
      return {
        glyph: '▲',
        tone: 'warn',
        stack: 'peer ' + a.peer,
        text: 'unreachable',
        textTone: 'warn',
        dim: errDetail(a),
      };
    case 'peer reachable again':
      return {
        glyph: '✓',
        tone: 'ok',
        stack: 'peer ' + a.peer,
        text: 'reachable again',
        textTone: 'ok',
      };
    case 'stacks resolved':
      return { glyph: '▣', tone: '', text: 'stacks', dim: '· ' + a.stacks + ' discovered' };
    case 'stack discovered':
      return { glyph: '◆', tone: 'accent', stack: stack, dim: discoveredDetail(a) };
    case 'stacks disabled':
      return { glyph: '▪', tone: '', dim: 'parked · disabled: ' + listItems(a.stacks).join(', ') };
    case 'run complete':
      return runCompleteNarrative(a);
    default:
      return null;
  }
}

function listItems(rendered) {
  return String(rendered || '')
    .replace(/^\[|\]$/g, '')
    .split(/\s+/)
    .filter(Boolean);
}

function changeSummary(renderedFiles) {
  const files = listItems(renderedFiles);
  if (files.length === 0) return 'changed';
  if (files.length === 1) return 'changed · ' + files[0];
  return 'changed · ' + files.length + ' files';
}

function errDetail(attrs) {
  return attrs.err ? '— ' + attrs.err : '';
}

function discoveredDetail(attrs) {
  const pre = Number(attrs.pre_deploy_hooks) || 0;
  const post = Number(attrs.post_deploy_hooks) || 0;
  const parts = [];
  if (pre > 0) parts.push('pre_deploy·' + pre);
  if (post > 0) parts.push('post_deploy·' + post);
  const dirs = listItems(attrs.watch_dirs);
  return (
    'hooks ' +
    (parts.length ? parts.join(' ') : '—') +
    '   watch ' +
    (dirs.length ? dirs.join(', ') : '—')
  );
}

// A zero count is left out entirely.
const RUN_OUTCOMES = [
  ['deployed', 'deployed', 'ok'],
  [STATUS.ROLLED_BACK, 'rolled back', 'roll'],
  [STATUS.ROLLED_BACK_UNHEALTHY, 'rolled back · unhealthy', 'bad'],
  [STATUS.QUEUED, 'queued', 'warn'],
  [STATUS.BLOCKED, 'blocked', 'warn'],
  [STATUS.HELD, 'held', 'warn'],
  [STATUS.SKIPPED, 'skipped', ''],
  [STATUS.FAILED, 'failed', 'bad'],
];

function runCompleteNarrative(attrs) {
  const segments = RUN_OUTCOMES.filter(function (o) {
    return Number(attrs[o[0]]) > 0;
  }).map(function (o) {
    return { text: Number(attrs[o[0]]) + ' ' + o[1], tone: o[2] };
  });
  if (segments.length === 0) {
    return { glyph: '▪', tone: '', text: 'run complete', dim: '· no changes' };
  }
  const worst =
    Number(attrs.failed) > 0 || Number(attrs.rolled_back_unhealthy) > 0
      ? 'bad'
      : Number(attrs.rolled_back) > 0
        ? 'roll'
        : Number(attrs.deployed) > 0
          ? 'ok'
          : '';
  const glyph = worst === 'bad' ? '✗' : worst === 'roll' ? '↺' : worst === 'ok' ? '✓' : '▪';
  return { glyph: glyph, tone: worst, text: 'run complete', segments: segments };
}

function logKind(entry) {
  if (logLineLevel(entry) === 'cmd') return 'output';
  if (LOG_DEPLOY_MESSAGES.indexOf(entry.msg) !== -1) return 'deploy';
  return 'plain';
}

// What a browser that never chose sees; NO_LOG_FILTERS is what "no filter" means.
const DEFAULT_LOG_FILTERS = { sev: 'WARN', kinds: [], stacks: [] };
const NO_LOG_FILTERS = { sev: 'ALL', kinds: [], stacks: [] };

// The renderer stashes these on the line's dataset; `level` is the classified filter severity, not always the record's own.
function logFacets(entry) {
  return {
    level: logFilterSeverity(entry),
    kind: logKind(entry),
    stack: (entry.attrs && entry.attrs.stack) || '',
  };
}

// An empty set means no restriction on that axis, never match nothing.
function logMatchesFilters(facets, filters) {
  const f = filters || NO_LOG_FILTERS;
  if (f.sev && f.sev !== 'ALL') {
    const rank = LOG_LEVEL_RANK[facets.level];
    if (rank === undefined || rank < LOG_LEVEL_RANK[f.sev]) return false;
  }
  if (f.kinds && f.kinds.length && f.kinds.indexOf(facets.kind) === -1) return false;
  if (f.stacks && f.stacks.length && f.stacks.indexOf(facets.stack || '') === -1) return false;
  return true;
}

function logQuickVisible(entry, filters) {
  return logMatchesFilters(logFacets(entry), filters);
}

function logFiltersActive(filters) {
  const f = filters || NO_LOG_FILTERS;
  return f.sev !== 'ALL' || (f.kinds && f.kinds.length > 0) || (f.stacks && f.stacks.length > 0);
}

// Persisted (localStorage) state may be stale or hand-edited; anything unrecognized falls back to the default.
function parseLogFilters(raw) {
  let saved;
  try {
    saved = JSON.parse(raw);
  } catch {
    return Object.assign({}, DEFAULT_LOG_FILTERS);
  }
  if (!saved || typeof saved !== 'object' || Array.isArray(saved)) {
    return Object.assign({}, DEFAULT_LOG_FILTERS);
  }
  const strings = function (v) {
    return Array.isArray(v)
      ? v.filter(function (x) {
          return typeof x === 'string' && x !== '';
        })
      : [];
  };
  return {
    sev: LOG_SEVERITY_FILTERS.indexOf(saved.sev) !== -1 ? saved.sev : DEFAULT_LOG_FILTERS.sev,
    kinds: strings(saved.kinds).filter(function (k) {
      return k === 'deploy' || k === 'output';
    }),
    stacks: strings(saved.stacks),
  };
}

// EventSource gives up for good on a fatal error (non-2xx, bad content-type); these retries cover that.
const RECONNECT_BASE_DELAY_MS = 1000;
const RECONNECT_MAX_DELAY_MS = 30000;

// More than one so a single blip never flashes "offline".
const OFFLINE_AFTER_FAILURES = 3;

// setTimer/clearTimer are injected so this file touches no ambient globals and runs under node.
function makeReconnector(connect, setTimer, clearTimer) {
  let timer = null;
  let delay = RECONNECT_BASE_DELAY_MS;
  let failures = 0;
  return {
    // Counted apart from schedule(): a stream the browser retries itself never schedules here.
    failed: function () {
      failures++;
    },
    isOffline: function () {
      return failures >= OFFLINE_AFTER_FAILURES;
    },
    schedule: function () {
      if (timer !== null) return; // a retry is already pending
      timer = setTimer(function () {
        timer = null;
        connect();
      }, delay);
      delay = Math.min(delay * 2, RECONNECT_MAX_DELAY_MS);
    },
    reset: function () {
      delay = RECONNECT_BASE_DELAY_MS;
      failures = 0;
    },
    // A frozen background tab drops its timers (PWA, locked phone), so the wake-up itself must drive the reconnect.
    // A surviving stream is left alone; otherwise cancel the pending retry (it would open a second stream) and reset the backoff.
    resume: function (isOpen) {
      if (isOpen) return;
      if (timer !== null) {
        clearTimer(timer);
        timer = null;
      }
      delay = RECONNECT_BASE_DELAY_MS;
      connect();
    },
  };
}

function phaseDuration(ms) {
  if (!ms || ms < 1000) return '0s';
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  if (m < 60) return m + 'm';
  const h = Math.floor(m / 60);
  if (h < 24) return h + 'h' + (m % 60 ? (m % 60) + 'm' : '');
  const d = Math.floor(h / 24);
  return d + 'd' + (h % 24 ? (h % 24) + 'h' : '');
}

// Takes the clock so the today-or-not boundary is testable.
function phaseSince(ts, nowMs) {
  const d = new Date(ts);
  const time = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
  if (d.toDateString() === new Date(nowMs).toDateString()) return time;
  return d.toLocaleDateString([], { day: 'numeric', month: 'short' }) + ' ' + time;
}

// ADR-0027 vocabulary: backend status strings, CSS [data-health] keys.
const HEALTH = {
  HEALTHY: 'healthy',
  UNHEALTHY: 'unhealthy',
  STARTING: 'starting',
  STOPPED: 'stopped',
  UNKNOWN: 'unknown',
};

// '' unless the newest success of a stack contradicts its health right now (UI_SPEC "Status badges").
function deployBadgeHealth(status, isNewestOfStack, stackHealthStatus) {
  const marked =
    status === STATUS.SUCCESS && isNewestOfStack && stackHealthStatus === HEALTH.UNHEALTHY;
  return marked ? HEALTH.UNHEALTHY : '';
}

// Rows newest first. Live and pending rows are no outcome, so the next one down is the newest.
const NO_OUTCOME_STATUSES = [
  STATUS.DEPLOYING,
  STATUS.QUEUED,
  STATUS.BLOCKED,
  STATUS.HELD,
  STATUS.SKIPPED,
];

function newestTerminalDeploys(rows) {
  const seen = new Set();
  return rows.map(function (r) {
    if (NO_OUTCOME_STATUSES.indexOf(r.status) !== -1) return false;
    const key = r.host + '/' + r.stack;
    if (seen.has(key)) return false;
    seen.add(key);
    return true;
  });
}

// A starting phase this short that settled healthy is routine churn and folded away.
const FOLD_START_MAX_MS = 5 * 60 * 1000;

// See UI_SPEC "Status history" (ADR-0031). Item shapes:
//   {kind:'phase', phase, endMs, current?, startedInMs?}
//   {kind:'starts', count, since, maxStartMs, commits, idle}
function foldPhases(phases, opts) {
  const o = opts || {};
  const n = phases.length;
  const sinceMs = phases.map(function (p) {
    return new Date(p.since).getTime();
  });
  const end = function (i) {
    return i === 0 ? o.nowMs : sinceMs[i - 1];
  };
  const dur = function (i) {
    return end(i) - sinceMs[i];
  };
  // On-demand services idle in `stopped` by design (ADR-0027).
  const okStatus = function (status) {
    return status === HEALTH.HEALTHY || (!!o.onDemand && status === HEALTH.STOPPED);
  };
  const ok = function (i) {
    return okStatus(phases[i].status);
  };
  // A start whose newer neighbour settled OK; anything else is a failed start.
  const routineStart = function (i) {
    return phases[i].status === HEALTH.STARTING && i > 0 && ok(i - 1) && dur(i) < FOLD_START_MAX_MS;
  };
  const foldable = function (i) {
    return ok(i) || routineStart(i);
  };
  const expanded = function (i) {
    return { kind: 'phase', phase: phases[i], endMs: end(i), startedInMs: dur(i + 1) };
  };

  const items = [];
  const head = { kind: 'phase', phase: phases[0], endMs: end(0), current: true };
  let i = 1;
  if (ok(0) && n > 1 && routineStart(1)) {
    head.startedInMs = dur(1);
    i = 2;
  }
  items.push(head);

  while (i < n) {
    if (!foldable(i)) {
      items.push({ kind: 'phase', phase: phases[i], endMs: end(i) });
      i++;
      continue;
    }
    let j = i;
    while (j < n && foldable(j)) j++;
    let k = i;
    const prev = items[items.length - 1];
    const prevNotable = prev.kind === 'phase' && !okStatus(prev.phase.status);
    if (prevNotable && ok(k) && k + 1 < j && phases[k + 1].status === HEALTH.STARTING) {
      items.push(expanded(k));
      k += 2;
    }
    if (k < j) {
      const seg = [];
      for (let s = k; s < j; s++) seg.push(s);
      const startIdxs = seg.filter(function (s) {
        return phases[s].status === HEALTH.STARTING;
      });
      const stoppedCount = seg.filter(function (s) {
        return phases[s].status === HEALTH.STOPPED;
      }).length;
      if (startIdxs.length === 1 && j - k === 2 && ok(k)) {
        items.push(expanded(k));
      } else if (startIdxs.length === 0 && !(o.onDemand && stoppedCount >= 2)) {
        for (let s = k; s < j; s++) {
          items.push({ kind: 'phase', phase: phases[s], endMs: end(s) });
        }
      } else {
        const commits = [];
        seg.forEach(function (s) {
          const p = phases[s];
          if (p.deploy_correlated && p.commit && commits.indexOf(p.commit) < 0)
            commits.push(p.commit);
        });
        const idle = !!o.onDemand && stoppedCount > 0;
        items.push({
          kind: 'starts',
          // Idle cycles count settled stops, deploy cycles count starts.
          count: idle ? stoppedCount : startIdxs.length,
          since: phases[j - 1].since,
          maxStartMs: startIdxs.reduce(function (max, s) {
            return Math.max(max, dur(s));
          }, 0),
          commits,
          idle,
        });
      }
    }
    i = j;
  }
  return items;
}

function healthClass(s) {
  if (s.health === HEALTH.UNHEALTHY || s.state === 'restarting' || s.state === 'dead')
    return HEALTH.UNHEALTHY;
  if (s.health === HEALTH.STARTING || s.state === 'created') return HEALTH.STARTING;
  if (s.health === HEALTH.HEALTHY || s.state === 'running') return HEALTH.HEALTHY;
  return HEALTH.STOPPED;
}

// docs/dev/ui-design-concept.md "Stack states"; STATE_CATS is in rank order, trouble first.
const STATE_WORDS = Object.freeze([
  'last known',
  'parked',
  'deploying',
  'waiting',
  'rolled back',
  'update failed',
  'retrying',
  'not healthy',
  'never deployed',
  'stopped',
  'paused',
  'starting',
  'healthy',
  'deployed',
]);
const STATE_CATS = Object.freeze(['need', 'wait', 'look', 'ok', 'idle', 'stale']);
const COMPARE_WORDS = Object.freeze(['same', 'waiting', 'different', 'last known']);
const LOOK_INCIDENT_MS = 7 * 86400000;
const LOOK_HEALS = 2;
const UPDATE_FAILED_STATUSES = [STATUS.FAILED, STATUS.ROLLED_BACK_UNHEALTHY, STATUS.HEAL_EXHAUSTED];
const UNAPPLIED_STATUSES = [STATUS.FAILED, STATUS.ROLLED_BACK, STATUS.ROLLED_BACK_UNHEALTHY];

// The deploy line's words; '' when no run is on. Between two stacks of a run only `next` is left.
function runLine(active, next) {
  if (!active.length && !next.length) return '';
  let names = active.join(', ');
  if (active.length > 1)
    names = active.slice(0, -1).join(', ') + ' and ' + active[active.length - 1];
  let text = 'skipper is deploying' + (names ? ' ' + names : '') + '.';
  if (next.length) {
    const more = next.length > RUN_LINE_NEXT ? ` and ${next.length - RUN_LINE_NEXT} more` : '';
    text += ` Next: ${next.slice(0, RUN_LINE_NEXT).join(', ')}${more}.`;
  }
  return text;
}
const RUN_LINE_NEXT = 3;

function clockTime(ms) {
  const d = new Date(ms);
  const two = function (n) {
    return String(n).padStart(2, '0');
  };
  return two(d.getHours()) + ':' + two(d.getMinutes());
}

// The clock of a past moment, dated when it was not today.
function seenTime(ms, nowMs) {
  if (deployDayKey(ms) === deployDayKey(nowMs)) return clockTime(ms);
  return dayMonth(new Date(ms), new Date(nowMs)) + ' ' + clockTime(ms);
}

// Resting on-demand containers report stopped; that is how the stack is meant to be.
function stateHealth(health) {
  const status = health && health.status;
  const services = (health && health.services) || [];
  const resting =
    status === HEALTH.STOPPED &&
    services.length > 0 &&
    services.every(function (s) {
      return s.on_demand;
    });
  return resting ? HEALTH.HEALTHY : status;
}

// [word, category, tone]: the first rule that matches wins.
function stateVerdict(c, held) {
  const entry = c.entry;
  const health = stateHealth(c.health);
  const last = entry.last_status;
  if (c.hostLost) return ['last known', 'stale', 'muted'];
  if (entry.disabled) return ['parked', 'idle', 'muted'];
  if (c.deploying) return ['deploying', 'wait', 'accent'];
  if (c.upcoming) return ['waiting', 'wait', 'accent'];
  if (held && !held.retry_at) {
    return held.status === STATUS.ROLLED_BACK
      ? ['rolled back', 'need', 'warn']
      : ['update failed', 'need', 'bad'];
  }
  if (held) return ['retrying', 'wait', 'warn'];
  if (health === HEALTH.UNHEALTHY) return ['not healthy', 'need', 'bad'];
  if (!last && health !== HEALTH.HEALTHY && health !== HEALTH.STARTING) {
    return ['never deployed', 'idle', 'muted'];
  }
  if (health === HEALTH.STOPPED) return ['stopped', 'need', 'off'];
  if (last === STATUS.ROLLED_BACK) return ['rolled back', 'need', 'warn'];
  if (UPDATE_FAILED_STATUSES.indexOf(last) !== -1) return ['update failed', 'need', 'bad'];
  if (!c.autosyncOn) return ['paused', 'wait', 'warn'];
  if (c.pending) return ['waiting', 'wait', 'warn'];
  if (health === HEALTH.STARTING) return ['starting', 'wait', 'accent'];
  if (health === HEALTH.HEALTHY) return ['healthy', 'ok', 'ok'];
  return ['deployed', 'ok', 'muted'];
}

function recentIncident(entry, nowMs) {
  const inc = entry.last_incident;
  return inc && nowMs - Date.parse(inc.at) < LOOK_INCIDENT_MS ? inc : null;
}

function hasDeviation(entry) {
  return !!(entry.deviation && (entry.deviation.items || []).length);
}

function stateCompare(c) {
  const entry = c.entry;
  if (c.hostLost) return 'last known';
  if (entry.disabled) return 'same';
  if (hasDeviation(entry)) return 'different';
  const unapplied =
    c.deploying ||
    c.upcoming ||
    entry.held ||
    c.pending ||
    entry.pending_change ||
    !entry.last_status ||
    UNAPPLIED_STATUSES.indexOf(entry.last_status) !== -1;
  return unapplied ? 'waiting' : 'same';
}

function stateTags(c, word, fmt) {
  const entry = c.entry;
  const held = entry.held;
  const tags = [];
  const tag = function (kind, text) {
    tags.push({ kind: kind, text: text });
  };
  if (c.hostLost || entry.disabled) return tags;
  if (held && !held.retry_at) tag('held', 'held');
  if (held && held.retry_at) tag('retry', 'next try ' + fmt.clock(Date.parse(held.retry_at)));
  if (entry.healed_7d >= LOOK_HEALS) tag('healed', 'healed ' + entry.healed_7d + '× in 7 d');
  const inc = recentIncident(entry, c.nowMs);
  if (inc && word !== 'rolled back' && word !== 'update failed') {
    const what = inc.status === STATUS.ROLLED_BACK ? 'rolled back ' : 'failed ';
    tag('incident', what + fmt.ago(Date.parse(inc.at), c.nowMs));
  }
  return tags;
}

// The one state of a stack; fmt is {clock(ms), ago(ms, nowMs)}.
function stackState(c, fmt) {
  const entry = c.entry;
  const verdict = stateVerdict(c, entry.held);
  const word = verdict[0];
  let cat = verdict[1];
  const noteworthy =
    entry.healed_7d >= LOOK_HEALS || !!recentIncident(entry, c.nowMs) || hasDeviation(entry);
  if (cat === 'ok' && noteworthy) cat = 'look';
  return {
    word: word,
    cat: cat,
    tone: verdict[2],
    rank: STATE_CATS.indexOf(cat),
    tags: stateTags(c, word, fmt),
    compare: stateCompare(c),
  };
}

const START_TRIES = 3; // ADR-0064: again after 5 min and after 10 more, then held.
const WAIT_REASONS = Object.freeze({
  global: 'autosync is off for the whole host',
  stack: 'autosync is off for this stack',
});
const LOGS_ACTION = 'logs';
const RETRY_ACTION = 'retry';
const RESUME_ACTION = 'resume';
const DIFF_ACTION = 'diff';

function deviationServices(entry) {
  const items = (entry.deviation && entry.deviation.items) || [];
  return new Set(
    items.map(function (i) {
      return i.service;
    }),
  ).size;
}

function storyOf(sentence, cost, todo, action) {
  return { sentence: sentence, cost: cost || '', todo: todo || '', action: action || '' };
}

function healthyStory(c, state) {
  const entry = c.entry;
  if (state.cat === 'look' && entry.healed_7d >= LOOK_HEALS) {
    return storyOf(
      'Healthy now, but skipper had to heal it ' + entry.healed_7d + ' times in 7 days.',
      'Something makes it fall over again and again.',
      'Open the logs and look at the time of the last heal.',
      LOGS_ACTION,
    );
  }
  if (state.compare !== 'different') return storyOf('Healthy. It runs what Git asks for.');
  const count = deviationServices(entry);
  const what =
    count === 1 ? '“' + entry.deviation.items[0].service + '” differs' : count + ' services differ';
  const back = putBack(entry);
  return storyOf(
    'Healthy, but ' + what + ' from what skipper deployed.',
    'Git no longer says what runs here. ' + back.cost,
    back.todo + ': skipper corrects nothing by itself.',
    DIFF_ACTION,
  );
}

function unhealthySentence(services) {
  const bad = services.filter(function (s) {
    return s.status === HEALTH.UNHEALTHY;
  });
  if (!bad.length) return 'The stack is not healthy.';
  if (bad.length === 1 && bad[0].state === 'restarting') {
    return '“' + bad[0].name + '” keeps restarting.';
  }
  const names = bad
    .slice(0, 2)
    .map(function (s) {
      return s.name;
    })
    .join(', ');
  const more = bad.length > 2 ? ' and ' + (bad.length - 2) + ' more' : '';
  return (
    bad.length + ' of ' + services.length + ' containers are not healthy: ' + names + more + '.'
  );
}

function notHealthyStory(c) {
  const exhausted = c.entry.last_status === STATUS.HEAL_EXHAUSTED;
  const sentence = unhealthySentence((c.health && c.health.services) || []);
  return storyOf(
    sentence + (exhausted ? ' skipper gave up healing it.' : ''),
    'The app may be down or degraded.',
    c.entry.self_heal && !exhausted
      ? 'skipper tries to heal it by itself. If that does not help, open the logs.'
      : 'Open the logs of the failing container.',
    LOGS_ACTION,
  );
}

const NOTHING_RUNS = 'No container is running.';

function stoppedStory(c) {
  const down = 'The app is down.';
  if (c.entry.last_status === STATUS.HEAL_EXHAUSTED) {
    return storyOf(
      NOTHING_RUNS + ' skipper gave up healing it.',
      down,
      'Start it on the host or push a change.',
      LOGS_ACTION,
    );
  }
  return storyOf(
    NOTHING_RUNS,
    down,
    c.entry.self_heal
      ? 'skipper tries to start it again by itself. If it stays down, open the logs.'
      : 'skipper does not start it by itself (self_heal is off). Start it on the host or push a change.',
    LOGS_ACTION,
  );
}

function notLive(held) {
  const commit = held.commit ? ' (commit ' + shortSHA(held.commit) + ')' : '';
  return 'The change in Git' + commit + ' is not live.';
}

function leftRunningSentence(held, health) {
  if (held.status === STATUS.ROLLED_BACK_UNHEALTHY) {
    return 'Update failed, and the rollback did not bring the stack back to healthy.';
  }
  if (health === HEALTH.STOPPED) return 'Update failed. ' + NOTHING_RUNS;
  if (health === HEALTH.UNHEALTHY) {
    return 'Update failed. The new version was left running and is not healthy.';
  }
  if (health === HEALTH.HEALTHY) {
    return 'Update failed, but the new version was left running and is healthy now.';
  }
  return 'Update failed. The new version was left running.';
}

function gaveUpStory(health) {
  const now = health === HEALTH.HEALTHY ? ' It is healthy now.' : '';
  return storyOf('skipper gave up healing this stack.' + now, '', 'Open the logs.', LOGS_ACTION);
}

function updateFailedStory(c) {
  const held = c.entry.held;
  if (!held) {
    if (c.entry.last_status === STATUS.HEAL_EXHAUSTED) return gaveUpStory(stateHealth(c.health));
    return storyOf(
      'The last deploy failed.',
      'The change in Git may not be live.',
      'Read the output of the last deploy.',
    );
  }
  const todo =
    'Read the output of the last deploy, then fix the commit or revert it. Or retry it once.';
  if (held.attempts) {
    const old =
      stateHealth(c.health) === HEALTH.STOPPED
        ? '. ' + NOTHING_RUNS
        : '; the old version keeps running.';
    return storyOf(
      'The update could not start after ' + held.attempts + ' tries. Nothing was changed' + old,
      notLive(held),
      todo,
      RETRY_ACTION,
    );
  }
  return storyOf(
    leftRunningSentence(held, stateHealth(c.health)),
    'skipper does not try this change again by itself.',
    todo,
    RETRY_ACTION,
  );
}

function rolledBackStory(c) {
  const held = c.entry.held;
  const health = stateHealth(c.health);
  let running = 'The old version is running.';
  if (health === HEALTH.HEALTHY) running = 'The old version is running and healthy.';
  if (health === HEALTH.UNHEALTHY) running = 'The old version is running, but it is not healthy.';
  if (health === HEALTH.STOPPED) running = NOTHING_RUNS;
  const sentence = 'Update failed and was rolled back. ' + running;
  if (!held) {
    return storyOf(
      sentence,
      'The change in Git is not live.',
      'Fix the commit or revert it in Git.',
    );
  }
  return storyOf(
    sentence,
    notLive(held),
    'Fix the commit or revert it in Git; a new push is tried by itself. Or retry it once.',
    RETRY_ACTION,
  );
}

function retryingStory(c, state, fmt) {
  const held = c.entry.held;
  return storyOf(
    'The update could not start. skipper tries again at ' +
      fmt.clock(Date.parse(held.retry_at)) +
      ' (try ' +
      (held.attempts + 1) +
      ' of ' +
      START_TRIES +
      ').',
    stateHealth(c.health) === HEALTH.STOPPED
      ? NOTHING_RUNS
      : 'Until then the old version keeps running.',
    'Nothing yet. If the third try fails, the change is held.',
    RETRY_ACTION,
  );
}

function waitingStory(c) {
  if (c.upcoming) return storyOf('Next in the deploy that is running now.');
  const reason = WAIT_REASONS[c.pending.reason];
  return storyOf('A change is waiting' + (reason ? ': ' + reason : '') + '.');
}

function pausedStory(c, state, fmt) {
  const cost = 'Pushes for this stack are collected, not deployed.';
  if (!c.pending) {
    return storyOf(
      'Paused. No change is waiting.',
      cost,
      'Resume it so pushes deploy by themselves again.',
      RESUME_ACTION,
    );
  }
  return storyOf(
    'Paused. 1 change is waiting, queued ' + fmt.ago(Date.parse(c.pending.since), c.nowMs) + '.',
    cost,
    'Resume it to deploy the waiting change.',
    RESUME_ACTION,
  );
}

function lastKnownStory(c, state, fmt) {
  const word = stackState(Object.assign({}, c, { hostLost: false }), fmt).word;
  return storyOf('Its host is not reachable. Last reported state: ' + word + '.');
}

function fixedStory(sentence) {
  return function () {
    return storyOf(sentence);
  };
}

const STORIES = Object.freeze({
  'last known': lastKnownStory,
  parked: fixedStory('Parked in Git (disabled: true). skipper neither watches nor deploys it.'),
  deploying: fixedStory(
    'A deploy is running: the new containers start, then skipper waits until they are healthy.',
  ),
  waiting: waitingStory,
  'rolled back': rolledBackStory,
  'update failed': updateFailedStory,
  retrying: retryingStory,
  'not healthy': notHealthyStory,
  'never deployed': fixedStory('In Git, but not deployed yet. The next run deploys it.'),
  stopped: stoppedStory,
  paused: pausedStory,
  starting: fixedStory('Containers are starting; skipper waits until they are healthy.'),
  healthy: healthyStory,
  deployed: fixedStory(
    'The last deploy succeeded. Its health is not known: the health poll is off or has not answered yet.',
  ),
});

// The words of one stack state; action is 'retry', 'logs', 'resume', 'diff' or ''.
function stackStory(c, state, fmt) {
  return STORIES[state.word](c, state, fmt);
}

function rosterAttentionRank(entry, stateOf) {
  return stateOf(entry).rank;
}

// The order of 'trouble first'; when it is applied is layoutRows' business.
function rosterOrdered(rosterSnap, stateOf) {
  return (rosterSnap || []).slice().sort(function (a, b) {
    return (
      rosterAttentionRank(a, stateOf) - rosterAttentionRank(b, stateOf) ||
      Number(!!a.disabled) - Number(!!b.disabled)
    );
  });
}

const CHANGED_WORDS = 'changed on host';
const CHANGED_MIN_QUERY = 4;

// compare is the row's stackState word.
function rosterMatchesQuery(entry, health, q, compare) {
  const needle = q.toLowerCase();
  if (
    compare === 'different' &&
    needle.length >= CHANGED_MIN_QUERY &&
    CHANGED_WORDS.includes(needle)
  ) {
    return true;
  }
  if (deployMatchesQuery(entry.name, (entry.last_commit || '').toLowerCase(), needle)) return true;
  return ((health && health.services) || []).some(function (s) {
    return [s.name, s.image].some(function (v) {
      return (v || '').toLowerCase().includes(needle);
    });
  });
}

const FIND_MAX = 8;
const COMMIT_PREFIX = /^[0-9a-f]{4,64}$/;

// What a stack is found by, in Find and in the Stacks search: an empty host is never matched.
function findMatchesStack(entry, health, host, q, compare) {
  return (
    rosterMatchesQuery(entry, health, q, compare) ||
    (host || '').toLowerCase().includes(q.toLowerCase())
  );
}

// Find's two lists over the data the browser holds (UI_SPEC.md "Find").
function findResults(q, rows, deploys) {
  const needle = q.trim().toLowerCase();
  if (!needle) return { stacks: [], deploys: [], moreStacks: 0 };
  const stacks = rows
    .filter(function (r) {
      const compare = r.state && r.state.compare;
      return findMatchesStack(r.entry, r.input && r.input.health, r.host, needle, compare);
    })
    .sort(function (a, b) {
      return (
        a.state.rank - b.state.rank ||
        compareStackNames(a.entry, b.entry) ||
        Number(b.self) - Number(a.self)
      );
    });
  const commits = COMMIT_PREFIX.test(needle)
    ? deploys
        .filter(function (d) {
          return (d.commit || '').toLowerCase().startsWith(needle);
        })
        .sort(function (a, b) {
          return Date.parse(b.ts) - Date.parse(a.ts);
        })
    : [];
  return {
    stacks: stacks.slice(0, FIND_MAX),
    deploys: commits.slice(0, FIND_MAX),
    moreStacks: Math.max(0, stacks.length - FIND_MAX),
  };
}

function compareStackNames(a, b) {
  return a.name.toLowerCase().localeCompare(b.name.toLowerCase());
}

function lastDeployMs(entry) {
  return Date.parse(entry.last_at) || 0;
}

// sort: 'name', 'deployed', or anything else for the trouble order; parked stacks stay last.
function rosterSorted(entries, stateOf, sort) {
  if (sort !== 'name' && sort !== 'deployed') return rosterOrdered(entries, stateOf);
  return (entries || []).slice().sort(function (a, b) {
    return (
      Number(!!a.disabled) - Number(!!b.disabled) ||
      (sort === 'deployed' ? lastDeployMs(b) - lastDeployMs(a) : 0) ||
      compareStackNames(a, b)
    );
  });
}

const ROSTER_STATE_GROUPS = Object.freeze([
  { key: 'need', title: 'Needs you', tone: 'bad', cats: ['need'] },
  { key: 'wait', title: 'Waiting', tone: 'warn', cats: ['wait'] },
  { key: 'healthy', title: 'Healthy', tone: 'ok', cats: ['ok', 'look'] },
  { key: 'idle', title: 'Parked or not deployed yet', tone: 'off', cats: ['idle'] },
  { key: 'stale', title: 'Last known', tone: 'muted', cats: ['stale'] },
]);

// The own host's name is empty on a single-host instance, so it is told by `self`.
function sameRosterHost(host, row) {
  return host.self ? row.self : !row.self && host.name === row.host;
}

// Rows of a host not in hostsMeta are left out; equal rows keep the order this host, then the peers as configured.
function sortedRosterRows(rows, sort, hostsMeta) {
  const place = function (row) {
    return hostsMeta.findIndex(function (h) {
      return sameRosterHost(h, row);
    });
  };
  const byEntry = new Map(
    rows
      .filter(function (row) {
        return place(row) !== -1;
      })
      .sort(function (a, b) {
        return place(a) - place(b);
      })
      .map(function (row) {
        return [row.entry, row];
      }),
  );
  const stateOf = function (entry) {
    return byEntry.get(entry).state;
  };
  return rosterSorted(Array.from(byEntry.keys()), stateOf, sort).map(function (entry) {
    return byEntry.get(entry);
  });
}

function hostGroupNote(host, lost, rows) {
  if (lost) {
    return 'not reachable' + (host.last_seen ? ', last known ' + formatTime(host.last_seen) : '');
  }
  const count = function (cat) {
    return rows.filter(function (r) {
      return r.state.cat === cat;
    }).length;
  };
  const need = count('need');
  const wait = count('wait');
  const parts = [];
  if (need) parts.push(need === 1 ? '1 needs you' : need + ' need you');
  if (wait) parts.push(wait + ' waiting');
  if (parts.length) return parts.join(', ');
  const watched = rows.filter(function (r) {
    return r.state.cat !== 'idle';
  });
  const healthy = watched.every(function (r) {
    return r.state.word === 'healthy';
  });
  return watched.length && healthy ? 'all healthy' : '';
}

function rosterHostGroups(rows, hostsMeta) {
  const groups = [];
  hostsMeta.forEach(function (h) {
    const own = rows.filter(function (r) {
      return sameRosterHost(h, r);
    });
    const lost = !h.self && (!h.reachable || h.stale);
    if (!own.length && !lost) return;
    groups.push({
      key: h.name,
      title: h.name || 'This host',
      note: hostGroupNote(h, lost, own),
      tone: hostReachability(h).dot,
      rows: own,
    });
  });
  return groups;
}

// rows: {host, self, entry, state}; the groups come in display order, an untitled one for 'none'.
function rosterGroups(rows, groupBy, sort, hostsMeta) {
  const sorted = sortedRosterRows(rows, sort, hostsMeta);
  if (groupBy === 'host') return rosterHostGroups(sorted, hostsMeta);
  if (groupBy === 'none') {
    return sorted.length ? [{ key: 'all', title: '', note: '', tone: '', rows: sorted }] : [];
  }
  return ROSTER_STATE_GROUPS.map(function (g) {
    return {
      key: g.key,
      title: g.title,
      note: '',
      tone: g.tone,
      rows: sorted.filter(function (r) {
        return g.cats.indexOf(r.state.cat) !== -1;
      }),
    };
  }).filter(function (g) {
    return g.rows.length;
  });
}

// The one group that starts folded (UI_SPEC.md "Grouping").
const ROSTER_DEFAULT_FOLDED = 'state:idle';

// A stored list of `<groupBy>:<key>` ids; a broken value is an empty one.
function storedFoldIds(raw) {
  try {
    const ids = JSON.parse(raw);
    return Array.isArray(ids)
      ? ids.filter(function (id) {
          return typeof id === 'string';
        })
      : [];
  } catch {
    return [];
  }
}

// forcedOpen: a target or a narrowing filter opens the group whatever is stored.
function rosterGroupFolded(groupBy, key, rosterFolded, rosterUnfolded, forcedOpen) {
  if (forcedOpen) return false;
  const id = groupBy + ':' + key;
  return id === ROSTER_DEFAULT_FOLDED
    ? storedFoldIds(rosterUnfolded).indexOf(id) === -1
    : storedFoldIds(rosterFolded).indexOf(id) !== -1;
}

// The store key and value that record the reader's fold or unfold: only departures from the default are kept.
function rosterFoldChoice(groupBy, key, fold, rosterFolded, rosterUnfolded) {
  const id = groupBy + ':' + key;
  const byDefault = id === ROSTER_DEFAULT_FOLDED;
  const ids = storedFoldIds(byDefault ? rosterUnfolded : rosterFolded).filter(function (other) {
    return other !== id;
  });
  if (fold !== byDefault) ids.push(id);
  return { storeKey: byDefault ? 'rosterUnfolded' : 'rosterFolded', value: JSON.stringify(ids) };
}

function levelClass(level) {
  return ['DEBUG', 'INFO', 'WARN', 'ERROR'].indexOf(level) >= 0 ? level : 'INFO';
}

function logTime(ts) {
  const d = new Date(ts);
  const t = d.toLocaleTimeString();
  if (d.toDateString() !== new Date().toDateString()) {
    return d.toLocaleDateString() + ' ' + t;
  }
  return t;
}

function reasonFromSnap(s) {
  if (s.effective) return '';
  if (s.overridden || s.config === false) return 'stack';
  return 'global';
}

function waitedSince(since, nowMs) {
  const diffS = Math.floor((nowMs - new Date(since).getTime()) / 1000);
  if (diffS < 60) return diffS + 's';
  if (diffS < 3600) return Math.floor(diffS / 60) + 'm';
  if (diffS < 86400) return Math.floor(diffS / 3600) + 'h';
  return Math.floor(diffS / 86400) + 'd';
}

// Ordering comes from the payload; an unversioned one always applies (nothing to compare).
function snapshotIsFresh(appliedVersion, payload) {
  const v = payload && payload.version;
  if (typeof v !== 'number') return true;
  return appliedVersion === null || v >= appliedVersion;
}

// The name goes into a command the reader pastes into a shell, so only compose's own project-name form qualifies.
const COMPOSE_PROJECT_NAME = /^[a-z0-9][a-z0-9_-]*$/;

// orphanDownCommand is the command that removes an orphaned project, '' when there is none to show.
function orphanDownCommand(o) {
  if (o.class !== 'orphaned' || o.name_shared || !(o.containers || []).length) return '';
  return COMPOSE_PROJECT_NAME.test(o.project) ? 'docker compose -p ' + o.project + ' down' : '';
}

// The sentence of an opened project that skipper does not manage.
function orphanExplanation(o, host) {
  if (o.class !== 'orphaned') {
    return 'Shown so you know it runs. skipper did not start it and does not touch it.';
  }
  const why = 'skipper never removes a project by itself, because data hangs on it.';
  if (!orphanDownCommand(o)) return why;
  return why + ' To remove it, run this on ' + (host || 'the host') + '. Volumes stay.';
}

function orphanMeta(o) {
  if (o.state_only) return 'state only';
  const n = (o.containers || []).length;
  return n + (n === 1 ? ' container' : ' containers');
}

function orphanStateClass(state) {
  if (state === 'running') return 'healthy';
  if (state === 'restarting' || state === 'dead') return 'unhealthy';
  return 'stopped';
}

function containerMatchesQuery(c, q) {
  if (!q) return false;
  return [c.name, c.service, c.image, c.ports, c.status].some(function (v) {
    return (v || '').toLowerCase().indexOf(q) !== -1;
  });
}

function orphanMatchesQuery(o, q) {
  if (!q) return false;
  const fields = [o.project, o.working_dir, o.config_file].concat(o.volumes || []);
  if (
    fields.some(function (v) {
      return (v || '').toLowerCase().indexOf(q) !== -1;
    })
  )
    return true;
  return (o.containers || []).some(function (c) {
    return containerMatchesQuery(c, q);
  });
}

// The app.css `[data-host-color="N"]` slots must match this count per theme (ADR-0048).
const HOST_COLOR_COUNT = 6;

// FNV-1a of the name alone, so a host keeps its colour regardless of host-set order.
function hostColorIndex(name) {
  let hash = 0x811c9dc5; // FNV-1a 32-bit offset basis
  const s = name || '';
  for (let i = 0; i < s.length; i++) {
    hash ^= s.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193); // FNV prime
  }
  return (hash >>> 0) % HOST_COLOR_COUNT;
}

function hostMonogram(name) {
  const s = (name || '').trim();
  if (!s) return '';
  const parts = s.split(/[-_. ]+/).filter(Boolean);
  if (parts.length >= 2) {
    return parts
      .slice(0, 3)
      .map(function (p) {
        return p[0];
      })
      .join('')
      .toUpperCase();
  }
  return s.slice(0, 3).toUpperCase();
}

// Name-sorted, so a host's colour does not depend on host order, count or which is primary. Distinct hosts never share a slot while free ones remain: a collision bumps the later name forward by linear probing; collectWarnings flags configs beyond the palette.
function assignHostColors(names) {
  const order = (names || []).slice().sort();
  const taken = new Set();
  const colors = {};
  for (let i = 0; i < order.length; i++) {
    const name = order[i];
    let slot = hostColorIndex(name);
    if (taken.size < HOST_COLOR_COUNT) {
      while (taken.has(slot)) slot = (slot + 1) % HOST_COLOR_COUNT;
    }
    taken.add(slot);
    colors[name] = slot;
  }
  return colors;
}

function hostFilterActive(selectedCount, totalCount) {
  return totalCount > 0 && selectedCount > 0 && selectedCount < totalCount;
}

function hostReachability(host) {
  if (host.self) return { dot: 'up', label: '', title: 'this host' };
  if (host.reachable) return { dot: 'up', label: '', title: 'reachable' };
  if (host.stale)
    return { dot: 'stale', label: 'last-known', title: 'unreachable — showing last-known' };
  return { dot: 'down', label: 'unreachable', title: 'unreachable' };
}

// A stale saved host is dropped; an empty or full result normalizes to null.
function reconcileHostFilter(savedNames, currentNames) {
  if (!savedNames || !savedNames.length) return null;
  const restored = savedNames.filter(function (n) {
    return currentNames.indexOf(n) !== -1;
  });
  if (!restored.length || restored.length === currentNames.length) return null;
  return restored;
}

// A non-self host's fanned-in PeerView (ADR-0048), or null for self/unknown, so peer rows render from the peer's own state.
function resolvePeerView(peersSnap, selfHost, host) {
  if (!peersSnap || !host || host === selfHost) return null;
  return (
    (peersSnap.peers || []).find(function (p) {
      return p.name === host;
    }) || null
  );
}

// A peer predating the section carries none: default to an empty map, never the primary's snapshot.
function peerStacksMap(peer, section) {
  const s = peer.state && peer.state[section];
  return (s && s.stacks) || {};
}

function resolveHealthMap(peersSnap, selfHost, host, selfHealth) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  return p ? peerStacksMap(p, 'health') : selfHealth;
}
function resolveHealthwatchMap(peersSnap, selfHost, host, selfHealthwatch) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  return p ? peerStacksMap(p, 'healthwatch') : selfHealthwatch;
}
function resolveAppLinksMap(peersSnap, selfHost, host, selfAppLinks) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  return p ? peerStacksMap(p, 'app_links') : selfAppLinks;
}

// The health a row is marked by: '' when unknown, or the host is a peer that is unreachable or stale.
function liveStackHealthStatus(peersSnap, selfHost, host, selfHealth, stack) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  if (p && (!p.reachable || p.stale)) return '';
  const h = resolveHealthMap(peersSnap, selfHost, host, selfHealth)[stack];
  return (h && h.status) || '';
}

// A host's update-check snapshot (ADR-0054); null when the check is off, has not run, or the peer predates the field.
function resolveUpdates(peersSnap, selfHost, host, selfUpdates) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  if (!p) return selfUpdates || null;
  return (p.state && p.state.stacks && p.state.stacks.updates) || null;
}

// Each host tracks its own repo, so a peer's SHAs link through that peer's forge.
function resolveRepoWebURL(peersSnap, selfHost, host, selfRepoWebURL) {
  const p = resolvePeerView(peersSnap, selfHost, host);
  return p ? (p.state && p.state.stacks && p.state.stacks.repo_web_url) || '' : selfRepoWebURL;
}

// last_seen moves on every poll but is shown only for a lost peer, so an answering peer's is ignored.
function samePeersView(a, b) {
  const shown = function (snap) {
    return JSON.stringify(snap || null, function (key, value) {
      return value && value.reachable && !value.stale ? { ...value, last_seen: '' } : value;
    });
  };
  return shown(a) === shown(b);
}

function buildHostList(peersSnap, selfHost) {
  const out = [
    { name: selfHost, url: '', self: true, reachable: true, stale: false, lastSeen: '' },
  ];
  if (peersSnap) {
    (peersSnap.peers || []).forEach(function (p) {
      out.push({
        name: p.name,
        url: p.url,
        self: false,
        reachable: !!p.reachable,
        stale: !!p.stale,
        lastSeen: p.last_seen || '',
      });
    });
  }
  return out;
}

// docs/dev/ui-design-concept.md "Now"; the key is the state category.
const NOW_GROUPS = Object.freeze([
  { key: 'need', title: 'Needs you', note: '' },
  { key: 'wait', title: 'Waiting', note: 'nothing is down' },
  { key: 'look', title: 'Worth a look', note: 'no hurry' },
]);

function nowCounts(rows) {
  const count = function (test) {
    return rows.filter(function (r) {
      return test(r.state);
    }).length;
  };
  const inCats = function (cats) {
    return function (state) {
      return cats.indexOf(state.cat) !== -1;
    };
  };
  const isOk = inCats(['ok', 'look']);
  return {
    need: count(inCats(['need'])),
    wait: count(inCats(['wait'])),
    ok: count(function (s) {
      return isOk(s) && s.word === 'healthy';
    }),
    unknown: count(function (s) {
      return isOk(s) && s.word === 'deployed';
    }),
    unapplied: count(function (s) {
      return isOk(s) && s.compare !== 'same';
    }),
    idle: count(inCats(['idle'])),
    changed: count(function (s) {
      return s.compare === 'different';
    }),
  };
}

// A retry or the running deploy's queue does not make a stack without a healthy container wait.
function nowRow(row) {
  const word = row.state.word;
  if (word !== 'retrying' && word !== 'waiting') return row;
  const health = stateHealth(row.input.health);
  // Stopped before a first deploy is not down.
  const stoppedDown = health === HEALTH.STOPPED && (word === 'retrying' || !!row.entry.last_status);
  if (health !== HEALTH.UNHEALTHY && !stoppedDown) return row;
  return { ...row, state: { ...row.state, cat: 'need' } };
}

// [headline, tone], or null when there is nothing to say; the first match wins.
function nowHeadline(n, deploying) {
  if (n.need) {
    const one = n.phases ? '1 thing needs you' : '1 stack needs you';
    const many = n.need + (n.phases ? ' things need you' : ' stacks need you');
    return [n.need === 1 ? one : many, 'bad'];
  }
  if (deploying) return ['Nothing is broken, a deploy is running', 'accent'];
  if (n.wait) {
    const waits = n.wait === 1 ? '1 stack waits' : n.wait + ' stacks wait';
    return ['Nothing is broken, ' + waits, 'warn'];
  }
  if (n.unknown) return ['Nothing needs you', 'muted'];
  if (n.ok) {
    return [n.ok === 1 ? 'Your stack is healthy' : 'All ' + n.ok + ' stacks are healthy', 'ok'];
  }
  if (n.idle) return ['No stack is deployed', 'muted'];
  return null;
}

function nowHostLost(host) {
  return !host.self && (!host.reachable || host.stale);
}

function nowSubLine(n, tone, hosts, live, fmt) {
  const parts = [];
  if (tone === 'ok') {
    if (!n.changed && !n.unapplied) {
      parts.push(n.ok === 1 ? 'It runs what Git asks for' : 'They run what Git asks for');
    }
  } else if (tone !== 'muted') {
    parts.push(n.wait + ' waiting, ' + n.ok + ' healthy');
  } else if (n.ok) {
    parts.push(n.ok + ' healthy');
  }
  if (n.unknown) parts.push(n.unknown + ' health not known');
  if (n.changed) parts.push(n.changed + ' changed on the host');
  if (n.idle) parts.push(n.idle + ' parked or not deployed');
  if (hosts.length > 1) {
    const reachable = hosts.filter(function (h) {
      return !nowHostLost(h);
    }).length;
    parts.push(reachable + ' of ' + hosts.length + ' hosts reachable');
  }
  if (live.connected) parts.push('updated just now');
  else if (live.asOfMs) parts.push('as of ' + fmt.seen(live.asOfMs));
  return parts.join(' · ');
}

// This host first, then by host name, then by stack name.
function compareNowRows(a, b) {
  return (
    Number(b.self) - Number(a.self) ||
    a.host.localeCompare(b.host) ||
    compareStackNames(a.entry, b.entry)
  );
}

function nowStackEntry(row, slots, fmt) {
  return {
    kind: 'stack',
    host: row.host,
    name: row.entry.name,
    word: row.state.word,
    tone: row.state.tone,
    sentence: stackStory(row.input, row.state, fmt).sentence,
    tags: row.state.tags,
    compare: row.state.compare,
    roster: row.entry,
    slot: slots[row.host],
  };
}

function nowOrphanEntries(orphans, self, slots) {
  return (orphans || [])
    .filter(function (o) {
      return o.class === 'orphaned';
    })
    .map(function (o) {
      return {
        kind: 'orphan',
        host: self,
        name: o.project,
        word: 'not in Git',
        tone: 'muted',
        sentence: 'Runs on this host, but is not in Git.',
        tags: [],
        compare: '',
        roster: null,
        slot: slots[self],
      };
    })
    .sort(compareStackNames);
}

const PHASE_SENTENCES = Object.freeze({
  _nixos: 'The NixOS rebuild failed.',
  _config: 'The stack configuration could not be applied.',
  _project_dir: 'The project directory could not be fast-forwarded.',
});

// What fails without a roster row: {host, self, name}, this host's first, then each live peer's.
function nowFailures(selfHost, failing, peersSnap) {
  const of = (names, host, self) => (names || []).map((name) => ({ host, self, name }));
  return ((peersSnap && peersSnap.peers) || [])
    .filter((p) => p.reachable && !p.stale)
    .reduce(
      (all, p) => all.concat(of(p.state?.stacks?.failing, p.name, false)),
      of(failing, selfHost, true),
    );
}

function nowFailureEntry(f, slots) {
  return {
    kind: 'failure',
    host: f.host,
    name: f.name,
    word: 'failed',
    tone: 'bad',
    sentence: PHASE_SENTENCES[f.name] || 'Left out by an error in its configuration.',
    tags: [],
    compare: '',
    roster: null,
    slot: slots[f.host],
  };
}

function nowGroups(rows, orphans, hosts, fmt, failures) {
  const slots = assignHostColors(
    hosts.map(function (h) {
      return h.name;
    }),
  );
  return NOW_GROUPS.map(function (g) {
    let entries = rows
      .filter(function (r) {
        return r.state.cat === g.key;
      })
      .sort(compareNowRows)
      .map(function (r) {
        return nowStackEntry(r, slots, fmt);
      });
    if (g.key === 'need') {
      entries = failures.map((f) => nowFailureEntry(f, slots)).concat(entries);
    }
    if (g.key === 'look') {
      entries = entries.concat(nowOrphanEntries(orphans, hosts[0].name, slots));
    }
    return { key: g.key, title: g.title, note: g.note, entries: entries };
  }).filter(function (g) {
    return g.entries.length;
  });
}

function nowHostLine(host, rows, fmt, failures) {
  const line = { host: host.name || 'This host', reachable: !nowHostLost(host), text: '' };
  if (!line.reachable) {
    line.text = host.lastSeen
      ? 'last known ' + fmt.seen(Date.parse(host.lastSeen))
      : 'not reachable';
    return line;
  }
  const n = nowCounts(
    rows.filter(function (r) {
      return sameRosterHost(host, r);
    }),
  );
  n.need += failures.filter((f) => sameRosterHost(host, f)).length;
  line.text = [
    [n.need, n.need === 1 ? 'needs you' : 'need you'],
    [n.wait, 'waiting'],
    [n.ok, 'healthy'],
    [n.unknown, 'health not known'],
    [n.idle, 'not deployed'],
    [n.changed, 'changed on host'],
  ]
    .filter(function (p) {
      return p[0];
    })
    .map(function (p) {
      return p[0] + ' ' + p[1];
    })
    .join(' · ');
  return line;
}

function nowHostsCard(rows, hosts, fmt, failures) {
  const stacks = rows.length === 1 ? '1 stack' : rows.length + ' stacks';
  return {
    title: hosts.length > 1 ? stacks + ' on ' + hosts.length + ' hosts' : stacks,
    lines: hosts.map(function (h) {
      return nowHostLine(h, rows, fmt, failures);
    }),
  };
}

// The newest push of a reachable host; pushes: [{entry, answer}].
function nowLatestPush(pushes, hosts) {
  const lost = new Set(hosts.filter(nowHostLost).map((h) => h.name));
  const latest = (pushes || [])
    .filter((p) => p.entry.kind === PUSH_KIND.push && !lost.has(p.entry.host))
    .sort((a, b) => Date.parse(b.entry.at) - Date.parse(a.entry.at))[0];
  if (!latest) return null;
  return {
    id: latest.entry.id,
    answerLabel: latest.answer.label,
    tone: latest.answer.tone,
    stacks: latest.entry.items.map((i) => i.stack),
    at: latest.entry.at,
  };
}

// rows: {host, self, entry, state, input}, input being stackState's; live: {connected, asOfMs, deploying}.
function nowModel(rows, orphans, hosts, live, fmt, failing, pushes) {
  const known = rows
    .filter(function (r) {
      return r.state.cat !== 'stale';
    })
    .map(nowRow);
  const failures = (failing || []).filter(
    (f) => !rows.some((r) => r.host === f.host && r.entry.name === f.name),
  );
  const counts = nowCounts(known);
  counts.need += failures.length;
  counts.phases = failures.filter((f) => PHASE_SENTENCES[f.name]).length;
  const some = known.length > 0 || failures.length > 0;
  const head = some ? nowHeadline(counts, live.deploying) : null;
  return {
    headline: head ? head[0] : '',
    tone: head ? head[1] : '',
    sub: head ? nowSubLine(counts, head[1], hosts, live, fmt) : '',
    groups: head ? nowGroups(known, orphans, hosts, fmt, failures) : [],
    hostsCard: nowHostsCard(known, hosts, fmt, failures),
    latestPush: nowLatestPush(pushes, hosts),
    empty: !some,
  };
}

// The Now tab's count pill and accessible name.
function tabNeed(need) {
  if (need <= 0) return { pill: '', label: 'Now' };
  return { pill: need > 99 ? '99+' : String(need), label: 'Now, ' + need + ' need you' };
}

// What two log lines must share to be one folded line; time and id are left out.
function logLineKey(entry) {
  const attrs = entry.attrs || {};
  const rest = Object.keys(attrs)
    .filter(function (k) {
      return k !== 'stack';
    })
    .sort()
    .map(function (k) {
      return [k, attrs[k]];
    });
  return JSON.stringify([entry.level, entry.msg, attrs.stack || '', rest]);
}

function sameLogLine(a, b) {
  return logLineKey(a) === logLineKey(b);
}

// Oldest first; neighbouring same lines become one row showing the newest. Outcome lines never fold.
function foldLogLines(entries) {
  const rows = [];
  entries.forEach(function (e) {
    const last = rows[rows.length - 1];
    if (last && !isLogOutcome(e) && sameLogLine(last.entry, e)) {
      last.entry = e;
      last.count++;
    } else rows.push({ entry: e, count: 1, first: e.time });
  });
  return rows;
}

// The rows of the Logs window: a line the quick filters hide keeps its own row and never takes part in a fold.
function logWindowRows(view, filters) {
  const shown = view.filter(function (e) {
    return logQuickVisible(e, filters);
  });
  const folded = new Map(
    foldLogLines(shown).map(function (row) {
      return [row.entry, row];
    }),
  );
  const visible = new Set(shown);
  const rows = [];
  view.forEach(function (e) {
    if (!visible.has(e)) rows.push({ entry: e, count: 1, first: e.time });
    else if (folded.has(e)) rows.push(folded.get(e));
  });
  return rows;
}

// Rows to drop from the top: the window holds the newest `size` shown rows and the hidden ones between, `max` rows at most.
function logWindowDrop(shown, size, max) {
  const cap = Math.max(0, shown.length - max);
  let left = size;
  for (let i = shown.length - 1; i >= 0; i--) {
    if (shown[i] && --left === 0) return Math.max(i, cap);
  }
  return cap;
}

// In-log search filter (ADR-0037): empty query shows all; a matching non-empty query is a hit the caller highlights and counts.
function logLineVisible(text, q) {
  if (!q) return true;
  return matchRanges(text, q).length > 0;
}

// Match ranges of q in text, case-insensitive; a RegExp keeps the indices valid where toLowerCase() changes the string length ('İ').
function matchRanges(text, q) {
  if (!q) return [];
  const re = new RegExp(q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi');
  const out = [];
  let m;
  while ((m = re.exec(text || '')) !== null) {
    out.push({ start: m.index, end: m.index + m[0].length });
  }
  return out;
}

// A non-2xx response closes the stream for good; "reconnecting…" would promise a retry that never comes.
function clogStreamStatus(readyState) {
  // EventSource.CLOSED; the constant is not available under node --test.
  if (readyState === 2) {
    return { text: 'stream closed — reopen the log to retry', cls: 'err', closed: true };
  }
  return { text: 'reconnecting…', cls: 'err', closed: false };
}

const WATCHED_SETTLED = [STATUS.SUCCESS, STATUS.HEALED];

// watchedLeadHTML finds the commit by this prefix, so both must share the constant.
const UNCHANGED_SINCE = 'Unchanged since ';
function watchedSummary(status, commit, count, disabled) {
  if (disabled) {
    return 'Parked with disabled: true — skipper neither watches nor deploys this stack.';
  }
  if (!count) {
    return 'Nothing tracked yet — this stack has not deployed, so every input counts as changed.';
  }
  const deploys =
    count === 1
      ? 'A deploy runs when this file changes:'
      : 'A deploy runs when any of these change:';
  if (WATCHED_SETTLED.indexOf(status) !== -1) {
    // A first deploy has no prior commit to diff against.
    const since = commit ? shortSHA(commit) : 'the last deploy';
    return UNCHANGED_SINCE + since + '. ' + deploys;
  }
  return deploys;
}

const AUDIT_BAD_STATUSES = [
  STATUS.FAILED,
  STATUS.ROLLED_BACK,
  STATUS.ROLLED_BACK_UNHEALTHY,
  STATUS.HEAL_EXHAUSTED,
];

// The incident nouns say *identical*: that is the licence for folding them.
const AUDIT_FOLD_NOUN = {
  success: 'successful deploys',
  healed: 'self-heals',
  failed: 'identical failures',
  rolled_back: 'identical rollbacks',
  rolled_back_unhealthy: 'identical unhealthy rollbacks',
  heal_exhausted: 'identical self-heal failures',
};

// A History record's identity across a refresh.
function historyEntryKey(rec) {
  return String(rec.id || rec.timestamp);
}

// The key of the entry that stays open over records, '' once its record is gone.
function keptEntry(key, records) {
  return records.some((rec) => historyEntryKey(rec) === key) ? key : '';
}

// ADR-0056: a standing failure is stored once with its occurrence count; null when it happened once.
function repeatNote(rec) {
  const count = (rec && rec.repeat_count) || 0;
  if (count < 2) return null;
  const noun = AUDIT_FOLD_NOUN[rec.status] || 'identical outcomes';
  const span = rec.first_seen ? fullTime(rec.first_seen) + ' → ' + fullTime(rec.timestamp) : '';
  return {
    count: count,
    label: '\u00d7' + count,
    title: count + ' ' + noun + (span ? ', ' + span : ''),
  };
}

// Below this the summary line would hide more than it saves.
const AUDIT_FOLD_MIN = 3;

// Lower because an incident row is two lines (status + error).
const AUDIT_FOLD_INCIDENT_MIN = 2;

// The deploy-history counterpart of foldPhases (ADR-0033): newest always its own line, runs of AUDIT_FOLD_MIN+ identical routine outcomes fold,
// the record below an incident stays expanded as its context, and an incident itself is only folded for its identical repeats (same status and error).
// Items: {kind:'record', record} | {kind:'run', status, records}
function foldAuditRecords(records) {
  const recs = records || [];
  const routine = function (i) {
    return AUDIT_BAD_STATUSES.indexOf(recs[i].status) === -1;
  };
  const sameIncident = function (a, b) {
    return recs[a].status === recs[b].status && (recs[a].error || '') === (recs[b].error || '');
  };
  const items = [];
  const record = function (i) {
    items.push({ kind: 'record', record: recs[i] });
  };
  const foldOrList = function (from, to, min) {
    if (to - from >= min) {
      items.push({ kind: 'run', status: recs[from].status, records: recs.slice(from, to) });
      return;
    }
    for (let s = from; s < to; s++) record(s);
  };

  let afterIncident = false;
  let i = 0;
  while (i < recs.length) {
    if (!routine(i)) {
      let j = i + 1;
      while (j < recs.length && !routine(j) && sameIncident(i, j)) j++;
      record(i);
      foldOrList(i + 1, j, AUDIT_FOLD_INCIDENT_MIN);
      afterIncident = true;
      i = j;
      continue;
    }
    if (i === 0) {
      record(i);
      i++;
      continue;
    }
    // The first of the run stays expanded when it follows an incident.
    let j = i;
    while (j < recs.length && routine(j) && recs[j].status === recs[i].status) j++;
    let k = i;
    if (afterIncident) {
      record(k);
      k++;
      afterIncident = false;
    }
    foldOrList(k, j, AUDIT_FOLD_MIN);
    i = j;
  }
  return items;
}

// Incidents, pending and live rows never fold.
const DEPLOY_FOLD_STATUSES = [STATUS.SUCCESS, STATUS.HEALED];

// Computed per render, never stored; the key is the oldest member's so it survives new rows on top.
// Returns [{lead, members, key, expanded}] with indexes into rows.
function foldDeployRows(rows, expanded) {
  const foldable = function (r) {
    return DEPLOY_FOLD_STATUSES.indexOf(r.status) !== -1;
  };
  const same = function (a, b) {
    return a.stack === b.stack && a.host === b.host && a.status === b.status && a.kind === b.kind;
  };
  const runs = [];
  let i = 0;
  while (i < rows.length) {
    let j = i + 1;
    if (foldable(rows[i])) {
      while (j < rows.length && same(rows[i], rows[j])) j++;
    }
    if (j - i >= AUDIT_FOLD_MIN) {
      const members = [];
      for (let m = i + 1; m < j; m++) members.push(m);
      const key = rows[j - 1].key;
      const open = members.some(function (m) {
        return rows[m].open;
      });
      runs.push({
        lead: i,
        members: members,
        key: key,
        expanded: open || !!(expanded && expanded.has(key)),
      });
    }
    i = j;
  }
  return runs;
}

function deployFoldLabel(count, status, stack, oldestTs, newestTs, nowMs) {
  const noun = AUDIT_FOLD_NOUN[status] || 'deploys';
  return (
    '\u21bb ' +
    count +
    ' more ' +
    noun +
    ' of ' +
    stack +
    ' \u00b7 ' +
    phaseSince(oldestTs, nowMs) +
    ' \u2013 ' +
    phaseSince(newestTs, nowMs)
  );
}

function deployDayKey(ts) {
  const d = new Date(ts);
  return d.getFullYear() + '-' + (d.getMonth() + 1) + '-' + d.getDate();
}

const DAY_MONTHS = [
  'Jan',
  'Feb',
  'Mar',
  'Apr',
  'May',
  'Jun',
  'Jul',
  'Aug',
  'Sep',
  'Oct',
  'Nov',
  'Dec',
];

function deployDayLabel(ts, nowMs) {
  const d = new Date(ts);
  const now = new Date(nowMs);
  if (deployDayKey(ts) === deployDayKey(now.getTime())) return 'Today';
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1);
  if (deployDayKey(ts) === deployDayKey(yesterday.getTime())) return 'Yesterday';
  return dayMonth(d, now);
}

// `17 Nov`, plus the year when it is not the current one.
function dayMonth(d, now) {
  const base = d.getDate() + ' ' + DAY_MONTHS[d.getMonth()];
  return d.getFullYear() === now.getFullYear() ? base : base + ' ' + d.getFullYear();
}

// Null for non-terminal statuses and a missing stack (T2.8).
function deployAnnouncement(status, stack) {
  if (!stack) return null;
  const phrase = {
    [STATUS.SUCCESS]: 'deployed successfully',
    [STATUS.HEALED]: 'self-healed',
    [STATUS.FAILED]: 'deploy failed',
    [STATUS.ROLLED_BACK]: 'deploy failed, rolled back',
    [STATUS.ROLLED_BACK_UNHEALTHY]: 'rolled back, still unhealthy',
    [STATUS.HEAL_EXHAUSTED]: 'self-heal failed',
    [STATUS.REMOVED]: 'removed from the deploy set',
  }[status];
  return phrase ? stack + ' ' + phrase : null;
}

// Run-level phases (invariant 4, ADR-0034, ADR-0060), not Compose projects: their rows get no container-logs button and no roster jump.
const PSEUDO_STACKS = ['_nixos', '_config', '_project_dir'];

function isPseudoStack(name) {
  return PSEUDO_STACKS.indexOf(name) !== -1;
}

// Identity is the element, and DOM-free: it only calls the functions it was handed.
function makeSurfaceRegistry() {
  const surfaces = [];
  return {
    add: function (record) {
      surfaces.push(record);
    },
    closeOthers: function (surface) {
      surfaces.forEach(function (s) {
        if (s.surface !== surface && s.isOpen()) s.close();
      });
    },
    anyOpen: function () {
      return surfaces.some(function (s) {
        return s.isOpen();
      });
    },
  };
}

const STACK_TAB = Object.freeze({
  containers: 'containers',
  history: 'history',
  logs: 'logs',
  setup: 'setup',
});

function stackDefaultTab(entry) {
  if (entry.disabled) return STACK_TAB.setup;
  if (entry.held) return STACK_TAB.history;
  if (!entry.last_status) return STACK_TAB.setup;
  if (AUDIT_BAD_STATUSES.indexOf(entry.last_status) !== -1 || entry.last_status === STATUS.HEALED) {
    return STACK_TAB.history;
  }
  return STACK_TAB.containers;
}

// Always the same four, so the strip never changes shape.
function stackTabs(entry, health) {
  const services = (health && health.services) || [];
  return [
    {
      id: STACK_TAB.containers,
      label: 'Containers',
      count: services.length || null,
      bad: services.some(function (s) {
        return healthClass(s) === HEALTH.UNHEALTHY;
      }),
    },
    {
      id: STACK_TAB.history,
      label: 'History',
      count: null,
      bad: !!entry.held || AUDIT_BAD_STATUSES.indexOf(entry.last_status) !== -1,
    },
    { id: STACK_TAB.logs, label: 'Logs', count: null, bad: false },
    { id: STACK_TAB.setup, label: 'Setup', count: null, bad: false },
  ];
}

const NOT_KNOWN = 'not known';

const SETUP_ROLLBACK = Object.freeze({
  always: 'skipper puts the old version back and holds the change.',
  never: 'The new version stays running; skipper does not roll this stack back.',
  patch_only:
    'skipper puts the old version back only for a patch update; otherwise the new version stays running.',
});

// autosyncOn null = not known (a peer reports none); self = a stack of this host.
function setupAutosyncRow(entry, autosyncOn, self) {
  const row = { id: 'autosync', label: 'Autosync', on: !!autosyncOn, switchable: false, note: '' };
  if (entry.disabled) return { ...row, text: 'Parked in Git (disabled: true).' };
  if (autosyncOn === null) return { ...row, text: NOT_KNOWN };
  return {
    ...row,
    text: autosyncOn ? 'On: pushes deploy by themselves' : 'Paused: pushes wait',
    switchable: self,
    note: self ? 'A pause set here lasts until skipper restarts.' : '',
  };
}

function setupCommandsRow(id, label, commands, none) {
  return commands && commands.length ? { id, label, commands } : { id, label, text: none };
}

function setupRolloutRow(rollout) {
  const row = { id: 'rollout', label: 'Rollout without downtime' };
  const services = (rollout && rollout.services) || [];
  return services.length
    ? { ...row, services }
    : { ...row, text: 'Off: containers are replaced in place.' };
}

const SETUP_NOT_SENT_PARKED = ['pre_deploy', 'post_deploy', 'rollout', 'compare'];
const SETUP_COMPARE = Object.freeze({
  true: 'On: image, settings, limits, networks, the services and their number. skipper reports a difference and corrects nothing.',
  false: 'Off: skipper does not compare this stack.',
});

// What the Setup tab states, as data; see UI_SPEC.md "Stack detail panel".
function setupRows(entry, autosyncOn, self) {
  const hooks = entry.hooks || {};
  // Only an entry with a rollback policy carries self-heal and dependencies too.
  const known = Object.prototype.hasOwnProperty.call(SETUP_ROLLBACK, entry.rollback);
  const waits = (entry.depends_on || []).join(', ') || 'No other stack.';
  const heal = entry.self_heal
    ? 'On: skipper corrects the stack when it stays unhealthy.'
    : 'Off: skipper reports it and leaves it alone.';
  const rows = [
    setupAutosyncRow(entry, autosyncOn, self),
    setupCommandsRow(
      'pre_deploy',
      'Before a deploy',
      hooks.pre_deploy,
      'Nothing runs before a deploy.',
    ),
    setupCommandsRow(
      'post_deploy',
      'After a deploy',
      hooks.post_deploy,
      'Nothing runs after a deploy.',
    ),
    {
      id: 'rollback',
      label: 'If a new version fails',
      text: known ? SETUP_ROLLBACK[entry.rollback] : NOT_KNOWN,
    },
    { id: 'self_heal', label: 'Self-heal', text: known ? heal : NOT_KNOWN },
    {
      id: 'compare',
      label: 'Compared with the last deploy',
      text: SETUP_COMPARE[entry.deviation_check] || NOT_KNOWN,
    },
    setupRolloutRow(entry.rollout),
    { id: 'depends_on', label: 'Waits for', text: known ? waits : NOT_KNOWN },
    { id: 'triggers', label: 'What triggers a deploy', entry },
  ];
  if (!entry.disabled) return rows;
  // A parked entry carries only its name.
  return rows.map((row) =>
    SETUP_NOT_SENT_PARKED.includes(row.id)
      ? { id: row.id, label: row.label, text: NOT_KNOWN }
      : row,
  );
}

// ADR-0062.
const HELD_RELEASE = 'A new push, a revert or one retry releases it.';

function verdictLine(kind, tone, head, text, sub, action) {
  return { kind, tone, head, text, sub: sub || '', action: action || null };
}

const DEPLOY_TAB = Object.freeze({
  changes: 'changes',
  drift: 'drift',
  output: 'output',
  commits: 'commits',
});

// ADR-0063; the before-start stages touched no container, so the running version stays.
const DEPLOY_STAGE =
  /^(docker compose (?:up|pull|build)|health check|post_deploy hook|pre_deploy hook \d+ \(".*?"\)|rollout(?: \S+)?): /;
const BEFORE_START_STAGE = /^(docker compose (?:pull|build)|pre_deploy hook|rollout$)/;
const ROLLED_BACK_SUFFIX = ' (rolled back to previous version)';
const ROLLBACK_UNHEALTHY = / \((restored version .*) \(rolled back but still unhealthy\)\)$/;
const ROLLBACK_FAILED = / \(rollback also failed: (.*)\)$/;
const ROLLBACK_OUTCOME_FAILED = 'failed';
const EXIT_STATUS_PREFIX = /^exit status \d+: /;

function deployFailure(error) {
  let rest = error || '';
  let rollback = '';
  let restored = '';
  let m;
  if (rest.endsWith(ROLLED_BACK_SUFFIX)) {
    rollback = 'ok';
    rest = rest.slice(0, -ROLLED_BACK_SUFFIX.length);
  } else if ((m = rest.match(ROLLBACK_UNHEALTHY))) {
    rollback = 'unhealthy';
    restored = m[1];
    rest = rest.slice(0, m.index);
  } else if ((m = rest.match(ROLLBACK_FAILED))) {
    rollback = ROLLBACK_OUTCOME_FAILED;
    restored = m[1];
    rest = rest.slice(0, m.index);
  }
  const stage = rest.match(DEPLOY_STAGE);
  const phase = stage ? stage[1] : '';
  const cause = (stage ? rest.slice(stage[0].length) : rest).replace(EXIT_STATUS_PREFIX, '');
  return {
    phase: phase,
    cause: cause,
    beforeStart: BEFORE_START_STAGE.test(phase),
    rollback: rollback,
    restored: restored,
  };
}

function driftNames(drift) {
  return (drift || [])
    .map(function (d) {
      return d.name + (d.status ? ' (' + d.status + ')' : '');
    })
    .join(', ');
}

function rollbackTarget(evt) {
  const images = evt.image_changes || [];
  if (images.length === 1 && images[0].old) {
    return images[0].service + ' ' + shortImageTag(images[0].old);
  }
  return 'the previous version';
}

function failedAt(f) {
  return f.phase ? f.phase + ' failed: ' + f.cause : f.cause;
}

const DEPLOY_BLOCKED = /^dependency (.+) failed this run$/;

function deployRowCause(status, error, queueReason) {
  switch (status) {
    case STATUS.FAILED:
    case STATUS.ROLLED_BACK:
    case STATUS.ROLLED_BACK_UNHEALTHY:
      return error ? failedAt(deployFailure(error)) : '';
    case STATUS.BLOCKED: {
      if (queueReason) return queueReason;
      const dep = (error || '').match(DEPLOY_BLOCKED);
      return dep ? 'blocked by ' + dep[1] : error || 'blocked';
    }
    case STATUS.QUEUED: {
      const scope = { stack: ' for this stack', global: ' for every stack' }[queueReason] || '';
      return 'autosync paused' + scope;
    }
    default:
      return '';
  }
}

const DEPLOY_HELD = 'The change is held. ' + HELD_RELEASE;

// ctx.hold: HOLD.active (the stack's hold is this event's), HOLD.released (it is gone: drop the sentence), else unknown (a peer's, shown as recorded).
const HOLD = Object.freeze({ active: 'active', released: 'released' });

function heldSentence(ctx) {
  return ctx.hold === HOLD.released ? '' : DEPLOY_HELD;
}

function withHold(ctx, line) {
  if (ctx.hold === HOLD.active) line.action = { kind: 'retry' };
  return line;
}

function joinSub(lead, tail) {
  return lead && tail ? lead + ' ' + tail : lead || tail;
}

function deployOutcomeVerdict(evt, ctx) {
  const f = deployFailure(evt.error);
  switch (evt.status) {
    case STATUS.FAILED: {
      const head = f.phase ? 'Failed at ' + f.phase + '.' : 'Failed.';
      let sub = '';
      if (!f.phase) {
        // Config, project-dir or hashing failure: no container step, no hold.
      } else if (f.beforeStart) {
        sub =
          'Nothing was touched; the running version stays. skipper retries after a backoff and holds the change after the third failure.';
      } else if (f.rollback === ROLLBACK_OUTCOME_FAILED) {
        sub = joinSub('The rollback failed too: ' + f.restored + '.', heldSentence(ctx));
      } else {
        sub = joinSub('The new containers are left running.', heldSentence(ctx));
      }
      return withHold(ctx, verdictLine('failed', 'danger', head, f.cause, sub));
    }
    case STATUS.ROLLED_BACK:
      return withHold(
        ctx,
        verdictLine(
          'rolled_back',
          'rollback',
          'Rolled back to ' + rollbackTarget(evt) + '.',
          failedAt(f),
          joinSub(
            'The previous version is running' + (evt.health_gated ? ' and healthy' : '') + '.',
            heldSentence(ctx),
          ),
        ),
      );
    case STATUS.ROLLED_BACK_UNHEALTHY:
      return withHold(
        ctx,
        verdictLine(
          'rolled_back',
          'danger',
          'Rolled back, but the restored version is unhealthy too.',
          failedAt(f),
          joinSub(f.restored ? f.restored + '.' : '', heldSentence(ctx)),
        ),
      );
    case STATUS.BLOCKED: {
      const dep = (evt.error || '').match(DEPLOY_BLOCKED);
      if (!dep) return verdictLine('blocked', 'warn', 'Not deployed.', evt.error || '');
      return verdictLine(
        'blocked',
        'warn',
        'Not deployed.',
        'It depends on ' + dep[1] + ', which failed in this run.',
        'It deploys with the next run once ' + dep[1] + ' succeeds.',
      );
    }
    case STATUS.QUEUED: {
      const scope = { stack: ' for this stack', global: ' for every stack' }[ctx.queueReason] || '';
      return verdictLine(
        'queued',
        'muted',
        'Waiting.',
        'Autosync is paused' + scope + '.',
        'Resume autosync to apply this change.',
      );
    }
    case STATUS.HEALED: {
      const names = driftNames(evt.heal_drift);
      return verdictLine(
        'healed',
        'muted',
        names ? 'Self-heal restarted ' + names + '.' : 'Self-heal restored drifted containers.',
        'No git change, so there is no diff.',
      );
    }
    case STATUS.HEAL_EXHAUSTED: {
      const names = driftNames(evt.heal_drift);
      return verdictLine(
        'healed',
        'danger',
        'Self-heal gave up.',
        names
          ? names + ' kept drifting after repeated restarts.'
          : 'The containers kept drifting after repeated restarts.',
      );
    }
    case STATUS.HELD:
      return withHold(
        ctx,
        verdictLine(
          'held',
          'danger',
          'Held.',
          evt.error || '',
          ctx.hold === HOLD.released ? '' : HELD_RELEASE,
        ),
      );
    default:
      return null;
  }
}

// UI_SPEC.md "Rollback linkage".
function deployVerdict(evt, ctx) {
  const lines = [];
  const outcome = deployOutcomeVerdict(evt, ctx || {});
  if (outcome) lines.push(outcome);
  if (evt.follows_rollback) {
    lines.push(
      verdictLine(
        'after_rollback',
        'rollback',
        'Retry after a rollback.',
        'This success redeploys a change that was rolled back.',
        '',
        { kind: 'rollback', id: evt.rollback_event_id ? String(evt.rollback_event_id) : '' },
      ),
    );
  }
  if ((evt.repeat_count || 0) >= 2) {
    lines.push(
      verdictLine(
        'repeat',
        'muted',
        '×' + evt.repeat_count,
        evt.first_seen ? 'since ' + fullTime(evt.first_seen) + '.' : '',
      ),
    );
  }
  return lines;
}

// A peer's audit record carries the count where a local event carries the list.
function changedFileCount(evt) {
  const f = evt.changed_files;
  return typeof f === 'number' ? f : (f || []).length;
}

function deployTabs(evt, o) {
  const tabs = [];
  const drift = evt.heal_drift || [];
  if (evt.status === STATUS.HEALED || evt.status === STATUS.HEAL_EXHAUSTED) {
    if (drift.length) {
      tabs.push({ id: DEPLOY_TAB.drift, label: 'Drift', count: drift.length, bad: false });
    }
  } else if (evt.has_diffs || changedFileCount(evt)) {
    const files = changedFileCount(evt);
    tabs.push({ id: DEPLOY_TAB.changes, label: 'Changes', count: files || null, bad: false });
  }
  if (evt.error && AUDIT_BAD_STATUSES.indexOf(evt.status) !== -1) {
    tabs.push({ id: DEPLOY_TAB.output, label: 'Output', count: null, bad: true });
  }
  const commits = (o && o.commits) || 0;
  if (commits > 1) {
    tabs.push({ id: DEPLOY_TAB.commits, label: 'Commits', count: commits, bad: false });
  }
  return tabs;
}

function diffStat(diff) {
  const stat = { add: 0, del: 0 };
  (diff || '').split('\n').forEach(function (line) {
    const cls = classifyDiffLine(line);
    if (cls === 'diff-add') stat.add++;
    else if (cls === 'diff-del') stat.del++;
  });
  return stat;
}

// Status 0 means the request never reached the server; a proxy's HTML error page is not a reason.
function retryRefusalText(status, contentType, body) {
  if (!status) return "Retry didn't reach the server. Check the connection and try again.";
  const plain = /^text\/plain\b/i.test(contentType || '');
  const reason = plain ? (body || '').trim().replace(/\.$/, '') : '';
  return reason ? 'Retry refused: ' + reason + '.' : 'Retry refused (HTTP ' + status + ').';
}

// createStore wraps a Web Storage that may be missing or throw (blocked cookies, private mode, quota).
// Writes land in memory first, so the page keeps its choices for the session even when storage refuses them.
function createStore(getStorage) {
  const mem = new Map(); // key -> string, or null for a removal
  const storage = function () {
    try {
      return getStorage() || null;
    } catch {
      return null;
    }
  };
  return {
    get: function (key) {
      if (mem.has(key)) return mem.get(key);
      try {
        const st = storage();
        return st ? st.getItem(key) : null;
      } catch {
        return null;
      }
    },
    set: function (key, value) {
      mem.set(key, String(value));
      try {
        const st = storage();
        if (st) st.setItem(key, String(value));
      } catch {
        // memory copy keeps the session consistent
      }
    },
    remove: function (key) {
      mem.set(key, null);
      try {
        const st = storage();
        if (st) st.removeItem(key);
      } catch {
        // memory tombstone keeps the session consistent
      }
    },
  };
}

// The app's one persisted-preferences store (a global for the view scripts).
// eslint-disable-next-line no-unused-vars
const store = createStore(function () {
  return window.localStorage;
});

// Global notice bar (P7): one notice at a time, the first due one in this order; 'none' is the settled empty state.
const NOTICE_PRIORITY = Object.freeze(['update', 'whatsnew', 'theme']);
function activeNotice(due) {
  return (
    NOTICE_PRIORITY.find(function (name) {
      return !!(due && due[name]);
    }) || 'none'
  );
}

const DEVIATION_WORDS = Object.freeze({
  image: 'other image',
  build: 'same tag, other build',
  settings: 'other settings',
  limits: 'limits changed',
  networks: 'networks changed',
  missing: 'missing',
  extra: 'not in the deploy',
  count: 'other number',
});

// Items by service: lines go under a listed container's row, rowless services need their own.
function changedServices(deviation, services) {
  const byName = new Map();
  ((deviation && deviation.items) || []).forEach(function (item) {
    byName.set(item.service, (byName.get(item.service) || []).concat(item));
  });
  const listed = new Set(
    services.map(function (s) {
      return s.name;
    }),
  );
  const lines = {};
  const rowless = [];
  byName.forEach(function (items, service) {
    if (listed.has(service)) lines[service] = items;
    else rowless.push({ service: service, items: items });
  });
  return { lines: lines, rowless: rowless };
}

const COMPARE_TONES = Object.freeze({
  same: 'ok',
  waiting: 'warn',
  different: 'accent',
  'last known': 'muted',
});

// Words that explain themselves better than the compare word does.
const COMPARE_HINTS = Object.freeze({
  deploying: 'Being deployed right now, not compared meanwhile.',
  'never deployed': 'The next run deploys it.',
  parked: 'Nothing is asked for, nothing runs.',
  stopped: 'Nothing runs, so nothing is compared.',
  'last known': 'This is what its host reported last.',
});

// A lost or parked stack has nothing pending to speak of, whatever it still differs in.
function compareHint(state, canDiff) {
  if (canDiff && state.compare === 'different') return 'Changed on the host.';
  if (canDiff && state.compare === 'waiting') return 'Not applied yet.';
  if (COMPARE_HINTS[state.word]) return COMPARE_HINTS[state.word];
  if (state.compare === 'waiting') return 'The last deploy did not bring it live.';
  return 'Nothing differs.';
}

const BUILD_SEPARATOR = ', build ';

// An empty `new` is a removed service: Git asks for no version of it.
function askedVersion(entry, service, running) {
  const bySvc = function (i) {
    return i.service === service;
  };
  const change = ((entry.pending_change && entry.pending_change.image_changes) || []).find(bySvc);
  if (change) return shortImageTag(change.new);
  const moved = ((entry.deviation && entry.deviation.items) || []).find(function (i) {
    return bySvc(i) && (i.kind === 'image' || i.kind === 'build');
  });
  // A `build` item reads "<image>, build <id>" (internal/deviation).
  return moved ? shortImageTag(moved.deployed.split(BUILD_SEPARATOR)[0]) : running;
}

// A changed service that is not running (`missing`) still counts into the total.
function changedNote(entry, services) {
  const names = new Set(
    services.concat(entry.deviation.items).map(function (s) {
      return s.name || s.service;
    }),
  );
  return deviationServices(entry) + ' of ' + names.size + ' changed on the host';
}

function runningSide(entry, health) {
  const services = (health && health.services) || [];
  const n = services.length;
  if (!n || stateHealth(health) === HEALTH.STOPPED)
    return { version: '', more: 0, note: 'nothing' };
  let note = n === 1 ? '1 container' : n + ' containers';
  if (hasDeviation(entry)) note = changedNote(entry, services);
  return { version: shortImageTag(services[0].image), more: n - 1, note: note };
}

function askedSide(entry, word, services) {
  const lead = services[0] || { name: '', image: '' };
  const commit =
    (entry.held && entry.held.commit) ||
    (entry.pending_change && entry.pending_change.commit) ||
    entry.last_commit;
  const version = askedVersion(entry, lead.name, shortImageTag(lead.image));
  let note = '';
  if (word === 'parked') note = 'nothing: parked in Git';
  else if (word === 'never deployed') note = 'this stack, not deployed yet';
  else if (!commit && !version) note = 'nothing yet';
  const more = Math.max(services.length - 1, 0);
  return { version: version, more: more, sha: shortSHA(commit), note: note };
}

// Git against what runs; c is stackState's input, state its result.
function gitRunningFact(c, state) {
  const entry = c.entry;
  const services = (c.health && c.health.services) || [];
  const canDiff = hasDeviation(entry) || !!entry.pending_change;
  return {
    word: state.compare,
    tone: COMPARE_TONES[state.compare],
    git: askedSide(entry, state.word, services),
    runs: runningSide(entry, c.health),
    hint: compareHint(state, canDiff),
    canDiff: canDiff,
  };
}

const WAITS_FOR_STACK = 'It deploys by itself once the stack it waits for has succeeded.';
// What happens to a waiting change next, by `pending_change.kind`.
const PENDING_NEXT = Object.freeze({
  paused: 'It deploys when you resume.',
  blocked: WAITS_FOR_STACK,
  waiting: WAITS_FOR_STACK,
  held: 'It failed and is held: Retry once applies exactly this again; a fix or a revert in Git replaces it.',
  retrying: 'The last try failed before any container was touched; skipper tries again by itself.',
});

function differenceSentence(entry, host) {
  const change = entry.pending_change;
  const next =
    change && Object.prototype.hasOwnProperty.call(PENDING_NEXT, change.kind)
      ? ' ' + PENDING_NEXT[change.kind]
      : '';
  if (change && hasDeviation(entry)) {
    return {
      lead: 'Both.',
      sentence:
        'Git is ahead by one change that is not applied yet, and the running containers were changed on the host.' +
        next +
        ' ' +
        putBack(entry).both,
    };
  }
  if (change) {
    return { lead: 'Git is ahead.', sentence: 'This change is in Git but not applied yet.' + next };
  }
  if (!hasDeviation(entry)) return { sentence: '' };
  const count = deviationServices(entry);
  return {
    lead: 'Running is off.',
    sentence:
      'Git and the last deploy agree, but ' +
      (count === 1 ? '1 service was' : count + ' services were') +
      ' changed on ' +
      (host || 'the host') +
      '. skipper corrects nothing by itself; ' +
      putBack(entry).off +
      ' To keep the change, put it into Git.',
  };
}

function differenceGit(change, detail) {
  if (!detail) return { commit: change.commit || '', imageChanges: change.image_changes || [] };
  const files = detail.file_changes || [];
  const diffs = Object.assign({}, detail.diffs);
  // A changed file without a diff (binary, say) is still listed.
  files.forEach((f) => (diffs[f.file] = diffs[f.file] || ''));
  return {
    count: Object.keys(diffs).length,
    files: files,
    diffs: diffs,
    commits: detail.commits || null,
    base: detail.base || '',
    commit: detail.commit || change.commit || '',
    imageChanges: detail.image_changes || [],
  };
}

// The two lines of a deviation's small diff; `context` is an unmarked line above them.
function deviationLines(item) {
  const was = 'skipper deployed ' + item.deployed;
  const is = 'runs ' + item.running;
  switch (item.kind) {
    case 'extra':
      return { minus: '', plus: is, context: '' };
    case 'missing':
      return { minus: 'no container exists', plus: '', context: was };
    case 'settings':
      return { minus: 'the settings skipper deployed', plus: 'other settings', context: '' };
    default:
      return { minus: was, plus: is, context: '' };
  }
}

const STAYS_NOTE = 'Stays until this container is recreated.';
const PUT_BACK_NOTE = 'The next deploy of this stack puts it back.';

function differenceRunning(deviation, fmt, nowMs) {
  return {
    since: deviation.since ? fmt.ago(Date.parse(deviation.since), nowMs) : '',
    items: deviation.items.map(function (item) {
      return {
        service: item.service,
        word: DEVIATION_WORDS[item.kind] || item.kind,
        ...deviationLines(item),
        note: item.stays ? STAYS_NOTE : PUT_BACK_NOTE,
      };
    }),
  };
}

// The difference view: detail is the pending endpoint's answer or null; ctx is {host, fmt, nowMs}.
function differenceModel(entry, detail, ctx) {
  return Object.assign(differenceSentence(entry, ctx.host), {
    git: entry.pending_change ? differenceGit(entry.pending_change, detail) : null,
    running: hasDeviation(entry) ? differenceRunning(entry.deviation, ctx.fmt, ctx.nowMs) : null,
  });
}

// The groups of the Updates view, in the order shown; see docs/dev/ui-design-concept.md "Updates".
const UPDATE_GROUPS = Object.freeze([
  { key: 'small', title: 'Small updates', note: '' },
  { key: 'major', title: 'Major: read first', note: 'may need a manual step' },
  { key: 'unknown', title: 'Not known', note: 'the check failed' },
  { key: 'hidden', title: 'Hidden by your rules', note: 'set in Git' },
]);
const UPDATES_NOTICE =
  'skipper only reports updates. An update is a change in Git: once the new tag is merged, it deploys like any push.';

function byName(a, b) {
  return a.localeCompare(b, 'en', { numeric: true });
}

// The [stack, service, value] triples of a snapshot map, ordered by stack and service.
function serviceRows(map) {
  const rows = [];
  Object.keys(map || {})
    .sort(byName)
    .forEach(function (stack) {
      Object.keys(map[stack])
        .sort(byName)
        .forEach(function (service) {
          rows.push([stack, service, map[stack][service]]);
        });
    });
  return rows;
}

// The small and major entries of one service; release notes belong to the tag offered first.
function updateEntries(base, upd) {
  const { near, level, major, rebuilt } = updateFacts(upd);
  const notes = upd.release_notes || '';
  const entry = function (word, target, releaseNotes) {
    return Object.assign({}, base, {
      running: upd.running || '',
      target: target,
      word: word,
      releaseNotes: releaseNotes,
    });
  };
  const out = {};
  if (near) out.small = entry(level || 'update', near, notes);
  else if (rebuilt) out.small = entry('rebuilt', upd.running || '', '');
  if (major) out.major = entry('major', major, near ? '' : notes);
  return out;
}

// Whether an update_notes line is about an update this service still has.
function describesUpdate(line, upd) {
  if (!line || !upd) return false;
  const { small, major } = updateEntries({}, upd);
  return [small, major].some((e) => !!e && e.target === line.target);
}

function addHostUpdates(rows, h, roster, fmt, nowMs) {
  const snap = h.updates;
  serviceRows(snap.stacks).forEach(function ([stack, service, upd]) {
    const found = roster.find(function (e) {
      return e.name === stack;
    });
    const entries = updateEntries(
      {
        host: h.host,
        stack: stack,
        service: service,
        entryRollback: (found && found.rollback) || '',
        entryHooks: found ? found.hooks || {} : null,
      },
      upd,
    );
    if (entries.small) rows.small.push(entries.small);
    if (entries.major) rows.major.push(entries.major);
  });
  serviceRows(snap.failed).forEach(function ([stack, service, lastGood]) {
    const text = lastGood
      ? 'Last good check ' + fmt.ago(Date.parse(lastGood), nowMs)
      : 'No good check yet';
    rows.unknown.push({ host: h.host, stack: stack, service: service, text: text });
  });
  serviceRows(snap.hidden).forEach(function ([stack, service, hidden]) {
    const limit = hidden.limit ? ' (' + hidden.limit + ')' : '';
    const text = hidden.tag + ' is hidden by update_check.' + hidden.rule + limit;
    rows.hidden.push({ host: h.host, stack: stack, service: service, text: text });
  });
}

function updatesHead(rows, hosts, fmt, nowMs) {
  const parts = [];
  const small = rows.small.length;
  if (small) parts.push(small + (small === 1 ? ' small update' : ' small updates'));
  if (rows.major.length) parts.push(rows.major.length + ' major to read first');
  // Go's zero time parses to a negative number.
  const checked = hosts
    .map(function (h) {
      return Date.parse(h.updates && h.updates.checked_at);
    })
    .filter(function (ms) {
      return ms > 0;
    });
  if (checked.length) parts.push('checked ' + fmt.ago(Math.min(...checked), nowMs));
  return parts.join(' · ');
}

// Hosts with stacks but no snapshot, beside at least one host that has one.
function uncheckedHosts(hosts, rosterByHost) {
  if (!hosts.some((h) => h.updates)) return [];
  return hosts.filter((h) => !h.updates && (rosterByHost[h.host] || []).length).map((h) => h.host);
}

function updatesNotices(failed, unchecked) {
  const notices = [UPDATES_NOTICE];
  if (failed) {
    const what =
      failed === 1
        ? '1 image could not be checked. It is'
        : failed + ' images could not be checked. They are';
    notices.push(what + ' listed as “not known” below, not as up to date.');
  }
  if (unchecked.length) {
    const whose = unchecked.length === 1 ? 'its' : 'their';
    notices.push(
      `No update check has run on ${unchecked.join(', ')}, so ${whose} images are not listed here.`,
    );
  }
  return notices;
}

function updatesEmpty(groups, hosts, rosterByHost, unchecked) {
  const anyStack =
    groups.length > 0 ||
    hosts.some(function (h) {
      return (rosterByHost[h.host] || []).length > 0;
    });
  if (!anyStack) return { text: 'No stack, no updates', sub: '' };
  if (!hosts.some((h) => h.updates)) {
    return {
      text: 'No update check has run',
      sub: 'The update check is off or has not finished its first run.',
    };
  }
  if (groups.length || unchecked.length) return null;
  return { text: 'Everything is up to date', sub: 'No newer image for any running service.' };
}

// The content of the Updates view; perHost lists {host, self, reachable, updates}, fmt is stackState's.
function updatesModel(perHost, rosterByHost, nowMs, fmt) {
  const hosts = perHost
    .filter((h) => h.reachable)
    .sort((a, b) => Number(b.self) - Number(a.self) || byName(a.host, b.host));
  const rows = { small: [], major: [], unknown: [], hidden: [] };
  hosts.forEach(function (h) {
    if (h.updates) addHostUpdates(rows, h, rosterByHost[h.host] || [], fmt, nowMs);
  });
  const groups = UPDATE_GROUPS.filter((g) => rows[g.key].length).map((g) =>
    Object.assign({}, g, { entries: rows[g.key] }),
  );
  const unchecked = uncheckedHosts(hosts, rosterByHost);
  return {
    head: updatesHead(rows, hosts, fmt, nowMs),
    notices: updatesNotices(rows.unknown.length, unchecked),
    groups: groups,
    empty: updatesEmpty(groups, hosts, rosterByHost, unchecked),
  };
}

// The Updates tab's count pill and accessible name.
function tabUpdates(n) {
  if (n <= 0) return { pill: '', label: 'Updates' };
  return { pill: n > 99 ? '99+' : String(n), label: 'Updates, ' + n + ' available' };
}

// The updates that ask something of the reader; unknown and hidden images do not count.
function updatesCount(model) {
  return model.groups
    .filter((g) => g.key === 'small' || g.key === 'major')
    .reduce((n, g) => n + g.entries.length, 0);
}

function updateKey(host, stack, service, group) {
  return [host, stack, service, group].join('/');
}

// The key of the stack's first entry that opens (a text line does not); '' without one.
function firstUpdateKey(model, host, stack) {
  for (const g of model.groups) {
    const e = g.entries.find((x) => x.host === host && x.stack === stack && !x.text);
    if (e) return updateKey(e.host, e.stack, e.service, g.key);
  }
  return '';
}

const MAJOR_WARNING = 'A major version can need a manual step.';

// What an update asks of the reader; a part without anything to say is ''.
function updateAdvice(entry) {
  const major = entry.releaseNotes
    ? MAJOR_WARNING + ' Read the release notes first.'
    : MAJOR_WARNING;
  return {
    apply:
      entry.word === 'rebuilt'
        ? 'The tag did not change, only the image behind it. skipper pulls only when the image reference changes in Git: pin the new digest or change the tag, then push.'
        : `Change the tag of ${entry.service} to ${entry.target} in the stack’s compose file in Git and push. skipper deploys it like any push.`,
    before: entry.entryHooks ? preDeployPoint(entry.entryHooks) : '',
    fails: rollbackPoint(entry.entryRollback, ''),
    know: entry.word === 'major' ? major : '',
  };
}

const NEEDS_WORDS = Object.freeze({
  not_read: 'not read',
  reading: 'reading…',
  nothing: 'nothing to do',
  todo: 'to do',
  unclear: 'unclear',
  no_notes: 'no notes',
  offline: 'reader offline',
});

function needsBy(line) {
  if (line.state === 'reading') return 'a model is reading the notes';
  if (line.rule && line.by_model) return 'rules + read by a model · may be wrong';
  if (line.rule) return 'by skipper’s rules';
  if (line.by_model) return 'read by a model · may be wrong';
  return 'no model involved';
}

function needsUnreadSentence(line) {
  const notes = line.notes || 0;
  if (!notes) return 'skipper has no list of the releases between the two versions.';
  const span =
    notes === 1
      ? '1 release lies between the two versions.'
      : notes + ' releases lie between the two versions.';
  const flagged = line.flagged || 0;
  if (!flagged) return line.rule ? span : span + ' skipper has no rule for this image.';
  // flagged counts notes with an upgrade word or a name of the stack.
  const found =
    flagged === 1
      ? 'contains upgrade words or names something of this stack'
      : 'contain upgrade words or name something of this stack';
  const whose = notes === 1 ? 'Its note' : flagged + ' of their notes';
  const them = flagged === 1 ? 'it' : 'them';
  return `${span} ${whose} ${found}. Read ${them} before you update.`;
}

// The release being read, counted over the releases that are asked about; null before the first.
function needsProgress(line) {
  const asking = (line && line.asking) || [];
  if (!asking.length) return null;
  const at = Math.min((line.progress || [0])[0], asking.length - 1);
  const tags = asking.filter((tag, i) => asking.indexOf(tag) === i);
  const n = tags.indexOf(asking[at]) + 1;
  return { n, of: tags.length, tag: asking[at], tags };
}

function needsReadingSentence(line) {
  const at = needsProgress(line);
  const what = at ? `Reading release notes ${at.n} of ${at.of}.` : 'Reading the release notes.';
  const sentence = what + ' You can leave; the result is kept.';
  // Steps of a model's earlier reading are being replaced, so only a rule's own count.
  const steps = line.rule && !line.by_model ? line.steps || 0 : 0;
  if (!steps) return sentence;
  const known =
    steps === 1 ? '1 step by skipper’s rules is' : `${steps} steps by skipper’s rules are`;
  return `${sentence} ${known} known already.`;
}

function needsSentence(line) {
  const steps = line.steps || 0;
  const ticked = `${line.done || 0} of ${steps} ticked.`;
  switch (line.state) {
    case 'reading':
      return needsReadingSentence(line);
    case 'todo':
      if (line.by_model) return `${steps} ${steps === 1 ? 'step' : 'steps'} to do. ${ticked}`;
      return [line.text, steps ? ticked : ''].filter(Boolean).join(' ');
    case 'nothing':
      if (!line.by_model) return line.text || '';
      return line.notes === 1
        ? '1 release note read. It names no step.'
        : `${line.notes} release notes read. None names a step.`;
    case 'not_read':
      return needsUnreadSentence(line);
    default:
      return line.text || '';
  }
}

function needsRun(state, hasModel, notes) {
  if (state === 'reading') return 'stop';
  // The server refuses a reading without a release; a peer of an older version sends no count.
  if (!hasModel || notes === 0) return null;
  if (state === 'offline') return 'retry';
  return ['not_read', 'unclear', 'nothing'].indexOf(state) === -1 ? null : 'read';
}

// What the reader is told about an update_notes line; null without one or for an unknown state.
function needsView(line, hasModel) {
  if (!line || !Object.prototype.hasOwnProperty.call(NEEDS_WORDS, line.state)) return null;
  return {
    state: line.state,
    word: NEEDS_WORDS[line.state],
    by: needsBy(line),
    sentence: needsSentence(line),
    action: {
      open: line.steps > 0 ? 'steps' : 'details',
      run: needsRun(line.state, hasModel, line.notes),
    },
  };
}

// The line the questions before a deploy add for one service; '' when there is nothing to say.
function needsConfirmLine(line, service, running, target) {
  if (!line || line.state === 'not_read') return '';
  if (!Object.prototype.hasOwnProperty.call(NEEDS_WORDS, line.state)) return '';
  const steps = line.steps || 0;
  const ticked = steps
    ? `, ${line.done || 0} of ${steps} ${steps === 1 ? 'step' : 'steps'} ticked`
    : '';
  let source = '';
  if (line.by_model) source = ' Read by a model; may be wrong.';
  else if (line.rule) source = ' By skipper’s rules.';
  const word = NEEDS_WORDS[line.state];
  return `Release notes of ${service} ${running} → ${target}: ${word}${ticked}.${source}`;
}

// Queued and blocked recur on every run until the stack deploys.
const WAITING_STATUSES = [STATUS.QUEUED, STATUS.BLOCKED];
const HEAL_STATUSES = [STATUS.HEALED, STATUS.HEAL_EXHAUSTED];
// What an entry is; `removed` spells like a status, so it is compared by name.
const PUSH_KIND = Object.freeze({
  push: 'push',
  removed: 'removed',
  heal: 'heal',
  nothing: 'nothing',
});

// See UI_SPEC "Activity: pushes". waiting maps a stack to its pending item; null = not known yet.
function pushesFrom(events, host, waiting) {
  const replaced = new Set(events.map((e) => e.supersedes_id).filter(Boolean));
  const all = events
    .filter((e) => e.status !== STATUS.HELD && !replaced.has(e.id))
    .sort((a, b) => a.id - b.id);
  const newest = {};
  all.forEach(function (e) {
    if (
      e.status !== STATUS.SKIPPED &&
      e.status !== STATUS.REMOVED &&
      !HEAL_STATUSES.includes(e.status)
    )
      newest[e.stack] = e.id;
  });
  const entries = new Map();
  const entryOf = function (id, kind, e) {
    if (!entries.has(id))
      entries.set(id, {
        id: id,
        host: host,
        run: e.run || 0,
        head: e.head || '',
        at: '',
        items: [],
        kind: kind,
      });
    return entries.get(id);
  };
  const idOf = function (e) {
    if (e.head) return host + ':' + e.head;
    return host + ':' + (e.run ? 'r' + e.run : 'e' + e.id);
  };
  const last = {}; // stack -> {event, id} of its latest deploy event that is not skipped
  const idle = []; // skipped events
  all.forEach(function (e) {
    if (e.status === STATUS.SKIPPED) {
      if (e.head) idle.push(e);
      return;
    }
    if (e.status === STATUS.REMOVED || HEAL_STATUSES.includes(e.status)) {
      const own = entryOf(
        host + ':e' + e.id,
        e.status === STATUS.REMOVED ? PUSH_KIND.removed : PUSH_KIND.heal,
        e,
      );
      own.items.push(e);
      own.at = e.timestamp;
      return;
    }
    const isNewest = newest[e.stack] === e.id;
    if (e.status === STATUS.DEPLOYING && !isNewest) return; // its outcome stands for it
    const prev = last[e.stack];
    const id = prev && continues(prev.event, e) ? prev.id : idOf(e);
    last[e.stack] = { event: e, id: id };
    const entry = entryOf(id, PUSH_KIND.push, e);
    const isWaiting = WAITING_STATUSES.includes(e.status);
    if (isWaiting && (!isNewest || (waiting && !waiting[e.stack]))) return; // overtaken or withdrawn
    entry.items = entry.items.filter((i) => i.stack !== e.stack);
    entry.items.push(e);
    const at = isWaiting && e.run ? new Date(e.run).toISOString() : e.timestamp;
    if (Date.parse(at) > (Date.parse(entry.at) || 0)) entry.at = at;
  });
  idle.forEach(function (e) {
    const id = host + ':' + e.head;
    const known = entries.get(id) || Array.from(entries.values()).find((x) => x.head === e.head);
    if (known && known.kind !== PUSH_KIND.nothing) return;
    const other = Array.from(entries.values()).some((x) => x.head && x.head !== e.head);
    if (!known && !other) return; // the first head seen: its push may just be out of the list
    const entry = entryOf(id, PUSH_KIND.nothing, e);
    if (!entry.items.length) entry.at = e.timestamp;
    if (!entry.items.some((i) => i.stack === e.stack)) entry.items.push(e);
  });
  return Array.from(entries.values())
    .filter((x) => x.items.length)
    .map(function (x) {
      x.items.sort((a, b) => itemRank(a) - itemRank(b) || a.stack.localeCompare(b.stack));
      return x;
    })
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at) || newestEventId(b) - newestEventId(a));
}

function newestEventId(entry) {
  return Math.max(...entry.items.map((i) => i.id));
}

// Pseudo stacks lead, in the order of PSEUDO_STACKS.
function itemRank(e) {
  const i = PSEUDO_STACKS.indexOf(e.stack);
  return i === -1 ? PSEUDO_STACKS.length : i;
}

// A stack that waited or failed stays with its push when the same commit is tried again under a later head.
function continues(prev, e) {
  const open = WAITING_STATUSES.includes(prev.status) || AUDIT_BAD_STATUSES.includes(prev.status);
  return open && !!e.commit && e.commit === prev.commit;
}

// ADR-0033's record in the shape pushesFrom reads: the commit has another name, the files are only a count.
function pushEventFromRecord(rec, fallbackId) {
  const own = {
    id: rec.id || fallbackId,
    commit: rec.commit_sha || '',
    changed_files: rec.changed_files || 0,
  };
  return Object.assign({}, rec, own);
}

// stack -> id of its newest deploy outcome; heals, removals and waiting do not count.
function newestDeploys(events) {
  const outcomes = [
    STATUS.SUCCESS,
    STATUS.FAILED,
    STATUS.ROLLED_BACK,
    STATUS.ROLLED_BACK_UNHEALTHY,
  ];
  const ids = {};
  events.forEach(function (e) {
    if (outcomes.includes(e.status) && !(ids[e.stack] > e.id)) ids[e.stack] = e.id;
  });
  return ids;
}

function pushAnswer(entry, healthByStack, newestByStack) {
  const has = (list) => entry.items.some((i) => list.includes(i.status));
  if (entry.kind === PUSH_KIND.removed) return PUSH_ANSWER.removed;
  if (entry.kind === PUSH_KIND.heal)
    return has([STATUS.HEAL_EXHAUSTED]) ? PUSH_ANSWER.gaveup : PUSH_ANSWER.healed;
  if (entry.kind === PUSH_KIND.nothing) return PUSH_ANSWER.nothing;
  if (has([STATUS.DEPLOYING])) return PUSH_ANSWER.deploying;
  if (has(AUDIT_BAD_STATUSES)) return PUSH_ANSWER.notlive;
  if (has(WAITING_STATUSES)) return PUSH_ANSWER.notyet;
  const sick = entry.items.some(function (i) {
    const h = healthByStack[i.stack];
    return newestByStack[i.stack] === i.id && !!h && h.status === HEALTH.UNHEALTHY;
  });
  return sick ? PUSH_ANSWER.unhealthy : PUSH_ANSWER.live;
}

const PUSH_HASH = '#activity/push/';

function pushDeepLink(id) {
  return PUSH_HASH + encodeURIComponent(id);
}

// The id is passed whole: a host name may hold a colon.
function parsePushDeepLink(hash) {
  const m = /^#activity\/push\/([^/?]+)$/.exec(hash || '');
  if (!m) return null;
  try {
    return decodeURIComponent(m[1]);
  } catch {
    return null; // a malformed %-escape
  }
}

const PUSH_SENTENCES = Object.freeze({
  live: 'Yes. It is live.',
  notlive: 'No.',
  notyet: 'Not yet.',
  deploying: 'Not yet. The deploy is running.',
  unhealthy: 'It was deployed, but it is not healthy.',
  nothing: 'Nothing to deploy.',
});

// The push page's answer; healthByStack is that of the entry's host.
function pushSentence(key, entry, healthByStack) {
  const healthy = entry.items.every((i) => healthByStack[i.stack]?.status === HEALTH.HEALTHY);
  return key === PUSH_ANSWER.live.key && healthy
    ? 'Yes. It is live and healthy.'
    : PUSH_SENTENCES[key];
}

const ASKABLE_COMMIT = /^[0-9a-f]{7,64}$/;

// The commit id Find offers to ask skipper about; '' for any other text.
function askableCommit(q) {
  const needle = q.trim().toLowerCase();
  return ASKABLE_COMMIT.test(needle) ? needle : '';
}

// The states of GET /api/v1/commits/{sha} the UI branches on; not event statuses.
const COMMIT_STATE = Object.freeze({
  applied: 'applied',
  failed: 'failed',
  blocked: 'blocked',
  deploying: 'deploying',
});

// The answer per state of GET /api/v1/commits/{sha} (ui-design-concept.md "Pushes and answers").
const COMMIT_ANSWERS = Object.freeze({
  applied: { sentence: PUSH_SENTENCES.live, tone: 'ok' },
  failed: { sentence: PUSH_SENTENCES.notlive, tone: 'bad' },
  pending: {
    sentence: PUSH_SENTENCES.notyet,
    tone: 'warn',
    why: 'No finished deploy run has looked at this commit yet, or a stack is waiting.',
  },
  deploying: { sentence: PUSH_SENTENCES.deploying, tone: 'accent' },
  no_change: {
    sentence: PUSH_SENTENCES.nothing,
    tone: 'muted',
    why: 'The commit touched no file of any stack on this host.',
  },
  unknown: {
    sentence: 'skipper does not know this commit.',
    tone: 'muted',
    why: 'It is not the commit skipper has synced nor one before it: not pushed to the followed branch yet, or not synced yet.',
    todo: 'Check that the commit is on the branch skipper follows, then ask again.',
  },
});

function commitItem(s) {
  const own = {
    [COMMIT_STATE.applied]: STATUS.SUCCESS,
    [COMMIT_STATE.failed]: STATUS.FAILED,
    [COMMIT_STATE.deploying]: STATUS.DEPLOYING,
  };
  const { word, tone } = pushItemWord(own[s.state]);
  // A paused stack's reason is the autosync scope, a machine word.
  const paused = s.reason === 'stack' || s.reason === 'global';
  const reason = paused ? deployRowCause(STATUS.QUEUED, '', s.reason) : s.reason || '';
  return {
    stack: s.stack,
    word: word,
    tone: tone,
    error: s.state === COMMIT_STATE.failed ? s.error || '' : '',
    reason: word === 'waiting' ? reason : '',
  };
}

function commitAnswer(status) {
  const stacks = status.stacks || [];
  const aborted = status.aborted_by;
  const blocked = stacks.find((s) => s.state === COMMIT_STATE.blocked);
  let answer = COMMIT_ANSWERS[status.state];
  if (status.state === COMMIT_STATE.applied && stacks.some((s) => s.health === HEALTH.UNHEALTHY)) {
    answer = { sentence: PUSH_SENTENCES.unhealthy, tone: 'bad' };
  } else if (
    status.state === COMMIT_STATE.failed &&
    !aborted &&
    blocked &&
    !stacks.some((s) => s.state === COMMIT_STATE.failed)
  ) {
    const why = blocked.reason
      ? `A stack waits: ${blocked.reason}.`
      : 'A stack waits for another one.';
    answer = { sentence: PUSH_SENTENCES.notyet, tone: 'warn', why: why };
  }
  const why = answer.why ? [answer.why] : [];
  if (aborted) {
    const error = status.error ? `: ${status.error}` : '';
    why.push(`The last run stopped before it reached the stacks (${aborted})${error}`);
  }
  return {
    sentence: answer.sentence,
    tone: answer.tone,
    why: why,
    todo: answer.todo || '',
    items: stacks.map(commitItem),
  };
}

// What a failed lookup says; code is the HTTP status, 0 without one.
function commitAskError(code, sha) {
  if (code === 400) {
    return {
      text: `“${sha}” is not one commit: it is no commit id or more than one commit starts with it. Type more characters.`,
      retry: false,
    };
  }
  const text =
    code === 429
      ? 'Too many questions at once. Try again in a moment.'
      : 'skipper did not answer. Try again.';
  return { text: text, retry: true };
}

// One stack's own word on the push page.
function pushItemWord(status) {
  if (status === STATUS.SUCCESS) return { word: 'live', tone: 'ok' };
  if (AUDIT_BAD_STATUSES.includes(status)) return { word: 'not live', tone: 'bad' };
  if (status === STATUS.SKIPPED) return { word: 'nothing to deploy', tone: 'muted' };
  return { word: 'waiting', tone: status === STATUS.DEPLOYING ? 'accent' : 'warn' };
}

// Only an outcome recorded with files has a diff to ask for; a fallback id names no event.
function pushHasDiff(item) {
  const done = item.status === STATUS.SUCCESS || AUDIT_BAD_STATUSES.includes(item.status);
  return done && item.id > 0 && changedFileCount(item) > 0;
}

// The commits of several diff responses, each once, newest first.
function pushCommits(lists) {
  const bySHA = new Map(lists.flatMap((l) => l || []).map((c) => [c.sha, c]));
  return Array.from(bySHA.values()).sort(
    (a, b) => (Date.parse(b.date) || 0) - (Date.parse(a.date) || 0),
  );
}

// Whether an id that is not loaded is really gone; an id that names a host waits for the peers.
function pushDecided(id, replayed, hasPeers) {
  return replayed && (id.startsWith(':') || hasPeers);
}

const PUSH_ANSWER = Object.freeze({
  deploying: { key: 'deploying', label: 'Deploying', tone: 'accent', chips: ['waiting'] },
  notlive: { key: 'notlive', label: 'Not live', tone: 'bad', chips: ['problems'] },
  notyet: { key: 'notyet', label: 'Not live yet', tone: 'warn', chips: ['waiting'] },
  unhealthy: { key: 'unhealthy', label: 'Deployed, not healthy', tone: 'bad', chips: ['problems'] },
  live: { key: 'live', label: 'Live', tone: 'ok', chips: ['live'] },
  nothing: { key: 'nothing', label: 'Nothing to deploy', tone: 'muted', chips: ['nothing'] },
  healed: { key: 'healed', label: 'Healed', tone: 'warn', chips: ['selfheal'] },
  gaveup: { key: 'gaveup', label: 'Gave up healing', tone: 'bad', chips: ['problems', 'selfheal'] },
  removed: { key: 'removed', label: 'Removed from Git', tone: 'muted', chips: ['removed'] },
});

// The Activity view's filter chips, one choice.
const PUSH_CHIPS = Object.freeze([
  ['all', 'All'],
  ['problems', 'Problems'],
  ['waiting', 'Waiting'],
  ['live', 'Live'],
  ['selfheal', 'Self-heal'],
  ['removed', 'Removed'],
  ['nothing', 'Nothing to deploy'],
]);

function answerChips(answer) {
  return ['all'].concat(answer.chips);
}

const STATUS_CHIPS = new Map([
  [STATUS.FAILED, ['problems']],
  [STATUS.ROLLED_BACK, ['problems']],
  [STATUS.ROLLED_BACK_UNHEALTHY, ['problems']],
  [STATUS.HEAL_EXHAUSTED, ['problems', 'selfheal']],
  [STATUS.QUEUED, ['waiting']],
  [STATUS.BLOCKED, ['waiting']],
  [STATUS.DEPLOYING, ['waiting']],
  [STATUS.SUCCESS, ['live']],
  [STATUS.HEALED, ['selfheal']],
  [STATUS.REMOVED, ['removed']],
  [STATUS.SKIPPED, ['nothing']],
]);

// The answer chips a deploy row of this status counts under and is filtered by.
function statusChips(status) {
  return ['all'].concat(STATUS_CHIPS.get(status) || []);
}

// Rows per chip id, from the rows' statuses.
function statusChipCounts(statuses) {
  const counts = Object.fromEntries(PUSH_CHIPS.map((c) => [c[0], 0]));
  statuses.forEach(function (status) {
    statusChips(status).forEach(function (chip) {
      counts[chip]++;
    });
  });
  return counts;
}

// Entries per chip id, from the entries' answers.
function answerChipCounts(answers) {
  const counts = Object.fromEntries(PUSH_CHIPS.map((c) => [c[0], 0]));
  answers.forEach(function (answer) {
    answerChips(answer).forEach(function (chip) {
      counts[chip]++;
    });
  });
  return counts;
}

// The chosen chip after a mode switch: kept while it counts something there.
function keptAnswerChip(chip, counts) {
  return counts[chip] ? chip : 'all';
}

const ACTIVITY_MODE = Object.freeze({ pushes: 'pushes', deploys: 'deploys' });

function activityMode(stored) {
  return stored === ACTIVITY_MODE.deploys ? ACTIVITY_MODE.deploys : ACTIVITY_MODE.pushes;
}

// How many deploy events the pushes list is built from.
const PUSH_STORE_LIMIT = 500;

// store maps id -> event in arrival order; see UI_SPEC "Activity: pushes".
function storePushEvent(store, evt) {
  if (evt.status === STATUS.HELD) return;
  if (evt.supersedes_id) store.delete(evt.supersedes_id);
  if (evt.status === STATUS.SKIPPED) {
    const known = Array.from(store.values()).some(
      (e) => e.status === STATUS.SKIPPED && e.head === evt.head,
    );
    if (!evt.head || known) return;
  }
  store.set(evt.id, evt);
  if (store.size > PUSH_STORE_LIMIT) store.delete(store.keys().next().value);
}

function pushMatchesQuery(entry, q) {
  return (
    entry.items.some((i) => deployMatchesQuery(i.stack, i.commit, q)) ||
    deployMatchesQuery('', entry.head, q)
  );
}

if (typeof module !== 'undefined' && module.exports) {
  // Exported although internal so the unit layer can test the fiddly ones (parseImageRef, …) directly.
  module.exports = {
    NOTICE_PRIORITY,
    activeNotice,
    createStore,
    formatDuration,
    makeReconnector,
    makeSurfaceRegistry,
    PSEUDO_STACKS,
    isPseudoStack,
    RECONNECT_BASE_DELAY_MS,
    RECONNECT_MAX_DELAY_MS,
    OFFLINE_AFTER_FAILURES,
    formatTime,
    fullTime,
    timeLabelPair,
    rosterLastDeploy,
    updateFacts,
    stackUpdate,
    STATUS,
    DETAIL_VIEW,
    DETAIL_TAB,
    STACK_TAB,
    stackDefaultTab,
    DEPLOY_TAB,
    deployFailure,
    deployRowCause,
    deployVerdict,
    HOLD,
    changedFileCount,
    deployTabs,
    diffStat,
    retryRefusalText,
    setupRows,
    stackTabs,
    tabKeyIndex,
    rowKeyIndex,
    detailSelection,
    detailMatchesRow,
    stackDeepLink,
    parseStackDeepLink,
    classifyDiffLine,
    shortSHA,
    deployMatchesQuery,
    commitURL,
    httpURL,
    parseImageRef,
    shortImageTag,
    imageDelta,
    imageRepoName,
    rosterVersion,
    statusText,
    RETRY_LABEL,
    RETRY_BUSY_LABEL,
    retryConfirm,
    resumeStackConfirm,
    ownOnCount,
    waitingChanges,
    waitingForGlobal,
    pauseAllConfirm,
    resumeAllConfirm,
    pauseBannerText,
    EMPTY_STATES,
    filterEmptyText,
    ROSTER_CHIPS,
    rosterChipMatches,
    rosterChipCounts,
    rosterCountLine,
    rosterNoMatch,
    statusIcon,
    PHONE_QUERY,
    WIDE_QUERY,
    NARROW_QUERY,
    ICONS,
    iconHTML,
    auditStatusLabel,
    auditCountText,
    phaseDuration,
    phaseSince,
    HEALTH,
    FOLD_START_MAX_MS,
    foldPhases,
    AUDIT_BAD_STATUSES,
    AUDIT_FOLD_MIN,
    AUDIT_FOLD_INCIDENT_MIN,
    foldAuditRecords,
    historyEntryKey,
    keptEntry,
    foldDeployRows,
    deployFoldLabel,
    deployDayKey,
    deployDayLabel,
    DEPLOY_FOLD_STATUSES,
    AUDIT_FOLD_NOUN,
    repeatNote,
    healthClass,
    STATE_WORDS,
    STATE_CATS,
    COMPARE_WORDS,
    clockTime,
    seenTime,
    stackState,
    stackStory,
    deviationServices,
    DEVIATION_WORDS,
    changedServices,
    gitRunningFact,
    differenceModel,
    imageChangeText,
    rosterAttentionRank,
    rosterOrdered,
    rosterMatchesQuery,
    findMatchesStack,
    findResults,
    rosterSorted,
    rosterGroups,
    rosterGroupFolded,
    rosterFoldChoice,
    resolvePeerView,
    samePeersView,
    resolveHealthMap,
    resolveHealthwatchMap,
    resolveAppLinksMap,
    resolveRepoWebURL,
    resolveUpdates,
    buildHostList,
    nowModel,
    nowFailures,
    tabNeed,
    levelClass,
    logLineLevel,
    rowClass,
    logTime,
    reasonFromSnap,
    waitedSince,
    snapshotIsFresh,
    orphanMeta,
    orphanDownCommand,
    orphanExplanation,
    orphanStateClass,
    containerMatchesQuery,
    orphanMatchesQuery,
    logLineVisible,
    matchRanges,
    clogStreamStatus,
    watchedSummary,
    UNCHANGED_SINCE,
    deployAnnouncement,
    runLine,
    HOST_COLOR_COUNT,
    hostColorIndex,
    hostMonogram,
    assignHostColors,
    hostFilterActive,
    hostReachability,
    reconcileHostFilter,
    LOG_SEVERITY_FILTERS,
    DEFAULT_LOG_FILTERS,
    NO_LOG_FILTERS,
    logNarrative,
    logKind,
    logFacets,
    logMatchesFilters,
    logQuickVisible,
    logFiltersActive,
    parseLogFilters,
    isLogOutcome,
    logFilterSeverity,
    mergeLogView,
    sameLogLine,
    foldLogLines,
    logWindowRows,
    logWindowDrop,
    stackHasUpdate,
    deployBadgeHealth,
    newestTerminalDeploys,
    liveStackHealthStatus,
    updatesModel,
    tabUpdates,
    updatesCount,
    updateKey,
    firstUpdateKey,
    describesUpdate,
    updateAdvice,
    filterButtonLabel,
    isSecondaryChip,
    needsView,
    needsProgress,
    needsConfirmLine,
    pushesFrom,
    pushDeepLink,
    parsePushDeepLink,
    pushSentence,
    pushItemWord,
    askableCommit,
    commitAnswer,
    commitAskError,
    pushHasDiff,
    pushCommits,
    pushDecided,
    pushEventFromRecord,
    newestDeploys,
    pushAnswer,
    PUSH_ANSWER,
    PUSH_CHIPS,
    PUSH_KIND,
    answerChips,
    statusChips,
    statusChipCounts,
    answerChipCounts,
    keptAnswerChip,
    ACTIVITY_MODE,
    activityMode,
    PUSH_STORE_LIMIT,
    storePushEvent,
    pushMatchesQuery,
    autosyncRowState,
    appearanceRow,
    exactTimesState,
  };
}
