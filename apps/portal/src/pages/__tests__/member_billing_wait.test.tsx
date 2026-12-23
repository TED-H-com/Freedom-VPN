// BILL03 (§18.4): the billing page shows "確認中" until the server reports a
// usable state. It rereads the member every second for a minute, then every ten
// seconds, stops by itself after ten minutes and says so, and "Check again"
// starts the wait over.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { apiClient, type AuthSession, type MemberSelf } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  PAYMENT_WAIT_FAST_MS,
  PAYMENT_WAIT_LIMIT_MS,
  paymentWaitInterval,
  waitsForPaymentConfirmation,
} from '../../lib/paymentWait';
import { buildMemberSelfForPersona } from '../../mocks/data';
import { assertAccessible } from '../../test/setup';
import { MemberBillingPage } from '../member/MemberBillingPage';

const locales = ['zh-TW', 'en'] as const;

// Independent expected copy: do not derive expectations from the dictionaries.
const copy = {
  'zh-TW': {
    verifying: '確認中',
    awaiting: '待付款',
    confirming: '開通中',
    active: '有效',
    stopped:
      '支付供應商還沒有確認付款，所以本頁已停止自動檢查。如果您已付款，服務會在支付供應商確認付款後開通。請按「再檢查一次」立即查看。',
    payAgain: '如果您沒有完成付款就離開了付款頁面，可以在下方重新付款。',
    checkAgain: '再檢查一次',
  },
  en: {
    verifying: 'Verifying',
    awaiting: 'Awaiting payment',
    confirming: 'Confirmation in progress',
    active: 'Active',
    stopped:
      'The payment provider has not confirmed a payment yet, so this page has stopped checking by itself. If you paid, your service starts once the provider confirms the payment. Choose "Check again" to look now.',
    payAgain:
      'If you left the payment page without paying, you can start the payment again below.',
    checkAgain: 'Check again',
  },
} as const;

function waitingMember(): MemberSelf {
  const me = buildMemberSelfForPersona('member_pending_payment');
  me.next_actions = ['wait_for_payment_confirmation'];
  return me;
}

// The page under fake timers: the member read is a spy, and the session read
// never answers, so no request leaves the test.
function renderBilling(path: string, locale: Locale, me: MemberSelf) {
  const self = vi.spyOn(apiClient, 'getMemberSelf').mockResolvedValue(me);
  vi.spyOn(apiClient, 'getSession').mockReturnValue(new Promise<AuthSession>(() => {}));
  const view = render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <MemberBillingPage />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  return { self, view };
}

async function advance(ms: number): Promise<void> {
  await act(() => vi.advanceTimersByTimeAsync(ms));
}

describe('BILL03 payment confirmation wait', () => {
  it('TestBILL03_PaymentWaitChecksQuicklyThenSlowlyThenStops', () => {
    expect(PAYMENT_WAIT_FAST_MS).toBe(60_000);
    expect(PAYMENT_WAIT_LIMIT_MS).toBe(600_000);
    expect(paymentWaitInterval(0)).toBe(1000);
    expect(paymentWaitInterval(59_999)).toBe(1000);
    expect(paymentWaitInterval(60_000)).toBe(10_000);
    expect(paymentWaitInterval(599_999)).toBe(10_000);
    expect(paymentWaitInterval(600_000)).toBe(false);
    expect(paymentWaitInterval(86_400_000)).toBe(false);
    // A clock that moved backwards is a fresh wait; an unreadable one stops.
    expect(paymentWaitInterval(-5_000)).toBe(1000);
    expect(paymentWaitInterval(Number.NaN)).toBe(false);
  });

  it('TestBILL03_WaitsOnlyUntilTheServiceIsUsable', () => {
    expect(waitsForPaymentConfirmation(undefined, true)).toBe(false);
    const pending = buildMemberSelfForPersona('member_pending_payment');
    pending.next_actions = ['complete_payment'];
    expect(waitsForPaymentConfirmation(pending, true)).toBe(true);
    expect(waitsForPaymentConfirmation(pending, false)).toBe(false);
    expect(waitsForPaymentConfirmation(waitingMember(), false)).toBe(true);
    for (const state of ['active', 'cancel_at_period_end'] as const) {
      const usable = waitingMember();
      usable.entitlement.state = state;
      expect(waitsForPaymentConfirmation(usable, true)).toBe(false);
    }
  });

  for (const locale of locales) {
    const words = copy[locale];

    it(`TestBILL03_ReturnPageStopsCheckingThenChecksAgain_${locale}`, async () => {
      vi.useFakeTimers();
      try {
        const me = waitingMember();
        const { self } = renderBilling('/member/billing?checkout=return', locale, me);
        await advance(10);
        expect(screen.getByTestId('billing-return-pending-badge').textContent).toBe(
          words.verifying,
        );
        expect(screen.getByTestId('checkout-return-pending-banner')).toBeVisible();
        expect(screen.queryByTestId('checkout-return-wait-stopped')).toBeNull();
        expect(self).toHaveBeenCalledTimes(1);

        // About once a second for the first minute.
        await advance(PAYMENT_WAIT_FAST_MS);
        const afterFirstMinute = self.mock.calls.length;
        expect(afterFirstMinute).toBeGreaterThanOrEqual(55);
        expect(afterFirstMinute).toBeLessThanOrEqual(62);

        // About every ten seconds after that.
        await advance(60_000);
        const secondMinute = self.mock.calls.length - afterFirstMinute;
        expect(secondMinute).toBeGreaterThanOrEqual(4);
        expect(secondMinute).toBeLessThanOrEqual(7);
        expect(screen.queryByTestId('checkout-return-wait-stopped')).toBeNull();

        // Ten minutes in, the page stops and says so; "確認中" stays.
        await advance(PAYMENT_WAIT_LIMIT_MS - 120_000 + 1000);
        const stopped = screen.getByTestId('checkout-return-wait-stopped');
        expect(stopped).toHaveTextContent(words.stopped);
        expect(stopped).toHaveTextContent(words.payAgain);
        expect(screen.getByTestId('billing-return-pending-badge').textContent).toBe(
          words.verifying,
        );
        expect(screen.getByTestId('billing-entitlement-state-badge').textContent).toBe(
          words.confirming,
        );
        expect(screen.getByTestId('billing-entitlement-state-badge')).toHaveAttribute(
          'data-state',
          'pending_payment',
        );
        expect(screen.getByTestId('start-hosted-checkout-btn')).toBeVisible();
        const atStop = self.mock.calls.length;
        await advance(PAYMENT_WAIT_LIMIT_MS);
        expect(self).toHaveBeenCalledTimes(atStop);

        // "Check again" reads at once and waits quickly again.
        const button = screen.getByTestId('checkout-return-check-again-btn');
        expect(button.textContent).toBe(words.checkAgain);
        fireEvent.click(button);
        await advance(10);
        expect(self).toHaveBeenCalledTimes(atStop + 1);
        expect(screen.queryByTestId('checkout-return-wait-stopped')).toBeNull();
        await advance(5000);
        expect(self.mock.calls.length).toBeGreaterThanOrEqual(atStop + 5);

        // The server confirms the payment: the wait ends and nothing more is read.
        const paid = waitingMember();
        paid.entitlement.state = 'active';
        paid.next_actions = ['install_app', 'register_device'];
        self.mockResolvedValue(paid);
        await advance(1500);
        expect(screen.getByTestId('billing-entitlement-state-badge').textContent).toBe(
          words.active,
        );
        expect(screen.queryByTestId('checkout-return-pending-banner')).toBeNull();
        expect(screen.queryByTestId('billing-return-pending-badge')).toBeNull();
        const atPaid = self.mock.calls.length;
        await advance(PAYMENT_WAIT_FAST_MS);
        expect(self).toHaveBeenCalledTimes(atPaid);
      } finally {
        vi.useRealTimers();
        vi.restoreAllMocks();
      }
    });

    it(`TestBILL03_StoppedWaitWithoutPlansOffersOnlyCheckAgain_${locale}`, async () => {
      vi.useFakeTimers();
      try {
        const me = waitingMember();
        me.checkout = { plans: [], return_urls: me.checkout?.return_urls ?? [] };
        const { view } = renderBilling('/member/billing', locale, me);
        await advance(10);
        await advance(PAYMENT_WAIT_LIMIT_MS + 1000);
        const stopped = screen.getByTestId('checkout-return-wait-stopped');
        expect(stopped).toHaveTextContent(words.stopped);
        expect(stopped).not.toHaveTextContent(words.payAgain);
        expect(screen.queryByTestId('start-hosted-checkout-btn')).toBeNull();
        vi.useRealTimers();
        await assertAccessible(view.container);
      } finally {
        vi.useRealTimers();
        vi.restoreAllMocks();
      }
    });

    it(`TestBILL03_NoWaitMeansNoRereads_${locale}`, async () => {
      vi.useFakeTimers();
      try {
        const me = buildMemberSelfForPersona('member_pending_payment');
        me.next_actions = ['complete_payment'];
        const { self } = renderBilling('/member/billing', locale, me);
        await advance(10);
        expect(screen.getByTestId('billing-entitlement-state-badge').textContent).toBe(
          words.awaiting,
        );
        expect(screen.queryByTestId('checkout-return-pending-banner')).toBeNull();
        await advance(PAYMENT_WAIT_FAST_MS);
        expect(self).toHaveBeenCalledTimes(1);
      } finally {
        vi.useRealTimers();
        vi.restoreAllMocks();
      }
    });
  }
});
