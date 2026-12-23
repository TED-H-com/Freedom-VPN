import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { MemberListResponse } from '../../api';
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
// language, finds the member to filter by from a name, email address or ID,
// says whose devices it shows when filtered to one member, and its status
// filter offers the contract statuses in words. The member page names where
// each manual access grant came from and shows its window in the operator's
// local format next to the UTC time, as other admin pages do.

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

const OTHER_MEMBER_ID = '0b9f6a10-0000-4000-8000-00000000c002';
const MEMBERS_TOKEN = 'opaque-cursor-token-c3e1';

type MemberItem = MemberListResponse['items'][number];

function memberItem(id: string, name: string | null, email: string | null): MemberItem {
  const base = CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList.items[0];
  if (base === undefined) {
    throw new Error('the mock data has no member');
  }
  return { ...structuredClone(base), member_id: id, display_name: name, email };
}

/**
 * Serves the given members as control's member list. With endless set, every
 * page hands back the same page token, so a reader stops before the end.
 */
function serveMemberList(items: MemberItem[], endless = false): void {
  server.use(
    http.get('/api/v1/admin/members', ({ request }) => {
      const cursor = new URL(request.url).searchParams.get('cursor');
      return HttpResponse.json({
        items: cursor === null ? items : [],
        next_cursor: endless ? MEMBERS_TOKEN : null,
      });
    }),
  );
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

    it(`TestAT02_MemberSearchPreservesActivityFiltersAndLocalTimes_${locale}`, async () => {
      setMockDeviceStatesForRevision12();
      const capture = captureDeviceQueries();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/devices?connections_only=true&traffic_only=true');
        const filter = await screen.findByTestId('admin-devices-member-filter');
        await user.type(filter, 'member a{Enter}');
        await waitFor(() =>
          expect(capture.sent.at(-1)?.get('member_id')).toBe(PRIMARY_MEMBER_ID),
        );
        expect(capture.sent.at(-1)?.get('connections_only')).toBe('true');
        expect(capture.sent.at(-1)?.get('traffic_only')).toBe('true');
        const row = await screen.findByTestId(`admin-device-row-${PRIMARY_DEVICE_ID}`);
        const table = screen.getByRole('table', { name: dict['nav.admin.devices'] });
        expect(within(table).getAllByRole('columnheader')).toHaveLength(6);
        expect(within(row).getAllByRole('cell')).toHaveLength(6);
        expect(within(row).getByRole('link', { name: 'TEST member' })).toHaveAttribute(
          'href',
          `/admin/members/${PRIMARY_MEMBER_ID}`,
        );
        expect(
          within(row).getByTestId(`admin-peer-observation-${PRIMARY_DEVICE_ID}`)
            .textContent,
        ).toContain(formatLocaleWithUtc('2026-10-27T10:12:00Z', locale));
        expect(row.textContent).toContain(
          formatLocaleWithUtc('2026-10-27T10:15:00Z', locale),
        );
      } finally {
        capture.stop();
      }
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

    it(`TestMEM01_DeviceListFindsAMemberByNameOrEmail_${locale}`, async () => {
      const capture = captureDeviceQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/devices');
        await screen.findByTestId('admin-devices-list-page');
        const filter: HTMLElement = screen.getByTestId('admin-devices-member-filter');
        expect(filter).toHaveAccessibleName(dict['admin.devices.filter.member']);

        // A name, in any case, filters the list to the one member it fits.
        await user.type(filter, 'member a');
        await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
        const scope = await screen.findByTestId('admin-devices-member-scope');
        expect(scope).toHaveTextContent(
          dict['admin.devices.memberScope'].replace('{name}', 'Member A'),
        );
        expect(filter).toHaveValue(PRIMARY_MEMBER_ID);
        await waitFor(() =>
          expect(capture.sent.some((q) => q.get('member_id') === PRIMARY_MEMBER_ID)).toBe(
            true,
          ),
        );
        // The typed name never reaches control as a member ID.
        for (const query of capture.sent) {
          expect([null, PRIMARY_MEMBER_ID]).toContain(query.get('member_id'));
        }
        expect(screen.queryByTestId('admin-devices-member-matches')).toBeNull();
        await assertAccessible(container);

        // So does part of an email address.
        await user.click(screen.getByTestId('admin-devices-clear-filters-btn'));
        await waitFor(() =>
          expect(screen.queryByTestId('admin-devices-member-scope')).toBeNull(),
        );
        await user.type(filter, 'MEMBER-A@example');
        await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
        expect(await screen.findByTestId('admin-devices-member-scope')).toHaveTextContent(
          dict['admin.devices.memberScope'].replace('{name}', 'Member A'),
        );
        expect(filter).toHaveValue(PRIMARY_MEMBER_ID);
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestMEM01_DeviceListMemberFilterOffersAChoiceOrSaysNoneMatch_${locale}`, async () => {
      serveMemberList([
        memberItem(PRIMARY_MEMBER_ID, 'Member A', 'member-a@example.com'),
        memberItem(OTHER_MEMBER_ID, null, 'member-desk@example.com'),
      ]);
      const capture = captureDeviceQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/devices');
        await screen.findByTestId('admin-devices-list-page');
        const filter: HTMLElement = screen.getByTestId('admin-devices-member-filter');

        // Text that fits two members offers both and filters nothing yet.
        await user.type(filter, 'member');
        await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
        const summary = await screen.findByTestId('admin-devices-member-matches-summary');
        expect(summary).toHaveTextContent(
          dict['admin.devices.filter.pickMember'].replace('{count}', '2'),
        );
        expect(
          screen.getByTestId(`admin-devices-member-match-${OTHER_MEMBER_ID}`),
        ).toHaveTextContent('member-desk@example.com');
        const pickOther: HTMLElement = screen.getByTestId(
          `admin-devices-pick-member-${OTHER_MEMBER_ID}`,
        );
        expect(pickOther).toHaveTextContent(dict['admin.devices.filter.showDevices']);
        expect(pickOther).toHaveAccessibleName(
          dict['admin.devices.filter.showDevicesOf'].replace(
            '{name}',
            'member-desk@example.com',
          ),
        );
        expect(screen.queryByTestId('admin-devices-member-matches-cut-short')).toBeNull();
        expect(screen.queryByTestId('admin-devices-member-scope')).toBeNull();
        await assertAccessible(container);

        // Picking one filters the list to that member and drops the choice.
        await user.click(
          screen.getByTestId(`admin-devices-pick-member-${PRIMARY_MEMBER_ID}`),
        );
        expect(await screen.findByTestId('admin-devices-member-scope')).toHaveTextContent(
          dict['admin.devices.memberScope'].replace('{name}', 'Member A'),
        );
        expect(screen.queryByTestId('admin-devices-member-matches')).toBeNull();
        expect(filter).toHaveValue(PRIMARY_MEMBER_ID);

        // Text no member fits says so and leaves the list as it was.
        await user.clear(filter);
        await user.type(filter, 'nobody-here');
        await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
        expect(
          await screen.findByTestId('admin-devices-member-matches-summary'),
        ).toHaveTextContent(dict['admin.devices.filter.noMemberMatch']);
        expect(
          screen.queryByTestId(`admin-devices-pick-member-${PRIMARY_MEMBER_ID}`),
        ).toBeNull();
        expect(screen.getByTestId('admin-devices-member-scope')).toHaveTextContent(
          dict['admin.devices.memberScope'].replace('{name}', 'Member A'),
        );
        for (const query of capture.sent) {
          expect([null, PRIMARY_MEMBER_ID]).toContain(query.get('member_id'));
        }
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestMEM01_DeviceListMemberFilterSaysWhenItReadOnlyPartOfTheList_${locale}`, async () => {
      serveMemberList([memberItem(PRIMARY_MEMBER_ID, 'Member A', null)], true);
      const user = userEvent.setup();
      renderAdmin(locale, '/admin/devices');
      await screen.findByTestId('admin-devices-list-page');
      const filter: HTMLElement = screen.getByTestId('admin-devices-member-filter');

      // One match in a list read only in part is offered, not taken as the
      // member, because a member on an unread page may fit as well.
      await user.type(filter, 'Member A');
      await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
      expect(
        await screen.findByTestId('admin-devices-member-matches-cut-short'),
      ).toHaveTextContent(
        dict['admin.devices.filter.findCutShort'].replace('{read}', '1'),
      );
      expect(
        screen.getByTestId('admin-devices-member-matches-summary'),
      ).toHaveTextContent(
        dict['admin.devices.filter.pickMember'].replace('{count}', '1'),
      );
      expect(
        screen.getByTestId(`admin-devices-pick-member-${PRIMARY_MEMBER_ID}`),
      ).toBeInTheDocument();
      expect(screen.queryByTestId('admin-devices-member-scope')).toBeNull();
      expect(filter).toHaveValue('Member A');
    }, 15000);

    it(`TestMEM01_DeviceListMemberFilterShowsWhyItCouldNotLook_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/members', () =>
          HttpResponse.json(
            {
              error: {
                code: 'INTERNAL_ERROR',
                message: 'Internal error.',
                request_id: 'd8e2b8f3-4a5e-4f6b-8c7d-8e9f0a1b2c4f',
                retryable: false,
                details: {},
              },
            },
            { status: 500 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderAdmin(locale, '/admin/devices');
      await screen.findByTestId('admin-devices-list-page');
      await user.type(screen.getByTestId('admin-devices-member-filter'), 'Member A');
      await user.click(screen.getByTestId('admin-devices-apply-member-filter'));
      expect(await screen.findByTestId('admin-devices-member-find-error')).toBeVisible();
      expect(screen.queryByTestId('admin-devices-member-matches')).toBeNull();
      expect(screen.getByTestId('admin-devices-apply-member-filter')).toBeEnabled();
    }, 15000);
  }
});
