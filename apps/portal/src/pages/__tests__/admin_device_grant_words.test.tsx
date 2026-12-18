import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import {
  FENCED_PENDING_DEVICE_ID,
  REVOKED_DEVICE_ID,
  setMockDeviceStatesForRevision12,
  setMockPersona,
} from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The device list names each device's status in the operator's language and
// its status filter offers the contract statuses in words. The member page
// names where each manual access grant came from and shows its window in
// the operator's local format next to the UTC time, as other admin pages do.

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

      // The page's own text is compared as it is, because the local format
      // can hold a thin space that toHaveTextContent would turn into a space.
      const grantWindow = screen.getByTestId(`admin-grant-window-${SEEDED_GRANT_ID}`);
      expect(grantWindow.textContent).toContain(
        formatLocaleWithUtc(SEEDED_GRANT_FROM, locale),
      );
      expect(grantWindow.textContent).toContain(
        formatLocaleWithUtc(SEEDED_GRANT_UNTIL, locale),
      );
    });
  }
});
