import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import registration from '../../../../../contracts/examples/valid/ReleaseRegisterRequest.json';
import { AppRoutes } from '../../App';
import { apiClient, type UpdateBatchCreateRequest } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS as examples,
  createInitialMockState,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

afterEach(() => vi.restoreAllMocks());

async function openUpdates() {
  setMockPersona('admin');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/updates']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  await screen.findByTestId('admin-fleet-updates-page');
  return client;
}

// Let the mock commit, then lose the answer on its way back to the client.
function loseBatchResponses(count: number, emptyBody = false) {
  const send = globalThis.fetch;
  const attempts: { key: string | null; body: UpdateBatchCreateRequest }[] = [];
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const response = await send(input, init);
    if (init?.method === 'POST' && String(input).endsWith('/admin/update-batches')) {
      attempts.push({
        key: new Headers(init.headers).get('Idempotency-Key'),
        body: JSON.parse(String(init.body)) as UpdateBatchCreateRequest,
      });
      if (attempts.length <= count) {
        if (emptyBody) return new Response(null, { status: response.status });
        throw new TypeError('Lost response');
      }
    }
    return response;
  });
  return attempts;
}

function runBatch(reason: string) {
  fireEvent.change(screen.getByTestId('run-update-reason-input'), {
    target: { value: reason },
  });
  fireEvent.click(screen.getByTestId('run-all-nodes-update-btn'));
}

it('TestUPD01_F3 two retries after commit replay the original generation and make one batch', async () => {
  const client = await openUpdates();
  const attempts = loseBatchResponses(2);
  const generation = createInitialMockState().releaseList.fleet.generation;
  const afterCommit = String(BigInt(generation) + 1n);
  for (let i = 1; i <= 2; i++) {
    runBatch('Install update');
    await waitFor(() => expect(attempts).toHaveLength(i), { timeout: 10000 });
    await screen.findByTestId('admin-updates-action-error');
    await waitFor(
      () => {
        expect(client.isFetching()).toBe(0);
        expect(screen.getByTestId('fleet-default-release')).toHaveTextContent(
          examples.Release.product_version,
        );
      },
      { timeout: 10000 },
    );
  }
  runBatch('Install update');
  await waitFor(() => expect(attempts).toHaveLength(3), { timeout: 10000 });
  expect(attempts[0]?.key).toBeTruthy();
  expect(attempts[0]?.body.expected_generation).toBe(generation);
  expect(attempts.slice(1)).toEqual([attempts[0], attempts[0]]);
  await screen.findByTestId('update-batch-accepted-banner');
  expect((await apiClient.listReleases()).fleet.generation).toBe(afterCommit);
}, 20000);

it('TestUPD01_F3 a changed command gets its own key after a lost response', async () => {
  const client = await openUpdates();
  const attempts = loseBatchResponses(1);
  runBatch('First');
  await screen.findByTestId('admin-updates-action-error');
  await waitFor(() => expect(client.isFetching()).toBe(0));
  runBatch('Changed reason');
  await waitFor(() => expect(attempts).toHaveLength(2));
  expect(attempts[1]?.key).not.toBe(attempts[0]?.key);
  expect(attempts[1]?.body.reason).toBe('Changed reason');
  await screen.findByTestId('update-batch-accepted-banner');
});

function registerRelease() {
  fireEvent.change(screen.getByTestId('register-manifest-url-input'), {
    target: { value: registration.manifest_url },
  });
  fireEvent.change(screen.getByTestId('register-manifest-json-input'), {
    target: { value: JSON.stringify(registration.manifest) },
  });
  fireEvent.click(screen.getByTestId('register-release-submit-btn'));
}

it.each(['failed', 'succeeded'])(
  'TestUPD02_F5 follows 202 verification to %s and refreshes evidence',
  async (status) => {
    const operation = {
      ...examples.Operation,
      kind: 'release.register',
      status: 'pending',
      steps: [],
    };
    let finish!: () => void;
    const pending = new Promise<void>((resolve) => {
      finish = resolve;
    });
    let completed = false;
    let readBack = false;
    server.use(
      http.post('/api/v1/admin/releases', () =>
        HttpResponse.json(operation, { status: 202 }),
      ),
      http.get(`/api/v1/admin/operations/${operation.operation_id}`, async () => {
        await pending;
        completed = true;
        return HttpResponse.json({ ...operation, status });
      }),
      http.get('/api/v1/admin/releases', () => {
        if (completed) readBack = true;
        return HttpResponse.json(examples.ReleaseList);
      }),
    );
    await openUpdates();
    registerRelease();
    const panel = within(screen.getByTestId('register-release-card'));
    await waitFor(() =>
      expect(
        panel.queryByTestId('register-release-success') ??
          panel.queryByTestId('operation-banner'),
      ).not.toBeNull(),
    );
    expect(panel.queryByTestId('register-release-success')).toBeNull();
    expect(panel.getByTestId('operation-banner')).toHaveAttribute(
      'data-operation-status',
      'pending',
    );
    finish();
    await waitFor(() =>
      expect(panel.getByTestId('operation-banner')).toHaveAttribute(
        'data-operation-status',
        status,
      ),
    );
    await waitFor(() => expect(readBack).toBe(true));
    expect(panel.queryByTestId('register-release-success')).toBeNull();
  },
);

it('TestUPD02_F5 a 201 receipt names the registered release', async () => {
  server.use(
    http.post('/api/v1/admin/releases', () =>
      HttpResponse.json(examples.Release, { status: 201 }),
    ),
  );
  await openUpdates();
  registerRelease();
  expect(await screen.findByTestId('register-release-success')).toHaveTextContent(
    examples.Release.product_version,
  );
  expect(screen.queryByTestId('operation-banner')).toBeNull();
});

it('TestUPD01_F3 mock rejects a changed payload under the same key before checking generation', async () => {
  setMockPersona('admin');
  const { fleet } = await apiClient.listReleases();
  const body: UpdateBatchCreateRequest = {
    release_id: examples.Release.release_id,
    scope: 'all_nodes',
    expected_generation: fleet.generation,
    set_fleet_default: true,
    reason: 'Update',
  };
  const receipt = await apiClient.createUpdateBatch(body, 'test-batch');
  await expect(
    apiClient.createUpdateBatch({ ...body, reason: 'Changed' }, 'test-batch'),
  ).rejects.toMatchObject({ status: 409, code: 'IDEMPOTENCY_CONFLICT' });
  await expect(apiClient.createUpdateBatch(body, 'test-batch')).resolves.toEqual(receipt);
});

it('TestUPD01_F3 refreshing a partial picker never retargets a retry to an earlier release', async () => {
  const { releaseList } = createInitialMockState();
  const later = releaseList.items[1]!;
  server.use(
    http.get('/api/v1/admin/releases', ({ request }) => {
      const page = Number(new URL(request.url).searchParams.get('cursor') ?? '1');
      const items = page === 1 ? [releaseList.items[0]] : page === 21 ? [later] : [];
      return HttpResponse.json({
        fleet: releaseList.fleet,
        items,
        next_cursor: page === 21 ? null : String(page + 1),
      });
    }),
  );
  const client = await openUpdates();
  const attempts = loseBatchResponses(1);
  fireEvent.click(screen.getByTestId('update-releases-more'));
  await screen.findByText(/1\.0\.9/, { selector: 'option' });
  const picker = screen.getByTestId('target-release-select');
  fireEvent.change(picker, { target: { value: later.release_id } });
  runBatch('Later release');
  await screen.findByTestId('admin-updates-action-error');
  await waitFor(() => expect(client.isFetching()).toBe(0));
  await waitFor(() => expect(screen.getByTestId('update-releases-more')).toBeEnabled());
  expect(screen.getByTestId('run-all-nodes-update-btn')).toBeDisabled();
  fireEvent.click(screen.getByTestId('update-releases-more'));
  await waitFor(() => expect(picker).toHaveValue(later.release_id));
  runBatch('Later release');
  await screen.findByTestId('update-batch-accepted-banner');
  expect(attempts[1]).toEqual(attempts[0]);
}, 15000);

it('TestUPD01_F3 a missing batch receipt leaves the command available for replay', async () => {
  await openUpdates();
  const attempts = loseBatchResponses(1, true);
  runBatch('Same update');
  await waitFor(() =>
    expect(
      screen.queryByTestId('update-batch-accepted-banner') ??
        screen.queryByTestId('admin-updates-action-error'),
    ).not.toBeNull(),
  );
  expect(screen.queryByTestId('update-batch-accepted-banner')).toBeNull();
  await waitFor(() =>
    expect(screen.getByTestId('run-all-nodes-update-btn')).toBeEnabled(),
  );
  runBatch('Same update');
  await screen.findByTestId('update-batch-accepted-banner');
  expect(attempts[1]).toEqual(attempts[0]);
});
