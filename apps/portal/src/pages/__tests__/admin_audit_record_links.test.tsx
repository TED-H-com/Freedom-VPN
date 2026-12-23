import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { AuditEventList } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  MOCK_ADMIN_ID,
  OFFLINE_NODE_ID,
  PRIMARY_BATCH_ID,
  PRIMARY_ENROLLMENT_ID,
  PRIMARY_MEMBER_ID,
  PRIMARY_NODE_ID,
  PRIMARY_RELEASE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Each audit row opens the page of the record it names when the portal has
// one: a node, an enrollment, a member or an update batch. A row a node
// recorded about something else, such as its part in an update, also opens
// that node's page. With no list of enrollments in the API, the log is how an
// admin finds an enrollment page again. The node page's past installs open
// the enrollment each one used.

const NODE_EVT = '5a0e1c11-0000-4c00-8000-000000000001';
const ENROLLMENT_EVT = '5a0e1c11-0000-4c00-8000-000000000002';
const MEMBER_EVT = '5a0e1c11-0000-4c00-8000-000000000003';
const BATCH_EVT = '5a0e1c11-0000-4c00-8000-000000000004';
const TARGET_EVT = '5a0e1c11-0000-4c00-8000-000000000005';
const RELEASE_EVT = '5a0e1c11-0000-4c00-8000-000000000006';
const SELF_EVT = '5a0e1c11-0000-4c00-8000-000000000007';
const TARGET_ID = '7c3f9a20-1b2d-4e5f-8a9b-0c1d2e3f4a5b';

// Install IDs and the enrollment each used, from the contract's example list.
const CURRENT_INSTALL_ID = 'd1c5d642-f6ac-4ca4-bcd6-5460d491a2e0';
const REPLACED_INSTALL_ID = '658afaf6-d9e7-4bd0-aedf-72b713c22868';
const REPLACED_ENROLLMENT_ID = '01a18dff-1633-7ee4-a0c8-57652881a146';

function event(
  id: string,
  action: string,
  resource: AuditEventList['items'][number]['resource'],
  actor: AuditEventList['items'][number]['actor'] = { type: 'admin', id: MOCK_ADMIN_ID },
): AuditEventList['items'][number] {
  return {
    audit_event_id: id,
    occurred_at: '2026-10-28T15:00:00Z',
    actor,
    action,
    resource,
    request_id: null,
    operation_id: null,
    result: 'succeeded',
    changes: { before: null, after: null },
  };
}

const LIST: AuditEventList = {
  items: [
    event(NODE_EVT, 'node.publish', { type: 'node', id: PRIMARY_NODE_ID }),
    event(ENROLLMENT_EVT, 'enrollment.created', {
      type: 'enrollment',
      id: PRIMARY_ENROLLMENT_ID,
    }),
    event(MEMBER_EVT, 'member.patch', { type: 'member', id: PRIMARY_MEMBER_ID }),
    event(BATCH_EVT, 'update_batch.create', {
      type: 'update_batch',
      id: PRIMARY_BATCH_ID,
    }),
    event(
      TARGET_EVT,
      'update_result.accept',
      { type: 'update_target', id: TARGET_ID },
      { type: 'node', id: SAFETY_FAILED_NODE_ID },
    ),
    event(RELEASE_EVT, 'release.register', { type: 'release', id: PRIMARY_RELEASE_ID }),
    event(
      SELF_EVT,
      'node.lease_renewed',
      { type: 'node', id: OFFLINE_NODE_ID },
      { type: 'node', id: OFFLINE_NODE_ID },
    ),
  ],
  next_cursor: null,
};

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

async function renderLog(locale: Locale) {
  server.use(http.get('/api/v1/admin/audit-events', () => HttpResponse.json(LIST)));
  const view = renderAdmin(locale, '/admin/audit');
  await screen.findByTestId(`audit-row-${SELF_EVT}`, undefined, { timeout: 10000 });
  return view;
}

describe('audit rows open their record', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_EachRowOpensTheRecordItNames_${locale}`, async () => {
      const { container } = await renderLog(locale);
      const expected: Array<[string, string, string]> = [
        [NODE_EVT, `/admin/nodes/${PRIMARY_NODE_ID}`, dict['admin.updates.openNodePage']],
        [
          ENROLLMENT_EVT,
          `/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`,
          dict['admin.audit.openEnrollmentPage'],
        ],
        [
          MEMBER_EVT,
          `/admin/members/${PRIMARY_MEMBER_ID}`,
          dict['admin.audit.openMemberPage'],
        ],
        [
          BATCH_EVT,
          `/admin/updates?batch_id=${PRIMARY_BATCH_ID}`,
          dict['admin.nodeDetail.openBatch'],
        ],
        [SELF_EVT, `/admin/nodes/${OFFLINE_NODE_ID}`, dict['admin.updates.openNodePage']],
      ];
      for (const [id, href, words] of expected) {
        const link = screen.getByTestId(`audit-record-link-${id}`);
        expect(link.getAttribute('href')).toBe(href);
        expect(link).toHaveTextContent(words);
        // The link names the action it belongs to for a screen reader.
        expect(link.getAttribute('aria-describedby')).toBe(`audit-action-${id}`);
      }
      // A release and one node's part in an update have no page of their own.
      expect(screen.queryByTestId(`audit-record-link-${RELEASE_EVT}`)).toBeNull();
      expect(screen.queryByTestId(`audit-record-link-${TARGET_EVT}`)).toBeNull();
      await assertAccessible(container);
    });

    it(`TestSEC01_ARowANodeRecordedOpensThatNode_${locale}`, async () => {
      await renderLog(locale);
      const actor = screen.getByTestId(`audit-actor-link-${TARGET_EVT}`);
      expect(actor.getAttribute('href')).toBe(`/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      expect(actor).toHaveTextContent(dict['admin.audit.openActingNodePage']);
      expect(actor.getAttribute('aria-describedby')).toBe(`audit-action-${TARGET_EVT}`);
      // A node's record about itself opens the node once, not twice.
      expect(screen.queryByTestId(`audit-actor-link-${SELF_EVT}`)).toBeNull();
      // Admin actors get no link.
      for (const id of [NODE_EVT, ENROLLMENT_EVT, MEMBER_EVT, BATCH_EVT, RELEASE_EVT]) {
        expect(screen.queryByTestId(`audit-actor-link-${id}`)).toBeNull();
      }
      const row = screen.getByTestId(`audit-row-${RELEASE_EVT}`);
      expect(within(row).queryAllByRole('link')).toHaveLength(0);
    });

    it(`TestSEC01_AnEnrollmentRowOpensItsEnrollmentPage_${locale}`, async () => {
      await renderLog(locale);
      await userEvent.click(screen.getByTestId(`audit-record-link-${ENROLLMENT_EVT}`));
      await screen.findByTestId('admin-enrollment-detail-page', undefined, {
        timeout: 10000,
      });
      expect(address()).toBe(`/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`);
    });

    it(`TestSEC01_AnUpdateBatchRowOpensThatBatch_${locale}`, async () => {
      await renderLog(locale);
      await userEvent.click(screen.getByTestId(`audit-record-link-${BATCH_EVT}`));
      await screen.findByTestId('admin-fleet-updates-page', undefined, {
        timeout: 10000,
      });
      expect(address()).toBe(`/admin/updates?batch_id=${PRIMARY_BATCH_ID}`);
    });

    it(`TestSEC01_AMemberRowOpensTheMemberPage_${locale}`, async () => {
      await renderLog(locale);
      await userEvent.click(screen.getByTestId(`audit-record-link-${MEMBER_EVT}`));
      await screen.findByTestId('admin-member-detail-page', undefined, {
        timeout: 10000,
      });
      expect(address()).toBe(`/admin/members/${PRIMARY_MEMBER_ID}`);
    });
  }
});

describe('node installs open their enrollment', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_EachInstallOpensTheEnrollmentItUsed_${locale}`, async () => {
      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const current = await screen.findByTestId(
        `node-install-enrollment-${CURRENT_INSTALL_ID}`,
        undefined,
        { timeout: 10000 },
      );
      expect(current.tagName).toBe('A');
      expect(current.getAttribute('href')).toBe(
        `/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`,
      );
      expect(current).toHaveTextContent(
        dict['admin.nodeDetail.installs.enrollment'].replace(
          '{id}',
          PRIMARY_ENROLLMENT_ID,
        ),
      );
      const replaced = screen.getByTestId(
        `node-install-enrollment-${REPLACED_INSTALL_ID}`,
      );
      expect(replaced.getAttribute('href')).toBe(
        `/admin/enrollments/${REPLACED_ENROLLMENT_ID}`,
      );
      await assertAccessible(container);

      await userEvent.click(current);
      await screen.findByTestId('admin-enrollment-detail-page', undefined, {
        timeout: 10000,
      });
      expect(address()).toBe(`/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`);
    });
  }
});
