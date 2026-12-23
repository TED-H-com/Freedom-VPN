// MEM01, BILL02 (§18.4): Billing names the member's plan, how their payments
// stand with the payment provider, and whether the subscription renews or
// ends with the paid period, in words in both languages.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { AppRoutes } from '../../App';
import type { MemberSelf, SubscriptionSummary } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { memberPaymentStatusLabel, memberRenewalLabel } from '../../lib/memberWords';
import { buildMemberSelfForPersona, type MockPersona } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

const locales = ['zh-TW', 'en'] as const;

// Independent expected copy: do not derive expectations from the dictionaries.
const words = {
  'zh-TW': {
    none: '無',
    standard: '標準方案',
    statuses: {
      incomplete: '等待第一筆付款',
      incomplete_expired: '第一筆付款沒有完成',
      trialing: '試用期間',
      active: '付款正常',
      past_due: '最近一次付款沒有成功',
      canceled: '訂閱已結束',
      unpaid: '款項逾期，尚未付清',
      paused: '訂閱已暫停',
    },
    noSubscription: '尚未訂閱',
    unknown: '支付供應商回報了本頁無法顯示的付款狀態',
    ends: '已設定期末取消：付費期間結束後就不再續訂',
    renews: '每期付費期間結束時自動續訂',
  },
  en: {
    none: 'None',
    standard: 'Standard',
    statuses: {
      incomplete: 'Waiting for the first payment',
      incomplete_expired: 'The first payment was not completed',
      trialing: 'Trial period',
      active: 'Payments are up to date',
      past_due: 'The latest payment did not go through',
      canceled: 'Subscription ended',
      unpaid: 'Payment overdue and not yet paid',
      paused: 'Subscription paused',
    },
    noSubscription: 'No subscription yet',
    unknown: 'The payment provider reports a status this page cannot show',
    ends: 'Ends when the paid period ends; it will not renew',
    renews: 'Renews automatically at the end of each paid period',
  },
} as const;

type KnownStatus = keyof (typeof words)['en']['statuses'];
const knownStatuses = Object.keys(words.en.statuses) as KnownStatus[];

function only<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('the mock data has no such item');
  return value;
}

function memberWith(
  persona: MockPersona,
  change: (me: MemberSelf) => void = () => undefined,
): MemberSelf {
  const me = buildMemberSelfForPersona(persona);
  // Keep the page from waiting for a payment, which it rereads for.
  me.next_actions = me.next_actions.filter(
    (action) => action !== 'wait_for_payment_confirmation',
  );
  change(me);
  return me;
}

function subscription(me: MemberSelf): SubscriptionSummary {
  return only(me.subscription ?? undefined);
}

function renderBilling(me: MemberSelf, locale: Locale) {
  setMockPersona('member_active');
  server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/member/billing']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

describe('Billing plan, payment status and renewal', () => {
  it('TestBILL02_RenewalLineOnlyWhereItCanBeSaid', () => {
    expect(memberRenewalLabel(null)).toBeNull();
    const active = subscription(memberWith('member_active'));
    expect(memberRenewalLabel(active)).toBe('member.billing.renewal.renews');
    expect(memberRenewalLabel({ ...active, provider_status: 'trialing' })).toBe(
      'member.billing.renewal.renews',
    );
    // A scheduled cancellation shows for any subscription that has not ended.
    for (const status of ['active', 'trialing', 'past_due', 'unpaid', 'paused']) {
      expect(
        memberRenewalLabel({
          ...active,
          provider_status: status,
          cancel_at_period_end: true,
        }),
      ).toBe('member.billing.renewal.ends');
    }
    // Renewal is not promised while payments are failing or the first is due.
    for (const status of ['past_due', 'unpaid', 'paused', 'incomplete', 'mystery']) {
      expect(memberRenewalLabel({ ...active, provider_status: status })).toBeNull();
    }
    // An ended subscription neither renews nor ends.
    for (const status of ['canceled', 'incomplete_expired']) {
      expect(
        memberRenewalLabel({
          ...active,
          provider_status: status,
          cancel_at_period_end: true,
        }),
      ).toBeNull();
    }
  });

  it('TestMEM01_PaymentStatusHasWordsForEveryStatus', () => {
    expect(memberPaymentStatusLabel(null)).toBe('member.billing.paymentStatus.none');
    const active = subscription(memberWith('member_active'));
    for (const status of knownStatuses) {
      expect(memberPaymentStatusLabel({ ...active, provider_status: status })).not.toBe(
        'member.billing.paymentStatus.unknown',
      );
    }
    expect(memberPaymentStatusLabel({ ...active, provider_status: 'mystery' })).toBe(
      'member.billing.paymentStatus.unknown',
    );
  });

  for (const locale of locales) {
    const copy = words[locale];

    it(`TestMEM01_BillingNamesThePlanAndPaymentStatus_${locale}`, async () => {
      const view = renderBilling(memberWith('member_active'), locale);
      expect((await screen.findByTestId('billing-current-plan')).textContent).toBe(
        copy.standard,
      );
      const status = screen.getByTestId('billing-payment-status');
      expect(status.textContent).toBe(copy.statuses.active);
      expect(status).toHaveAttribute('data-status', 'active');
      expect(screen.getByTestId('billing-renewal').textContent).toBe(copy.renews);
      await assertAccessible(view.container);
    });

    it(`TestBILL02_ScheduledCancellationSaysTheSubscriptionEnds_${locale}`, async () => {
      renderBilling(memberWith('member_cancel_at_period_end'), locale);
      expect((await screen.findByTestId('billing-renewal')).textContent).toBe(copy.ends);
      expect(screen.getByTestId('billing-payment-status').textContent).toBe(
        copy.statuses.active,
      );
    });

    it(`TestBILL02_FailedPaymentIsNamed_${locale}`, async () => {
      renderBilling(memberWith('member_grace'), locale);
      expect((await screen.findByTestId('billing-payment-status')).textContent).toBe(
        copy.statuses.past_due,
      );
      expect(screen.queryByTestId('billing-renewal')).toBeNull();
    });

    it(`TestMEM01_NoSubscriptionYetAndNoPlan_${locale}`, async () => {
      renderBilling(
        memberWith('member_pending_payment', (me) => {
          me.next_actions = ['complete_payment'];
        }),
        locale,
      );
      expect((await screen.findByTestId('billing-current-plan')).textContent).toBe(
        copy.none,
      );
      const status = screen.getByTestId('billing-payment-status');
      expect(status.textContent).toBe(copy.noSubscription);
      expect(status).toHaveAttribute('data-status', 'none');
      expect(screen.queryByTestId('billing-renewal')).toBeNull();
    });

    it(`TestMEM01_EveryPaymentStatusInWords_${locale}`, async () => {
      for (const providerStatus of knownStatuses) {
        const view = renderBilling(
          memberWith('member_active', (me) => {
            subscription(me).provider_status = providerStatus;
          }),
          locale,
        );
        expect((await screen.findByTestId('billing-payment-status')).textContent).toBe(
          copy.statuses[providerStatus],
        );
        view.unmount();
      }
    });

    it(`TestMEM01_UnknownPaymentStatusIsNotShownRaw_${locale}`, async () => {
      renderBilling(
        memberWith('member_active', (me) => {
          subscription(me).provider_status = 'mystery_status';
        }),
        locale,
      );
      const status = await screen.findByTestId('billing-payment-status');
      expect(status.textContent).toBe(copy.unknown);
      expect(screen.getByTestId('member-billing-page')).not.toHaveTextContent(
        'mystery_status',
      );
      expect(screen.queryByTestId('billing-renewal')).toBeNull();
    });
  }
});
