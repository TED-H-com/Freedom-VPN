import React, { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  ApiError,
  apiClient,
  createUuidV4,
  deriveMemberServiceReason,
  deriveMemberServiceState,
  subscriptionIsOpen,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { MemberSupportContact } from '../../components/common/MemberSupportContact';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { formatOfferedPrice, pickReturnUrl } from '../../lib/checkout';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import {
  memberPaymentStatusLabel,
  memberRenewalLabel,
  planName,
} from '../../lib/memberWords';
import {
  PAYMENT_WAIT_LIMIT_MS,
  paymentWaitInterval,
  waitsForPaymentConfirmation,
} from '../../lib/paymentWait';

// Each logical checkout gets its own action id, and so its own idempotency key.
function nextCheckoutActionId(): string {
  return `checkout-${createUuidV4()}`;
}

export function MemberBillingPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const { persona } = useSession();
  const [searchParams] = useSearchParams();

  const [redirectUrl, setRedirectUrl] = useState<string | null>(null);
  const [actionError, setActionError] = useState<unknown>(null);
  // The API refused a checkout because the state changed (most often a
  // subscription that is still open); the page rereads the member and says so.
  const [checkoutRefused, setCheckoutRefused] = useState(false);
  const [checkoutActionId, setCheckoutActionId] = useState<string>(nextCheckoutActionId);
  const [chosenPlanId, setChosenPlanId] = useState<string | null>(null);
  // BILL03: while a payment waits for the provider's confirmation the page
  // rereads the member, quickly at first and then more slowly, and stops by
  // itself after a while; "Check again" starts the wait over.
  const [waitStartedAt, setWaitStartedAt] = useState(() => Date.now());
  const [waitStopped, setWaitStopped] = useState(false);

  const isCheckoutReturnParam = searchParams.get('checkout') === 'return';

  const selfQuery = useQuery({
    queryKey: ['member', 'me', persona],
    queryFn: () => apiClient.getMemberSelf(),
    refetchInterval: (query) =>
      !waitStopped && waitsForPaymentConfirmation(query.state.data, isCheckoutReturnParam)
        ? paymentWaitInterval(Date.now() - waitStartedAt)
        : false,
  });
  const showPendingConfirm = waitsForPaymentConfirmation(
    selfQuery.data,
    isCheckoutReturnParam,
  );

  useEffect(() => {
    if (!showPendingConfirm || waitStopped) return undefined;
    const left = PAYMENT_WAIT_LIMIT_MS - (Date.now() - waitStartedAt);
    const timer = window.setTimeout(() => setWaitStopped(true), Math.max(0, left));
    return () => window.clearTimeout(timer);
  }, [showPendingConfirm, waitStopped, waitStartedAt]);

  const checkAgain = () => {
    setWaitStartedAt(Date.now());
    setWaitStopped(false);
    void selfQuery.refetch();
  };

  if (selfQuery.error) {
    return (
      <div data-testid="member-billing-page">
        <PageLoadFailed
          title={t('nav.member.billing')}
          error={selfQuery.error}
          testId="member-billing-error"
          onRetry={loadRetry(selfQuery.error, selfQuery.refetch)}
        />
      </div>
    );
  }

  if (selfQuery.isLoading || !selfQuery.data) {
    return (
      <div className="card" role="status">
        {t('member.billing.loading')}
      </div>
    );
  }

  const me = selfQuery.data;
  const ent = me.entitlement;
  const stateView = deriveMemberServiceState(me);
  // MEM01, BILL02: the plan, how the member's payments stand with the provider,
  // and whether the subscription renews or ends with the paid period.
  const planText = planName(ent.plan, locale) ?? t('common.none');
  const renewalLabel = memberRenewalLabel(me.subscription);
  // BILL01: a new checkout is offered only while there is no usable service and
  // paying could restore it; suspended, closed and unknown states go to support.
  // While the subscription is still open with the provider the API refuses a new
  // checkout, so the overdue payment is settled on the provider's billing page.
  const subscriptionOpen = subscriptionIsOpen(me.subscription);
  const canCheckout =
    !stateView.usable &&
    stateView.fallbackAction !== 'contact_support' &&
    !subscriptionOpen;
  // The billing portal needs a provider customer, which only a subscription has;
  // a closed account can open neither session.
  const canOpenPortal = me.subscription !== null && ent.state !== 'closed';
  // MEM01: the server lists the plans a checkout accepts and the exact return
  // URLs it allows; the page never invents either.
  const plans = me.checkout?.plans ?? [];
  const returnUrl = pickReturnUrl(me.checkout?.return_urls, window.location.origin);
  const chosenPlan = plans.find((plan) => plan.plan_id === chosenPlanId) ?? plans[0];
  const showCheckoutButton =
    canCheckout && chosenPlan !== undefined && returnUrl !== null;
  const showNoPlans = canCheckout && !showCheckoutButton;
  // Where the page offers nothing to pay, it says where the member gets help.
  const showSupport = showNoPlans || stateView.fallbackAction === 'contact_support';
  const showPortalButton = canOpenPortal && returnUrl !== null;
  const showRefused = checkoutRefused && showPortalButton;
  const showSettleHint =
    !stateView.usable &&
    stateView.fallbackAction !== 'contact_support' &&
    subscriptionOpen &&
    showPortalButton &&
    !showPendingConfirm &&
    !showRefused;

  const handleCheckout = async () => {
    setActionError(null);
    setCheckoutRefused(false);
    try {
      if (!chosenPlan || returnUrl === null) return;
      const res = await apiClient.createCheckoutSession(
        { plan_id: chosenPlan.plan_id, return_url: returnUrl },
        checkoutActionId,
      );
      if ('checkout_url' in res) {
        setRedirectUrl(res.checkout_url);
        setCheckoutActionId(nextCheckoutActionId());
      }
    } catch (err) {
      setActionError(err);
      if (err instanceof ApiError && err.code === 'STATE_CONFLICT') {
        setCheckoutRefused(true);
        void selfQuery.refetch();
      }
    }
  };

  const handlePortal = async () => {
    setActionError(null);
    setCheckoutRefused(false);
    try {
      if (returnUrl === null) return;
      const res = await apiClient.createBillingPortalSession({ return_url: returnUrl });
      setRedirectUrl(res.portal_url);
    } catch (err) {
      setActionError(err);
    }
  };

  return (
    <div data-testid="member-billing-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.member.billing')}</h1>
        </div>
        <div className="btn-row">
          <span
            className={`badge ${stateView.usable ? 'badge-success' : 'badge-warning'}`}
            data-testid="billing-entitlement-state-badge"
            data-state={ent.state}
          >
            {t(stateView.label)}
          </span>
          {showPendingConfirm && (
            <span
              className="badge badge-warning"
              data-testid="billing-return-pending-badge"
            >
              {t('member.billing.returnPendingBadge')}
            </span>
          )}
        </div>
      </div>

      {/* Mandatory No Card Collection Guarantee (§18.4) */}
      <div
        className="alert alert-info"
        role="note"
        data-testid="no-card-collection-notice"
      >
        {t('member.billing.noCardNotice')}
      </div>

      {showRefused ? (
        <div
          className="alert alert-info"
          role="status"
          data-testid="billing-checkout-refused"
        >
          {t('member.billing.checkoutRefused')}
        </div>
      ) : (
        <ApiErrorAlert error={actionError} testId="billing-action-error" />
      )}

      {/* AT03: Checkout return redirect without verified webhook shows "確認中" */}
      {showPendingConfirm && (
        <div
          className="alert alert-warning"
          role="status"
          data-testid="checkout-return-pending-banner"
        >
          <div style={{ fontWeight: 700 }}>{t('member.billing.returnPendingBadge')}</div>
          <div style={{ marginTop: '0.25rem' }}>
            {t('member.billing.returnPendingBody')}
          </div>
          {waitStopped && (
            <div
              data-testid="checkout-return-wait-stopped"
              style={{ marginTop: '0.5rem' }}
            >
              <p style={{ margin: 0 }}>{t('member.billing.returnPendingStopped')}</p>
              {showCheckoutButton && (
                <p style={{ margin: '0.25rem 0 0' }}>
                  {t('member.billing.returnPendingPayAgain')}
                </p>
              )}
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="checkout-return-check-again-btn"
                style={{ marginTop: '0.5rem' }}
                onClick={checkAgain}
              >
                {t('member.billing.checkAgainBtn')}
              </button>
            </div>
          )}
        </div>
      )}

      {redirectUrl && (
        <div
          className="alert alert-success"
          role="status"
          data-testid="hosted-redirect-banner"
        >
          {t('member.billing.redirectReady')}{' '}
          <a
            href={redirectUrl}
            className="mono"
            data-testid="hosted-redirect-url"
            style={{ fontWeight: 600 }}
          >
            {redirectUrl}
          </a>
        </div>
      )}

      <div className="card">
        <dl className="form-grid" style={{ marginBottom: '1rem' }}>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.service.stateLabel')}</dt>
            <dd data-testid="billing-entitlement-state" data-state={ent.state}>
              {t(stateView.label)}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.service.planLabel')}</dt>
            <dd data-testid="billing-current-plan">{planText}</dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.billing.paymentStatusLabel')}</dt>
            <dd
              data-testid="billing-payment-status"
              data-status={me.subscription?.provider_status ?? 'none'}
            >
              {t(memberPaymentStatusLabel(me.subscription))}
            </dd>
          </div>
          {renewalLabel !== null && (
            <div>
              <dt style={{ fontWeight: 600 }}>{t('member.billing.renewalLabel')}</dt>
              <dd data-testid="billing-renewal">{t(renewalLabel)}</dd>
            </div>
          )}
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.service.paidThroughLabel')}</dt>
            <dd className="mono">
              {ent.paid_through
                ? formatLocaleWithUtc(ent.paid_through, locale)
                : t('common.none')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.service.effectiveEndLabel')}</dt>
            <dd className="mono">
              {ent.effective_service_end
                ? formatLocaleWithUtc(ent.effective_service_end, locale)
                : t('common.none')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('member.service.reasonLabel')}</dt>
            <dd>{deriveMemberServiceReason(me, locale)}</dd>
          </div>
        </dl>

        {showSettleHint && (
          <p data-testid="billing-settle-with-provider" style={{ marginTop: 0 }}>
            {t('member.billing.settleWithProvider')}
          </p>
        )}

        {showCheckoutButton && (
          <fieldset
            data-testid="billing-plan-choice"
            style={{ border: 0, padding: 0, margin: '0 0 1rem' }}
          >
            <legend style={{ fontWeight: 600, marginBottom: '0.5rem' }}>
              {t('member.billing.planTitle')}
            </legend>
            {plans.map((plan) => {
              const name =
                plan.display_name[locale] ?? plan.display_name['zh-TW'] ?? plan.code;
              const price = formatOfferedPrice(plan.price, locale);
              const priceText = t(
                plan.price.billing_interval === 'year'
                  ? 'member.billing.planPriceYear'
                  : 'member.billing.planPriceMonth',
                { price },
              );
              const devicesText = t('member.billing.planDevices', {
                count: plan.device_limit,
              });
              const details = (
                <>
                  <span style={{ fontWeight: 600 }}>{name}</span>
                  <span data-testid={`billing-plan-price-${plan.code}`}>{priceText}</span>
                  <span>{devicesText}</span>
                </>
              );
              return (
                <div
                  key={plan.plan_id}
                  data-testid={`billing-plan-${plan.code}`}
                  style={{ marginBottom: '0.5rem' }}
                >
                  {plans.length > 1 ? (
                    <label
                      style={{
                        display: 'flex',
                        gap: '0.75rem',
                        flexWrap: 'wrap',
                        alignItems: 'baseline',
                      }}
                    >
                      <input
                        type="radio"
                        name="billing-plan"
                        value={plan.plan_id}
                        checked={plan.plan_id === chosenPlan?.plan_id}
                        onChange={() => {
                          // A different plan is a different checkout request.
                          setChosenPlanId(plan.plan_id);
                          setCheckoutActionId(nextCheckoutActionId());
                        }}
                      />
                      {details}
                    </label>
                  ) : (
                    <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
                      {details}
                    </div>
                  )}
                </div>
              );
            })}
          </fieldset>
        )}

        {showNoPlans && (
          <p data-testid="billing-no-plans" style={{ marginTop: 0 }}>
            {t('member.billing.noPlans')}
          </p>
        )}

        {showSupport && (
          <p data-testid="billing-support" style={{ marginTop: 0 }}>
            <MemberSupportContact email={me.connection?.support_email ?? null} />
          </p>
        )}

        {(showCheckoutButton || showPortalButton) && (
          <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
            {showCheckoutButton && (
              <button
                type="button"
                className="btn btn-primary"
                data-testid="start-hosted-checkout-btn"
                onClick={() => void handleCheckout()}
              >
                {t('member.billing.checkoutBtn')}
              </button>
            )}
            {showPortalButton && (
              <button
                type="button"
                className={`btn ${showCheckoutButton ? 'btn-secondary' : 'btn-primary'}`}
                data-testid="open-billing-portal-btn"
                onClick={() => void handlePortal()}
              >
                {t('member.billing.portalBtn')}
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
