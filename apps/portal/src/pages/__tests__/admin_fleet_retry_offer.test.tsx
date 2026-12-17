import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type UpdateBatchRetryRequest } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_BATCH_ID, SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockPersona, setMockUpdateTargetFailed } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A batch-wide retry restarts only failed nodes whose error a retry can fix,
// and control refuses it when there is none. The fleet update page asks
// control for the batch's failed nodes (target_state failed) and offers the
// retry only when one of them can be retried; otherwise it says why not.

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
          <MemoryRouter initialEntries={[`/admin/updates?batch_id=${PRIMARY_BATCH_ID}`]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

// Records which target_state each batch read asked for ('' for none).
function captureBatchReads(): { states: () => string[]; stop: () => void } {
  const states: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method === 'GET' &&
      url.pathname === `/api/v1/admin/update-batches/${PRIMARY_BATCH_ID}`
    ) {
      states.push(url.searchParams.get('target_state') ?? '');
    }
  };
  server.events.on('request:start', listener);
  return {
    states: () => [...states],
    stop: () => server.events.removeListener('request:start', listener),
  };
}

function captureRetries(): {
  bodies: () => Promise<UpdateBatchRetryRequest[]>;
  stop: () => void;
} {
  const pending: Array<Promise<UpdateBatchRetryRequest>> = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method === 'POST' &&
      url.pathname === `/api/v1/admin/update-batches/${PRIMARY_BATCH_ID}/retry`
    ) {
      pending.push(request.clone().json() as Promise<UpdateBatchRetryRequest>);
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies: () => Promise.all(pending),
    stop: () => server.events.removeListener('request:start', listener),
  };
}

afterEach(() => {
  cleanup();
});

const LOCALES = [
  ['en', en],
  ['zh-TW', zhTW],
] as const;

describe('Fleet update page offers the batch retry only when control would retry a node', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_FleetRetryNotOfferedWhenNoNodeFailed_${locale}`, async () => {
      const reads = captureBatchReads();
      const { container } = renderUpdatesPage(locale);
      try {
        await screen.findByTestId('update-batch-progress-card');
        expect(await screen.findByTestId('retry-failed-unavailable')).toHaveTextContent(
          dict['admin.updates.retryNoneFailed'],
        );
        expect(screen.queryByTestId('retry-failed-targets-btn')).toBeNull();
        expect(screen.queryByTestId('retry-update-reason-input')).toBeNull();
        // With no failed node there is nothing to ask control about.
        expect(reads.states()).not.toContain('failed');
      } finally {
        reads.stop();
      }
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_FleetRetryNotOfferedWhenNoFailureCanBeRetried_${locale}`, async () => {
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: false });
      const reads = captureBatchReads();
      renderUpdatesPage(locale);
      try {
        await waitFor(() =>
          expect(screen.getByTestId('retry-failed-unavailable')).toHaveTextContent(
            dict['admin.updates.retryNotAllowed'],
          ),
        );
        expect(screen.queryByTestId('retry-failed-targets-btn')).toBeNull();
        expect(reads.states()).toContain('failed');
      } finally {
        reads.stop();
      }
    }, 20000);

    it(`TestUPD02_FleetRetryOfferedForARetryableFailure_${locale}`, async () => {
      const user = userEvent.setup();
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true });
      const retries = captureRetries();
      const { container } = renderUpdatesPage(locale);
      try {
        const button = await screen.findByTestId('retry-failed-targets-btn');
        expect(button).toHaveTextContent(dict['admin.updates.retryFailedBtn']);
        expect(screen.queryByTestId('retry-failed-unavailable')).toBeNull();
        await assertAccessible(container);

        await user.type(
          screen.getByTestId('retry-update-reason-input'),
          'The package store is back',
        );
        await user.click(button);
        await waitFor(async () => expect(await retries.bodies()).toHaveLength(1));
        expect((await retries.bodies())[0]).toEqual({
          reason: 'The package store is back',
        });
        // The retried node is queued again, so nothing is left to retry.
        await waitFor(() =>
          expect(screen.getByTestId('retry-failed-unavailable')).toHaveTextContent(
            dict['admin.updates.retryNoneFailed'],
          ),
        );
      } finally {
        retries.stop();
      }
    }, 20000);
  }

  it('TestUPD02_FleetRetryStillOfferedWhenTheCheckCannotBeRead', async () => {
    setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: false });
    server.use(
      http.get(`/api/v1/admin/update-batches/${PRIMARY_BATCH_ID}`, ({ request }) => {
        if (new URL(request.url).searchParams.get('target_state') === 'failed') {
          return HttpResponse.json(
            {
              error: {
                code: 'DEPENDENCY_UNAVAILABLE',
                message: 'TEST ONLY unavailable',
                request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000164',
                retryable: true,
              },
            },
            { status: 503 },
          );
        }
        return undefined;
      }),
    );
    renderUpdatesPage('en');
    // Control decides when the page could not check: the retry stays offered.
    expect(await screen.findByTestId('retry-failed-targets-btn')).toBeInTheDocument();
    expect(screen.queryByTestId('retry-failed-unavailable')).toBeNull();
  }, 20000);
});
