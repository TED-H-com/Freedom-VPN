import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { apiClient } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import { PRIMARY_GROUP_ID, PRIMARY_NODE_ID, SECONDARY_GROUP_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

function openNode() {
  setMockPersona('admin');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const requests: unknown[] = [];
  server.use(
    http.put('/api/v1/admin/nodes/:id/publication', async ({ request }) => {
      requests.push(await request.clone().json());
    }),
  );
  render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/nodes/${PRIMARY_NODE_ID}`]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  return { requests, client };
}

it('TestNODE01_F1 preserves a group UUID even when a later group uses it as a code', async () => {
  server.use(
    http.get('/api/v1/admin/groups', ({ request }) =>
      HttpResponse.json(
        new URL(request.url).searchParams.has('cursor')
          ? {
              items: [
                {
                  group_id: SECONDARY_GROUP_ID,
                  code: PRIMARY_GROUP_ID,
                  name: 'B',
                  exit_count: 0,
                },
              ],
              next_cursor: null,
            }
          : {
              items: [
                { group_id: PRIMARY_GROUP_ID, code: '1a', name: 'A', exit_count: 1 },
              ],
              next_cursor: 'second',
            },
      ),
    ),
  );
  const { requests } = openNode();
  await screen.findByTestId(`pub-group-checkbox-${PRIMARY_GROUP_ID}`);
  fireEvent.change(screen.getByTestId('node-publication-reason'), {
    target: { value: 'Publish' },
  });
  fireEvent.click(screen.getByTestId('publish-node-btn'));
  await waitFor(() => expect(requests).toHaveLength(1), { timeout: 10000 });
  expect(requests[0]).toMatchObject({ group_ids: [PRIMARY_GROUP_ID] });
  expect((await apiClient.getNode(PRIMARY_NODE_ID)).data.member_group_ids).toEqual([
    PRIMARY_GROUP_ID,
  ]);
  expect(screen.getByTestId('pub-group-checkbox-1a')).toBeChecked();
}, 20000);

it('TestNODE01_F4 keeps the old node and ETag paired and blocks publication until settings refresh', async () => {
  const { requests, client } = openNode();
  await screen.findByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`);
  const key = ['admin', 'node', PRIMARY_NODE_ID];
  const previous = client.getQueryData(key);
  let release!: () => void;
  const blocked = new Promise<void>((resolve) => {
    release = resolve;
  });
  let refreshing = false;
  server.use(
    http.get(`/api/v1/admin/nodes/${PRIMARY_NODE_ID}`, async () => {
      refreshing = true;
      await blocked;
    }),
  );
  fireEvent.click(screen.getByTestId(`edit-node-group-${PRIMARY_GROUP_ID}`));
  fireEvent.click(screen.getByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`));
  fireEvent.change(screen.getByTestId('node-publication-reason'), {
    target: { value: 'Maintenance' },
  });
  fireEvent.click(screen.getByTestId('save-node-patch-btn'));
  await waitFor(() => expect(refreshing).toBe(true));
  try {
    expect.soft(client.getQueryData(key)).toEqual(previous);
    for (const action of ['publish', 'unpublish', 'disable']) {
      const button = screen.getByTestId(`${action}-node-btn`);
      expect.soft(button).toBeDisabled();
      fireEvent.click(button);
    }
    expect(requests).toHaveLength(0);
  } finally {
    release();
  }
  await waitFor(() =>
    expect(screen.getByTestId('pub-group-checkbox-default-members')).toBeChecked(),
  );
  expect(screen.getByTestId('pub-group-checkbox-standard-exits')).not.toBeChecked();
  fireEvent.click(screen.getByTestId('unpublish-node-btn'));
  await waitFor(() => expect(requests).toHaveLength(1));
  expect(requests[0]).toMatchObject({ group_ids: [SECONDARY_GROUP_ID] });
});

it('TestENR04 reviews the current node again without issuing a publication', async () => {
  const { requests, client } = openNode();
  await screen.findByTestId('publication-preflight');
  const key = ['admin', 'node', PRIMARY_NODE_ID];
  const current =
    client.getQueryData<Awaited<ReturnType<typeof apiClient.getNode>>>(key)!;
  client.setQueryData(key, {
    ...current,
    data: {
      ...current.data,
      provisioning_state: 'pending',
      control_status: 'offline',
      safety_status: 'expired',
      data_health: 'unknown',
      dns_policy_evidence: null,
      identity_conflict: { mapping_frozen: true },
      config_generation: { desired: '9007199254740993', applied: '9007199254740992' },
    },
  });
  await screen.findByText(/Restore the agent connection/);
  expect(screen.getByTestId('publication-preflight').querySelectorAll('li')).toHaveLength(
    7,
  );
  fireEvent.click(screen.getByTestId('refresh-publication-checks'));
  await waitFor(() =>
    expect(screen.queryByText(/Restore the agent connection/)).toBeNull(),
  );
  expect(screen.getByTestId('publication-preflight').querySelectorAll('li')).toHaveLength(
    0,
  );
  expect(requests).toHaveLength(0);
});
