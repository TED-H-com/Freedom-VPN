import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { apiClient } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_BATCH_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Paged admin lists say which page the operator is on, counted from the first
// page of the current filters. The cursor control returns is an opaque token,
// so the page never shows it.

const TOKEN = 'opaque-cursor-token-7f3a';

interface PagedList {
  name: string;
  path: string;
  endpoint: string;
  firstPage: () => Promise<object>;
  prevId: string;
  nextId: string;
  pageId: string;
}

const LISTS: PagedList[] = [
  {
    name: 'Nodes',
    path: '/admin/nodes',
    endpoint: '/api/v1/admin/nodes',
    firstPage: () => apiClient.listNodes(),
    prevId: 'nodes-prev-page-btn',
    nextId: 'nodes-next-page-btn',
    pageId: 'nodes-page-number',
  },
  {
    name: 'Members',
    path: '/admin/members',
    endpoint: '/api/v1/admin/members',
    firstPage: () => apiClient.listMembers(),
    prevId: 'members-prev-page-btn',
    nextId: 'members-next-page-btn',
    pageId: 'members-page-number',
  },
  {
    name: 'Devices',
    path: '/admin/devices',
    endpoint: '/api/v1/admin/devices',
    firstPage: () => apiClient.listAdminDevices(),
    prevId: 'admin-devices-prev-page-btn',
    nextId: 'admin-devices-next-page-btn',
    pageId: 'admin-devices-page-number',
  },
  {
    name: 'Groups',
    path: '/admin/groups',
    endpoint: '/api/v1/admin/groups',
    firstPage: () => apiClient.listAdminGroups(),
    prevId: 'groups-prev-page-btn',
    nextId: 'groups-next-page-btn',
    pageId: 'groups-page-number',
  },
  {
    name: 'Audit',
    path: '/admin/audit',
    endpoint: '/api/v1/admin/audit-events',
    firstPage: () => apiClient.listAuditEvents(),
    prevId: 'audit-prev-page-btn',
    nextId: 'audit-next-page-btn',
    pageId: 'audit-page-number',
  },
  {
    name: 'UpdateTargets',
    path: `/admin/updates?batch_id=${PRIMARY_BATCH_ID}`,
    endpoint: '/api/v1/admin/update-batches/:batchId',
    firstPage: () => apiClient.getUpdateBatch(PRIMARY_BATCH_ID),
    prevId: 'batch-targets-prev-btn',
    nextId: 'batch-targets-next-btn',
    pageId: 'batch-targets-page-number',
  },
];

function renderAt(locale: Locale, path: string) {
  cleanup();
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

function pageText(dict: typeof en, page: number): string {
  return dict['common.pagination.page'].replace('{page}', String(page));
}

describe('admin page numbers', () => {
  for (const list of LISTS) {
    for (const [locale, dict] of LOCALES) {
      it(`TestD077_${list.name}ListSaysWhichPageNotTheCursor_${locale}`, async () => {
        setMockPersona('admin');
        const first = await list.firstPage();
        const cursors: Array<string | null> = [];
        server.use(
          http.get(list.endpoint, ({ request }) => {
            const cursor = new URL(request.url).searchParams.get('cursor');
            cursors.push(cursor);
            return HttpResponse.json({ ...first, next_cursor: cursor ? null : TOKEN });
          }),
        );
        const user = userEvent.setup();
        const { container } = renderAt(locale, list.path);

        const page = await screen.findByTestId(list.pageId);
        expect(page.textContent).toBe(pageText(dict, 1));

        await user.click(screen.getByTestId(list.nextId));
        await waitFor(() => expect(cursors.at(-1)).toBe(TOKEN));
        await waitFor(() =>
          expect(screen.getByTestId(list.pageId).textContent).toBe(pageText(dict, 2)),
        );
        expect(document.body.textContent).not.toContain(TOKEN);

        await user.click(screen.getByTestId(list.prevId));
        await waitFor(() =>
          expect(screen.getByTestId(list.pageId).textContent).toBe(pageText(dict, 1)),
        );
        await waitFor(() => expect(cursors.at(-1)).toBeNull());

        await assertAccessible(container);
      }, 20000);
    }
  }
});
