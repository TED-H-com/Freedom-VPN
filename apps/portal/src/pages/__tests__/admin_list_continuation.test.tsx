import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider } from '../../i18n';
import {
  createInitialMockState,
  PRIMARY_BATCH_ID,
  PRIMARY_GROUP_ID,
  PRIMARY_NODE_ID,
  PRIMARY_RELEASE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

function openPage(path: string) {
  setMockPersona('admin');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

const pageNumber = (request: Request) =>
  Number(new URL(request.url).searchParams.get('cursor') ?? '1');
const id = (n: number) => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;

function serveNodes() {
  const pages: number[] = [];
  server.use(
    http.get('/api/v1/admin/nodes', ({ request }) => {
      const page = pageNumber(request);
      pages.push(page);
      if (page === 21) {
        return HttpResponse.json({
          items: [
            {
              node_id: PRIMARY_NODE_ID,
              lifecycle_state:
                new URL(request.url).searchParams.get('lifecycle_state') ?? 'registered',
              update: { batch_id: PRIMARY_BATCH_ID },
            },
          ],
          next_cursor: null,
        });
      }
      const items = Array.from({ length: 100 }, (_, i) => ({
        node_id: id(page * 100 + i),
        lifecycle_state: 'revoked',
        name: `Revoked ${page}-${i}`,
        region: 'test',
      }));
      return HttpResponse.json({ items, next_cursor: String(page + 1) });
    }),
  );
  return pages;
}

it('TestUPD01_F6 waits for the live node on page 21 before counting or deciding there is no batch', async () => {
  const pages = serveNodes();
  openPage('/admin/updates');
  const count = await screen.findByTestId('update-reach-count', undefined, {
    timeout: 10000,
  });
  expect(pages).not.toContain(21);
  expect(count).not.toHaveTextContent(
    en['admin.updates.reachCount'].replace('{count}', '0'),
  );
  expect(screen.queryByTestId('admin-updates-no-batch')).toBeNull();
  fireEvent.click(screen.getByTestId('update-nodes-more'));
  await screen.findByTestId('update-batch-progress-card');
  expect(screen.getByTestId('batch-id-lookup-input')).toHaveValue(PRIMARY_BATCH_ID);
  expect(screen.getByTestId('update-reach-count')).toHaveTextContent(
    en['admin.updates.reachCount'].replace('{count}', '1'),
  );
  expect(pages).toHaveLength(21);
}, 20000);

it('TestAT07_F7 waits for a linked revoked node beyond the cutoff and submits its original ID', async () => {
  const pages = serveNodes();
  setMockNodeOverride(PRIMARY_NODE_ID, { lifecycle_state: 'revoked' });
  let release!: () => void;
  const blocked = new Promise<void>((resolve) => {
    release = resolve;
  });
  let lookingUp = false;
  const bodies: unknown[] = [];
  server.use(
    http.get(`/api/v1/admin/nodes/${PRIMARY_NODE_ID}`, async () => {
      lookingUp = true;
      await blocked;
    }),
    http.post('/api/v1/admin/enrollments', async ({ request }) => {
      bodies.push(await request.clone().json());
    }),
  );
  openPage(`/admin/nodes/new?reinstall=${PRIMARY_NODE_ID}`);
  const submit = await screen.findByTestId('create-enrollment-submit-btn');
  await screen.findByText('Revoked 20-99, test', undefined, { timeout: 10000 });
  try {
    expect(submit).toBeDisabled();
    await waitFor(() => expect(lookingUp).toBe(true));
    expect(screen.getByTestId('enr-target-select')).toHaveValue(PRIMARY_NODE_ID);
    expect(screen.queryByTestId('enr-reinstall-unavailable')).toBeNull();
    fireEvent.submit(submit.closest('form')!);
    expect(bodies).toHaveLength(0);
  } finally {
    release();
  }
  await screen.findByTestId('enr-reinstall-keeps', undefined, { timeout: 10000 });
  expect(pages).toHaveLength(20);
  fireEvent.click(submit);
  await screen.findByTestId('one-time-enrollment-banner', undefined, { timeout: 10000 });
  expect(bodies).toEqual([expect.objectContaining({ node_id: PRIMARY_NODE_ID })]);
}, 20000);

for (const kind of ['groups', 'releases'] as const) {
  const groups = kind === 'groups';
  const url = groups ? '/admin/nodes/new' : '/admin/updates';
  const more = groups ? 'enr-groups-more' : 'update-releases-more';
  const empty = groups ? 'enr-no-groups' : 'no-approved-release-note';
  const { groups: groupList, releaseList } = createInitialMockState();
  const item = groups ? groupList[0]! : releaseList.items[0]!;
  const response = (items: unknown[], next: string | null) =>
    HttpResponse.json({
      ...(!groups && { fleet: releaseList.fleet }),
      items,
      next_cursor: next,
    });
  const verifyChoice = async () => {
    if (groups) {
      const choice = await screen.findByTestId(`enr-group-${PRIMARY_GROUP_ID}`);
      fireEvent.click(choice);
      expect(choice).toBeChecked();
    } else {
      await waitFor(() =>
        expect(screen.getByTestId('target-release-select')).toHaveValue(
          PRIMARY_RELEASE_ID,
        ),
      );
      expect(screen.getByTestId('run-all-nodes-update-btn')).toBeEnabled();
    }
  };

  it(`Test14_F8 offers ${kind} on page 21 without claiming absence`, async () => {
    const pages: number[] = [];
    server.use(
      http.get(`/api/v1/admin/${kind}`, ({ request }) => {
        const page = pageNumber(request);
        pages.push(page);
        if (page === 21) return response([item], null);
        return response(
          [
            groups
              ? { ...item, group_id: id(page), code: `g${page}` }
              : { ...item, release_id: id(page), support_state: 'not_approved' },
          ],
          String(page + 1),
        );
      }),
    );
    openPage(url);
    await waitFor(() => expect(pages).toHaveLength(20));
    await screen.findByTestId(more);
    expect(screen.queryByTestId(empty)).toBeNull();
    fireEvent.click(screen.getByTestId(more));
    await verifyChoice();
    expect(pages).toHaveLength(21);
    expect(screen.queryByTestId(more)).toBeNull();
  }, 15000);

  it(`Test14_F8 stops a repeated ${kind} cursor and lets the operator retry`, async () => {
    let reads = 0;
    server.use(
      http.get(`/api/v1/admin/${kind}`, () => {
        reads++;
        return reads <= 2 ? response([], 'loop') : response([item], null);
      }),
    );
    openPage(url);
    expect(await screen.findByTestId(more)).toHaveTextContent(en['common.retry']);
    expect(screen.queryByTestId(empty)).toBeNull();
    expect(screen.queryByTestId('registered-releases-none')).toBeNull();
    expect(reads).toBe(2);
    fireEvent.click(screen.getByTestId(more));
    await verifyChoice();
  });

  it(`Test14_F8 retries a failed intermediate page of ${kind} without asserting absence`, async () => {
    let fail = true;
    server.use(
      http.get(`/api/v1/admin/${kind}`, ({ request }) => {
        if (pageNumber(request) === 1) return response([], '2');
        if (fail) return HttpResponse.error();
        return response([item], null);
      }),
    );
    openPage(url);
    const retry = await screen.findByTestId(
      groups ? 'enr-groups-error-retry-btn' : 'admin-updates-error-retry-btn',
    );
    expect(screen.queryByTestId(empty)).toBeNull();
    fail = false;
    fireEvent.click(retry);
    await verifyChoice();
  });

  it(`Test14_F8 retries page 21 of ${kind} from its cursor`, async () => {
    let reads = 0;
    server.use(
      http.get(`/api/v1/admin/${kind}`, ({ request }) => {
        const page = pageNumber(request);
        reads++;
        if (page !== 21) return response([], String(page + 1));
        if (reads === 21) return HttpResponse.error();
        return response([item], null);
      }),
    );
    openPage(url);
    fireEvent.click(await screen.findByTestId(more));
    const retry = await screen.findByTestId(
      groups ? 'enr-groups-error-retry-btn' : 'admin-updates-error-retry-btn',
    );
    expect(screen.queryByTestId(empty)).toBeNull();
    fireEvent.click(retry);
    await verifyChoice();
    expect(reads).toBe(22);
  });
}

it('TestAT07_F7 a failed direct lookup stays blocked until the operator chooses a new node', async () => {
  server.use(
    http.get('/api/v1/admin/nodes', () =>
      HttpResponse.json({ items: [], next_cursor: 'loop' }),
    ),
    http.get(`/api/v1/admin/nodes/${PRIMARY_NODE_ID}`, () => HttpResponse.error()),
  );
  openPage(`/admin/nodes/new?reinstall=${PRIMARY_NODE_ID}`);
  await screen.findByTestId('enr-target-error-retry-btn');
  const submit = screen.getByTestId('create-enrollment-submit-btn');
  expect(submit).toBeDisabled();
  const picker = screen.getByTestId('enr-target-select');
  expect(picker).toHaveValue(PRIMARY_NODE_ID);
  fireEvent.change(picker, { target: { value: '' } });
  expect(submit).toBeEnabled();
  expect(screen.queryByTestId('enr-target-error')).toBeNull();
});
