import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PRIMARY_MEMBER_ID, PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// Admin screens show each time in the operator's local format next to the
// UTC time, and say "none" or "never" in the chosen language instead of an
// English word or a dash.

// Seeded by the contract examples the mocks load.
const AUDIT_EVENT_ID = 'e65aa0a1-1ddb-4445-b7d9-464896af5f03';
const AUDIT_OCCURRED_AT = '2026-10-28T15:00:00Z';
const MEMBER_PAID_THROUGH = '2026-11-20T00:00:00Z';
const MEMBER_RECONCILED_AT = '2026-10-28T12:00:00Z';
const NODE_LAST_SEEN_AT = '2026-10-28T14:06:30Z';
const NODE_DNS_APPLIED_AT = '2026-01-02T12:00:00Z';
const TARGET_RESULT_AT = '2026-10-28T14:06:46Z';
// Seeded by the mock threat feeds.
const FEED_LAST_ATTEMPT_AT = '2026-10-28T15:00:00Z';
const FEED_NEXT_DUE_AT = '2026-10-28T15:15:00Z';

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

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin local times', () => {
  for (const [locale, dict] of LOCALES) {
    const at = (iso: string) => formatLocaleWithUtc(iso, locale);

    it(`TestSEC01_AuditLogShowsWhenEachEventHappenedInLocalTime_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/audit');
      const cell = await screen.findByTestId(`audit-occurred-at-${AUDIT_EVENT_ID}`);
      expect(cell.textContent).toBe(at(AUDIT_OCCURRED_AT));
      expect(
        screen.getByRole('columnheader', { name: dict['admin.audit.col.time'] }),
      ).toBeInTheDocument();
      await assertAccessible(container);
    });

    it(`TestENT01_MemberPageShowsPaidThroughEndAndLastCheckInLocalTime_${locale}`, async () => {
      const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      const paid = await screen.findByTestId('member-paid-through');
      expect(paid.textContent).toBe(
        dict['admin.memberDetail.paidThrough'].replace('{time}', at(MEMBER_PAID_THROUGH)),
      );
      expect(screen.getByTestId('member-effective-service-end').textContent).toBe(
        dict['admin.memberDetail.effectiveEnd'].replace(
          '{time}',
          at(MEMBER_PAID_THROUGH),
        ),
      );
      expect(screen.getByTestId('member-reconciled-at').textContent).toBe(
        dict['admin.memberDetail.reconciledAt'].replace(
          '{time}',
          at(MEMBER_RECONCILED_AT),
        ),
      );
      await assertAccessible(container);
    });

    it(`TestNODE02_NodePageShowsLastReportInLocalTimeAndNeverInWords_${locale}`, async () => {
      renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const seen = await screen.findByTestId('node-last-seen-at');
      expect(seen.textContent).toBe(
        dict['admin.nodeDetail.lastAckAt'].replace('{time}', at(NODE_LAST_SEEN_AT)),
      );
      expect(screen.getByTestId('node-dns-evidence-applied-at').textContent).toBe(
        at(NODE_DNS_APPLIED_AT),
      );

      setMockNodeOverride(PRIMARY_NODE_ID, { last_seen_at: null });
      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const never = await screen.findByTestId('node-last-seen-at');
      expect(never.textContent).toBe(
        dict['admin.nodeDetail.lastAckAt'].replace('{time}', dict['common.never']),
      );
      if (locale === 'zh-TW') {
        expect(never).not.toHaveTextContent('Never');
      }
      await assertAccessible(container);
    });

    it(`TestDNS01_ThreatFeedScheduleShowsLocalTimesAndNeverInWords_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/policies/dns');
      const scheduled = await screen.findByTestId(
        'threat-feed-schedule-botnet-c2-feed',
        undefined,
        { timeout: 10000 },
      );
      expect(scheduled.textContent).toContain(
        dict['admin.dns.feed.lastAttempt'].replace('{at}', at(FEED_LAST_ATTEMPT_AT)),
      );
      expect(scheduled.textContent).toContain(
        dict['admin.dns.feed.nextDue'].replace('{at}', at(FEED_NEXT_DUE_AT)),
      );
      // A feed control has never fetched says so in words.
      const fresh = screen.getByTestId('threat-feed-schedule-phishing-bootstrap');
      expect(fresh).toHaveTextContent(
        dict['admin.dns.feed.lastAttempt'].replace('{at}', dict['common.never']),
      );
      expect(fresh).toHaveTextContent(
        dict['admin.dns.feed.nextDue'].replace(
          '{at}',
          dict['admin.dns.feed.notScheduled'],
        ),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_UpdateTargetResultTimeInLocalTime_${locale}`, async () => {
      renderAdmin(locale, '/admin/updates');
      await screen.findByTestId('batch-targets-table', undefined, { timeout: 10000 });
      expect(screen.getByTestId(`target-error-${PRIMARY_NODE_ID}`).textContent).toContain(
        at(TARGET_RESULT_AT),
      );
    }, 15000);
  }
});
