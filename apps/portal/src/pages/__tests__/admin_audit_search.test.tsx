import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { AuditEvent } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { isWholeId, localDayStartUtc } from '../../lib/auditWords';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The audit log is paged and can be long, so the search box looks only at the
// events on the shown page. Control itself filters the whole log by a whole
// request ID, a whole actor ID and a period, so those fields go to control:
// the request ID from an error message finds its event wherever it is.

const TOKEN = 'opaque-cursor-token-a91e';
const OTHER_REQUEST = 'b7e2c1d0-3a4f-4b5c-8d9e-0f1a2b3c4d5e';
const OTHER_ACTOR = 'c3d4e5f6-0a1b-4c2d-9e3f-4a5b6c7d8e9f';

function only<T>(value: T | undefined): T {
  if (value === undefined) {
    throw new Error('the mock data has no such item');
  }
  return value;
}

function events(): { onPage: AuditEvent; elsewhere: AuditEvent } {
  const onPage = structuredClone(
    only(CONTRACT_EXAMPLES_USED_BY_MOCKS.AuditEventList.items[0]),
  );
  const elsewhere: AuditEvent = {
    ...structuredClone(onPage),
    audit_event_id: 'e65aa0a1-1ddb-4445-b7d9-0000000000aa',
    request_id: OTHER_REQUEST,
    actor: { type: 'admin', id: OTHER_ACTOR },
    occurred_at: '2026-09-02T08:00:00Z',
  };
  return { onPage, elsewhere };
}

// Answers as control would: the first page holds onPage and points to a
// later page; a filter that names the other event returns only that event.
function serveLog(seen: URLSearchParams[]) {
  const { onPage, elsewhere } = events();
  server.use(
    http.get('/api/v1/admin/audit-events', ({ request }) => {
      const params = new URL(request.url).searchParams;
      seen.push(params);
      const filtered =
        params.has('request_id') ||
        params.has('actor_id') ||
        params.has('occurred_from') ||
        params.has('occurred_to');
      if (filtered) {
        const match =
          (!params.has('request_id') || params.get('request_id') === OTHER_REQUEST) &&
          (!params.has('actor_id') || params.get('actor_id') === OTHER_ACTOR);
        return HttpResponse.json({ items: match ? [elsewhere] : [], next_cursor: null });
      }
      return HttpResponse.json({ items: [onPage], next_cursor: TOKEN });
    }),
  );
  return { onPage, elsewhere };
}

function renderAudit(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/audit']}>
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

describe('audit log search', () => {
  it('TestSEC01_OnlyAWholeIdGoesToControl', () => {
    expect(isWholeId(OTHER_REQUEST)).toBe(true);
    expect(isWholeId(OTHER_REQUEST.toUpperCase())).toBe(true);
    expect(isWholeId(OTHER_REQUEST.slice(0, 8))).toBe(false);
    expect(isWholeId('')).toBe(false);
  });

  it('TestSEC01_DatesGoToControlAsTheStartOfALocalDay', () => {
    const start = new Date(2026, 9, 28).toISOString().replace('.000Z', 'Z');
    const next = new Date(2026, 9, 29).toISOString().replace('.000Z', 'Z');
    expect(localDayStartUtc('2026-10-28')).toBe(start);
    expect(localDayStartUtc('2026-10-28', 1)).toBe(next);
    expect(localDayStartUtc('2026-12-31', 1)).toBe(
      new Date(2027, 0, 1).toISOString().replace('.000Z', 'Z'),
    );
    expect(localDayStartUtc('28/10/2026')).toBeNull();
    expect(localDayStartUtc('')).toBeNull();
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_RequestIdFindsAnEventOffThePage_${locale}`, async () => {
      const seen: URLSearchParams[] = [];
      const { onPage, elsewhere } = serveLog(seen);
      const user = userEvent.setup();
      const { container } = renderAudit(locale);
      await screen.findByTestId(`audit-row-${onPage.audit_event_id}`);
      expect(screen.getByTestId('audit-filter-hint').textContent).toBe(
        dict['admin.audit.filter.scopeHint'],
      );

      // The search box looks only at this page, so it cannot find the event.
      await user.type(
        screen.getByLabelText(dict['admin.audit.filter.search']),
        OTHER_REQUEST,
      );
      expect(screen.queryByTestId(`audit-row-${elsewhere.audit_event_id}`)).toBeNull();
      await user.clear(screen.getByLabelText(dict['admin.audit.filter.search']));

      const field = screen.getByLabelText(dict['admin.audit.filter.requestId']);
      await user.type(field, OTHER_REQUEST.slice(0, 8));
      expect(screen.getByTestId('audit-request-id-problem').textContent).toBe(
        dict['admin.audit.filter.idInvalid'],
      );
      expect(field).toHaveAttribute('aria-invalid', 'true');
      expect(seen.some((p) => p.has('request_id'))).toBe(false);

      await user.type(field, OTHER_REQUEST.slice(8));
      await screen.findByTestId(`audit-row-${elsewhere.audit_event_id}`);
      expect(screen.queryByTestId('audit-request-id-problem')).toBeNull();
      const sent = only(seen.at(-1));
      expect(sent.get('request_id')).toBe(OTHER_REQUEST);
      expect(sent.has('cursor')).toBe(false);
      expect(screen.queryByTestId(`audit-row-${onPage.audit_event_id}`)).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestSEC01_ActorIdFindsTheActorsEvents_${locale}`, async () => {
      const seen: URLSearchParams[] = [];
      const { onPage, elsewhere } = serveLog(seen);
      const user = userEvent.setup();
      renderAudit(locale);
      await screen.findByTestId(`audit-row-${onPage.audit_event_id}`);
      await user.type(
        screen.getByLabelText(dict['admin.audit.filter.actorId']),
        ` ${OTHER_ACTOR.toUpperCase()} `,
      );
      await screen.findByTestId(`audit-row-${elsewhere.audit_event_id}`);
      expect(only(seen.at(-1)).get('actor_id')).toBe(OTHER_ACTOR);
    }, 20000);

    it(`TestSEC01_DatesLimitTheWholeLogToAPeriod_${locale}`, async () => {
      const seen: URLSearchParams[] = [];
      const { onPage, elsewhere } = serveLog(seen);
      const { container } = renderAudit(locale);
      await screen.findByTestId(`audit-row-${onPage.audit_event_id}`);
      fireEvent.change(screen.getByLabelText(dict['admin.audit.filter.from']), {
        target: { value: '2026-09-02' },
      });
      fireEvent.change(screen.getByLabelText(dict['admin.audit.filter.until']), {
        target: { value: '2026-09-02' },
      });
      await screen.findByTestId(`audit-row-${elsewhere.audit_event_id}`);
      const sent = only(seen.at(-1));
      expect(sent.get('occurred_from')).toBe(localDayStartUtc('2026-09-02'));
      expect(sent.get('occurred_to')).toBe(localDayStartUtc('2026-09-02', 1));

      const before = seen.length;
      fireEvent.change(screen.getByLabelText(dict['admin.audit.filter.until']), {
        target: { value: '2026-09-01' },
      });
      expect(screen.getByTestId('audit-dates-problem').textContent).toBe(
        dict['admin.audit.filter.datesReversed'],
      );
      await waitFor(() =>
        expect(screen.queryByTestId(`audit-row-${elsewhere.audit_event_id}`)).toBeNull(),
      );
      expect(seen.length).toBe(before);
      await assertAccessible(container);
    }, 20000);
  }
});
