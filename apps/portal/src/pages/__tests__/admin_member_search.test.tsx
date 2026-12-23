import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { MemberListResponse } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// An admin finds a member to suspend, grant access to or check by name, email
// address or member ID (§18.1). Control pages the member list and has no
// member search, so a search reads every member that fits the access state
// filter before it matches. A search of the shown page alone would miss a
// member on a later page and still say that nothing matched.

const NEAR_ID = '0b9f6a10-0000-4000-8000-00000000b001';
const OTHER_ID = '0b9f6a10-0000-4000-8000-00000000b002';
const FAR_ID = '0b9f6a10-0000-4000-8000-00000000b003';
const ALL_IDS = [NEAR_ID, OTHER_ID, FAR_ID];
const TOKEN = 'opaque-cursor-token-7d42';

type MemberItem = MemberListResponse['items'][number];

function only<T>(value: T | undefined): T {
  if (value === undefined) {
    throw new Error('the mock data has no such item');
  }
  return value;
}

function member(
  id: string,
  name: string | null,
  email: string | null,
  state: MemberItem['entitlement']['state'] = 'active',
): MemberItem {
  const base = structuredClone(only(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList.items[0]));
  return {
    ...base,
    member_id: id,
    display_name: name,
    email,
    entitlement: { ...base.entitlement, state },
  };
}

const FIRST_PAGE = [
  member(NEAR_ID, 'Ana Lima', 'ana@example.com'),
  member(OTHER_ID, null, 'billing-desk@example.com', 'suspended'),
];
const SECOND_PAGE = [member(FAR_ID, 'Harbor Wong', null, 'suspended')];

type Ask = { state: string | null; cursor: string | null; limit: string | null };

/**
 * Serves two members on the first page and a third behind a page token. With
 * endless set, the second page hands back the token control already returned,
 * so a reader that follows it never reaches the end of the list.
 */
function serveMembers(endless = false): Ask[] {
  const asks: Ask[] = [];
  server.use(
    http.get('/api/v1/admin/members', ({ request }) => {
      const params = new URL(request.url).searchParams;
      const state = params.get('entitlement_state');
      const cursor = params.get('cursor');
      asks.push({ state, cursor, limit: params.get('limit') });
      const fits = (m: MemberItem) => state === null || m.entitlement.state === state;
      if (cursor === TOKEN) {
        return HttpResponse.json({
          items: SECOND_PAGE.filter(fits),
          next_cursor: endless ? TOKEN : null,
        });
      }
      return HttpResponse.json({ items: FIRST_PAGE.filter(fits), next_cursor: TOKEN });
    }),
  );
  return asks;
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
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

function shownMemberIds(): string[] {
  return ALL_IDS.filter((id) => screen.queryByTestId(`member-row-${id}`) !== null);
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin member search', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestMEM01_SearchFindsAMemberOnALaterPage_${locale}`, async () => {
      setMockPersona('admin');
      const asks = serveMembers();
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${NEAR_ID}`);
      expect(shownMemberIds()).toEqual([NEAR_ID, OTHER_ID]);
      expect(screen.getByTestId('members-pagination')).toBeInTheDocument();

      await user.type(
        screen.getByLabelText(dict['admin.members.filter.search']),
        'harbor',
      );
      await screen.findByTestId(`member-row-${FAR_ID}`);
      expect(shownMemberIds()).toEqual([FAR_ID]);
      expect(screen.getByTestId('members-search-scope').textContent).toBe(
        fill(dict['admin.members.searchScope'], { matched: 1, read: 3 }),
      );
      // The search shows every match at once, so there are no pages to turn.
      expect(screen.queryByTestId('members-pagination')).toBeNull();
      expect(asks).toContainEqual({ state: null, cursor: TOKEN, limit: '100' });
      expect(document.body.textContent).not.toContain(TOKEN);
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM01_SearchMatchesEmailAndMemberIdInAnyCase_${locale}`, async () => {
      setMockPersona('admin');
      serveMembers();
      const user = userEvent.setup();
      renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${NEAR_ID}`);
      const search = screen.getByLabelText(dict['admin.members.filter.search']);
      expect(search).toHaveAttribute(
        'placeholder',
        dict['admin.members.filter.searchPlaceholder'],
      );

      // A member with no name is found by email address.
      await user.type(search, 'Billing-Desk@');
      await waitFor(() => expect(shownMemberIds()).toEqual([OTHER_ID]));

      // A member with no email address is found by the end of their ID.
      await user.clear(search);
      await user.type(search, FAR_ID.slice(-6).toUpperCase());
      await waitFor(() => expect(shownMemberIds()).toEqual([FAR_ID]));

      // Clearing the search shows the first page again, with its pages.
      await user.clear(search);
      await waitFor(() => expect(shownMemberIds()).toEqual([NEAR_ID, OTHER_ID]));
      expect(screen.queryByTestId('members-search-scope')).toBeNull();
      expect(screen.getByTestId('members-pagination')).toBeInTheDocument();
    }, 20000);

    it(`TestMEM01_SearchThatMatchesNothingSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      serveMembers();
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${NEAR_ID}`);
      expect(screen.queryByTestId('members-empty-row')).toBeNull();

      await user.type(
        screen.getByLabelText(dict['admin.members.filter.search']),
        'zz-no-such',
      );
      const empty = await screen.findByTestId('members-empty-row');
      await waitFor(() =>
        expect(empty.getAttribute('data-empty')).toBe('admin.members.noMatch'),
      );
      expect(empty.textContent).toBe(dict['admin.members.noMatch']);
      expect(screen.getByTestId('members-search-scope').textContent).toBe(
        fill(dict['admin.members.searchScope'], { matched: 0, read: 3 }),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM01_SearchKeepsTheStateFilter_${locale}`, async () => {
      setMockPersona('admin');
      const asks = serveMembers();
      const user = userEvent.setup();
      renderAt(locale, '/admin/members?entitlement_state=suspended');
      await screen.findByTestId(`member-row-${OTHER_ID}`);
      expect(shownMemberIds()).toEqual([OTHER_ID]);

      // Ana is active, so a search among suspended members does not find her.
      await user.type(screen.getByLabelText(dict['admin.members.filter.search']), 'a');
      await screen.findByTestId(`member-row-${FAR_ID}`);
      expect(shownMemberIds()).toEqual([OTHER_ID, FAR_ID]);
      expect(asks.every((ask) => ask.state === 'suspended')).toBe(true);
      expect(asks).toContainEqual({ state: 'suspended', cursor: TOKEN, limit: '100' });
    }, 20000);

    it(`TestMEM01_SearchThatCouldNotReadEveryMemberSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      serveMembers(true);
      const user = userEvent.setup();
      renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${NEAR_ID}`);
      await user.type(
        screen.getByLabelText(dict['admin.members.filter.search']),
        'harbor',
      );
      await screen.findByTestId(`member-row-${FAR_ID}`);
      expect(screen.getByTestId('members-search-scope').textContent).toBe(
        fill(dict['admin.members.searchCutShort'], { read: 3, matched: 1 }),
      );
      expect(document.body.textContent).not.toContain(TOKEN);
    }, 20000);
  }
});
