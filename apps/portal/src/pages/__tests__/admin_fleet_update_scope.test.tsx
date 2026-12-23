import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type NodeSummary, type UpdateBatchCreateRequest } from '../../api';
import { getUserErrorMessage } from '../../api/errors';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  createInitialMockState,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// One press updates every node that is not revoked or retired, whatever its
// connection or publication (§13.1, UPD01). Before the operator presses it,
// the page says how many nodes that is now and that an update keeps each
// node's identity and publication and members' usage (UPD03). The update
// starts from the fleet generation the page read.

function renderUpdatesPage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/updates']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function captureBatchBodies(): {
  bodies: () => Promise<UpdateBatchCreateRequest[]>;
  stop: () => void;
} {
  const pending: Array<Promise<UpdateBatchCreateRequest>> = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/update-batches') {
      pending.push(request.clone().json() as Promise<UpdateBatchCreateRequest>);
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies: () => Promise.all(pending),
    stop: () => server.events.removeListener('request:start', listener),
  };
}

function only<T>(items: readonly T[]): T {
  expect(items).toHaveLength(1);
  return items[0] as T;
}

// One node in each lifecycle state, and a registered node that is offline and
// not published: four of the six are not revoked or retired.
function nodesInEveryState(): NodeSummary[] {
  const base = only(CONTRACT_EXAMPLES_USED_BY_MOCKS.NodeList.items);
  const node = (n: number, patch: Partial<NodeSummary>): NodeSummary => ({
    ...structuredClone(base),
    node_id: `00000000-0000-4000-8000-00000000000${n}`,
    name: `Node ${n}`,
    update: null,
    ...patch,
  });
  return [
    node(1, { lifecycle_state: 'registered', control_status: 'online' }),
    node(2, {
      lifecycle_state: 'registered',
      control_status: 'offline',
      publication_intent: 'disabled',
    }),
    node(3, { lifecycle_state: 'registered', control_status: 'stale' }),
    node(4, { lifecycle_state: 'enrolling', control_status: 'offline' }),
    node(5, { lifecycle_state: 'revoked', control_status: 'offline' }),
    node(6, { lifecycle_state: 'retired', control_status: 'offline' }),
  ];
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

afterEach(() => {
  cleanup();
});

describe('Update all nodes says what it reaches and what it keeps (§13.1, UPD01, UPD03)', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD01_UpdateAllNodesCountsEveryNodeNotRevokedOrRetired_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/nodes', () =>
          HttpResponse.json({ items: nodesInEveryState(), next_cursor: null }),
        ),
      );
      const { container } = renderUpdatesPage(locale);
      await screen.findByTestId('admin-fleet-updates-page');
      expect(screen.getByTestId('update-reach-count')).toHaveTextContent(
        dict['admin.updates.reachCount'].replace('{count}', '4'),
      );
      expect(screen.getByTestId('update-reach')).toHaveTextContent(
        dict['admin.updates.reachScope'],
      );
      expect(screen.queryByTestId('expected-generation-input')).toBeNull();
      await assertAccessible(container);
    }, 15000);

    it(`TestUPD03_UpdateAllNodesSaysWhatAnUpdateKeeps_${locale}`, async () => {
      renderUpdatesPage(locale);
      await screen.findByTestId('admin-fleet-updates-page');
      expect(screen.getByTestId('update-keeps')).toHaveTextContent(
        dict['admin.updates.keeps'],
      );
    }, 15000);

    it(`TestUPD01_AnUnreadableNodeListSaysTheNodesCannotBeCounted_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/nodes', () =>
          HttpResponse.json(
            {
              code: 'INTERNAL_ERROR',
              message: 'Internal error',
              request_id: 'req-test',
              retryable: false,
            },
            { status: 500 },
          ),
        ),
      );
      renderUpdatesPage(locale);
      await screen.findByTestId('admin-fleet-updates-page');
      expect(await screen.findByTestId('update-reach-count')).toHaveTextContent(
        dict['admin.updates.reachUnknown'],
      );
    }, 15000);
  }

  it('TestUPD01_UpdateStartsFromTheFleetGenerationThePageRead', async () => {
    const user = userEvent.setup();
    const generation = createInitialMockState().releaseList.fleet.generation;
    const capture = captureBatchBodies();
    renderUpdatesPage('en');
    try {
      await screen.findByRole('option', { name: /1\.0\.9/ });
      await user.type(screen.getByTestId('run-update-reason-input'), 'Roll out 1.1.0');
      await user.click(screen.getByTestId('run-all-nodes-update-btn'));
      await screen.findByTestId('update-batch-accepted-banner');
      expect(only(await capture.bodies()).expected_generation).toBe(generation);
    } finally {
      capture.stop();
    }
  }, 20000);

  it('TestUPD01_AnUpdateFromAnOlderFleetGenerationIsRefused', async () => {
    const user = userEvent.setup();
    // The page read the fleet before another update moved it on.
    const stale = createInitialMockState().releaseList;
    stale.fleet.generation = String(BigInt(stale.fleet.generation) - 1n);
    server.use(http.get('/api/v1/admin/releases', () => HttpResponse.json(stale)));
    const capture = captureBatchBodies();
    renderUpdatesPage('en');
    try {
      await screen.findByRole('option', { name: /1\.0\.9/ });
      await user.type(screen.getByTestId('run-update-reason-input'), 'Roll out 1.1.0');
      await user.click(screen.getByTestId('run-all-nodes-update-btn'));
      expect(await screen.findByTestId('admin-updates-action-error')).toHaveTextContent(
        getUserErrorMessage('STATE_CONFLICT', 'en'),
      );
      expect(screen.queryByTestId('update-batch-accepted-banner')).toBeNull();
      expect(only(await capture.bodies()).expected_generation).toBe(
        stale.fleet.generation,
      );
    } finally {
      capture.stop();
    }
  }, 20000);
});
