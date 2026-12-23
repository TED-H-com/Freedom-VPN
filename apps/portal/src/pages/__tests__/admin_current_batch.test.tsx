import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { apiClient, type NodeSummary, type UpdateBatchDetail } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { createInitialMockState, PRIMARY_BATCH_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §13.1, §13.12, §18.1: the overview's update card and the release and update
// page open the current update. An update reaches every node that is not
// revoked or retired, and each such node names the batch of its current job.
// A revoked or retired node keeps naming the batch it last ran, so the pages
// leave it out; when the nodes name several batches, the one created last is
// the current update.

const LOCALES: ReadonlyArray<readonly [Locale, Record<TranslationKey, string>]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const OLD_BATCH_ID = '00000000-0000-4000-8000-0000000000b1';
const NEWER_BATCH_ID = '00000000-0000-4000-8000-0000000000b2';
const REVOKED_NODE_ID = '00000000-0000-4000-8000-0000000000a1';

function renderAt(path: string, locale: Locale) {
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

function unavailable(requestId: string) {
  return HttpResponse.json(
    {
      error: {
        code: 'DEPENDENCY_UNAVAILABLE',
        message: 'Store unavailable.',
        request_id: requestId,
        retryable: true,
      },
    },
    { status: 503 },
  );
}

// The mock's nodes. Those that name an update batch name the mock's running
// batch, and the last of them names it.
async function mockNodes(): Promise<NodeSummary[]> {
  setMockPersona('admin');
  const nodes = (await apiClient.listNodes()).items;
  const named = nodes.filter((node) => node.update);
  expect(named.length).toBeGreaterThan(0);
  for (const node of named) {
    expect(node.update?.batch_id).toBe(PRIMARY_BATCH_ID);
  }
  expect(nodes[nodes.length - 1]?.update?.batch_id).toBe(PRIMARY_BATCH_ID);
  return nodes;
}

// A node naming the given batch, or none; the update is copied from a node
// that names one.
function naming(
  node: NodeSummary,
  batchId: string | null,
  nodes: readonly NodeSummary[],
): NodeSummary {
  const copy = structuredClone(node);
  if (batchId === null) {
    copy.update = null;
    return copy;
  }
  const update = structuredClone(node.update ?? nodes.find((n) => n.update)?.update);
  if (!update) {
    throw new Error('no mock node names an update');
  }
  update.batch_id = batchId;
  copy.update = update;
  return copy;
}

// A node revoked after it ran an older update: it still names that batch, and
// it is not on its desired release.
function revokedNodeNaming(nodes: readonly NodeSummary[], batchId: string): NodeSummary {
  const template = nodes.find(
    (n) => n.update && n.releases.current_release_id !== n.releases.desired_release_id,
  );
  if (!template) {
    throw new Error('no mock node is off its desired release');
  }
  const revoked = naming(template, batchId, nodes);
  revoked.node_id = REVOKED_NODE_ID;
  revoked.name = 'Retired exit';
  revoked.lifecycle_state = 'revoked';
  return revoked;
}

function serveNodes(items: NodeSummary[]): void {
  server.use(
    http.get('/api/v1/admin/nodes', () =>
      HttpResponse.json({ items, next_cursor: null }),
    ),
  );
}

function batchLike(
  batchId: string,
  createdAt: string,
  counts: Partial<UpdateBatchDetail['counts']>,
): UpdateBatchDetail {
  const batch = structuredClone(createInitialMockState('admin').updateBatch);
  batch.batch_id = batchId;
  batch.created_at = createdAt;
  batch.targets_url = `/api/v1/admin/update-batches/${batchId}`;
  for (const key of Object.keys(batch.counts) as Array<
    keyof UpdateBatchDetail['counts']
  >) {
    batch.counts[key] = 0;
  }
  Object.assign(batch.counts, counts);
  return batch;
}

// Serves a batch other than the mock's own, until the switch makes it fail.
function serveBatch(batch: UpdateBatchDetail): {
  fail: (requestId: string | null) => void;
} {
  let failing: string | null = null;
  server.use(
    http.get(`/api/v1/admin/update-batches/${batch.batch_id}`, () =>
      failing === null ? HttpResponse.json(batch) : unavailable(failing),
    ),
  );
  return {
    fail: (requestId) => {
      failing = requestId;
    },
  };
}

// The batches the pages read.
function watchBatchReads(): { asked: string[]; stop: () => void } {
  const asked: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    const match = /\/api\/v1\/admin\/update-batches\/([^/?]+)$/.exec(
      new URL(request.url).pathname,
    );
    if (request.method === 'GET' && match?.[1]) {
      asked.push(match[1]);
    }
  };
  server.events.on('request:start', listener);
  return {
    asked,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

async function updateCard(): Promise<HTMLElement> {
  return screen.findByTestId('card-update-attention');
}

function cardCount(card: HTMLElement): string | null | undefined {
  return card.querySelector('.stat-value')?.textContent;
}

function cardLink(
  card: HTMLElement,
  dict: Record<TranslationKey, string>,
  key: TranslationKey,
) {
  return within(card).queryByRole('link', { name: `${dict[key]} →` });
}

afterEach(() => {
  cleanup();
});

describe('a revoked node still naming an older batch (§13.12, UPD01)', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD01_OverviewCountsTheCurrentUpdateNotARevokedNodesOlderOne_${locale}`, async () => {
      const nodes = await mockNodes();
      // The revoked node comes first in the list.
      serveNodes([revokedNodeNaming(nodes, OLD_BATCH_ID), ...nodes]);
      serveBatch(batchLike(OLD_BATCH_ID, '2026-09-01T10:00:00Z', { failed: 5 }));
      const reads = watchBatchReads();
      try {
        const { container } = renderAt('/admin', locale);
        const card = await updateCard();
        const rolledBack = await within(card).findByRole('link', {
          name: `${dict['admin.overview.link.goRolledBackUpdates']} →`,
        });
        // The running batch: one node rolled back and one waiting.
        expect(cardCount(card)).toBe('2');
        expect(rolledBack.getAttribute('href')).toContain(PRIMARY_BATCH_ID);
        expect(cardLink(card, dict, 'admin.overview.link.goFailedUpdates')).toBeNull();
        expect(reads.asked).not.toContain(OLD_BATCH_ID);
        await assertAccessible(container);
      } finally {
        reads.stop();
      }
    }, 20000);

    it(`TestUPD01_UpdatePageOpensTheCurrentUpdateNotARevokedNodesOlderOne_${locale}`, async () => {
      const nodes = await mockNodes();
      serveNodes([revokedNodeNaming(nodes, OLD_BATCH_ID), ...nodes]);
      serveBatch(batchLike(OLD_BATCH_ID, '2026-09-01T10:00:00Z', { failed: 5 }));
      const reads = watchBatchReads();
      try {
        const { container } = renderAt('/admin/updates', locale);
        await screen.findByTestId('update-batch-progress-card');
        expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue(PRIMARY_BATCH_ID);
        expect(screen.queryByTestId('admin-updates-no-batch')).toBeNull();
        expect(reads.asked).not.toContain(OLD_BATCH_ID);
        await assertAccessible(container);
      } finally {
        reads.stop();
      }
    }, 20000);

    it(`TestUPD01_OnlyARevokedNodeNamingABatchMeansNoUpdateIsRunning_${locale}`, async () => {
      const nodes = await mockNodes();
      // The nodes an update reaches name no batch and run their desired
      // release; only the revoked node names an older batch and is off it.
      const live = nodes.map((node) => {
        const copy = naming(node, null, nodes);
        copy.releases.desired_release_id = copy.releases.current_release_id;
        return copy;
      });
      const revoked = revokedNodeNaming(nodes, OLD_BATCH_ID);
      serveNodes([revoked, ...live]);
      serveBatch(batchLike(OLD_BATCH_ID, '2026-09-01T10:00:00Z', { failed: 5 }));
      const reads = watchBatchReads();
      try {
        renderAt('/admin', locale);
        const card = await updateCard();
        // Without a batch, the card counts the nodes an update reaches that
        // are off their desired release: none.
        await waitFor(() => expect(cardCount(card)).toBe('0'));
        expect(screen.queryByTestId('admin-overview-batch-unreadable')).toBeNull();

        const { container } = renderAt('/admin/updates', locale);
        expect(await screen.findByTestId('admin-updates-no-batch')).toHaveTextContent(
          dict['admin.updates.noBatchSelected'],
        );
        expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue('');
        expect(screen.queryByTestId('update-batch-progress-card')).toBeNull();
        expect(reads.asked).not.toContain(OLD_BATCH_ID);
        await assertAccessible(container);
      } finally {
        reads.stop();
      }
    }, 20000);
  }
});

describe('nodes naming several batches open the newest (§13.12, UPD01)', () => {
  // A node names the mock's batch and the last names a newer one, which
  // has one node waiting and none rolled back.
  async function nodesNamingTwoBatches(): Promise<NodeSummary[]> {
    const nodes = await mockNodes();
    return nodes.map((node, i) =>
      i === nodes.length - 1 ? naming(node, NEWER_BATCH_ID, nodes) : node,
    );
  }
  const newer = () =>
    batchLike(NEWER_BATCH_ID, '2026-11-02T09:00:00Z', {
      waiting_online: 1,
      succeeded: 2,
    });

  it('TestUPD01_OverviewCountsTheNewestOfSeveralBatches', async () => {
    serveNodes(await nodesNamingTwoBatches());
    serveBatch(newer());
    const { container } = renderAt('/admin', 'en');
    const card = await updateCard();
    const waiting = await within(card).findByRole('link', {
      name: `${en['admin.overview.link.goWaitingUpdates']} →`,
    });
    expect(waiting.getAttribute('href')).toContain(NEWER_BATCH_ID);
    expect(cardCount(card)).toBe('1');
    expect(cardLink(card, en, 'admin.overview.link.goRolledBackUpdates')).toBeNull();
    await assertAccessible(container);
  }, 20000);

  it('TestUPD01_UpdatePageOpensTheNewestOfSeveralBatches', async () => {
    serveNodes(await nodesNamingTwoBatches());
    serveBatch(newer());
    renderAt('/admin/updates', 'en');
    await waitFor(() =>
      expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue(NEWER_BATCH_ID),
    );
    await screen.findByTestId('update-batch-progress-card');
  }, 20000);

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD01_OverviewSaysTheCountIsUnknownWhenABatchCannotBeRead_${locale}`, async () => {
      serveNodes(await nodesNamingTwoBatches());
      const batch = serveBatch(newer());
      batch.fail('req-newest-503');
      const user = userEvent.setup();
      const { container } = renderAt('/admin', locale);

      const lead = await screen.findByTestId('admin-overview-batch-unreadable');
      expect(lead).toHaveTextContent(dict['admin.overview.batchUnreadable']);
      expect(screen.getByTestId('admin-overview-batch-error')).toHaveTextContent(
        'req-newest-503',
      );
      const card = screen.getByTestId('card-update-attention');
      expect(card).toHaveTextContent(dict['common.unknown']);
      await assertAccessible(container);

      batch.fail(null);
      await user.click(screen.getByTestId('admin-overview-batch-error-retry-btn'));
      await waitFor(() =>
        expect(screen.queryByTestId('admin-overview-batch-unreadable')).toBeNull(),
      );
      await waitFor(() => expect(cardCount(card)).toBe('1'));
    }, 20000);

    it(`TestUPD01_UpdatePageSaysItCouldNotCheckWhenABatchCannotBeRead_${locale}`, async () => {
      serveNodes(await nodesNamingTwoBatches());
      const batch = serveBatch(newer());
      batch.fail('req-newest-503');
      const user = userEvent.setup();
      const { container } = renderAt('/admin/updates', locale);

      const failed = await screen.findByTestId('admin-updates-discovery-failed');
      expect(failed).toHaveTextContent(dict['admin.updates.discoveryFailed']);
      expect(screen.getByTestId('admin-updates-discovery-error')).toHaveTextContent(
        'req-newest-503',
      );
      expect(screen.queryByTestId('admin-updates-no-batch')).toBeNull();
      expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue('');
      await assertAccessible(container);

      batch.fail(null);
      await user.click(screen.getByTestId('admin-updates-discovery-error-retry-btn'));
      await waitFor(() =>
        expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue(NEWER_BATCH_ID),
      );
      expect(screen.queryByTestId('admin-updates-discovery-failed')).toBeNull();
    }, 20000);
  }
});
