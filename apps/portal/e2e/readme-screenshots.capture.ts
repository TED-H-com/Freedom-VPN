import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { expect, test, type Page } from '@playwright/test';

// The README and docs/screenshots show these screens. Each one is captured from
// mock mode with its test data, in Traditional Chinese, at 1440x960.
type Persona = 'admin' | 'member_active' | 'member_throttled' | 'member_pending_payment';

interface Screen {
  file: string;
  persona: Persona;
  route: string;
  ready: string;
}

// The node in the NodeDetail contract example that mock mode serves.
const NODE_ID = '93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb';

const SCREENS: Screen[] = [
  {
    file: 'admin-overview.png',
    persona: 'admin',
    route: '/admin',
    ready: 'admin-overview-page',
  },
  {
    file: 'admin-nodes.png',
    persona: 'admin',
    route: '/admin/nodes',
    ready: 'admin-nodes-list-page',
  },
  {
    file: 'admin-node-detail.png',
    persona: 'admin',
    route: `/admin/nodes/${NODE_ID}`,
    ready: 'admin-node-detail-page',
  },
  {
    file: 'admin-add-node.png',
    persona: 'admin',
    route: '/admin/nodes/new',
    ready: 'admin-add-node-page',
  },
  {
    file: 'admin-fleet-updates.png',
    persona: 'admin',
    route: '/admin/updates',
    ready: 'admin-fleet-updates-page',
  },
  {
    file: 'admin-members.png',
    persona: 'admin',
    route: '/admin/members',
    ready: 'admin-members-list-page',
  },
  {
    file: 'admin-fup-policy.png',
    persona: 'admin',
    route: '/admin/policies/fup',
    ready: 'admin-fup-policy-page',
  },
  {
    file: 'admin-dns-policy.png',
    persona: 'admin',
    route: '/admin/policies/dns',
    ready: 'admin-dns-policy-page',
  },
  {
    file: 'member-service.png',
    persona: 'member_active',
    route: '/member/service',
    ready: 'member-service-page',
  },
  {
    file: 'member-getting-started.png',
    persona: 'member_active',
    route: '/member/getting-started',
    ready: 'member-getting-started-page',
  },
  {
    file: 'member-usage-throttled.png',
    persona: 'member_throttled',
    route: '/member/usage',
    ready: 'member-usage-page',
  },
  {
    file: 'member-billing-return.png',
    persona: 'member_pending_payment',
    route: '/member/billing?checkout=return',
    ready: 'checkout-return-pending-banner',
  },
];

const committedDir = fileURLToPath(new URL('../docs/screenshots/', import.meta.url));
const outputDir = process.env.PORTAL_SCREENSHOT_DIR || committedDir;

// Mock state lives in the page, so a reload returns to the administrator. Member
// screens start on an administrator page, switch persona with the header switcher
// and wait until it has opened /member, and then move to their route inside the
// app without reloading. Starting away from /member makes the wait real: the
// switcher opens /member only after the new persona's data has loaded.
async function openScreen(page: Page, screen: Screen): Promise<void> {
  if (screen.persona === 'admin') {
    await page.goto(screen.route);
  } else {
    await page.goto('/admin');
    await expect(page.getByTestId('admin-overview-page')).toBeVisible();
    await page.getByTestId('persona-switcher').selectOption(screen.persona);
    await expect(page.getByTestId('persona-switcher')).toHaveValue(screen.persona);
    await page.waitForURL('**/member');
    await page.evaluate((route) => {
      window.history.pushState({}, '', route);
      window.dispatchEvent(new PopStateEvent('popstate'));
    }, screen.route);
  }
  await expect(page.getByTestId(screen.ready)).toBeVisible();
  await page.waitForLoadState('networkidle');
  await page.evaluate(() => document.fonts.ready);
}

test('TestREADME_ScreenshotsListMatchesTheCommittedScreens', async () => {
  const committed = (await fs.readdir(committedDir))
    .filter((name) => name.endsWith('.png'))
    .sort();
  expect(SCREENS.map((screen) => screen.file).sort()).toEqual(committed);
});

for (const screen of SCREENS) {
  test(`TestREADME_Capture_${screen.file}`, async ({ page }) => {
    await openScreen(page, screen);
    await fs.mkdir(outputDir, { recursive: true });
    await page.screenshot({ path: path.join(outputDir, screen.file) });
  });
}
