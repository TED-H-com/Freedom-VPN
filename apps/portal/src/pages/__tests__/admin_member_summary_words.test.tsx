import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type {
  MemberDetail,
  MemberListResponse,
  SubscriptionSummary,
  UsageQualityFlags,
} from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS, PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member list and member page name the plan, the dates, the payment
// provider's view and how complete the month's usage count is in the
// operator's language. They used to show the plan code, raw timestamps, a dash
// for anything missing, and nothing about the subscription at the provider or
// usage that was estimated, incomplete or still being checked.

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

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

const SPARSE_ID = '11111111-0000-4000-8000-000000000004';
const GRACE_UNTIL = '2026-11-27T00:00:00Z';
const COUNTED_TO = '2026-10-28T14:58:00Z';

const NO_NOTES: UsageQualityFlags = {
  estimated: false,
  gap: false,
  reconciliation_in_progress: false,
};

function listWithSparseMember(): MemberListResponse {
  const example = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList).items[0]!;
  const sparse = {
    ...structuredClone(example),
    member_id: SPARSE_ID,
    display_name: null,
    email: null,
    authorized_device_count: 1,
    entitlement: {
      ...structuredClone(example.entitlement),
      state: 'grace' as const,
      plan: null,
      device_limit: null,
      effective_service_end: null,
      paid_through: null,
      grace_until: GRACE_UNTIL,
      cancel_at_period_end: true,
    },
    usage: {
      ...structuredClone(example.usage),
      quality: { estimated: true, gap: true, reconciliation_in_progress: false },
    },
  };
  return { items: [example, sparse], next_cursor: null };
}

function detail(change: (m: MemberDetail) => void): MemberDetail {
  const m = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDetail);
  change(m);
  return m;
}

function serveDetail(m: MemberDetail): void {
  server.use(
    http.get('/api/v1/admin/members/:memberId', () =>
      HttpResponse.json(m, { headers: { ETag: `"${m.resource_version}"` } }),
    ),
  );
}

function subscription(change: Partial<SubscriptionSummary>): SubscriptionSummary {
  return {
    ...structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDetail.subscription!),
    ...change,
  };
}

describe('admin member summary words', () => {
  for (const [locale, dict] of LOCALES) {
    const at = (iso: string) => formatLocaleWithUtc(iso, locale);

    it(`TestENT01_MemberListNamesPlanDatesAndMissingValuesInWords_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/members', () =>
          HttpResponse.json(listWithSparseMember()),
        ),
      );
      const { container } = renderAdmin(locale, '/admin/members');
      const example = CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList.items[0]!;

      const plan = await screen.findByTestId(`member-row-plan-${PRIMARY_MEMBER_ID}`);
      expect(plan.textContent).toBe(locale === 'en' ? 'Standard' : '標準方案');
      expect(screen.getByTestId(`member-row-end-${PRIMARY_MEMBER_ID}`).textContent).toBe(
        fill(dict['admin.memberDetail.effectiveEnd'], {
          time: at(example.entitlement.effective_service_end!),
        }),
      );
      expect(
        screen.getByTestId(`member-row-devices-${PRIMARY_MEMBER_ID}`).textContent,
      ).toBe(fill(dict['admin.members.devicesOfLimit'], { count: 2, limit: 3 }));
      expect(screen.queryByTestId(`member-row-quality-${PRIMARY_MEMBER_ID}`)).toBeNull();
      const paid = screen.getByTestId(`member-row-payment-${PRIMARY_MEMBER_ID}`);
      expect(paid.textContent).toContain(
        fill(dict['admin.members.paidThrough'], {
          date: at(example.entitlement.paid_through!),
        }),
      );
      expect(paid).not.toHaveTextContent(dict['admin.memberDetail.cancelsAtPeriodEnd']);

      expect(screen.getByTestId(`member-row-name-${SPARSE_ID}`).textContent).toBe(
        dict['admin.members.noName'],
      );
      expect(screen.getByTestId(`member-row-contact-${SPARSE_ID}`).textContent).toBe(
        `${SPARSE_ID} · ${dict['admin.members.noEmail']}`,
      );
      expect(screen.getByTestId(`member-row-plan-${SPARSE_ID}`).textContent).toBe(
        dict['admin.members.noPlan'],
      );
      expect(screen.getByTestId(`member-row-end-${SPARSE_ID}`).textContent).toBe(
        fill(dict['admin.memberDetail.effectiveEnd'], { time: dict['common.none'] }),
      );
      // No device limit on the plan: the count alone, never "1 / -".
      expect(screen.getByTestId(`member-row-devices-${SPARSE_ID}`).textContent).toBe('1');

      const quality: HTMLElement = screen.getByTestId(`member-row-quality-${SPARSE_ID}`);
      expect(Array.from(quality.children, (badge) => badge.textContent)).toEqual([
        dict['member.usage.quality.gap'],
        dict['member.usage.quality.estimated'],
      ]);

      const payment = screen.getByTestId(`member-row-payment-${SPARSE_ID}`);
      expect(payment).toHaveTextContent(
        fill(dict['admin.members.paidThrough'], { date: dict['common.none'] }),
      );
      expect(payment.textContent).toContain(
        fill(dict['admin.memberDetail.graceUntil'], { time: at(GRACE_UNTIL) }),
      );
      expect(payment).toHaveTextContent(dict['admin.memberDetail.cancelsAtPeriodEnd']);
      // The column holds no check against the payment provider, so its header
      // no longer says it does.
      expect(
        screen.getByRole('columnheader', { name: dict['admin.members.col.payment'] }),
      ).toBeInTheDocument();

      await assertAccessible(container);
    });

    for (const [status, words, badge] of [
      ['ok', 'admin.memberDetail.reconciliation.ok', 'badge-success'],
      ['pending', 'admin.memberDetail.reconciliation.pending', 'badge-neutral'],
      ['anomaly', 'admin.memberDetail.reconciliation.anomaly', 'badge-danger'],
    ] as const) {
      it(`TestBILL01_MemberPageNamesTheSubscriptionAtTheProvider_${status}_${locale}`, async () => {
        serveDetail(
          detail((m) => {
            m.subscription = subscription({
              provider_status: 'past_due',
              reconciliation_status: status,
            });
          }),
        );
        const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

        const section = await screen.findByTestId('member-subscription-section');
        expect(section).toHaveTextContent(dict['admin.memberDetail.subscriptionSection']);
        expect(screen.getByTestId('member-subscription-provider').textContent).toBe(
          fill(dict['admin.memberDetail.subscriptionProvider'], { provider: 'Stripe' }),
        );
        expect(screen.getByTestId('member-subscription-status').textContent).toBe(
          fill(dict['admin.memberDetail.subscriptionStatus'], {
            status: dict['admin.memberDetail.providerStatus.pastDue'],
          }),
        );
        const result = screen.getByTestId('member-reconciliation-status');
        expect(result.textContent).toBe(dict[words]);
        expect(result).toHaveClass(badge);
        expect(within(section).getByTestId('member-reconciled-at').textContent).toBe(
          fill(dict['admin.memberDetail.reconciledAt'], {
            time: at('2026-10-28T12:00:00Z'),
          }),
        );

        await assertAccessible(container);
      });
    }

    it(`TestBILL01_MemberPageShowsUnknownProviderValuesAsSent_${locale}`, async () => {
      serveDetail(
        detail((m) => {
          m.subscription = subscription({
            provider: 'otherpay',
            provider_status: 'on_hold',
            last_reconciled_at: null,
            reconciliation_status: 'pending',
          });
        }),
      );
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect(
        (await screen.findByTestId('member-subscription-provider')).textContent,
      ).toBe(
        fill(dict['admin.memberDetail.subscriptionProvider'], { provider: 'otherpay' }),
      );
      expect(screen.getByTestId('member-subscription-status').textContent).toBe(
        fill(dict['admin.memberDetail.subscriptionStatus'], { status: 'on_hold' }),
      );
      expect(screen.getByTestId('member-reconciled-at').textContent).toBe(
        fill(dict['admin.memberDetail.reconciledAt'], { time: dict['common.never'] }),
      );
    });

    it(`TestBILL01_MemberPageSaysWhenThereIsNoSubscription_${locale}`, async () => {
      serveDetail(
        detail((m) => {
          m.subscription = null;
        }),
      );
      const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect((await screen.findByTestId('member-no-subscription')).textContent).toBe(
        dict['admin.memberDetail.noSubscription'],
      );
      expect(screen.queryByTestId('member-reconciled-at')).toBeNull();
      expect(screen.queryByTestId('member-reconciliation-status')).toBeNull();

      await assertAccessible(container);
    });

    it(`TestENT01_MemberPageNamesPlanGraceAndCancellation_${locale}`, async () => {
      serveDetail(
        detail((m) => {
          m.email = null;
          m.entitlement.grace_until = GRACE_UNTIL;
          m.entitlement.cancel_at_period_end = true;
        }),
      );
      const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect((await screen.findByTestId('member-plan')).textContent).toBe(
        fill(dict['admin.memberDetail.plan'], {
          plan: locale === 'en' ? 'Standard' : '標準方案',
        }),
      );
      expect(screen.getByTestId('member-grace-until').textContent).toBe(
        fill(dict['admin.memberDetail.graceUntil'], { time: at(GRACE_UNTIL) }),
      );
      expect(screen.getByTestId('member-cancels-at-period-end').textContent).toBe(
        dict['admin.memberDetail.cancelsAtPeriodEnd'],
      );
      expect(container.querySelector('.page-subtitle')).toHaveTextContent(
        `${PRIMARY_MEMBER_ID} · ${dict['admin.members.noEmail']} ·`,
      );
      expect(screen.getByTestId('member-authorized-devices').textContent).toBe(
        fill(dict['admin.memberDetail.authorizedDevices'], { count: 2, limit: 3 }),
      );

      await assertAccessible(container);
    });

    it(`TestENT01_MemberPageWithoutPlanOrLimitSaysSo_${locale}`, async () => {
      serveDetail(
        detail((m) => {
          m.entitlement.plan = null;
          m.entitlement.device_limit = null;
        }),
      );
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect((await screen.findByTestId('member-plan')).textContent).toBe(
        fill(dict['admin.memberDetail.plan'], { plan: dict['admin.members.noPlan'] }),
      );
      expect(screen.queryByTestId('member-grace-until')).toBeNull();
      expect(screen.queryByTestId('member-cancels-at-period-end')).toBeNull();
      expect(screen.getByTestId('member-authorized-devices').textContent).toBe(
        fill(dict['admin.memberDetail.authorizedDevicesCount'], { count: 2 }),
      );
    });

    it(`TestMTR04_MemberPageSaysHowCompleteTheMonthsCountIs_${locale}`, async () => {
      serveDetail(detail(() => undefined));
      const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect((await screen.findByTestId('member-usage-counted-to')).textContent).toBe(
        fill(dict['admin.memberDetail.usageCountedTo'], { time: at(COUNTED_TO) }),
      );
      const complete = screen.getByTestId('member-usage-quality');
      expect(complete.textContent).toBe(dict['member.usage.quality.ok']);
      expect(complete).toHaveAttribute('data-quality', 'complete');
      expect(screen.getByTestId('member-usage-section')).toHaveTextContent(
        dict['admin.memberDetail.usageQualityLabel'],
      );

      await assertAccessible(container);
    });

    it(`TestMTR04_MemberPageNamesEachUsageNote_${locale}`, async () => {
      serveDetail(
        detail((m) => {
          m.usage.aggregate_as_of = null;
          m.usage.quality = { ...NO_NOTES, reconciliation_in_progress: true };
        }),
      );
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

      expect((await screen.findByTestId('member-usage-counted-to')).textContent).toBe(
        dict['admin.memberDetail.usageNotCountedYet'],
      );
      const notes = screen.getByTestId('member-usage-quality');
      expect(notes.textContent).toBe(dict['member.usage.quality.reconciling']);
      expect(notes).toHaveAttribute('data-quality', 'noted');
    });
  }
});
