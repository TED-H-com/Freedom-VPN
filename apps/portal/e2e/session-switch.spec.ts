import { randomUUID } from 'node:crypto';
import { expect, test } from '@playwright/test';
import devices from '../../../contracts/examples/valid/MemberDeviceList.json' with { type: 'json' };
import self from '../../../contracts/examples/valid/MemberSelf.json' with { type: 'json' };
import members from '../../../contracts/examples/valid/MemberList.json' with { type: 'json' };
import operation from '../../../contracts/examples/valid/Operation.json' with { type: 'json' };

// The development proxy supplies its own credentials upstream. Check what the
// browser actually sends before the proxy can replace those headers.
test('TestAUTH01_SidebarSwitchUsesMemberSessionForWriteAndLogout', async ({
  page,
  context,
  baseURL,
}) => {
  const csrf = { admin: randomUUID(), member: randomUUID() };
  await context.addCookies(
    ['admin', 'member'].map((role) => ({
      name: 'test-' + role,
      value: randomUUID(),
      httpOnly: true,
      url: baseURL!,
    })),
  );
  const sessions: string[] = [];
  const writes: string[] = [];
  let signedOut = false;
  await page.route('**/auth/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const role = url.searchParams.get('role');
    const cookies = await request.headerValue('cookie');
    if (
      (role !== 'admin' && role !== 'member') ||
      !cookies?.includes('test-' + role + '=')
    ) {
      return route.fulfill({ status: 401 });
    }
    if (url.pathname === '/auth/logout') {
      if (request.headers()['x-csrf-token'] !== csrf[role])
        return route.fulfill({ status: 403 });
      writes.push('logout:' + role);
      signedOut = true;
      return route.fulfill({ status: 204 });
    }
    sessions.push(role);
    return route.fulfill({
      json: { authenticated: !signedOut, role, mfa_verified: true, display_label: role },
      headers: { 'X-CSRF-Token': csrf[role] },
    });
  });
  await page.route('**/api/v1/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path === '/api/v1/admin/members') return route.fulfill({ json: members });
    if (path === '/api/v1/member/me') return route.fulfill({ json: self });
    if (path === '/api/v1/member/devices') return route.fulfill({ json: devices });
    if (request.method() === 'DELETE' && path.startsWith('/api/v1/member/devices/')) {
      if (request.headers()['x-csrf-token'] !== csrf.member)
        return route.fulfill({ status: 403 });
      writes.push('revoke:member');
      return route.fulfill({ status: 202, json: operation });
    }
    return route.fulfill({ json: operation });
  });
  await page.goto('/admin/members');
  await expect(page.getByTestId('session-display-label')).toHaveText('admin');
  await page.locator('nav a[href="/member/devices"]').click();
  await expect(page.getByTestId('member-devices-page')).toBeVisible();
  expect(sessions).toEqual(['admin', 'member']);
  await expect(page.getByTestId('session-display-label')).toHaveText('member');
  await page.getByTestId('revoke-own-device-' + devices.items[0]!.device_id).click();
  await page.getByTestId('member-device-revoke-confirm').click();
  await expect(page.getByTestId('member-device-revoke-panel')).toHaveCount(0);
  await page.getByTestId('logout-btn').click();
  await expect.poll(() => writes).toEqual(['revoke:member', 'logout:member']);
});
