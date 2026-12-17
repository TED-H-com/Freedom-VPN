import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { updateStateLabel } from '../../lib/updateWords';
import {
  createInitialMockState,
  PRIMARY_BATCH_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node page's update line names the release the node's batch installs,
// by its version, instead of the batch's ID. The batch ID stays only when
// the batch cannot be read, since the page then cannot see the release.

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

function stateWords(dict: typeof en, code: string): string {
  const key = updateStateLabel(code);
  if (!key) throw new Error(`no words for ${code}`);
  return dict[key];
}

const mock = createInitialMockState('admin');
const node = mock.nodes[SAFETY_FAILED_NODE_ID]!;
const target = mock.updateBatch.targets.find((t) => t.node_id === SAFETY_FAILED_NODE_ID)!;
const RELEASE_VERSION = mock.releaseList.items.find(
  (r) => r.release_id === mock.updateBatch.release_id,
)!.product_version;

describe("the node page's update line names the release", () => {
  it('TestUPD02_MockNodeAndBatchHaveTheUpdateTheseTestsExpect', () => {
    expect(node.update?.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(mock.updateBatch.batch_id).toBe(PRIMARY_BATCH_ID);
    expect(target).toBeDefined();
    expect(RELEASE_VERSION).toBe('1.1.0');
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_NodeUpdateLineNamesTheReleaseNotTheBatch_${locale}`, async () => {
      const { container } = renderAdmin(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      const summary = await screen.findByTestId('node-update-summary');
      const expected = fill(dict['admin.nodeDetail.updateSummaryRelease'], {
        release: RELEASE_VERSION,
        generation: target.generation,
        state: stateWords(dict, target.state),
      });
      await waitFor(() => expect(summary.textContent).toBe(expected));
      expect(summary.textContent).not.toContain(PRIMARY_BATCH_ID);
      await assertAccessible(container);
    });

    it(`TestUPD02_NodeUpdateLineKeepsTheBatchIdWhenTheBatchCannotBeRead_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/update-batches/:batchId', () =>
          HttpResponse.json(
            {
              error: {
                code: 'DEPENDENCY_UNAVAILABLE',
                message: 'Store unavailable.',
                request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000160',
                retryable: true,
              },
            },
            { status: 503 },
          ),
        ),
      );
      renderAdmin(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      await screen.findByTestId('node-update-batch-error');
      expect(screen.getByTestId('node-update-summary').textContent).toBe(
        fill(dict['admin.nodeDetail.updateSummary'], {
          batch: PRIMARY_BATCH_ID,
          generation: node.update!.generation,
          state: stateWords(dict, node.update!.state),
        }),
      );
      expect(screen.getByTestId('node-update-summary').textContent).not.toContain(
        RELEASE_VERSION,
      );
    });
  }
});
