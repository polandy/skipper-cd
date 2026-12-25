const { chromium } = require('/work/e2e/ui/node_modules/@playwright/test');
(async () => {
  const b = await chromium.launch();
  const out = '/work/.look';
  require('fs').mkdirSync(out, { recursive: true });
  for (const scheme of ['light', 'dark']) {
    for (const [w, h] of [[320, 700], [412, 915], [744, 1133], [1280, 800], [1440, 900], [390, 844]]) {
      const p = await b.newPage({ viewport: { width: w, height: h }, colorScheme: scheme, hasTouch: w <= 744 });
      await p.addInitScript(() => localStorage.setItem('headerTourSeen', '1'));
      await p.goto('http://127.0.0.1:8099/');
      await p.getByTestId('more-btn').waitFor();
      await p.waitForSelector('[data-testid="deploy-row"], [data-testid="now-view"]');
      const check = (tag) => p.evaluate(() => {
        const bad = [...document.querySelectorAll('header *, .view-options *')]
          .filter((e) => e.getClientRects().length && !e.closest('.beacon-pop'))
          .filter((e) => { const r = e.getBoundingClientRect(); return r.right > innerWidth + 0.5 || r.left < -0.5 || (e.matches('.vo-name,.vo-state,.hdr-word') && e.scrollWidth > e.clientWidth + 1); })
          .map((e) => e.className + '|' + e.textContent.trim().slice(0, 30));
        return { scroll: document.documentElement.scrollWidth - document.documentElement.clientWidth, bad: bad.slice(0, 8) };
      }).then((r) => console.log(scheme, w, h, tag, JSON.stringify(r)));
      await check('closed');
      await p.screenshot({ path: `${out}/${scheme}-${w}.png` });
      await p.getByTestId('more-btn').click();
      await check('more');
      await p.screenshot({ path: `${out}/${scheme}-${w}-more.png` });
      await p.close();
    }
  }
  await b.close();
})();
