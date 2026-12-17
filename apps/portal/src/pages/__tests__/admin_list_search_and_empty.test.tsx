import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { apiClient, type NodeSummaryItem } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { ENTITLEMENT_STATES } from '../../lib/memberWords';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Control pages the node list and has no name search, so a search on the node
// list reads every node that fits the filters before it matches. A search of
// the shown page alone would miss a node on a later page and still say that
// nothing matched. Both lists also say in words when they are loading, could
// not load, or hold nothing: a fresh install has no nodes and no members yet.

const TOKEN = 'opaque-cursor-token-5c21';
const FAR_NODE_ID = 'a0b1c2d3-0000-4000-8000-00000000f00d';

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

function only<T>(value: T | undefined): T {
  if (value === undefined) {
    throw new Error('the mock data has no such item');
  }
  return value;
}

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

function unavailable() {
  const envelope = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.ErrorEnvelope);
  return HttpResponse.json(
    {
      error: {
        ...envelope.error,
        code: 'SERVICE_UNAVAILABLE',
        message: 'Unavailable in the test.',
        retryable: true,
        details: {},
      },
    },
    { status: 503 },
  );
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin node and member lists', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_SearchFindsANodeOnALaterPage_${locale}`, async () => {
      setMockPersona('admin');
      const first = await apiClient.listNodes();
      const base = only(first.items[0]);
      const far: NodeSummaryItem = {
        ...base,
        node_id: FAR_NODE_ID,
        name: 'Harbor far exit',
        region: 'Far region',
      };
      const requests: Array<{ cursor: string | null; limit: string | null }> = [];
      server.use(
        http.get('/api/v1/admin/nodes', ({ request }) => {
          const params = new URL(request.url).searchParams;
          const cursor = params.get('cursor');
          requests.push({ cursor, limit: params.get('limit') });
          return HttpResponse.json(
            cursor === TOKEN
              ? { items: [far], next_cursor: null }
              : { items: first.items, next_cursor: TOKEN },
          );
        }),
      );
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${base.node_id}`);
      expect(screen.queryByTestId(`node-row-${FAR_NODE_ID}`)).toBeNull();
      expect(screen.getByTestId('nodes-pagination')).toBeInTheDocument();

      await user.type(
        screen.getByLabelText(dict['admin.nodes.filter.search']),
        'harbor far',
      );
      await screen.findByTestId(`node-row-${FAR_NODE_ID}`);
      expect(screen.queryByTestId(`node-row-${base.node_id}`)).toBeNull();
      expect(screen.getByTestId('nodes-search-scope').textContent).toBe(
        fill(dict['admin.nodes.searchScope'], {
          matched: 1,
          read: first.items.length + 1,
        }),
      );
      expect(screen.queryByTestId('nodes-pagination')).toBeNull();
      expect(requests).toContainEqual({ cursor: TOKEN, limit: '100' });
      expect(document.body.textContent).not.toContain(TOKEN);
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_SearchThatMatchesNothingSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      const every = await apiClient.listNodes();
      expect(every.next_cursor).toBeNull();
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${only(every.items[0]).node_id}`);
      expect(screen.queryByTestId('nodes-empty-row')).toBeNull();

      await user.type(
        screen.getByLabelText(dict['admin.nodes.filter.search']),
        'zz-no-such',
      );
      const empty = await screen.findByTestId('nodes-empty-row');
      await waitFor(() =>
        expect(empty.getAttribute('data-empty')).toBe('admin.nodes.noMatch'),
      );
      expect(empty.textContent).toBe(dict['admin.nodes.noMatch']);
      expect(screen.getByTestId('nodes-search-scope').textContent).toBe(
        fill(dict['admin.nodes.searchScope'], { matched: 0, read: every.items.length }),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_SearchThatCouldNotReadEveryNodeSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      const first = await apiClient.listNodes();
      const base = only(first.items[0]);
      const far: NodeSummaryItem = {
        ...base,
        node_id: FAR_NODE_ID,
        name: 'Harbor far exit',
      };
      // The second page hands back the cursor control already returned, so
      // the reader stops there and says that it could not read every node.
      server.use(
        http.get('/api/v1/admin/nodes', ({ request }) => {
          const cursor = new URL(request.url).searchParams.get('cursor');
          return HttpResponse.json({
            items: cursor === TOKEN ? [far] : first.items,
            next_cursor: TOKEN,
          });
        }),
      );
      const user = userEvent.setup();
      renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${base.node_id}`);
      await user.type(
        screen.getByLabelText(dict['admin.nodes.filter.search']),
        'harbor far',
      );
      await screen.findByTestId(`node-row-${FAR_NODE_ID}`);
      expect(screen.getByTestId('nodes-search-scope').textContent).toBe(
        fill(dict['admin.nodes.searchCutShort'], {
          read: first.items.length + 1,
          matched: 1,
        }),
      );
      expect(document.body.textContent).not.toContain(TOKEN);
    }, 20000);

    it(`TestNODE01_FreshInstallSaysThereAreNoNodesYet_${locale}`, async () => {
      setMockPersona('admin');
      server.use(
        http.get('/api/v1/admin/nodes', () =>
          HttpResponse.json({ items: [], next_cursor: null }),
        ),
      );
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/nodes');
      const empty = await screen.findByTestId('nodes-empty-row');
      await waitFor(() =>
        expect(empty.getAttribute('data-empty')).toBe('admin.nodes.noneYet'),
      );
      expect(empty.textContent).toBe(dict['admin.nodes.noneYet']);
      await assertAccessible(container);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.publication']),
        'published',
      );
      await waitFor(() =>
        expect(screen.getByTestId('nodes-empty-row').textContent).toBe(
          dict['admin.nodes.noneInFilters'],
        ),
      );
    }, 20000);

    it(`TestNODE01_NodeListThatCouldNotLoadSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      server.use(http.get('/api/v1/admin/nodes', () => unavailable()));
      renderAt(locale, '/admin/nodes');
      await screen.findByTestId('admin-nodes-error');
      await waitFor(() =>
        expect(screen.getByTestId('nodes-empty-row').textContent).toBe(
          dict['admin.nodes.loadFailed'],
        ),
      );
    }, 20000);

    it(`TestMEM01_FreshInstallSaysThereAreNoMembersYet_${locale}`, async () => {
      setMockPersona('admin');
      server.use(
        http.get('/api/v1/admin/members', () =>
          HttpResponse.json({ items: [], next_cursor: null }),
        ),
      );
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/members');
      const empty = await screen.findByTestId('members-empty-row');
      await waitFor(() =>
        expect(empty.getAttribute('data-empty')).toBe('admin.members.noneYet'),
      );
      expect(empty.textContent).toBe(dict['admin.members.noneYet']);
      await assertAccessible(container);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.members.filter.state']),
        only(ENTITLEMENT_STATES[0])[0],
      );
      await waitFor(() =>
        expect(screen.getByTestId('members-empty-row').textContent).toBe(
          dict['admin.members.noneInState'],
        ),
      );
    }, 20000);

    it(`TestMEM01_MemberListThatCouldNotLoadSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      server.use(http.get('/api/v1/admin/members', () => unavailable()));
      renderAt(locale, '/admin/members');
      await screen.findByTestId('admin-members-error');
      await waitFor(() =>
        expect(screen.getByTestId('members-empty-row').textContent).toBe(
          dict['admin.members.loadFailed'],
        ),
      );
    }, 20000);

    it(`TestMEM01_MemberListWithMembersShowsNoEmptyRow_${locale}`, async () => {
      setMockPersona('admin');
      const members = await apiClient.listMembers();
      renderAt(locale, '/admin/members');
      await screen.findByTestId(`member-row-${only(members.items[0]).member_id}`);
      expect(screen.queryByTestId('members-empty-row')).toBeNull();
    }, 20000);
  }
});
