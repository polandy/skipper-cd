// Blocking <head> script applying the saved theme/light mode before first paint (no flash).
// Its own file so the CSP can forbid inline script (ADR-0067).
// data-server-theme stays untouched: the mismatch notice compares against it.
// The override applies only with the switcher on; otherwise a stale one stays dormant.
'use strict';

(function () {
  // Blocked storage (cookies off, private mode) throws on access: read nothing rather than abort the page.
  const read = function (key) {
    try {
      return window.localStorage.getItem(key);
    } catch {
      return null;
    }
  };
  const el = document.documentElement;
  if (el.getAttribute('data-theme-switcher') === 'on') {
    const override = read('themeOverride');
    if (override) el.setAttribute('data-theme', override);
  }
  const scheme = read('colorScheme');
  const osLight = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
  if (scheme === 'light' || (!scheme && osLight)) el.classList.add('light');
  // First-run header tour (T3.15): set before paint so returning browsers don't flash the tour.
  if (read('headerTourSeen') === '1') el.classList.add('header-tour-seen');
})();
