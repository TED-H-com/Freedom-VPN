import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import {
  apiClient,
  buildAdminOverviewViewModel,
  type MemberListResponse,
  type NodeListResponse,
  type ReleaseItem,
} from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { ALL_PAGES_MAX_PAGES } from '../../lib/allPages';
import {
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  PRIMARY_GROUP_ID,
  PRIMARY_RELEASE_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Pickers and the overview counts read every page of a list, not only the
// first. Control pages these lists 50 at a time by default, so a group,
// release or policy on a later page would otherwise be missing from the form,
// and the overview would undercount nodes and members.

const PAGE_TWO = 'page-two-cursor';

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

interface Asked {
  cursor: string | null;
  limit: string | null;
}

// Serves the first list on the first page and the second list after it.
function serveTwoPages<T extends object>(
  endpoint: string,
  first: T[],
  second: T[],
  extra: object = {},
): Asked[] {
  const asked: Asked[] = [];
  server.use(
    http.get(endpoint, ({ request }) => {
      const url = new URL(request.url);
      const cursor = url.searchParams.get('cursor');
      asked.push({ cursor, limit: url.searchParams.get('limit') });
      return HttpResponse.json(
        cursor === PAGE_TWO
          ? { ...extra, items: second, next_cursor: null }
          : { ...extra, items: first, next_cursor: PAGE_TWO },
      );
    }),
  );
  return asked;
}

function uuidFor(n: number): string {
  return `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
}

afterEach(() => {
  cleanup();
});

describe('admin lists read every page', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    it(`Test5_AdminOverviewCountsNodesAndMembersOnEveryPage_${locale}`, async () => {
      setMockPersona('admin');
      const nodes = await apiClient.listNodes();
      const members = await apiClient.listMembers();
      const moreNodes = nodes.items.map((n, i) => ({ ...n, node_id: uuidFor(100 + i) }));
      const moreMembers = members.items.map((m, i) => ({
        ...m,
        member_id: uuidFor(200 + i),
      }));
      const nodeAsks = serveTwoPages('/api/v1/admin/nodes', nodes.items, moreNodes);
      const memberAsks = serveTwoPages(
        '/api/v1/admin/members',
        members.items,
        moreMembers,
      );

      const expected = buildAdminOverviewViewModel(
        { items: [...nodes.items, ...moreNodes], next_cursor: null } as NodeListResponse,
        {
          items: [...members.items, ...moreMembers],
          next_cursor: null,
        } as MemberListResponse,
      );
      expect(expected.total_nodes_count).toBe(nodes.items.length * 2);

      const { container } = renderAt(locale, '/admin');
      const exits = await screen.findByTestId('card-available-exits');
      expect(exits.querySelector('.stat-value')?.textContent).toBe(
        `${expected.available_exits_count} / ${expected.total_nodes_count}`,
      );
      expect(
        screen.getByTestId('card-members').querySelector('.stat-value')?.textContent,
      ).toBe(String(expected.active_members_count));
      expect(
        screen.getByTestId('card-control-status').querySelector('.stat-value')
          ?.textContent,
      ).toBe(String(expected.control_online_count));

      expect(nodeAsks).toEqual([
        { cursor: null, limit: '100' },
        { cursor: PAGE_TWO, limit: '100' },
      ]);
      expect(memberAsks).toEqual([
        { cursor: null, limit: '100' },
        { cursor: PAGE_TWO, limit: '100' },
      ]);
      expect(screen.queryByTestId('admin-overview-nodes-cut-short')).toBeNull();
      expect(screen.queryByTestId('admin-overview-members-cut-short')).toBeNull();
      expect(document.body.textContent).not.toContain(PAGE_TWO);
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, dict] of [
    ['en', en],
    ['zh-TW', zhTW],
  ] as const) {
    it(`Test5_AdminOverviewSaysWhenTheNodeListIsCutShort_${locale}`, async () => {
      setMockPersona('admin');
      const nodes = await apiClient.listNodes();
      let pages = 0;
      server.use(
        http.get('/api/v1/admin/nodes', () => {
          pages += 1;
          // A list longer than the portal reads: every page names another.
          return HttpResponse.json({ items: nodes.items, next_cursor: `more${pages}` });
        }),
      );
      const { container } = renderAt(locale, '/admin');
      const note = await screen.findByTestId('admin-overview-nodes-cut-short');
      const shown = nodes.items.length * ALL_PAGES_MAX_PAGES;
      expect(note.textContent).toBe(
        dict['admin.overview.nodesCutShort'].replace('{count}', String(shown)),
      );
      expect(pages).toBe(ALL_PAGES_MAX_PAGES);
      expect(screen.queryByTestId('admin-overview-members-cut-short')).toBeNull();
      expect(document.body.textContent).not.toMatch(/more\d+/);
      await assertAccessible(container);
    }, 20000);
  }

  it('TestD057_AddNodeOffersAGroupFromTheSecondPage', async () => {
    setMockPersona('admin');
    const groups = createInitialMockState().groups;
    const first = groups.filter((g) => g.group_id === PRIMARY_GROUP_ID);
    const second = groups.filter((g) => g.group_id === SECONDARY_GROUP_ID);
    expect(first).toHaveLength(1);
    expect(second).toHaveLength(1);
    const asks = serveTwoPages('/api/v1/admin/groups', first, second);

    renderAt('en', '/admin/nodes/new');
    await screen.findByTestId(`enr-group-${SECONDARY_GROUP_ID}`);
    expect(screen.getByTestId(`enr-group-${PRIMARY_GROUP_ID}`)).toBeInTheDocument();
    expect(asks.map((a) => a.cursor)).toEqual([null, PAGE_TWO]);
  }, 20000);

  it('TestUPD_FleetUpdateOffersAnApprovedReleaseFromTheSecondPage', async () => {
    setMockPersona('admin');
    const list = createInitialMockState().releaseList;
    const first = list.items
      .filter((r) => r.release_id === PRIMARY_RELEASE_ID)
      .map((r) => ({ ...r, support_state: 'not_approved' as const }));
    const second = list.items
      .filter((r) => r.release_id === FALLBACK_RELEASE_ID)
      .map((r) => ({ ...r, support_state: 'approved' as const }));
    expect(first).toHaveLength(1);
    expect(second).toHaveLength(1);
    const asks = serveTwoPages<ReleaseItem>('/api/v1/admin/releases', first, second, {
      fleet: list.fleet,
    });

    renderAt('en', '/admin/updates');
    const select = await screen.findByTestId('target-release-select');
    await waitFor(() => expect(select).toHaveValue(FALLBACK_RELEASE_ID));
    expect(select.querySelectorAll('option')).toHaveLength(1);
    expect(screen.queryByTestId('no-approved-release-note')).toBeNull();
    expect(asks.map((a) => a.cursor)).toEqual([null, PAGE_TWO]);
  }, 20000);

  it('TestFUP_FairUsePageFindsItsPolicyOnTheSecondPage', async () => {
    setMockPersona('admin');
    const policies = await apiClient.listPolicies();
    const first = policies.items.filter((d) => d.type !== 'fair_use');
    const second = policies.items.filter((d) => d.type === 'fair_use');
    expect(first.length).toBeGreaterThan(0);
    expect(second).toHaveLength(1);
    const asks = serveTwoPages('/api/v1/admin/policies', first, second);

    renderAt('en', '/admin/policies/fup');
    await screen.findByTestId('fup-tiers-table');
    expect(screen.queryByTestId('fup-no-policy-note')).toBeNull();
    expect(screen.queryByTestId('fup-code-input')).toBeNull();
    expect(asks.map((a) => a.cursor)).toEqual([null, PAGE_TWO]);
  }, 20000);
});
