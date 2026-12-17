import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import type { EntitlementGrant } from '../../api/types';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import {
  FENCED_PENDING_DEVICE_ID,
  setMockDeviceStatesForRevision12,
  setMockMemberGrants,
  setMockPersona,
} from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Control records a grant, its withdrawal and a device's re-authorization
// under the grant or the device itself, not under the member, so the member's
// own history does not list them. Each grant on the member page and each
// device in the device list opens its own history in the audit log, and a
// grant change that control carries out in the background opens its progress
// there.

const GRANT_ID = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c21';
// The mock names the first grant an admin adds after one existing grant.
const NEW_GRANT_ID = '3bc6d106-3081-443d-b9f4-000000000011';

function grantInEffect(): EntitlementGrant {
  return {
    grant_id: GRANT_ID,
    member_id: PRIMARY_MEMBER_ID,
    source: 'admin_grant',
    valid_from: '2026-01-01T00:00:00Z',
    valid_until: '2099-01-01T00:00:00Z',
    reason: 'Goodwill month',
    plan_revision_id: null,
    created_by: '6a7d5389-5347-41a4-9cd7-768e07072254',
    created_at: '2026-01-01T00:00:00Z',
    revoked_at: null,
  };
}

function renderAdmin(locale: Locale, path: string) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function captureAuditQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === '/api/v1/admin/audit-events'
    ) {
      sent.push(url.searchParams);
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

describe('grant and device rows open their own audit history', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestENT01_GrantRowOpensThatGrantsOwnHistory_${locale}`, async () => {
      setMockMemberGrants([grantInEffect()]);
      const audit = captureAuditQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
        const link = await screen.findByTestId(`admin-grant-history-${GRANT_ID}`);
        expect(link).toHaveAttribute(
          'href',
          `/admin/audit?resource_type=entitlement_grant&resource_id=${GRANT_ID}`,
        );
        expect(link.textContent).toBe(dict['admin.memberDetail.grants.history']);
        // Every row's link reads the same, so it names its grant for a screen reader.
        const describedBy = link.getAttribute('aria-describedby');
        expect(describedBy).toBe(`admin-grant-id-${GRANT_ID}`);
        expect(document.getElementById(describedBy!)?.textContent).toBe(GRANT_ID);
        await assertAccessible(container);

        await user.click(screen.getByTestId(`admin-grant-withdraw-${GRANT_ID}`));
        await user.type(
          await screen.findByTestId('grant-withdraw-reason'),
          'Granted by mistake',
        );
        await user.click(screen.getByTestId('grant-withdraw-confirm'));
        await waitFor(() =>
          expect(screen.getByTestId(`admin-grant-standing-${GRANT_ID}`)).toHaveAttribute(
            'data-standing',
            'withdrawn',
          ),
        );

        // A withdrawn grant still opens its history.
        await user.click(screen.getByTestId(`admin-grant-history-${GRANT_ID}`));
        expect((await screen.findByTestId('audit-scope-text')).textContent).toBe(
          fill(dict['admin.audit.scope.one'], {
            resource: dict['admin.audit.resource.entitlementGrant'],
            id: GRANT_ID,
          }),
        );
        const table = await screen.findByTestId('audit-table');
        const rows = await within(table).findAllByTestId(/^audit-row-/);
        expect(rows).toHaveLength(1);
        expect(rows[0]).toHaveTextContent(dict['admin.audit.action.member.grant_revoke']);
        expect(rows[0]).toHaveTextContent('Granted by mistake');
        expect(within(rows[0]!).getAllByTestId(/^audit-operation-btn-/)).toHaveLength(1);

        const last = audit.sent[audit.sent.length - 1]!;
        expect(last.get('resource_type')).toBe('entitlement_grant');
        expect(last.get('resource_id')).toBe(GRANT_ID);
      } finally {
        audit.stop();
      }
    }, 20000);

    it(`TestENT01_NewGrantOpensItsHistoryAndItsProgress_${locale}`, async () => {
      const user = userEvent.setup();
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      await user.type(
        await screen.findByTestId('grant-reason'),
        'Moved from the old service',
      );
      await user.click(screen.getByTestId('create-grant-btn'));
      const banner = await screen.findByTestId('operation-banner');
      const operationId = banner.getAttribute('data-operation-id');
      expect(operationId).toBeTruthy();

      await user.click(await screen.findByTestId(`admin-grant-history-${NEW_GRANT_ID}`));
      expect((await screen.findByTestId('audit-scope-text')).textContent).toBe(
        fill(dict['admin.audit.scope.one'], {
          resource: dict['admin.audit.resource.entitlementGrant'],
          id: NEW_GRANT_ID,
        }),
      );
      const table = await screen.findByTestId('audit-table');
      const rows = await within(table).findAllByTestId(/^audit-row-/);
      expect(rows).toHaveLength(1);
      expect(rows[0]).toHaveTextContent(dict['admin.audit.action.member.grant']);

      // The grant's own operation carries its NetBird and exit node work.
      await user.click(within(rows[0]!).getByTestId(/^audit-operation-btn-/));
      const progress = await screen.findByTestId('audit-operation');
      expect(await within(progress).findByTestId('operation-banner')).toHaveAttribute(
        'data-operation-id',
        operationId!,
      );
    }, 20000);

    it(`TestENT01_DeviceRowOpensThatDevicesOwnHistory_${locale}`, async () => {
      setMockDeviceStatesForRevision12({ deviceLimit: 2 });
      const audit = captureAuditQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/devices');
        const link = await screen.findByTestId(
          `admin-device-history-${FENCED_PENDING_DEVICE_ID}`,
        );
        expect(link).toHaveAttribute(
          'href',
          `/admin/audit?resource_type=member_device&resource_id=${FENCED_PENDING_DEVICE_ID}`,
        );
        expect(link.textContent).toBe(dict['admin.devices.history']);
        const describedBy = link.getAttribute('aria-describedby');
        expect(describedBy).toBe(`admin-device-name-${FENCED_PENDING_DEVICE_ID}`);
        expect(document.getElementById(describedBy!)?.textContent).toBe(
          'Restored Laptop',
        );
        await assertAccessible(container);

        await user.click(
          screen.getByTestId(`admin-reauthorize-device-btn-${FENCED_PENDING_DEVICE_ID}`),
        );
        await user.click(screen.getByTestId('confirm-reauthorize-btn'));
        expect(
          await screen.findByTestId('reauthorize-operation-receipt'),
        ).toBeInTheDocument();

        await user.click(
          await screen.findByTestId(`admin-device-history-${FENCED_PENDING_DEVICE_ID}`),
        );
        expect((await screen.findByTestId('audit-scope-text')).textContent).toBe(
          fill(dict['admin.audit.scope.one'], {
            resource: dict['admin.audit.resource.memberDevice'],
            id: FENCED_PENDING_DEVICE_ID,
          }),
        );
        const table = await screen.findByTestId('audit-table');
        const rows = await within(table).findAllByTestId(/^audit-row-/);
        expect(rows).toHaveLength(1);
        expect(rows[0]).toHaveTextContent(dict['admin.audit.action.device.authorize']);
        // Control records a re-authorization without an operation, so the row
        // offers no progress.
        expect(within(rows[0]!).queryAllByTestId(/^audit-operation-btn-/)).toHaveLength(
          0,
        );

        const last = audit.sent[audit.sent.length - 1]!;
        expect(last.get('resource_type')).toBe('member_device');
        expect(last.get('resource_id')).toBe(FENCED_PENDING_DEVICE_ID);
      } finally {
        audit.stop();
      }
    }, 20000);
  }
});
