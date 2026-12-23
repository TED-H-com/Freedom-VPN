import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import {
  type ReleaseListResponse,
  type UpdateBatchCreateRequest,
  type UpdateBatchRetryRequest,
} from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  PRIMARY_RELEASE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockPersona, setMockUpdateTargetFailed } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §13.3: an operator registers their own signed release. The form starts
// empty and says in words when the pasted manifest is not JSON.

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

function captureRegistrations(): { count: () => number; stop: () => void } {
  let posts = 0;
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/releases') {
      posts += 1;
    }
  };
  server.events.on('request:start', listener);
  return {
    count: () => posts,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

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

function releasesWithSupport(
  support: Record<string, 'approved' | 'not_approved' | 'revoked'>,
): ReleaseListResponse {
  const list = createInitialMockState().releaseList;
  for (const item of list.items) {
    item.support_state = support[item.release_id] ?? item.support_state;
  }
  return list;
}

afterEach(() => {
  cleanup();
});

describe('Admin fleet updates page: register a release (§13.3)', () => {
  it('TestUPD_RegisterReleaseStartsEmptyAndNeedsBothFields', async () => {
    const user = userEvent.setup();
    renderUpdatesPage('en');
    await screen.findByTestId('admin-fleet-updates-page');

    const address = screen.getByTestId('register-manifest-url-input');
    const manifest = screen.getByTestId('register-manifest-json-input');
    const submit = screen.getByTestId('register-release-submit-btn');
    expect(address).toHaveValue('');
    expect(submit).toBeDisabled();

    await user.click(manifest);
    await user.paste('{"signed": {}, "signatures": []}');
    expect(submit).toBeDisabled();

    await user.click(address);
    await user.paste('https://releases.example.org/1.2.0/manifest.json');
    expect(submit).toBeEnabled();
  }, 15000);

  for (const [locale, text] of [
    ['en', 'The signed manifest is not valid JSON.'],
    ['zh-TW', '已簽章的版本清單不是有效的 JSON。'],
  ] as const) {
    it(`TestUPD_RegisterReleaseNamesABadManifestAndSendsNothing_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureRegistrations();
      const { container } = renderUpdatesPage(locale);
      try {
        await screen.findByTestId('admin-fleet-updates-page');
        await user.click(screen.getByTestId('register-manifest-url-input'));
        await user.paste('https://releases.example.org/1.2.0/manifest.json');
        const manifest = screen.getByTestId('register-manifest-json-input');
        await user.click(manifest);
        await user.paste('signed: yes');
        await user.click(screen.getByTestId('register-release-submit-btn'));

        const error = await screen.findByTestId('register-manifest-json-error');
        expect(error).toHaveTextContent(text);
        expect(error).not.toHaveTextContent(/SyntaxError|Unexpected token/);
        expect(manifest).toHaveAttribute('aria-invalid', 'true');
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.count()).toBe(0);

        await user.type(manifest, ' ');
        expect(screen.queryByTestId('register-manifest-json-error')).toBeNull();
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 15000);
  }
});

const REASON_REQUIRED = [
  ['en', 'Reason: Required'],
  ['zh-TW', '原因：必須填寫'],
] as const;

describe('Admin fleet updates page: update and retry record the operator reason (§13.1)', () => {
  for (const [locale, required] of REASON_REQUIRED) {
    it(`TestUPD_UpdateAllNodesSendsTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureBodies<UpdateBatchCreateRequest>(
        (path) => path === '/api/v1/admin/update-batches',
      );
      const { container } = renderUpdatesPage(locale);
      try {
        await screen.findByTestId('admin-fleet-updates-page');
        await screen.findByRole('option', { name: /1\.0\.9/ });
        const reasonInput = screen.getByTestId('run-update-reason-input');
        expect(reasonInput).toHaveValue('');

        await user.click(screen.getByTestId('run-all-nodes-update-btn'));
        expect(screen.getByTestId('run-update-reason-required')).toHaveTextContent(
          required,
        );
        expect(reasonInput).toHaveAttribute('aria-invalid', 'true');
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(await capture.bodies()).toHaveLength(0);

        await user.type(reasonInput, 'Roll out the tunnel fix');
        await user.click(screen.getByTestId('run-all-nodes-update-btn'));
        expect(
          await screen.findByTestId('update-batch-accepted-banner'),
        ).toBeInTheDocument();
        const bodies = await capture.bodies();
        expect(bodies).toHaveLength(1);
        expect(bodies[0]?.reason).toBe('Roll out the tunnel fix');
        expect(bodies[0]?.release_id).toBe(PRIMARY_RELEASE_ID);
        expect(reasonInput).toHaveValue('');
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD_RetryFailedTargetsSendsTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureBodies<UpdateBatchRetryRequest>(
        (path) =>
          path.startsWith('/api/v1/admin/update-batches/') && path.endsWith('/retry'),
      );
      // The page offers the retry only when a failed node can be retried.
      setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true });
      renderUpdatesPage(locale);
      try {
        await screen.findByTestId('retry-failed-targets-btn');
        const reasonInput = screen.getByTestId('retry-update-reason-input');
        expect(reasonInput).toHaveValue('');

        await user.click(screen.getByTestId('retry-failed-targets-btn'));
        expect(screen.getByTestId('retry-update-reason-required')).toHaveTextContent(
          required,
        );
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(await capture.bodies()).toHaveLength(0);

        await user.type(reasonInput, 'Nodes are back online');
        await user.click(screen.getByTestId('retry-failed-targets-btn'));
        await waitFor(async () => expect(await capture.bodies()).toHaveLength(1));
        expect((await capture.bodies())[0]).toEqual({ reason: 'Nodes are back online' });
      } finally {
        capture.stop();
      }
    }, 20000);
  }

  it('TestUPD_UpdateOffersOnlyApprovedReleases', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/admin/releases', () =>
        HttpResponse.json(releasesWithSupport({ [PRIMARY_RELEASE_ID]: 'not_approved' })),
      ),
    );
    const capture = captureBodies<UpdateBatchCreateRequest>(
      (path) => path === '/api/v1/admin/update-batches',
    );
    renderUpdatesPage('en');
    try {
      await screen.findByRole('option', { name: /1\.0\.9/ });
      const select = screen.getByTestId('target-release-select');
      expect(select.querySelectorAll('option')).toHaveLength(1);
      expect(select).toHaveValue(FALLBACK_RELEASE_ID);

      await user.type(screen.getByTestId('run-update-reason-input'), 'Move to 1.0.9');
      await user.click(screen.getByTestId('run-all-nodes-update-btn'));
      await screen.findByTestId('update-batch-accepted-banner');
      expect((await capture.bodies())[0]?.release_id).toBe(FALLBACK_RELEASE_ID);
    } finally {
      capture.stop();
    }
  }, 20000);

  for (const [locale, note] of [
    ['en', 'No release is approved yet, so there is nothing to update the nodes to.'],
    ['zh-TW', '還沒有已核准的版本，所以沒有可以更新節點的版本。'],
  ] as const) {
    it(`TestUPD_NoApprovedReleaseSaysSoAndSendsNothing_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/releases', () =>
          HttpResponse.json(
            releasesWithSupport({
              [PRIMARY_RELEASE_ID]: 'not_approved',
              [FALLBACK_RELEASE_ID]: 'revoked',
            }),
          ),
        ),
      );
      const { container } = renderUpdatesPage(locale);
      expect(await screen.findByTestId('no-approved-release-note')).toHaveTextContent(
        note,
      );
      expect(screen.getByTestId('target-release-select')).toBeDisabled();
      expect(screen.getByTestId('run-all-nodes-update-btn')).toBeDisabled();
      await assertAccessible(container);
    }, 15000);
  }
});

describe('Admin fleet updates page: the fleet in words', () => {
  for (const [locale, text] of [
    [
      'en',
      {
        fallback: 'Fleet default release: 1.0.9',
        serving: 'Releases nodes may serve: 1.0.9, 1.1.0',
      },
    ],
    [
      'zh-TW',
      {
        fallback: '目前全艦隊預設版本：1.0.9',
        serving: '節點可以服務的版本：1.0.9, 1.1.0',
      },
    ],
  ] as const) {
    it(`TestUPD_FleetReleasesNamedByVersion_${locale}`, async () => {
      const { container } = renderUpdatesPage(locale);
      await screen.findByTestId('admin-fleet-updates-page');
      expect(screen.getByTestId('fleet-default-release')).toHaveTextContent(
        text.fallback,
      );
      expect(screen.getByTestId('min-serving-version')).toHaveTextContent(text.serving);
      await assertAccessible(container);
    }, 15000);
  }

  it('TestUPD_ServingReleaseMissingFromTheListKeepsItsID', async () => {
    const list = createInitialMockState().releaseList;
    list.items = list.items.filter((r) => r.release_id !== FALLBACK_RELEASE_ID);
    server.use(http.get('/api/v1/admin/releases', () => HttpResponse.json(list)));
    renderUpdatesPage('en');
    await screen.findByTestId('admin-fleet-updates-page');
    expect(screen.getByTestId('fleet-default-release')).toHaveTextContent(
      FALLBACK_RELEASE_ID,
    );
    expect(screen.getByTestId('min-serving-version')).toHaveTextContent(
      `${FALLBACK_RELEASE_ID}, 1.1.0`,
    );
  });
});

describe('Admin fleet updates page: says when no update is running (§13.12)', () => {
  for (const [locale, text] of [
    ['en', 'No update batch is running or selected.'],
    ['zh-TW', '目前沒有進行中或已選取的更新批次。'],
  ] as const) {
    it(`TestUPD_NoRunningUpdateSaysSo_${locale}`, async () => {
      // No node names an update batch, as on a fresh install.
      server.use(
        http.get('/api/v1/admin/nodes', () =>
          HttpResponse.json({ items: [], next_cursor: null }),
        ),
      );
      const user = userEvent.setup();
      const { container } = renderUpdatesPage(locale);
      // With no batch named, the page looks for one among the nodes.
      const lookup = await screen.findByTestId('batch-id-lookup-input');
      await user.clear(lookup);
      await user.click(screen.getByTestId('load-batch-btn'));

      const note = await screen.findByTestId('admin-updates-no-batch');
      expect(note).toHaveTextContent(text);
      expect(screen.queryByTestId('update-batch-progress-card')).toBeNull();
      await assertAccessible(container);
    }, 15000);
  }

  it('TestUPD_RunningUpdateFoundAmongTheNodesShowsNoNote', async () => {
    const user = userEvent.setup();
    renderUpdatesPage('en');
    const lookup = await screen.findByTestId('batch-id-lookup-input');
    await user.clear(lookup);
    await user.click(screen.getByTestId('load-batch-btn'));

    // The nodes name the running batch, and the page shows it.
    await waitFor(() =>
      expect(screen.getByTestId('batch-id-lookup-input')).not.toHaveValue(''),
    );
    await screen.findByTestId('update-batch-progress-card');
    expect(screen.queryByTestId('admin-updates-no-batch')).toBeNull();
  }, 15000);
});
