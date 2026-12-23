import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import { createInitialMockState } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

function Location() {
  return <output data-testid="search">{useLocation().search}</output>;
}

function renderDevices() {
  setMockPersona('admin');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/devices?traffic_only=true']}>
            <AppRoutes />
            <Location />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  return client;
}

for (const change of ['clear', 'connections', 'draft', 'error']) {
  it(`TestAT02_IgnoreDelayedSearchAfter_${change}`, async () => {
    let release!: () => void;
    const deferred = new Promise<void>((resolve) => {
      release = resolve;
    });
    let waiting = false;
    const member = {
      ...createInitialMockState().memberList.items[0]!,
      display_name: 'Fixture',
    };
    server.use(
      http.get('/api/v1/admin/members', async ({ request }) => {
        if (!new URL(request.url).searchParams.has('cursor'))
          return HttpResponse.json({ items: [], next_cursor: 'last' });
        waiting = true;
        await deferred;
        if (change === 'error') return HttpResponse.error();
        const items =
          change === 'draft'
            ? [member, { ...member, member_id: crypto.randomUUID() }]
            : [member];
        return HttpResponse.json({ items, next_cursor: null });
      }),
    );
    const client = renderDevices();
    const draft = await screen.findByTestId('admin-devices-member-filter', undefined, {
      timeout: 10000,
    });
    fireEvent.change(draft, { target: { value: 'Fixture' } });
    fireEvent.click(screen.getByTestId('admin-devices-apply-member-filter'));
    await waitFor(() => expect(waiting).toBe(true), { timeout: 10000 });
    if (change === 'clear') {
      fireEvent.click(screen.getByTestId('admin-devices-clear-filters-btn'));
    } else if (change === 'connections') {
      fireEvent.change(screen.getByTestId('admin-devices-connections-filter'), {
        target: { value: 'true' },
      });
    } else {
      fireEvent.change(draft, { target: { value: 'New text' } });
    }
    const expected = screen.getByTestId('search').textContent;
    await act(async () => {
      release();
      await waitFor(
        () => expect(client.isFetching({ queryKey: ['admin', 'members'] })).toBe(0),
        { timeout: 10000 },
      );
    });
    expect(screen.getByTestId('search').textContent).toBe(expected);
    expect(screen.queryByTestId('admin-devices-member-matches')).toBeNull();
    expect(screen.queryByTestId('admin-devices-member-find-error')).toBeNull();
    expect(draft).toHaveValue(
      change === 'clear' ? '' : change === 'connections' ? 'Fixture' : 'New text',
    );
    expect(screen.getByTestId('admin-devices-apply-member-filter')).toBeEnabled();
  }, 20000);
}

it('TestAT02_FiftyClearedOwnerNamesNeedNoMemberReads', async () => {
  const base = createInitialMockState().adminDevices[0]!;
  const items = Array.from({ length: 50 }, () => ({
    ...base,
    member_id: crypto.randomUUID(),
    device_id: crypto.randomUUID(),
    member_display_name: '',
  }));
  let reads = 0;
  server.use(
    http.get('/api/v1/admin/devices', () =>
      HttpResponse.json({ items, next_cursor: null }),
    ),
    http.get('/api/v1/admin/members/:memberId', () => {
      reads++;
      return HttpResponse.json({ display_name: null, email: null });
    }),
  );
  const client = renderDevices();
  await screen.findByTestId('admin-device-row-' + items[49]!.device_id, undefined, {
    timeout: 10000,
  });
  await waitFor(() => expect(client.isFetching()).toBe(0), { timeout: 10000 });
  expect(reads).toBe(0);
  expect(screen.getAllByText('No name given')).toHaveLength(50);
  expect(
    screen.getByTestId('admin-device-member-link-' + items[0]!.device_id),
  ).toHaveAttribute('href', '/admin/members/' + items[0]!.member_id);
}, 20000);
