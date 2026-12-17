import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { apiClient, ApiError, type UpdateBatchRetryRequest } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  createInitialMockState,
  PRIMARY_BATCH_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import {
  setMockNodeOverride,
  setMockPersona,
  setMockUpdateTargetFailed,
} from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node page offers to retry this node's failed update, as the spec's node
// page asks, and only when control would accept it: the batch reports the
// target as retryable and the node is not revoked or retired. The retry names
// only this node's target and the operator's reason. The page finds the
// node's target on whichever page of the batch it is.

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

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

// Collects the JSON bodies the page posts to the matching paths.
function captureBodies<T>(matches: (pathname: string) => boolean): {
  bodies: () => Promise<T[]>;
  stop: () => void;
} {
  const pending: Array<Promise<T>> = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && matches(url.pathname)) {
      pending.push(request.clone().json() as Promise<T>);
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies: () => Promise.all(pending),
    stop: () => server.events.removeListener('request:start', listener),
  };
}

const PAGE = `/admin/nodes/${SAFETY_FAILED_NODE_ID}`;
const RETRY_PATH = `/api/v1/admin/update-batches/${PRIMARY_BATCH_ID}/retry`;
const OUTSIDE_TARGET_ID = '0e1f2a3b-4c5d-4e6f-8a9b-0c1d2e3f4a5b';
const mock = createInitialMockState('admin');
const safetyTarget = mock.updateBatch.targets.find(
  (t) => t.node_id === SAFETY_FAILED_NODE_ID,
)!;

async function refusal(promise: Promise<unknown>): Promise<ApiError> {
  try {
    await promise;
  } catch (err) {
    if (err instanceof ApiError) return err;
    throw err;
  }
  throw new Error('expected control to refuse the retry');
}

describe("the node page retries this node's failed update", () => {
  it('TestUPD02_MockBatchOffersNoRetryUntilATargetFails', () => {
    expect(mock.nodes[SAFETY_FAILED_NODE_ID]?.update?.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(mock.updateBatch.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(safetyTarget.state).toBe('rolled_back');
    // Control retries only a failed job whose error a retry can fix.
    for (const target of mock.updateBatch.targets) {
      expect(target.retryable).toBe(false);
    }
  });

  it('TestUPD02_MockRefusesARetryLikeControl', async () => {
    setMockPersona('admin');
    const outside = await refusal(
      apiClient.retryUpdateBatch(PRIMARY_BATCH_ID, {
        target_ids: [OUTSIDE_TARGET_ID],
        reason: 'Network is back',
      }),
    );
    expect(outside.status).toBe(404);
    expect(outside.code).toBe('RESOURCE_NOT_FOUND');

    const notRetryable = await refusal(
      apiClient.retryUpdateBatch(PRIMARY_BATCH_ID, {
        target_ids: [safetyTarget.target_id],
        reason: 'Network is back',
      }),
    );
    expect(notRetryable.status).toBe(409);
    expect(notRetryable.code).toBe('STATE_CONFLICT');

    const none = await refusal(
      apiClient.retryUpdateBatch(PRIMARY_BATCH_ID, { reason: 'Network is back' }),
    );
    expect(none.status).toBe(409);
    expect(none.code).toBe('STATE_CONFLICT');

    setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true, attempts: 2 });
    const op = await apiClient.retryUpdateBatch(PRIMARY_BATCH_ID, {
      target_ids: [safetyTarget.target_id],
      reason: 'Network is back',
    });
    expect(op.kind).toBe('update_batch.retry');
    const after = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID);
    const retried = after.targets.find((t) => t.target_id === safetyTarget.target_id)!;
    expect(retried.state).toBe('queued');
    expect(retried.attempts).toBe(3);
    expect(retried.retryable).toBe(false);
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_NodePageRetriesOnlyThisNodesFailedUpdate_${locale}`, async () => {
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true });
      const user = userEvent.setup();
      const capture = captureBodies<UpdateBatchRetryRequest>(
        (path) => path === RETRY_PATH,
      );
      const { container } = renderAdmin(locale, PAGE);
      try {
        const form = await screen.findByTestId('node-update-retry');
        expect(form).toHaveTextContent(dict['admin.nodeDetail.updateRetry.title']);
        expect(screen.getByTestId('node-update-retry-explain').textContent).toBe(
          dict['admin.nodeDetail.updateRetry.explain'],
        );
        expect(screen.queryByTestId('node-update-retry-not-allowed')).toBeNull();
        await assertAccessible(container);

        // Without the operator's reason nothing is sent.
        const reason = screen.getByTestId('node-update-retry-reason');
        expect(reason).toHaveValue('');
        await user.click(screen.getByTestId('node-update-retry-btn'));
        expect(
          screen.getByTestId('node-update-retry-reason-required'),
        ).toBeInTheDocument();
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(await capture.bodies()).toHaveLength(0);

        await user.type(reason, 'Mirror is reachable again');
        await user.click(screen.getByTestId('node-update-retry-btn'));
        await waitFor(async () => expect(await capture.bodies()).toHaveLength(1));
        // Only this node's target, never the rest of the batch.
        expect((await capture.bodies())[0]).toEqual({
          target_ids: [safetyTarget.target_id],
          reason: 'Mirror is reachable again',
        });

        await screen.findByTestId('operation-banner');
        // The retried target is queued and no longer retryable, so the form goes.
        await waitFor(() =>
          expect(screen.queryByTestId('node-update-retry')).not.toBeInTheDocument(),
        );
        expect(screen.queryByTestId('node-update-retry-error')).toBeNull();
        expect(
          screen.getByTestId('node-update-target-evidence-section'),
        ).toHaveTextContent(dict['admin.updates.state.queued']);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestUPD02_NodePageOffersNoRetryControlWouldRefuse_${locale}`, async () => {
      // A rolled-back update is not retryable: no form and no note.
      renderAdmin(locale, PAGE);
      const section = await screen.findByTestId('node-update-target-evidence-section');
      await waitFor(() =>
        expect(section).toHaveTextContent(dict['admin.updates.state.rolledBack']),
      );
      expect(screen.queryByTestId('node-update-retry')).toBeNull();
      expect(screen.queryByTestId('node-update-retry-not-allowed')).toBeNull();

      // A failed update whose error a retry cannot fix says so, with no form.
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: false });
      const { container } = renderAdmin(locale, PAGE);
      const note = await screen.findByTestId('node-update-retry-not-allowed');
      expect(note.textContent).toBe(dict['admin.nodeDetail.updateRetry.notAllowed']);
      expect(screen.queryByTestId('node-update-retry')).toBeNull();
      await assertAccessible(container);

      // Control retries nothing on a revoked node, even a retryable target.
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true });
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, { lifecycle_state: 'revoked' });
      renderAdmin(locale, PAGE);
      const revokedSection = await screen.findByTestId(
        'node-update-target-evidence-section',
      );
      await waitFor(() =>
        expect(revokedSection).toHaveTextContent(dict['admin.updates.state.failed']),
      );
      expect(screen.queryByTestId('node-update-retry')).toBeNull();
      expect(screen.queryByTestId('node-update-retry-not-allowed')).toBeNull();
    }, 20000);

    it(`TestUPD02_NodePageFindsItsUpdateOnALaterPageOfTheBatch_${locale}`, async () => {
      const failed = setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, {
        retryable: true,
      });
      const base = createInitialMockState('admin').updateBatch;
      const others = base.targets.filter((t) => t.node_id !== SAFETY_FAILED_NODE_ID);
      const asked: Array<{ cursor: string | null; limit: string | null }> = [];
      server.use(
        http.get('/api/v1/admin/update-batches/:batchId', ({ request }) => {
          const url = new URL(request.url);
          const cursor = url.searchParams.get('cursor');
          asked.push({ cursor, limit: url.searchParams.get('limit') });
          return HttpResponse.json(
            cursor === 'second-page'
              ? { ...base, targets: [failed], next_cursor: null }
              : { ...base, targets: others, next_cursor: 'second-page' },
          );
        }),
      );
      const { container } = renderAdmin(locale, PAGE);

      await screen.findByTestId('node-update-retry');
      // The node's own evidence from the second page, not "not reported".
      expect(screen.getByTestId('node-detail-target-policy-gen')).toHaveTextContent(
        '127',
      );
      expect(asked).toEqual([
        { cursor: null, limit: '100' },
        { cursor: 'second-page', limit: '100' },
      ]);
      await assertAccessible(container);
    }, 20000);
  }
});
