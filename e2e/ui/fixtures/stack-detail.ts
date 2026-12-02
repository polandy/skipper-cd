import type { Locator, Page } from '@playwright/test';

// openStackDetail opens stack's Stacks-view detail (deploy history, hooks and container logs live there, not on a deploy row) and optionally selects a tab.
export async function openStackDetail(page: Page, stack: string, tab?: string) {
  await page.locator('[data-testid="view-toggle"] button[data-view="stacks"]').click();
  await page.locator(`[data-testid="roster-row"][data-stack="${stack}"] .roster-name`).click();
  if (tab) await page.locator(`[data-testid="detail-tab"][data-tab="${tab}"]`).click();
}

// detailHome reports where row's open detail sits: 'inline' after the row, 'side' in the side column (≥ 1200 px, or the ≤ 700 px sheet), else null.
export async function detailHome(row: Locator): Promise<'inline' | 'side' | null> {
  return row.evaluate((r) => {
    if (r.nextElementSibling?.getAttribute('data-testid') === 'detail-panel') return 'inline';
    const side = r.closest('.detail-layout')?.querySelector('[data-testid="detail-side"]');
    return side?.querySelector('[data-testid="detail-panel"]') ? 'side' : null;
  });
}
