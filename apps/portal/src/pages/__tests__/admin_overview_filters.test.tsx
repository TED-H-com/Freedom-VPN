import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { apiClient, type NodeSummaryItem } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  OFFLINE_NODE_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The overview counts nodes that are offline, report late, failed their
// isolation check or are not yet set up. Each of those cards opens the node
// list already filtered to the nodes it counts, so the operator does not have
// to find them again by hand. The filters live in the address, and the list
// tells which nodes need attention with the same test the overview counts by.

const TOKEN = 'opaque-cursor-token-7a40';
const FAR_NODE_ID = 'a0b1c2d3-0000-4000-8000-00000000fa11';
const ALL_NODE_IDS = [PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID, OFFLINE_NODE_ID];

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

function shownNodeIds(): string[] {
  return ALL_NODE_IDS.concat(FAR_NODE_ID).filter(
    (id) => screen.queryByTestId(`node-row-${id}`) !== null,
  );
}

function selectValue(id: string): string {
  const select = document.getElementById(id);
  if (!(select instanceof HTMLSelectElement)) {
    throw new Error(`no select with id ${id}`);
  }
  return select.value;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('overview cards open the node list filtered to what they count', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_SafetyCardOpensTheNodesThatFailedTheCheck_${locale}`, async () => {
      setMockPersona('admin');
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin');
      const card = await screen.findByTestId('card-safety-failed');
      const counted = card.querySelector('.stat-value')?.textContent;
      expect(counted).toBe('1');

      await user.click(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goSafetyNodes']} →`,
        }),
      );
      await screen.findByTestId(`node-row-${SAFETY_FAILED_NODE_ID}`);
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]);
      expect(String(shownNodeIds().length)).toBe(counted);
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/nodes?attention=safety',
      );
      expect(selectValue('node-attention-filter')).toBe('safety');
      expect(screen.getByTestId('nodes-search-scope').textContent).toBe(
        fill(dict['admin.nodes.searchScope'], {
          matched: 1,
          read: ALL_NODE_IDS.length,
        }),
      );
      expect(screen.queryByTestId('nodes-pagination')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_ControlCardOpensOfflineAndLateNodes_${locale}`, async () => {
      setMockPersona('admin');
      const user = userEvent.setup();
      renderAt(locale, '/admin');
      const card = await screen.findByTestId('card-control-status');

      await user.click(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goOffline']} →`,
        }),
      );
      await screen.findByTestId(`node-row-${OFFLINE_NODE_ID}`);
      expect(shownNodeIds()).toEqual([OFFLINE_NODE_ID]);
      expect(selectValue('node-ctrl-filter')).toBe('offline');

      // Control filters by status, so only the offline node comes back. The
      // mock has no node that reports late, so that list says none fits.
      renderAt(locale, '/admin');
      const again = await screen.findByTestId('card-control-status');
      await user.click(
        within(again).getByRole('link', {
          name: `${dict['admin.overview.link.goLate']} →`,
        }),
      );
      await screen.findByText(dict['admin.nodes.noneInFilters']);
      expect(shownNodeIds()).toEqual([]);
      expect(selectValue('node-ctrl-filter')).toBe('stale');
    }, 20000);

    it(`TestNODE01_SetupCardOpensTheNodesNotYetSetUp_${locale}`, async () => {
      setMockPersona('admin');
      setMockNodeOverride(OFFLINE_NODE_ID, { provisioning_state: 'failed' });
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin');
      const card = await screen.findByTestId('card-enrollments-pending');
      expect(card.querySelector('.stat-value')?.textContent).toBe('1');

      await user.click(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goSetupNodes']} →`,
        }),
      );
      await screen.findByTestId(`node-row-${OFFLINE_NODE_ID}`);
      expect(shownNodeIds()).toEqual([OFFLINE_NODE_ID]);
      expect(selectValue('node-attention-filter')).toBe('setup');
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_ChangingAFilterChangesTheAddress_${locale}`, async () => {
      setMockPersona('admin');
      const user = userEvent.setup();
      renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.attention']),
        'safety',
      );
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/nodes?attention=safety',
      );
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.control']),
        'offline',
      );
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/nodes?attention=safety&control_status=offline',
      );
      await screen.findByText(dict['admin.nodes.noneInFilters']);

      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.attention']),
        'all',
      );
      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.control']),
        'all',
      );
      expect(screen.getByTestId('address-probe').textContent).toBe('/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
    }, 20000);

    it(`TestNODE01_AnAddressValueTheListDoesNotKnowIsIgnored_${locale}`, async () => {
      setMockPersona('admin');
      renderAt(locale, '/admin/nodes?attention=everything&control_status=gone');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
      expect(selectValue('node-attention-filter')).toBe('all');
      expect(selectValue('node-ctrl-filter')).toBe('all');
      expect(screen.queryByTestId('nodes-search-scope')).toBeNull();
    }, 20000);

    it(`TestNODE01_AttentionFilterReadsEveryPage_${locale}`, async () => {
      setMockPersona('admin');
      const first = await apiClient.listNodes();
      const base = only(first.items.find((n) => n.node_id === PRIMARY_NODE_ID));
      const far: NodeSummaryItem = {
        ...base,
        node_id: FAR_NODE_ID,
        name: 'Harbor far exit',
        safety_status: 'expired',
      };
      const cursors: Array<string | null> = [];
      server.use(
        http.get('/api/v1/admin/nodes', ({ request }) => {
          const cursor = new URL(request.url).searchParams.get('cursor');
          cursors.push(cursor);
          return HttpResponse.json(
            cursor === TOKEN
              ? { items: [far], next_cursor: null }
              : { items: first.items, next_cursor: TOKEN },
          );
        }),
      );
      const { container } = renderAt(locale, '/admin/nodes?attention=safety');
      await screen.findByTestId(`node-row-${FAR_NODE_ID}`);
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID, FAR_NODE_ID]);
      expect(cursors).toContain(TOKEN);
      expect(screen.queryByTestId('nodes-pagination')).toBeNull();
      expect(screen.getByTestId('nodes-search-scope').textContent).toBe(
        fill(dict['admin.nodes.searchScope'], {
          matched: 2,
          read: first.items.length + 1,
        }),
      );
      expect(document.body.textContent).not.toContain(TOKEN);
      await assertAccessible(container);
    }, 20000);
  }
});
