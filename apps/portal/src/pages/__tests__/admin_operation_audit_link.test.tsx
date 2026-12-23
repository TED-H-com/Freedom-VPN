import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type AuditEvent, type OperationResource } from '../../api';
import type { EntitlementGrant } from '../../api/types';
import { OperationBanner } from '../../components/common/OperationBanner';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { auditActionLabel } from '../../lib/auditWords';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  createInitialMockState,
  MOCK_ADMIN_ID,
  PRIMARY_MEMBER_ID,
} from '../../mocks/data';
import { setMockMemberGrants, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Control writes the request that made a change into the change's operation
// and into its audit events (§18.1, operations and audit). The admin progress
// panel shows that request ID, and its link opens the audit log already
// searching the whole log for it, so the admin finds who made the change,
// when and why without copying the ID by hand.

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function AddressProbe() {
  const location = useLocation();
  return (
    <output hidden data-testid="address-probe">
      {location.pathname + location.search}
    </output>
  );
}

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
            <AddressProbe />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function address(): string {
  return screen.getByTestId('address-probe').textContent ?? '';
}

function requestBox(dict: typeof en): HTMLInputElement {
  return screen.getByLabelText(dict['admin.audit.filter.requestId']) as HTMLInputElement;
}

// The audit log reads control's list with these filters, in order.
function captureListReads(): { sent: URLSearchParams[]; stop: () => void } {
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

function seededChange(): AuditEvent & { request_id: string; operation_id: string } {
  const state = createInitialMockState('admin');
  const evt = state.auditEvents.find((e) => e.request_id && e.operation_id);
  if (!evt) throw new Error('the mock log has no change with a request and operation');
  return evt as AuditEvent & { request_id: string; operation_id: string };
}

afterEach(() => {
  cleanup();
});

describe('a change opens its own record in the audit log', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_AnAddressWithARequestIDSearchesTheWholeLogForIt_${locale}`, async () => {
      const evt = seededChange();
      const reads = captureListReads();
      try {
        const { container } = renderAdmin(
          locale,
          `/admin/audit?request_id=${evt.request_id}`,
        );
        await screen.findByTestId(`audit-row-${evt.audit_event_id}`, undefined, {
          timeout: 10000,
        });
        expect(requestBox(dict)).toHaveValue(evt.request_id);
        expect(screen.queryByTestId('audit-request-id-problem')).toBeNull();
        // Even the first read searches for the request, so no other page of
        // the log is read first.
        expect(reads.sent.length).toBeGreaterThan(0);
        for (const query of reads.sent) {
          expect(query.get('request_id')).toBe(evt.request_id);
        }
        await assertAccessible(container);
      } finally {
        reads.stop();
      }
    }, 20000);

    it(`TestSEC01_TheProgressPanelOpensItsChangeInTheAuditLog_${locale}`, async () => {
      const evt = seededChange();
      const reads = captureListReads();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/audit');
        await user.click(
          await screen.findByTestId(
            `audit-operation-btn-${evt.audit_event_id}`,
            undefined,
            {
              timeout: 10000,
            },
          ),
        );
        const section = await screen.findByTestId('audit-operation');
        const link = await within(section).findByTestId('operation-audit-link');
        expect(link).toHaveTextContent(dict['op.findInAuditLog']);
        expect(link).toHaveAttribute('href', `/admin/audit?request_id=${evt.request_id}`);
        // The request ID stays on the panel as text to quote.
        expect(within(section).getByTestId('operation-banner')).toHaveTextContent(
          evt.request_id,
        );
        await assertAccessible(container);

        await user.click(link);
        expect(address()).toBe(`/admin/audit?request_id=${evt.request_id}`);
        await waitFor(() => expect(requestBox(dict)).toHaveValue(evt.request_id));
        await waitFor(() =>
          expect(reads.sent.at(-1)?.get('request_id')).toBe(evt.request_id),
        );
        expect(
          await screen.findByTestId(`audit-row-${evt.audit_event_id}`),
        ).toBeInTheDocument();

        // Following the same link again searches for the request again, even
        // after the admin cleared the box.
        await user.clear(requestBox(dict));
        expect(requestBox(dict)).toHaveValue('');
        await user.click(within(section).getByTestId('operation-audit-link'));
        await waitFor(() => expect(requestBox(dict)).toHaveValue(evt.request_id));
        await waitFor(() =>
          expect(reads.sent.at(-1)?.get('request_id')).toBe(evt.request_id),
        );
      } finally {
        reads.stop();
      }
    }, 30000);
  }

  it('TestSEC01_ChangingTheTypeKeepsTheRequestBeingSearched', async () => {
    const evt = seededChange();
    const reads = captureListReads();
    try {
      const user = userEvent.setup();
      renderAdmin('en', `/admin/audit?request_id=${evt.request_id}`);
      await screen.findByTestId(`audit-row-${evt.audit_event_id}`, undefined, {
        timeout: 10000,
      });
      await user.selectOptions(screen.getByTestId('audit-resource-filter'), 'node');
      expect(address()).toBe('/admin/audit?resource_type=node');
      expect(requestBox(en)).toHaveValue(evt.request_id);
      await waitFor(() => expect(reads.sent.at(-1)?.get('resource_type')).toBe('node'));
      expect(reads.sent.at(-1)?.get('request_id')).toBe(evt.request_id);
    } finally {
      reads.stop();
    }
  }, 20000);

  it('TestSEC01_AWithdrawnGrantIsFoundInTheLogByItsRequest', async () => {
    const grantId = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c86';
    const grant: EntitlementGrant = {
      grant_id: grantId,
      member_id: PRIMARY_MEMBER_ID,
      source: 'admin_grant',
      valid_from: '2026-01-01T00:00:00Z',
      valid_until: '2099-01-01T00:00:00Z',
      reason: 'Grant 86',
      plan_revision_id: null,
      created_by: MOCK_ADMIN_ID,
      created_at: '2026-10-01T00:00:00Z',
      revoked_at: null,
    };
    setMockMemberGrants([grant]);
    const user = userEvent.setup();
    renderAdmin('en', `/admin/members/${PRIMARY_MEMBER_ID}`);
    await user.click(await screen.findByTestId(`admin-grant-withdraw-${grantId}`));
    await user.type(
      await screen.findByTestId('grant-withdraw-reason'),
      'Compensation given twice',
    );
    await user.click(screen.getByTestId('grant-withdraw-confirm'));

    const banner = await screen.findByTestId('operation-banner');
    const link = within(banner).getByTestId('operation-audit-link');
    const href = link.getAttribute('href') ?? '';
    const requestId = new URLSearchParams(href.split('?')[1]).get('request_id');
    expect(requestId).toMatch(/^[0-9a-f-]{36}$/);
    expect(banner).toHaveTextContent(requestId as string);

    await user.click(link);
    expect(address()).toBe(`/admin/audit?request_id=${requestId}`);
    // Only the withdrawal made by that request is listed.
    const label = auditActionLabel('member.grant_revoke');
    expect(label).not.toBeNull();
    await waitFor(() => expect(screen.getAllByTestId(/^audit-row-/)).toHaveLength(1));
    const row = screen.getAllByTestId(/^audit-row-/)[0] as HTMLElement;
    expect(row).toHaveTextContent(en[label as keyof typeof en]);
    expect(row).toHaveTextContent(requestId as string);
  }, 30000);

  it('TestMEM01_AMemberProgressPanelHasNoAuditLogLink', () => {
    const op: OperationResource = structuredClone(
      CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation,
    );
    op.status = 'succeeded';
    render(
      <I18nProvider initialLocale="en">
        <MemoryRouter>
          <OperationBanner operation={op} scope="member" />
        </MemoryRouter>
      </I18nProvider>,
    );
    expect(screen.getByTestId('operation-banner')).toBeInTheDocument();
    expect(screen.queryByTestId('operation-audit-link')).toBeNull();
  });

  it('TestSEC01_AProgressPanelOutsideThePortalPagesStillShowsTheRequestID', () => {
    const op: OperationResource = structuredClone(
      CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation,
    );
    op.status = 'succeeded';
    render(
      <I18nProvider initialLocale="en">
        <OperationBanner operation={op} />
      </I18nProvider>,
    );
    expect(screen.getByTestId('operation-banner')).toHaveTextContent(op.request_id);
    expect(screen.queryByTestId('operation-audit-link')).toBeNull();
  });
});
