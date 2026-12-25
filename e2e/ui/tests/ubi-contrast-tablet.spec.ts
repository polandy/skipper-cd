import AxeBuilder from '@axe-core/playwright';
import { test, expect } from '../fixtures/test';
import { visualSnapshot } from '../fixtures/snapshot';
import type { Page } from '@playwright/test';
import { openStackDetail } from '../fixtures/stack-detail';
import { openAutosync } from '../fixtures/more';

test.use({ seedParkedOpen: true });

// Maske BI: colour contrast per theme, the 820 px version chip and the type scale. See docs/dev/e2e-tests.md §4.62.
// One axe run per theme (UBI1) and a tablet chip with a long tag (UBI2). A pixel baseline backs UBI2 in CI only.

const LONG_TAG = 'v2026.12.2-rc.1-very-long-build-metadata-tag';

test.use({
  startOptions: {
    stacks: ['web', 'immich', 'wip'],
    hostName: 'host-a',
    peers: [{ name: 'host-b', reachable: false }],
    discovery: { repoConfig: 'stacks:\n  wip:\n    disabled: true\n', disabled: ['wip'] },
    healthPoll: 1,
    initialHealth: {
      web: [{ Service: 'app', State: 'running', Health: 'healthy' }],
      immich: [
        { Service: 'immich-server', Image: `ghcr.io/immich-app/immich-server:${LONG_TAG}`, State: 'running' },
        { Service: 'immich-machine-learning', Image: 'ghcr.io/immich-app/immich-machine-learning:v1', State: 'running' },
        { Service: 'database', Image: 'ghcr.io/tensorchord/pgvecto-rs:pg16', State: 'running' },
      ],
    },
  },
});

const stacksBtn = (page: Page) => page.locator('[data-testid="view-toggle"] button[data-view="stacks"]');

async function openStacks(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await stacksBtn(page).click();
  await expect(page.locator('[data-testid="roster-row"] [data-testid="health-pill"]').first()).toBeVisible();
  await expect(page.locator('[data-testid="roster-row"][data-stack="wip"]')).toBeVisible();
}

// UBI1 — no colour-contrast violation in the dark or the light palette, on the Deploys and the Stacks view.
for (const scheme of ['dark', 'light'] as const) {
  test(`UBI1: ${scheme} theme has no colour-contrast violation`, async ({ page, skipper }) => {
    await page.addInitScript((s) => localStorage.setItem('colorScheme', s), scheme);
    // Reduced motion zeroes every --dur-* transition, so axe never samples a colour mid-fade.
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.classList.contains('light'))).toBe(scheme === 'light');

    const contrast = () => new AxeBuilder({ page }).withRules(['color-contrast']).analyze();
    expect((await contrast()).violations.flatMap((v) => v.nodes.map((n) => n.target.join(' ') + ' :: ' + (n.any[0]?.message ?? '') + ' :: ' + n.html.slice(0,90)))).toEqual([]);

    await openStacks(page, skipper.baseURL);
    expect((await contrast()).violations.flatMap((v) => v.nodes.map((n) => n.target.join(' ') + ' :: ' + (n.any[0]?.message ?? '') + ' :: ' + n.html.slice(0,90)))).toEqual([]);
  });
}

// UBI2 — at 820 px a long version tag stays readable on line two; the "+n" counter keeps its width and nothing overlaps.
test('UBI2: the long version stays readable on line two at 820 px', async ({ page, skipper }) => {
  await page.setViewportSize({ width: 820, height: 900 });
  await openStacks(page, skipper.baseURL);

  const cell = page.locator('[data-testid="roster-row"][data-stack="immich"] [data-testid="roster-version"]');
  await expect(cell.locator('.ver-count')).toHaveText('+2');
  await expect(cell.locator('.td-cur')).toHaveText(LONG_TAG);

  // One in-page read, polled: a roster re-render detaches nodes between separate reads (they come back null or 0).
  const layout = () =>
    cell.evaluate((c) => {
      const chip = c.querySelector('.tag-delta')!.getBoundingClientRect();
      const count = c.querySelector<HTMLElement>('.ver-count')!;
      const cur = c.querySelector<HTMLElement>('.td-cur')!;
      const cellBox = c.getBoundingClientRect();
      const countBox = count.getBoundingClientRect();
      return {
        chipClearsCount: chip.right <= countBox.left,
        countInsideCell: countBox.right <= cellBox.right + 0.5,
        countKeepsWidth: count.clientWidth > 0 && count.scrollWidth <= count.clientWidth,
        tagReadable: cur.scrollWidth <= cur.clientWidth,
        clearOfTime: cellBox.right <= c.parentElement!.querySelector('.roster-when')!.getBoundingClientRect().left,
      };
    });
  await expect
    .poll(layout)
    .toEqual({ chipClearsCount: true, countInsideCell: true, countKeepsWidth: true, tagReadable: true, clearOfTime: true });

  await visualSnapshot(page.locator('[data-testid="roster-row"][data-stack="immich"]'), 'tablet-version-chip.png');
});

// UBI3 — every visible text renders on the type scale: a size from --fs-*, a weight of 400/500/600.
const TYPE_SCALE_PX = ['10px', '11px', '12px', '13px', '15px', '18px'];

async function offScaleText(page: Page): Promise<{ checked: number; off: string[] }> {
  return page.evaluate((scale) => {
    const off: string[] = [];
    let checked = 0;
    for (const el of document.querySelectorAll<HTMLElement>('body *')) {
      const ownText = [...el.childNodes].some((n) => n.nodeType === Node.TEXT_NODE && n.textContent!.trim() !== '');
      if (!ownText || !el.checkVisibility()) continue;
      const box = el.getBoundingClientRect();
      if (box.width <= 1 || box.height <= 1) continue;
      checked++;
      const cs = getComputedStyle(el);
      const label = `${el.tagName.toLowerCase()}.${[...el.classList].join('.')} "${el.textContent.trim().slice(0, 24)}"`;
      if (!scale.includes(cs.fontSize)) off.push(`${label} size ${cs.fontSize}`);
      if (!['400', '500', '600'].includes(cs.fontWeight)) off.push(`${label} weight ${cs.fontWeight}`);
    }
    return { checked, off };
  }, TYPE_SCALE_PX);
}

test('UBI3: every visible text uses a type-scale size and weight', async ({ page, skipper }) => {
  await page.goto(`${skipper.baseURL}/`);
  const row = page.locator('[data-testid="deploy-row"]').first();
  await expect(row).toBeVisible();
  await row.click();
  await expect(page.locator('[data-testid="detail-side"][data-detail-view="deploys"] .dp-name')).toBeVisible();
  const deploys = await offScaleText(page);
  expect(deploys.checked).toBeGreaterThan(20);
  expect(deploys.off).toEqual([]);

  await openStacks(page, skipper.baseURL);
  const stacks = await offScaleText(page);
  expect(stacks.checked).toBeGreaterThan(20);
  expect(stacks.off).toEqual([]);
});

// UBI4–UBI6 — the button component (K9/K10, design-system slice S9) on a held change with the first-run tour showing.
// Buttons of other components (header controls, chips, pills, tabs, switches, menu and list items) are named here; every other visible button must be a .btn.
const OTHER_COMPONENTS = [
  'header button', // header controls (P8)
  '.dp-tab', '.dp-more-btn', // tabs (K17)
  '.filter-toggle', '.vo-theme-opt', // toggle (K14), options menu (K15)
  '.clog-chip', '.clog-tail button', '.clog-btn', '.files-pill', '.commits-pill', // chips and pills (K4/K5)
  '.empty-action', '.stack-filter-clear', '.hosts-all-btn', '.orphan-row', '.clog-newpill', // empty state (K13), fields, lists
  '.beacon-item', '.attention-row', // attention menu (K15)
  '.roster-group-head', // group fold (P5)
].join(', ');

async function strayButtons(page: Page): Promise<{ checked: number; stray: string[] }> {
  return page.evaluate((others) => {
    const visible = [...document.querySelectorAll<HTMLElement>('button')].filter((b) => b.checkVisibility({ visibilityProperty: true }));
    const stray = visible
      .filter((b) => !b.classList.contains('btn') && !b.matches(others))
      .map((b) => `${b.className || '(no class)'} "${(b.textContent ?? '').trim().slice(0, 20)}"`);
    return { checked: visible.filter((b) => b.classList.contains('btn')).length, stray };
  }, OTHER_COMPONENTS);
}

test.describe('design-system buttons', () => {
  test.use({ startOptions: { stacks: ['web'], stubEnv: { STUB_DOCKER_FAIL_NTH_UP: '2' } }, seedTourSeen: false });

  // Startup deploys, the next up fails and rolls back, so the deploy detail offers Retry; the fresh browser shows the tour.
  async function holdAndOpen(page: Page, skipper: import('../fixtures/harness').Skipper): Promise<void> {
    // Reduced motion: no new-row scale or panel slide while a box is measured.
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="success"]')).toHaveCount(1);
    skipper.setStackImage('web', '1.26');
    expect(await skipper.sendWebhook('refs/heads/main')).toBe(202);
    await page.locator('[data-testid="deploy-row"][data-stack="web"][data-status="rolled_back"]').click();
    await expect(page.locator('[data-testid="detail-panel"] [data-testid="retry-btn"]')).toBeEnabled();
    await expect(page.locator('[data-testid="header-tour"]')).toBeVisible();
  }

  // UBI4 — every visible button is a .btn or belongs to a named other component; the tour dismiss is the × of K10.
  test('UBI4: every visible button is a .btn or a named other component', async ({ page, skipper }) => {
    await holdAndOpen(page, skipper);
    const detail = await strayButtons(page);
    expect(detail.checked).toBeGreaterThanOrEqual(4);
    expect(detail.stray).toEqual([]);
    const dismiss = page.locator('[data-testid="header-tour-dismiss"]');
    await expect(dismiss).toHaveText('×');
    await expect(dismiss).toHaveAttribute('aria-label', 'Dismiss');
    await expect(dismiss).toHaveClass(/\bbtn\b.*\bdismiss\b|\bdismiss\b.*\bbtn\b/);

    await openAutosync(page);
    await expect(page.locator('[data-testid="autosync-drawer"] [data-testid="drawer-close"]')).toBeVisible();
    const drawer = await strayButtons(page);
    expect(drawer.checked).toBeGreaterThanOrEqual(5);
    expect(drawer.stray).toEqual([]);
    await page.keyboard.press('Escape');

    await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
    await expect(page.locator('[data-testid="log-wrap"]')).toBeVisible();
    const logs = await strayButtons(page);
    expect(logs.checked).toBeGreaterThanOrEqual(3);
    expect(logs.stray).toEqual([]);
  });

  // UBI6 — keyboard focus on Retry and the tour dismiss draws the one global ring in --accent.
  test('UBI6: Retry and the tour dismiss take the global accent focus ring', async ({ page, skipper }) => {
    await holdAndOpen(page, skipper);
    const accent = await page.evaluate(() => {
      const probe = document.createElement('span');
      probe.style.color = 'var(--accent)';
      document.body.append(probe);
      const c = getComputedStyle(probe).color;
      probe.remove();
      return c;
    });
    for (const sel of ['[data-testid="detail-panel"] [data-testid="retry-btn"]', '[data-testid="header-tour-dismiss"]']) {
      const ring = await page.locator(sel).evaluate((el: HTMLElement) => {
        el.focus({ focusVisible: true });
        const cs = getComputedStyle(el);
        return { visible: el.matches(':focus-visible'), style: cs.outlineStyle, color: cs.outlineColor };
      });
      expect(ring, sel).toEqual({ visible: true, style: 'solid', color: accent });
    }
  });

  test.describe('touch', () => {
    test.use({ hasTouch: true });

    // UBI5 — under pointer: coarse a free-standing .btn is at least 44×44px, a dense one has a ≥24px ::after hit area.
    test('UBI5: free-standing buttons are 44px and dense ones keep a 24px hit area on touch', async ({ page, skipper }) => {
      await holdAndOpen(page, skipper);
      expect(await page.evaluate(() => matchMedia('(pointer: coarse)').matches)).toBe(true);
      const measure = () =>
        page.evaluate(() => {
          const visible = [...document.querySelectorAll<HTMLElement>('.btn')].filter((b) => b.checkVisibility({ visibilityProperty: true }));
          const label = (b: HTMLElement) => b.dataset.testid ?? b.getAttribute('aria-label') ?? b.textContent.trim();
          const small: string[] = [];
          let free = 0, dense = 0;
          for (const b of visible) {
            if (b.dataset.size === 'sm') {
              dense++;
              const a = getComputedStyle(b, '::after');
              const w = Math.max(parseFloat(a.width) || 0, parseFloat(a.minWidth) || 0);
              const h = Math.max(parseFloat(a.height) || 0, parseFloat(a.minHeight) || 0);
              if (a.content === 'none' || w < 24 || h < 24) small.push(`${label(b)} ::after ${w}x${h}`);
            } else {
              free++;
              const r = b.getBoundingClientRect();
              if (r.width < 44 || r.height < 44) small.push(`${label(b)} ${Math.round(r.width)}x${Math.round(r.height)}`);
            }
          }
          return { free, dense, small };
        });
      const detail = await measure();
      expect(detail.free).toBeGreaterThanOrEqual(4);
      expect(detail.small).toEqual([]);

      await page.locator('[data-testid="view-toggle"] button[data-view="logs"]').click();
      await expect(page.locator('[data-testid="log-wrap"]')).toBeVisible();
      const logs = await measure();
      expect(logs.dense).toBeGreaterThanOrEqual(3);
      expect(logs.small).toEqual([]);
    });
  });
});

test.describe('design-system eyebrow, host chip and icons', () => {
  // UBI9 — every visible .eyebrow computes the one style: 10px mono, weight 500, 0.06em, uppercase.
  test('UBI9: every visible eyebrow has the one computed style', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeVisible();
    await page.locator('[data-testid="hosts-btn"]').click();
    await expect(page.locator('[data-testid="hosts-drawer"]')).toBeVisible();
    await openStackDetail(page, 'web');
    const styles = await page.evaluate(() =>
      [...document.querySelectorAll<HTMLElement>('.eyebrow')]
        .filter((e) => e.checkVisibility())
        .map((e) => {
          const cs = getComputedStyle(e);
          return { text: e.textContent.trim().slice(0, 20), size: cs.fontSize, weight: cs.fontWeight, track: cs.letterSpacing, upper: cs.textTransform };
        }),
    );
    expect(styles.length).toBeGreaterThanOrEqual(3);
    expect(styles.filter((x) => x.size !== '10px' || x.weight !== '500' || x.track !== '0.6px' || x.upper !== 'uppercase')).toEqual([]);
  });

  // UBI10 — the row chip and the drawer tag of one host share one colour mix; a registry icon is on a 24 viewBox.
  test('UBI10: one host chip mix in both sizes, and registry icons', async ({ page, skipper }) => {
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="deploy-row"]').first()).toBeVisible();
    await page.locator('[data-testid="hosts-btn"]').click();
    const tag = page.locator('[data-testid="hosts-drawer"] .host-chip[data-size="tag"]').first();
    await expect(tag).toBeVisible();
    const slot = await tag.getAttribute('data-host-color');
    expect(slot).not.toBeNull();
    const inline = page.locator(`.host-chip[data-size="inline"][data-host-color="${slot}"]`).first();
    await expect(inline).toBeAttached();
    // One in-page read of both chips: a re-render between two separate reads detaches a node and its computed style comes back empty.
    const paints = await page.evaluate((s) => {
      const paint = (e: Element | null) => (e ? { color: getComputedStyle(e).color, bg: getComputedStyle(e).backgroundColor } : null);
      return {
        tag: paint(document.querySelector(`[data-testid="hosts-drawer"] .host-chip[data-size="tag"][data-host-color="${s}"]`)),
        inline: paint(document.querySelector(`.host-chip[data-size="inline"][data-host-color="${s}"]`)),
      };
    }, slot);
    expect(paints.tag?.bg).toMatch(/^color\(srgb|^rgb/);
    expect(paints.inline).toEqual(paints.tag);
    const icons = await page.evaluate(() =>
      [...document.querySelectorAll<SVGElement>('svg.badge-ico')].map((i) => i.getAttribute('viewBox') + '|' + i.getAttribute('stroke-width') + '|' + i.getAttribute('aria-hidden')),
    );
    expect(icons.length).toBeGreaterThan(0);
    expect([...new Set(icons)]).toEqual(['0 0 24 24|2|true']);
  });
});

// The bar's state in one synchronous read: which notice it names and which notices are visible.
function noticeState(page: Page) {
  return page.evaluate(() => ({
    active: document.body.dataset.noticeActive ?? null,
    visible: [...document.querySelectorAll<HTMLElement>('#notice-bar [data-notice]')]
      .filter((n) => n.checkVisibility())
      .map((n) => n.dataset.notice),
  }));
}

// Every visible notice by its test id, those that break the anatomy, and every live region.
function noticeReport(page: Page) {
  return page.evaluate(() => {
    const ids = ['update-banner', 'theme-notice', 'header-tour', 'host-stale-banner', 'load-error'];
    const visible = ids
      .flatMap((id) => [...document.querySelectorAll<HTMLElement>(`[data-testid="${id}"]`)])
      .filter((n) => n.checkVisibility());
    const bad = visible
      .filter((n) => {
        const kids = [...n.children];
        return (
          !n.classList.contains('notice') ||
          !['info', 'warn', 'ok', 'danger'].includes(n.dataset.tone ?? '') ||
          n.hasAttribute('role') ||
          !kids[0]?.classList.contains('notice-ico') ||
          !kids[1]?.classList.contains('notice-text') ||
          kids.slice(2).some((k) => !k.classList.contains('btn'))
        );
      })
      .map((n) => n.dataset.testid);
    const live = [...document.querySelectorAll<HTMLElement>('[role="status"], [aria-live]')].map((n) => n.dataset.testid);
    return { checked: visible.map((n) => n.dataset.testid ?? ''), bad, live: [...new Set(live)].sort() };
  });
}

test.describe('design-system notices', () => {
  test.use({ seedTourSeen: false });

  // UBI7 — tour, stale-host notice and a load error at once: each is .notice with one known tone, icon first, text second; the only notice live regions are the bar and the pause banner (the toast is no notice).
  test('UBI7: every visible notice has one anatomy and only the bar and the pause banner are live', async ({ page, skipper }) => {
    await page.route('**/api/audit**', (route) => route.fulfill({ status: 503, body: 'down' }));
    await page.goto(`${skipper.baseURL}/`);
    await expect(page.locator('[data-testid="host-stale-banner"]')).toBeVisible();
    await expect(page.locator('[data-testid="header-tour"]')).toBeVisible();
    const deploys = await noticeReport(page);
    await openStackDetail(page, 'web', 'history');
    await expect(page.locator('[data-testid="load-error"]')).toBeVisible();
    const stacks = await noticeReport(page);

    expect([...deploys.checked, ...stacks.checked].sort()).toEqual(['header-tour', 'header-tour', 'host-stale-banner', 'load-error']);
    expect([...deploys.bad, ...stacks.bad]).toEqual([]);
    expect(stacks.live).toEqual(['a11y-announce', 'conn-indicator', 'notice-bar', 'pause-banner', 'toast']);
    expect(await noticeState(page)).toEqual({ active: 'tour', visible: ['tour'] });
  });

  test.describe('theme picker', () => {
    test.use({ startOptions: { stacks: ['web'], themeSwitcher: true }, seedTourSeen: false });

    // UBI8 — theme and tour both due: only the theme shows (Theme > Tour), the tour follows its dismiss, then the bar is empty. data-notice-active is the positive signal for every absence.
    test('UBI8: one notice at a time, the next after a dismiss', async ({ page, skipper }) => {
      // Frozen clock: the theme notice's auto-hide never fires mid-test.
      await page.clock.install({ time: new Date('2026-12-14T10:00:00Z') });
      await page.clock.pauseAt(new Date('2026-12-14T10:00:01Z'));
      await page.goto(`${skipper.baseURL}/`);
      await page.evaluate(() => {
        const server = document.documentElement.getAttribute('data-server-theme');
        localStorage.setItem('themeOverride', server === 'nord' ? 'gruvbox' : 'nord');
      });
      await page.reload();
      await expect(page.locator('body')).toHaveAttribute('data-notice-active', 'theme');
      expect(await noticeState(page)).toEqual({ active: 'theme', visible: ['theme'] });

      const dismissThen = (testid: string) =>
        page.evaluate((id) => {
          document.querySelector<HTMLElement>(`[data-testid="${id}"]`)!.click();
          return null;
        }, testid);
      await dismissThen('theme-notice-close');
      expect(await noticeState(page)).toEqual({ active: 'tour', visible: ['tour'] });
      await dismissThen('header-tour-dismiss');
      expect(await noticeState(page)).toEqual({ active: 'none', visible: [] });
    });
  });
});

// UBI11 — a fractional heading would move every row below it off the pixel grid.
test('UBI11: a Stacks group heading is 27 px tall, and whole pixels when its note wraps', async ({ page, skipper }) => {
  await openStacks(page, skipper.baseURL);
  const note = page.locator('[data-testid="roster-group-head"][data-group="host-b"] .roster-group-note');
  // Headings are found and measured in one in-page step: a peers snapshot rebuilds them, and a detached one measures 0.
  const heights = () =>
    page.evaluate(() => [...document.querySelectorAll('[data-testid="roster-group-head"]')].map((e) => e.getBoundingClientRect().height));
  for (const width of [390, 820, 1194]) {
    await page.setViewportSize({ width, height: 844 });
    for (const by of ['state', 'host']) {
      await page.getByTestId('roster-group').selectOption(by);
      await expect(note).toHaveCount(by === 'host' ? 1 : 0);
      expect(await heights(), `${by} ${width}px`).toEqual([27, 27]);
    }
  }

  // A note too long for the line wraps.
  await page.setViewportSize({ width: 390, height: 844 });
  const { oneLine, wrapped, noteLine } = await page.evaluate(() => {
    const el = document.querySelector('.roster-group-head[data-group="host-b"] .roster-group-note')!;
    const height = () => el.parentElement!.getBoundingClientRect().height;
    const before = height();
    el.textContent = 'last seen a long time ago, '.repeat(4);
    return { oneLine: before, wrapped: height(), noteLine: getComputedStyle(el).lineHeight };
  });
  expect(wrapped).toBeGreaterThan(oneLine + 20);
  expect(wrapped).toBe(Math.round(wrapped));
  // Two lines of 16.5 px would add up to a whole number too.
  expect(noteLine).toBe('18px');
});
