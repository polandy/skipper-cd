// Blocking <head> script applying the saved theme/light mode and the what's new line before first paint (no flash, no jump).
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

  // Due when the seen version is below the newest one with news; TestIndexHandler_TheBakedVersionDecidesAsShowDoes.
  const numbers = function (version) {
    const ok = /^(0|[1-9]\d*)(\.(0|[1-9]\d*)){2}$/.test(version || '');
    return ok ? version.split('.').map(Number) : null;
  };
  const seen = numbers(read('whatsNewSeen'));
  const news = numbers(el.getAttribute('data-whatsnew'));
  if (!seen || !news) return;
  const at = news.findIndex(function (n, i) {
    return n !== seen[i];
  });
  if (at !== -1 && seen[at] < news[at]) el.setAttribute('data-whatsnew-due', '1');
})();
