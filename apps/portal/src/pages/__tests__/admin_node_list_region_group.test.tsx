import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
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
  PRIMARY_GROUP_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The spec's node list offers filters. Besides the publication setting,
// control status, node state and the overview's attention filters, the list
// filters by region and by allowed member group. Control matches a region
// exactly, so the list sends it; control has no group filter, so the list
// reads every node that fits the other filters and matches the group itself.
// Both live in the address, like the other filters. The region picker offers
// the regions the nodes have, read from every page; the group picker offers
// the operator's groups and the nodes no group may use.

const TOKEN = 'opaque-cursor-token-193f';
const FAR_NODE_ID = 'a0b1c2d3-0000-4000-8000-0000000193fa';
const ALL_NODE_IDS = [PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID, OFFLINE_NODE_ID];
// The mock group list has these two groups, in this order.
const PRIMARY_GROUP = 'standard-exits (Standard Member Exits)';
const SECONDARY_GROUP = 'default-members (Default Members Group)';
const UNLISTED_GROUP_ID = '5b7c9d1e-2f3a-4b4c-8d5e-6f7a8b9c0193';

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
            <AddressProbe />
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

function shownNodeIds(): string[] {
  return ALL_NODE_IDS.concat(FAR_NODE_ID).filter(
    (id) => screen.queryByTestId(`node-row-${id}`) !== null,
  );
}

function select(id: string): HTMLSelectElement {
  const found = document.getElementById(id);
  if (!(found instanceof HTMLSelectElement)) {
    throw new Error(`no select with id ${id}`);
  }
  return found;
}

function options(id: string): Array<[string, string | null]> {
  return Array.from(select(id).options).map((o) => [o.value, o.textContent]);
}

// Records the region each node list read asks control for, then lets the
// mock answer it.
function recordRegions(): Array<string | null> {
  const regions: Array<string | null> = [];
  server.use(
    http.get('/api/v1/admin/nodes', ({ request }) => {
      regions.push(new URL(request.url).searchParams.get('region'));
      return undefined;
    }),
  );
  return regions;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('the node list filters by region and member group', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_RegionFilterOffersTheNodesRegionsAndAsksControl_${locale}`, async () => {
      const regions = recordRegions();
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
      const regionPicker = screen.getByLabelText(dict['admin.nodes.filter.region']);
      expect(regionPicker).toBe(select('node-region-filter'));
      await screen.findByRole('option', { name: 'tw-taipei' });
      expect(options('node-region-filter')).toEqual([
        ['all', dict['admin.nodes.filter.all']],
        ['jp-tokyo', 'jp-tokyo'],
        ['sg-central', 'sg-central'],
        ['tw-taipei', 'tw-taipei'],
      ]);
      expect(regions).not.toContain('tw-taipei');

      await user.selectOptions(regionPicker, 'tw-taipei');
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/nodes?region=tw-taipei',
      );
      await screen.findByTestId(`node-row-${SAFETY_FAILED_NODE_ID}`);
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]);
      expect(regions).toContain('tw-taipei');
      // Control did the filtering, so the list read only its page.
      expect(screen.queryByTestId('nodes-search-scope')).toBeNull();
      await assertAccessible(container);

      await user.selectOptions(regionPicker, 'all');
      expect(screen.getByTestId('address-probe').textContent).toBe('/admin/nodes');
      await screen.findByTestId(`node-row-${OFFLINE_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
    }, 20000);

    it(`TestNODE01_GroupFilterShowsTheNodesAGroupMayUse_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      const groupPicker = screen.getByLabelText(dict['admin.nodes.filter.group']);
      expect(groupPicker).toBe(select('node-group-filter'));
      await screen.findByRole('option', { name: SECONDARY_GROUP });
      expect(options('node-group-filter')).toEqual([
        ['all', dict['admin.nodes.filter.all']],
        [PRIMARY_GROUP_ID, PRIMARY_GROUP],
        [SECONDARY_GROUP_ID, SECONDARY_GROUP],
        ['none', dict['admin.nodeDetail.attachedGroups.none']],
      ]);

      await user.selectOptions(groupPicker, PRIMARY_GROUP_ID);
      expect(screen.getByTestId('address-probe').textContent).toBe(
        `/admin/nodes?group=${PRIMARY_GROUP_ID}`,
      );
      expect(await screen.findByTestId('nodes-search-scope')).toHaveTextContent(
        fill(dict['admin.nodes.searchScope'], { matched: 2, read: ALL_NODE_IDS.length }),
      );
      expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID]);
      await assertAccessible(container);

      await user.selectOptions(groupPicker, 'none');
      expect(screen.getByTestId('address-probe').textContent).toBe(
        '/admin/nodes?group=none',
      );
      expect(shownNodeIds()).toEqual([OFFLINE_NODE_ID]);

      // No node is offered to the second group, so the list says nothing fits.
      await user.selectOptions(groupPicker, SECONDARY_GROUP_ID);
      expect(screen.getByTestId('nodes-empty-row').textContent).toBe(
        dict['admin.nodes.noneInFilters'],
      );
      expect(shownNodeIds()).toEqual([]);
    }, 20000);

    it(`TestNODE01_RegionAndGroupFromTheAddressCombine_${locale}`, async () => {
      const regions = recordRegions();
      const { container } = renderAt(
        locale,
        `/admin/nodes?region=jp-tokyo&group=${PRIMARY_GROUP_ID}`,
      );
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID]);
      expect(select('node-region-filter').value).toBe('jp-tokyo');
      await screen.findByRole('option', { name: PRIMARY_GROUP });
      expect(select('node-group-filter').value).toBe(PRIMARY_GROUP_ID);
      expect(regions).toContain('jp-tokyo');
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_AnUnknownRegionOrGroupStaysChosenAndNothingFits_${locale}`, async () => {
      renderAt(locale, `/admin/nodes?region=eu-nowhere&group=${UNLISTED_GROUP_ID}`);
      await waitFor(() =>
        expect(screen.getByTestId('nodes-empty-row')).toHaveTextContent(
          dict['admin.nodes.noneInFilters'],
        ),
      );
      await screen.findByRole('option', { name: 'tw-taipei' });
      await screen.findByRole('option', { name: PRIMARY_GROUP });
      expect(select('node-region-filter').value).toBe('eu-nowhere');
      expect(options('node-region-filter')).toContainEqual(['eu-nowhere', 'eu-nowhere']);
      // A group the list does not have keeps the ID control would send.
      expect(select('node-group-filter').value).toBe(UNLISTED_GROUP_ID);
      expect(options('node-group-filter')).toContainEqual([
        UNLISTED_GROUP_ID,
        UNLISTED_GROUP_ID,
      ]);
      expect(shownNodeIds()).toEqual([]);
    }, 20000);

    it(`TestNODE01_ARegionControlWouldRefuseIsNotSent_${locale}`, async () => {
      const regions = recordRegions();
      renderAt(locale, `/admin/nodes?region=${'x'.repeat(65)}&group=all`);
      await screen.findByTestId(`node-row-${OFFLINE_NODE_ID}`);
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
      expect(select('node-region-filter').value).toBe('all');
      // "all" is the pickers' own value for no filter.
      expect(select('node-group-filter').value).toBe('all');
      expect(screen.queryByTestId('nodes-search-scope')).toBeNull();
      expect(regions.length).toBeGreaterThan(0);
      expect(regions.every((r) => r === null)).toBe(true);
    }, 20000);

    it(`TestNODE01_RegionPickerReadsEveryPage_${locale}`, async () => {
      setMockPersona('admin');
      const first = await apiClient.listNodes();
      const base = first.items[0] as NodeSummaryItem;
      const far: NodeSummaryItem = {
        ...base,
        node_id: FAR_NODE_ID,
        name: 'Harbor far exit',
        region: 'zz-far',
      };
      server.use(
        http.get('/api/v1/admin/nodes', ({ request }) => {
          const params = new URL(request.url).searchParams;
          const region = params.get('region');
          if (region !== null) {
            return HttpResponse.json({
              items: [...first.items, far].filter((n) => n.region === region),
              next_cursor: null,
            });
          }
          return HttpResponse.json(
            params.get('cursor') === TOKEN
              ? { items: [far], next_cursor: null }
              : { items: first.items, next_cursor: TOKEN },
          );
        }),
      );
      const user = userEvent.setup();
      renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);
      // The list shows its first page; the picker offers the second page's
      // region too.
      expect(screen.queryByTestId(`node-row-${FAR_NODE_ID}`)).toBeNull();
      await screen.findByRole('option', { name: 'zz-far' });

      await user.selectOptions(
        screen.getByLabelText(dict['admin.nodes.filter.region']),
        'zz-far',
      );
      await screen.findByTestId(`node-row-${FAR_NODE_ID}`);
      expect(shownNodeIds()).toEqual([FAR_NODE_ID]);
      expect(document.body.textContent).not.toContain(TOKEN);
    }, 20000);

    // The groups page counts each group's exits; a group with exits opens the
    // node list already filtered to the nodes that group may use.
    it(`TestNODE01_AGroupWithExitsOpensTheNodesItMayUse_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/groups');
      const link: HTMLElement = await screen.findByTestId(
        'group-exit-nodes-standard-exits',
      );
      expect(link).toHaveTextContent(dict['admin.groups.showNodes']);
      expect(link).toHaveAccessibleName(
        fill(dict['admin.groups.showNodesFor'], { name: 'Standard Member Exits' }),
      );
      // A group with no exits has no nodes to open.
      expect(screen.getByTestId('group-exit-count-default-members')).toHaveTextContent(
        '0',
      );
      expect(screen.queryByTestId('group-exit-nodes-default-members')).toBeNull();
      await assertAccessible(container);

      await user.click(link);
      expect(screen.getByTestId('address-probe').textContent).toBe(
        `/admin/nodes?group=${PRIMARY_GROUP_ID}`,
      );
      expect(await screen.findByTestId('nodes-search-scope')).toHaveTextContent(
        fill(dict['admin.nodes.searchScope'], { matched: 2, read: ALL_NODE_IDS.length }),
      );
      expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID]);
      await screen.findByRole('option', { name: PRIMARY_GROUP });
      expect(select('node-group-filter').value).toBe(PRIMARY_GROUP_ID);
    }, 20000);
  }
});
