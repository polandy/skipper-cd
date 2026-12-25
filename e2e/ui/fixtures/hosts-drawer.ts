import { expect, type Page } from '@playwright/test';

/** openHostsDrawer opens the Hosts drawer and waits for data-settled: earlier a click can land astray (UI_SPEC.md, T8). */
export async function openHostsDrawer(page: Page): Promise<void> {
  const drawer = page.getByTestId('hosts-drawer');
  await page.getByTestId('hosts-btn').click();
  await expect(drawer).toHaveClass(/\bopen\b/);
  await expect(drawer).toHaveAttribute('data-settled', 'true');
}
