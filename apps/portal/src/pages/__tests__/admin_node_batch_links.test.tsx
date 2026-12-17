import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { UpdateJobState } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { batchTargetsAddress } from '../../lib/updateWords';
import {
  createInitialMockState,
  OFFLINE_NODE_ID,
  PRIMARY_BATCH_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A batch can hold every node in the fleet. The node list's latest update line
// and the node page's batch link open the node's batch on the nodes in the
// node's own state, so its row is among the few shown. The node page uses the
// state the batch itself reports for the node; while the batch cannot be read
// the link opens the whole batch. A sync job outside any batch has no link.

const ALL_NODE_IDS = [PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID, OFFLINE_NODE_ID];

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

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

function address(): string {
  return screen.getByTestId('address-probe').textContent ?? '';
}

function batchAddress(state?: string): string {
  const params = new URLSearchParams({ batch_id: PRIMARY_BATCH_ID });
  if (state) params.set('target_state', state);
  return `/admin/updates?${params.toString()}`;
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

function updateJob(batchId: string | null, state: UpdateJobState) {
  return {
    batch_id: batchId,
    job_id: '7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c74',
    generation: '9',
    state,
    last_result_at: '2026-10-28T14:06:00Z',
    last_observed_at: '2026-10-28T14:06:30Z',
    last_error_code: null,
  };
}

function unavailable() {
  return HttpResponse.json(
    {
      error: {
        code: 'DEPENDENCY_UNAVAILABLE',
        message: 'Store unavailable.',
        request_id: 'req-batch-links-174',
        retryable: true,
      },
    },
    { status: 503 },
  );
}

describe('a node opens its update batch at its own state', () => {
  it('TestUPD02_MockBatchHasTheTargetStatesTheseTestsExpect', () => {
    const state = createInitialMockState('admin');
    expect(state.updateBatch.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(
      state.updateBatch.targets.map((target) => [target.node_id, target.state]),
    ).toEqual([
      [PRIMARY_NODE_ID, 'succeeded'],
      [SAFETY_FAILED_NODE_ID, 'rolled_back'],
      [OFFLINE_NODE_ID, 'waiting_online'],
    ]);
    // The node page's own summary for this node still says downloading, so
    // the tests below show which state the node page's link goes by.
    expect(state.nodes[SAFETY_FAILED_NODE_ID]?.update?.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(state.nodes[SAFETY_FAILED_NODE_ID]?.update?.state).toBe('downloading');
  });

  it('TestUPD02_BatchTargetsAddressFiltersOnlyByAnUpdateState', () => {
    expect(batchTargetsAddress(PRIMARY_BATCH_ID, 'failed')).toBe(batchAddress('failed'));
    expect(batchTargetsAddress(PRIMARY_BATCH_ID, 'waiting_online')).toBe(
      batchAddress('waiting_online'),
    );
    // No state, or one that is not an update state, opens the whole batch.
    expect(batchTargetsAddress(PRIMARY_BATCH_ID)).toBe(batchAddress());
    expect(batchTargetsAddress(PRIMARY_BATCH_ID, null)).toBe(batchAddress());
    expect(batchTargetsAddress(PRIMARY_BATCH_ID, 'future_state')).toBe(batchAddress());
    expect(batchTargetsAddress(PRIMARY_BATCH_ID, 'cancelled')).toBe(batchAddress());
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_NodeListUpdateLineOpensItsBatchAtItsState_${locale}`, async () => {
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
        update: updateJob(PRIMARY_BATCH_ID, 'rolled_back'),
      });
      // A fleet-default sync job is in no batch, so its line opens nothing.
      setMockNodeOverride(PRIMARY_NODE_ID, { update: updateJob(null, 'succeeded') });

      const { container } = renderAt(locale, '/admin/nodes');
      const link = await screen.findByTestId(
        `node-update-job-link-${SAFETY_FAILED_NODE_ID}`,
        undefined,
        { timeout: 10000 },
      );
      expect(link.textContent).toBe(
        fill(dict['admin.nodes.updateJob'], {
          state: dict['admin.updates.state.rolledBack'],
        }),
      );
      expect(link.getAttribute('href')).toBe(batchAddress('rolled_back'));
      expect(screen.getByTestId(`node-update-job-${PRIMARY_NODE_ID}`).textContent).toBe(
        fill(dict['admin.nodes.updateJob'], {
          state: dict['admin.updates.state.succeeded'],
        }),
      );
      expect(screen.queryByTestId(`node-update-job-link-${PRIMARY_NODE_ID}`)).toBeNull();
      await assertAccessible(container);

      const user = userEvent.setup();
      await user.click(link);
      await waitFor(() => expect(address()).toBe(batchAddress('rolled_back')));
      await waitFor(() => expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]), {
        timeout: 10000,
      });
      expect(filterValue()).toBe('rolled_back');
    }, 30000);

    it(`TestUPD02_NodeListUpdateLineOpensTheWholeBatchForAnUnknownState_${locale}`, async () => {
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
        update: updateJob(PRIMARY_BATCH_ID, 'future_state' as unknown as UpdateJobState),
      });

      const { container } = renderAt(locale, '/admin/nodes');
      const link = await screen.findByTestId(
        `node-update-job-link-${SAFETY_FAILED_NODE_ID}`,
        undefined,
        { timeout: 10000 },
      );
      // The line keeps the code; the address names no state.
      expect(link.textContent).toBe(
        fill(dict['admin.nodes.updateJob'], { state: 'future_state' }),
      );
      expect(link.getAttribute('href')).toBe(batchAddress());
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_NodePageOpensItsBatchAtTheStateTheBatchReports_${locale}`, async () => {
      const { container } = renderAt(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      const link = await screen.findByTestId('node-detail-batch-link', undefined, {
        timeout: 10000,
      });
      // The node's own summary says downloading; the batch says rolled back,
      // and the batch's word is the one its page filters by.
      await waitFor(
        () => expect(link.getAttribute('href')).toBe(batchAddress('rolled_back')),
        {
          timeout: 10000,
        },
      );
      expect(link.textContent).toBe(`${dict['admin.nodeDetail.openBatch']} →`);
      await assertAccessible(container);

      const user = userEvent.setup();
      await user.click(link);
      await waitFor(() => expect(address()).toBe(batchAddress('rolled_back')));
      await waitFor(() => expect(shownNodeIds()).toEqual([SAFETY_FAILED_NODE_ID]), {
        timeout: 10000,
      });
      expect(filterValue()).toBe('rolled_back');
    }, 30000);

    it(`TestUPD02_NodePageOpensTheWholeBatchWhileItCannotReadIt_${locale}`, async () => {
      server.use(http.get('/api/v1/admin/update-batches/:batchId', () => unavailable()));

      const { container } = renderAt(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      await screen.findByTestId('node-update-batch-error', undefined, { timeout: 10000 });
      // Without the batch's word on the node, the node's own summary is not
      // used to filter: the batch opens whole.
      expect(screen.getByTestId('node-detail-batch-link').getAttribute('href')).toBe(
        batchAddress(),
      );
      await assertAccessible(container);
    }, 20000);
  }
});
