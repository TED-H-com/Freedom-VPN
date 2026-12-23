import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  createInitialMockState,
  MOCK_ADMIN_ID,
  PRIMARY_BATCH_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// An update batch says when it started, who started it, the reason they
// gave, whether nodes restart their data-plane service and when it last
// changed; its ID is shown once, as a reference. The node page links to the
// batch in words, not by its ID, and opens it on the nodes in its state.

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

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

const MOCK_REASON = '發布已核准的節點程式版本 1.1.0';
const OTHER_ADMIN_ID = '6a7d5389-5347-41a4-9cd7-000000000158';

describe('an update batch says when, by whom and why it started', () => {
  it('TestUPD02_MockBatchHasTheDetailsTheseTestsExpect', () => {
    const state = createInitialMockState('admin');
    expect(state.updateBatch.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(state.updateBatch.created_by).toBe(MOCK_ADMIN_ID);
    expect(state.updateBatch.reason).toBe(MOCK_REASON);
    expect(state.updateBatch.requires_service_restart).toBe(true);
    expect(state.updateBatch.created_at).toBe('2026-10-28T14:05:00Z');
    expect(state.updateBatch.updated_at).toBe('2026-10-28T14:07:00Z');
    expect(state.nodes[SAFETY_FAILED_NODE_ID]?.update?.batch_id).toBe(PRIMARY_BATCH_ID);
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_BatchStartedByYouSaysWhenWhyAndWhetherNodesRestart_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/updates');
      const card = await screen.findByTestId('update-batch-progress-card', undefined, {
        timeout: 10000,
      });
      expect(
        within(card).getByRole('heading', {
          level: 2,
          name: dict['admin.updates.batchTitle'],
        }),
      ).toBeInTheDocument();

      expect(screen.getByTestId('batch-started').textContent).toBe(
        fill(dict['admin.updates.batchStartedByYou'], {
          time: formatLocaleWithUtc('2026-10-28T14:05:00Z', locale),
        }),
      );
      expect(screen.getByTestId('batch-reason').textContent).toBe(
        fill(dict['admin.updates.batchReason'], { reason: MOCK_REASON }),
      );
      expect(screen.getByTestId('batch-restart').textContent).toBe(
        dict['admin.updates.restartRequiredYes'],
      );
      expect(screen.getByTestId('batch-updated-at').textContent).toBe(
        fill(dict['admin.updates.batchUpdatedAt'], {
          time: formatLocaleWithUtc('2026-10-28T14:07:00Z', locale),
        }),
      );
      expect(screen.getByTestId('batch-id').textContent).toBe(
        fill(dict['admin.updates.batchId'], { id: PRIMARY_BATCH_ID }),
      );
      // The ID shows once, as a reference, not in the heading.
      const details = screen.getByTestId('batch-details');
      expect(details.textContent?.split(PRIMARY_BATCH_ID).length).toBe(2);
      expect(details).not.toHaveTextContent(MOCK_ADMIN_ID);
      for (const raw of ['created_by', 'requires_service_restart', 'updated_at']) {
        expect(details).not.toHaveTextContent(raw);
      }
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_BatchStartedByAnotherAdminWithNoReasonSaysSo_${locale}`, async () => {
      const batch = structuredClone(createInitialMockState('admin').updateBatch);
      batch.created_by = OTHER_ADMIN_ID;
      batch.reason = '';
      batch.requires_service_restart = false;
      server.use(
        http.get('/api/v1/admin/update-batches/:batchId', () => HttpResponse.json(batch)),
      );

      renderAdmin(locale, '/admin/updates');
      const started = await screen.findByTestId('batch-started', undefined, {
        timeout: 10000,
      });
      expect(started.textContent).toBe(
        fill(dict['admin.updates.batchStartedBy'], {
          time: formatLocaleWithUtc('2026-10-28T14:05:00Z', locale),
          admin: OTHER_ADMIN_ID,
        }),
      );
      expect(screen.getByTestId('batch-reason').textContent).toBe(
        dict['admin.updates.batchNoReason'],
      );
      expect(screen.getByTestId('batch-restart').textContent).toBe(
        dict['admin.updates.restartRequiredNo'],
      );
    }, 20000);

    it(`TestUPD02_NodePageLinksToItsBatchInWords_${locale}`, async () => {
      const { container } = renderAdmin(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      const link = await screen.findByTestId('node-detail-batch-link', undefined, {
        timeout: 10000,
      });
      expect(link.textContent).toBe(`${dict['admin.nodeDetail.openBatch']} →`);
      // The batch read finds the node rolled back, so the batch opens on its
      // rolled-back nodes.
      await waitFor(() =>
        expect(link.getAttribute('href')).toBe(
          `/admin/updates?batch_id=${encodeURIComponent(PRIMARY_BATCH_ID)}&target_state=rolled_back`,
        ),
      );
      await assertAccessible(container);
    }, 20000);
  }
});
