import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { MemberListResponse } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The overview counts suspended and expired members together. Its member card
// opens the member list already filtered to each, and the list keeps its
// access state filter in the address, so a filtered list can be reloaded or
// shared. A change of filter starts again from the first page, since a page
// token belongs to the filter it was made for.

const ACTIVE_ID = '0b9f6a10-0000-4000-8000-00000000a001';
const SUSPENDED_ID = '0b9f6a10-0000-4000-8000-00000000a002';
const EXPIRED_ID = '0b9f6a10-0000-4000-8000-00000000a003';
const LATER_ID = '0b9f6a10-0000-4000-8000-00000000a004';
const ALL_IDS = [ACTIVE_ID, SUSPENDED_ID, EXPIRED_ID, LATER_ID];
const TOKEN = 'opaque-cursor-token-3b19';

type MemberItem = MemberListResponse['items'][number];

function only<T>(value: T | undefined): T {
  if (value === undefined) {
    throw new Error('the mock data has no such item');
  }
  return value;
}

function member(id: string, state: MemberItem['entitlement']['state']): MemberItem {
  const base = structuredClone(only(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList.items[0]));
  return { ...base, member_id: id, entitlement: { ...base.entitlement, state } };
}

const FIRST_PAGE = [
  member(ACTIVE_ID, 'active'),
  member(SUSPENDED_ID, 'suspended'),
  member(EXPIRED_ID, 'expired'),
];

type Ask = { state: string | null; cursor: string | null };

/** Serves three members and, when asked to page, a fourth on a second page. */
function serveMembers(paged: boolean): Ask[] {
  const asks: Ask[] = [];
  server.use(
    http.get('/api/v1/admin/members', ({ request }) => {
      const params = new URL(request.url).searchParams;
      const state = params.get('entitlement_state');
      const cursor = params.get('cursor');
      asks.push({ state, cursor });
      if (cursor === TOKEN) {
        return HttpResponse.json({
          items: [member(LATER_ID, 'active')],
          next_cursor: null,
        });
      }
      const items = FIRST_PAGE.filter(
        (m) => state === null || m.entitlement.state === state,
      );
      return HttpResponse.json({
        items,
        next_cursor: paged && state === null ? TOKEN : null,
      });
    }),
  );
  return asks;
}

function AddressProbe() {
  const location = useLocation();
  return (
    <output hidden data-testid="address-probe">
      {location.pathname + location.search}
    </output>
  );
}

function renderAt(locale: Locale, path: string) {
  cleanup();
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
            <AddressProbe />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function shownMemberIds(): string[] {
  return ALL_IDS.filter((id) => screen.queryByTestId(`member-row-${id}`) !== null);
}

function stateFilterValue(): string {
  const select = document.getElementById('member-state-filter');
  if (!(select instanceof HTMLSelectElement)) {
    throw new Error('no member state filter');
  }
  return select.value;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('member list state filter in the address', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestMEM01_MembersCardOpensSuspendedAndExpiredMembers_${locale}`, async () => {
      setMockPersona('admin');
      const asks = serveMembers(false);
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin');
      const card = await screen.findByTestId('card-members');
      await user.click(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goSuspended']} →`,
        }),
      );
      await screen.findByTestId(`member-row-${SUSPENDED_ID}`);
      expect(shownMemberIds()).toEqual([SUSPENDED_ID]);
      expect(stateFilterValue()).toBe('suspended');
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/members?entitlement_state=suspended',
      );
      expect(asks).toContainEqual({ state: 'suspended', cursor: null });
      await assertAccessible(container);

      renderAt(locale, '/admin');
      const again = await screen.findByTestId('card-members');
      await user.click(
        within(again).getByRole('link', {
          name: `${dict['admin.overview.link.goExpired']} →`,
        }),
      );
      await screen.findByTestId(`member-row-${EXPIRED_ID}`);
      expect(shownMemberIds()).toEqual([EXPIRED_ID]);
      expect(stateFilterValue()).toBe('expired');
    }, 20000);

    it(`TestMEM01_ChangingTheStateFilterChangesTheAddress_${locale}`, async () => {
      setMockPersona('admin');
      serveMembers(false);
      const user = userEvent.setup();
      renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${ACTIVE_ID}`);
      expect(shownMemberIds()).toEqual([ACTIVE_ID, SUSPENDED_ID, EXPIRED_ID]);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.members.filter.state']),
        'expired',
      );
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/members?entitlement_state=expired',
      );
      await screen.findByTestId(`member-row-${EXPIRED_ID}`);
      expect(shownMemberIds()).toEqual([EXPIRED_ID]);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.members.filter.state']),
        'all',
      );
      expect(screen.getByTestId('address-probe').textContent).toBe('/admin/members');
      await screen.findByTestId(`member-row-${ACTIVE_ID}`);
      expect(shownMemberIds()).toEqual([ACTIVE_ID, SUSPENDED_ID, EXPIRED_ID]);
    }, 20000);

    it(`TestMEM01_AnUnknownStateInTheAddressIsIgnored_${locale}`, async () => {
      setMockPersona('admin');
      const asks = serveMembers(false);
      const { container } = renderAt(locale, '/admin/members?entitlement_state=gone');
      await screen.findByTestId(`member-row-${ACTIVE_ID}`);
      expect(shownMemberIds()).toEqual([ACTIVE_ID, SUSPENDED_ID, EXPIRED_ID]);
      expect(stateFilterValue()).toBe('all');
      expect(asks.every((ask) => ask.state === null)).toBe(true);
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM01_AFilterChangeStartsFromTheFirstPage_${locale}`, async () => {
      setMockPersona('admin');
      const asks = serveMembers(true);
      const user = userEvent.setup();
      renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${ACTIVE_ID}`);
      await user.click(screen.getByTestId('members-next-page-btn'));
      await screen.findByTestId(`member-row-${LATER_ID}`);
      expect(asks).toContainEqual({ state: null, cursor: TOKEN });

      await user.selectOptions(
        screen.getByLabelText(dict['admin.members.filter.state']),
        'suspended',
      );
      await screen.findByTestId(`member-row-${SUSPENDED_ID}`);
      expect(shownMemberIds()).toEqual([SUSPENDED_ID]);
      expect(asks[asks.length - 1]).toEqual({ state: 'suspended', cursor: null });
      expect(screen.queryByTestId('members-pagination')).toBeNull();
      expect(document.body.textContent).not.toContain(TOKEN);
    }, 20000);
  }
});
