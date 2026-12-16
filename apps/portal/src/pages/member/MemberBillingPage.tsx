import React, { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  ApiError,
  apiClient,
  deriveMemberServiceReason,
  deriveMemberServiceState,
  subscriptionIsOpen,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';

export function MemberBillingPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const { persona } = useSession();
  const [searchParams] = useSearchParams();

  const [redirectUrl, setRedirectUrl] = useState<string | null>(null);
  const [actionError, setActionError] = useState<unknown>(null);
  // The API refused a checkout because the state changed (most often a
  // subscription that is still open); the page rereads the member and says so.
  const [checkoutRefused, setCheckoutRefused] = useState(false);
  const [checkoutActionId, setCheckoutActionId] = useState<string>(
    () => `checkout-${Date.now()}`,
  );

  const isCheckoutReturnParam = searchParams.get('checkout') === 'return';

  const selfQuery = useQuery({
    queryKey: ['member', 'me', persona],
    queryFn: () => apiClient.getMemberSelf(),
    refetchInterval: (query) => {
      const data = query.state.data;
      const state = data?.entitlement.state;
      const waitingConfirm =
        isCheckoutReturnParam ||
        Boolean(data?.next_actions.includes('wait_for_payment_confirmation'));
      if (
        waitingConfirm &&
        state &&
        state !== 'active' &&
        state !== 'cancel_at_period_end'
      ) {
        return 1000;
      }
      return false;
    },
  });

  if (selfQuery.error) {
    return (
      <div data-testid="member-billing-page">
        <ApiErrorAlert error={selfQuery.error} testId="member-billing-error" />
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
  const isCheckoutReturn =
    isCheckoutReturnParam || me.next_actions.includes('wait_for_payment_confirmation');
  const showPendingConfirm =
    isCheckoutReturn && ent.state !== 'active' && ent.state !== 'cancel_at_period_end';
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
  const showRefused = checkoutRefused && canOpenPortal;
  const showSettleHint =
    !stateView.usable &&
    stateView.fallbackAction !== 'contact_support' &&
    subscriptionOpen &&
    canOpenPortal &&
    !showPendingConfirm &&
    !showRefused;

  const handleCheckout = async () => {
    setActionError(null);
    setCheckoutRefused(false);
    try {
      const res = await apiClient.createCheckoutSession(undefined, checkoutActionId);
      if ('checkout_url' in res) {
        setRedirectUrl(res.checkout_url);
        setCheckoutActionId(`checkout-${Date.now()}`);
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
      const res = await apiClient.createBillingPortalSession();
      setRedirectUrl(res.portal_url);
    } catch (err) {
      setActionError(err);
    }
  };

  return (
    <div data-testid="member-billing-page">
      <div className="page-header">
        <div>
          <h1>{t('member.billing.title')}</h1>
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

        {(canCheckout || canOpenPortal) && (
          <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
            {canCheckout && (
              <button
                type="button"
                className="btn btn-primary"
                data-testid="start-hosted-checkout-btn"
                onClick={() => void handleCheckout()}
              >
                {t('member.billing.checkoutBtn')}
              </button>
            )}
            {canOpenPortal && (
              <button
                type="button"
                className={`btn ${canCheckout ? 'btn-secondary' : 'btn-primary'}`}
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
