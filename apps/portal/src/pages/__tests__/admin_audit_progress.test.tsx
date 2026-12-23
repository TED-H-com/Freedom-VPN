import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type AuditEvent, type OperationResource } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  createInitialMockState,
  MOCK_ADMIN_ID,
  PRIMARY_MEMBER_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A change control carries out in the background, such as a member's
// suspension, names its operation in the audit log. The admin opens that
// operation from the log to see each step: whether the member's new access
// has reached NetBird and the exit nodes. This is how the member page's
// "view entitlement sync" is done: the member page opens its own history,
// and each change there shows its progress. The member page also says when
// control last recalculated the member's access.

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

afterEach(() => {
  cleanup();
});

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

const MEMBER_HISTORY = `/admin/audit?resource_type=member&resource_id=${PRIMARY_MEMBER_ID}`;
const SUSPEND_EVENT_ID = '3f1c2b7a-6d4e-4a8b-9c0d-000000000165';
const SUSPEND_OPERATION_ID = '5e2d9c1b-7a3f-4b6e-8d0c-000000000165';
const NO_OPERATION_EVENT_ID = '3f1c2b7a-6d4e-4a8b-9c0d-000000000166';

function memberEvents(): AuditEvent[] {
  return [
    {
      audit_event_id: SUSPEND_EVENT_ID,
      occurred_at: '2026-10-28T16:00:00Z',
      actor: { type: 'admin', id: MOCK_ADMIN_ID },
      action: 'member.patch',
      resource: { type: 'member', id: PRIMARY_MEMBER_ID },
      request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000165',
      operation_id: SUSPEND_OPERATION_ID,
      result: 'succeeded',
      changes: { before: { admin_suspended: false }, after: { admin_suspended: true } },
    },
    {
      audit_event_id: NO_OPERATION_EVENT_ID,
      occurred_at: '2026-10-28T15:30:00Z',
      actor: { type: 'admin', id: MOCK_ADMIN_ID },
      action: 'member.patch',
      resource: { type: 'member', id: PRIMARY_MEMBER_ID },
      request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000166',
      operation_id: null,
      result: 'succeeded',
      changes: { before: { notes: null }, after: { notes: 'TEST ONLY note' } },
    },
  ];
}

// The suspension reached NetBird; one exit node has not taken it yet.
function suspendOperation(): OperationResource {
  return {
    operation_id: SUSPEND_OPERATION_ID,
    kind: 'member.suspend',
    status: 'failed',
    resource: { type: 'member', id: PRIMARY_MEMBER_ID },
    resource_version: '8',
    desired_generation: '9',
    observed_generation: '8',
    steps: [
      {
        name: 'netbird',
        status: 'succeeded',
        required: true,
        observed_at: '2026-10-28T16:00:05Z',
        error_code: null,
        message: null,
      },
      {
        name: 'nodes',
        status: 'failed',
        required: true,
        observed_at: '2026-10-28T16:01:00Z',
        error_code: null,
        message: null,
      },
    ],
    error: null,
    request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000165',
    created_at: '2026-10-28T16:00:00Z',
    updated_at: '2026-10-28T16:01:00Z',
    completed_at: '2026-10-28T16:01:00Z',
  };
}

function serveMemberHistory(operation: () => Response) {
  server.use(
    http.get('/api/v1/admin/audit-events', ({ request }) => {
      const url = new URL(request.url);
      if (url.searchParams.get('resource_id') !== PRIMARY_MEMBER_ID) {
        return undefined;
      }
      return HttpResponse.json({ items: memberEvents(), next_cursor: null });
    }),
    http.get(`/api/v1/admin/operations/${SUSPEND_OPERATION_ID}`, operation),
  );
}

function captureOperationReads(): { sent: string[]; stop: () => void } {
  const sent: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname.startsWith('/api/v1/admin/operations/')
    ) {
      sent.push(url.pathname.slice('/api/v1/admin/operations/'.length));
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

describe('audit log shows the progress of a recorded change', () => {
  it('TestSEC01_MockAuditEventNamesAnOperationTheMockKnows', () => {
    const state = createInitialMockState('admin');
    const withOperation = state.auditEvents.filter((e) => e.operation_id);
    expect(withOperation.length).toBeGreaterThan(0);
    for (const evt of withOperation) {
      expect(state.operations[evt.operation_id as string]).toBeDefined();
    }
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_AuditRowOpensItsOperationProgress_${locale}`, async () => {
      const state = createInitialMockState('admin');
      const evt = state.auditEvents.find((e) => e.operation_id) as AuditEvent;
      const reads = captureOperationReads();
      try {
        const { container } = renderAdmin(locale, '/admin/audit');
        const button = await screen.findByTestId(
          `audit-operation-btn-${evt.audit_event_id}`,
        );
        expect(button).toHaveTextContent(dict['admin.audit.showProgress']);
        // Nothing is read until the admin asks.
        expect(reads.sent).toHaveLength(0);
        expect(screen.queryByTestId('audit-operation')).toBeNull();

        await userEvent.click(button);
        const section = await screen.findByTestId('audit-operation');
        const actionWords = screen.getByTestId(`audit-action-${evt.audit_event_id}`)
          .textContent as string;
        const heading = within(section).getByRole('heading', { level: 2 });
        expect(heading).toHaveTextContent(
          fill(dict['admin.audit.progressTitle'], { action: actionWords }),
        );
        await waitFor(() => expect(heading).toHaveFocus());
        const banner = await within(section).findByTestId('operation-banner');
        expect(banner).toHaveAttribute('data-operation-id', evt.operation_id as string);
        expect(reads.sent[0]).toBe(evt.operation_id);
        await assertAccessible(container);

        await userEvent.click(within(section).getByTestId('audit-operation-close'));
        expect(screen.queryByTestId('audit-operation')).toBeNull();
        expect(
          screen.getByTestId(`audit-operation-btn-${evt.audit_event_id}`),
        ).toHaveFocus();
      } finally {
        reads.stop();
      }
    }, 20000);

    it(`TestENT01_MemberChangeShowsItsNetBirdAndNodeSteps_${locale}`, async () => {
      serveMemberHistory(() => HttpResponse.json(suspendOperation()));
      const { container } = renderAdmin(locale, MEMBER_HISTORY);
      // A change control finished in place has no operation and no button.
      await screen.findByTestId(`audit-row-${NO_OPERATION_EVENT_ID}`);
      expect(
        screen.queryByTestId(`audit-operation-btn-${NO_OPERATION_EVENT_ID}`),
      ).toBeNull();

      await userEvent.click(
        screen.getByTestId(`audit-operation-btn-${SUSPEND_EVENT_ID}`),
      );
      const section = await screen.findByTestId('audit-operation');
      const netbird = await within(section).findByTestId('op-step-netbird');
      expect(netbird).toHaveAttribute('data-step-status', 'succeeded');
      expect(netbird).toHaveTextContent(dict['op.step.netbird']);
      expect(netbird).toHaveTextContent(dict['op.stepStatus.succeeded']);
      const nodes = within(section).getByTestId('op-step-nodes');
      expect(nodes).toHaveAttribute('data-step-status', 'failed');
      expect(nodes).toHaveTextContent(dict['op.step.nodes']);
      expect(nodes).toHaveTextContent(dict['op.stepStatus.failed']);
      expect(within(section).getByTestId('operation-status-headline')).toHaveTextContent(
        dict['op.failed'],
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestENT01_MemberPageSaysWhenAccessWasLastRecalculated_${locale}`, async () => {
      const computedAt =
        createInitialMockState('admin').memberDetail.entitlement.computed_at;
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      expect(
        (await screen.findByTestId('member-entitlement-computed-at')).textContent,
      ).toBe(
        fill(dict['admin.memberDetail.entitlementComputedAt'], {
          time: formatLocaleWithUtc(computedAt, locale),
        }),
      );
    }, 20000);
  }

  it('TestSEC01_AuditProgressSaysWhenItCannotBeRead', async () => {
    serveMemberHistory(() =>
      HttpResponse.json(
        {
          error: {
            code: 'DEPENDENCY_UNAVAILABLE',
            message: 'TEST ONLY unavailable',
            request_id: '7c0e3a52-4b8e-4d1a-9f6a-000000000167',
            retryable: true,
          },
        },
        { status: 503 },
      ),
    );
    renderAdmin('en', MEMBER_HISTORY);
    await userEvent.click(
      await screen.findByTestId(`audit-operation-btn-${SUSPEND_EVENT_ID}`),
    );
    const section = await screen.findByTestId('audit-operation');
    expect(
      await within(section).findByTestId('audit-operation-error'),
    ).toBeInTheDocument();
    expect(within(section).queryByTestId('operation-banner')).toBeNull();
    // The log itself stays readable.
    expect(screen.getByTestId(`audit-row-${SUSPEND_EVENT_ID}`)).toBeInTheDocument();
  }, 20000);
});
