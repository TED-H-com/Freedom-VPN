import React, { useEffect, useState } from 'react';
import { Link, useInRouterContext } from 'react-router-dom';
import {
  apiClient,
  buildOperationStepViewModel,
  getApiBaseUrl,
  getUserErrorMessage,
  hasOfflineRouteWithdrawnWarning,
  isTerminalOperationStatus,
  type OperationResource,
  type OperationStep,
} from '../../api';
import { useI18n, type TranslationKey } from '../../i18n';
import { auditRequestPath } from '../../lib/auditWords';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { MemberSupportContact } from './MemberSupportContact';

interface OperationBannerProps {
  operation: OperationResource | null;
  scope?: 'admin' | 'member';
  isPolling?: boolean;
  /** A reused operation is a receipt, not evidence that a new device grant applied. */
  receiptOnly?: boolean;
  onDismiss?: () => void;
  onTerminal?: (op: OperationResource) => void;
  /** The operator's address for member help, named when a member's change fails. */
  supportEmail?: string | null;
}

// Members see what each step means for them, never an internal step name.
const MEMBER_STEP_NAME_KEYS: Record<string, TranslationKey> = {
  netbird: 'op.member.step.netbird',
  nodes: 'op.member.step.nodes',
  agent_policy: 'op.member.step.nodes',
  node_allowset_withdraw: 'op.member.step.nodes',
  netbird_route_readback: 'op.member.step.netbird',
  cert_and_peer_revoke: 'op.member.step.netbird',
  policy_outbox_sync: 'op.member.step.service',
};

const STEP_STATUS_KEYS: Record<OperationStep['status'], TranslationKey> = {
  pending: 'op.stepStatus.pending',
  running: 'op.stepStatus.running',
  succeeded: 'op.stepStatus.succeeded',
  failed: 'op.stepStatus.failed',
  not_required: 'op.stepStatus.not_required',
  cancelled: 'op.stepStatus.cancelled',
};

// Admins see each step in words. Every step name the server creates is listed
// here; TestOperations_EveryCreatedStepHasAdminWords fails when one is not.
const STEP_NAME_KEYS: Record<string, TranslationKey> = {
  agent_policy: 'op.step.agent_policy',
  netbird_route_readback: 'op.step.netbird_route_readback',
  data_path_probe: 'op.step.data_path_probe',
  netbird_identity_cleanup: 'op.step.netbird_identity_cleanup',
  netbird_setup: 'op.step.netbird_setup',
  peer_readback: 'op.step.peer_readback',
  node_policy: 'op.step.node_policy',
  netbird: 'op.step.netbird',
  nodes: 'op.step.nodes',
  desired_state_compile: 'op.step.desired_state_compile',
  dns_document: 'op.step.dns_document',
  dns_feed_refresh: 'op.step.dns_feed_refresh',
  snapshot: 'op.step.snapshot',
  targets: 'op.step.targets',
  attempts: 'op.step.attempts',
  verify: 'op.step.verify',
  fresh_observation: 'op.step.fresh_observation',
  provider: 'op.step.provider',
  node_allowset_withdraw: 'op.step.node_allowset_withdraw',
  cert_and_peer_revoke: 'op.step.cert_and_peer_revoke',
  policy_outbox_sync: 'op.step.policy_outbox_sync',
  resolver_1_smoke_apply: 'op.step.resolver_1_smoke_apply',
  resolver_2_smoke_apply: 'op.step.resolver_2_smoke_apply',
};

function stepBadgeClass(status: OperationStep['status']): string {
  switch (status) {
    case 'succeeded':
      return 'badge badge-success';
    case 'running':
      return 'badge badge-info';
    case 'failed':
      return 'badge badge-danger';
    default:
      return 'badge badge-neutral';
  }
}

export function OperationBanner({
  operation,
  scope = 'admin',
  isPolling = false,
  receiptOnly = false,
  onDismiss,
  onTerminal,
  supportEmail = null,
}: OperationBannerProps): React.ReactElement | null {
  const { t, locale } = useI18n();
  // The audit log is a portal page, so its link needs the portal's router.
  const inRouter = useInRouterContext();
  const [polledOp, setPolledOp] = useState<OperationResource | null>(operation);
  const [pollAttempt, setPollAttempt] = useState(0);

  useEffect(() => {
    setPolledOp(operation);
    setPollAttempt(0);
  }, [operation]);

  useEffect(() => {
    if (!polledOp || isTerminalOperationStatus(polledOp.status)) {
      return;
    }
    let cancelled = false;
    const delayMs =
      pollAttempt === 0 ? 60 : Math.min(2000, 120 * Math.pow(2, pollAttempt - 1));
    const timer = setTimeout(async () => {
      try {
        const updated =
          scope === 'member'
            ? await apiClient.getMemberOperation(polledOp.operation_id)
            : await apiClient.getOperation(polledOp.operation_id);
        if (!cancelled) {
          setPolledOp(updated);
          if (isTerminalOperationStatus(updated.status)) {
            if (onTerminal) {
              onTerminal(updated);
            }
          } else {
            setPollAttempt((prev) => prev + 1);
          }
        }
      } catch {
        if (!cancelled) {
          setPollAttempt((prev) => prev + 1);
        }
      }
    }, delayMs);

    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [polledOp, pollAttempt, scope, onTerminal]);

  const current = polledOp ?? operation;
  if (!current) {
    return null;
  }

  const isRunningOrPending =
    current.status === 'pending' || current.status === 'running' || isPolling;
  const isPartial = current.status === 'partially_succeeded';
  const isSuperseded = current.status === 'superseded';
  const isSucceeded = current.status === 'succeeded' && !isPolling;

  const isMember = scope === 'member';
  // An admin reads what a finished change's failure means and what to do
  // first; the error code, then the operation ID on the line below, are for
  // looking it up.
  const adminError =
    !isMember &&
    !receiptOnly &&
    !isRunningOrPending &&
    (isPartial || current.status === 'failed')
      ? current.error
      : null;
  const isMemberFailure =
    isMember &&
    !receiptOnly &&
    !isRunningOrPending &&
    !isSucceeded &&
    !isPartial &&
    !isSuperseded;
  const memberHeadline = receiptOnly
    ? t('op.member.receipt')
    : isRunningOrPending
      ? t('op.member.pending')
      : isSucceeded
        ? t('op.member.succeeded')
        : isPartial
          ? t('op.member.partiallySucceeded')
          : isSuperseded
            ? t('op.member.superseded')
            : t('op.member.failed');

  const alertClass =
    receiptOnly || isRunningOrPending
      ? 'alert alert-info'
      : isSucceeded
        ? 'alert alert-success'
        : isPartial || isSuperseded
          ? 'alert alert-warning'
          : 'alert alert-danger';

  return (
    <section
      className={alertClass}
      role="status"
      aria-live="polite"
      data-testid="operation-banner"
      data-operation-id={current.operation_id}
      data-operation-status={current.status}
    >
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'flex-start',
          gap: '12px',
        }}
      >
        <div>
          <strong data-testid="operation-status-headline">
            {isMember
              ? memberHeadline
              : receiptOnly
                ? t('admin.devices.operationReceiptLabel')
                : isRunningOrPending
                  ? `${t('op.savedPendingApply')} — ${t('op.acceptedPending')}`
                  : isSucceeded
                    ? t('op.completedApplied')
                    : isPartial
                      ? t('op.partiallySucceeded')
                      : isSuperseded
                        ? t('op.superseded')
                        : t('op.failed')}
          </strong>
          {!isMember && !receiptOnly && isSucceeded && current.completed_at && (
            // Admins keep the time the change was confirmed, the last success
            // time, beside the applied state.
            <p style={{ margin: '6px 0 0' }} data-testid="operation-confirmed-at">
              {t('op.confirmedAt', {
                time: formatLocaleWithUtc(current.completed_at, locale),
              })}
            </p>
          )}
          {adminError && (
            <p style={{ margin: '6px 0 0' }} data-testid="operation-error">
              <span data-testid="operation-error-words">
                {getUserErrorMessage(adminError.code, locale)}
              </span>{' '}
              <span data-testid="operation-error-code">
                {t('api.error.codeLabel', { code: adminError.code })}
              </span>
            </p>
          )}
          {isMemberFailure && (
            <p style={{ margin: '6px 0 0' }} data-testid="operation-support">
              <MemberSupportContact email={supportEmail} />
            </p>
          )}
          {hasOfflineRouteWithdrawnWarning(current) && (
            <p
              style={{ margin: '6px 0 0', fontWeight: 700 }}
              data-testid="operation-offline-unpublish-warning"
            >
              {t(
                isMember
                  ? 'op.member.routeWithdrawnDeviceUnconfirmed'
                  : 'op.routeWithdrawnDeviceUnconfirmed',
              )}
            </p>
          )}
          {isMember ? (
            <div style={{ fontSize: '0.82rem', marginTop: '4px' }}>
              {t('op.member.referenceLabel')}:{' '}
              <code data-testid="operation-reference">{current.operation_id}</code>
            </div>
          ) : (
            <div style={{ fontSize: '0.82rem', marginTop: '4px' }}>
              <span>
                {t('op.idLabel')}:{' '}
                <a
                  href={`${getApiBaseUrl()}/${scope}/operations/${current.operation_id}`}
                >
                  <code>{current.operation_id}</code>
                </a>
              </span>
              <span style={{ marginLeft: '12px' }}>
                {t('op.requestIdLabel')}: <code>{current.request_id}</code>
              </span>
              {/* Control records the change in the audit log under the same
                  request, so the request finds who made it and why. */}
              {inRouter && (
                <span style={{ marginLeft: '12px' }}>
                  <Link
                    to={auditRequestPath(current.request_id)}
                    data-testid="operation-audit-link"
                  >
                    {t('op.findInAuditLog')}
                  </Link>
                </span>
              )}
              {current.desired_generation && (
                <span style={{ marginLeft: '12px' }} data-testid="op-generations">
                  {t('op.generationsLabel', {
                    desired: current.desired_generation,
                    observed: current.observed_generation ?? t('common.noneYet'),
                  })}
                </span>
              )}
            </div>
          )}
        </div>
        {onDismiss && (
          <button type="button" className="btn btn-secondary" onClick={onDismiss}>
            {t('op.dismiss')}
          </button>
        )}
      </div>

      <ul
        className="step-list"
        aria-label={t(isMember ? 'op.member.stepsLabel' : 'op.stepsLabel')}
      >
        {current.steps.map(buildOperationStepViewModel).map((step) => {
          const labelKey = isMember
            ? (MEMBER_STEP_NAME_KEYS[step.name] ?? 'op.member.step.other')
            : STEP_NAME_KEYS[step.name];
          const stepTitle = labelKey ? t(labelKey) : step.name;
          const statusKey = STEP_STATUS_KEYS[step.status];
          return (
            <li
              key={step.name}
              className="step-item"
              data-testid={`op-step-${step.name}`}
              data-step-status={step.status}
            >
              <span className={stepBadgeClass(step.status)}>
                {statusKey ? t(statusKey) : step.status}
              </span>
              <span>{stepTitle}</span>
              {!isMember && step.diagnostic && (
                <span className="step-diagnostic">{step.diagnostic}</span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
