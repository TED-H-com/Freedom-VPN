import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { auditHistoryPath, auditResourceScope } from '../../lib/auditWords';
import {
  createInitialMockState,
  PRIMARY_MEMBER_ID,
  PRIMARY_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node page and the member page each open the audit log limited to that
// one record, so an operator can read a node's update history or a member's
// changes without searching the whole log. The log says it shows one record
// only, names the record by its type, asks control for that record alone and
// offers a way back to every record. An address the log cannot use limits
// nothing.

function renderAdmin(locale: Locale, path: string) {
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

function captureAuditQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === '/api/v1/admin/audit-events'
    ) {
      sent.push(url.searchParams);
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

const NODE_HISTORY = `/admin/audit?resource_type=node&resource_id=${PRIMARY_NODE_ID}`;
const MEMBER_HISTORY = `/admin/audit?resource_type=member&resource_id=${PRIMARY_MEMBER_ID}`;

describe('node and member pages open their own audit history', () => {
  it('TestSEC01_MockAuditLogHasOneEventForThePrimaryNodeAndNoneForTheMember', () => {
    const events = createInitialMockState('admin').auditEvents;
    expect(events.filter((e) => e.resource.id === PRIMARY_NODE_ID)).toHaveLength(1);
    expect(events.filter((e) => e.resource.id === PRIMARY_MEMBER_ID)).toHaveLength(0);
  });

  it('TestSEC01_HistoryAddressNamesOneRecordOnlyWhenControlCanUseIt', () => {
    expect(auditHistoryPath('node', PRIMARY_NODE_ID)).toBe(NODE_HISTORY);
    expect(auditResourceScope('node', PRIMARY_NODE_ID)).toEqual({
      type: 'node',
      id: PRIMARY_NODE_ID,
    });
    expect(auditResourceScope('node', 'not-a-record-id')).toBeNull();
    expect(auditResourceScope('policy', PRIMARY_NODE_ID)).toBeNull();
    expect(auditResourceScope(null, PRIMARY_NODE_ID)).toBeNull();
    expect(auditResourceScope('node', null)).toBeNull();
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_NodePageOpensTheAuditLogForThatNodeOnly_${locale}`, async () => {
      const user = userEvent.setup();
      const audit = captureAuditQueries();
      try {
        const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
        const link = await screen.findByTestId('node-detail-history-link');
        expect(link).toHaveAttribute('href', NODE_HISTORY);
        expect(link.textContent).toBe(`${dict['admin.nodeDetail.history']} →`);

        await user.click(link);
        const scopeText = await screen.findByTestId('audit-scope-text');
        expect(scopeText.textContent).toBe(
          fill(dict['admin.audit.scope.one'], {
            resource: dict['admin.audit.resource.node'],
            id: PRIMARY_NODE_ID,
          }),
        );
        const table = await screen.findByTestId('audit-table');
        const rows = await within(table).findAllByTestId(/^audit-row-/);
        expect(rows).toHaveLength(1);
        expect(rows[0]).toHaveTextContent(PRIMARY_NODE_ID);
        expect(screen.queryByTestId('audit-empty')).toBeNull();

        const last = audit.sent[audit.sent.length - 1]!;
        expect(last.get('resource_type')).toBe('node');
        expect(last.get('resource_id')).toBe(PRIMARY_NODE_ID);
        expect(screen.getByTestId('audit-resource-filter')).toHaveValue('node');

        await assertAccessible(container);
      } finally {
        audit.stop();
      }
    });

    it(`TestSEC01_MemberPageOpensTheAuditLogForThatMemberOnly_${locale}`, async () => {
      const user = userEvent.setup();
      const audit = captureAuditQueries();
      try {
        renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
        const link = await screen.findByTestId('member-detail-history-link');
        expect(link).toHaveAttribute('href', MEMBER_HISTORY);
        expect(link.textContent).toBe(`${dict['admin.memberDetail.history']} →`);

        await user.click(link);
        expect((await screen.findByTestId('audit-scope-text')).textContent).toBe(
          fill(dict['admin.audit.scope.one'], {
            resource: dict['admin.audit.resource.member'],
            id: PRIMARY_MEMBER_ID,
          }),
        );
        expect((await screen.findByTestId('audit-empty')).textContent).toBe(
          dict['admin.audit.empty'],
        );
        const last = audit.sent[audit.sent.length - 1]!;
        expect(last.get('resource_type')).toBe('member');
        expect(last.get('resource_id')).toBe(PRIMARY_MEMBER_ID);
      } finally {
        audit.stop();
      }
    });

    it(`TestSEC01_ShowAllRecordsKeepsTheTypeAndDropsTheOneRecord_${locale}`, async () => {
      const user = userEvent.setup();
      const audit = captureAuditQueries();
      try {
        renderAdmin(locale, NODE_HISTORY);
        const clear = await screen.findByTestId('audit-scope-clear');
        expect(clear.textContent).toBe(dict['admin.audit.scope.showAll']);
        await user.click(clear);
        await waitFor(() => expect(screen.queryByTestId('audit-scope')).toBeNull());
        await waitFor(() => {
          const last = audit.sent[audit.sent.length - 1]!;
          expect(last.get('resource_type')).toBe('node');
          expect(last.has('resource_id')).toBe(false);
        });
        expect(screen.getByTestId('audit-resource-filter')).toHaveValue('node');
      } finally {
        audit.stop();
      }
    });

    it(`TestSEC01_ChangingTheTypeFilterDropsTheOneRecord_${locale}`, async () => {
      const user = userEvent.setup();
      const audit = captureAuditQueries();
      try {
        renderAdmin(locale, NODE_HISTORY);
        await screen.findByTestId('audit-scope');
        await user.selectOptions(screen.getByTestId('audit-resource-filter'), 'member');
        await waitFor(() => expect(screen.queryByTestId('audit-scope')).toBeNull());
        await waitFor(() => {
          const last = audit.sent[audit.sent.length - 1]!;
          expect(last.get('resource_type')).toBe('member');
          expect(last.has('resource_id')).toBe(false);
        });
        // The node's ID is never sent with another resource type.
        for (const query of audit.sent) {
          if (query.get('resource_type') !== 'node') {
            expect(query.has('resource_id')).toBe(false);
          }
        }
      } finally {
        audit.stop();
      }
    });

    it(`TestSEC01_AnAddressTheLogCannotUseLimitsNothing_${locale}`, async () => {
      for (const path of [
        '/admin/audit?resource_type=node&resource_id=not-a-record-id',
        `/admin/audit?resource_type=policy&resource_id=${PRIMARY_NODE_ID}`,
        `/admin/audit?resource_id=${PRIMARY_NODE_ID}`,
      ]) {
        const audit = captureAuditQueries();
        try {
          renderAdmin(locale, path);
          const table = await screen.findByTestId('audit-table');
          await within(table).findAllByTestId(/^audit-row-/);
          expect(screen.queryByTestId('audit-scope')).toBeNull();
          expect(audit.sent.length).toBeGreaterThan(0);
          for (const query of audit.sent) {
            expect(query.has('resource_id')).toBe(false);
          }
          expect(screen.queryByText(dict['admin.audit.empty'])).toBeNull();
        } finally {
          audit.stop();
        }
      }
    });
  }
});
