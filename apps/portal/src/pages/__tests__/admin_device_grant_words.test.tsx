import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  PRIMARY_DEVICE_ID,
  PRIMARY_MEMBER_ID,
} from '../../mocks/data';
import {
  FENCED_PENDING_DEVICE_ID,
  REVOKED_DEVICE_ID,
  setMockDeviceStatesForRevision12,
  setMockPersona,
} from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The device list names each device's member and status in the operator's
// language, says whose devices it shows when filtered to one member, and its
// status filter offers the contract statuses in words. The member page names
// where each manual access grant came from and shows its window in the
// operator's local format next to the UTC time, as other admin pages do.

const SEEDED_GRANT_ID = '76ac64d8-90ab-4f50-bf95-c811abb1ac7a';
const SEEDED_GRANT_FROM = '2026-10-20T00:00:00Z';
const SEEDED_GRANT_UNTIL = '2026-11-20T00:00:00Z';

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

function captureDeviceQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === '/api/v1/admin/devices'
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

describe('admin device status and access grant words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestMEM01_DeviceListNamesStatusesInWords_${locale}`, async () => {
      setMockDeviceStatesForRevision12();
      const capture = captureDeviceQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/devices?status=approved');
        await screen.findByTestId('admin-devices-list-page');
        const pending = await screen.findByTestId(
          `admin-device-status-${FENCED_PENDING_DEVICE_ID}`,
        );
        expect(pending).toHaveTextContent(dict['member.devices.state.pending']);
        expect(pending).toHaveAttribute('data-status', 'pending');

        // A status control would refuse is ignored, not sent.
        const filter = screen.getByTestId('admin-devices-status-filter');
        expect(filter).toHaveValue('all');
        expect(capture.sent.length).toBeGreaterThan(0);
        for (const query of capture.sent) {
          expect(query.has('status')).toBe(false);
        }

        const options = within(filter).getAllByRole('option') as HTMLOptionElement[];
        expect(options.map((o) => o.value)).toEqual([
          'all',
          'pending',
          'authorized',
          'rejected_over_limit',
          'revoked',
        ]);
        for (const option of options.slice(1)) {
          expect(option.textContent).not.toBe(option.value);
        }

        await assertAccessible(container);

        await user.selectOptions(filter, 'revoked');
        await waitFor(() =>
          expect(capture.sent.some((q) => q.get('status') === 'revoked')).toBe(true),
        );
        const revoked = await screen.findByTestId(
          `admin-device-status-${REVOKED_DEVICE_ID}`,
        );
        expect(revoked).toHaveTextContent(dict['member.devices.state.revoked']);
        expect(revoked).toHaveAttribute('data-status', 'revoked');
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestMEM01_MemberPageNamesGrantSourceAndWindowInWords_${locale}`, async () => {
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      const source = await screen.findByTestId(`admin-grant-source-${SEEDED_GRANT_ID}`);
      expect(source).toHaveTextContent(
        dict['admin.memberDetail.grants.source.migration'],
      );
      expect(source).toHaveAttribute('data-source', 'migration');

      const grantWindow = screen.getByTestId(`admin-grant-window-${SEEDED_GRANT_ID}`);
      expect(grantWindow).toHaveTextContent(
        formatLocaleWithUtc(SEEDED_GRANT_FROM, locale),
      );
      expect(grantWindow).toHaveTextContent(
        formatLocaleWithUtc(SEEDED_GRANT_UNTIL, locale),
      );
    });

    it(`TestMEM01_DeviceListNamesEachDevicesMember_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/devices');
      // The ID line shows once the member record has been read.
      const memberId = await screen.findByTestId(
        `admin-device-member-id-${PRIMARY_DEVICE_ID}`,
      );
      expect(memberId).toHaveTextContent(PRIMARY_MEMBER_ID);
      const link = screen.getByTestId(`admin-device-member-link-${PRIMARY_DEVICE_ID}`);
      expect(link).toHaveTextContent('Member A');
      expect(link).toHaveAttribute('href', `/admin/members/${PRIMARY_MEMBER_ID}`);
      await assertAccessible(container);
    });

    it(`TestMEM01_DeviceListNamesAMemberWithNoNameByEmailOrInWords_${locale}`, async () => {
      let email: string | null = 'member-a@example.com';
      server.use(
        http.get('/api/v1/admin/members/:memberId', () => {
          const member = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDetail);
          member.display_name = null;
          member.email = email;
          return HttpResponse.json(member, {
            headers: { ETag: `"${member.resource_version}"` },
          });
        }),
      );
      renderAdmin(locale, '/admin/devices');
      await screen.findByTestId(`admin-device-member-id-${PRIMARY_DEVICE_ID}`);
      expect(
        screen.getByTestId(`admin-device-member-link-${PRIMARY_DEVICE_ID}`),
      ).toHaveTextContent('member-a@example.com');

      email = null;
      renderAdmin(locale, '/admin/devices');
      await screen.findByTestId(`admin-device-member-id-${PRIMARY_DEVICE_ID}`);
      const link: HTMLElement = screen.getByTestId(
        `admin-device-member-link-${PRIMARY_DEVICE_ID}`,
      );
      expect(link.textContent).toBe(dict['admin.members.noName']);
    });

    it(`TestMEM01_DeviceListFilteredToAMemberSaysWhose_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAdmin(
        locale,
        `/admin/devices?member_id=${PRIMARY_MEMBER_ID}`,
      );
      const scope = await screen.findByTestId('admin-devices-member-scope');
      expect(scope).toHaveTextContent(
        dict['admin.devices.memberScope'].replace('{name}', 'Member A'),
      );
      const link: HTMLElement = screen.getByTestId('admin-devices-member-scope-link');
      expect(link).toHaveTextContent(dict['admin.devices.openMemberPage']);
      expect(link).toHaveAccessibleName(
        dict['admin.devices.openMemberPageFor'].replace('{name}', 'Member A'),
      );
      expect(link).toHaveAttribute('href', `/admin/members/${PRIMARY_MEMBER_ID}`);
      await assertAccessible(container);

      // Clearing the filter lists every member's devices and drops the line.
      await user.click(screen.getByTestId('admin-devices-clear-filters-btn'));
      await waitFor(() =>
        expect(screen.queryByTestId('admin-devices-member-scope')).toBeNull(),
      );
    });

    it(`TestMEM01_DeviceListFilteredToAnUnknownMemberSaysSo_${locale}`, async () => {
      const unknownMember = '6f1d2c3b-4a5e-4f60-8a71-92b3c4d5e6f7';
      renderAdmin(locale, `/admin/devices?member_id=${unknownMember}`);
      const scope = await screen.findByTestId('admin-devices-member-scope');
      expect(scope).toHaveTextContent(dict['admin.devices.memberScopeUnknown']);
      expect(screen.queryByTestId('admin-devices-member-scope-link')).toBeNull();
      expect(await screen.findByTestId('admin-devices-empty-row')).toHaveTextContent(
        dict['admin.devices.empty'],
      );
    });
  }
});
