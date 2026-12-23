import React, { useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { components } from '@contracts/schema';
import {
  ApiError,
  apiClient,
  type OperationResource,
  type PolicyDefinition,
  type PolicyRevision,
  type PolicyType,
} from '../../api';
import { useI18n } from '../../i18n';
import { POLICY_TYPE_LABELS } from '../../lib/policyWords';
import { ApiErrorAlert } from './ApiErrorAlert';
import { ConflictDialog } from './ConflictDialog';
import { ModalDialog } from './ModalDialog';
import { OperationBanner } from './OperationBanner';
import { ReasonRequired } from './ReasonRequired';
import { TableRegion } from './TableRegion';

type PolicyRevisionSummary = components['schemas']['PolicyRevisionSummary'];

interface PolicyActivationCardProps {
  definitions: PolicyDefinition[];
  allowedTypes?: PolicyType[];
}

interface PendingActivation {
  definition: PolicyDefinition;
  targetSummary: PolicyRevisionSummary;
  targetRevision: PolicyRevision | null;
  currentRevision: PolicyRevision | null;
}

export function PolicyActivationCard({
  definitions,
  allowedTypes,
}: PolicyActivationCardProps): React.ReactElement {
  const { t } = useI18n();
  const queryClient = useQueryClient();

  const [pending, setPending] = useState<PendingActivation | null>(null);
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const reasonInput = useRef<HTMLInputElement>(null);

  const filteredDefs = allowedTypes
    ? definitions.filter((d) => allowedTypes.includes(d.type))
    : definitions;

  const activateMutation = useMutation({
    mutationFn: (opts: {
      definitionId: string;
      revisionId: string;
      reason: string;
      resourceVersion: string;
    }) =>
      apiClient.activatePolicyRevision(
        opts.definitionId,
        {
          revision_id: opts.revisionId,
          reason: opts.reason,
        },
        `"${opts.resourceVersion}"`,
        // The key follows the version, the revision and the reason, so a
        // retry after no answer replays the same request and a different
        // reason is a new one.
        `activate-policy:${opts.definitionId}:${opts.resourceVersion}:${opts.revisionId}:${opts.reason}`,
      ),
    onSuccess: (op) => {
      setActiveOp(op);
      setPending(null);
      setReason('');
      void queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      }
    },
  });

  const nonConflictError =
    activateMutation.error &&
    !(activateMutation.error instanceof ApiError && activateMutation.error.status === 412)
      ? activateMutation.error
      : null;

  return (
    <div className="card" data-testid="policy-revisions-activation-card">
      <h2 style={{ marginTop: 0 }}>{t('admin.policies.listTitle')}</h2>

      {/* While the confirmation is open the page behind it is inert, so the
          error shows inside the dialog instead. */}
      {!pending && (
        <ApiErrorAlert error={nonConflictError} testId="policy-activate-error" />
      )}

      <OperationBanner
        operation={activeOp}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
        }}
      />

      <ConflictDialog
        error={conflictError}
        onReload={() => {
          setConflictError(null);
          setPending(null);
          void queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
        }}
      />

      {pending && (
        <ModalDialog
          labelledBy="policy-activate-confirm-title"
          testId="policy-activate-confirm-modal"
          style={{ maxWidth: '720px' }}
          initialFocus={reasonInput}
          onCancel={() => {
            if (!activateMutation.isPending) setPending(null);
          }}
        >
          <h3 id="policy-activate-confirm-title" style={{ marginTop: 0 }}>
            {t('admin.policies.confirmDialogTitle')}
          </h3>
          <div
            className="mono"
            style={{ fontSize: '0.82rem', marginBottom: '10px' }}
            data-testid="policy-activate-summary"
          >
            {t('admin.policies.confirmSummary', {
              code: String(pending.definition.code),
              type: t(POLICY_TYPE_LABELS[pending.definition.type]),
              etag: String(pending.definition.resource_version),
              active: String(
                pending.definition.active_revision?.revision ?? t('common.none'),
              ),
              target: String(pending.targetSummary.revision),
              targetId: String(pending.targetSummary.revision_id),
            })}
          </div>

          <div
            className="form-grid"
            data-testid="policy-activate-diff"
            style={{ marginBottom: '12px' }}
          >
            <div>
              <div style={{ fontWeight: 600, fontSize: '0.82rem', marginBottom: '4px' }}>
                {t('admin.policies.currentRevisionTitle', {
                  revision: pending.definition.active_revision
                    ? `#${pending.definition.active_revision.revision}`
                    : t('common.none'),
                })}
              </div>
              {pending.currentRevision ? (
                <pre
                  className="mono"
                  style={{
                    fontSize: '0.75rem',
                    maxHeight: '220px',
                    overflow: 'auto',
                    background: 'var(--bg-page)',
                    padding: '8px',
                    borderRadius: '4px',
                    border: '1px solid var(--color-border)',
                  }}
                >
                  {JSON.stringify(pending.currentRevision.payload, null, 2)}
                </pre>
              ) : (
                <p data-testid="policy-activate-no-active-revision" style={{ margin: 0 }}>
                  {t('admin.policies.noActiveRevisionPayload')}
                </p>
              )}
            </div>
            <div>
              <div style={{ fontWeight: 600, fontSize: '0.82rem', marginBottom: '4px' }}>
                {t('admin.policies.targetRevisionTitle', {
                  revision: String(pending.targetSummary.revision),
                })}
              </div>
              <pre
                className="mono"
                style={{
                  fontSize: '0.75rem',
                  maxHeight: '220px',
                  overflow: 'auto',
                  background: 'var(--success-bg)',
                  padding: '8px',
                  borderRadius: '4px',
                  border: '1px solid var(--color-border)',
                }}
              >
                {pending.targetRevision
                  ? JSON.stringify(pending.targetRevision.payload, null, 2)
                  : JSON.stringify(pending.targetSummary, null, 2)}
              </pre>
            </div>
          </div>

          <div className="form-group">
            <label htmlFor="policy-activate-reason-input">
              {t('admin.policies.activationReasonLabel')}
            </label>
            <input
              ref={reasonInput}
              id="policy-activate-reason-input"
              data-testid="policy-activate-reason-input"
              type="text"
              value={reason}
              aria-required="true"
              aria-invalid={reasonMissing}
              onChange={(e) => setReason(e.target.value)}
            />
            <ReasonRequired
              show={reasonMissing}
              testId="policy-activate-reason-required"
            />
          </div>

          <ApiErrorAlert error={nonConflictError} testId="policy-activate-error" />

          <div style={{ display: 'flex', gap: '10px', justifyContent: 'flex-end' }}>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="policy-activate-cancel-btn"
              onClick={() => setPending(null)}
            >
              {t('admin.policies.cancelActivateBtn')}
            </button>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="policy-activate-confirm-btn"
              disabled={activateMutation.isPending}
              onClick={() => {
                const activationReason = reason.trim();
                setReasonMissing(activationReason === '');
                if (activationReason === '') {
                  return;
                }
                activateMutation.mutate({
                  definitionId: pending.definition.definition_id,
                  revisionId: pending.targetSummary.revision_id,
                  reason: activationReason,
                  resourceVersion: pending.definition.resource_version,
                });
              }}
            >
              {t('admin.policies.confirmActivateBtn')}
            </button>
          </div>
        </ModalDialog>
      )}

      <TableRegion
        label={t('admin.policies.listTitle')}
        testId="policy-definitions-table"
      >
        <thead>
          <tr>
            <th>{t('admin.policies.col.definition')}</th>
            <th>{t('admin.policies.col.active')}</th>
            <th>{t('admin.policies.col.revisions')}</th>
            <th>{t('admin.policies.col.action')}</th>
          </tr>
        </thead>
        <tbody>
          {filteredDefs.map((def) => {
            const revisions = def.revisions ?? [];
            const currentRev = def.active_revision ?? null;
            return (
              <tr
                key={def.definition_id}
                data-testid={`policy-def-row-${def.definition_id}`}
              >
                <td>
                  <div style={{ fontWeight: 600 }}>{def.code}</div>
                  <div style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}>
                    {t(POLICY_TYPE_LABELS[def.type])} ·{' '}
                    <span className="mono">{def.definition_id}</span> ·{' '}
                    {t('admin.policies.resourceVersion', {
                      version: String(def.resource_version),
                    })}
                  </div>
                </td>
                <td
                  className="mono"
                  style={{ fontSize: '0.82rem' }}
                  data-testid={`policy-def-active-${def.definition_id}`}
                >
                  {def.active_revision
                    ? t('admin.policies.activeSummary', {
                        revision: String(def.active_revision.revision),
                        generation: String(def.generation),
                      })
                    : t('admin.policies.noActiveSummary', {
                        generation: String(def.generation),
                      })}
                </td>
                <td
                  className="mono"
                  style={{ fontSize: '0.8rem' }}
                  data-testid={`policy-def-revisions-${def.definition_id}`}
                >
                  {revisions.map((r) => `#${r.revision}`).join(', ') || t('common.none')}
                </td>
                <td>
                  <div style={{ display: 'flex', gap: '6px', flexWrap: 'wrap' }}>
                    {revisions.map((rev) => {
                      const fullRev =
                        def.latest_revision?.revision_id === rev.revision_id
                          ? def.latest_revision
                          : def.active_revision?.revision_id === rev.revision_id
                            ? def.active_revision
                            : null;
                      return (
                        <button
                          key={rev.revision_id}
                          type="button"
                          className="btn btn-secondary"
                          data-testid={`prepare-activate-${def.definition_id}-${rev.revision}`}
                          onClick={() => {
                            setReasonMissing(false);
                            setPending({
                              definition: def,
                              targetSummary: rev,
                              targetRevision: fullRev,
                              currentRevision: currentRev,
                            });
                          }}
                        >
                          {t('admin.policies.activateBtn')} #{rev.revision}
                        </button>
                      );
                    })}
                  </div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </TableRegion>
    </div>
  );
}
