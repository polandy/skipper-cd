import type { Locator, Page } from '@playwright/test';

// openStackDetail opens stack's Stacks-view detail (deploy history, hooks and container logs live there, not on a deploy row) and optionally selects a tab.
export async function openStackDetail(page: Page, stack: string, tab?: string) {
  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await page.locator(`[data-testid="roster-row"][data-stack="${stack}"] .roster-name`).click();
  if (tab) await page.locator(`[data-testid="detail-tab"][data-tab="${tab}"]`).click();
}

// detailHome reports whether row's open detail sits in its view's side column (the page below 1200 px), else null.
export async function detailHome(row: Locator): Promise<'side' | null> {
  return row.evaluate((r) => {
    const side = r.closest('.detail-layout')?.querySelector('[data-testid="detail-side"]');
    return side?.querySelector('[data-testid="detail-panel"]') ? 'side' : null;
  });
}

// coversViewport reports whether stack's open page spans the whole viewport, over the header.
export async function coversViewport(page: Page, stack: string): Promise<boolean> {
  return page.evaluate((sel) => {
    const sheet = document.querySelector(sel)?.closest('[data-testid="detail-side"]');
    if (!sheet) return false;
    const b = sheet.getBoundingClientRect();
    const top = document.elementFromPoint(innerWidth / 2, 10);
    return b.x === 0 && b.y === 0 && b.width === innerWidth && b.height === innerHeight && sheet.contains(top);
  }, `[data-testid="detail-panel"][data-stack="${stack}"]`);
}
