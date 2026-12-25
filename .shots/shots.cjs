const { chromium } = require('../e2e/ui/node_modules/@playwright/test');
(async () => {
  const b = await chromium.launch({ executablePath: process.env.PW_CHROMIUM_EXECUTABLE });
  for (const [w, h] of [[1440, 900], [390, 844]]) {
    const p = await b.newPage({ viewport: { width: w, height: h }, deviceScaleFactor: 1, colorScheme: 'dark' });
    await p.goto('http://127.0.0.1:8099/#stacks/immich?tab=setup');
    await p.locator('[data-row="triggers"]').waitFor();
    const shot = async (name) => {
      await p.locator('.detail-panel .dp-tabs').evaluate((e) => {
        let s = e.parentElement;
        while (s && s.scrollHeight <= s.clientHeight + 1) s = s.parentElement;
        e.scrollIntoView({ block: 'start' });
      });
      const top = (await p.locator('.detail-panel .dp-tabs').boundingBox()).y;
      const box = await p.locator('.detail-panel').boundingBox();
      const y = Math.max(0, top - 8);
      await p.screenshot({ path: `${__dirname}/${name}-${w}.png`, clip: { x: box.x, y, width: Math.min(box.width, w - box.x), height: h - y } });
    };
    await shot('pr-setup');
    await p.locator('.detail-panel [data-tab="logs"]').click();
    await p.getByTestId('clog-panel').waitFor();
    await p.locator('.clog-ln').first().waitFor({ timeout: 5000 }).catch(() => {});
    if (w > 700) await shot('pr-logs');
    else await p.screenshot({ path: `${__dirname}/pr-logs-${w}.png` });
    await p.close();
  }
  await b.close();
})();
