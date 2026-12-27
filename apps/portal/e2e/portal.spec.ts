import {
  MEMBER_SCREEN_BUDGET as budget,
  readMemberSnapshot,
} from './member-screen-budget.mjs';
import { memberScreenEvidenceDirectory } from './member-screen-evidence.mjs';
import { publicationGateDiagnostics } from './publication-diagnostics.mjs';
import { createHash } from 'node:crypto';
import fs from 'node:fs/promises';
import path from 'node:path';
import type { MemberSelf, NodeDetail } from '../src/api/types';
import { expect, test, type APIRequestContext, type Page } from '@playwright/test';

const BASE_URL = process.env.PORTAL_E2E_BASE_URL || 'http://127.0.0.1:4173';

interface OperationPollPayload {
  operation_id: string;
  kind: string;
  status: string;
  error?: { code?: string; message?: string } | null;
  steps?: Array<{
    name: string;
    status: string;
    error_code?: string | null;
    message?: string | null;
    observed_at?: string | null;
  }>;
}

interface OperationPollResult {
  finalOp: OperationPollPayload;
  polledStatuses: string[];
}

async function waitForOperationHeadline(
  page: Page,
  request: APIRequestContext,
  scope: 'admin' | 'member',
  expectedHeadline: string,
  expectedStatus = 'succeeded',
): Promise<OperationPollResult> {
  const banner = page.getByTestId('operation-banner');
  await expect(banner).toBeVisible();
  const opId = await banner.getAttribute('data-operation-id');
  expect(opId).toBeTruthy();

  const endpoint =
    scope === 'member'
      ? `${BASE_URL}/api/v1/member/operations/${opId}`
      : `${BASE_URL}/api/v1/admin/operations/${opId}`;
  const deadline = Date.now() + 14_000;
  let lastOp: OperationPollPayload | null = null;
  const polledStatuses: string[] = [];

  const initialDomStatus = await banner.getAttribute('data-operation-status');
  if (initialDomStatus) {
    polledStatuses.push(initialDomStatus);
    if (expectedStatus === 'succeeded' && initialDomStatus === 'failed') {
      const failRes = await request.get(endpoint);
      const failBody = failRes.ok() ? await failRes.json() : null;
      throw new Error(
        `Operation ${opId} observed failed on initial banner render: ${JSON.stringify(failBody)}`,
      );
    }
  }

  while (Date.now() < deadline) {
    const res = await request.get(endpoint);
    if (res.ok()) {
      lastOp = (await res.json()) as OperationPollPayload;
      polledStatuses.push(lastOp.status);
      const domStatus = await banner.getAttribute('data-operation-status');
      if (domStatus) {
        polledStatuses.push(domStatus);
      }
      const hasFailedStep = (lastOp.steps ?? []).some((s) => s.status === 'failed');
      if (
        expectedStatus === 'succeeded' &&
        (lastOp.status === 'failed' || domStatus === 'failed' || hasFailedStep)
      ) {
        throw new Error(
          `Operation ${opId} (${lastOp.kind}) was observed failed during polling (polledStatuses=${JSON.stringify(polledStatuses)}): ${JSON.stringify(lastOp)}`,
        );
      }
      if (lastOp.status === expectedStatus) {
        break;
      }
    }
    await page.waitForTimeout(50);
  }

  if (!lastOp || lastOp.status !== expectedStatus) {
    throw new Error(
      `Operation ${opId} (${lastOp?.kind ?? 'unknown'}) did not reach ${expectedStatus}; status=${lastOp?.status ?? 'null'} error_code=${lastOp?.error?.code ?? 'none'} error_message=${lastOp?.error?.message ?? 'none'} publication_gates=${JSON.stringify(publicationGateDiagnostics(lastOp))} steps=${JSON.stringify(lastOp?.steps ?? [])}`,
    );
  }

  await expect(page.getByTestId('operation-status-headline')).toHaveText(
    expectedHeadline,
  );
  return { finalOp: lastOp, polledStatuses };
}

test.describe('Freedom VPN Portal Live Control Plane E2E Suite (§18, AT01–AT04, AT06, AT23–AT24)', () => {
  test('TestAT02_AdminSeesConnectedDevicesWithoutRequiringExitTraffic', async ({
    page,
    request,
  }) => {
    const url = `${BASE_URL}/api/v1/admin/devices?connections_only=true`;
    const response = await request.get(url);
    expect(response.ok()).toBeTruthy();
    const { items } = (await response.json()) as {
      items: {
        device_id: string;
        member_id: string;
        last_peer_connected_at: string;
        last_traffic?: unknown;
      }[];
    };
    expect(items).toHaveLength(2);
    const idle = items.find((item) => !item.last_traffic)!;
    expect(idle.last_peer_connected_at).toMatch(/Z$/);
    await page.goto('/admin/devices');
    await page.getByTestId('admin-devices-connections-filter').selectOption('true');
    await expect(page).toHaveURL(/connections_only=true/);
    await page.reload();
    await expect(page.locator('[data-testid^="admin-device-row-"]')).toHaveCount(2);
    const row = page.getByTestId(`admin-device-row-${idle.device_id}`);
    await expect(row).toContainText(idle.member_id);
    await expect(row).toContainText('最近觀測到連線');
    await expect(row.locator('time')).toHaveAttribute('datetime', /Z$/);
    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(row).toContainText('Last observed connected');
    await expect(row).toContainText('No retained traffic record');
  });

  test('TestAT02_AdminFiltersRecordedTrafficAndOpensTheReportingExit', async ({
    page,
    request,
  }) => {
    const response = await request.get(
      `${BASE_URL}/api/v1/admin/devices?traffic_only=true`,
    );
    expect(response.ok()).toBeTruthy();
    const { items } = (await response.json()) as {
      items: {
        device_id: string;
        member_id: string;
        last_traffic: { node_id: string; interval_end: string };
      }[];
    };
    expect(items).toHaveLength(1);
    const device = items[0]!;
    await page.goto('/admin/devices');
    await page.getByTestId('admin-devices-traffic-filter').selectOption('true');
    await expect(page).toHaveURL(/traffic_only=true/);
    await expect(page.locator('[data-testid^="admin-device-row-"]')).toHaveCount(1);
    await page.reload();
    const row = page.getByTestId(`admin-device-row-${device.device_id}`);
    await expect(row).toContainText(device.member_id);
    await expect(row).toContainText(device.last_traffic.interval_end);
    await page.goto(`/admin/members/${device.member_id}`);
    await page.getByTestId('member-detail-traffic-link').click();
    await expect(page).toHaveURL(
      `/admin/devices?member_id=${device.member_id}&traffic_only=true`,
    );
    await expect(row).toContainText(device.last_traffic.interval_end);
    const refreshed = page.waitForResponse((response) => {
      const url = new URL(response.url());
      return (
        url.pathname === '/api/v1/admin/devices' &&
        url.searchParams.get('member_id') === device.member_id &&
        url.searchParams.get('traffic_only') === 'true'
      );
    });
    await page.getByTestId('refresh-device-traffic').click();
    expect((await refreshed).ok()).toBeTruthy();
    await expect(row).toContainText(device.last_traffic.interval_end);
    await row.getByText(device.last_traffic.node_id).click();
    await expect(page).toHaveURL(
      new RegExp('/admin/nodes/' + device.last_traffic.node_id + '$'),
    );
    const check = page.getByTestId('refresh-publication-checks');
    await expect(check).toBeEnabled();
    const report = page.waitForResponse(
      `**/api/v1/admin/nodes/${device.last_traffic.node_id}`,
    );
    await check.click();
    const node = (await (await report).json()) as NodeDetail;
    expect(node.exit_id).toBeTruthy();
    const name = createHash('sha256').update(node.exit_id!).digest('hex').slice(0, 24);
    await expect(page.getByTestId('node-status-app-exit-name')).toHaveText(
      'fvpn-exit-' + name,
    );
  });

  test('TestAT01_AT03_MemberJourney_SignInPendingPaymentCheckoutReturnAndWebhookActivation', async ({
    page,
    request,
  }) => {
    // 1. Provision a fresh member via real OIDC login in `pending_payment` state
    const resetRes = await request.post(`${BASE_URL}/__e2e/reset-member-journey`);
    expect(resetRes.ok()).toBeTruthy();
    const { member_id: journeyMemberId } = (await resetRes.json()) as {
      member_id: string;
    };
    expect(journeyMemberId).toBeTruthy();

    // 2. Navigate to /member/service and verify pending_payment state (no VPN access granted)
    await page.goto('/member/service');
    await expect(page.getByTestId('member-service-page')).toBeVisible();
    await expect(page.getByTestId('member-entitlement-state-badge')).toHaveAttribute(
      'data-state',
      'pending_payment',
    );
    await expect(page.getByTestId('member-state-reason')).toHaveText(
      '尚未確認付款，服務尚未開通。',
    );

    // Verify no exits are available while pending_payment
    await page.goto('/member/exits');
    await expect(page.getByTestId('member-exits-page')).toBeVisible();
    await expect(page.locator('[data-testid^="member-exit-row-"]')).toHaveCount(0);

    // 3. Navigate to /member/billing and start synchronous checkout hand-off (201 checkout_url, D-031)
    await page.goto('/member/billing');
    await expect(page.getByTestId('member-billing-page')).toBeVisible();
    await expect(page.getByTestId('no-card-collection-notice')).toBeVisible();
    await expect(page.getByTestId('billing-entitlement-state')).toHaveAttribute(
      'data-state',
      'pending_payment',
    );
    await expect(page.getByTestId('billing-entitlement-state')).toHaveText('待付款');

    // MEM01: the page offers the operator's own plan as /member/me lists it, and
    // the checkout goes through with that plan_id and a listed return URL.
    const plan = page.getByTestId('billing-plan-standard-monthly');
    await expect(plan).toContainText('標準月費方案');
    await expect(plan).toContainText('可加入的裝置：3 台');
    await expect(page.getByTestId('billing-plan-price-standard-monthly')).toContainText(
      '每月',
    );
    await expect(page.getByTestId('billing-plan-price-standard-monthly')).toContainText(
      '199.00',
    );

    await page.getByTestId('start-hosted-checkout-btn').click();
    await expect(page.getByTestId('hosted-redirect-banner')).toBeVisible();
    await expect(page.getByTestId('hosted-redirect-url')).toContainText(
      'https://checkout.stripe.example.invalid/pay/cs_test_',
    );

    // 4. Simulate browser return from hosted checkout BEFORE webhook confirmation (AT03)
    await page.goto('/member/billing?checkout=return');
    await expect(page.getByTestId('billing-return-pending-badge')).toBeVisible();
    await expect(page.getByTestId('billing-return-pending-badge')).toContainText(
      '確認中',
    );
    await expect(page.getByTestId('checkout-return-pending-banner')).toBeVisible();
    // Entitlement MUST remain pending_payment until signed webhook is verified (AT03)
    await expect(page.getByTestId('billing-entitlement-state')).toHaveAttribute(
      'data-state',
      'pending_payment',
    );
    await expect(page.getByTestId('billing-entitlement-state')).toHaveText('開通中');

    await page.goto('/member/service');
    await expect(page.getByTestId('member-entitlement-state-badge')).toHaveAttribute(
      'data-state',
      'pending_payment',
    );
    await expect(page.getByTestId('member-entitlement-state-badge')).toHaveText('開通中');

    // 5. Deliver signed Stripe webhook (`POST /api/v1/webhooks/stripe`) and let `fvpn-worker` reconcile (AT01)
    const whRes = await request.post(`${BASE_URL}/__e2e/stripe-webhook`, {
      data: {},
    });
    expect(whRes.status()).toBe(202);

    // 6. Reload /member/service and /member/exits to verify entitlement is now active with available exit
    await page.goto('/member/service');
    await expect(page.getByTestId('member-entitlement-state-badge')).toHaveAttribute(
      'data-state',
      'active',
    );
    await expect(page.getByTestId('member-state-reason')).toHaveText(
      '您的服務資格有效。',
    );

    await page.goto('/member/exits');
    await expect(page.getByTestId('member-exits-page')).toBeVisible();
    await expect(page.locator('[data-testid^="member-exit-row-"]').first()).toBeVisible();
    await expect(page.locator('[data-testid^="member-exit-row-"]')).not.toHaveCount(0);
    await expect(page.getByTestId('member-exits-table')).toContainText('tw-tpe');

    // MEM01: setup shows the NetBird management address control derives from
    // netbird_url, and web protection names the configured contact address.
    await page.goto('/member/getting-started');
    await expect(page.getByTestId('management-url-code')).toHaveText(
      /^https:\/\/127\.0\.0\.1:\d+$/,
    );
    const check = page.getByTestId('setup-check');
    await expect(check).toContainText('有效');
    await expect(check.getByTestId('setup-usage')).toContainText('本月所有裝置合計');
    await expect(check.getByTestId('exit-names-link')).toHaveAttribute(
      'href',
      '/member/exits',
    );
    // Recheck the current account's data against control, without changing the route.
    const refreshed = page.waitForResponse(
      (res) =>
        new URL(res.url()).pathname === '/api/v1/member/usage' &&
        res.request().method() === 'GET',
    );
    await check.getByTestId('setup-refresh').click();
    expect((await refreshed).status()).toBe(200);
    await expect(check.getByTestId('setup-refresh')).toBeEnabled();
    await page.goto('/member/dns-protection');
    await expect(page.getByTestId('dns-false-positive-body')).toContainText(
      'support@example.invalid',
    );

    // 7. Verify billing portal session hand-off on /member/billing
    await page.goto('/member/billing');
    await expect(page.getByTestId('billing-entitlement-state')).toHaveAttribute(
      'data-state',
      'active',
    );
    await expect(page.getByTestId('billing-entitlement-state')).toHaveText('有效');
    await page.getByTestId('open-billing-portal-btn').click();
    await expect(page.getByTestId('hosted-redirect-banner')).toBeVisible();
    await expect(page.getByTestId('hosted-redirect-url')).toContainText(
      'https://billing.stripe.example.invalid/p/session/bps_test_',
    );
  });

  test('TestAT02_AT04_MemberDevicesLimitRevokeAndAdminSuspensionGrace', async ({
    page,
    request,
  }) => {
    try {
      // 1. Seed 3 authorized devices on the active journey member so device count is 3 / 3 (AT02)
      const seedRes = await request.post(`${BASE_URL}/__e2e/seed-member-devices`);
      expect(seedRes.ok()).toBeTruthy();
      const { device_ids: seededDeviceIds } = (await seedRes.json()) as {
        device_ids: string[];
      };
      expect(seededDeviceIds).toHaveLength(3);

      const meRes = await request.get(`${BASE_URL}/api/v1/member/me`);
      const meJson = (await meRes.json()) as { member_id: string };
      const activeMemberId = meJson.member_id;

      // 2. Navigate to /member/devices and verify 3 / 3 quota, limit warning banner, and Device ID column label (DOC12)
      await page.goto('/member/devices');
      await expect(page.getByTestId('member-devices-page')).toBeVisible();
      await expect(page.getByTestId('member-devices-table')).toContainText(
        '裝置識別碼（Device ID）',
      );
      await expect(page.getByTestId('device-quota-badge')).toContainText('3 / 3');
      await expect(page.getByTestId('device-limit-warning')).toBeVisible();

      // 3. Revoke the first device (202 Accepted operation -> succeeded, never observed failed at concurrency 4) and verify count drops to 2 / 3 (AT02)
      const firstDeviceId = seededDeviceIds[0];
      await page.getByTestId(`revoke-own-device-${firstDeviceId}`).click();
      await page.getByTestId('member-device-revoke-confirm').click();

      const revokePoll = await waitForOperationHeadline(
        page,
        request,
        'member',
        '已完成，變更已生效。',
      );
      expect(revokePoll.polledStatuses.length).toBeGreaterThan(0);
      expect(revokePoll.polledStatuses).not.toContain('failed');
      expect(revokePoll.finalOp.status).toBe('succeeded');
      expect(revokePoll.finalOp.steps?.map((s) => s.status)).not.toContain('failed');
      await expect(page.getByTestId('device-quota-badge')).toContainText('2 / 3');
      await expect(page.getByTestId(`device-status-${firstDeviceId}`)).toHaveAttribute(
        'data-status',
        'revoked',
      );

      // 4. Switch to Admin view (/admin/members/{id}) and suspend the member with If-Match (AT04; never observed failed at concurrency 4)
      await page.goto(`/admin/members/${activeMemberId}`);
      await expect(page.getByTestId('admin-member-detail-page')).toBeVisible();
      await page
        .locator('#suspend-reason-input')
        .fill('AT04 E2E compliance suspension check');
      await page.getByTestId('suspend-member-btn').click();

      const suspendPoll = await waitForOperationHeadline(
        page,
        request,
        'admin',
        '已套用（已取得實際觀測確認）',
      );
      expect(suspendPoll.polledStatuses.length).toBeGreaterThan(0);
      expect(suspendPoll.polledStatuses).not.toContain('failed');
      expect(suspendPoll.finalOp.status).toBe('succeeded');
      expect(suspendPoll.finalOp.steps?.map((s) => s.status)).not.toContain('failed');
      await expect(page.getByTestId('member-detail-entitlement-badge')).toHaveText(
        '停權',
      );
      await expect(page.getByTestId('member-detail-entitlement-badge')).toHaveAttribute(
        'data-state',
        'suspended',
      );

      // 5. Issue a finite entitlement grant on the member and verify 202 operation banner and grant row
      await page.locator('#grant-reason').fill('AT04 E2E grant while suspended');
      await page.getByTestId('create-grant-btn').click();
      await expect(page.getByTestId('operation-banner')).toBeVisible();
      await expect(page.getByTestId('operation-status-headline')).toBeVisible();
      const grantRows = page.locator('[data-testid^="admin-grant-row-"]');
      await expect(grantRows.first()).toBeVisible();
      await expect(grantRows).not.toHaveCount(0);
      await expect(grantRows.first()).toContainText('AT04 E2E grant while suspended');

      // 6. Restore default seeded active member and verify /member/usage decimal precision (> 2^53) & watermark
      const restoreRes = await request.post(`${BASE_URL}/__e2e/restore-default-member`);
      expect(restoreRes.ok()).toBeTruthy();

      await page.goto('/member/usage');
      await expect(page.getByTestId('member-usage-page')).toBeVisible();
      await expect(page.getByTestId('usage-total-card')).toContainText(
        '18,014,398,509,481,988',
      );
      await expect(page.getByTestId('usage-as-of-badge')).toContainText(/Z\)/);
      await expect(page.getByTestId('honest-metering-banner')).toBeVisible();
      await expect(page.getByTestId('usage-gap-warning-banner')).toBeVisible();
    } finally {
      const restoreRes = await request.post(`${BASE_URL}/__e2e/restore-default-member`);
      expect(restoreRes.ok()).toBeTruthy();
    }
  });

  test('TestSEC01_PortalPagesLoadUnderTheFrontsBrowserProtections', async ({ page }) => {
    // dev-stack serves portal files with nginx/portal-headers.conf, the lines the
    // production front adds. A page that needed anything the policy refuses would
    // log a refusal here.
    const refused: string[] = [];
    page.on('console', (message) => {
      if (/Content Security Policy/i.test(message.text())) refused.push(message.text());
    });
    await page.addInitScript(() => {
      const seen: string[] = [];
      Object.defineProperty(window, '__fvpnRefused', { value: seen });
      document.addEventListener('securitypolicyviolation', (event) => {
        seen.push(`${event.violatedDirective} ${event.blockedURI}`);
      });
    });
    const refusedInPage = () =>
      page.evaluate(
        () => (window as unknown as { __fvpnRefused?: string[] }).__fvpnRefused ?? [],
      );

    for (const [route, pageTestId] of [
      ['/member/service', 'member-service-page'],
      ['/admin/nodes', 'admin-nodes-list-page'],
      ['/admin/audit', 'admin-audit-page'],
    ]) {
      const response = await page.goto(route);
      const headers = response?.headers() ?? {};
      expect(headers['content-security-policy']).toContain("frame-ancestors 'none'");
      expect(headers['content-security-policy']).toContain("script-src 'self'");
      expect(headers['x-frame-options']).toBe('DENY');
      expect(headers['x-content-type-options']).toBe('nosniff');
      expect(headers['referrer-policy']).toBe('no-referrer');
      await expect(page.getByTestId(pageTestId)).toBeVisible();
      expect(await refusedInPage(), `${route} needed nothing the policy refuses`).toEqual(
        [],
      );
    }
    expect(refused).toEqual([]);
  });

  test('TestPortalFront_UpgradedPortalIsFetchedAgainAndOldFilesFailPlainly', async ({
    request,
  }) => {
    // dev-stack answers portal paths the way nginx/portal-site.conf does. The
    // page is asked for again on every visit, so a browser picks up a new
    // release's file names, and each named built file may be kept.
    const front = await request.get(`${BASE_URL}/`);
    expect(front.status()).toBe(200);
    expect(front.headers()['content-type']).toContain('text/html');
    expect(front.headers()['cache-control']).toBe('no-cache');
    const built = [
      ...(await front.text()).matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g),
    ].map((match) => match[1]);
    expect(built.length, 'the built page loads its script from /assets/').toBeGreaterThan(
      0,
    );
    for (const file of built) {
      const response = await request.get(`${BASE_URL}${file}`);
      expect(response.status(), file).toBe(200);
      expect(response.headers()['cache-control'], file).toBe(
        'public, max-age=31536000, immutable',
      );
    }

    // A page left open from an older release asks for a file that is gone. It
    // gets an error, never the page as a script, and the error is not kept.
    const gone = await request.get(`${BASE_URL}/assets/index-from-an-older-release.js`);
    expect(gone.status()).toBe(404);
    expect(gone.headers()['content-type'] ?? '').not.toContain('text/html');
    expect(gone.headers()['cache-control']).toBeUndefined();
    expect(gone.headers()['x-frame-options']).toBe('DENY');
  });

  test('TestSEC01_ProductionBuildShipsNoMockServiceWorker', async ({ request }) => {
    // The stack serves the production build. Only the dev server registers the
    // mock service worker, so the build leaves it out and its address is just
    // another page address that gets the portal page.
    const response = await request.get(`${BASE_URL}/mockServiceWorker.js`);
    expect(response.status()).toBe(200);
    expect(response.headers()['content-type']).toContain('text/html');
    expect(await response.text()).not.toContain('Mock Service Worker');
  });

  test('TestPortalFront_PortalWithoutScriptsSaysToTurnThemOn', async ({ browser }) => {
    // With scripts off the portal cannot build its screens, so the page itself
    // says what is needed instead of staying empty.
    const context = await browser.newContext({ javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await page.goto(`${BASE_URL}/member/billing`);
      const chinese = page.locator('noscript p[lang="zh-TW"]');
      const english = page.locator('noscript p[lang="en"]');
      await expect(chinese).toBeVisible();
      await expect(chinese).toHaveText(
        '本網站需要瀏覽器開啟 JavaScript 才能使用。請開啟後重新整理此頁面。',
      );
      await expect(english).toBeVisible();
      await expect(english).toHaveText(
        'This portal needs JavaScript. Turn it on in your browser, then reload this page.',
      );
    } finally {
      await context.close();
    }
  });

  test('TestOperator_NodePatchAnd412PreconditionConflict', async ({ page, request }) => {
    const holdRes = await request.post(`${BASE_URL}/__e2e/hold-node-observations`, {
      data: { hold: true },
    });
    expect(holdRes.ok()).toBeTruthy();

    try {
      // 1. Navigate to /admin/nodes and open the primary Taipei node
      await page.goto('/admin/nodes');
      await expect(page.getByTestId('admin-nodes-list-page')).toBeVisible();

      const nodesRes = await request.get(`${BASE_URL}/api/v1/admin/nodes?role=admin`);
      const nodesData = (await nodesRes.json()) as {
        items: Array<{ node_id: string; name: string }>;
      };
      const tpeNode =
        nodesData.items.find((n) => n.name === 'tw-tpe-01') || nodesData.items[0];
      expect(tpeNode).toBeTruthy();

      await page.goto(`/admin/nodes/${tpeNode.node_id}`);
      await expect(page.getByTestId('admin-node-detail-page')).toBeVisible();

      // 2. Verify desired vs observed state separation
      await expect(page.getByTestId('desired-vs-observed-section')).toBeVisible();
      await expect(page.getByTestId('desired-publication')).toBeVisible();
      await expect(page.getByTestId('observed-publication')).toBeVisible();
      await expect(page.getByTestId('desired-config-gen')).toBeVisible();
      await expect(page.getByTestId('observed-config-gen')).toBeVisible();

      // 3. Perform a valid PATCH with If-Match and wait for the post-save GET refetch to settle before bumping
      await expect(page.locator('#edit-node-name')).toHaveValue('tw-tpe-01');
      await page.locator('#edit-node-notes').fill('Updated note via E2E step 1');
      const patch200Promise = page.waitForResponse(
        (res) =>
          new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
          res.request().method() === 'PATCH',
      );
      const postPatchGetPromise = page.waitForResponse(
        (res) =>
          new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
          res.request().method() === 'GET',
      );
      await page.getByTestId('save-node-patch-btn').click();
      const patch200Res = await patch200Promise;
      expect([200, 202]).toContain(patch200Res.status());
      const postPatchGetRes = await postPatchGetPromise;
      expect(postPatchGetRes.status()).toBe(200);
      const postPatchNode = (await postPatchGetRes.json()) as {
        resource_version: string;
      };
      await expect(page.getByTestId('node-saved-banner')).toBeVisible();
      await expect(page.getByTestId('node-detail-meta')).toContainText(
        `版本："${postPatchNode.resource_version}"`,
      );

      // 4. Bump node resource_version concurrently on the backend while browser holds stale ETag
      const bumpRes = await request.post(`${BASE_URL}/__e2e/bump-node-version`, {
        data: { node_id: tpeNode.node_id },
      });
      expect(bumpRes.ok()).toBeTruthy();

      // 5. Submit PATCH with stale ETag -> expect 412 RESOURCE_VERSION_CONFLICT and ConflictDialog
      await page.locator('#edit-node-notes').fill('Stale write attempt');
      const patch412Promise = page.waitForResponse(
        (res) =>
          new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
          res.request().method() === 'PATCH',
      );
      await page.getByTestId('save-node-patch-btn').click();
      const patch412Res = await patch412Promise;
      expect(patch412Res.status()).toBe(412);

      await expect(page.getByTestId('conflict-dialog')).toBeVisible();

      // 6. Click reload in ConflictDialog -> verify latest version & concurrent notes load cleanly
      const reloadGetPromise = page.waitForResponse(
        (res) =>
          new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
          res.request().method() === 'GET',
      );
      await page.getByTestId('conflict-reload-btn').click();
      const reloadGetRes = await reloadGetPromise;
      expect(reloadGetRes.status()).toBe(200);
      await expect(page.getByTestId('conflict-dialog')).toHaveCount(0);
      await expect(page.locator('#edit-node-notes')).toHaveValue(
        'Concurrent operator edit',
      );
    } finally {
      await request.post(`${BASE_URL}/__e2e/hold-node-observations`, {
        data: { hold: false },
      });
    }
  });

  test('TestAT06_AT07_EnrollmentTokenSingleDisplayNoStorageLeakAndRevoke', async ({
    page,
  }) => {
    // 1. Navigate to /admin/nodes/new and issue a one-time enrollment token
    await page.goto('/admin/nodes/new');
    await expect(page.getByTestId('admin-add-node-page')).toBeVisible();

    await page.getByTestId('enr-delivery-select').selectOption('preinstalled');
    await page.locator('#enr-name').fill('tw-khh-01');
    await page.locator('#enr-region').fill('tw-khh');
    await page.locator('#enr-notes').fill('Kaohsiung preinstalled appliance');
    await page.getByTestId('create-enrollment-submit-btn').click();

    // 2. Verify token is displayed once in the creation response banner
    await expect(page.getByTestId('one-time-enrollment-banner')).toBeVisible();
    await expect(page.getByTestId('one-time-token-value')).toBeVisible();
    await expect(page.getByTestId('one-time-token-value')).toHaveText(/\S{17,}/);
    const rawSecretToken = (
      await page.getByTestId('one-time-token-value').textContent()
    )?.trim();
    expect(rawSecretToken).toBeTruthy();
    expect(rawSecretToken!.length).toBeGreaterThan(16);

    // 3. Verify token is NEVER persisted in localStorage, sessionStorage, cookies, or URL (SEC01, ENR02)
    const storageDump = await page.evaluate(() => ({
      local: JSON.stringify(window.localStorage),
      session: JSON.stringify(window.sessionStorage),
      cookie: document.cookie,
      href: window.location.href,
    }));
    expect(storageDump.local).not.toContain(rawSecretToken!);
    expect(storageDump.session).not.toContain(rawSecretToken!);
    expect(storageDump.cookie).not.toContain(rawSecretToken!);
    expect(storageDump.href).not.toContain(rawSecretToken!);

    // 4. Navigate to /admin/enrollments/{id} and verify secret_available=false (never re-displayed)
    await page.getByTestId('navigate-enrollment-status-link').click();
    await expect(page).toHaveURL(/\/admin\/enrollments\//);
    await expect(page.getByTestId('admin-enrollment-detail-page')).toBeVisible();
    await expect(page.getByTestId('enrollment-secret-gone-notice')).toBeVisible();
    await expect(page.getByTestId('secret-available-flag')).toHaveText('否');
    await expect(page.getByTestId('one-time-enrollment-banner')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(rawSecretToken!);

    // 5. Revoke the unused enrollment token
    await page.getByTestId('revoke-enrollment-btn').click();
    await page.getByTestId('enrollment-revoke-reason').fill('Install was cancelled');
    await page.getByTestId('enrollment-revoke-confirm').click();
    await expect(page.getByTestId('enrollment-state-badge')).toContainText('已撤銷');
    await expect(page.getByTestId('enrollment-state-badge')).toHaveAttribute(
      'data-state',
      'revoked',
    );
  });

  test('TestAT23_AT24_UpdateBatchProgressNeedsAttentionAndUnconfirmed', async ({
    page,
    request,
  }) => {
    const nodesRes = await request.get(`${BASE_URL}/api/v1/admin/nodes`);
    const nodesJson = (await nodesRes.json()) as {
      items: Array<{
        node_id: string;
        name?: string | null;
        update?: { batch_id?: string | null } | null;
      }>;
    };
    const enrolledNode =
      nodesJson.items.find((n) => n.name === 'tw-tpe-01-updated') ??
      nodesJson.items.find((n) => n.name === 'tw-tpe-01') ??
      nodesJson.items[0];
    const secondaryNode =
      nodesJson.items.find((n) => n.name === 'jp-tyo-01') ??
      nodesJson.items.find((n) => n.node_id !== enrolledNode!.node_id);
    const rollbackNode = nodesJson.items.find((n) => n.name === 'tw-tpe-02');
    expect(secondaryNode).toBeTruthy();
    expect(rollbackNode).toBeTruthy();
    const enrolledNodeId = enrolledNode!.node_id;
    const secondaryNodeId = secondaryNode!.node_id;
    const rollbackNodeId = rollbackNode!.node_id;
    const activeBatchId = enrolledNode?.update?.batch_id;
    expect(activeBatchId).toBeTruthy();

    // 1. Navigate to /admin/updates (auto-discovers active batch from real update-batch API)
    await page.goto(`/admin/updates?batch_id=${activeBatchId}`);
    await expect(page.getByTestId('admin-fleet-updates-page')).toBeVisible();
    await expect(page.getByTestId('update-batch-progress-card')).toBeVisible();

    // 2. Verify 12-bucket target accounting and verified success count from the real batch
    await expect(page.getByTestId('bucket-sum-check')).toContainText('3 / 3');
    await expect(page.getByTestId('verified-success-summary')).toContainText('1');
    await expect(page.getByTestId('bucket-succeeded')).toContainText('1');
    await expect(page.getByTestId('bucket-rolled_back')).toContainText('1');
    await expect(page.getByTestId('bucket-waiting_online')).toContainText('1');

    // 3. Verify per-target `unconfirmed` and D-048 `policy_generation` / `policy_refs` evidence on target rows
    await expect(page.getByTestId(`target-unconfirmed-${secondaryNodeId}`)).toBeVisible();
    await expect(page.getByTestId(`target-policy-gen-${enrolledNodeId}`)).toContainText(
      /[1-9][0-9]*/,
    );
    await expect(page.getByTestId(`target-policy-refs-${enrolledNodeId}`)).toContainText(
      '0195f100-0000-7000-8000-000000000401',
    );
    await expect(page.getByTestId(`target-policy-gen-${secondaryNodeId}`)).toContainText(
      '尚未回報',
    );
    await expect(page.getByTestId(`target-policy-refs-${secondaryNodeId}`)).toContainText(
      '尚未回報',
    );

    // 4. Verify Target Detail panel (D-048, D-062, API 1.3.0) for confirmed live target, rolled-back target, and offline target
    await page.getByTestId(`inspect-target-${enrolledNodeId}`).click();
    await expect(page.getByTestId('batch-target-detail-panel')).toBeVisible();
    await expect(page.getByTestId('target-detail-node-id')).toContainText(enrolledNodeId);
    await expect(page.getByTestId('target-detail-policy-gen')).toContainText(
      /[1-9][0-9]*/,
    );
    await expect(page.getByTestId('target-detail-policy-refs')).toContainText(
      '0195f100-0000-7000-8000-000000000401',
    );

    // Inspect rolled-back target (modeled on internal/fleetupdate/testdata/at26-direct-rollback.json)
    await page.getByTestId(`inspect-target-${rollbackNodeId}`).click();
    await expect(page.getByTestId('target-detail-node-id')).toContainText(rollbackNodeId);
    await expect(page.getByTestId('target-detail-state')).toHaveText('已自動退回');
    await expect(page.getByTestId('target-detail-rollback-health-section')).toBeVisible();
    // The live seed checks the rollback IDs. The panel names both versions.
    await expect(page.getByTestId('target-detail-restored-release-id')).toHaveText(
      '1.0.0',
    );
    await expect(page.getByTestId('target-detail-previous-release-id')).toHaveText(
      '1.1.0',
    );
    for (const checkKey of [
      'processes',
      'identity_and_state',
      'internet_only',
      'dns_policy',
      'tunnel_probe',
    ]) {
      // 通過 is "passed" and 未通過 is "failed".
      await expect(
        page
          .getByTestId(`restored-health-check-${checkKey}`)
          .getByText('通過', { exact: true }),
      ).toBeVisible();
    }
    for (const checkKey of [
      'processes',
      'identity_and_state',
      'internet_only',
      'dns_policy',
    ]) {
      await expect(
        page
          .getByTestId(`candidate-health-check-${checkKey}`)
          .getByText('通過', { exact: true }),
      ).toBeVisible();
    }
    await expect(
      page
        .getByTestId('candidate-health-check-tunnel_probe')
        .getByText('未通過', { exact: true }),
    ).toBeVisible();

    // Inspect target with no current receipt (waiting_online) -> explicit "no evidence" state rather than blanks
    await page.getByTestId(`inspect-target-${secondaryNodeId}`).click();
    await expect(page.getByTestId('target-detail-node-id')).toContainText(
      secondaryNodeId,
    );
    await expect(page.getByTestId('target-detail-policy-gen')).toContainText('尚未回報');
    await expect(page.getByTestId('target-detail-policy-refs')).toContainText('尚未回報');
    await expect(page.getByTestId('target-detail-no-receipt-evidence')).toBeVisible();
    await expect(page.getByTestId('target-detail-previous-release-id')).toContainText(
      '尚未回報',
    );
    await expect(page.getByTestId('target-detail-restored-health-null')).toContainText(
      '尚未回報',
    );
    await expect(page.getByTestId('target-detail-candidate-health-null')).toContainText(
      '尚未回報',
    );

    // 5. Verify locale switching (zh-TW <-> en) on target rows and target detail panel
    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(page.getByTestId(`target-unconfirmed-${secondaryNodeId}`)).toContainText(
      'Unconfirmed',
    );
    await expect(page.getByTestId(`target-policy-gen-${secondaryNodeId}`)).toContainText(
      'Not yet reported',
    );
    await expect(page.getByTestId('target-detail-policy-gen')).toContainText(
      'Not yet reported',
    );
    await expect(page.getByTestId('target-detail-policy-refs')).toContainText(
      'Not yet reported',
    );
    await expect(page.getByTestId('target-detail-no-receipt-evidence')).toContainText(
      'This node has not reported an update result or health check in this batch yet',
    );
    await expect(page.getByTestId('target-detail-previous-release-id')).toContainText(
      'Not yet reported',
    );
    await expect(page.getByTestId('target-detail-restored-health-null')).toContainText(
      'Not yet reported',
    );
    await expect(page.getByTestId('target-detail-candidate-health-null')).toContainText(
      'Not yet reported',
    );
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // 6. Navigate to the node detail view and verify update-target policy evidence (D-048)
    await page.goto(`/admin/nodes/${enrolledNodeId}`);
    await expect(page.getByTestId('node-update-target-evidence-section')).toBeVisible();
    await expect(page.getByTestId('node-detail-target-policy-gen')).toContainText(
      /[1-9][0-9]*/,
    );
    await expect(page.getByTestId('node-detail-target-policy-refs')).toContainText(
      '0195f100-0000-7000-8000-000000000401',
    );
  });

  test('TestD057_D058_GroupsAdminNodeAttachmentCheckDetailAndThreatFeedStatus', async ({
    page,
    request,
  }) => {
    // 1. Member groups admin (/admin/groups, D-057) in zh-TW and en
    await page.goto('/admin/groups');
    await expect(page.getByTestId('admin-groups-page')).toBeVisible();
    await expect(page.getByTestId('groups-table')).toContainText('standard-exits');
    await expect(page.getByTestId('groups-table')).toContainText('default-members');

    // 422 validation detail on invalid group code and whitespace name
    await page.locator('#group-code-input').fill('INVALID_UPPER');
    await page.locator('#group-name-input').fill('Invalid Group');
    await page.getByTestId('group-create-submit-btn').click();
    await expect(page.getByTestId('group-validation-detail')).toBeVisible();
    await expect(page.getByTestId('group-code-field-error')).toBeVisible();

    await page.locator('#group-code-input').fill('valid-code');
    await page.locator('#group-name-input').fill('   ');
    await page.getByTestId('group-create-submit-btn').click();
    await expect(page.getByTestId('group-validation-detail')).toContainText('名稱：');
    await expect(page.getByTestId('group-name-field-error')).toBeVisible();

    // 409 duplicate code/name conflict surfaced as field error in zh-TW and en
    await page.locator('#group-code-input').fill('standard-exits');
    await page.locator('#group-name-input').fill('Duplicate Exit Group');
    await page.getByTestId('group-create-submit-btn').click();
    await expect(page.getByTestId('group-conflict-field-error')).toBeVisible();
    await expect(page.getByTestId('group-conflict-field-error')).toContainText(
      '群組代碼或名稱已存在',
    );
    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(page.getByTestId('group-conflict-field-error')).toContainText(
      'That group code or name already exists',
    );
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // Create a new member group via POST /api/v1/admin/groups
    await page.locator('#group-code-input').fill('asia-premium');
    await page.locator('#group-name-input').fill('Asia Premium Exits');
    await page.getByTestId('group-create-submit-btn').click();
    await expect(page.getByTestId('group-row-asia-premium')).toContainText(
      'Asia Premium Exits',
    );

    // Fetch groups and nodes for cross-checking IDs
    const groupsRes = await request.get(`${BASE_URL}/api/v1/admin/groups`);
    const groupsJson = (await groupsRes.json()) as {
      items: Array<{ group_id: string; code: string; name: string }>;
    };
    const standardExitsGroup = groupsJson.items.find((g) => g.code === 'standard-exits');
    const asiaPremiumGroup = groupsJson.items.find((g) => g.code === 'asia-premium');
    expect(standardExitsGroup).toBeTruthy();
    expect(asiaPremiumGroup).toBeTruthy();

    const nodesRes = await request.get(`${BASE_URL}/api/v1/admin/nodes`);
    const nodesJson = (await nodesRes.json()) as {
      items: Array<{ node_id: string; name?: string | null }>;
    };
    const tpeNode =
      nodesJson.items.find((n) => n.name === 'tw-tpe-01') ?? nodesJson.items[0];
    const tyoNode = nodesJson.items.find((n) => n.name === 'jp-tyo-01');
    expect(tpeNode).toBeTruthy();
    expect(tyoNode).toBeTruthy();

    // 2. Node detail attached groups, PUT /publication with group_ids + 412 conflict, and NodeCheck.detail (D-057, D-058)
    await page.goto(`/admin/nodes/${tpeNode.node_id}`);
    await expect(page.getByTestId('admin-node-detail-page')).toBeVisible();
    await expect(page.getByTestId('node-attached-groups')).toContainText(
      'standard-exits (Standard Exit Group)',
    );

    // Verify NodeCheck.detail (D-058), DnsPolicyEvidence (D-056), IdentityConflict (D-072), and AT09-style provisional window (D-067/D-071) in zh-TW and en
    await expect(page.getByTestId('node-identity-conflict-section')).toBeVisible();
    await expect(page.getByTestId('node-identity-conflict-none')).toContainText(
      '沒有身分對應衝突',
    );
    await expect(page.getByTestId('node-identity-conflict-frozen-badge')).toHaveCount(0);

    await expect(page.getByTestId('node-checks-table')).toBeVisible();
    const provisionalBannerCountZh = await page
      .getByTestId('node-provisional-lease-waiting-banner')
      .count();
    if (provisionalBannerCountZh > 0) {
      await expect(page.getByTestId('node-provisional-lease-waiting-copy')).toContainText(
        '等待會員授權；節點會自動續租（最長 60 秒）',
      );
    } else {
      await expect(page.getByTestId('node-check-status-internet_only')).toHaveText(
        '通過',
      );
      await expect(page.getByTestId('node-check-status-internet_only')).toHaveAttribute(
        'data-status',
        'passed',
      );
    }
    await expect(page.getByTestId('node-lease-expired-failure-banner')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(
      '節點的服務租約已過期，已停止轉送會員流量。',
    );

    await expect(page.getByTestId('node-check-detail-internet_only')).toContainText(
      'inet fvpn table verified; RFC1918 egress blocked',
    );
    await expect(page.getByTestId('node-check-detail-meter_path')).toContainText(
      'forward_admission_v1 counters active on wg-nb0',
    );
    await expect(page.getByTestId('node-check-detail-tunnel_probe')).toContainText(
      'NetBird WireGuard peer handshake verified',
    );
    await expect(page.getByTestId('node-dns-policy-evidence-section')).toBeVisible();
    await expect(page.getByTestId('node-dns-evidence-disclaimer')).toContainText(
      '這些數值由節點回報，控制台不會把它們當作政策已套用的證明。',
    );
    await expect(page.getByTestId('node-dns-evidence-outcome')).toHaveText('已套用');
    await expect(page.getByTestId('node-dns-evidence-outcome')).toHaveAttribute(
      'data-outcome',
      'applied',
    );
    // D093-10: the seeded profile references no feeds; do not invent a row/count.
    await expect(page.getByTestId(/^node-dns-evidence-feed-/)).toHaveCount(0);

    // 412 conflict handling on PUT /publication with stale ETag
    const preBumpGetRes = await request.get(
      `${BASE_URL}/api/v1/admin/nodes/${tpeNode.node_id}`,
    );
    expect(preBumpGetRes.status()).toBe(200);
    const preBumpNode = (await preBumpGetRes.json()) as NodeDetail;
    expect(preBumpNode.dns_policy_evidence?.feeds).toEqual([]);
    const dnsEvidence = preBumpNode.dns_policy_evidence!;
    expect(dnsEvidence.content_sha256).toMatch(/^[0-9a-f]{64}$/);
    await expect(page.getByTestId('node-dns-evidence-document-id')).toHaveText(
      dnsEvidence.document_id,
    );
    await expect(page.getByTestId('node-dns-evidence-content-sha256')).toHaveText(
      dnsEvidence.content_sha256,
    );
    await expect(page.getByTestId('node-dns-evidence-generation')).toHaveText(
      dnsEvidence.generation,
    );
    await expect(page.getByTestId('node-detail-meta')).toContainText(
      `版本："${preBumpNode.resource_version}"`,
    );

    const bumpRes = await request.post(`${BASE_URL}/__e2e/bump-node-version`, {
      data: { node_id: tpeNode.node_id },
    });
    expect(bumpRes.ok()).toBeTruthy();
    const bumpedBody = (await bumpRes.json()) as { resource_version: string };
    await page.getByTestId('pub-group-checkbox-asia-premium').check();
    const pub412Promise = page.waitForResponse(
      (res) =>
        res.url().includes(`/api/v1/admin/nodes/${tpeNode.node_id}/publication`) &&
        res.request().method() === 'PUT',
    );
    await page.getByTestId('node-publication-reason').fill('New exit group for Asia');
    await page.getByTestId('publish-node-btn').click();
    const pub412Res = await pub412Promise;
    expect(pub412Res.status()).toBe(412);
    await expect(page.getByTestId('conflict-dialog')).toBeVisible();
    const pubReloadGetPromise = page.waitForResponse(
      (res) =>
        new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('conflict-reload-btn').click();
    const pubReloadGetRes = await pubReloadGetPromise;
    expect(pubReloadGetRes.status()).toBe(200);
    await expect(page.getByTestId('conflict-dialog')).toHaveCount(0);
    await expect(page.getByTestId('node-detail-meta')).toContainText(
      `版本："${bumpedBody.resource_version}"`,
    );
    await expect(page.getByTestId('pub-group-checkbox-asia-premium')).not.toBeChecked();

    // Replace exit group attachment set together with publication intent via PUT /publication
    await page.getByTestId('pub-group-checkbox-asia-premium').check();
    await expect(page.getByTestId('pub-group-checkbox-asia-premium')).toBeChecked();
    const pub202GetPromise = page.waitForResponse(
      (res) =>
        new URL(res.url()).pathname === `/api/v1/admin/nodes/${tpeNode.node_id}` &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('node-publication-reason').fill('New exit group for Asia');
    await page.getByTestId('publish-node-btn').click();
    const pub202GetRes = await pub202GetPromise;
    expect(pub202GetRes.status()).toBe(200);
    await waitForOperationHeadline(
      page,
      request,
      'admin',
      '已套用（已取得實際觀測確認）',
    );
    await expect(page.getByTestId('node-attached-groups')).toContainText(
      'asia-premium (Asia Premium Exits)',
    );
    await expect(page.getByTestId('node-attached-groups')).toContainText(
      'standard-exits (Standard Exit Group)',
    );

    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(page.getByTestId('node-identity-conflict-none')).toContainText(
      'No identity conflict',
    );
    const provisionalBannerCountEn = await page
      .getByTestId('node-provisional-lease-waiting-banner')
      .count();
    if (provisionalBannerCountEn > 0) {
      await expect(page.getByTestId('node-provisional-lease-waiting-copy')).toContainText(
        'Waiting for member grants; the node renews automatically (within 60 s)',
      );
    } else {
      await expect(page.getByTestId('node-check-status-internet_only')).toHaveText(
        'Passed',
      );
    }
    await expect(page.getByTestId('node-lease-expired-failure-banner')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(
      'Node serving lease has expired; member forwarding has stopped.',
    );
    await expect(page.getByTestId('node-publication-groups-editor')).toContainText(
      'Exit attached groups',
    );
    await expect(page.getByTestId('node-checks-section')).toContainText(
      'Safety and health checks on the node',
    );
    await expect(page.getByTestId('node-dns-evidence-disclaimer')).toContainText(
      'Control does not treat them as proof that the policy is applied.',
    );
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // Verify "not yet reported" state when dns_policy_evidence is null and nothing rendered when identity_conflict is null on secondary offline node (D-056, D-072)
    await page.goto(`/admin/nodes/${tyoNode!.node_id}`);
    await expect(page.getByTestId('admin-node-detail-page')).toBeVisible();
    await expect(page.getByTestId('node-identity-conflict-section')).toHaveCount(0);
    await expect(page.getByTestId('node-dns-evidence-not-reported')).toContainText(
      '尚未回報',
    );
    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(page.getByTestId('node-dns-evidence-not-reported')).toContainText(
      'Not yet reported',
    );
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // 3. Members never see group_id values on member exit views (D-057)
    const restoreMemberRes = await request.post(
      `${BASE_URL}/__e2e/restore-default-member`,
    );
    expect(restoreMemberRes.ok()).toBeTruthy();
    await page.goto('/member/exits');
    await expect(page.getByTestId('member-exits-page')).toBeVisible();
    const exitRows = page.locator('[data-testid^="member-exit-row-"]');
    await expect(exitRows.first()).toBeVisible();
    await expect(exitRows).not.toHaveCount(0);
    await expect(page.getByTestId('member-exits-table')).toContainText('tw-tpe');
    await expect(page.locator('body')).not.toContainText(standardExitsGroup!.group_id);
    await expect(page.locator('body')).not.toContainText(asiaPremiumGroup!.group_id);
    await expect(page.locator('body')).not.toContainText('standard-exits');
    await expect(page.locator('body')).not.toContainText('asia-premium');

    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(page.getByTestId('manual-exit-selection-notice')).toContainText(
      'NetBird',
    );
    await expect(page.locator('body')).not.toContainText(standardExitsGroup!.group_id);
    await expect(page.locator('body')).not.toContainText(asiaPremiumGroup!.group_id);
    await expect(page.locator('body')).not.toContainText('standard-exits');
    await expect(page.locator('body')).not.toContainText('asia-premium');
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // 4. DNS Policy threat_feed_status and ThreatFeedPayload.update_interval_seconds (D-058) in zh-TW and en
    await page.goto('/admin/policies/dns');
    await expect(page.getByTestId('admin-dns-policy-page')).toBeVisible();
    await expect(page.getByTestId('threat-feed-status-section')).toBeVisible();
    await expect(
      page.getByTestId('threat-feed-state-malware-domains-default'),
    ).toContainText('尚未完成第一次下載，名單仍是空的');

    await page.getByTestId('locale-switcher').selectOption('en');
    await expect(
      page.getByTestId('threat-feed-state-malware-domains-default'),
    ).toContainText('First download not done yet; the feed is still empty');
    await page.getByTestId('locale-switcher').selectOption('zh-TW');

    // The form starts from the seeded feed's own interval; client-side bounds (300-604800)
    await page.getByTestId('extra-policy-schema-select').selectOption('threat_feed');
    await expect(page.getByTestId('threat-feed-update-interval-input')).toHaveValue(
      '86400',
    );
    await page
      .locator('#extra-policy-reason-input')
      .fill('E2E threat feed interval check');
    await page.getByTestId('threat-feed-update-interval-input').fill('120');
    await page.getByTestId('create-extra-policy-revision-btn').click();
    await expect(page.getByTestId('threat-feed-interval-field-error')).toBeVisible();

    // Bypass client check to verify server-side 422 validation field error detail
    await page.getByTestId('threat-feed-bypass-client-check').check();
    await page.getByTestId('create-extra-policy-revision-btn').click();
    await expect(page.getByTestId('threat-feed-interval-field-error')).toContainText(
      '更新間隔超出範圍',
    );
    await expect(page.getByTestId('dns-api-error')).toBeVisible();

    // Valid update_interval_seconds (3600) creates threat_feed revision
    await page.getByTestId('threat-feed-bypass-client-check').uncheck();
    await page.getByTestId('threat-feed-update-interval-input').fill('3600');
    await page.getByTestId('create-extra-policy-revision-btn').click();
    await expect(page.getByTestId('threat-feed-interval-field-error')).toHaveCount(0);
    await expect(page.getByTestId('dns-api-error')).toHaveCount(0);
    await expect(page.getByTestId('policy-definitions-table')).toContainText('#2');
  });

  test('TestOperator_FupPolicyActivationAndAuditEvents', async ({ page, request }) => {
    // 1. Navigate to /admin/policies/fup: the seeded fair-use policy fills the form
    await page.goto('/admin/policies/fup');
    await expect(page.getByTestId('admin-fup-policy-page')).toBeVisible();
    await expect(page.getByTestId('fup-no-policy-note')).toHaveCount(0);

    await page
      .getByTestId('fup-override-member-id-input')
      .fill('0195f100-0000-7000-8000-000000000101');
    await page.getByTestId('fup-override-down-input').fill('100000000');
    await page.getByTestId('fup-override-up-input').fill('100000000');
    await page.locator('#fup-override-reason').fill('E2E override check');
    await page.getByTestId('fup-add-override-btn').click();
    await expect(page.getByTestId('fup-overrides-table')).toContainText(
      '0195f100-0000-7000-8000-000000000101',
    );

    // 2. Validate, create immutable revision, and activate with If-Match (202 operation)
    await page.locator('#fup-reason').fill('E2E fair-use activation check');
    await page.getByTestId('fup-submit-btn').click();
    await expect(page.getByTestId('fup-validation-passed')).toBeVisible();
    await waitForOperationHeadline(
      page,
      request,
      'admin',
      '已套用（已取得實際觀測確認）',
    );
    await expect(page.getByTestId('op-step-desired_state_compile')).toContainText(
      '已完成',
    );
    await expect(page.getByTestId('op-step-desired_state_compile')).toContainText(
      '已將政策編譯為各節點的設定',
    );

    // 3. Navigate to /admin/audit and verify real audit events recorded by fvpn-control
    await page.goto('/admin/audit');
    await expect(page.getByTestId('admin-audit-page')).toBeVisible();
    await expect(page.getByTestId('audit-table')).toBeVisible();
    const auditRows = page.locator('[data-testid^="audit-row-"]');
    await expect(auditRows.first()).toBeVisible();
    await expect(auditRows).not.toHaveCount(0);
    await expect(page.getByTestId('audit-table')).toContainText('policy.activate');
    await expect(page.getByTestId('audit-table')).toContainText('啟用政策修訂');
  });

  test('TestD065_OperatorFleetConfigSettings_UpdateAuditReload412ConflictAndRestore', async ({
    page,
    request,
  }) => {
    try {
      // 1. Observe initial fleet-config via API and on /admin/settings
      const initialGetRes = await request.get(`${BASE_URL}/api/v1/admin/fleet-config`);
      expect(initialGetRes.status()).toBe(200);
      const initialConfig = (await initialGetRes.json()) as {
        max_offline_lease_seconds: number;
        default_max_offline_lease_seconds: number;
        resource_version: string;
        updated_at: string;
      };
      expect(initialConfig.max_offline_lease_seconds).toBe(86400);
      expect(initialConfig.default_max_offline_lease_seconds).toBe(86400);

      await page.goto('/admin/settings');
      await expect(page.getByTestId('admin-settings-page')).toBeVisible();
      await expect(page.getByTestId('nav-admin-settings')).toBeVisible();
      await expect(page.getByTestId('fleet-config-current-seconds')).toHaveText(
        '86400 秒（1 天）',
      );
      await expect(page.getByTestId('fleet-config-default-seconds')).toHaveText(
        '86400 秒（1 天）',
      );
      await expect(page.getByTestId('fleet-config-updated-at')).toContainText(/Z\)/);
      await expect(page.getByTestId('fleet-config-semantics-copy')).toContainText(
        '86400',
      );

      // Verify sub-900 s warning appears below 900 s without blocking submission
      await page.getByTestId('fleet-config-lease-seconds-input').fill('600');
      await expect(page.getByTestId('fleet-config-sub-900-warning')).toBeVisible();
      await expect(page.getByTestId('fleet-config-submit-btn')).toBeEnabled();

      // 2. Change max_offline_lease_seconds to 3600 with a reason and observe the 200 response
      const updateReason = 'Shorten new leases for the AT29 lab.';
      await page.getByTestId('fleet-config-lease-seconds-input').fill('3600');
      await expect(page.getByTestId('fleet-config-sub-900-warning')).toHaveCount(0);
      await page.getByTestId('fleet-config-reason-input').fill(updateReason);

      const put200Promise = page.waitForResponse(
        (res) =>
          res.url().includes('/api/v1/admin/fleet-config') &&
          res.request().method() === 'PUT',
      );
      await page.getByTestId('fleet-config-submit-btn').click();
      const put200Res = await put200Promise;
      expect(put200Res.status()).toBe(200);

      await expect(page.getByTestId('fleet-config-saved-banner')).toBeVisible();
      await expect(page.getByTestId('fleet-config-saved-banner')).toContainText('3600');
      await expect(page.getByTestId('fleet-config-current-seconds')).toHaveText(
        '3600 秒（1 小時）',
      );
      await expect(page.getByTestId('fleet-config-audit-link')).toBeVisible();

      // 3. Follow the audit link to /admin/audit?resource_type=fleet_config and observe the fleet_config.update row with before/after values
      await page.getByTestId('fleet-config-audit-link').click();
      await expect(page.getByTestId('admin-audit-page')).toBeVisible();
      await expect(page.getByTestId('audit-resource-filter')).toHaveValue('fleet_config');
      const auditRows = page.locator('[data-testid^="audit-row-"]');
      await expect(auditRows.first()).toBeVisible();
      await expect(auditRows).not.toHaveCount(0);
      await expect(auditRows.first()).toContainText('fleet_config.update');
      await expect(auditRows.first()).toContainText('變更系統設定');
      await expect(auditRows.first()).toContainText('86400');
      await expect(auditRows.first()).toContainText('3600');
      await expect(auditRows.first()).toContainText(updateReason);

      // 4. Return to /admin/settings and reload to see the new value (3600)
      await page.goto('/admin/settings');
      await expect(page.getByTestId('admin-settings-page')).toBeVisible();
      const reloadFleetConfigGetPromise = page.waitForResponse(
        (res) =>
          res.url().includes('/api/v1/admin/fleet-config') &&
          res.request().method() === 'GET',
      );
      await page.reload();
      const reloadFleetConfigGetRes = await reloadFleetConfigGetPromise;
      expect(reloadFleetConfigGetRes.status()).toBe(200);
      const reloadedFleetConfig = (await reloadFleetConfigGetRes.json()) as {
        resource_version: string;
      };
      await expect(page.getByTestId('admin-settings-page')).toBeVisible();
      await expect(page.getByTestId('fleet-config-current-seconds')).toHaveText(
        '3600 秒（1 小時）',
      );
      await expect(page.getByTestId('fleet-config-lease-seconds-input')).toHaveValue(
        '3600',
      );
      await expect(page.getByTestId('fleet-config-etag')).toHaveText(
        `版本："${reloadedFleetConfig.resource_version}"`,
      );

      // 5. Provoke a 412 RESOURCE_VERSION_CONFLICT by advancing the resource via API while the page holds the stale ETag
      const midGetRes = await request.get(`${BASE_URL}/api/v1/admin/fleet-config`);
      expect(midGetRes.status()).toBe(200);
      const midConfig = (await midGetRes.json()) as { resource_version: string };
      const concurrentPutRes = await request.put(
        `${BASE_URL}/api/v1/admin/fleet-config`,
        {
          headers: {
            'If-Match': `"${midConfig.resource_version}"`,
            'Idempotency-Key': `0195f100-0000-7000-8000-${Date.now().toString().slice(-12).padStart(12, '0')}`,
            'Content-Type': 'application/json',
          },
          data: {
            max_offline_lease_seconds: 1800,
            reason: 'Concurrent operator update via API',
          },
        },
      );
      expect(concurrentPutRes.status()).toBe(200);
      const concurrentUpdated = (await concurrentPutRes.json()) as {
        resource_version: string;
      };

      await page.getByTestId('fleet-config-lease-seconds-input').fill('7200');
      await page.getByTestId('fleet-config-reason-input').fill('Attempt with stale ETag');

      const put412Promise = page.waitForResponse(
        (res) =>
          res.url().includes('/api/v1/admin/fleet-config') &&
          res.request().method() === 'PUT',
      );
      await page.getByTestId('fleet-config-submit-btn').click();
      const put412Res = await put412Promise;
      expect(put412Res.status()).toBe(412);

      await expect(page.getByTestId('fleet-config-conflict-banner')).toBeVisible();
      await expect(page.getByTestId('fleet-config-conflict-version')).toHaveText(
        concurrentUpdated.resource_version,
      );
      await expect(page.getByTestId('conflict-dialog')).toBeVisible();

      // Reload from conflict dialog to load the latest version (1800)
      const conflictReloadGetPromise = page.waitForResponse(
        (res) =>
          res.url().includes('/api/v1/admin/fleet-config') &&
          res.request().method() === 'GET',
      );
      await page.getByTestId('conflict-reload-btn').click();
      const conflictReloadGetRes = await conflictReloadGetPromise;
      expect(conflictReloadGetRes.status()).toBe(200);
      await expect(page.getByTestId('conflict-dialog')).toHaveCount(0);
      await expect(page.getByTestId('fleet-config-current-seconds')).toHaveText(
        '1800 秒（30 分鐘）',
      );
      await expect(page.getByTestId('fleet-config-etag')).toHaveText(
        `版本："${concurrentUpdated.resource_version}"`,
      );

      // 6. Restore 86400 via the page and verify via both page and API
      await page.getByTestId('fleet-config-lease-seconds-input').fill('86400');
      await page
        .getByTestId('fleet-config-reason-input')
        .fill('Restore default 86400 ceiling after E2E test.');
      const restorePutPromise = page.waitForResponse(
        (res) =>
          res.url().includes('/api/v1/admin/fleet-config') &&
          res.request().method() === 'PUT',
      );
      await page.getByTestId('fleet-config-submit-btn').click();
      const restorePutRes = await restorePutPromise;
      expect(restorePutRes.status()).toBe(200);

      await expect(page.getByTestId('fleet-config-current-seconds')).toHaveText(
        '86400 秒（1 天）',
      );
      const finalGetRes = await request.get(`${BASE_URL}/api/v1/admin/fleet-config`);
      expect(finalGetRes.status()).toBe(200);
      const finalConfig = (await finalGetRes.json()) as {
        max_offline_lease_seconds: number;
      };
      expect(finalConfig.max_offline_lease_seconds).toBe(86400);
    } finally {
      const checkRes = await request.get(`${BASE_URL}/api/v1/admin/fleet-config`);
      if (checkRes.ok()) {
        const current = (await checkRes.json()) as {
          max_offline_lease_seconds: number;
          resource_version: string;
        };
        if (current.max_offline_lease_seconds !== 86400) {
          await request.put(`${BASE_URL}/api/v1/admin/fleet-config`, {
            headers: {
              'If-Match': `"${current.resource_version}"`,
              'Idempotency-Key': `0195f100-ffff-7000-8000-${Date.now().toString().slice(-12).padStart(12, '0')}`,
              'Content-Type': 'application/json',
            },
            data: {
              max_offline_lease_seconds: 86400,
              reason: 'Finally block restore 86400 ceiling.',
            },
          });
        }
      }
    }
  });

  test('TestD076_D077_D081_SECOPS19_MemberDeviceStates_AdminDevicesReauthorize_AndNodeUsageOutbox', async ({
    page,
    request,
  }) => {
    const setupRes = await request.post(`${BASE_URL}/__e2e/setup-revision12-devices`);
    expect(setupRes.ok(), await setupRes.text()).toBeTruthy();
    const setup = (await setupRes.json()) as {
      member_id: string;
      authorized_device_id: string;
      fenced_device_id: string;
      fresh_pending_device_id: string;
      revoked_device_id: string;
      live_node_id: string;
      secondary_node_id: string;
    };

    // 1. Member devices page: three states (authorized, fresh pending, fenced pending with authorization_unconfirmed: true)
    const memberDevicesGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/member/devices') && res.request().method() === 'GET',
    );
    await page.goto('/member/devices');
    const memberDevicesGetRes = await memberDevicesGetPromise;
    expect(memberDevicesGetRes.status()).toBe(200);
    await expect(page.getByTestId('member-devices-page')).toBeVisible();

    // (a) Authorized device
    await expect(
      page.getByTestId(`device-status-${setup.authorized_device_id}`),
    ).toHaveAttribute('data-status', 'authorized');
    await expect(
      page.getByTestId(`device-auth-unconfirmed-badge-${setup.authorized_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`revoke-own-device-${setup.authorized_device_id}`),
    ).toBeVisible();

    // (b) Fenced pending device (authorization_unconfirmed: true)
    await expect(
      page.getByTestId(`device-status-${setup.fenced_device_id}`),
    ).toHaveAttribute('data-status', 'pending');
    await expect(
      page.getByTestId(`device-auth-unconfirmed-badge-${setup.fenced_device_id}`),
    ).toBeVisible();
    await expect(
      page.getByTestId(`device-auth-unconfirmed-note-${setup.fenced_device_id}`),
    ).toContainText('服務還原後需由管理員重新確認此裝置授權');
    await expect(
      page.getByTestId(`device-pending-waiting-${setup.fenced_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`revoke-own-device-${setup.fenced_device_id}`),
    ).toHaveCount(0);

    // (c) Fresh pending device (authorization_unconfirmed: false)
    await expect(
      page.getByTestId(`device-status-${setup.fresh_pending_device_id}`),
    ).toHaveAttribute('data-status', 'pending');
    await expect(
      page.getByTestId(`device-pending-waiting-${setup.fresh_pending_device_id}`),
    ).toContainText('等待授權中');
    await expect(
      page.getByTestId(`device-auth-unconfirmed-badge-${setup.fresh_pending_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`device-auth-unconfirmed-note-${setup.fresh_pending_device_id}`),
    ).toHaveCount(0);

    // 2. Operator devices list at /admin/devices?authorization_unconfirmed=true
    const initialAdminDevicesGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/admin/devices?authorization_unconfirmed=true') &&
        res.request().method() === 'GET',
    );
    await page.goto('/admin/devices?authorization_unconfirmed=true');
    const initialAdminDevicesGetRes = await initialAdminDevicesGetPromise;
    expect(initialAdminDevicesGetRes.status()).toBe(200);
    await expect(page.getByTestId('admin-devices-list-page')).toBeVisible();
    await expect(page.getByTestId('admin-devices-unconfirmed-filter')).toHaveValue(
      'true',
    );

    await expect(
      page.getByTestId(`admin-device-row-${setup.fenced_device_id}`),
    ).toBeVisible();
    await expect(
      page.getByTestId(`admin-device-row-${setup.authorized_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`admin-device-row-${setup.fresh_pending_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`admin-device-member-link-${setup.fenced_device_id}`),
    ).toHaveAttribute('href', `/admin/members/${setup.member_id}`);
    await expect(
      page.getByTestId(`admin-device-unconfirmed-since-${setup.fenced_device_id}`),
    ).toContainText(/\d{4}-\d{2}-\d{2}T.*Z/);

    // 3. Filter authorization_unconfirmed=false and test 409 STATE_CONFLICT on the revoked device
    const filterFalseGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/admin/devices?authorization_unconfirmed=false') &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('admin-devices-unconfirmed-filter').selectOption('false');
    const filterFalseGetRes = await filterFalseGetPromise;
    expect(filterFalseGetRes.status()).toBe(200);

    await expect(
      page.getByTestId(`admin-device-row-${setup.fenced_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`admin-device-row-${setup.authorized_device_id}`),
    ).toBeVisible();
    await expect(
      page.getByTestId(`admin-device-row-${setup.revoked_device_id}`),
    ).toBeVisible();

    await page
      .getByTestId(`admin-reauthorize-device-btn-${setup.revoked_device_id}`)
      .click();
    await expect(page.getByTestId('reauthorize-confirm-dialog')).toBeVisible();
    await expect(page.getByTestId('cancel-reauthorize-btn')).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('reauthorize-confirm-dialog')).toHaveCount(0);
    await expect(
      page.getByTestId(`admin-reauthorize-device-btn-${setup.revoked_device_id}`),
    ).toBeFocused();
    await page
      .getByTestId(`admin-reauthorize-device-btn-${setup.revoked_device_id}`)
      .click();
    const postRevoked409Promise = page.waitForResponse(
      (res) =>
        res
          .url()
          .includes(
            `/api/v1/admin/members/${setup.member_id}/devices/${setup.revoked_device_id}/authorize`,
          ) && res.request().method() === 'POST',
    );
    await page.getByTestId('confirm-reauthorize-btn').click();
    const postRevoked409Res = await postRevoked409Promise;
    expect(postRevoked409Res.status()).toBe(409);

    const errorAlert = page.getByTestId('admin-device-authorize-error');
    await expect(errorAlert).toBeVisible();
    await expect(errorAlert).toContainText('STATE_CONFLICT');
    await expect(errorAlert).toContainText(
      '目前的狀態不允許這項操作，請重新整理頁面查看最新狀態。',
    );

    // 4. Filter back to authorization_unconfirmed=true and Re-authorize the fenced device end to end
    const filterTrueGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/admin/devices?authorization_unconfirmed=true') &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('admin-devices-unconfirmed-filter').selectOption('true');
    const filterTrueGetRes = await filterTrueGetPromise;
    expect(filterTrueGetRes.status()).toBe(200);
    await expect(
      page.getByTestId(`admin-device-row-${setup.fenced_device_id}`),
    ).toBeVisible();

    await page
      .getByTestId(`admin-reauthorize-device-btn-${setup.fenced_device_id}`)
      .click();
    await expect(page.getByTestId('reauthorize-confirm-dialog')).toBeVisible();

    const postReauth202Promise = page.waitForResponse(
      (res) =>
        res
          .url()
          .includes(
            `/api/v1/admin/members/${setup.member_id}/devices/${setup.fenced_device_id}/authorize`,
          ) && res.request().method() === 'POST',
    );
    const postReauthRefetchPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/admin/devices?authorization_unconfirmed=true') &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('confirm-reauthorize-btn').click();
    const postReauth202Res = await postReauth202Promise;
    expect(postReauth202Res.status()).toBe(202);
    const authorizeRequest = postReauth202Res.request();
    expect(authorizeRequest.postData()).toBeNull();
    expect(authorizeRequest.headers()['x-csrf-token']).toBeTruthy();
    expect(authorizeRequest.headers()['idempotency-key']).toMatch(/^[0-9a-f-]{36}$/);
    expect(authorizeRequest.headers()['idempotency-key']).not.toBe(
      postRevoked409Res.request().headers()['idempotency-key'],
    );
    const postReauthRefetchRes = await postReauthRefetchPromise;
    expect(postReauthRefetchRes.status()).toBe(200);

    await expect(page.getByTestId('reauthorize-operation-receipt')).toBeVisible();
    const receipt = await postReauth202Res.json();
    expect(receipt.kind).toBe('member.device_authorize');
    // Retrying the same action reuses its receipt rather than creating another grant.
    const replayResponse = await request.post(postReauth202Res.url(), {
      headers: {
        'Idempotency-Key': authorizeRequest.headers()['idempotency-key']!,
        'X-CSRF-Token': authorizeRequest.headers()['x-csrf-token']!,
        Origin: BASE_URL,
      },
    });
    expect(replayResponse.status()).toBe(202);
    expect((await replayResponse.json()).operation_id).toBe(receipt.operation_id);
    // The operation ID link reads the operation itself; the banner's other
    // link opens the change in the audit log.
    await expect(
      page
        .getByTestId('operation-banner')
        .getByRole('link', { name: receipt.operation_id }),
    ).toHaveAttribute('href', `/api/v1/admin/operations/${receipt.operation_id}`);
    // The old operation may already have succeeded. Only device read-back proves the grant.
    await expect(page.getByTestId('reauthorize-device-state')).toContainText(
      '已確認裝置授權',
      { timeout: 15_000 },
    );

    // Fenced device leaves the authorization_unconfirmed=true filtered list
    await expect(
      page.getByTestId(`admin-device-row-${setup.fenced_device_id}`),
    ).toHaveCount(0);
    await expect(page.getByTestId('admin-devices-empty-row')).toBeVisible();

    // Switch filter to 'all' and wait for the worker re-grant read-back to show status: authorized
    const filterAllGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/admin/devices') &&
        !res.url().includes('authorization_unconfirmed=') &&
        res.request().method() === 'GET',
    );
    await page.getByTestId('admin-devices-unconfirmed-filter').selectOption('all');
    await filterAllGetPromise;

    await expect(
      page.getByTestId(`admin-device-status-${setup.fenced_device_id}`),
    ).toHaveAttribute('data-status', 'authorized', { timeout: 15_000 });
    await expect(
      page.getByTestId(`admin-device-status-${setup.fenced_device_id}`),
    ).toHaveText('已授權');
    await expect(
      page.getByTestId(`admin-device-unconfirmed-badge-${setup.fenced_device_id}`),
    ).toHaveCount(0);

    // 5. Verify fence copy is gone from the member devices page and device is now authorized
    const memberReloadGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes('/api/v1/member/devices') && res.request().method() === 'GET',
    );
    await page.goto('/member/devices');
    await memberReloadGetPromise;
    await expect(
      page.getByTestId(`device-status-${setup.fenced_device_id}`),
    ).toHaveAttribute('data-status', 'authorized');
    await expect(
      page.getByTestId(`device-auth-unconfirmed-badge-${setup.fenced_device_id}`),
    ).toHaveCount(0);
    await expect(
      page.getByTestId(`device-auth-unconfirmed-note-${setup.fenced_device_id}`),
    ).toHaveCount(0);

    // 6. Node detail usage_outbox: null state on secondaryNode (jp-tyo-01) and object state on liveNode (tw-tpe-01)
    const secondaryNodeGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes(`/api/v1/admin/nodes/${setup.secondary_node_id}`) &&
        res.request().method() === 'GET',
    );
    await page.goto(`/admin/nodes/${setup.secondary_node_id}`);
    await secondaryNodeGetPromise;
    await expect(page.getByTestId('admin-node-detail-page')).toBeVisible();
    await expect(page.getByTestId('node-usage-outbox-section')).toBeVisible();
    await expect(page.getByTestId('node-usage-outbox-null')).toContainText(
      '尚無回報紀錄',
    );

    const liveNodeGetPromise = page.waitForResponse(
      (res) =>
        res.url().includes(`/api/v1/admin/nodes/${setup.live_node_id}`) &&
        res.request().method() === 'GET',
    );
    await page.goto(`/admin/nodes/${setup.live_node_id}`);
    const liveNodeResponse = await liveNodeGetPromise;
    const { usage_outbox: usageOutbox } = await liveNodeResponse.json();
    await expect(page.getByTestId('admin-node-detail-page')).toBeVisible();
    await expect(page.getByTestId('node-usage-outbox-values')).toBeVisible();
    await expect(page.getByTestId('node-usage-outbox-unacked')).toContainText(
      '2 / 1,840 B',
    );
    await expect(page.getByTestId('node-usage-outbox-acked-through')).toContainText(
      '10 / 12',
    );
    const ageSeconds = Math.max(
      0,
      Math.floor(
        (Date.parse(usageOutbox.observed_at) -
          Date.parse(usageOutbox.oldest_unacked_at)) /
          1000,
      ),
    );
    await expect(page.getByTestId('node-usage-outbox-oldest-age')).toContainText(
      `${ageSeconds} 秒`,
    );
    await expect(page.getByTestId('node-usage-outbox-archive-bytes')).toContainText(
      '4,096 B',
    );
    await expect(page.getByTestId('node-usage-outbox-observed-at')).toContainText(
      usageOutbox.observed_at,
    );
  });
});

// Only these two tests select temporary members. This fixture's teardown uses
// its own context and timeout even if Playwright has closed the test fixtures.
const inactiveTest = test.extend<{ restoreDefaultMember: void }>({
  restoreDefaultMember: [
    async ({ playwright }, use) => {
      try {
        await use();
      } finally {
        const cleanup = await playwright.request.newContext({
          timeout: budget.teardownRequest,
        });
        try {
          const metadata = await cleanup.get(`${BASE_URL}/__e2e/default-member`);
          expect(metadata.ok()).toBeTruthy();
          const { member_id: expected } = (await metadata.json()) as {
            member_id: string;
          };
          const restored = await cleanup.post(`${BASE_URL}/__e2e/restore-default-member`);
          expect(restored.ok()).toBeTruthy();
          const response = await cleanup.get(`${BASE_URL}/api/v1/member/me`);
          expect(response.ok()).toBeTruthy();
          const { member_id: actual } = (await response.json()) as MemberSelf;
          expect(
            actual,
            `Member restoration mismatch: expected default ${expected}, served ${actual}`,
          ).toBe(expected);
          console.log(`[AT04 F4-04] teardown verified default member ${actual}`);
        } finally {
          await cleanup.dispose();
        }
      }
    },
    { auto: true, timeout: budget.teardown },
  ],
});

async function waitForMemberState(
  request: APIRequestContext,
  state: MemberSelf['entitlement']['state'],
  validUntil?: string,
): Promise<MemberSelf> {
  const started = Date.now();
  const deadline = validUntil
    ? Date.parse(validUntil) + (state === 'expired' ? budget.expiryAllowance : 0)
    : started + budget.pending;
  const endedMessage = `Grant ended before the active state was observed (valid_until=${validUntil})`;
  if (Date.now() >= deadline && state === 'active') throw new Error(endedMessage);
  let me: MemberSelf | undefined;
  try {
    await expect
      .poll(
        async () => {
          const snapshot = await readMemberSnapshot(
            request,
            `${BASE_URL}/api/v1/member/me`,
            deadline,
          );
          if (snapshot === null) return null;
          me = snapshot as MemberSelf;
          return me.entitlement.state;
        },
        {
          timeout: Math.max(1, deadline - Date.now()),
          intervals: [100],
          message: `Awaiting ${state} by ${new Date(deadline).toISOString()}`,
        },
      )
      .toBe(state);
  } catch (error) {
    if (state === 'active' && Date.now() >= deadline)
      throw new Error(endedMessage, { cause: error });
    throw error;
  }
  console.log(`[AT04 F4-04] ${state} server wait: ${Date.now() - started} ms`);
  return me!;
}

async function assertInactiveScreen(
  page: Page,
  me: MemberSelf,
  state: 'suspended' | 'expired',
  evidenceDir: string | undefined,
) {
  // Compare mutable fields to the response actually rendered. In particular,
  // expiry recomputation can clear the device limit after the polling read.
  const displayedMe = await test.step(
    'Read the service page',
    async () => {
      const memberResponse = page.waitForResponse(
        (response) =>
          new URL(response.url()).pathname === '/api/v1/member/me' &&
          response.request().method() === 'GET',
        { timeout: budget.navigation },
      );
      await page.goto('/member/service', { timeout: budget.navigation });
      const response = await memberResponse;
      expect(response.ok()).toBeTruthy();
      return (await response.json()) as MemberSelf;
    },
    { timeout: budget.navigation },
  );
  expect(displayedMe.member_id).toBe(me.member_id);
  expect(displayedMe.entitlement.state).toBe(state);
  expect(displayedMe.entitlement.effective_service_end).toBe(
    me.entitlement.effective_service_end,
  );
  expect(displayedMe.next_actions).toEqual(me.next_actions);
  for (const locale of ['zh-TW', 'en'] as const) {
    await test.step(
      `Assert ${state} in ${locale}`,
      async () => {
        await page.getByTestId('locale-switcher').selectOption(locale);
        const zh = locale === 'zh-TW';
        const badge = page.getByTestId('member-entitlement-state-badge');
        await expect(badge).toHaveAttribute('data-state', state);
        await expect(badge).toHaveText(
          state === 'suspended' ? (zh ? '停權' : 'Suspended') : zh ? '到期' : 'Expired',
        );
        await expect(page.getByTestId('member-service-usable-now')).toHaveText(
          zh
            ? '目前服務資格不允許使用出口。'
            : 'Your service does not include exit access right now.',
        );
        await expect(page.getByTestId('member-account-closed-banner')).toHaveCount(0);
        const service = page.getByTestId('member-service-page');
        if (zh) {
          await expect(service).not.toContainText(
            /Devices:|None|Normal speed|Loading service status\.\.\./,
          );
        }
        await expect(page.getByTestId('member-device-quota')).toHaveText(
          displayedMe.limits.device_limit === null
            ? zh
              ? `已授權裝置：${displayedMe.limits.authorized_device_count} 台`
              : `Authorized devices: ${displayedMe.limits.authorized_device_count}`
            : zh
              ? `已授權裝置名額使用量：${displayedMe.limits.authorized_device_count} / ${displayedMe.limits.device_limit} 台`
              : `Authorized device quota: ${displayedMe.limits.authorized_device_count} / ${displayedMe.limits.device_limit} devices`,
        );
        if (me.entitlement.effective_service_end === null) {
          await expect(page.getByTestId('member-effective-end')).toHaveText(
            zh ? '無' : 'None',
          );
        }
        if (me.entitlement.paid_through === null) {
          await expect(page.getByTestId('member-paid-through')).toHaveText(
            zh ? '無' : 'None',
          );
        }
        await expect(page.getByTestId('member-service-speed')).toHaveText(
          zh ? '正常速度' : 'Normal speed',
        );
        if (state === 'suspended') {
          const reason = zh
            ? '管理員已暫停您的服務；付款或續費不會解除停權。'
            : 'An administrator has suspended your service; payment or renewal does not lift the suspension.';
          await expect(page.getByTestId('member-state-reason')).toHaveText(reason);
          await expect(page.getByTestId('member-suspended-notice')).toHaveText(reason);
          // The help step names the operator's address when the server sends one.
          const supportEmail = displayedMe.connection?.support_email ?? null;
          await expect(page.getByTestId('member-next-contact_support')).toHaveText(
            supportEmail
              ? zh
                ? `如需協助，請寄電子郵件至 ${supportEmail}。`
                : `For help, write to ${supportEmail}.`
              : zh
                ? '如需協助，請洽詢營運此服務的團隊。'
                : 'For help, ask the team that runs this service.',
          );
          await expect(page.getByTestId('member-expired-notice')).toHaveCount(0);
        } else {
          // Format in the browser's timezone, just as the page does; compare to API truth.
          const formattedEnd = await page.evaluate(
            ({ end, locale }) => {
              return `${new Intl.DateTimeFormat(locale, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false }).format(new Date(end))} (${end})`;
            },
            { end: me.entitlement.effective_service_end!, locale },
          );
          await expect(page.getByTestId('member-effective-end')).toHaveText(formattedEnd);
          const reason = zh
            ? `服務期間已於 ${formattedEnd} 結束，無法再使用出口。`
            : `Your service period ended at ${formattedEnd}; exit access is no longer available.`;
          await expect(page.getByTestId('member-state-reason')).toHaveText(reason);
          await expect(page.getByTestId('member-expired-notice')).toHaveText(reason);
          const next = page.getByTestId('member-next-renew_subscription');
          await expect(next).toHaveText(
            zh
              ? '前往付款與訂閱頁面續訂服務。'
              : 'Go to Billing & Subscription to renew service.',
          );
          await expect(next.getByRole('link')).toHaveAttribute('href', '/member/billing');
          await expect(page.getByTestId('member-suspended-notice')).toHaveCount(0);
        }
      },
      { timeout: budget.renderPerLocale },
    );
    if (evidenceDir) {
      await test.step(
        `Capture ${state} in ${locale}`,
        async () => {
          await fs.mkdir(evidenceDir, { recursive: true });
          await fs.writeFile(
            path.join(evidenceDir, `${state}-${locale}.txt`),
            await page.getByTestId('member-service-page').innerText(),
          );
          for (const width of [1440, 768, 390]) {
            await page.setViewportSize({ width, height: 900 });
            await page.screenshot({
              path: path.join(
                evidenceDir,
                `${state}-${locale}${width === 1440 ? '' : `-${width}`}.png`,
              ),
              fullPage: true,
            });
          }
        },
        { timeout: budget.capturePerLocale },
      );
    }
  }
}

inactiveTest(
  'TestAT04_F404_SuspendedMemberScreenMatchesServer_Bilingual',
  async ({ page, request }) => {
    const evidenceDir = memberScreenEvidenceDirectory(
      process.env.PORTAL_E2E_EVIDENCE_DIR,
    );
    const fresh = await request.post(`${BASE_URL}/__e2e/reset-member-journey`, {
      timeout: budget.newMember,
    });
    expect(fresh.ok()).toBeTruthy();
    const { member_id } = (await fresh.json()) as { member_id: string };
    await page.goto(`/admin/members/${member_id}`);
    await page
      .locator('#suspend-reason-input')
      .fill('TEST ONLY AT04 F4-04 screen regression');
    await page.getByTestId('suspend-member-btn').click();
    await waitForOperationHeadline(
      page,
      request,
      'admin',
      '已套用（已取得實際觀測確認）',
    );
    const me = await waitForMemberState(request, 'suspended');
    expect(me.member_id).toBe(member_id);
    expect(me.next_actions).toEqual(['contact_support']);
    expect(me.entitlement.admin_suspended).toBe(true);
    await assertInactiveScreen(page, me, 'suspended', evidenceDir);
  },
);

inactiveTest(
  'TestAT04_F404_ExpiredMemberScreenMatchesServer_Bilingual',
  async ({ page, request }) => {
    test.setTimeout(budget.expiryTest);
    const evidenceDir = memberScreenEvidenceDirectory(
      process.env.PORTAL_E2E_EVIDENCE_DIR,
    );
    const fresh = await request.post(`${BASE_URL}/__e2e/reset-member-journey`, {
      timeout: budget.newMember,
    });
    expect(fresh.ok()).toBeTruthy();
    const { member_id } = (await fresh.json()) as { member_id: string };
    expect((await waitForMemberState(request, 'pending_payment')).member_id).toBe(
      member_id,
    );
    const grant = await request.post(`${BASE_URL}/__e2e/finite-member-grant`, {
      timeout: budget.grant,
    });
    const receipt = (await grant.json()) as {
      valid_until: string;
      sent_at: string;
      answered_at: string;
      product_status: number | null;
      product_error_code: string | null;
    };
    const { valid_until } = receipt;
    const diagnosis =
      Date.parse(receipt.answered_at) >= Date.parse(valid_until)
        ? 'the grant window had already passed when the command was answered'
        : 'the product refused a grant whose window was still open';
    expect(grant.status(), `${diagnosis}: ${JSON.stringify(receipt)}`).toBe(202);
    const active = await waitForMemberState(request, 'active', valid_until);
    const remainingMs = Date.parse(valid_until) - Date.now();
    console.log(
      `[AT04 F4-04] active observed with ${remainingMs} ms remaining until valid_until`,
    );
    expect(
      remainingMs,
      'Grant ended before the active state was observed',
    ).toBeGreaterThan(0);
    expect(new Date(active.entitlement.effective_service_end!).getTime()).toBe(
      new Date(valid_until).getTime(),
    );
    const me = await waitForMemberState(request, 'expired', valid_until);
    expect(me.member_id).toBe(member_id);
    expect(me.next_actions).toEqual(['renew_subscription']);
    expect(me.entitlement.effective_service_end).toBeTruthy();
    expect(new Date(me.entitlement.effective_service_end!).getTime()).toBe(
      new Date(valid_until).getTime(),
    );
    expect(Date.now()).toBeGreaterThanOrEqual(new Date(valid_until).getTime());
    console.log(
      `[AT04 F4-04] expiry observed ${Date.now() - new Date(valid_until).getTime()} ms after real grant deadline`,
    );
    await assertInactiveScreen(page, me, 'expired', evidenceDir);
  },
);

// This read must be the first action: it must not repair the state it verifies.
test('TestAT04_F404_DefaultMemberRestoredAfterInactiveScreens', async ({ request }) => {
  const response = await request.get(`${BASE_URL}/api/v1/member/me`);
  expect(response.ok()).toBeTruthy();
  const { member_id: actual } = (await response.json()) as MemberSelf;
  const metadata = await request.get(`${BASE_URL}/__e2e/default-member`);
  expect(metadata.ok()).toBeTruthy();
  const { member_id: expected } = (await metadata.json()) as { member_id: string };
  expect(actual, `Expected default member ${expected}, served ${actual}`).toBe(expected);
  console.log(`[AT04 F4-04] following test first read verified default member ${actual}`);
});
