// Chrome: announcements, pop-out surfaces, header controls, view switching, badges, PWA prompt (ADR-0035).
// Loads before every view; the bootstrap calls init() before any view's init.
App.chrome = (function () {
  const S = App.state;

  const stackSearchBtn = document.getElementById('stack-search-btn');
  const a11yAnnounce = document.getElementById('a11y-announce');

  // Cleared first, then set on the next frame, so two identical consecutive outcomes still re-fire.
  function announce(msg) {
    if (!a11yAnnounce || !msg) return;
    a11yAnnounce.textContent = '';
    requestAnimationFrame(function () {
      a11yAnnounce.textContent = msg;
    });
  }
  // The events stream replays the backlog through the live handler: announcements stay gated until that burst settles (T2.8).
  // Mirrored as data-announce-ready so tests assert on the attribute instead of sleeping.
  // Console plus a bounded buffer the e2e harness reads on failure; a plain array because attaching a console listener changes the timing of the race UC11 chases.
  const UI_NOTES_MAX = 50;
  // A by-design drop stays `debug`, a failure is a `warn`; both are recorded.
  function uiNote(level) {
    const args = Array.prototype.slice.call(arguments, 1);
    console[level].apply(console, args);
    window.__uiNotes.push(
      new Date().toISOString() +
        ' ' +
        args
          .map(function (a) {
            return a instanceof Error ? a.message : String(a);
          })
          .join(' '),
    );
    if (window.__uiNotes.length > UI_NOTES_MAX) window.__uiNotes.shift();
  }

  // Long enough for the replay burst to render, short enough that a deploy right after a reconnect is voiced.
  const ANNOUNCE_SETTLE_MS = 700;
  let announceReady = false;
  let announceSettleTimer = null;
  function setAnnounceReady(ready) {
    announceReady = ready;
    if (a11yAnnounce) a11yAnnounce.dataset.announceReady = ready ? '1' : '0';
  }
  // A reconnect must not announce the backlog (T2.8).
  function announceOutcome(message) {
    if (announceReady) announce(message);
  }
  // One-shot per connect; incoming events do not re-arm it, or a deploy right after connect would keep it shut.
  function armAnnounceGate() {
    setAnnounceReady(false);
    clearTimeout(announceSettleTimer);
    announceSettleTimer = setTimeout(function () {
      setAnnounceReady(true);
    }, ANNOUNCE_SETTLE_MS);
  }

  // Pop-out surfaces share one anchor, so only one may be open at a time.
  const surfaces = makeSurfaceRegistry();

  // Escape, an outside click, or another surface opening closes it; `within` lists the elements (surface plus trigger) whose clicks are internal.
  function registerSurface(opts) {
    surfaces.add({ surface: opts.surface, isOpen: opts.isOpen, close: opts.close });
    const closeBtn = opts.surface.querySelector('.drawer-close');
    if (closeBtn) closeBtn.addEventListener('click', opts.close);
    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') opts.close();
    });
    document.addEventListener('click', function (e) {
      if (!opts.isOpen()) return;
      // composedPath() survives a handler that re-rendered and detached e.target (Hosts drawer); contains(e.target) would wrongly close.
      const path = typeof e.composedPath === 'function' ? e.composedPath() : [];
      if (
        opts.within.some(function (el) {
          return el.contains(e.target) || path.indexOf(el) !== -1;
        })
      )
        return;
      opts.close();
    });
  }

  // The beacon stops propagation on its own click, so outside-click dismissal cannot cover that pair.
  function closeOtherSurfaces(surface) {
    surfaces.closeOthers(surface);
  }

  // Pop-out focus management (T2.7): focus in on open, back to the opener on close, Tab trapped in dialog drawers.
  const FOCUSABLE_SEL =
    'a[href],button:not([disabled]),input:not([disabled]),' +
    'select:not([disabled]),textarea:not([disabled]),[tabindex]:not([tabindex="-1"])';
  // Frame cap for open-focus retries; longer than the 0.22s open transition (~14 frames).
  const FOCUS_SETTLE_FRAMES = 30;
  function focusablesIn(el) {
    return Array.prototype.filter.call(el.querySelectorAll(FOCUSABLE_SEL), function (n) {
      return n.offsetWidth > 0 || n.offsetHeight > 0 || n.getClientRects().length > 0;
    });
  }
  // The bare surface fallback (tabindex=-1 container) does not count as focus inside.
  function focusRestsInside(surface) {
    const ae = document.activeElement;
    return !!ae && ae !== surface && surface.contains(ae);
  }
  // Restore only when focus is still inside (Escape/keyboard close); an outside click already moved it.
  // The first attempt is synchronous; if the surface is not focusable yet it retries per frame, bounded by FOCUS_SETTLE_FRAMES, and stops once focus is inside.
  function manageSurfaceFocus(surface, opener, open) {
    if (open) {
      surface._opener = opener;
      let tries = FOCUS_SETTLE_FRAMES;
      (function settle() {
        if (!surface.classList.contains('open')) return; // toggled off already
        if (focusRestsInside(surface)) return; // observer moved focus in — don't override
        const target =
          focusablesIn(surface).filter(function (n) {
            return !n.classList.contains('drawer-close');
          })[0] || surface;
        // preventScroll: the scroll box is still a sliver mid-open and would park the drawer past its first rows.
        target.focus({ preventScroll: true });
        if (document.activeElement === target || --tries <= 0) return;
        requestAnimationFrame(settle);
      })();
    } else {
      const ae = document.activeElement;
      const returnFocus = surface._opener && (!ae || ae === document.body || surface.contains(ae));
      const opener = surface._opener;
      surface._opener = null;
      if (returnFocus && opener && typeof opener.focus === 'function')
        opener.focus({ preventScroll: true });
    }
  }
  function trackDrawerSettle(drawer) {
    drawer.addEventListener('transitionend', function (e) {
      if (e.target === drawer && e.propertyName === 'max-height') {
        drawer.dataset.settled = String(drawer.classList.contains('open'));
      }
    });
  }
  function trapFocus(dialog) {
    dialog.addEventListener('keydown', function (e) {
      if (e.key !== 'Tab' || !dialog.classList.contains('open')) return;
      const f = focusablesIn(dialog);
      if (!f.length) {
        e.preventDefault();
        dialog.focus();
        return;
      }
      const first = f[0],
        last = f[f.length - 1];
      if (e.shiftKey && document.activeElement === first) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && document.activeElement === last) {
        e.preventDefault();
        first.focus();
      }
    });
  }

  const SEARCH_LABEL_STACKS = 'Search stacks';
  const SEARCH_LABEL_LOG = 'Search in log';

  // Always-visible search trigger (T3.11): opens the bar for the active view, in-log search on Logs; hidden on mobile via CSS.
  function syncStackSearchBtn() {
    const onLogs = activeView === 'logs';
    const open = onLogs
      ? App.logs.logSearchIsOpen()
      : activeView === 'stacks'
        ? App.roster.filterRevealed()
        : App.deploys.filterRevealed();
    stackSearchBtn.classList.toggle('active', open);
    stackSearchBtn.setAttribute('aria-expanded', String(open));
    const label = onLogs ? SEARCH_LABEL_LOG : SEARCH_LABEL_STACKS;
    stackSearchBtn.title = label;
    stackSearchBtn.setAttribute('aria-label', label);
  }

  // Follows the OS until a choice is saved; flips dark/light only within the server-configured palette (ui_theme).
  const themeToggles = [document.getElementById('theme-toggle')].concat(
    Array.from(document.querySelectorAll('.vo-theme')),
  );
  // The pre-paint script already resolved saved choice vs. OS preference.
  let lightTheme = document.documentElement.classList.contains('light');

  function applyTheme() {
    document.documentElement.classList.toggle('light', lightTheme);
    themeToggles.forEach(function (btn) {
      btn.classList.toggle('active', lightTheme);
      btn.title = lightTheme ? 'Switch to dark theme' : 'Switch to light theme';
    });
  }

  const viewButtons = document.querySelectorAll('#view-toggle button');
  const savedView = localStorage.getItem('activeView');
  let activeView = savedView === 'logs' || savedView === 'stacks' ? savedView : 'deploys';

  function applyView() {
    App.clog.close(); // a container-log panel belongs to its row; drop it on a view switch
    if (activeView !== 'logs') App.logs.exitLogFullscreen(); // it would overlay the new view
    document.body.classList.toggle('view-logs', activeView === 'logs');
    document.body.classList.toggle('view-stacks', activeView === 'stacks');
    viewButtons.forEach(function (btn) {
      btn.classList.toggle('active', btn.dataset.view === activeView);
    });
    if (activeView === 'logs') {
      App.logs.connectLogs();
      App.logs.renderLogWindow();
    }
    if (activeView === 'stacks') App.roster.renderRoster();
    App.roster.syncDeepLink(); // the hash names a Stacks selection only while Stacks is up
    renderUpdateBadge(); // its .active state is view-dependent (Stacks only)
    syncStackSearchBtn(); // the trigger is view-aware + logs-hidden (T3.11)
  }

  // Clicking the active view button toggles its options popover; the other button switches views.
  const viewSwitch = document.getElementById('view-switch');
  const viewOptions = document.getElementById('view-options');

  function setViewOptions(open) {
    if (open) closeOtherSurfaces(viewOptions);
    viewOptions.classList.toggle('open', open);
    let activeBtn = null;
    viewButtons.forEach(function (btn) {
      // Only the active button can be open; the CSS caret cue keys off aria-expanded.
      const isActive = btn.dataset.view === activeView;
      btn.setAttribute('aria-expanded', String(isActive && open));
      if (isActive) activeBtn = btn;
    });
    // Focus first option on open, back to the view button on keyboard close (T2.7).
    manageSurfaceFocus(viewOptions, activeBtn, open);
  }

  // Switch to targetView, then scroll to and flash the stack's newest row; does nothing past the switch if the view has no row.
  // Clears that view's search filter first so the landing row is not hidden.
  function jumpToStack(targetView, stack) {
    switchView(targetView);
    if (targetView === 'stacks') App.roster.clearRosterFilter(true);
    else App.deploys.clearDeployFilter(true);
    const escaped = window.CSS && CSS.escape ? CSS.escape(stack) : stack;
    const target =
      targetView === 'stacks'
        ? document
            .getElementById('roster-list')
            .querySelector(`.roster-row[data-stack="${escaped}"]`)
        : document.getElementById('tbody').querySelector(`.event-row[data-stack="${escaped}"]`);
    if (!target) return;
    flashRow(target);
  }

  function switchView(targetView) {
    if (targetView === activeView) return;
    activeView = targetView;
    localStorage.setItem('activeView', activeView);
    setViewOptions(false);
    applyView();
  }

  function flashRow(target) {
    target.scrollIntoView({ behavior: 'smooth', block: 'center' });
    target.classList.remove('jump-target');
    void target.offsetWidth; // restart the animation if it's already landed once
    target.classList.add('jump-target');
    setTimeout(function () {
      target.classList.remove('jump-target');
    }, 1800);
  }

  // Live-health attention surface (ADR-0027): header beacon plus Deploys-view band, from attentionStacks(S.healthSnap).
  // Incident badge (UI_SPEC.md "Incident badge"): recent bad outcomes from S.incidentsSnap, re-filtered on the 30s tick.
  const BAD_OUTCOME_STATUSES = [
    STATUS.FAILED,
    STATUS.ROLLED_BACK,
    STATUS.ROLLED_BACK_UNHEALTHY,
    STATUS.HEAL_EXHAUSTED,
  ];
  const incidentBadge = document.getElementById('incident-badge');
  const incidentBadgeCount = document.getElementById('incident-badge-count');

  function renderIncidentBadge() {
    const n = recentIncidentCount(S.incidentsSnap, Date.now());
    incidentBadge.hidden = n === 0;
    if (n === 0) return;
    incidentBadgeCount.textContent = String(n);
    const label = incidentBadgeLabel(n);
    incidentBadge.title = label;
    incidentBadge.setAttribute('aria-label', label);
  }

  // Update badge (ADR-0054, UI_SPEC.md "Updates filter"): counts rendered roster rows so it matches the filter; a filter, never a trigger.
  const updateBadge = document.getElementById('update-badge');
  const updateBadgeCount = document.getElementById('update-badge-count');

  function renderUpdateBadge() {
    const n = App.roster.countRosterUpdates();
    updateBadge.hidden = n === 0;
    updateBadge.classList.toggle(
      'active',
      activeView === 'stacks' && App.roster.updateFilterPresetActive(),
    );
    if (n === 0) return;
    updateBadgeCount.textContent = String(n);
    const label = updateBadgeLabel(n);
    updateBadge.title = label;
    updateBadge.setAttribute('aria-label', label);
  }

  const healthBeaconWrap = document.getElementById('health-beacon-wrap');
  const healthBeacon = document.getElementById('health-beacon');
  const healthBeaconIcon = healthBeacon.querySelector('.hb-icon');
  const healthBeaconCount = document.getElementById('health-beacon-count');
  const beaconPop = document.getElementById('beacon-pop');
  const attentionBand = document.getElementById('attention-band');

  function setBeaconPop(open) {
    if (open) closeOtherSurfaces(beaconPop);
    beaconPop.classList.toggle('open', open);
    healthBeacon.setAttribute('aria-expanded', String(open));
  }

  function renderHealthBeacon(att) {
    const n = att.length;
    healthBeacon.hidden = n === 0;
    healthBeaconWrap.hidden = n === 0;
    if (n === 0) {
      setBeaconPop(false);
      beaconPop.innerHTML = '';
      return;
    }
    const label = attentionLabel(n);
    healthBeaconCount.textContent = String(n);
    healthBeacon.title = label;
    healthBeacon.setAttribute('aria-label', label);
    beaconPop.innerHTML = beaconPopHTML(att);
  }

  function renderAttentionBand(att) {
    const n = att.length;
    attentionBand.hidden = n === 0;
    if (n === 0) {
      attentionBand.innerHTML = '';
      return;
    }
    attentionBand.innerHTML = attentionBandHTML(att);
    attentionBand.querySelectorAll('.attention-row').forEach(function (row) {
      App.panels.populateIcon(row.querySelector('.stack-icon'), row.dataset.stack);
    });
  }

  function renderHealthAttention() {
    const att = attentionStacks(S.healthSnap);
    renderHealthBeacon(att);
    renderAttentionBand(att);
  }

  // PWA (ADR-0023)

  // Banner shown once a new worker waits; deduped by worker identity (statechange and on-load reg.waiting can both reach here).
  let promptedWorker = null;
  // Tells a real handover from the first-install clients.claim() (see the controllerchange listener).
  let updateAccepted = false;
  function showUpdateBanner(worker) {
    if (promptedWorker === worker) return;
    promptedWorker = worker;
    const banner = document.getElementById('update-banner');
    const reload = document.getElementById('update-banner-reload');
    const close = document.getElementById('update-banner-close');
    reload.onclick = function () {
      updateAccepted = true;
      reload.disabled = true;
      worker.postMessage({ type: 'SKIP_WAITING' });
    };
    close.onclick = function () {
      banner.hidden = true;
    };
    banner.hidden = false;
  }

  function registerServiceWorker() {
    // Reload on acceptance (here or, via hadController, another tab); a controllerchange with neither is first-install clients.claim().
    const hadController = !!navigator.serviceWorker.controller;
    let reloading = false;
    navigator.serviceWorker.addEventListener('controllerchange', function () {
      if (reloading || (!updateAccepted && !hadController)) return;
      reloading = true;
      window.location.reload();
    });

    navigator.serviceWorker
      .register('/sw.js')
      .then(function (reg) {
        // Already waiting on load: updatefound won't fire.
        if (reg.waiting && navigator.serviceWorker.controller) {
          showUpdateBanner(reg.waiting);
        }
        reg.addEventListener('updatefound', function () {
          const sw = reg.installing;
          if (!sw) return;
          sw.addEventListener('statechange', function () {
            // No controller means first install, which needs no prompt.
            if (sw.state === 'installed' && navigator.serviceWorker.controller) {
              showUpdateBanner(sw);
            }
          });
        });
        // Check now and on refocus, so a long-lived standalone PWA notices a deploy without a reload.
        reg.update().catch(function () {});
        document.addEventListener('visibilitychange', function () {
          if (document.visibilityState === 'visible') reg.update().catch(function () {});
        });
      })
      .catch(function () {});
  }

  function init() {
    window.__uiNotes = [];

    // Fonts arriving is the one late reflow; timestamped to order stray-click notes against it (T8).
    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(function () {
        uiNote('debug', 'fonts: settled');
      });
    }

    // Published before the first connect arms the gate.
    setAnnounceReady(false);

    setInterval(function () {
      if (!S.absoluteTime) {
        document
          .getElementById('tbody')
          .querySelectorAll('.cell-time')
          .forEach(function (cell) {
            const abs = cell.dataset.ts;
            if (abs) cell.textContent = formatTime(abs);
          });
      }
      // The 24h window ages out here; the snapshot only republishes after runs.
      renderIncidentBadge();
    }, 30000);

    stackSearchBtn.addEventListener('click', function () {
      if (activeView === 'deploys') {
        if (App.deploys.filterRevealed()) App.deploys.clearDeployFilter(true);
        else App.deploys.openFilter();
      } else if (activeView === 'stacks') {
        if (App.roster.filterRevealed()) App.roster.clearRosterFilter(true);
        else {
          App.roster.openFilter();
        }
      } else if (activeView === 'logs') {
        App.logs.logSearchToggle();
      }
    });

    themeToggles.forEach(function (btn) {
      btn.addEventListener('click', function () {
        lightTheme = !lightTheme;
        localStorage.setItem('colorScheme', lightTheme ? 'light' : 'dark');
        applyTheme();
      });
    });
    if (window.matchMedia) {
      window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', function (e) {
        if (localStorage.getItem('colorScheme')) return;
        lightTheme = e.matches;
        applyTheme();
      });
    }

    applyTheme();

    // Theme picker: opt-in (data-theme-switcher="on"), local override only; picking the server theme clears it.
    if (document.documentElement.getAttribute('data-theme-switcher') === 'on') {
      const THEME_LABELS = {
        catppuccin: 'Catppuccin',
        nord: 'Nord',
        solarized: 'Solarized',
        gruvbox: 'Gruvbox',
        'rose-pine': 'Rosé Pine',
        flake: 'Flake',
      };
      const serverTheme = document.documentElement.getAttribute('data-server-theme');
      const themeSelect = document.getElementById('theme-select');
      const themeNotice = document.getElementById('theme-notice');
      const themeNoticeText = document.getElementById('theme-notice-text');
      let themeNoticeTimer = null;

      themeSelect.value = document.documentElement.getAttribute('data-theme');

      function updateThemeNotice() {
        clearTimeout(themeNoticeTimer);
        const override = localStorage.getItem('themeOverride');
        if (!override || override === serverTheme) {
          themeNotice.hidden = true;
          return;
        }
        themeNoticeText.textContent =
          'Showing ' +
          (THEME_LABELS[override] || override) +
          ' in this browser — this environment is configured for ' +
          (THEME_LABELS[serverTheme] || serverTheme) +
          '.';
        themeNotice.hidden = false;
        themeNoticeTimer = setTimeout(function () {
          themeNotice.hidden = true;
        }, 6000);
      }

      themeSelect.addEventListener('change', function () {
        const chosen = themeSelect.value;
        document.documentElement.setAttribute('data-theme', chosen);
        if (chosen === serverTheme) {
          localStorage.removeItem('themeOverride');
        } else {
          localStorage.setItem('themeOverride', chosen);
        }
        updateThemeNotice();
      });

      document.getElementById('theme-notice-close').addEventListener('click', function () {
        clearTimeout(themeNoticeTimer);
        themeNotice.hidden = true;
      });

      updateThemeNotice(); // show on load if a saved override already differs from the server theme
    }

    // First-run header tour (T3.15): localStorage-gated, no timers; returning browsers get .header-tour-seen pre-paint.
    (function () {
      const root = document.documentElement;
      const dismiss = document.getElementById('header-tour-dismiss');
      if (!dismiss || root.classList.contains('header-tour-seen')) return;
      function endTour() {
        if (root.classList.contains('header-tour-seen')) return;
        root.classList.add('header-tour-seen');
        try {
          localStorage.setItem('headerTourSeen', '1');
        } catch (e) {
          // Private-mode storage can throw; log and carry on.
          uiNote('warn', 'could not persist headerTourSeen', e);
        }
        const nav = document.querySelector('.view-toggle button.active');
        if (nav) nav.focus();
      }
      dismiss.addEventListener('click', endTour);
      document.addEventListener('keydown', function (e) {
        if (e.key === 'Escape') endTour();
      });
    })();

    viewButtons.forEach(function (btn) {
      btn.addEventListener('click', function () {
        if (btn.dataset.view === activeView) {
          if (document.querySelector(`.vo-group[data-view="${activeView}"]`)) {
            setViewOptions(!viewOptions.classList.contains('open'));
          }
          return;
        }
        activeView = btn.dataset.view;
        localStorage.setItem('activeView', activeView);
        setViewOptions(false);
        applyView();
      });
    });

    incidentBadge.addEventListener('click', function () {
      // If its own preset is still the whole filter, a second click removes it.
      if (activeView === 'deploys' && App.deploys.incidentPresetIsActive(BAD_OUTCOME_STATUSES)) {
        App.deploys.clearDeployFilter(true);
        return;
      }
      if (activeView !== 'deploys') {
        activeView = 'deploys';
        localStorage.setItem('activeView', activeView);
        setViewOptions(false);
        applyView();
      }
      App.deploys.presetDeployStatusFilter(BAD_OUTCOME_STATUSES);
    });

    updateBadge.addEventListener('click', function () {
      // If its own preset is still the whole filter, a second click removes it.
      if (activeView === 'stacks' && App.roster.updateFilterPresetActive()) {
        App.roster.clearRosterFilter(true);
        return;
      }
      if (activeView !== 'stacks') {
        activeView = 'stacks';
        localStorage.setItem('activeView', activeView);
        setViewOptions(false);
        applyView();
      }
      App.roster.presetRosterUpdateFilter();
    });

    healthBeaconIcon.innerHTML = WARN_ICON;

    healthBeacon.addEventListener('click', function (e) {
      e.stopPropagation();
      setBeaconPop(!beaconPop.classList.contains('open'));
    });

    beaconPop.addEventListener('click', function (e) {
      const item = e.target.closest('.beacon-item');
      if (!item) return;
      setBeaconPop(false);
      // Stay in the current list view when it has stack rows, else Deploys.
      jumpToStack(activeView === 'stacks' ? 'stacks' : 'deploys', item.dataset.stack);
    });

    attentionBand.addEventListener('click', function (e) {
      const row = e.target.closest('.attention-row');
      if (!row) return;
      jumpToStack('deploys', row.dataset.stack);
    });

    registerSurface({
      surface: beaconPop,
      isOpen: function () {
        return beaconPop.classList.contains('open');
      },
      close: function () {
        setBeaconPop(false);
      },
      within: [healthBeacon, beaconPop],
    });

    registerSurface({
      surface: viewOptions,
      isOpen: function () {
        return viewOptions.classList.contains('open');
      },
      close: function () {
        setViewOptions(false);
      },
      within: [viewSwitch], // the switch wraps both buttons and the options popover
    });

    fetch('/api/version')
      .then(function (r) {
        return r.json();
      })
      .then(function (d) {
        if (!d || !d.version) return;
        const el = document.getElementById('brand-version');
        if (!el) return;
        const base = d.version === 'dev' ? 'dev' : 'v' + d.version;
        const head = d.branch && d.branch !== 'main' ? d.branch : base;
        const text = d.commit ? head + ' · ' + d.commit : head;
        el.textContent = text;
        // The label may be clipped or hidden below 1000px, so the identity also rides the logo tooltip/tap-tip.
        el.title = text;
        const icon = document.querySelector('.brand-icon');
        if (icon) icon.title = text;
      })
      .catch(function () {});

    (function setupTapTips() {
      const tip = document.createElement('div');
      tip.className = 'tap-tip';
      tip.setAttribute('aria-hidden', 'true');
      document.body.appendChild(tip);
      let hideTimer = null;
      function hide() {
        tip.classList.remove('show');
      }
      function flash(el) {
        const text = el.getAttribute('title');
        if (!text) return;
        tip.textContent = text;
        tip.style.left = '-9999px';
        tip.style.top = '0px';
        tip.classList.add('show');
        const r = el.getBoundingClientRect();
        const margin = 6;
        let left = r.left + r.width / 2 - tip.offsetWidth / 2;
        left = Math.max(margin, Math.min(left, window.innerWidth - tip.offsetWidth - margin));
        tip.style.left = left + 'px';
        tip.style.top = r.bottom + 6 + 'px';
        clearTimeout(hideTimer);
        hideTimer = setTimeout(hide, 1600);
      }
      document.addEventListener(
        'pointerdown',
        function (e) {
          if (e.pointerType && e.pointerType !== 'touch') return; // mouse/pen: native tooltip
          const el = e.target.closest && e.target.closest('[title]');
          if (!el) return;
          if (el.closest('.view-options')) return; // popover rows already show visible labels
          if (!el.closest('[data-taptip]')) return; // deliberate opt-in, not "any [title]"
          flash(el);
        },
        { passive: true },
      );
      window.addEventListener('scroll', hide, { passive: true });
    })();

    // Failure-tolerant: an insecure context skips it. See docs/user/pwa.md.
    if ('serviceWorker' in navigator) {
      window.addEventListener('load', function () {
        registerServiceWorker();
      });
    }
  }

  return {
    uiNote,
    announceOutcome,
    armAnnounceGate,
    registerSurface,
    closeOtherSurfaces,
    manageSurfaceFocus,
    trackDrawerSettle,
    trapFocus,
    syncStackSearchBtn,
    applyView,
    setViewOptions,
    jumpToStack,
    switchView,
    flashRow,
    renderIncidentBadge,
    renderUpdateBadge,
    renderHealthAttention,
    activeView: function () {
      return activeView;
    },
    init,
  };
})();
