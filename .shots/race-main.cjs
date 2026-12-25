const { chromium } = require('../e2e/ui/node_modules/@playwright/test');
(async () => {
  const b = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_EXECUTABLE });
  for (let i = 0; i < 30; i++) {
    const p = await b.newPage({ viewport: { width: i % 2 ? 412 : 1280, height: 800 } });
    const errors = [];
    p.on('pageerror', (e) => errors.push(e.message));
    const nf = []; p.on('response', (r) => r.status() >= 400 && nf.push(r.url().replace('http://127.0.0.1:8098',''))); p.on('request', () => {});
    await p.goto('http://127.0.0.1:8098/#stacks/immich?tab=containers');
    await p.locator('.detail-panel [data-tab="history"]').waitFor({ timeout: 10000 }).catch(() => errors.push('no setup'));
    const state = () => p.evaluate(() => ({ hash: location.hash, panels: document.querySelectorAll('.detail-panel').length, tab: document.querySelector('.detail-panel')?.dataset.tab, verdict: document.querySelector('[data-testid="stack-state"]')?.textContent }));
    const before = await state();
    await p.locator('.detail-panel [data-tab="history"]').click({ timeout: 5000 }).catch((e) => errors.push(e.message.split('\n').slice(0, 8).join(' | ')));
    if (errors.length) console.log(i, JSON.stringify(before), errors, [...new Set(nf)].slice(0, 12), nf.length);
    await p.close();
  }
  await b.close();
})();
