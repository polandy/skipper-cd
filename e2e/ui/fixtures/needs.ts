// Shared by the update-notes masks: the `stacks` state's update_notes is set from the test.
import { expect } from './test';
import type { Locator, Page, Route } from '@playwright/test';

const running = (service: string, image: string) => [
  { Service: service, Name: `${service}-1`, Image: `{{registry}}/${image}`, State: 'running', Health: 'healthy' },
];

export const NEEDS_START = {
    stacks: ['gitea', 'db'],
    healthPoll: 1,
    initialCompose: {
      gitea: 'services:\n  server:\n    image: {{registry}}/gitea/gitea:1.22.3\n',
      db: 'services:\n  postgres:\n    image: {{registry}}/postgres:16.4\n',
    },
    initialHealth: { gitea: running('server', 'gitea/gitea:1.22.3'), db: running('postgres', 'postgres:16.4') },
    updateCheck: { tags: { 'gitea/gitea': ['1.22.3', '1.22.6'], postgres: ['16.4', '16.6', '17.2'] } },
};

export type Line = Record<string, unknown>;

export const todo = (extra: Line = {}): Line => ({ target: '1.22.6', state: 'todo', steps: 2, done: 0, by_model: true, ...extra });
export const notes = (gitea: Line) => ({ stacks: { gitea: { server: gitea } }, model: 'test-model' });

export const RECORD = {
  stack: 'gitea',
  service: 'server',
  image: 'gitea/gitea',
  running: '1.22.3',
  target: '1.22.6',
  level: 'patch',
  rule: '',
  line: '',
  stop: '',
  state: 'todo',
  why: '',
  steps: [
    { id: 'a', when: 'before', text: 'Back up the data', origin: 'rule', why: 'The format changes.' },
    { id: 'b', when: 'after', text: 'Run the migration', origin: 'notes', quote: 'run migrate', version: '1.22.5', url: 'https://example.test/r' },
  ],
  done: [] as string[],
  releases: [{ tag: '1.22.5', url: 'https://example.test/r', read: true }],
  dropped: [],
  model: 'test-model',
  read_at: '2026-01-01T00:00:00Z',
  seconds: 4,
};

// stubNotes replaces update_notes on every `stacks` state and lets the test send one again, or a peers state.
// A page loaded with a peer's address gets `onPeerLink` right after its first `stacks` state, as a server's baseline does.
export async function stubNotes(page: Page, initial: unknown, onPeerLink: unknown = null): Promise<void> {
  await page.addInitScript(([first, baseline]) => {
    const peerLink = location.hash.startsWith('#updates/host-b/');
    const w = window as unknown as Record<string, unknown>;
    let current: unknown = first;
    let last: { handle: (e: { data: string }) => void; data: Record<string, unknown> } | null = null;
    let peers: ((e: { data: string }) => void) | null = null;
    const send = () => last!.handle({ data: JSON.stringify({ ...last!.data, update_notes: current }) });
    w.__setNotes = (next: unknown) => {
      current = next;
      send();
    };
    w.__setPeers = (data: unknown) => peers!({ data: JSON.stringify(data) });
    window.EventSource = class extends window.EventSource {
      addEventListener(name: string, handle: (e: never) => void) {
        const fn = handle as unknown as (e: { data: string }) => void;
        if (name === 'peers') peers = fn;
        if (name !== 'stacks') return super.addEventListener(name, handle);
        super.addEventListener(name, (e) => {
          last = { handle: fn, data: JSON.parse((e as MessageEvent<string>).data) };
          send();
          if (peerLink && baseline) peers!({ data: JSON.stringify(baseline) });
        });
      }
    } as typeof EventSource;
  }, [initial, onPeerLink]);
}

export const setNotes = (page: Page, next: unknown) =>
  page.evaluate((n) => (window as unknown as { __setNotes: (n: unknown) => void }).__setNotes(n), next);

export const RECORD_ROUTE = '**/api/v1/update-notes/**';
export const answer = (route: Route, record: unknown = RECORD) => route.fulfill({ json: record });

export const view = (page: Page) => page.getByTestId('updates-view');
export const entry = (page: Page, stack: string, group = 'small') =>
  view(page).locator(`[data-group="${group}"] .up-entry[data-stack="${stack}"]`);
export const lineOf = (page: Page, stack: string) => entry(page, stack).getByTestId('update-entry');
export const slot = (page: Page) => entry(page, 'gitea').locator('.up-needs');
export const part = (page: Page) => entry(page, 'gitea').locator('[data-needs-key]');
export const dialog = (page: Page) => page.getByTestId('needs-dialog');
export const openButton = (page: Page) => part(page).locator('[data-needs-open]');
export const title = (page: Page) => dialog(page).getByRole('heading', { name: 'What this update needs' });
export const loading = (page: Page) => dialog(page).getByText('Loading the steps…');
export const steps = (page: Page) => dialog(page).locator('input[data-step]');

// Three entries: gitea and db (small), db (major); the count is the signal that the check has run.
export async function openUpdates(page: Page, baseURL: string): Promise<void> {
  await page.goto(`${baseURL}/`);
  await expect(page.getByTestId('tab-updates')).toHaveText('3');
  await page.locator('[data-testid="view-toggle"] button[data-view="updates"]').click();
  await expect(view(page)).toBeVisible();
}

export async function openEntry(page: Page, baseURL: string): Promise<void> {
  await openUpdates(page, baseURL);
  await lineOf(page, 'gitea').click();
  await expect(part(page)).toBeVisible();
}

export const top = (target: Locator) => target.evaluate((el) => el.getBoundingClientRect().top);
export const height = (target: Locator) => target.evaluate((el) => el.getBoundingClientRect().height);

export const PHONE_AND_TABLET = [
  { width: 360, height: 800 },
  { width: 390, height: 844 },
  { width: 1194, height: 834 },
];

export const overflow = (page: Page) =>
  page.evaluate(() => {
    const root = document.documentElement;
    const past = [...document.querySelectorAll('#updates-view *, #needs-dialog[open] *')].filter(
      (el) => el.getBoundingClientRect().right > root.clientWidth + 0.5,
    );
    return { page: root.scrollWidth - root.clientWidth, past: past.map((el) => el.className) };
  });

