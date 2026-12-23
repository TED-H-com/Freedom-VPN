import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { apiClient, type UpdateBatchDetail } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  OFFLINE_NODE_ID,
  PRIMARY_BATCH_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A batch can hold every node in the fleet. The progress counts say how many
// nodes are in each state; to see which ones, the operator can show the nodes
// in one state. The choice lives in the address next to the batch, so the
// overview's update card can open the nodes it counts, and control is asked
// for only those nodes. The counts above the table still cover the batch.

const TOKEN = 'opaque-cursor-token-5c21';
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

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

function shownNodeIds(): string[] {
  return ALL_NODE_IDS.filter((id) => screen.queryByTestId(`batch-target-${id}`) !== null);
}

function filterValue(): string {
  const select = document.getElementById('batch-target-state-filter');
  if (!(select instanceof HTMLSelectElement)) {
    throw new Error('the page has no target state filter');
  }
  return select.value;
}

function address(): string {
  return screen.getByTestId('address-probe').textContent ?? '';
}

function batchAddress(state?: string): string {
  const params = new URLSearchParams({ batch_id: PRIMARY_BATCH_ID });
  if (state) params.set('target_state', state);
  return `/admin/updates?${params.toString()}`;
}

type Ask = { state: string | null; cursor: string | null };

/**
 * Serves the mock batch one target per page when no state is asked for, and
 * every target in the asked state on one page, as control would.
 */
function servePagedBatch(batch: UpdateBatchDetail): Ask[] {
  const asks: Ask[] = [];
  server.use(
    http.get('/api/v1/admin/update-batches/:batchId', ({ request }) => {
      const params = new URL(request.url).searchParams;
      const state = params.get('target_state');
      const cursor = params.get('cursor');
      asks.push({ state, cursor });
      if (state !== null) {
        return HttpResponse.json({
          ...batch,
          targets: batch.targets.filter((t) => t.state === state),
          next_cursor: null,
        });
      }
      const page = cursor === TOKEN ? 1 : 0;
      return HttpResponse.json({
        ...batch,
        targets: batch.targets.slice(page, page + 1),
        next_cursor: page === 0 ? TOKEN : null,
      });
    }),
  );
  return asks;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('fleet update targets shown by state', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_TargetFilterShowsOnlyTheChosenState_${locale}`, async () => {
      setMockPersona('admin');
      const { container } = renderAt(locale, batchAddress('rolled_back'));
      await screen.findByTestId(`batch-target-${SAFETY_FAILED_NODE_ID}`, undefined, {
        timeout: 10000,
      });
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]);
      expect(filterValue()).toBe('rolled_back');
      expect(screen.getByTestId('batch-targets-filter-note').textContent).toBe(
        fill(dict['admin.updates.filter.note'], {
          state: dict['admin.updates.state.rolledBack'],
        }),
      );
      // The counts still describe the whole batch.
      expect(screen.getByTestId('bucket-sum-check').textContent).toBe(
        fill(dict['admin.updates.bucketSumCheck'], { sum: 3, targetCount: 3 }),
      );
      expect(screen.getByTestId('bucket-succeeded')).toHaveTextContent('1');
      expect(screen.getByTestId('bucket-waiting_online')).toHaveTextContent('1');
      expect(
        screen.getByRole('table', {
          name: fill(dict['admin.updates.filter.tableLabel'], {
            state: dict['admin.updates.state.rolledBack'],
          }),
        }),
      ).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_ChangingTheTargetFilterChangesTheAddress_${locale}`, async () => {
      setMockPersona('admin');
      const user = userEvent.setup();
      renderAt(locale, batchAddress());
      await screen.findByTestId(`batch-target-${OFFLINE_NODE_ID}`, undefined, {
        timeout: 10000,
      });
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
      expect(filterValue()).toBe('all');
      expect(screen.queryByTestId('batch-targets-filter-note')).toBeNull();

      const filter = screen.getByLabelText(dict['admin.updates.filter.targetState']);
      await user.selectOptions(filter, 'waiting_online');
      expect(address()).toBe(batchAddress('waiting_online'));
      await waitFor(() => expect(shownNodeIds()).toEqual([OFFLINE_NODE_ID]));
      expect(screen.getByTestId('batch-targets-filter-note')).toBeInTheDocument();

      await user.selectOptions(filter, 'all');
      expect(address()).toBe(batchAddress());
      await waitFor(() => expect(shownNodeIds()).toEqual(ALL_NODE_IDS));
      expect(screen.queryByTestId('batch-targets-filter-note')).toBeNull();
    }, 20000);

    it(`TestUPD02_AStateWithNoTargetSaysSo_${locale}`, async () => {
      setMockPersona('admin');
      const { container } = renderAt(locale, batchAddress('failed'));
      const none = await screen.findByTestId('batch-targets-none-in-state', undefined, {
        timeout: 10000,
      });
      expect(none.textContent).toBe(
        fill(dict['admin.updates.filter.noneInState'], {
          state: dict['admin.updates.state.failed'],
        }),
      );
      expect(screen.queryByTestId('batch-targets-table')).toBeNull();
      expect(filterValue()).toBe('failed');
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_AnAddressValueThatIsNoUpdateStateIsIgnored_${locale}`, async () => {
      setMockPersona('admin');
      // A count bucket such as cancelled folds two job states together, so it
      // is no state control can filter by; the table then shows every node.
      renderAt(locale, batchAddress('cancelled'));
      await screen.findByTestId(`batch-target-${OFFLINE_NODE_ID}`, undefined, {
        timeout: 10000,
      });
      expect(shownNodeIds()).toEqual(ALL_NODE_IDS);
      expect(filterValue()).toBe('all');
      expect(screen.queryByTestId('batch-targets-filter-note')).toBeNull();
    }, 20000);

    it(`TestUPD02_ATargetFilterChangeStartsFromTheFirstPage_${locale}`, async () => {
      setMockPersona('admin');
      const batch = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID);
      const asks = servePagedBatch(batch);
      const user = userEvent.setup();
      renderAt(locale, batchAddress());
      await screen.findByTestId(`batch-target-${PRIMARY_NODE_ID}`, undefined, {
        timeout: 10000,
      });
      expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID]);
      await user.click(screen.getByTestId('batch-targets-next-btn'));
      await waitFor(() => expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]));

      await user.selectOptions(
        screen.getByLabelText(dict['admin.updates.filter.targetState']),
        'succeeded',
      );
      await waitFor(() => expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID]));
      expect(asks.filter((a) => a.state !== null)).toEqual([
        { state: 'succeeded', cursor: null },
      ]);
      expect(screen.queryByTestId('batch-targets-pagination')).toBeNull();

      // Back to every node starts again from the first page.
      await user.selectOptions(
        screen.getByLabelText(dict['admin.updates.filter.targetState']),
        'all',
      );
      await screen.findByTestId('batch-targets-pagination');
      expect(shownNodeIds()).toEqual([PRIMARY_NODE_ID]);
      expect(screen.getByTestId('batch-targets-prev-btn')).toBeDisabled();
      expect(asks[asks.length - 1]).toEqual({ state: null, cursor: null });
    }, 20000);

    it(`TestUPD02_OverviewUpdateCardOpensTheTargetsItCounts_${locale}`, async () => {
      setMockPersona('admin');
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin');
      const card = await screen.findByTestId('card-update-attention');
      await within(card).findByRole('link', {
        name: `${dict['admin.overview.link.goRolledBackUpdates']} →`,
      });
      expect(card.querySelector('.stat-value')?.textContent).toBe('2');
      // No node failed, so the card offers no link to failed nodes.
      expect(
        within(card).queryByRole('link', {
          name: `${dict['admin.overview.link.goFailedUpdates']} →`,
        }),
      ).toBeNull();
      expect(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goWaitingUpdates']} →`,
        }),
      ).toBeInTheDocument();
      await assertAccessible(container);

      await user.click(
        within(card).getByRole('link', {
          name: `${dict['admin.overview.link.goRolledBackUpdates']} →`,
        }),
      );
      await screen.findByTestId(`batch-target-${SAFETY_FAILED_NODE_ID}`, undefined, {
        timeout: 10000,
      });
      expect(address()).toBe(batchAddress('rolled_back'));
      expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]);
      expect(filterValue()).toBe('rolled_back');
    }, 20000);
  }
});
