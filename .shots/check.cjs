const { chromium } = require('../e2e/ui/node_modules/@playwright/test');
(async () => {
  const b = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_EXECUTABLE });
  const out = [];
  for (const [w, h] of [[412, 915], [320, 700], [744, 1133], [1280, 800]]) {
    for (const scheme of ['light', 'dark']) {
      const p = await b.newPage({ viewport: { width: w, height: h }, colorScheme: scheme });
      await p.addInitScript((s) => localStorage.setItem('colorScheme', s), scheme);
      await p.goto('http://127.0.0.1:8099/#stacks/immich?tab=setup');
      await p.locator('[data-row="triggers"]').waitFor();
      for (const tab of ['setup', 'logs', 'containers', 'history']) {
        if (tab !== 'setup') {
          await p.locator(`.detail-panel [data-tab="${tab}"]`).click();
          if (tab === 'logs' && w <= 700) {
            await p.getByTestId('clog-panel').waitFor();
            await p.screenshot({ path: `${__dirname}/${tab}-${w}-${scheme}.png` });
            await p.locator('[data-clog="fs"]').click();
            continue;
          }
        }
        if (tab === 'logs') await p.locator('.clog-ln').first().waitFor().catch(() => {});
        const r = await p.evaluate(() => {
          const d = document.documentElement;
          return {
            over: d.scrollWidth - d.clientWidth,
            clipped: [...document.querySelectorAll('.detail-panel .dp-tab, .dp-setup-row dt, .dp-setup-row dd, .dp-setup .hooks-cmd')]
              .filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent.trim().slice(0, 40)),
          };
        });
        out.push(`${w} ${scheme} ${tab} ${r.over} ${JSON.stringify(r.clipped)}`);
        await p.locator('.detail-panel').screenshot({ path: `${__dirname}/${tab}-${w}-${scheme}.png` });
      }
      await p.close();
    }
  }
  console.log(out.join('\n'));
  await b.close();
})();
