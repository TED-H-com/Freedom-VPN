import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §18: an update batch the portal could not read leaves what it would have
// shown unknown. The pages say so and offer a retry, rather than reading the
// gap as "not reported", a calm count or "no update running". The node page
// also names the update state in words, not the code control stores.

const LOCALES: ReadonlyArray<readonly [Locale, Record<TranslationKey, string>]> = [
  ['zh-TW', zhTW],
  ['en', en],
];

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

// Fails the update batch read until the returned switch turns it off; after
// that the usual mock answers.
function failBatchReads(requestId: string): { stop: () => void } {
  let failing = true;
  server.use(
    http.get('/api/v1/admin/update-batches/:batchId', () =>
      failing ? unavailable(requestId) : undefined,
    ),
  );
  return {
    stop: () => {
      failing = false;
    },
  };
}

describe('the node page names the update state', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD_NodePageNamesTheUpdateStateInWords_${locale}`, async () => {
      // The mock's first node has no update; this one is in the batch.
      const { container } = renderAt(`/admin/nodes/${SAFETY_FAILED_NODE_ID}`, locale);

      const section = await screen.findByTestId('node-update-target-evidence-section');
      // The batch reports this node's target as rolled back.
      await waitFor(() =>
        expect(section).toHaveTextContent(dict['admin.updates.state.rolledBack']),
      );
      expect(section).not.toHaveTextContent('rolled_back');
      await assertAccessible(container);
    });
  }
});

describe('an update batch that could not be read', () => {
  for (const [locale, dict] of LOCALES) {
    it(`Test18_NodePageSaysTheUpdateBatchCouldNotLoad_${locale}`, async () => {
      const batch = failBatchReads('req-node-batch-503');
      const user = userEvent.setup();
      const { container } = renderAt(`/admin/nodes/${SAFETY_FAILED_NODE_ID}`, locale);

      const alert = await screen.findByTestId('node-update-batch-error');
      expect(alert).toHaveTextContent('req-node-batch-503');
      const section = screen.getByTestId('node-update-target-evidence-section');
      expect(section).toHaveTextContent(dict['admin.nodeDetail.updateBatchUnreadable']);
      // The node's own report still names its state, in words.
      expect(section).toHaveTextContent(dict['admin.updates.state.downloading']);
      for (const id of [
        'node-detail-target-policy-gen',
        'node-detail-target-policy-refs',
      ]) {
        const evidence = screen.getByTestId(id);
        expect(evidence).toHaveTextContent(dict['admin.updates.evidenceUnavailable']);
        expect(evidence).not.toHaveTextContent(dict['admin.updates.evidenceNotReported']);
      }
      await assertAccessible(container);

      batch.stop();
      await user.click(screen.getByTestId('node-update-batch-error-retry-btn'));

      await waitFor(() =>
        expect(screen.queryByTestId('node-update-batch-error')).not.toBeInTheDocument(),
      );
      // Once read, the batch's own evidence replaces "unknown".
      const policyGen = screen.getByTestId('node-detail-target-policy-gen');
      expect(policyGen).toHaveTextContent('127');
      expect(policyGen).not.toHaveTextContent(dict['admin.updates.evidenceUnavailable']);
      expect(section).toHaveTextContent(dict['admin.updates.state.rolledBack']);
    });

    it(`Test18_OverviewSaysTheUpdateCountIsUnknown_${locale}`, async () => {
      const batch = failBatchReads('req-overview-batch-503');
      const user = userEvent.setup();
      const { container } = renderAt('/admin', locale);

      const lead = await screen.findByTestId('admin-overview-batch-unreadable');
      expect(lead).toHaveTextContent(dict['admin.overview.batchUnreadable']);
      expect(screen.getByTestId('admin-overview-batch-error')).toHaveTextContent(
        'req-overview-batch-503',
      );
      const card = screen.getByTestId('card-update-attention');
      expect(card).toHaveTextContent(dict['common.unknown']);
      await assertAccessible(container);

      batch.stop();
      await user.click(screen.getByTestId('admin-overview-batch-error-retry-btn'));

      await waitFor(() =>
        expect(
          screen.queryByTestId('admin-overview-batch-unreadable'),
        ).not.toBeInTheDocument(),
      );
      expect(screen.getByTestId('card-update-attention')).not.toHaveTextContent(
        dict['common.unknown'],
      );
    });

    it(`Test18_FleetUpdatesSaysItCouldNotCheckForARunningUpdate_${locale}`, async () => {
      let nodesFailing = false;
      server.use(
        http.get('/api/v1/admin/nodes', () =>
          nodesFailing ? unavailable('req-discovery-503') : undefined,
        ),
      );
      const user = userEvent.setup();
      const { container } = renderAt('/admin/updates', locale);

      // With no batch named, the page looks for one among the nodes.
      const lookup = await screen.findByTestId('batch-id-lookup-input');
      nodesFailing = true;
      await user.clear(lookup);
      await user.click(screen.getByTestId('load-batch-btn'));

      const failed = await screen.findByTestId('admin-updates-discovery-failed');
      expect(failed).toHaveTextContent(dict['admin.updates.discoveryFailed']);
      expect(screen.getByTestId('admin-updates-discovery-error')).toHaveTextContent(
        'req-discovery-503',
      );
      // Without the node read, the page cannot say that no update is running.
      expect(screen.queryByTestId('admin-updates-no-batch')).toBeNull();
      // Looking up a batch by its ID still works.
      expect(screen.getByTestId('batch-id-lookup-input')).toBeInTheDocument();
      await assertAccessible(container);

      nodesFailing = false;
      await user.click(screen.getByTestId('admin-updates-discovery-error-retry-btn'));

      await waitFor(() =>
        expect(
          screen.queryByTestId('admin-updates-discovery-failed'),
        ).not.toBeInTheDocument(),
      );
      // The running batch the nodes name is found and shown.
      await waitFor(() =>
        expect(screen.getByTestId('batch-id-lookup-input')).not.toHaveValue(''),
      );
    });

    it(`Test18_FleetUpdatesBatchReadOffersARetry_${locale}`, async () => {
      const batch = failBatchReads('req-updates-batch-503');
      const user = userEvent.setup();
      renderAt('/admin/updates', locale);

      const alert = await screen.findByTestId('admin-updates-action-error');
      expect(alert).toHaveTextContent('req-updates-batch-503');
      expect(
        screen.getByTestId('admin-updates-action-error-retry-btn'),
      ).toHaveTextContent(dict['common.retry']);

      batch.stop();
      await user.click(screen.getByTestId('admin-updates-action-error-retry-btn'));

      await waitFor(() =>
        expect(
          screen.queryByTestId('admin-updates-action-error'),
        ).not.toBeInTheDocument(),
      );
    });
  }
});
