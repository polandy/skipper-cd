import { expect, type Page } from '@playwright/test';

/** openAutosync opens More, taps Autosync and waits for data-settled: earlier a click can miss its switch. */
export async function openAutosync(page: Page) {
  await page.getByTestId('more-btn').click();
  await page.getByTestId('autosync-btn').click();
  await expect(page.getByTestId('autosync-drawer')).toHaveAttribute('data-settled', 'true');
}
