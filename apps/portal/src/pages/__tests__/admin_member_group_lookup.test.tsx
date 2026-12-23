import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import { ALL_PAGES_MAX_PAGES } from '../../lib/allPages';
import {
  createInitialMockState,
  PRIMARY_MEMBER_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

function renderMember() {
  setMockPersona('admin');
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/members/' + PRIMARY_MEMBER_ID]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

const state = createInitialMockState();
const target = state.groups.find((g) => g.group_id === SECONDARY_GROUP_ID)!;
for (const repeat of [true, false]) {
  it(`TestD057_LookupGroupAfter${repeat ? 'RepeatedCursor' : 'Page20'}`, async () => {
    let pages = 0;
    server.use(
      http.get('/api/v1/admin/members/:memberId', () =>
        HttpResponse.json({ ...state.memberDetail, member_group_ids: [] }),
      ),
      http.get('/api/v1/admin/groups', ({ request }) => {
        const query = new URL(request.url).searchParams;
        if (query.get('code') === target.code || query.get('cursor') === '20')
          return HttpResponse.json({ items: [target], next_cursor: null });
        pages++;
        return HttpResponse.json({
          items: [],
          next_cursor: repeat ? 'same' : String(pages),
        });
      }),
    );
    renderMember();
    const input = await screen.findByTestId('member-group-code');
    expect(pages).toBe(repeat ? 2 : ALL_PAGES_MAX_PAGES);
    expect(screen.queryByTestId('member-no-groups')).toBeNull();
    fireEvent.change(input, { target: { value: target.code } });
    fireEvent.click(screen.getByTestId('member-group-lookup'));
    const choice = await screen.findByTestId('member-group-' + target.group_id);
    fireEvent.click(choice);
    expect(choice).toBeChecked();
  });
}

it('TestD057_FailedIntermediateGroupPageCanRetry', async () => {
  let failed = false;
  server.use(
    http.get('/api/v1/admin/groups', ({ request }) => {
      if (!new URL(request.url).searchParams.has('cursor'))
        return HttpResponse.json({ items: [], next_cursor: 'next' });
      if (!failed) {
        failed = true;
        return HttpResponse.error();
      }
      return HttpResponse.json({ items: [target], next_cursor: null });
    }),
  );
  renderMember();
  const retry = await screen.findByTestId('member-groups-error-retry-btn');
  expect(screen.queryByTestId('member-no-groups')).toBeNull();
  fireEvent.click(retry);
  expect(await screen.findByTestId('member-group-' + target.group_id)).toBeVisible();
});
