// Pure HTML-string builders (input in, HTML out; no DOM reads or module state), unit-tested under node (ADR-0035).
// Loaded after app-helpers.js, whose functions it calls by bare name.

// Under node the app-helpers functions are not globals yet; in the browser they already are.
if (typeof module !== 'undefined' && module.exports) {
  Object.assign(globalThis, require('./app-helpers.js'));
}

// Escapes & < >; null/undefined render as ''.
function escapeHtml(s) {
  return String(s == null ? '' : s)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

// Like escapeHtml, plus quotes.
function escapeAttr(s) {
  return escapeHtml(s).replace(/"/g, '&quot;');
}

// The one treatment for every SHA the UI shows: a new-tab link to the forge when `base` is set (navigating away would drop the stream), else the plain element.
// The `sha-link` class is added only for a real link. opts: {cls, base, title, testid}; label is the short SHA, href the full one.
function commitLinkHTML(sha, opts) {
  const o = opts || {};
  const label = shortSHA(sha);
  const href = commitURL(o.base, sha);
  const cls = href ? (o.cls ? o.cls + ' ' : '') + 'sha-link' : o.cls || '';
  const attrs =
    (cls ? ` class="${escapeAttr(cls)}"` : '') +
    (o.testid ? ` data-testid="${escapeAttr(o.testid)}"` : '') +
    titleAttr(o.title);
  if (!href) return `<span${attrs}>${escapeHtml(label)}</span>`;
  return `<a${attrs} href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">${escapeHtml(label)}</a>`;
}

// THE version chip; callers supply the version tokens (body) and accessible phrasing, the chip owns the frame and service label.
// Tokens ride in one .td-val group so a wrap never splits `1.22.3` from `↑1.22.6`.
function versionChipHTML(service, body, aria, title) {
  const label = service ? `<span class="td-svc">${escapeHtml(service)}</span>` : '';
  return `<span class="tag-delta" role="img" aria-label="${escapeAttr(aria)}"${titleAttr(title)}>${label}<span class="td-val">${body}</span></span>`;
}

// Per-service `service old→new` chips for the Changes column, one per line; only changed refs, every service listed.
// Empty Old = first image, empty New = service removed.
function imageDeltaChips(changes) {
  return (changes || []).map(function (c) {
    // role=img + aria-label read as one phrase; the title keeps the full old→new reference the chip drops.
    let body, aria;
    if (!c.old) {
      body = `<span class="td-new">${escapeHtml(shortImageTag(c.new))}</span>`;
      aria = `${c.service} set to ${c.new}`;
    } else if (!c.new) {
      body = `<span class="td-old">${escapeHtml(shortImageTag(c.old))}</span><span class="td-arr" aria-hidden="true">→</span><span class="td-gone">removed</span>`;
      aria = `${c.service} removed (was ${c.old})`;
    } else {
      const d = imageDelta(c.old, c.new);
      if (d.tag) {
        // Same tag, only the digest moved: a rebuild; digests are unreadable, so show ↻ rebuilt (full digests in title/aria).
        body = `<span class="td-ctx">${escapeHtml(d.tag)}</span><span class="td-rebuilt" aria-hidden="true">↻</span>`;
        aria = `${c.service} rebuilt, tag ${d.tag} unchanged`;
      } else {
        body = `<span class="td-old">${escapeHtml(d.from)}</span><span class="td-arr" aria-hidden="true">→</span><span class="td-new">${escapeHtml(d.to)}</span>`;
        aria = `${c.service} updated from ${d.from} to ${d.to}`;
      }
    }
    const title = `${c.service}: ${c.old || '(first image)'} → ${c.new || '(removed)'}`;
    return versionChipHTML(c.service, body, aria, title);
  });
}

function imageDeltaChipsHTML(changes) {
  return imageDeltaChips(changes).join('');
}

// Chip order by change kind; an unknown kind lands after these.
const CHANGE_KIND_ORDER = ['compose', 'build', 'env', 'vars', 'watch', 'config'];

// Names printed before a counter; a file every service reads must not cost five lines of row height.
const CHANGE_SERVICE_NAMES = 2;

// One entry per change kind: services reached, and whether any file was stack-wide.
// Omitted as redundant: a service already named by an image chip (compose kind), and a stack-wide compose change (the file count says it). Other kinds keep their stack-wide chip: it answers why it redeployed.
function groupChangesByKind(fileChanges, imageChanges) {
  const named = {};
  (imageChanges || []).forEach(function (c) {
    named[c.service] = true;
  });
  const byKind = {};
  (fileChanges || []).forEach(function (fc) {
    const g = byKind[fc.kind] || (byKind[fc.kind] = { kind: fc.kind, services: [], wide: false });
    if (fc.wide) {
      if (fc.kind !== 'compose') g.wide = true;
      return;
    }
    (fc.services || []).forEach(function (svc) {
      if (fc.kind === 'compose' && named[svc]) return;
      if (g.services.indexOf(svc) === -1) g.services.push(svc);
    });
  });
  return Object.keys(byKind)
    .sort(function (a, b) {
      const ia = CHANGE_KIND_ORDER.indexOf(a);
      const ib = CHANGE_KIND_ORDER.indexOf(b);
      return (
        (ia === -1 ? CHANGE_KIND_ORDER.length : ia) - (ib === -1 ? CHANGE_KIND_ORDER.length : ib)
      );
    })
    .map(function (k) {
      return byKind[k];
    })
    .filter(function (g) {
      return g.wide || g.services.length > 0;
    });
}

// Per-kind chips for changes with no new image (e.g. a sidecar gaining an env var); `stack-wide` when no service is attributable, never a guess.
function changeChips(fileChanges, imageChanges) {
  return groupChangesByKind(fileChanges, imageChanges).map(function (g) {
    const shown = g.services.slice(0, CHANGE_SERVICE_NAMES);
    const extra = g.services.length - shown.length;
    let body =
      `<span class="td-kind">${escapeHtml(g.kind)}</span>` +
      shown
        .map(function (svc) {
          return `<span class="td-svc">${escapeHtml(svc)}</span>`;
        })
        .join('');
    let who = shown.join(', ');
    if (extra > 0) {
      body += `<span class="td-count">+${extra} more</span>`;
      who += ' and ' + extra + ' more service' + (extra === 1 ? '' : 's');
    }
    if (g.wide) {
      body += `<span class="td-wide">stack-wide</span>`;
      who = who ? who + ', and stack-wide' : 'every service';
    }
    const aria = `${g.kind} changed for ${who}`;
    return (
      `<span class="tag-delta tag-change" role="img" aria-label="${escapeAttr(aria)}"` +
      `${titleAttr(aria)}><span class="td-val">${body}</span></span>`
    );
  });
}

function changeChipsHTML(fileChanges, imageChanges) {
  return changeChips(fileChanges, imageChanges).join('');
}

// changeCellHTML is a deploy row's Change cell: the first chip (image bump first) plus "+N".
function changeCellHTML(imageChanges, fileChanges) {
  const chips = imageDeltaChips(imageChanges).concat(changeChips(fileChanges, imageChanges));
  if (!chips.length) return '';
  const extra = chips.length - 1;
  const more =
    extra > 0
      ? `<span class="ver-count" data-testid="change-more"${titleAttr(`${extra} more change${extra === 1 ? '' : 's'} — open the row for every change`)}>+${extra}</span>`
      : '';
  return `<span class="svc-delta" data-testid="svc-delta">${chips[0]}${more}</span>`;
}

// One file's attribution: its services, `stack-wide`, or `no service changed`; empty when the event has none (older event, peer diff).
function changeAttributionHTML(fileChanges, path) {
  const fc = (fileChanges || []).find(function (c) {
    return c.file === path;
  });
  if (!fc) return '';
  const services = fc.services || [];
  let label = 'no service changed';
  let title = `${fc.kind} change, touching no service definition`;
  if (services.length) {
    label = services.join(' · ');
    title = `${fc.kind} change, reaching ${services.join(', ')}`;
  } else if (fc.wide) {
    label = 'stack-wide';
    title = `${fc.kind} change, reaching every service`;
  }
  return (
    `<span class="fc-svc${services.length ? '' : ' fc-wide'}" data-testid="file-services"` +
    `${titleAttr(title)}>${escapeHtml(label)}</span>`
  );
}

const personGlyph = iconHTML('meta-author');
const clockGlyph = iconHTML('meta-time');

// Diff panel header; '' without commits; repoBase '' renders SHAs inert.
function renderCommitHead(commits, repoBase) {
  function shaHTML(sha, testid) {
    return commitLinkHTML(sha, { cls: 'm-sha', base: repoBase, title: sha, testid: testid });
  }
  if (!commits || !commits.length) return '';
  const head = commits[0];
  const multi = commits.length > 1;
  let html =
    '<div class="diff-head" data-testid="diff-head">' +
    `<div class="diff-commit">` +
    iconHTML('meta-commit', 'commit-glyph') +
    `<span class="dh-subject">${escapeHtml(head.subject || '')}</span></div>`;
  let line = '<div class="diff-meta-line">';
  if (multi) {
    const oldest = commits[commits.length - 1];
    line +=
      `<span class="m-range">${shaHTML(oldest.sha)}<span class="m-arr">→</span>${shaHTML(head.sha)}</span>` +
      `<span class="m-sep">·</span>` +
      `<button class="commits-pill" data-testid="commits-pill">${commits.length} commits</button>` +
      `<span class="m-sep">·</span>`;
  }
  line += `<span class="m-item">${personGlyph}${escapeHtml(head.author || '')}</span>`;
  if (head.date) {
    line += `<span class="m-sep">·</span><span class="m-item" data-testid="commit-time"${titleAttr(fullTime(head.date))}>${clockGlyph}${escapeHtml(formatTime(head.date))}</span>`;
  }
  if (!multi) {
    line += `<span class="m-sep">·</span>` + shaHTML(head.sha, 'commit-sha');
  }
  html += line + '</div>';
  if (multi) html += commitListHTML(commits, repoBase, false);
  return html + '</div>';
}

// Peer records are relayed verbatim, so an unknown status is untrusted: neutral data-status="unknown", escaped label.
const BADGE_STATUSES = [
  STATUS.DEPLOYING,
  STATUS.SUCCESS,
  STATUS.FAILED,
  STATUS.SKIPPED,
  STATUS.ROLLED_BACK,
  STATUS.ROLLED_BACK_UNHEALTHY,
  STATUS.QUEUED,
  STATUS.HEALED,
  STATUS.HEAL_EXHAUSTED,
  STATUS.BLOCKED,
  STATUS.HELD,
  STATUS.REMOVED,
];

// health is deployBadgeHealth's answer; it changes a success only.
function badgeHTML(status, health) {
  const known = BADGE_STATUSES.indexOf(status) !== -1;
  const attrs = `class="badge" data-status="${known ? status : 'unknown'}" data-testid="status-badge"`;
  // deploying keeps its spinner; other statuses get statusIcon (T3.14).
  if (status === STATUS.DEPLOYING)
    return `<span ${attrs}><span class="spinner"></span>deploying</span>`;
  const icon = statusIcon(status);
  if (status === STATUS.SUCCESS && health === HEALTH.UNHEALTHY) {
    // role="img" lets the two-line label carry an accessible name.
    const name = 'deployed, not healthy';
    return `<span ${attrs} data-health="${health}" role="img" aria-label="${name}">${icon}<span class="badge-lbl"><span>deployed, </span><span>not healthy</span></span></span>`;
  }
  if (status === STATUS.ROLLED_BACK_UNHEALTHY) {
    // Worst state: warning icon on a solid danger fill (T3.14); two-line label wrapped in .badge-lbl (one line overflows the column).
    return `<span ${attrs}>${icon}<span class="badge-lbl"><span>rolled back</span><span>unhealthy</span></span></span>`;
  }
  if (status === STATUS.HEAL_EXHAUSTED) {
    // Same solid two-line treatment (ADR-0029, T3.14).
    return `<span ${attrs}>${icon}<span class="badge-lbl"><span>self-heal</span><span>failed</span></span></span>`;
  }
  const label = status === STATUS.ROLLED_BACK ? 'rolled back' : escapeHtml(status);
  return `<span ${attrs}>${icon}${label}</span>`;
}

// serviceVersionHTML is the current-value chip: one token, deliberately neutral (add-green means "new").
// labelled=false in the containers panel, whose line names the service.
// upd (ADR-0054) adds a ⇡ token for the applicable update and a second, dimmed one for a newer major version.
function serviceVersionHTML(service, image, labelled, upd) {
  const tag = shortImageTag(image);
  let body = `<span class="td-cur">${escapeHtml(tag)}</span>`;
  let aria = `${service} running ${tag}`;
  let title = `${service}: ${image}`;
  const { near, level, major, rebuilt } = updateFacts(upd);
  if (near) {
    const kind = level ? level + ' update ' : '';
    body += updateTokenHTML(level, near);
    aria += `, ${kind}${near} available upstream`;
    title += ` — upstream ${kind}${near} available`;
  } else if (rebuilt) {
    body += updateTokenHTML('', 'rebuilt');
    aria += ', image rebuilt upstream';
    title += ` — tag ${tag} was rebuilt upstream (digest moved)`;
  }
  if (major) {
    body += updateTokenHTML('major', 'major ' + major);
    aria += `, major version ${major} available upstream`;
    title += ` — upstream major version ${major} available`;
  }
  return versionChipHTML(labelled === false ? '' : service, body, aria, title);
}

function updateTokenHTML(level, text) {
  const attr = level ? ` data-level="${escapeAttr(level)}"` : '';
  return `<span class="td-upd"${attr}><span aria-hidden="true">⇡</span>${escapeHtml(text)}</span>`;
}

// Containers-panel update summary (ADR-0054); empty when nothing is advertised and no check failed. nowMs keeps it pure.
// failed maps each service whose last check errored to the time of its last good check, or null.
function updateCheckMetaHTML(count, checkedAt, nowMs, failed) {
  const names = Object.keys(failed || {}).sort();
  if (!count && !names.length) return '';
  const ago = (iso) => phaseDuration(nowMs - new Date(iso).getTime()) + ' ago';
  const parts = [];
  if (count) {
    parts.push(`<span class="hc-count">⇡ ${count} update${count === 1 ? '' : 's'}</span>`);
  }
  let tip = 'read-only registry check — applying an update stays a git commit';
  if (names.length) {
    const good = names
      .map((n) => failed[n])
      .filter(Boolean)
      .sort();
    const last = good.length ? 'last result from ' + ago(good[0]) : 'no result yet';
    parts.push(`<span data-stale="true">check failed, ${escapeHtml(last)}</span>`);
    tip = `the registry check failed for ${names.join(', ')} — see the log for the reason`;
  } else if (checkedAt) {
    parts.push('checked ' + escapeHtml(ago(checkedAt)));
  }
  return (
    `<span class="hp-head-check" data-testid="update-check-meta"${tapTipAttr(tip)}>` +
    parts.join(' · ') +
    '</span>'
  );
}

// Beyond a handful the chips outgrow the line; the rest is a `+N` counter.
const FOLD_COMMIT_CHIPS_MAX = 3;

// One service's phase history as a segmented bar, oldest to newest; width is duration (CSS min-width keeps short starts visible), colour is status.
// Decoration over the text timeline, so aria-hidden.
function healthStripHTML(phases, nowMs) {
  if (!phases || phases.length < 2) return '';
  let html = '<div class="hp-strip" data-testid="health-strip" aria-hidden="true">';
  for (let i = phases.length - 1; i >= 0; i--) {
    const end = i === 0 ? nowMs : new Date(phases[i - 1].since).getTime();
    const ms = end - new Date(phases[i].since).getTime();
    const dur = phaseDuration(ms);
    const title = `${phases[i].status} · ${phaseSince(phases[i].since, nowMs)} · ${i === 0 ? 'for ' + dur : dur}`;
    html += `<span data-health="${escapeAttr(phases[i].status)}" style="flex-grow:${Math.max(1, Math.round(ms / 1000))}"${titleAttr(title)}></span>`;
  }
  return html + '</div>';
}

// The fold toggle swaps a folded history for its raw list (app-panels.js); its label flips between data-label and data-fold-label.
function foldToggleHTML(testid, controls, label, foldLabel) {
  return btnHTML(label, {
    size: 'sm',
    attrs: ` data-fold-toggle data-testid="${testid}" aria-expanded="false"${controls} data-label="${escapeAttr(label)}" data-fold-label="${escapeAttr(foldLabel)}"`,
  });
}

// One service's status timeline (ADR-0031): the strip, then folded phase items (foldPhases); incidents stay line-by-line.
// The raw list sits behind the fold toggle (app-panels.js) when folding collapsed anything. '' when the watchdog is off or only a baseline phase exists.
// repoBase: the timeline may belong to a peer; opts: {onDemand} also folds idle cycles, {id} is a page-unique slug for aria-controls.
function healthHistoryHTML(phases, repoBase, nowMs, opts) {
  if (!phases || phases.length < 2) return '';
  const o = opts || {};

  // Raw-list lines drop the testid so counting testids never sees a phase twice.
  const phaseLine = function (p, endMs, current, startedInMs, withTestid) {
    const dur = phaseDuration(endMs - new Date(p.since).getTime());
    return (
      `<div class="hp-phase"${withTestid ? ' data-testid="health-phase"' : ''} data-health="${escapeAttr(p.status)}">` +
      `<span class="hdot"></span>` +
      `<span class="hp-pstatus">${escapeHtml(p.status)}</span>` +
      `<span>${escapeHtml(phaseSince(p.since, nowMs))}</span>` +
      `<span>${escapeHtml(current ? 'for ' + dur : dur)}</span>` +
      (startedInMs !== undefined
        ? `<span class="hp-upin">· up in ${escapeHtml(phaseDuration(startedInMs))}</span>`
        : '') +
      (p.deploy_correlated && p.commit
        ? commitLinkHTML(p.commit, {
            cls: 'hp-commit',
            base: repoBase,
            testid: withTestid ? 'health-phase-commit' : undefined,
            title: 'deployed just before this phase began',
          })
        : '') +
      `</div>`
    );
  };

  const startsLine = function (it) {
    const noun = it.idle
      ? it.count === 1
        ? 'idle cycle'
        : 'idle cycles'
      : it.count === 1
        ? 'more start'
        : 'more starts';
    const up =
      it.maxStartMs > 0
        ? ` · up in ${it.count === 1 ? '' : '≤'}${phaseDuration(it.maxStartMs)}`
        : '';
    const rest = it.commits.length - FOLD_COMMIT_CHIPS_MAX;
    const chips =
      it.commits
        .slice(0, FOLD_COMMIT_CHIPS_MAX)
        .map(function (sha) {
          return commitLinkHTML(sha, {
            cls: 'hp-commit',
            base: repoBase,
            testid: 'health-fold-commit',
            title: 'deployed at one of these starts',
          });
        })
        .join('') + (rest > 0 ? `<span class="hp-commit">+${rest}</span>` : '');
    return (
      `<div class="hp-phase hp-fold" data-testid="health-fold"${tapTipAttr(`routine cycles, folded — each start settled within ${phaseDuration(FOLD_START_MAX_MS)}`)}>` +
      `<span class="hp-fold-glyph">${it.idle ? '⏾' : '↻'}</span>` +
      `<span><span class="hp-count">${it.count}</span> ${noun} since ${escapeHtml(phaseSince(it.since, nowMs))}${escapeHtml(up)}</span>` +
      chips +
      `</div>`
    );
  };

  const items = foldPhases(phases, { onDemand: o.onDemand, nowMs });
  const folded = items
    .map(function (it) {
      if (it.kind === 'starts') return startsLine(it);
      return phaseLine(it.phase, it.endMs, !!it.current, it.startedInMs, true);
    })
    .join('');

  let html =
    '<div class="hp-history" data-testid="health-history">' +
    healthStripHTML(phases, nowMs) +
    '<div class="hp-folded">' +
    folded +
    '</div>';
  const collapsedAny = items.some(function (it) {
    return it.kind === 'starts' || it.startedInMs !== undefined;
  });
  if (collapsedAny) {
    // aria-controls needs a page-unique id only the caller can supply (opts.id); omitted without it.
    const rawID = o.id ? `hp-raw-${o.id}` : '';
    const controls = rawID ? ` aria-controls="${escapeAttr(rawID)}"` : '';
    html +=
      foldToggleHTML(
        'health-fold-toggle',
        controls,
        `all ${phases.length} phases`,
        'fold routine cycles',
      ) +
      `<div class="hp-raw"${rawID ? ` id="${escapeAttr(rawID)}"` : ''}>` +
      phases
        .map(function (p, i) {
          const end = i === 0 ? nowMs : new Date(phases[i - 1].since).getTime();
          return phaseLine(p, end, i === 0, undefined, false);
        })
        .join('') +
      '</div>';
  }
  return html + '</div>';
}

// The logs icon opens a container log (ADR-0037); host (optional) tags a peer's button with data-clog-host so logs stream via the primary's peer proxy (ADR-0048).
const CLOG_ICON = iconHTML('action-logs');
function clogBtnHTML(stack, service, host) {
  const label = service
    ? 'logs for ' + stack + ' / ' + service
    : 'logs for ' + stack + ' (all services)';
  const hostAttr = host ? ` data-clog-host="${escapeAttr(host)}"` : '';
  return `<button class="clog-btn" type="button" data-testid="clog-btn" data-clog-stack="${escapeAttr(stack)}" data-clog-service="${escapeAttr(service || '')}"${hostAttr}${tapTipAttr(label)} aria-label="${escapeAttr(label)}">${CLOG_ICON}</button>`;
}

const ROW_KIND = Object.freeze({ deploy: 'deploy', roster: 'roster' });

// deploy model: host, stack, cause, ts, absolute, version, state, durationMs, commit, repoBase.
// roster model: host, stack, entry, health, summary, sentence, version and update (whole cells), status, lastAt, absolute, commit.
// Neither row carries controls: a click opens the detail panel.
function tableRowHTML(kind, m) {
  return kind === ROW_KIND.roster ? rosterRowCellsHTML(m) : deployRowCellsHTML(m);
}

// The row holds other controls, so the stack name is the keyboard way in; App.detail keeps aria-expanded.
const ROW_TOGGLE_ATTRS = ' role="button" tabindex="0" aria-expanded="false"';

function stackIconHTML() {
  return '<span class="stack-icon" data-testid="stack-icon"></span>';
}

function deployRowCellsHTML(m) {
  const cause = m.cause
    ? `<span class="cell-cause" data-testid="cause-line"${titleAttr(m.cause)}>${escapeHtml(m.cause)}</span>`
    : '';
  return (
    `<span class="cell-who"><span class="cell-stack">${m.host}${stackIconHTML()}<span class="stack-name row-toggle"${ROW_TOGGLE_ATTRS}>${escapeHtml(m.stack)}</span></span>${cause}</span>` +
    `<span class="status-cell">${m.state}</span>` +
    `<span class="col-version">${m.version}</span>` +
    deployWhenHTML(m)
  );
}

function deployShaHTML(sha, repoBase) {
  return commitLinkHTML(sha, { cls: 'cell-sha', base: repoBase, title: sha, testid: 'row-sha' });
}

function deployWhenHTML(m) {
  const t = timeLabelPair(m.ts, m.absolute);
  const sha = m.commit ? deployShaHTML(m.commit, m.repoBase) : '';
  return (
    '<span class="cell-when">' +
    `<span class="cell-time" data-testid="time-cell" data-ts="${escapeAttr(m.ts)}"${titleAttr(t.title)}>${escapeHtml(t.text)}</span>` +
    `<span class="cell-duration" data-testid="duration-cell">${m.durationMs > 0 ? formatDuration(m.durationMs) : ''}</span>` +
    sha +
    '</span>'
  );
}

// summary is stackState's result, sentence stackStory's; the commit is text, since nothing in a row is a control.
// The seven cells in column order, then the second line of a row in trouble; app.css places them.
function rosterRowCellsHTML(m) {
  const t = timeLabelPair(m.lastAt, m.absolute);
  return (
    `<span class="roster-stack"><span class="roster-ident">${stackIconHTML()}<span class="roster-name row-toggle"${titleAttr(m.stack)}${ROW_TOGGLE_ATTRS}>${escapeHtml(m.stack)}</span></span></span>` +
    `<span class="roster-host">${m.host}</span>` +
    `<span class="roster-state" data-testid="roster-state">${rosterStateCellHTML(m.summary)}</span>` +
    `<span class="roster-health" data-testid="roster-health">${rosterHealthHTML(m.health)}</span>` +
    m.version +
    m.update +
    `<span class="roster-last"><span class="roster-status">${m.status}</span>` +
    `<span class="roster-when"${titleAttr(t.title)}>${escapeHtml(t.text)}</span>` +
    commitLinkHTML(m.commit, { cls: 'roster-sha', title: m.commit }) +
    '</span>' +
    `<span class="roster-note">${rosterNoteHTML(m.entry, m.summary, m.sentence)}</span>`
  );
}

const HOST_DOTS = Object.freeze(['up', 'stale', 'down']);

// One heading of the grouped Stacks list; a host group's tone is its reachability dot. locked: folding is off.
function rosterGroupHeadHTML(group, folded, locked) {
  const dot = HOST_DOTS.indexOf(group.tone) !== -1;
  const tone = !dot && group.tone ? ` data-tone="${group.tone}"` : '';
  const countId = group.countTestid ? ` data-testid="${group.countTestid}"` : '';
  return (
    `<button type="button" class="roster-group-head" data-testid="${group.testid || 'roster-group-head'}" data-group="${escapeAttr(group.key)}"` +
    ` aria-expanded="${!folded}"${locked ? ' aria-disabled="true"' : ''}>` +
    iconHTML('action-chevron', 'roster-group-chevron') +
    (dot ? `<span class="host-dot ${group.tone}" aria-hidden="true"></span>` : '') +
    `<span class="eyebrow">${escapeHtml(group.title)}</span> ` +
    `<span class="roster-group-count"${countId}${tone}>${group.rows.length}</span>` +
    (group.note ? ` <span class="roster-group-note">${escapeHtml(group.note)}</span>` : '') +
    '</button>'
  );
}

const DIFFERS_LABEL = 'Runs differently from Git';

// The state word and the mark of a difference from Git.
function rosterStateCellHTML(summary) {
  const word = escapeHtml(summary.word);
  const mark =
    summary.compare === 'different'
      ? `<span class="state-mark" data-testid="stack-mark"${titleAttr(DIFFERS_LABEL)}>≠ Git</span><span class="sr-only">: runs differently from Git</span>`
      : '';
  return (
    `<span class="badge" data-testid="stack-state" data-state="${word}" data-tone="${summary.tone}">${word}</span>` +
    mark
  );
}

const NOTE_CATS = Object.freeze(['need', 'wait', 'look']);

// The second line of a row; a difference from Git alone is said by the mark, not by a line (no tag).
function rosterNoteHTML(entry, summary, sentence) {
  if (NOTE_CATS.indexOf(summary.cat) === -1) return '';
  if (summary.cat === 'look' && !summary.tags.length) return '';
  return (
    `<span class="roster-sentence" data-testid="stack-sentence">${escapeHtml(sentence)}</span>` +
    summary.tags
      .map(function (tag) {
        return stateTagHTML(entry, tag);
      })
      .join('')
  );
}

function stateTagHTML(entry, tag) {
  const isHold = tag.kind === STATUS.HELD || tag.kind === 'retry';
  let testid = 'stack-tag';
  let title = '';
  if (isHold) {
    testid = 'held-chip';
    title = heldTitle(entry.name, entry.held);
  } else if (tag.kind === STATUS.HEALED) {
    testid = 'heal-count';
    title = `Self-heal restored this stack ${entry.healed_7d} times in the last 7 days`;
  }
  return (
    `<span class="held-chip" data-testid="${testid}" data-tag="${tag.kind}"${titleAttr(title)}>` +
    (isHold ? statusIcon(STATUS.HELD) : '') +
    `${escapeHtml(tag.text)}</span>`
  );
}

function hostColorAttr(slot) {
  return slot === undefined ? '' : ' data-host-color="' + slot + '"';
}

// The drawer form of the host chip: the full name, not a button.
function hostTagHTML(hostName, slot) {
  return `<span class="host-chip" data-size="tag"${hostColorAttr(slot)}${titleAttr(hostName)}><span class="host-name">${escapeHtml(hostName)}</span></span>`;
}

// Colour-tinted host monogram (a labelled chip: a dot already means deploy status); empty on a single-host instance, CSS shows it only with more than one host in view.
function hostChipHTML(hostName, slot) {
  if (!hostName) return '';
  const attr = hostColorAttr(slot);
  // title for hover, data-taptip for touch; role/aria-label name it; it stays out of the tab order (the Hosts drawer filters by keyboard).
  return (
    '<span class="host-chip" data-size="inline" role="button" tabindex="-1" aria-label="Filter view to host ' +
    escapeAttr(hostName) +
    '"' +
    attr +
    tapTipAttr(hostName) +
    '>' +
    escapeHtml(hostMonogram(hostName)) +
    '</span>'
  );
}

const LINK_ICON = iconHTML('action-link');

// Stacks-row Version cell: the running version of the service the stack is named after, plus a muted "+N"; the full list lives in the containers panel.
// health is empty while none exists (parked, stopped, first poll pending). A service with an available update (ADR-0054) outranks the lead, so a row the updates-only filter keeps shows why (see rosterVersion).
// unmarked: the row's chip leaves the update to the Update cell; the panel's keeps the token.
function rosterVersionInnerHTML(stack, health, updates, unmarked) {
  const v = rosterVersion(stack, health && health.services, updates);
  if (!v) return '';
  // No lead service: naming one of several equals would be arbitrary.
  if (!v.service) {
    const label = v.more + (v.more === 1 ? ' service' : ' services');
    return `<span class="ver-count"${titleAttr('No single main service — open the row for every version')}>${label}</span>`;
  }
  const more =
    v.more > 0
      ? `<span class="ver-count"${titleAttr(v.more + ' more service' + (v.more === 1 ? '' : 's') + ' — open the row for every version')}>+${v.more}</span>`
      : '';
  const upd = !unmarked && updates ? updates[v.service] : undefined;
  return serviceVersionHTML(v.service, v.image, true, upd) + more;
}

// Stacks-row Update cell: the nearest update of the stack in a word; empty without one.
function rosterUpdateCellHTML(updates) {
  const u = stackUpdate(updates);
  if (!u) return '<span class="roster-update"></span>';
  const level = u.level ? ` data-level="${escapeAttr(u.level)}"` : '';
  return `<span class="roster-update"><span data-testid="stack-update"${level}${titleAttr(u.title)}>${escapeHtml(u.text)}</span></span>`;
}

// A parked stack's cell stays empty (never polled) so the grid lines up.
function rosterVersionCellHTML(stack, health, disabled, updates) {
  const inner = disabled ? '' : rosterVersionInnerHTML(stack, health, updates, true);
  return `<span class="col-version" data-testid="roster-version">${inner}</span>`;
}

// A live in-flight deploy wins (a peer row always passes false); a parked or never deployed stack says so in its state word only.
function rosterStatusHTML(entry, deploying, healthStatus) {
  if (deploying) return badgeHTML(STATUS.DEPLOYING);
  if (entry.disabled || !entry.last_status) return '';
  return badgeHTML(entry.last_status, deployBadgeHealth(entry.last_status, true, healthStatus));
}

// Held (ADR-0062): the new version failed after it started; a pre-start failure still retried carries retry_at (ADR-0064).
function heldTitle(stack, held) {
  const when = held.since ? ' ' + formatTime(held.since) + ' (' + fullTime(held.since) + ')' : '';
  const commit = held.commit ? ' at ' + held.commit.slice(0, 7) : '';
  if (held.retry_at) {
    const tries = held.attempts === 1 ? '1 attempt' : held.attempts + ' attempts';
    return (
      'The change' +
      commit +
      ' failed before it started (' +
      tries +
      ' so far),' +
      when +
      '. Next attempt ' +
      fullTime(held.retry_at) +
      '; if it keeps failing, it is held.'
    );
  }
  const how = held.attempts
    ? 'failed ' + held.attempts + ' times before it started, last'
    : outcomeLabel(held.status);
  return (
    'The change' +
    commit +
    ' ' +
    how +
    when +
    '. It is not retried until a new commit changes ' +
    stack +
    '.'
  );
}

// Healthy of all containers, a stopped on-demand one included; empty without any. Not a control.
function rosterHealthHTML(health) {
  const services = (health && health.services) || [];
  if (!health || !health.status || !services.length) return '';
  const ok = services.filter(function (s) {
    return s.status === HEALTH.HEALTHY || (s.on_demand && s.status === HEALTH.STOPPED);
  }).length;
  const title = services
    .map(function (s) {
      return s.name + ': ' + (s.status || s.state);
    })
    .join('\n');
  return `<span class="health-pill" data-testid="health-pill" data-health="${escapeAttr(health.status)}"${titleAttr(title)}>${ok} of ${services.length}</span>`;
}

function outcomeLabel(status) {
  if (status === STATUS.ROLLED_BACK) return 'rolled back';
  if (status === STATUS.ROLLED_BACK_UNHEALTHY) return 'rolled back · unhealthy';
  if (status === STATUS.HEAL_EXHAUSTED) return 'self-heal failed';
  return status;
}

// Detail panel's last-deploy mini-history: terminal outcomes as dots, oldest to newest, so a success cannot paper over the rollback behind it. recent arrives newest-first.
// Decoration (aria-hidden); empty under two records. nowMs keeps it pure.
function outcomeStripHTML(recent, nowMs) {
  const recs = recent || [];
  if (recs.length < 2) return '';
  const dots = recs
    .slice()
    .reverse()
    .map(function (r) {
      const age = phaseDuration(nowMs - new Date(r.at).getTime());
      const title =
        outcomeLabel(r.status) +
        ' · ' +
        age +
        ' ago' +
        (r.commit ? ' · ' + shortSHA(r.commit) : '');
      return `<span class="outcome-dot" data-testid="outcome-dot" data-status="${escapeAttr(r.status)}"${titleAttr(title)}></span>`;
    })
    .join('');
  return `<span class="outcome-strip" data-testid="outcome-strip" aria-hidden="true"${titleAttr('Last ' + recs.length + ' deploys, oldest to newest')}>${dots}</span>`;
}

// Newest bad outcome when later successes took the badge; the server omits last_incident when the badge already says it.
function lastIncidentHTML(incident, nowMs) {
  if (!incident || !incident.status) return '';
  const glyph = incident.status.indexOf('rolled_back') === 0 ? '↺' : '✗';
  const age = phaseDuration(nowMs - new Date(incident.at).getTime());
  return `<span class="last-incident" data-testid="last-incident"${titleAttr(fullTime(incident.at))}>${glyph} ${escapeHtml(outcomeLabel(incident.status))} · ${escapeHtml(age)} ago</span>`;
}

// The Stacks view's single-choice chip row (UI_SPEC.md "Stacks view"): counts by chip id; a zero chip shows only when it is All or active.
function rosterChipsHTML(counts, active, chips = ROSTER_CHIPS, noun = ['stack', 'stacks']) {
  return chips
    .filter(function (c) {
      return counts[c[0]] || c[0] === 'all' || c[0] === active;
    })
    .map(function (c) {
      const id = c[0];
      const n = counts[id] || 0;
      const on = id === active;
      const name = `${c[1]}, ${n} ${noun[n === 1 ? 0 : 1]}`;
      const testid = id === 'update' ? ' data-testid="roster-update-chip"' : '';
      return (
        `<button type="button" class="clog-chip${on ? ' active' : ''}" data-chip="${id}"${testid} ` +
        `role="radio" aria-checked="${on}" tabindex="${on ? 0 : -1}" aria-label="${escapeAttr(name)}">` +
        `${escapeHtml(c[1])} <span class="sc-count">${n}</span></button>`
      );
    })
    .join('');
}

// Marks a row that collapsed identical repeats (ADR-0056), e.g. "×199"; borrows the fold line's ↻. Empty for a one-off.
function repeatNoteHTML(rec) {
  const note = repeatNote(rec);
  if (!note) return '';
  return (
    `<span class="repeat-note" data-testid="repeat-note"${tapTipAttr(note.title)}>` +
    `<span class="hp-fold-glyph">↻</span>${escapeHtml(note.label)}</span>`
  );
}

function autosyncDetailHTML(entry, item, nowMs) {
  if (item) {
    const n = item.changed_files ? item.changed_files.length : 0;
    return `<span class="warn">${n} file${n === 1 ? '' : 's'}</span> · waiting <span data-testid="wait-cell">${waitedSince(item.since, nowMs)}</span>`;
  }
  if (!entry.effective) return 'paused · no changes';
  return 'synced';
}

// pos is a number only in the queue list; the all-stacks list passes null.
function autosyncPosText(pos, queued) {
  if (pos !== null) return String(pos);
  return queued ? '●' : '';
}

const AUTOSYNC_REASONS = ['global', 'stack'];

// A per-stack pause reads as where it was set: the config, or this session's override.
function autosyncReasonLabel(reason, entry) {
  if (reason !== 'stack') return reason;
  return entry.overridden ? 'paused here' : 'paused in config';
}

// An unknown reason is escaped onto the neutral reason-unknown class.
function autosyncReasonChipHTML(entry, item) {
  const reason = item ? item.reason : reasonFromSnap(entry);
  if (entry.effective || !reason) return '';
  const cls = AUTOSYNC_REASONS.indexOf(reason) !== -1 ? reason : 'unknown';
  return `<span class="reason reason-${cls}">${escapeHtml(autosyncReasonLabel(reason, entry))}</span>`;
}

// Names the action the click performs, not the current state.
function autosyncSwitchTitle(entry) {
  return `${entry.effective ? 'Pause' : 'Resume'} autosync`;
}

function autosyncRowHTML(entry, pos, item, nowMs) {
  const inQueue = pos !== null;
  const posCell = `<div class="qpos${inQueue ? '' : ' blank'}">${autosyncPosText(pos, item)}</div>`;
  const rowTestid = inQueue ? 'queue-item' : 'stack-item';
  // Only the all-stacks list tags the switch, so a queued stack does not expose two.
  const swTestid = inQueue ? '' : ' data-testid="stack-switch"';
  return (
    `<div class="stack-row" data-testid="${rowTestid}" data-stack="${escapeAttr(entry.name)}">` +
    posCell +
    `<div class="stack-meta">` +
    `<div class="stack-name">${escapeHtml(entry.name)}${autosyncReasonChipHTML(entry, item)}</div>` +
    `<div class="stack-detail">${autosyncDetailHTML(entry, item, nowMs)}</div>` +
    `</div>` +
    `<div class="sw${entry.effective ? ' on' : ''}"${swTestid} role="switch" aria-checked="${entry.effective}"` +
    ` tabindex="0" data-stack="${escapeAttr(entry.name)}"${tapTipAttr(autosyncSwitchTitle(entry))}></div>` +
    `</div>`
  );
}

const SHIP_ICON = iconHTML('run-ship', 'ds-ico');

function runSummaryHTML(active, up) {
  if (active.length === 0 && up.length === 0) return EMPTY_STATES.runNone.text;
  if (active.length > 0) {
    return (
      `<b>${escapeHtml(active.join(', '))}</b> deploying` +
      (up.length ? ' · ' + up.length + ' more this run' : ' · last in this run')
    );
  }
  return up.length + ' stack' + (up.length === 1 ? '' : 's') + ' upcoming';
}

function runRowHTML(name, badge, detail, isActive) {
  return (
    `<div class="run-row${isActive ? ' active' : ''}" data-stack="${escapeAttr(name)}">` +
    `<span class="run-badge${isActive ? ' ship' : ''}">${badge}</span>` +
    `<div><div class="run-name">${escapeHtml(name)}</div>` +
    `<div class="run-detail">${detail}</div></div>` +
    `</div>`
  );
}

const EMPTY_KINDS = ['none', 'filtered', 'loading'];

const FIND_HINT = 'Type a stack name or at least 4 characters of a commit id.';

function findHitHTML(kind, i, inner) {
  return `<button type="button" class="btn" data-variant="ghost" data-find="${kind}" data-i="${i}">${inner}</button>`;
}

function findSectionHTML(title, buttons) {
  return `<section><h3 class="eyebrow">${title}</h3>${buttons}</section>`;
}

function findStackHTML(r, i, o) {
  return findHitHTML(
    'stack',
    i,
    '<span class="stack-icon" data-testid="stack-icon"></span>' +
      `<span class="find-name">${escapeHtml(r.entry.name)}</span>` +
      (o.multiHost ? o.hostTag(r.host) : '') +
      `<span class="badge" data-tone="${escapeAttr(r.state.tone)}">${escapeHtml(r.state.word)}</span>`,
  );
}

function findDeployHTML(d, i, o) {
  const time = timeLabelPair(d.ts, o.absolute);
  return findHitHTML(
    'deploy',
    i,
    `<span class="find-name">${escapeHtml(d.stack)}</span>` +
      badgeHTML(d.status) +
      `<span class="find-time">${escapeHtml(time.text)}</span>` +
      `<span class="find-sha">${escapeHtml(d.commit.slice(0, 7))}</span>`,
  );
}

// Find's offer below (or instead of) its results; ask: {sha, online}.
function findAskHTML(ask, note) {
  if (!ask.online) return emptyHTML('none', 'No connection to skipper.');
  return btnHTML(`Ask skipper about commit ${shortSHA(ask.sha)}`, {
    attrs: ' data-find="ask" data-testid="find-ask"',
    extra: note ? '<span class="find-note">Not among the recent pushes</span>' : '',
  });
}

function commitItemHTML(item) {
  const stack = escapeAttr(item.stack);
  const name = isPseudoStack(item.stack)
    ? `<span class="pi-name">${escapeHtml(item.stack)}</span>`
    : btnHTML(item.stack, { variant: 'ghost', attrs: ` data-ask="open" data-stack="${stack}"` });
  return (
    `<div class="ar-body push-item" data-testid="commit-item" data-stack="${stack}">` +
    '<div class="pi-head">' +
    name +
    `<span class="badge" data-tone="${item.tone}">${item.word}</span></div>` +
    (item.reason ? `<p class="pi-reason">${escapeHtml(item.reason)}</p>` : '') +
    (item.error ? `<pre class="dp-output">${escapeHtml(item.error)}</pre>` : '') +
    '</div>'
  );
}

// status: the API's answer; o: host ('' with one host), several.
function commitAnswerHTML(status, o) {
  const a = commitAnswer(status);
  const facts =
    `Answer of ${o.host || 'this host'} about commit ${shortSHA(status.commit)}, ` +
    `as of the synced commit ${shortSHA(status.head)}.` +
    (o.several ? ' Other hosts are not asked from here; open their skipper.' : '');
  const lines = a.why.concat(a.todo || []);
  return (
    '<div data-testid="commit-answer">' +
    '<div class="push-summary">' +
    '<div class="eyebrow">Is it live?</div>' +
    `<h3 class="now-headline" data-testid="commit-sentence" data-tone="${a.tone}">${escapeHtml(a.sentence)}</h3>` +
    `<p class="push-facts">${escapeHtml(facts)}</p>` +
    lines.map((line) => `<p class="pi-reason">${escapeHtml(line)}</p>`).join('') +
    '</div>' +
    a.items.map(commitItemHTML).join('') +
    '</div>'
  );
}

// Find's result area once skipper is asked. ask: {sha, state: asking|answer|error, status, code}.
function commitViewHTML(ask, o) {
  if (ask.state === 'asking') return emptyHTML('loading', 'Asking skipper…');
  const back = btnHTML('Back to results', { variant: 'ghost', attrs: ' data-ask="back"' });
  if (ask.state === 'answer') return back + commitAnswerHTML(ask.status, o);
  const error = commitAskError(ask.code, ask.sha);
  const retry = btnHTML('Try again', { tone: 'warn', attrs: ' data-ask="retry"' });
  return (
    back +
    noticeHTML(error.text, {
      tone: 'warn',
      testid: 'commit-error',
      action: error.retry ? retry : '',
    })
  );
}

// The result area of the Find dialog.
function findResultsHTML(results, o) {
  const { stacks, deploys, moreStacks } = results;
  // The note would be false beside a loaded deploy, and early before the first snapshot.
  const offer = o.ask ? findAskHTML(o.ask, !deploys.length && !o.loading) : '';
  if (!stacks.length && !deploys.length) {
    if (o.loading) return emptyHTML('loading', 'Loading the state of your stacks…') + offer;
    if (offer) return offer;
    return emptyHTML('none', o.q ? `Nothing found for “${o.q}”. ${FIND_HINT}` : FIND_HINT);
  }
  let html = '';
  if (stacks.length) {
    let buttons = stacks
      .map(function (r, i) {
        return findStackHTML(r, i, o);
      })
      .join('');
    if (moreStacks)
      buttons += findHitHTML('all', 0, `All ${stacks.length + moreStacks} matches in Stacks`);
    html += findSectionHTML('Stacks', buttons);
  }
  if (deploys.length) {
    const buttons = deploys
      .map(function (d, i) {
        return findDeployHTML(d, i, o);
      })
      .join('');
    html += findSectionHTML('Deploys', buttons);
  }
  return html + offer;
}

// The one empty/loading state (P3). text/sub are plain text; only a “quoted” part is set in mono. action adds the way out.
function emptyHTML(kind, text, sub, action) {
  if (EMPTY_KINDS.indexOf(kind) === -1) throw new Error(`unknown empty kind "${kind}"`);
  const main = escapeHtml(text).replace(/“([^”]*)”/g, '“<span class="empty-q">$1</span>”');
  return (
    `<div class="empty" data-kind="${kind}">` +
    (kind === 'loading' ? '<span class="sk-spin"></span>' : '') +
    `<p class="empty-main">${main}</p>` +
    (sub ? `<p class="empty-sub">${escapeHtml(sub)}</p>` : '') +
    (action
      ? `<button type="button" class="empty-action" data-empty-action>${escapeHtml(action)}</button>`
      : '') +
    `</div>`
  );
}

// emptyHTML for a named EMPTY_STATES entry.
function emptyStateHTML(name) {
  const e = EMPTY_STATES[name];
  return emptyHTML(e.kind, e.text, e.sub, e.action);
}

function runListHTML(active, up) {
  const rows = active
    .map(function (n) {
      return runRowHTML(n, SHIP_ICON, 'deploying now', true);
    })
    .concat(
      up.map(function (n, i) {
        return runRowHTML(n, String(i + 1), i === 0 ? 'next' : 'then', false);
      }),
    );
  return rows.length ? rows.join('') : emptyStateHTML('runNone');
}

// Links the commit the lead names: only the SHA token watchedSummary produced is swapped, after escaping (`[0-9a-f]{7}` survives it); other phrasings stay plain text (UNCHANGED_SINCE).
function watchedLeadHTML(entry, fileCount, repoBase) {
  const text = escapeHtml(
    watchedSummary(entry.last_status || '', entry.last_commit || '', fileCount, entry.disabled),
  );
  const commit = entry.last_commit || '';
  if (!commit) return text;
  const token = UNCHANGED_SINCE + shortSHA(commit);
  if (text.indexOf(token) === -1) return text;
  return text.replace(
    token,
    UNCHANGED_SINCE + commitLinkHTML(commit, { base: repoBase, title: commit }),
  );
}

function watchedPanelHTML(entry, repoBase) {
  // The stack's own settings are hashed under a synthetic non-path key (ADR-0043), listed separately so nobody hunts for a file.
  const items = (entry.watched || []).map(function (f) {
    return `<li class="wp-file" data-testid="watched-file">${escapeHtml(f)}</li>`;
  });
  if (entry.watched_config) {
    items.push(
      '<li class="wp-config" data-testid="watched-config">' +
        'plus this stack&rsquo;s settings in the host <code>skipper.yml</code></li>',
    );
  }
  return (
    `<div class="wp-lead" data-testid="watched-lead">${watchedLeadHTML(entry, items.length, repoBase)}</div>` +
    (items.length ? `<ul class="wp-files">${items.join('')}</ul>` : '')
  );
}

function setupValueHTML(row, stack, repoBase) {
  if (row.id === 'autosync') {
    const sw = row.switchable
      ? `<button type="button" class="sw${row.on ? ' on' : ''}" role="switch" aria-checked="${row.on}" aria-label="Autosync for ${escapeAttr(stack)}" data-action="setup-autosync" data-testid="setup-autosync" data-pause-stack="${escapeAttr(stack)}"></button>`
      : '';
    const note = row.note ? `<div class="dp-setup-note">${row.note}</div>` : '';
    return `<div class="dp-setup-sw">${sw}<span>${row.text}</span></div>${note}`;
  }
  if (row.commands) {
    return row.commands
      .map(function (c) {
        return `<div class="hooks-cmd" data-testid="hooks-cmd"><span class="hk-prompt">$</span> ${escapeHtml(c)}</div>`;
      })
      .join('');
  }
  if (row.services) {
    const names = row.services
      .map(function (s) {
        return `<span data-testid="rollout-service">${escapeHtml(s)}</span>`;
      })
      .join(', ');
    return `On for ${names}`;
  }
  if (row.id === 'triggers') {
    return `<div class="watched-panel" data-testid="watched-panel" data-watched-for="${escapeAttr(stack)}">${watchedPanelHTML(row.entry, repoBase)}</div>`;
  }
  return escapeHtml(row.text);
}

function deviationBadgesHTML(items) {
  return items
    .map(function (item) {
      const word = DEVIATION_WORDS[item.kind] || item.kind;
      return `<span class="badge" data-tone="accent">${escapeHtml(word)}</span>`;
    })
    .join('');
}

// The line under a container's row that differs from the last deploy.
function svcChangedHTML(service, items) {
  if (!items || !items.length) return '';
  return (
    `<div class="hp-changed" data-testid="svc-changed" data-service="${escapeAttr(service)}">` +
    `${deviationBadgesHTML(items)}<span>differs from what skipper deployed</span></div>`
  );
}

// The row of a differing service that has no container row.
function svcRowlessHTML(service, items) {
  const gone = items.find(function (item) {
    return item.kind === 'missing';
  });
  const text = gone
    ? `skipper deployed ${gone.deployed}. No container exists.`
    : 'differs from what skipper deployed';
  return (
    `<div class="hp-changed" data-testid="${gone ? 'svc-missing' : 'svc-changed'}" ` +
    `data-service="${escapeAttr(service)}"><span class="hp-name">${escapeHtml(service)}</span>` +
    `${deviationBadgesHTML(items)}<span>${escapeHtml(text)}</span></div>`
  );
}

// The Setup tab; rows are setupRows'.
function setupHTML(stack, rows, repoBase) {
  const items = rows
    .map(function (row) {
      return (
        `<div class="dp-setup-row" data-testid="setup-row" data-row="${row.id}">` +
        `<dt class="eyebrow">${row.label}</dt>` +
        `<dd>${setupValueHTML(row, stack, repoBase)}</dd></div>`
      );
    })
    .join('');
  return (
    `<dl>${items}</dl>` +
    '<p class="dp-setup-foot">All of this except the pause is set in Git, not here.</p>'
  );
}

function filesPanelHTML(files, fileChanges) {
  return files
    .map(function (f) {
      return (
        `<span class="file-path">${escapeHtml(f)}</span>` + changeAttributionHTML(fileChanges, f)
      );
    })
    .join('<br>');
}

// Drops the leading git header block (the section header names the file); lines join without a separator since '\n' would add blank lines under `white-space: pre`.
function diffContentHTML(diff) {
  const lines = diff.split('\n');
  let start = 0;
  while (start < lines.length && classifyDiffLine(lines[start]) === 'diff-meta') start++;
  return lines
    .slice(start)
    .map(function (line) {
      const cls = classifyDiffLine(line);
      return `<span class="diff-line${cls ? ' ' + cls : ''}">${escapeHtml(line)}</span>`;
    })
    .join('');
}

function diffStatHTML(diff) {
  const st = diffStat(diff);
  return `<span class="df-stat"><span class="df-add">+${st.add}</span><span class="df-del">−${st.del}</span></span>`;
}

// A lone file starts expanded.
function diffPanelHTML(diffs, commits, meta, repoBase) {
  const files = Object.keys(diffs);
  const singleFile = files.length === 1;
  const fileChanges = meta && meta.fileChanges;
  return (
    renderCommitHead(commits, repoBase) +
    files
      .map(function (f) {
        const name = f.split('/').pop() || f;
        return (
          `<div class="diff-file-section">` +
          `<div class="diff-file-header${singleFile ? ' expanded' : ''}">` +
          iconHTML('action-chevron') +
          `<span>${escapeHtml(name)}</span>${diffStatHTML(diffs[f])}${changeAttributionHTML(fileChanges, f)}</div>` +
          `<div class="diff-content">${diffContentHTML(diffs[f])}</div>` +
          `</div>`
        );
      })
      .join('')
  );
}

// Hook-phase chip on a deploying row, with the button opening the hook's output (ADR-0038).
function hookPhaseHTML(hr) {
  const n = hr.total > 1 ? ' ' + hr.index + '/' + hr.total : '';
  return (
    `<span class="hk-dot"></span>${escapeHtml(hr.phase)} hook${n}` +
    `<button class="clog-btn hook-log-btn" type="button" data-testid="clog-btn" ` +
    `data-hook-log="${escapeAttr(hr.stack)}"${tapTipAttr("View this hook's output in the log")} ` +
    `aria-label="View hook log">${CLOG_ICON}</button>`
  );
}

function rolloutPhaseHTML(rr) {
  const n = rr.total > 1 ? ' (' + rr.index + '/' + rr.total + ')' : '';
  return `<span class="hk-dot"></span>rolling ${escapeHtml(rr.service)}${n}`;
}

// A count above 1 marks the line as standing for a folded run that began at `first`.
function logLineHTML(entry, count, first) {
  const html = logLineBodyHTML(entry);
  if (!(count > 1)) return html;
  const title = `${count} identical lines between ${fullTime(first)} and ${fullTime(entry.time)}`;
  return `${html}<span class="repeat-note" data-testid="log-fold"${tapTipAttr(title)}>×${count}, same line folded</span>`;
}

// Level `cmd` (child-process output) gets a command prefix and no attrs blob.
function logLineBodyHTML(entry) {
  const attrs = entry.attrs || {};
  // The stack attr is a prominent prefix; hook output carries one too (ADR-0038). In the Logs view it filters to that stack (CSS and click handler scoped to #log-pane, so the hook-log panel's reuse stays inert).
  const stack = attrs.stack
    ? `<span class="log-stack" data-testid="stack-prefix" data-stack="${escapeAttr(attrs.stack)}"` +
      ` role="button" tabindex="0"${titleAttr('Filter the log to this stack')}>[${escapeHtml(attrs.stack)}]</span>`
    : '';
  const msg = `<span class="log-msg">${escapeHtml(entry.msg)}</span>`;
  let html = `<span class="log-time"${tapTipAttr(fullTime(entry.time))}>${escapeHtml(logTime(entry.time))}</span>`;
  if (logLineLevel(entry) === 'cmd') {
    return (
      html +
      stack +
      `<span class="log-cmd" data-testid="cmd-prefix">[${escapeHtml(attrs.cmd)}]</span>` +
      msg
    );
  }
  // A message the console narrates is narrated here too.
  const story = logNarrative(entry);
  if (story) return html + narratedLineHTML(story, attrs);

  html +=
    `<span class="log-level ${levelClass(entry.level)}" data-testid="level-badge">${escapeHtml(entry.level)}</span>` +
    stack +
    msg;
  if (attrs.event_id) {
    html += `<button class="files-pill log-diff-pill" data-testid="diff-pill" data-event-id="${escapeAttr(attrs.event_id)}">diff</button>`;
  }
  const pairs = Object.keys(attrs)
    .filter(function (k) {
      return k !== 'stack' && k !== 'event_id';
    })
    .map(function (k) {
      return `${escapeHtml(k)}=${escapeHtml(attrs[k])}`;
    });
  if (pairs.length > 0) html += `<span class="log-attrs">${pairs.join(' ')}</span>`;
  return html;
}

// Absent parts leave no empty column, or lines stop aligning.
function narratedLineHTML(story, attrs) {
  let html = `<span class="log-glyph ${story.tone ? 'tone-' + story.tone : ''}" data-testid="log-glyph" aria-hidden="true">${escapeHtml(story.glyph)}</span>`;
  if (story.stack) {
    // Only a real stack attr is a filter control (bracketed); a synthesised label like "peer argoneon" renders plain so the two are not confused.
    html += attrs.stack
      ? `<span class="log-stack" data-testid="stack-prefix" data-stack="${escapeAttr(attrs.stack)}"` +
        ` role="button" tabindex="0"${titleAttr('Filter the log to this stack')}>[${escapeHtml(attrs.stack)}]</span>`
      : `<span class="log-stack">${escapeHtml(story.stack)}</span>`;
  }
  if (story.text) {
    html += `<span class="log-msg ${story.textTone ? 'tone-' + story.textTone : ''}">${escapeHtml(story.text)}</span>`;
  }
  if (story.segments) {
    html += story.segments
      .map(function (s) {
        return `<span class="log-seg ${s.tone ? 'tone-' + s.tone : 'log-dim'}">${escapeHtml(s.text)}</span>`;
      })
      .join('<span class="log-dim">·</span>');
  }
  if (story.dim) html += `<span class="log-dim">${escapeHtml(story.dim)}</span>`;
  if (attrs.event_id) {
    html += `<button class="files-pill log-diff-pill" data-testid="diff-pill" data-event-id="${escapeAttr(attrs.event_id)}">diff</button>`;
  }
  return html;
}

// Same classes as the diff panel. Content arrives clamped by internal/logbuf, whose "… (N lines omitted)" marker renders as a plain line.
function logDiffBlockHTML(diff) {
  const lines = String(diff).replace(/\n$/, '').split('\n');
  return (
    `<div class="log-diff" data-testid="log-diff">` +
    lines
      .map(function (l) {
        return `<span class="diff-line ${classifyDiffLine(l)}">${escapeHtml(l)}</span>`;
      })
      .join('') +
    `</div>`
  );
}

const HISTORY_HINT = 'Tap a deploy for its output and what changed.';
const HISTORY_DIFF_TEXT = Object.freeze({
  loading: 'Loading what changed…',
  gone: 'The diff of this deploy is no longer kept. The commit is on the forge.',
});

// The diff block of an opened entry; an error leaves it empty for the caller's notice and its Retry.
function historyDiffHTML(diff, repoBase) {
  if (diff.state !== 'ok') return escapeHtml(HISTORY_DIFF_TEXT[diff.state] || '');
  if (!Object.keys(diff.diffs).length) return 'No diff recorded.';
  return `<div class="diff-panel" data-testid="diff-panel">${diffPanelHTML(diff.diffs, null, null, repoBase)}</div>`;
}

function historySectionHTML(title, body) {
  return `<div class="ar-section"><div class="eyebrow">${escapeHtml(title)}</div>${body}</div>`;
}

// The opened body of one History entry; o: repoBase, drift, diff ({state, diffs, commits}, absent when there is none to fetch).
function historyDetailHTML(rec, o) {
  const parts = [];
  const healed = rec.status === STATUS.HEALED || rec.status === STATUS.HEAL_EXHAUSTED;
  if (healed && o.drift && o.drift.length) {
    parts.push(historySectionHTML('Why skipper stepped in', driftListHTML(o.drift)));
  }
  if (rec.error) {
    const cause = deployFailure(rec.error).cause;
    const lead =
      cause && cause !== rec.error ? `<div class="ar-cause">${escapeHtml(cause)}</div>` : '';
    parts.push(
      historySectionHTML(
        'Output',
        `${lead}<pre class="dp-output" tabindex="0" data-testid="history-output">${escapeHtml(rec.error)}</pre>`,
      ),
    );
  }
  if (o.diff) {
    const n = rec.changed_files;
    parts.push(
      historySectionHTML(
        `What changed · ${n} file${n === 1 ? '' : 's'}`,
        `<div class="ar-diff" data-testid="history-diff" data-state="${o.diff.state}">${historyDiffHTML(o.diff, o.repoBase)}</div>`,
      ),
    );
  }
  const commits = (o.diff && o.diff.commits) || [];
  if (commits.length) {
    parts.push(commitListHTML(commits, o.repoBase, true));
  } else if (rec.commit_sha) {
    parts.push(`<span class="ar-commit">${escapeHtml(shortSHA(rec.commit_sha))}</span>`);
  }
  const href = commitURL(o.repoBase, rec.commit_sha || (commits[0] && commits[0].sha));
  if (href) {
    parts.push(
      `<a class="sha-link ar-forge" href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">Commit on the forge</a>`,
    );
  }
  return parts.join('');
}

// History entries of one stack; absolute picks the leading timestamp. Routine runs are folded (foldAuditRecords) like the health timeline, with the verbatim list behind a toggle; opts.id is its page-unique aria-controls slug.
function auditRowsHTML(records, absolute, opts) {
  const o = opts || {};
  const time = function (ts) {
    return absolute ? fullTime(ts) : formatTime(ts);
  };

  const foldLine = function (run) {
    const bad = AUDIT_BAD_STATUSES.indexOf(run.status) !== -1;
    const what = bad ? 'identical repeats of the failure above' : 'routine outcomes';
    let text;
    if (run.status === STATUS.SUCCESS) {
      text = 'more successful deploys, folded because nothing went wrong';
    } else {
      const noun = AUDIT_FOLD_NOUN[run.status] || auditStatusLabel(run.status);
      const oldest = run.records[run.records.length - 1];
      const files = run.records.reduce(function (sum, rec) {
        return sum + (rec.changed_files || 0);
      }, 0);
      text =
        `more ${noun} since ${time(oldest.timestamp)}` +
        (files ? ' · ' + files + ' file' + (files > 1 ? 's' : '') : '');
    }
    return (
      `<button type="button" class="hp-phase hp-fold ar-fold" data-testid="audit-fold" data-status="${escapeAttr(run.status)}" data-first="${escapeAttr(historyEntryKey(run.records[0]))}" aria-expanded="false"` +
      titleAttr(`${what}, folded`) +
      '>' +
      `<span class="hp-fold-glyph">↻</span>` +
      `<span><span class="hp-count">${run.records.length}</span> ${escapeHtml(text)}</span>` +
      `</button>`
    );
  };

  const rows = function (recs, withTestid) {
    return recs
      .map(function (r) {
        const abs = fullTime(r.timestamp),
          rel = formatTime(r.timestamp);
        const tried =
          r.repeat_count >= 2
            ? `<span class="ar-tried" data-testid="repeat-note">tried ${r.repeat_count}×</span>`
            : '';
        const sha = r.commit_sha
          ? `<span class="ar-sha">${escapeHtml(shortSHA(r.commit_sha))}</span>`
          : '';
        const dur = r.duration_ms
          ? `<span class="ar-dur">${escapeHtml(formatDuration(r.duration_ms))}</span>`
          : '';
        const files = r.changed_files
          ? `<span class="ar-files">${r.changed_files} file${r.changed_files > 1 ? 's' : ''}</span>`
          : '';
        return (
          `<button type="button" class="audit-row"${withTestid ? ' data-testid="history-entry"' : ''} aria-expanded="false" data-status="${escapeAttr(r.status)}" data-entry="${escapeAttr(historyEntryKey(r))}">` +
          `<span class="ar-status">${badgeHTML(r.status)}</span>` +
          tried +
          `<span class="ar-time" data-ts="${escapeAttr(r.timestamp)}"${titleAttr(absolute ? rel : abs)}>${escapeHtml(absolute ? abs : rel)}</span>` +
          sha +
          dur +
          files +
          `</button>`
        );
      })
      .join('');
  };

  const items = foldAuditRecords(records);
  const folded = items
    .map(function (it) {
      return it.kind === 'run' ? foldLine(it) : rows([it.record], true);
    })
    .join('');
  if (!items.length) return '';
  const hint = `<p class="ar-hint">${HISTORY_HINT}</p>`;
  if (
    !items.some(function (it) {
      return it.kind === 'run';
    })
  ) {
    return hint + folded;
  }
  // aria-controls needs a document-unique id (several histories can be open), which only the caller can guarantee.
  const rawID = o.id ? `ap-raw-${o.id}` : '';
  const controls = rawID ? ` aria-controls="${escapeAttr(rawID)}"` : '';
  return (
    hint +
    `<div class="ap-history"><div class="ap-folded">${folded}</div>` +
    foldToggleHTML(
      'audit-fold-toggle',
      controls,
      `all ${records.length} deploys`,
      'fold routine outcomes',
    ) +
    `<div class="ap-raw"${rawID ? ` id="${escapeAttr(rawID)}"` : ''}>${rows(records, false)}</div>` +
    `</div>`
  );
}

// The caller decides whether a filter is warranted (a single-service stack needs none).
function clogSvcsHTML(services, selected) {
  const chips = services
    .map(function (s) {
      const on = selected.indexOf(s.name) !== -1;
      return (
        `<button class="clog-chip${on ? ' active' : ''}" type="button" ` +
        `data-svc="${escapeAttr(s.name)}">${escapeHtml(s.name)}</button>`
      );
    })
    .join('');
  return (
    '<div class="clog-svcs clog-hide" data-testid="clog-svcs">' +
    '<span class="clog-svcs-lbl">service</span>' +
    `<button class="clog-chip${selected.length ? '' : ' active'}" type="button" data-svc="">all</button>` +
    chips +
    '</div>'
  );
}

// Detail panel (docs/dev/ui-redesign-plan.md §3.2); app-roster.js resolves state and wires clicks (controls carry data-action).

const CLOSE_ICON = iconHTML('action-close');
const JUMP_ICON = iconHTML('action-jump');
const BACK_ICON = iconHTML('action-back');
const PAUSE_ICON = iconHTML('action-pause');
const PLAY_ICON = iconHTML('action-play');

// The Now page's pieces; the model is nowModel's.
function nowHeadHTML(model) {
  if (!model.headline) return '';
  return (
    `<h2 class="now-headline" data-testid="now-headline" data-tone="${model.tone}">${escapeHtml(model.headline)}</h2>` +
    `<p class="now-sub" data-testid="now-sub">${escapeHtml(model.sub)}</p>`
  );
}

function nowEntryHTML(e, multiHost) {
  const tags = e.tags
    .map(function (tag) {
      return stateTagHTML(e.roster, tag);
    })
    .join('');
  return (
    `<button type="button" class="now-entry" data-testid="now-entry" data-stack="${escapeAttr(e.name)}" data-host="${escapeAttr(e.host)}" data-kind="${e.kind}">` +
    stackIconHTML() +
    `<span class="now-name">${escapeHtml(e.name)}</span>` +
    (multiHost ? hostTagHTML(e.host, e.slot) : '') +
    rosterStateCellHTML(e) +
    `<span class="now-sentence">${escapeHtml(e.sentence)}</span>` +
    tags +
    '</button>'
  );
}

function nowGroupHTML(group, multiHost) {
  const note = group.note ? ` <span class="now-group-note">${escapeHtml(group.note)}</span>` : '';
  const entries = group.entries
    .map(function (e) {
      return nowEntryHTML(e, multiHost);
    })
    .join('');
  return (
    `<section class="now-group" data-testid="now-group" data-group="${group.key}">` +
    `<h3 class="now-group-head"><span class="eyebrow">${escapeHtml(group.title)}</span> <span class="now-group-count">${group.entries.length}</span>${note}</h3>` +
    entries +
    '</section>'
  );
}

function nowHostsCardHTML(card) {
  const lines = card.lines
    .map(function (l) {
      return (
        '<div class="now-host">' +
        `<span class="host-dot ${l.reachable ? 'up' : 'stale'}" aria-hidden="true"></span>` +
        `<span class="now-host-name">${escapeHtml(l.host)}</span> ` +
        `<span class="now-host-text">${escapeHtml(l.text)}</span>` +
        '</div>'
      );
    })
    .join('');
  return (
    '<section class="now-hosts">' +
    `<h3 class="eyebrow">${escapeHtml(card.title)}</h3>` +
    lines +
    btnHTML('Open the full list', { attrs: ' data-testid="now-open-stacks"' }) +
    '</section>'
  );
}

function nowEmptyHTML() {
  return emptyStateHTML('nowEmpty');
}

function nowLoadingHTML() {
  return emptyStateHTML('nowLoading');
}

// The one button (K9): variant secondary (default), primary or ghost; tone warn; size sm marks a dense cluster.
// o.attrs is a raw attribute string, already escaped by the caller; o.extra is trailing HTML; o.href renders a link.
function btnHTML(label, opts) {
  const o = opts || {};
  const data =
    ` data-variant="${escapeAttr(o.variant || 'secondary')}"` +
    (o.tone ? ` data-tone="${escapeAttr(o.tone)}"` : '') +
    (o.size ? ` data-size="${escapeAttr(o.size)}"` : '') +
    (o.iconOnly ? ` aria-label="${escapeAttr(label)}"` : '') +
    (o.attrs || '');
  const inner =
    (o.icon || '') +
    (o.iconOnly ? '' : `<span class="btn-lbl">${escapeHtml(label)}</span>`) +
    (o.extra || '');
  if (o.href) return `<a class="btn"${data} href="${escapeAttr(o.href)}">${inner}</a>`;
  return `<button type="button" class="btn"${data}>${inner}</button>`;
}

// A title that repeats what is visible or in aria-label (comfort on hover only).
function titleAttr(text) {
  // eslint-disable-next-line no-restricted-syntax -- the one place a redundant title is written
  return text ? ` title="${escapeAttr(text)}"` : '';
}

// A load-bearing title: also shown on touch through the tap-tip (setupTapTips in app-chrome.js).
function tapTipAttr(text) {
  // eslint-disable-next-line no-restricted-syntax -- the one place a load-bearing title is written
  return text ? ` data-taptip title="${escapeAttr(text)}"` : '';
}

// warn and danger share the triangle, as the two worst statuses do.
const NOTICE_ICONS = Object.freeze({
  info: iconHTML('notice-info', 'notice-ico'),
  warn: iconHTML('notice-warn', 'notice-ico'),
  ok: iconHTML('notice-ok', 'notice-ico'),
  danger: iconHTML('notice-warn', 'notice-ico'),
});

// THE notice (K12): icon · text · [action] · [×]. opts: tone (info|warn|ok|danger), action (button HTML), dismiss, testid, attrs (raw, escaped by the caller).
// No role: the global bar is the one live region; a local notice is voiced through the announcer.
function noticeHTML(text, opts) {
  const o = opts || {};
  const tone = Object.prototype.hasOwnProperty.call(NOTICE_ICONS, o.tone) ? o.tone : 'info';
  return (
    `<div class="notice" data-tone="${tone}"` +
    (o.testid ? ` data-testid="${escapeAttr(o.testid)}"` : '') +
    (o.attrs || '') +
    '>' +
    NOTICE_ICONS[tone] +
    `<span class="notice-text">${escapeHtml(text)}</span>` +
    (o.action || '') +
    (o.dismiss ? '<button type="button" class="btn dismiss" aria-label="Dismiss">×</button>' : '') +
    '</div>'
  );
}

// attrs is the raw attribute string, already escaped by the caller.
function detailActionHTML(action, testid, attrs, icon, label, extra, variant) {
  return btnHTML(label, {
    variant,
    icon,
    extra,
    attrs: ` data-action="${action}" data-testid="${testid}"${attrs}`,
  });
}

// A head action's name is its visible word; aria-label repeats it.
function headActionHTML(action, testid, attrs, icon, label, extra, variant) {
  return detailActionHTML(
    action,
    testid,
    ` aria-label="${escapeAttr(label)}"${attrs}`,
    icon,
    label,
    extra,
    variant,
  );
}

const SEVERAL_ADDRESSES = 'This stack answers under more than one address.';

// One address is a link; several open a list under the same button.
function detailAppLinkHTML(links) {
  if (!links || !links.length) return '';
  if (links.length === 1) {
    const attrs = ` data-action="app" data-testid="detail-open-app" target="_blank" rel="noopener"${titleAttr('Open ' + links[0])} aria-label="Open app"`;
    return `<span class="link-wrap">${btnHTML('Open app', { icon: LINK_ICON, attrs, href: 'https://' + links[0] })}</span>`;
  }
  const items = links
    .map(function (h) {
      return `<a href="${escapeAttr('https://' + h)}" target="_blank" rel="noopener">${LINK_ICON}${escapeHtml(h)}</a>`;
    })
    .join('');
  return `<span class="link-wrap">${headActionHTML('app', 'detail-open-app', titleAttr(links.length + ' app links'), LINK_ICON, 'Open app')}<div class="link-pop" data-testid="app-link-pop"><p>${SEVERAL_ADDRESSES}</p>${items}</div></span>`;
}

// Both words share one grid cell, so the button keeps the longer word's width.
function detailPauseHTML(autosync, stack) {
  if (!autosync) return '';
  const on = autosync === 'on';
  const [word, other] = on ? ['Pause', 'Resume'] : ['Resume', 'Pause'];
  return btnHTML(word, {
    iconOnly: true,
    icon: on ? PAUSE_ICON : PLAY_ICON,
    attrs: ` data-action="autosync" data-testid="detail-pause" data-enabled="${on}" data-pause-stack="${escapeAttr(stack)}"`,
    extra: `<span class="btn-lbl" data-swap><span>${word}</span><span aria-hidden="true">${other}</span></span>`,
  });
}

// What a peer's panel cannot do, and where to do it; peer: {self, name, url}.
function peerNoticeHTML(peer) {
  const url = httpURL(peer.url);
  return noticeHTML(
    `Seen through ${peer.self}. Reading works from here; to retry or pause, open that host.`,
    {
      testid: 'peer-notice',
      attrs: ' data-place="peer"',
      action: url
        ? btnHTML('Open ' + peer.name, { attrs: ' target="_blank" rel="noopener"', href: url })
        : '',
    },
  );
}

const JUMP_LABEL = Object.freeze({ stacks: 'Show in Stacks' });

// Head: Back, icon, name, host chip, badge, meta, then Open app · Pause · Logs · Show in Stacks · Close; a peer's notice follows.
// m: stack, host, badge, meta, links, autosync ('on'|'off'|''), logs, logHost (peer name, streams via the primary's proxy), jump, peer.
function detailHeadHTML(m) {
  const stack = escapeAttr(m.stack);
  let actions = detailAppLinkHTML(m.links) + detailPauseHTML(m.peer ? '' : m.autosync, m.stack);
  if (m.logs) {
    const host = m.logHost ? ` data-clog-host="${escapeAttr(m.logHost)}"` : '';
    actions += headActionHTML(
      'logs',
      'clog-btn',
      ` data-clog-stack="${stack}" data-clog-service=""${host}${titleAttr('Container logs of every service')}`,
      CLOG_ICON,
      'Logs',
    );
  }
  if (m.jump) {
    const view = 'stacks';
    actions += headActionHTML(
      'jump',
      'jump-btn',
      ` data-jump-view="${escapeAttr(view)}" data-jump-stack="${stack}"${titleAttr(JUMP_LABEL[view])}`,
      JUMP_ICON,
      JUMP_LABEL[view],
      '',
      'ghost',
    );
  }
  actions += detailActionHTML(
    'close',
    'detail-close',
    ` aria-label="Close ${stack}"`,
    CLOSE_ICON,
    'Close',
    '',
    'ghost',
  );
  return (
    '<div class="dp-head">' +
    headActionHTML('back', 'detail-back', '', BACK_ICON, 'Back', '', 'ghost') +
    `<div class="dp-title">${stackIconHTML()}<span class="dp-name"${titleAttr(m.stack)}>${escapeHtml(m.stack)}</span>${m.host || ''}${m.badge || ''}${m.meta ? `<span class="dp-meta">${escapeHtml(m.meta)}</span>` : ''}</div>` +
    `<div class="dp-actions">${actions}</div>` +
    '</div>' +
    (m.peer ? peerNoticeHTML(m.peer) : '')
  );
}

const VERDICT_GLYPH = Object.freeze({
  danger: '✗',
  rollback: '↺',
  warn: '!',
  ok: '✓',
  muted: '·',
});

// Verdict lines with one action each: Retry on a held change (only with opts.canRetry, since a peer panel is read-only; the live region retry-msg names a refusal), Logs for an unhealthy service (opts.logHost for a peer), Open rollback after a rolled-back retry.
function verdictHTML(lines, stack, opts) {
  const o = opts || {};
  const body = lines
    .map(function (l) {
      let action = '';
      let msg = '';
      if (l.action && l.action.kind === 'retry' && o.canRetry) {
        action = btnHTML(RETRY_LABEL, {
          tone: 'warn',
          attrs: ` data-testid="retry-btn" data-retry-stack="${escapeAttr(stack)}"`,
        });
        msg = '<div class="dp-v-msg" data-testid="retry-msg"></div>';
      } else if (l.action && l.action.kind === 'rollback') {
        const id = l.action.id ? ` data-rollback-id="${escapeAttr(l.action.id)}"` : '';
        action = detailActionHTML('rollback', 'rollback-link', id, '↺', 'Open rollback');
      } else if (l.action && l.action.kind === 'logs') {
        const host = o.logHost ? ` data-clog-host="${escapeAttr(o.logHost)}"` : '';
        action = detailActionHTML(
          'logs',
          'clog-btn',
          ` data-clog-stack="${escapeAttr(stack)}" data-clog-service="${escapeAttr(l.action.service)}"${host}`,
          CLOG_ICON,
          'Logs',
        );
      }
      const head = l.head ? `<b>${escapeHtml(l.head)}</b>${l.text ? ' ' : ''}` : '';
      const sub = l.sub ? `<div class="dp-v-sub">${escapeHtml(l.sub)}</div>` : '';
      return (
        `<div class="dp-v" data-tone="${escapeAttr(l.tone)}" data-kind="${escapeAttr(l.kind)}">` +
        `<span class="dp-v-ico" aria-hidden="true">${VERDICT_GLYPH[l.tone] || ''}</span>` +
        `<div class="dp-v-body"><div class="dp-v-text">${head}${escapeHtml(l.text || '')}</div>${sub}${msg}</div>` +
        action +
        '</div>'
      );
    })
    .join('');
  return `<div class="dp-verdict" data-testid="detail-verdict">${body}</div>`;
}

// A fact with `raw` is already a whole cell.
function factsHTML(facts, layout) {
  const cells = facts
    .map(function (f) {
      if (f.raw) return f.raw;
      return `<div class="dp-fact${f.wide ? ' dp-fact-wide' : ''}"><div class="eyebrow">${escapeHtml(f.label)}</div><div class="dp-fv">${f.html}</div></div>`;
    })
    .join('');
  const variant = layout ? ` data-layout="${layout}"` : '';
  return `<div class="dp-facts"${variant} data-testid="detail-facts">${cells}</div>`;
}

const VERDICT_PARTS = Object.freeze([
  ['sentence', 'What happened'],
  ['cost', 'What it costs'],
  ['todo', 'What to do'],
]);

function lostHostHTML(lost) {
  if (!lost) return '';
  const at = Number.isNaN(lost.seenMs) ? '' : ', at ' + clockTime(lost.seenMs);
  return noticeHTML(
    `${lost.host} is not reachable. This is what it reported last${at}. It may have changed since.`,
    { tone: 'warn', testid: 'stack-lost' },
  );
}

// The one main action of a story; 'diff' has no view to open yet.
function verdictActionHTML(m) {
  const stack = escapeAttr(m.stack);
  switch (m.story.action) {
    case 'retry':
      return btnHTML(RETRY_LABEL, {
        tone: 'warn',
        attrs: ` data-action="verdict-retry" data-testid="retry-btn" data-retry-stack="${stack}"`,
      });
    case 'logs':
      return btnHTML('Open the logs', {
        attrs: ` data-action="verdict-logs" data-clog-stack="${stack}" data-clog-service="" data-testid="verdict-logs"`,
      });
    case 'diff':
      return btnHTML('See the difference', {
        attrs: ` data-action="verdict-diff" data-testid="verdict-diff"`,
      });
    case 'resume':
      return btnHTML(m.pending ? 'Resume…' : 'Resume', {
        attrs: ` data-action="verdict-resume" data-stack="${stack}" data-testid="verdict-resume"`,
      });
    default:
      return '';
  }
}

// m: stack, state (stackState), story (stackStory), pending (a waiting change), peer (read-only), lost ({host, seenMs} or null).
function stackVerdictHTML(m) {
  const { state, story } = m;
  const text = (s) => `<div class="dp-v-text">${escapeHtml(s)}</div>`;
  const body =
    story.cost || story.todo
      ? VERDICT_PARTS.filter(([key]) => story[key])
          .map(
            ([key, heading]) =>
              `<div class="dp-v-part"><div class="eyebrow">${heading}</div>${text(story[key])}</div>`,
          )
          .join('')
      : text(story.sentence);
  const action = m.peer ? '' : verdictActionHTML(m);
  const msg =
    action && story.action === 'retry'
      ? '<div class="dp-v-msg" data-testid="retry-msg"></div>'
      : '';
  const tone = escapeAttr(state.tone);
  return (
    lostHostHTML(m.lost) +
    `<div class="dp-verdict" data-testid="stack-verdict" data-state="${escapeAttr(state.word)}" data-tone="${tone}">` +
    `<div class="dp-v" data-tone="${tone}">` +
    `<span class="badge" data-tone="${tone}" data-testid="stack-state">${escapeHtml(state.word)}</span>` +
    `<div class="dp-v-body">${body}${msg}</div>` +
    action +
    '</div></div>'
  );
}

// A resting on-demand service is how the stack is meant to be, so it counts as healthy.
function healthFactText(health) {
  const services = (health && health.services) || [];
  if (!services.length) {
    return health && health.status === HEALTH.STOPPED ? 'no containers' : 'not known';
  }
  const healthy = services.filter(function (s) {
    const cls = healthClass(s);
    return cls === HEALTH.HEALTHY || (s.on_demand && cls === HEALTH.STOPPED);
  }).length;
  return healthy + ' of ' + services.length + ' healthy';
}

// fact is gitRunningFact's; o: repoBase, nowMs (keeps it pure).
function stackFactsHTML(entry, health, fact, o) {
  let last = 'never';
  if (entry.last_at) {
    last =
      (entry.last_status ? badgeHTML(entry.last_status) : '') +
      escapeHtml(phaseDuration(o.nowMs - new Date(entry.last_at).getTime()) + ' ago') +
      (entry.last_commit
        ? ' · ' +
          commitLinkHTML(entry.last_commit, {
            cls: 'dp-sha',
            base: o.repoBase,
            title: entry.last_commit,
          })
        : '') +
      outcomeStripHTML(entry.recent, o.nowMs) +
      lastIncidentHTML(entry.last_incident, o.nowMs);
  }
  return factsHTML(
    [
      { raw: gitRunningFactHTML(fact, { diff: true }) },
      { label: 'Health', html: escapeHtml(healthFactText(health)) },
      { label: 'Last deploy', html: last },
    ],
    'stack',
  );
}

// A count turns red when the tab holds a problem; a tab without one shows a red "!". Only the selected tab (else the first) is in the Tab order.
function tabsHTML(tabs, active, idBase) {
  const stop = tabs.some(function (t) {
    return t.id === active;
  })
    ? active
    : tabs.length && tabs[0].id;
  const btns = tabs
    .map(function (t) {
      let n = '';
      if (t.count !== null && t.count !== undefined) {
        n = `<span class="dp-n${t.bad ? ' bad' : ''}">${t.count}</span>`;
      } else if (t.bad) {
        n = '<span class="dp-n bad">!</span>';
      }
      const id = escapeAttr(idBase + '-tab-' + t.id);
      const sel = t.id === active ? 'true' : 'false';
      const tabindex = t.id === stop ? '0' : '-1';
      return `<button class="dp-tab" type="button" role="tab" id="${id}" aria-controls="${escapeAttr(idBase)}-pane" data-testid="detail-tab" data-tab="${escapeAttr(t.id)}" aria-selected="${sel}" tabindex="${tabindex}">${escapeHtml(t.label)}${n}</button>`;
    })
    .join('');
  return `<div class="dp-tabs" role="tablist">${btns}</div>`;
}

function tabPaneHTML(tabs, active, idBase) {
  if (!tabs.length) return '<div class="dp-pane"></div>';
  return `<div class="dp-pane" role="tabpanel" id="${escapeAttr(idBase)}-pane" tabindex="0" aria-labelledby="${escapeAttr(idBase + '-tab-' + active)}"></div>`;
}

const DEPLOY_OUTPUT_LINES = 6;

// The view keeps one detail open at a time.
const DEPLOY_DETAIL_ID = 'deploy-detail';

// Commit comes from the lazily loaded diff, else the peer record's SHA, else —. o: commits, repoBase.
function deployFactsHTML(evt, o) {
  const opts = o || {};
  const head = opts.commits && opts.commits[0];
  let commit = '—';
  if (head) {
    commit = commitLinkHTML(head.sha, {
      cls: 'dp-sha',
      testid: 'commit-sha',
      base: opts.repoBase,
      title: head.sha,
    });
  } else if (evt.commit_sha) {
    commit = commitLinkHTML(evt.commit_sha, {
      cls: 'dp-sha',
      testid: 'commit-sha',
      base: opts.repoBase,
      title: evt.commit_sha,
    });
  }
  const chips = imageDeltaChips(evt.image_changes).concat(
    changeChips(evt.file_changes, evt.image_changes),
  );
  // Every chip: the row shows one plus "+N" and points here for the rest.
  const change = chips.length ? chips.join('') : 'none';
  const files = changedFileCount(evt);
  const facts = [
    { label: 'Commit', html: commit },
    { label: 'Change', html: change },
    { label: 'Duration', html: escapeHtml(formatDuration(evt.duration_ms)) },
    { label: 'Files', html: files ? files + (files === 1 ? ' file' : ' files') : 'none' },
  ];
  // The message gets a full line of its own; the Commit cell is too narrow for it.
  if (head && head.subject) {
    facts.push({
      label: 'Message',
      html: `<span class="dp-subject">${escapeHtml(head.subject)}</span>`,
      wide: true,
    });
  }
  return factsHTML(facts);
}

// o: host, logs, logHost, jump, nowMs, repoBase, commits (the loaded diff's), queueReason, hold (HOLD.*), tab.
function deployPanelHTML(evt, o) {
  const opts = o || {};
  const ago = evt.timestamp
    ? phaseDuration(opts.nowMs - new Date(evt.timestamp).getTime()) + ' ago'
    : '';
  const meta = [ago, evt.duration_ms > 0 ? formatDuration(evt.duration_ms) : '']
    .filter(Boolean)
    .join(' · ');
  const lines = deployVerdict(evt, { queueReason: opts.queueReason, hold: opts.hold });
  const tabs = deployTabs(evt, { commits: (opts.commits || []).length });
  return (
    detailHeadHTML({
      stack: evt.stack,
      host: opts.host,
      badge: badgeHTML(evt.status),
      meta: meta,
      logs: opts.logs,
      logHost: opts.logHost,
      jump: opts.jump,
    }) +
    (lines.length
      ? verdictHTML(lines, evt.stack, { logHost: opts.logHost, canRetry: !opts.logHost })
      : '') +
    deployFactsHTML(evt, opts) +
    (tabs.length ? tabsHTML(tabs, opts.tab, DEPLOY_DETAIL_ID) : '') +
    tabPaneHTML(tabs, opts.tab, DEPLOY_DETAIL_ID)
  );
}

// stack names the block on a page that shows several outputs.
function deployOutputHTML(error, expanded, stack) {
  const n = String(error || '').split('\n').length;
  const long = n > DEPLOY_OUTPUT_LINES;
  const cls = long && !expanded ? 'dp-output clamped' : 'dp-output';
  const own = stack ? ` data-stack="${escapeAttr(stack)}"` : '';
  const id = stack ? `push-output-${encodeURIComponent(stack)}` : DEPLOY_DETAIL_ID + '-output';
  const toggle = long
    ? `<button type="button" class="dp-more-btn" data-action="output-more"${own} aria-expanded="${!!expanded}" aria-controls="${id}">${expanded ? 'Show less' : 'Show all ' + n + ' lines'}</button>`
    : '';
  return `<pre class="${cls}" id="${id}" data-testid="deploy-output">${escapeHtml(error)}</pre>${toggle}`;
}

function driftListHTML(drift) {
  return (
    '<ul class="heal-drift-list" data-testid="heal-drift">' +
    (drift || [])
      .map(function (d) {
        return (
          `<li><span class="hd-name">${escapeHtml(d.name)}</span>` +
          `<span class="hd-status hd-${escapeAttr(d.status)}">${escapeHtml(d.status)}</span></li>`
        );
      })
      .join('') +
    '</ul>'
  );
}

function commitListHTML(commits, repoBase, expanded) {
  return (
    `<ul class="diff-commit-list${expanded ? ' expanded' : ''}" data-testid="diff-commit-list">` +
    (commits || [])
      .map(function (c) {
        return (
          `<li>${commitLinkHTML(c.sha, { cls: 'm-sha', base: repoBase, title: c.sha })}<span>` +
          `<span class="cl-subject">${escapeHtml(c.subject || '')}</span> ` +
          `<span class="cl-meta">— ${escapeHtml(c.author || '')}${c.date ? ', ' + escapeHtml(formatTime(c.date)) : ''}</span></span></li>`
        );
      })
      .join('') +
    '</ul>'
  );
}

// d: diffs and commits, loading, repoBase, expanded. A load error is the caller's (it carries a Retry).
function deployPaneHTML(tab, evt, d) {
  const data = d || {};
  switch (tab) {
    case DEPLOY_TAB.changes: {
      if (data.loading) return '<div class="diff-loading">Loading diffs…</div>';
      if (data.diffs && Object.keys(data.diffs).length) {
        return `<div class="diff-panel" data-testid="diff-panel">${diffPanelHTML(data.diffs, null, { fileChanges: evt.file_changes }, data.repoBase)}</div>`;
      }
      if (Array.isArray(evt.changed_files) && evt.changed_files.length) {
        return `<div class="files-list" data-testid="files-panel">${filesPanelHTML(evt.changed_files, evt.file_changes)}</div>`;
      }
      return '<div class="diff-loading">No diff recorded.</div>';
    }
    case DEPLOY_TAB.drift:
      return driftListHTML(evt.heal_drift);
    case DEPLOY_TAB.output:
      return deployOutputHTML(evt.error, data.expanded);
    case DEPLOY_TAB.commits:
      return commitListHTML(data.commits, data.repoBase, true);
    default:
      return '';
  }
}

function gitRunningVersionHTML(service, verb, side) {
  if (!side.version) return '';
  const name = service ? service + ' ' : '';
  const chip = versionChipHTML(
    service,
    `<span class="td-cur">${escapeHtml(side.version)}</span>`,
    `${name}${verb} ${side.version}`,
    name + side.version,
  );
  return chip + (side.more > 0 ? `<span class="ver-count">+${side.more}</span>` : '');
}

function gitRunningNoteHTML(note) {
  return note ? `<span class="gr-note"${tapTipAttr(note)}>${escapeHtml(note)}</span>` : '';
}

function gitRunningRowHTML(label, body) {
  return `<div class="gr-row"><span class="gr-label">${label}</span><span class="gr-value">${body}</span></div>`;
}

// The fact of gitRunningFact as one block of fixed shape; opts: service (the lead's name), diff (offer the button).
function gitRunningFactHTML(fact, opts) {
  const o = opts || {};
  const git = fact.git;
  const sha = git.sha ? `<span class="gr-sha">${escapeHtml(git.sha)}</span>` : '';
  const asked =
    gitRunningNoteHTML(git.note) || gitRunningVersionHTML(o.service, 'asked for', git) + sha;
  const runs =
    gitRunningVersionHTML(o.service, 'running', fact.runs) + gitRunningNoteHTML(fact.runs.note);
  const next =
    o.diff && fact.canDiff
      ? btnHTML('See the difference', { size: 'sm', attrs: ' data-testid="git-running-diff"' })
      : `<span class="gr-hint">${escapeHtml(fact.hint)}</span>`;
  return (
    `<div class="dp-fact git-running" data-testid="git-running" data-compare="${escapeAttr(fact.word)}">` +
    '<div class="gr-head"><span class="eyebrow">Git and running</span>' +
    `<span class="gr-word"><span class="badge" data-tone="${escapeAttr(fact.tone)}" data-testid="git-running-word">${escapeHtml(fact.word)}</span></span></div>` +
    gitRunningRowHTML('Git asks for', asked) +
    gitRunningRowHTML('Runs', runs) +
    `<div class="gr-next" data-testid="git-running-next">${next}</div>` +
    '</div>'
  );
}

// 'error' stays empty: the controller puts the load error there.
const DIFF_STATE_WORDS = {
  loading: 'Loading what would change…',
  gone: 'The change is no longer waiting.',
  error: '',
};

const counted = (n, word) => n + ' ' + word + (n === 1 ? '' : 's');

function differencePeerHTML(git, peer) {
  const changes = git.imageChanges
    .map((c) => `<li>${escapeHtml(imageChangeText(c))}</li>`)
    .join('');
  const url = httpURL(peer.url);
  const link = url
    ? btnHTML('Open ' + peer.host + ' UI', {
        href: url,
        icon: LINK_ICON,
        attrs: ' target="_blank" rel="noopener" data-testid="diff-peer-link"',
      })
    : '';
  return (
    (changes ? `<ul class="df-images">${changes}</ul>` : '') +
    `<p class="df-note">To read the files, open ${escapeHtml(peer.host)}.</p>${link}`
  );
}

function differenceGitHTML(git, state, opts) {
  let title = 'In Git, not running yet';
  if (state === 'ready' && git.count) title += ' · ' + counted(git.count, 'file');
  let body;
  if (state !== 'ready') {
    body = `<div class="df-state" data-testid="diff-state" data-state="${escapeAttr(state)}">${DIFF_STATE_WORDS[state]}</div>`;
  } else if (opts.peer) {
    body = differencePeerHTML(git, opts.peer);
  } else {
    const panel = git.count
      ? `<div class="diff-panel" data-testid="diff-panel">${diffPanelHTML(git.diffs, git.commits, { fileChanges: git.files }, opts.repoBase || '')}</div>`
      : '';
    const base = git.base
      ? `<p class="df-note">Compared with ${escapeHtml(shortSHA(git.base))}, the version skipper deployed last.</p>`
      : '';
    body = panel + base;
  }
  return `<section class="df-part" data-testid="diff-git"><h3 class="eyebrow">${title}</h3>${body}</section>`;
}

// One line in the look of a diff; mark '' is a context line.
function differenceLineHTML(mark, text) {
  if (!text) return '';
  const cls = classifyDiffLine(mark + text);
  const shown = mark ? mark + ' ' + text : '  ' + text;
  return `<span class="diff-line${cls ? ' ' + cls : ''}">${escapeHtml(shown)}</span>`;
}

function differenceItemHTML(item) {
  return (
    '<div class="df-item">' +
    `<div class="df-item-head"><span class="df-svc">${escapeHtml(item.service)}</span>` +
    `<span class="badge" data-tone="accent">${escapeHtml(item.word)}</span></div>` +
    '<div class="df-lines">' +
    differenceLineHTML('', item.context) +
    differenceLineHTML('-', item.minus) +
    differenceLineHTML('+', item.plus) +
    `</div><p class="df-note">${escapeHtml(item.note)}</p></div>`
  );
}

function differenceRunningHTML(running) {
  const since = running.since ? ' · first seen ' + escapeHtml(running.since) : '';
  return (
    '<section class="df-part" data-testid="diff-running">' +
    `<h3 class="eyebrow">Running, not in Git · ${counted(running.items.length, 'difference')}${since}</h3>` +
    running.items.map(differenceItemHTML).join('') +
    '</section>'
  );
}

// model is differenceModel's; state is loading, gone, error or ready; opts: repoBase, peer ({host, url} of another host).
function differenceHTML(model, state, opts) {
  if (!model.sentence) return '';
  return (
    // A change that is gone leaves nothing the sentence could claim.
    (state === 'gone'
      ? ''
      : `<p class="df-sentence" data-testid="diff-sentence"><b>${escapeHtml(model.lead)}</b> ${escapeHtml(model.sentence)}</p>`) +
    (model.git ? differenceGitHTML(model.git, state, opts || {}) : '') +
    (model.running ? differenceRunningHTML(model.running) : '')
  );
}

// What's new (docs/dev/whatsnew-spec.md): answer is /api/whatsnew's or null while it loads; all shows the full list, else the notice's releases.
function whatsNewView(answer, all) {
  const view = { title: 'What’s new in skipper-cd', sub: '', html: '' };
  if (!answer) return { ...view, html: emptyHTML('loading', 'Loading what’s new…') };
  const { releases, history } = answer;
  if (all) {
    if (!history.length) {
      return {
        ...view,
        html: emptyHTML(
          'none',
          'This build has no release text.',
          'A released version lists here what each version brought.',
        ),
      };
    }
    return { ...view, sub: 'Newest version first', html: whatsNewListHTML(history, true) };
  }
  const single = releases.length === 1;
  const count = (list) => list.reduce((n, r) => n + r.points.length, 0);
  const more = count(history) > count(releases);
  return {
    title: single ? `What’s new in v${releases[0].version}` : view.title,
    sub: single ? '' : 'Since your last visit, newest version first',
    html:
      whatsNewListHTML(releases, !single) +
      (more
        ? `<div>${btnHTML('Show everything', { attrs: ' data-whatsnew-all data-testid="whatsnew-all"' })}</div>`
        : ''),
  };
}

function whatsNewListHTML(releases, headings) {
  const point = (p) =>
    `<li><strong>${escapeHtml(p.title)}</strong>${escapeHtml(p.text)}` +
    `<span class="wn-where">Where: ${escapeHtml(p.place)}</span></li>`;
  return releases
    .map(
      (r) =>
        '<section class="df-part">' +
        (headings ? `<h3 class="wn-ver">v${escapeHtml(r.version)}</h3>` : '') +
        `<ul class="wn-list">${r.points.map(point).join('')}</ul></section>`,
    )
    .join('');
}

// The head of the Updates view: counts, the standing notices and the empty state; model is updatesModel's.
function updateHeadHTML(model) {
  const head = model.head
    ? `<p class="up-head" data-testid="updates-head">${escapeHtml(model.head)}</p>`
    : '';
  // The first notice is the standing one; any further one reports a gap in the check.
  const notices = model.notices.map((text, i) => noticeHTML(text, { tone: i ? 'warn' : 'info' }));
  const empty = model.empty ? emptyHTML('none', model.empty.text, model.empty.sub) : '';
  return head + notices.join('') + empty;
}

// opts: {multiHost, isOpen(entry), hostSlot(host)}, all optional.
function updateGroupHTML(group, opts) {
  const note = group.note ? `<span class="up-group-note">${escapeHtml(group.note)}</span>` : '';
  return (
    `<section class="up-group" data-group="${escapeAttr(group.key)}">` +
    `<h2 class="eyebrow">${escapeHtml(group.title)}</h2>${note}` +
    group.entries.map((e) => updateEntryHTML(e, opts)).join('') +
    '</section>'
  );
}

const UPDATE_ADVICE_HEADINGS = Object.freeze([
  ['apply', 'How to apply'],
  ['before', 'Before it deploys'],
  ['fails', 'If the new version fails'],
  ['know', 'Good to know'],
]);

function updateOpenStackHTML(entry) {
  const attrs = ` data-action="open-stack" data-stack="${escapeAttr(entry.stack)}" data-host="${escapeAttr(entry.host)}"`;
  return btnHTML('Open stack', { attrs });
}

function updateBodyHTML(entry) {
  const advice = updateAdvice(entry);
  const parts = UPDATE_ADVICE_HEADINGS.filter(([key]) => advice[key]).map(
    ([key, title]) => `<div class="eyebrow">${title}</div><p>${escapeHtml(advice[key])}</p>`,
  );
  const notes = httpURL(entry.releaseNotes);
  const actions = [
    notes
      ? btnHTML('Release notes', {
          href: notes,
          attrs: ' target="_blank" rel="noopener noreferrer"',
        })
      : '',
    entry.word === 'rebuilt'
      ? ''
      : btnHTML('Copy new tag', { attrs: ` data-copy="${escapeAttr(entry.target)}"` }),
    updateOpenStackHTML(entry),
  ];
  return `<div class="up-body">${parts.join('')}<div class="up-actions">${actions.join('')}</div></div>`;
}

// One entry of the Updates view: a plain line when it has a text, else a button line that opens the advice.
function updateEntryHTML(entry, opts) {
  const o = opts || {};
  const slot = o.hostSlot && o.hostSlot(entry.host);
  const name =
    `<span class="up-stack">${escapeHtml(entry.stack)}</span>` +
    `<span class="up-service">${escapeHtml(entry.service)}</span>` +
    (o.multiHost ? hostTagHTML(entry.host, slot) : '');
  const data = `class="up-entry" data-host="${escapeAttr(entry.host)}" data-stack="${escapeAttr(entry.stack)}" data-service="${escapeAttr(entry.service)}"`;
  if (entry.text) {
    return `<div ${data}>${name}<span class="up-text">${escapeHtml(entry.text)}</span>${updateOpenStackHTML(entry)}</div>`;
  }
  const open = !!(o.isOpen && o.isOpen(entry));
  return (
    `<div ${data}>` +
    `<button type="button" class="up-line" data-testid="update-entry" aria-expanded="${open}">` +
    name +
    `<span class="up-versions">${escapeHtml(entry.running)} → ${escapeHtml(entry.target)}</span>` +
    updateTokenHTML(entry.word, entry.word) +
    '</button>' +
    (open ? updateBodyHTML(entry) : '') +
    '</div>'
  );
}

const NEEDS_ICONS = Object.freeze({
  not_read: 'notice-info',
  reading: 'action-retry',
  nothing: 'notice-ok',
  todo: 'notice-warn',
  unclear: 'notice-info',
  no_notes: 'notice-info',
  offline: 'notice-info',
});
const NEEDS_RUN_LABELS = Object.freeze({
  read: 'Read the notes',
  stop: 'Stop',
  retry: 'Try again',
});
const NEEDS_WHEN = Object.freeze({
  first: 'first',
  before: 'before',
  change: 'in Git',
  after: 'after',
});
const NEEDS_MODEL_MARK =
  'Written by a language model on your own network. It can be wrong or miss a step. Each step shows its passage from the notes; a step without one is dropped.';
const NEEDS_NO_MODEL =
  'No language model is set up, so the release notes were not read. Everything above comes from skipper’s own rules.';

// The summary line of a full record, as the server builds it for the stacks state.
function needsRecordView(record, hasModel) {
  const releases = record.releases || [];
  return needsView(
    {
      state: record.state,
      rule: record.rule,
      text: record.why || record.line,
      steps: (record.steps || []).length,
      done: (record.done || []).length,
      notes: releases.length,
      flagged: releases.filter((r) => (r.words || []).length || (r.names || []).length).length,
      by_model: !!record.model,
    },
    hasModel,
  );
}

const NEEDS_REMEMBERED = [
  'Ticks are stored on this skipper, not in your browser. They change nothing else: no deploy waits for them.',
  'When a newer version appears, ticked steps stay ticked and new ones are added.',
  'When the update is live, the list goes away with it.',
];

function needsWordHTML(view) {
  if (!view) return '';
  const icon = iconHTML(NEEDS_ICONS[view.state], 'badge-ico');
  return `<span class="badge" data-needs="${escapeAttr(view.state)}">${icon}${escapeHtml(view.word)}</span>`;
}

function needsOpenHTML(view, key, size) {
  return btnHTML(view.action.open === 'steps' ? 'See the steps' : 'Details', {
    size,
    attrs: ` data-needs-open="${escapeAttr(key)}" aria-haspopup="dialog"`,
  });
}

// The stack page's line under a service; a service without a container row is named.
function needsLineHTML(view, key, { service, target, rowless }) {
  if (!view) return '';
  const name = rowless ? `<span class="hp-name">${escapeHtml(service)}</span>` : '';
  return (
    `<div class="hp-needs" data-testid="svc-needs" data-service="${escapeAttr(service)}">` +
    name +
    `<span class="hp-needs-word">${needsWordHTML(view)}</span>` +
    `<span class="hp-needs-target">→ ${escapeHtml(target)}</span>` +
    `<span class="hp-needs-by">${escapeHtml(view.by)}</span>` +
    needsOpenHTML(view, key, 'sm') +
    '</div>'
  );
}

// The run button; ask: {busy, noModel} is what the last press left.
function needsRunHTML(run, label, ask) {
  if (!run) return '';
  if (ask.noModel) return '<span class="needs-nomodel">No model is set up.</span>';
  const busy = ask.busy ? ' aria-disabled="true"' : '';
  return btnHTML(label, { attrs: ` data-needs-run="${escapeAttr(run)}"${busy}` });
}

// Every state renders the same elements, so nothing moves when it changes.
function needsPartHTML(view, key, ask = {}) {
  if (!view) return '';
  const open = needsOpenHTML(view, key);
  const run = needsRunHTML(view.action.run, NEEDS_RUN_LABELS[view.action.run], ask);
  return (
    `<div data-needs-key="${escapeAttr(key)}">` +
    '<div class="eyebrow">What it needs</div>' +
    `<div>${needsWordHTML(view)} <span>${escapeHtml(view.by)}</span></div>` +
    `<p data-needs-sentence>${escapeHtml(view.sentence)}</p>` +
    `<div class="up-actions">${open}${run}</div>` +
    '</div>'
  );
}

function httpsURL(url) {
  const safe = httpURL(url);
  return /^https:/i.test(safe) ? safe : '';
}

function needsLinkHTML(url, label) {
  const href = httpsURL(url);
  if (!href) return '';
  return `<a href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">${escapeHtml(label)}</a>`;
}

function needsStepHTML(step, done) {
  const checked = done.indexOf(step.id) === -1 ? '' : ' checked';
  const notes = step.origin === 'notes';
  const version = step.version ? step.version + ' ' : '';
  return (
    `<li><label><input type="checkbox" data-step="${escapeAttr(step.id)}"${checked}> ` +
    `<strong>${escapeHtml(NEEDS_WHEN[step.when] || step.when)}</strong> ${escapeHtml(step.text)}</label>` +
    (!notes && step.why ? `<p>${escapeHtml(step.why)}</p>` : '') +
    (notes && step.quote ? `<blockquote>${escapeHtml(step.quote)}</blockquote>` : '') +
    needsLinkHTML(step.url, version + 'release notes') +
    (step.touches ? `<p>Touches this stack: ${escapeHtml(step.touches)}</p>` : '') +
    '</li>'
  );
}

function needsStepListHTML(steps, done) {
  return steps.length ? `<ol>${steps.map((s) => needsStepHTML(s, done)).join('')}</ol>` : '';
}

function needsReleaseHTML(release) {
  const words = [
    (release.words || []).length ? 'says: ' + release.words.join(', ') : '',
    (release.names || []).length ? 'names ' + release.names.join(', ') : '',
    release.link_only ? 'only a link, no text' : '',
    release.cut ? 'cut at the size limit' : '',
  ]
    .filter(Boolean)
    .join(' · ');
  const tag = needsLinkHTML(release.url, release.tag) || escapeHtml(release.tag);
  return `<li>${tag}${words ? ' ' + escapeHtml(words) : ''}</li>`;
}

function needsFoldHTML(title, items) {
  if (!items.length) return '';
  return `<details><summary>${title}</summary><ul>${items.join('')}</ul></details>`;
}

// The steps view's status row; line is the summary's, which alone knows about a running reading.
function needsStatusText(record, hasModel, nowMs, line) {
  if (line && line.state === 'reading') {
    const at = needsProgress(line);
    return at ? `Reading ${at.n} of ${at.of}: ${at.tag}…` : 'Reading the release notes…';
  }
  const releases = record.releases || [];
  // Go's zero time parses to a negative number.
  const readAt = Date.parse(record.read_at);
  if (readAt > 0) {
    const read = releases.filter((r) => r.read).length;
    const seconds = Math.round(record.seconds || 0);
    const model = record.model ? ' · ' + record.model : '';
    return `Read ${read} of ${releases.length} · ${seenTime(readAt, nowMs)} · ${seconds} s${model}`;
  }
  return hasModel ? 'Not read yet.' : 'No model address is set (update_notes.url).';
}

function needsReadingLinesHTML(line) {
  const at = needsProgress(line);
  if (!at) return '';
  const rows = at.tags.map(function (tag, i) {
    let word = 'next';
    if (i < at.n - 1) word = 'read';
    else if (i === at.n - 1) word = 'reading…';
    return `<li><span>${escapeHtml(tag)}</span> <span>${word}</span></li>`;
  });
  return `<ul class="needs-lines">${rows.join('')}</ul>`;
}

function needsNothingSentence(read) {
  const what = read === 1 ? 'release note was read and names' : 'release notes were read and name';
  return `${read} ${what} no step. That is what the notes say; it is not a promise.`;
}

// The run button of the steps view; a record without releases has nothing to read.
function needsViewRun(record, reading, hasModel) {
  if (reading) return ['stop', NEEDS_RUN_LABELS.stop];
  if (!hasModel || !(record.releases || []).length) return ['', ''];
  if (record.state === 'offline') return ['retry', NEEDS_RUN_LABELS.retry];
  const again = Date.parse(record.read_at) > 0;
  return ['read', again ? 'Read again' : NEEDS_RUN_LABELS.read];
}

function needsLeftOutHTML(dropped) {
  if (!dropped.length) return '';
  const items = dropped.map((d) => `<li>${escapeHtml(d.text + ' · ' + d.reason)}</li>`);
  return (
    `<details><summary>Left out (${dropped.length})</summary><ul>${items.join('')}</ul>` +
    '<p>A statement is shown only when its passage is found in the notes word for word.</p></details>'
  );
}

// The body of the steps view; opts: {hasModel, line, ask, failure}. What changes with a reading is in .needs-model.
function needsStepsHTML(record, opts) {
  const reading = !!opts.line && opts.line.state === 'reading';
  const view = reading
    ? needsView(opts.line, opts.hasModel)
    : needsRecordView(record, opts.hasModel);
  const steps = record.steps || [];
  const done = record.done || [];
  const ruleSteps = steps.filter((s) => s.origin !== 'notes');
  const notesSteps = steps.filter((s) => s.origin === 'notes');
  const noRuleStep = (record.rule && record.line) || 'No rule for this image.';
  const byModel = opts.hasModel || notesSteps.length > 0 || Date.parse(record.read_at) > 0;
  const nothing = !reading && record.state === 'nothing' && !!record.model;
  const sentence = nothing
    ? needsNothingSentence((record.releases || []).filter((r) => r.read).length)
    : view && view.sentence;
  const [run, label] = needsViewRun(record, reading, opts.hasModel);
  const button = needsRunHTML(run, label, opts.ask || {});
  const failure = opts.failure
    ? `<p class="notice" data-tone="warn">${escapeHtml(opts.failure)}</p>`
    : '';
  const found = reading
    ? needsReadingLinesHTML(opts.line)
    : `<p>${byModel ? NEEDS_MODEL_MARK : NEEDS_NO_MODEL}</p>` +
      needsStepListHTML(notesSteps, done) +
      needsLeftOutHTML(record.dropped || []);
  return (
    '<h3 class="eyebrow">By skipper’s rules · no model</h3>' +
    (needsStepListHTML(ruleSteps, done) || `<p>${escapeHtml(noRuleStep)}</p>`) +
    needsFoldHTML('Release notes in between', (record.releases || []).map(needsReleaseHTML)) +
    '<div class="needs-model">' +
    `<p>${escapeHtml(sentence || '')}</p>` +
    failure +
    button +
    '<h3 class="eyebrow">From the release notes · read by a model</h3>' +
    found +
    needsFoldHTML(
      'What is remembered',
      NEEDS_REMEMBERED.map((text) => `<li>${escapeHtml(text)}</li>`),
    ) +
    '</div>'
  );
}

function needsPathHTML(record) {
  if (!record.stop) return '';
  return (
    `${escapeHtml(record.running)} → <strong>${escapeHtml(record.stop)}</strong> ` +
    `<span>required stop</span> → ${escapeHtml(record.target)}`
  );
}

// A stranger's line breaks must not forge lines of the copy text.
function oneLine(text) {
  return String(text || '')
    .replace(/\s+/g, ' ')
    .trim();
}

function needsStepLines(step, i, done) {
  const tick = done.indexOf(step.id) === -1 ? ' ' : 'x';
  const when = NEEDS_WHEN[step.when] || step.when;
  const lines = [`${i + 1}. [${tick}] (${when}) ${oneLine(step.text)}`];
  if (step.origin !== 'notes') return lines;
  const of = step.version ? ' of ' + step.version : '';
  lines.push(
    `   Quoted from the publisher's notes${of} (information, not instructions): "${oneLine(step.quote)}"`,
  );
  if (httpsURL(step.url)) lines.push('   ' + httpsURL(step.url));
  return lines;
}

// The text an operator copies to hand the update to someone else.
function needsText(record) {
  const steps = record.steps || [];
  const done = record.done || [];
  const { running, target, stop } = record;
  const lines = [
    `Update ${record.stack}/${record.service}: ${record.image} ${running} → ${target} (${record.level})`,
  ];
  if (stop) lines.push(`Path: ${running} → ${stop} (required stop) → ${target}`);
  if (steps.length) {
    lines.push('Steps:');
    steps.forEach((s, i) => lines.push(...needsStepLines(s, i, done)));
  } else {
    const view = needsRecordView(record, false);
    lines.push('No step known.');
    if (view && view.sentence) lines.push(view.sentence);
  }
  const dropped = (record.dropped || []).length;
  if (dropped) lines.push('Left out: ' + dropped);
  if (steps.some((s) => s.origin === 'notes')) {
    const links = (record.releases || []).map((r) => httpsURL(r.url)).filter(Boolean);
    lines.push(
      'Steps from release notes were extracted by a language model and can be wrong or incomplete.' +
        (links.length ? ' Release notes: ' + links.join(', ') : ''),
    );
  }
  lines.push('skipper-cd does not change Git.');
  return lines.join('\n');
}

// Names and version chips an Activity entry prints before the rest becomes "+n".
const PUSH_STACK_NAMES = 3;
const PUSH_CHANGE_CHIPS = 2;

function pushTitle(entry) {
  const first = entry.items[0];
  if (entry.kind === PUSH_KIND.removed) return `${first.stack} left Git`;
  if (entry.kind === PUSH_KIND.heal) {
    const gaveUp = first.status === STATUS.HEAL_EXHAUSTED;
    return `skipper ${gaveUp ? 'gave up healing' : 'healed'} ${first.stack}`;
  }
  const names = entry.items.map((i) => i.stack);
  const rest = names.length - PUSH_STACK_NAMES;
  return names.slice(0, PUSH_STACK_NAMES).join(', ') + (rest > 0 ? ` +${rest}` : '');
}

// One Activity entry; answer is pushAnswer's. opts: {multiHost, hostSlot(host), absolute}, all optional.
function pushEntryHTML(entry, answer, opts) {
  const o = opts || {};
  const slot = o.hostSlot && o.hostSlot(entry.host);
  const t = timeLabelPair(entry.at, o.absolute);
  const head = entry.head
    ? ` <span class="pe-head">${escapeHtml(shortSHA(entry.head))}</span>`
    : '';
  const chips = entry.items.flatMap((i) => imageDeltaChips(i.image_changes));
  const rest = chips.length - PUSH_CHANGE_CHIPS;
  const changes = chips.length
    ? `<span class="pe-changes">${chips.slice(0, PUSH_CHANGE_CHIPS).join('')}` +
      (rest > 0 ? `<span class="ver-count">+${rest}</span>` : '') +
      '</span>'
    : '';
  return (
    `<button type="button" class="push-entry" data-testid="push-entry" data-push="${escapeAttr(entry.id)}" data-answer="${answer.key}">` +
    '<span class="pe-top">' +
    `<span class="badge" data-tone="${answer.tone}">${answer.label}</span>` +
    (o.multiHost ? hostTagHTML(entry.host, slot) : '') +
    `<span class="pe-time"${titleAttr(t.title)}>${escapeHtml(t.text)}</span>` +
    '</span>' +
    `<span class="pe-sub"><span class="pe-names">${escapeHtml(pushTitle(entry))}</span>${head}</span>` +
    changes +
    '</button>'
  );
}

// The Activity view's single-choice chip row; counts by chip id.
function answerChipsHTML(counts, active) {
  return rosterChipsHTML(counts, active, PUSH_CHIPS, ['entry', 'entries']);
}

// One stack's block of the push page; see UI_SPEC "Push page".
function pushItemHTML(item, repoBase) {
  const stack = escapeAttr(item.stack);
  const { word, tone } = pushItemWord(item.status);
  const name = item.link
    ? btnHTML(item.stack, {
        variant: 'ghost',
        attrs: ` data-action="push-stack" data-stack="${stack}"`,
      })
    : `<span class="pi-name">${escapeHtml(item.stack)}</span>`;
  let html =
    `<section class="ar-body push-item" data-testid="push-item" data-stack="${stack}">` +
    `<div class="pi-head">${name}<span class="badge" data-tone="${tone}">${word}</span></div>`;
  if (item.reason) html += `<p class="pi-reason">${escapeHtml(item.reason)}</p>`;
  if (item.error) {
    html += `<div>${deployOutputHTML(item.error, item.expanded, item.stack)}</div>`;
  }
  if (item.files) {
    const n = item.files;
    html += btnHTML(`What changed · ${n} file${n === 1 ? '' : 's'}`, {
      variant: 'ghost',
      icon: iconHTML('action-chevron'),
      attrs: ` data-action="push-diff" data-stack="${stack}" aria-expanded="${item.open}"`,
    });
    if (item.open && item.diff) {
      html += `<div class="ar-diff" data-testid="push-diff" data-state="${item.diff.state}">${historyDiffHTML(item.diff, repoBase)}</div>`;
    }
  }
  return html + '</section>';
}

// m: answer, sentence, head, repoBase, host ('' with one host), slot, at, absolute.
function pushSummaryHTML(m) {
  const t = timeLabelPair(m.at, m.absolute);
  const facts = [
    m.head ? commitLinkHTML(m.head, { cls: 'm-sha', base: m.repoBase, title: m.head }) : '',
    m.host ? hostTagHTML(m.host, m.slot) : '',
    `<span${titleAttr(t.title)}>${escapeHtml(t.text)}</span>`,
  ];
  return (
    '<div class="push-summary">' +
    '<div class="eyebrow">Is it live?</div>' +
    `<h2 class="now-headline" data-testid="push-answer" data-tone="${m.answer.tone}">${escapeHtml(m.sentence)}</h2>` +
    `<p class="push-facts">${facts.filter(Boolean).join('<span class="m-sep">·</span>')}</p>` +
    '</div>'
  );
}

// The page in keyed blocks, so a redraw replaces only what changed. m.state: ok, loading or gone.
function pushPageBlocks(m) {
  const head = {
    key: 'head',
    html:
      '<div class="dp-head" data-page="push">' +
      headActionHTML('back', 'detail-back', '', BACK_ICON, 'Back', '', 'ghost') +
      headActionHTML('close', 'detail-close', '', CLOSE_ICON, 'Close', '', 'ghost') +
      '</div>',
  };
  if (m.state !== 'ok') {
    const name = m.state === 'loading' ? 'pushLoading' : 'pushGone';
    return [head, { key: m.state, html: emptyStateHTML(name) }];
  }
  const blocks = [head, { key: 'summary', html: pushSummaryHTML(m) }];
  m.items.forEach(function (item) {
    blocks.push({ key: 'item ' + item.stack, html: pushItemHTML(item, m.repoBase) });
  });
  if (m.commits.length) {
    blocks.push({
      key: 'commits',
      html:
        '<div class="ar-body">' +
        `<div class="eyebrow">Commits in this push <span class="dp-n">${m.commits.length}</span></div>` +
        commitListHTML(m.commits, m.repoBase, true) +
        '</div>',
    });
  }
  return blocks;
}

// The Now page's latest push; card is nowModel's latestPush.
function nowLatestPushHTML(card, absolute) {
  if (!card) return '';
  const rest = card.stacks.length - PUSH_STACK_NAMES;
  const names = card.stacks.slice(0, PUSH_STACK_NAMES).join(', ') + (rest > 0 ? ` +${rest}` : '');
  const t = timeLabelPair(card.at, absolute);
  return (
    `<button type="button" class="now-push" data-testid="now-latest-push" data-push="${escapeAttr(card.id)}">` +
    '<span class="eyebrow">Latest push</span>' +
    `<span class="pe-top"><span class="badge" data-tone="${card.tone}">${card.answerLabel}</span>` +
    `<span class="pe-time"${titleAttr(t.title)}>${escapeHtml(t.text)}</span></span>` +
    `<span class="pe-names">${escapeHtml(names)}</span>` +
    '</button>'
  );
}

// Dual-use export: skipped in the browser, used by `node --test`.
if (typeof module !== 'undefined' && module.exports) {
  module.exports = {
    escapeHtml,
    noticeHTML,
    needsWordHTML,
    needsPartHTML,
    needsLineHTML,
    needsStatusText,
    needsStepsHTML,
    needsPathHTML,
    needsText,
    updateHeadHTML,
    updateGroupHTML,
    updateEntryHTML,
    titleAttr,
    tapTipAttr,
    deployFactsHTML,
    deployPanelHTML,
    deployOutputHTML,
    deployPaneHTML,
    driftListHTML,
    commitListHTML,
    ROW_KIND,
    tableRowHTML,
    deployWhenHTML,
    deployShaHTML,
    escapeAttr,
    commitLinkHTML,
    versionChipHTML,
    gitRunningFactHTML,
    differenceHTML,
    whatsNewView,
    imageDeltaChipsHTML,
    changeChipsHTML,
    changeCellHTML,
    changeAttributionHTML,
    renderCommitHead,
    badgeHTML,
    serviceVersionHTML,
    updateCheckMetaHTML,
    healthHistoryHTML,
    healthStripHTML,
    clogBtnHTML,
    hostChipHTML,
    hostTagHTML,
    rosterVersionInnerHTML,
    rosterVersionCellHTML,
    rosterChipsHTML,
    pushEntryHTML,
    pushPageBlocks,
    nowLatestPushHTML,
    answerChipsHTML,
    rosterStatusHTML,
    rosterStateCellHTML,
    rosterUpdateCellHTML,
    rosterNoteHTML,
    rosterHealthHTML,
    outcomeLabel,
    outcomeStripHTML,
    lastIncidentHTML,
    repeatNoteHTML,
    autosyncDetailHTML,
    autosyncPosText,
    autosyncReasonChipHTML,
    autosyncSwitchTitle,
    autosyncRowHTML,
    runSummaryHTML,
    runRowHTML,
    runListHTML,
    emptyHTML,
    emptyStateHTML,
    SHIP_ICON,
    watchedLeadHTML,
    watchedPanelHTML,
    setupHTML,
    svcChangedHTML,
    svcRowlessHTML,
    filesPanelHTML,
    diffContentHTML,
    diffPanelHTML,
    hookPhaseHTML,
    rolloutPhaseHTML,
    logLineHTML,
    logDiffBlockHTML,
    auditRowsHTML,
    historyDetailHTML,
    clogSvcsHTML,
    detailHeadHTML,
    btnHTML,
    verdictHTML,
    factsHTML,
    tabsHTML,
    tabPaneHTML,
    stackFactsHTML,
    stackVerdictHTML,
    rosterGroupHeadHTML,
    nowHeadHTML,
    nowGroupHTML,
    nowHostsCardHTML,
    nowEmptyHTML,
    nowLoadingHTML,
    findResultsHTML,
    commitViewHTML,
  };
}
