import React, { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import type { components } from '@contracts/schema';
import {
  apiClient,
  buildFairUseRevisionCreate,
  buildFupPolicyViewModel,
  type FupTierDraftViewModel,
  type OperationResource,
  type PlanPayload,
  type PolicyDefinition,
  type PolicyMode,
  type PolicyRevisionCreate,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PolicyActivationCard } from '../../components/common/PolicyActivationCard';
import { LocalTimeHint } from '../../components/common/LocalTimeHint';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useSession } from '../../context/SessionContext';
import { useI18n, type TranslationKey } from '../../i18n';
import { pageQuery, readAllPages } from '../../lib/allPages';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatBpsMbps, formatBytesDual } from '../../lib/decimal';
import {
  describeFieldError,
  fupLocation,
  type FieldErrorLike,
} from '../../lib/fieldErrors';
import { validateFupPolicyDraft, type FupValidationError } from '../../lib/fup';
import { fupOverrideHasEnded, fupOverrideProblems } from '../../lib/fupOverride';
import {
  planDraftFrom,
  planDraftProblems,
  planPayloadFrom,
  toggleExitGroup,
  type PlanDraft,
} from '../../lib/planDraft';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

type FairUseOverride = components['schemas']['FairUseOverride'];

/** The revision a new plan revision pins: the active one, else the newest. */
function pinnedRevision(
  def: PolicyDefinition | null,
): { id: string; revision: string } | null {
  if (!def) {
    return null;
  }
  const id = def.active_revision_id ?? def.latest_revision?.revision_id ?? null;
  if (!id) {
    return null;
  }
  const revision =
    def.revisions.find((r) => r.revision_id === id)?.revision ??
    (def.active_revision?.revision_id === id
      ? def.active_revision.revision
      : undefined) ??
    (def.latest_revision?.revision_id === id
      ? def.latest_revision.revision
      : undefined) ??
    '';
  return { id, revision };
}

/** A week from today at midnight UTC: a starting end date for a new override. */
function oneWeekFromToday(): string {
  const d = new Date();
  d.setUTCHours(0, 0, 0, 0);
  d.setUTCDate(d.getUTCDate() + 7);
  return d.toISOString().replace('.000Z', 'Z');
}

export function AdminFupPolicyPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const { session } = useSession();
  const adminId = session?.admin_id ?? null;

  const fupQuery = useQuery({
    queryKey: ['admin', 'policies'],
    queryFn: () => readAllPages((cursor) => apiClient.listPolicies(pageQuery(cursor))),
  });

  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((cursor) => apiClient.listAdminGroups(pageQuery(cursor))),
  });

  // The thresholds and speeds are the operator's business decision: with no
  // fair-use policy yet the form starts empty, and otherwise from the policy.
  const [mode, setMode] = useState<PolicyMode>('shadow');
  const [fupCode, setFupCode] = useState('');
  const [fupCodeProblem, setFupCodeProblem] = useState<FieldErrorLike | null>(null);
  const [effectiveAt, setEffectiveAt] = useState('');
  const [minimumRateBps, setMinimumRateBps] = useState('');
  // Reasons go into the audit log, so they start empty for the operator.
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  const [tiers, setTiers] = useState<FupTierDraftViewModel[]>([]);
  const [overrides, setOverrides] = useState<FairUseOverride[]>([]);

  const [newOverrideMemberId, setNewOverrideMemberId] = useState('');
  const [newOverrideDownBps, setNewOverrideDownBps] = useState('');
  const [newOverrideUpBps, setNewOverrideUpBps] = useState('');
  const [overrideProblems, setOverrideProblems] = useState<FieldErrorLike[]>([]);
  const [newOverrideValidUntil, setNewOverrideValidUntil] = useState(oneWeekFromToday);
  const [newOverrideReason, setNewOverrideReason] = useState('');
  const [overrideReasonMissing, setOverrideReasonMissing] = useState(false);

  const [overrideNeedsAdmin, setOverrideNeedsAdmin] = useState(false);

  const [planCode, setPlanCode] = useState('');
  const [planDraft, setPlanDraft] = useState<PlanDraft>(() => planDraftFrom(undefined));
  const [planDraftKey, setPlanDraftKey] = useState('');
  const [planProblems, setPlanProblems] = useState<FieldErrorLike[]>([]);
  const [planCreatedRevision, setPlanCreatedRevision] = useState<string | null>(null);
  const [planReason, setPlanReason] = useState('');

  const [validationErrors, setValidationErrors] = useState<FupValidationError[]>([]);
  const [validationPassed, setValidationPassed] = useState(false);
  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [apiError, setApiError] = useState<unknown>(null);

  const fupVm = fupQuery.data ? buildFupPolicyViewModel(fupQuery.data) : null;
  // Overrides whose end time has passed: shown as ended, left out of the next revision.
  const renderNow = Date.now();
  const anyOverrideEnded = overrides.some((o) => fupOverrideHasEnded(o, renderNow));
  const fupDef = fupQuery.data?.items.find((d) => d.type === 'fair_use') ?? null;
  const planDef = fupQuery.data?.items.find((d) => d.type === 'plan') ?? null;
  const dnsProfileDef =
    fupQuery.data?.items.find((d) => d.type === 'dns_profile') ?? null;

  useEffect(() => {
    if (fupVm) {
      setMode(fupVm.mode);
      setEffectiveAt(fupVm.effective_at);
      setMinimumRateBps(fupVm.minimum_rate_bps);
      setTiers(fupVm.tiers);
    }
    const rev = fupDef?.latest_revision ?? fupDef?.active_revision;
    if (rev && rev.type === 'fair_use') {
      setOverrides(rev.payload.overrides ?? []);
    }
  }, [fupQuery.data]); // eslint-disable-line react-hooks/exhaustive-deps

  if (fupQuery.error) {
    return (
      <div data-testid="admin-fup-policy-page">
        <PageLoadFailed
          title={t('nav.admin.fup')}
          error={fupQuery.error}
          testId="admin-fup-error"
          onRetry={loadRetry(fupQuery.error, fupQuery.refetch)}
        />
      </div>
    );
  }

  if (fupQuery.isLoading || !fupQuery.data) {
    return (
      <div className="card" role="status">
        {t('admin.fup.loading')}
      </div>
    );
  }

  const planRev = planDef?.latest_revision ?? planDef?.active_revision;
  const planPayload: PlanPayload | undefined =
    planRev?.type === 'plan' ? planRev.payload : undefined;
  const planKey = `${planDef?.definition_id ?? 'new'}:${planRev?.revision_id ?? ''}`;
  if (planKey !== planDraftKey) {
    // A new plan revision arrived: start the form again from it.
    setPlanDraftKey(planKey);
    setPlanDraft(planDraftFrom(planPayload));
    setPlanProblems([]);
  }
  const fupPin = pinnedRevision(fupDef);
  const dnsPin = pinnedRevision(dnsProfileDef);
  const groups = groupsQuery.data?.items ?? [];
  const listedGroupIds = new Set(groups.map((g) => g.group_id));
  // Until the group list arrives, every group would look unlisted.
  const unlistedGroupIds = groupsQuery.data
    ? planDraft.exitGroupIds.filter((id) => !listedGroupIds.has(id))
    : [];
  const updatePlan = (patch: Partial<PlanDraft>) => {
    setPlanDraft((prev) => ({ ...prev, ...patch }));
  };

  const updateTier = (index: number, patch: Partial<FupTierDraftViewModel>) => {
    setTiers((prev) =>
      prev.map((tier, idx) => (idx === index ? { ...tier, ...patch } : tier)),
    );
  };

  const handleAddTier = () => {
    setTiers((prev) => [
      ...prev,
      // A new tier starts empty; only tier 0's start at 0 bytes is fixed.
      {
        tier_index: prev.length,
        name_zh: '',
        name_en: '',
        threshold_bytes: prev.length === 0 ? '0' : '',
        down_bps: '',
        up_bps: '',
        priority: Math.min(7, prev.length + 1),
      },
    ]);
  };

  const handleRemoveTier = (index: number) => {
    setTiers((prev) =>
      prev.filter((_, idx) => idx !== index).map((t, i) => ({ ...t, tier_index: i })),
    );
  };

  const handleAddOverride = () => {
    // Record who added the override, why, and the speeds the operator chose;
    // never invent any of them.
    const problems = fupOverrideProblems(
      {
        memberId: newOverrideMemberId,
        downBps: newOverrideDownBps,
        upBps: newOverrideUpBps,
        validUntil: newOverrideValidUntil,
      },
      Date.now(),
    );
    const overrideReason = newOverrideReason.trim();
    setOverrideProblems(problems);
    setOverrideNeedsAdmin(!adminId);
    setOverrideReasonMissing(overrideReason === '');
    if (problems.length > 0 || !adminId || overrideReason === '') {
      return;
    }
    const actorId = adminId;
    const memberId = newOverrideMemberId.trim();
    setOverrides((prev) => [
      ...prev.filter((o) => o.member_id !== memberId),
      {
        member_id: memberId,
        down_bps: Number(newOverrideDownBps.trim()),
        up_bps: Number(newOverrideUpBps.trim()),
        priority: 1,
        valid_until: newOverrideValidUntil.trim(),
        reason: overrideReason,
        actor_id: actorId,
      },
    ]);
    setNewOverrideMemberId('');
    setNewOverrideDownBps('');
    setNewOverrideUpBps('');
    setNewOverrideReason('');
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setValidationPassed(false);
    setApiError(null);

    const validation = validateFupPolicyDraft({
      mode,
      effective_at: effectiveAt,
      minimum_rate_bps: minimumRateBps,
      tiers,
    });

    setValidationErrors(validation.valid ? [] : validation.errors);
    const revisionReason = reason.trim();
    setReasonMissing(revisionReason === '');
    // The first fair-use policy needs the operator's own code.
    const code = fupCode.trim();
    let codeProblem: FieldErrorLike | null = null;
    if (!fupDef && code === '') {
      codeProblem = { field: '/code', reason: 'required' };
    } else if (!fupDef && !/^[a-z0-9][a-z0-9_-]{0,63}$/.test(code)) {
      codeProblem = { field: '/code', reason: 'format' };
    }
    setFupCodeProblem(codeProblem);
    if (!validation.valid || revisionReason === '' || codeProblem) {
      return;
    }

    setValidationPassed(true);

    try {
      // An override that has ended changes no speed, and control refuses a
      // revision that still holds one, so the next revision leaves it out.
      const submitNow = Date.now();
      const runningOverrides = overrides.filter(
        (o) => !fupOverrideHasEnded(o, submitNow),
      );
      const createPayload: PolicyRevisionCreate = fupDef
        ? buildFairUseRevisionCreate(fupDef, {
            mode,
            effective_at: effectiveAt,
            minimum_rate_bps: minimumRateBps,
            tiers,
            reason: revisionReason,
          })
        : {
            code,
            type: 'fair_use',
            schema_version: 1,
            reason: revisionReason,
            payload: {
              mode,
              effective_at: effectiveAt,
              effective_period: 'next_full_period',
              accounting_basis: {
                period_type: 'utc_calendar_month',
                metering_version: 'forward_admission_v1',
                measure: 'total_bytes',
              },
              tiers: tiers.map((tier) => ({
                threshold_bytes: tier.threshold_bytes,
                down_bps: Number.parseInt(tier.down_bps, 10),
                up_bps: Number.parseInt(tier.up_bps, 10),
                priority: tier.priority,
                display_name: {
                  'zh-TW': tier.name_zh,
                  en: tier.name_en,
                },
              })),
              minimum_rate: {
                down_bps: Number.parseInt(minimumRateBps, 10),
                up_bps: Number.parseInt(minimumRateBps, 10),
              },
              overrides: runningOverrides,
            },
          };
      if (createPayload.type === 'fair_use') {
        createPayload.payload.overrides = runningOverrides;
      }

      const createdRev = await apiClient.createPolicyRevision(createPayload);
      if (fupDef) {
        const op = await apiClient.activatePolicyRevision(
          fupDef.definition_id,
          {
            revision_id: createdRev.revision_id,
            reason: revisionReason,
          },
          `"${fupDef.resource_version}"`,
        );
        setActiveOp(op);
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policy', 'fair_use'] });
    } catch (err) {
      setApiError(err);
    }
  };

  const handleCreatePlanRevision = async (e: React.FormEvent) => {
    e.preventDefault();
    setApiError(null);
    setPlanCreatedRevision(null);
    const refs = {
      fairUseRevisionId: fupPin?.id ?? null,
      dnsProfileRevisionId: dnsPin?.id ?? null,
    };
    const revisionReason = planReason.trim();
    const problems: FieldErrorLike[] = [
      ...planDraftProblems(planDraft, refs, planDef ? undefined : planCode),
      ...(revisionReason === '' ? [{ field: '/reason', reason: 'required' }] : []),
    ];
    setPlanProblems(problems);
    if (problems.length > 0) {
      return;
    }
    try {
      const created = await apiClient.createPolicyRevision({
        ...(planDef
          ? { definition_id: planDef.definition_id }
          : { code: planCode.trim() }),
        type: 'plan',
        schema_version: 1,
        reason: revisionReason,
        payload: planPayloadFrom(planDraft, refs),
      });
      setPlanCreatedRevision(created.revision);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  return (
    <div data-testid="admin-fup-policy-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.fup')}</h1>
          <p className="page-subtitle mono">
            {t('admin.fup.activeRevision', {
              revision: String(fupVm?.revision ?? '0'),
              generation: String(fupVm?.generation ?? '0'),
            })}
          </p>
        </div>
      </div>

      {/* No policy yet: every threshold and speed is the operator's own. */}
      {!fupDef && (
        <div className="alert alert-info" role="note" data-testid="fup-no-policy-note">
          {t('admin.fup.noPolicyNote')}
        </div>
      )}

      <ApiErrorAlert error={apiError} testId="fup-api-error" />

      <OperationBanner
        operation={activeOp}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
        }}
      />

      {validationErrors.length > 0 && (
        <div
          className="alert alert-danger"
          role="alert"
          data-testid="fup-validation-errors"
        >
          <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
            {validationErrors.map((err, idx) => (
              <li key={`${err.field}-${idx}`}>
                {t('fieldError.line', {
                  field: fupLocation(err.field, t),
                  reason: t(err.messageKey as TranslationKey),
                })}
              </li>
            ))}
          </ul>
        </div>
      )}

      {validationPassed && (
        <div
          className="alert alert-success"
          role="status"
          data-testid="fup-validation-passed"
        >
          {t('admin.fup.validationPassed')}
        </div>
      )}

      <form className="card" onSubmit={(e) => void handleSubmit(e)}>
        <div className="form-grid">
          {!fupDef && (
            <div className="form-group">
              <label htmlFor="fup-code-input">{t('admin.fup.policyCodeLabel')}</label>
              <input
                id="fup-code-input"
                data-testid="fup-code-input"
                className="mono"
                value={fupCode}
                aria-required="true"
                aria-invalid={fupCodeProblem !== null}
                aria-describedby={fupCodeProblem ? 'fup-code-problem' : undefined}
                onChange={(e) => setFupCode(e.target.value)}
              />
              {fupCodeProblem && (
                <div
                  id="fup-code-problem"
                  className="text-danger"
                  role="alert"
                  style={{ fontSize: '0.85rem' }}
                  data-testid="fup-code-problem"
                >
                  {describeFieldError(fupCodeProblem, t)}
                </div>
              )}
            </div>
          )}
          <div className="form-group">
            <label htmlFor="fup-mode">{t('admin.fup.modeLabel')}</label>
            <select
              id="fup-mode"
              data-testid="fup-mode-select"
              value={mode}
              onChange={(e) => setMode(e.target.value as PolicyMode)}
            >
              <option value="shadow">{t('admin.fup.mode.shadow')}</option>
              <option value="enforce">{t('admin.fup.mode.enforce')}</option>
            </select>
          </div>

          <div className="form-group">
            <label htmlFor="fup-effective-at">{t('admin.fup.effectiveAtLabel')}</label>
            <input
              id="fup-effective-at"
              data-testid="fup-effective-at-input"
              className="mono"
              aria-describedby="fup-effective-at-local"
              value={effectiveAt}
              onChange={(e) => setEffectiveAt(e.target.value)}
            />
            <LocalTimeHint value={effectiveAt} id="fup-effective-at-local" />
          </div>

          <div className="form-group">
            <label htmlFor="fup-min-rate">{t('admin.fup.minRateLabel')}</label>
            <input
              id="fup-min-rate"
              data-testid="fup-min-rate-input"
              className="mono"
              value={minimumRateBps}
              onChange={(e) => setMinimumRateBps(e.target.value)}
            />
          </div>

          <div className="form-group">
            <label htmlFor="fup-reason">{t('admin.fup.reasonLabel')}</label>
            <input
              id="fup-reason"
              data-testid="fup-reason"
              value={reason}
              aria-required="true"
              aria-invalid={reasonMissing}
              onChange={(e) => setReason(e.target.value)}
            />
            <ReasonRequired show={reasonMissing} testId="fup-reason-required" />
          </div>
        </div>

        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            marginTop: '1rem',
            marginBottom: '0.75rem',
          }}
        >
          <h2>{t('admin.fup.tiersTitle')}</h2>
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="fup-add-tier-btn"
            onClick={handleAddTier}
          >
            {t('admin.fup.addTierBtn')}
          </button>
        </div>

        <TableRegion label={t('admin.fup.tiersTitle')} testId="fup-tiers-table">
          <thead>
            <tr>
              <th>{t('admin.fup.col.tier')}</th>
              <th>{t('admin.fup.col.name')}</th>
              <th>{t('admin.fup.col.threshold')}</th>
              <th>{t('admin.fup.col.down')}</th>
              <th>{t('admin.fup.col.up')}</th>
              <th>{t('admin.fup.col.priority')}</th>
              <th>{t('admin.fup.col.action')}</th>
            </tr>
          </thead>
          <tbody>
            {tiers.map((tier, idx) => (
              <tr key={idx} data-testid={`fup-tier-row-${idx}`}>
                <td className="mono">#{idx}</td>
                <td>
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('admin.fup.tierField.nameZh'),
                    })}
                    value={tier.name_zh}
                    onChange={(e) => updateTier(idx, { name_zh: e.target.value })}
                    style={{ marginBottom: '0.25rem' }}
                  />
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('admin.fup.tierField.nameEn'),
                    })}
                    value={tier.name_en}
                    onChange={(e) => updateTier(idx, { name_en: e.target.value })}
                  />
                </td>
                <td>
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('fieldError.field.threshold'),
                    })}
                    data-testid={`fup-tier-threshold-${idx}`}
                    className="mono"
                    value={tier.threshold_bytes}
                    onChange={(e) => updateTier(idx, { threshold_bytes: e.target.value })}
                  />
                  <div style={{ fontSize: '0.7rem', color: 'var(--color-text-muted)' }}>
                    {(() => {
                      if (tier.threshold_bytes.trim() === '') return null;
                      try {
                        return formatBytesDual(tier.threshold_bytes);
                      } catch {
                        return t('fieldError.reason.invalid');
                      }
                    })()}
                  </div>
                </td>
                <td>
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('admin.fup.tierField.down'),
                    })}
                    data-testid={`fup-tier-down-${idx}`}
                    className="mono"
                    value={tier.down_bps}
                    onChange={(e) => updateTier(idx, { down_bps: e.target.value })}
                  />
                  <div style={{ fontSize: '0.7rem', color: 'var(--color-text-muted)' }}>
                    {(() => {
                      if (tier.down_bps.trim() === '') return null;
                      try {
                        return formatBpsMbps(tier.down_bps);
                      } catch {
                        return t('fieldError.reason.invalid');
                      }
                    })()}
                  </div>
                </td>
                <td>
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('admin.fup.tierField.up'),
                    })}
                    data-testid={`fup-tier-up-${idx}`}
                    className="mono"
                    value={tier.up_bps}
                    onChange={(e) => updateTier(idx, { up_bps: e.target.value })}
                  />
                </td>
                <td>
                  <input
                    aria-label={t('admin.fup.tierFieldAria', {
                      index: idx,
                      field: t('fieldError.field.priority'),
                    })}
                    type="number"
                    min={0}
                    max={7}
                    value={tier.priority}
                    onChange={(e) =>
                      updateTier(idx, { priority: Number(e.target.value) })
                    }
                    style={{ width: '70px' }}
                  />
                </td>
                <td>
                  {idx > 0 && (
                    <button
                      type="button"
                      className="btn btn-danger"
                      onClick={() => handleRemoveTier(idx)}
                    >
                      {t('admin.fup.removeTierBtn')}
                    </button>
                  )}
                </td>
              </tr>
            ))}
            {tiers.length === 0 && (
              <tr data-testid="fup-no-tiers">
                <td colSpan={7}>{t('admin.fup.noTiers')}</td>
              </tr>
            )}
          </tbody>
        </TableRegion>

        {/* Per-member Fair-Use Overrides (§11.1) */}
        <div style={{ marginTop: '1.25rem' }}>
          <h3>{t('admin.fup.overridesTitle')}</h3>
          <div className="form-grid" style={{ alignItems: 'end', marginTop: '0.5rem' }}>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-member-id">
                {t('admin.fup.overrideMemberId')}
              </label>
              <input
                id="fup-override-member-id"
                data-testid="fup-override-member-id-input"
                className="mono"
                value={newOverrideMemberId}
                placeholder={t('admin.fup.overrideMemberIdPlaceholder')}
                onChange={(e) => setNewOverrideMemberId(e.target.value)}
              />
            </div>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-down">{t('admin.fup.col.down')}</label>
              <input
                id="fup-override-down"
                data-testid="fup-override-down-input"
                inputMode="numeric"
                className="mono"
                value={newOverrideDownBps}
                onChange={(e) => setNewOverrideDownBps(e.target.value)}
              />
            </div>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-up">{t('admin.fup.col.up')}</label>
              <input
                id="fup-override-up"
                data-testid="fup-override-up-input"
                inputMode="numeric"
                className="mono"
                value={newOverrideUpBps}
                onChange={(e) => setNewOverrideUpBps(e.target.value)}
              />
            </div>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-until">
                {t('admin.fup.overrideValidUntil')}
              </label>
              <input
                id="fup-override-until"
                className="mono"
                aria-describedby="fup-override-until-local"
                value={newOverrideValidUntil}
                onChange={(e) => setNewOverrideValidUntil(e.target.value)}
              />
              <LocalTimeHint
                value={newOverrideValidUntil}
                id="fup-override-until-local"
              />
            </div>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-reason">
                {t('admin.policies.reasonLabel')}
              </label>
              <input
                id="fup-override-reason"
                data-testid="fup-override-reason"
                value={newOverrideReason}
                aria-required="true"
                aria-invalid={overrideReasonMissing}
                onChange={(e) => setNewOverrideReason(e.target.value)}
              />
              <ReasonRequired
                show={overrideReasonMissing}
                testId="fup-override-reason-required"
              />
            </div>
            <div>
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="fup-add-override-btn"
                onClick={handleAddOverride}
              >
                {t('admin.fup.addOverrideBtn')}
              </button>
            </div>
          </div>
          {overrideProblems.length > 0 && (
            <div
              className="alert alert-danger"
              role="alert"
              style={{ marginTop: '0.5rem' }}
              data-testid="fup-override-problems"
            >
              <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
                {overrideProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
          {overrideNeedsAdmin && (
            <div
              className="text-danger"
              role="alert"
              style={{ fontSize: '0.85rem', marginTop: '0.5rem' }}
              data-testid="fup-override-needs-admin"
            >
              {t('admin.fup.overrideNoAdmin')}
            </div>
          )}

          {anyOverrideEnded && (
            <p
              className="text-muted"
              style={{ fontSize: '0.85rem', marginTop: '0.75rem' }}
              data-testid="fup-overrides-ended-note"
            >
              {t('admin.fup.overridesEndedNote')}
            </p>
          )}
          {overrides.length > 0 && (
            <TableRegion
              label={t('admin.fup.overridesTitle')}
              testId="fup-overrides-table"
              style={{ marginTop: '0.75rem' }}
            >
              <thead>
                <tr>
                  <th>{t('admin.fup.overrideCol.member')}</th>
                  <th>{t('admin.fup.overrideCol.rates')}</th>
                  <th>{t('admin.fup.overrideCol.validUntil')}</th>
                  <th>{t('admin.policies.reasonLabel')}</th>
                  <th>{t('admin.fup.col.action')}</th>
                </tr>
              </thead>
              <tbody>
                {overrides.map((ov) => {
                  const ended = fupOverrideHasEnded(ov, renderNow);
                  return (
                    <tr
                      key={ov.member_id}
                      data-testid={`fup-override-row-${ov.member_id}`}
                      data-ended={String(ended)}
                    >
                      <td className="mono">
                        <Link to={`/admin/members/${ov.member_id}`}>{ov.member_id}</Link>
                      </td>
                      <td data-testid={`fup-override-rates-${ov.member_id}`}>
                        {formatBpsMbps(String(ov.down_bps))} /{' '}
                        {formatBpsMbps(String(ov.up_bps))}
                      </td>
                      <td data-testid={`fup-override-until-${ov.member_id}`}>
                        {ended
                          ? t('admin.fup.overrideEnded', {
                              time: formatLocaleWithUtc(ov.valid_until, locale),
                            })
                          : formatLocaleWithUtc(ov.valid_until, locale)}
                      </td>
                      <td>{ov.reason}</td>
                      <td>
                        <button
                          type="button"
                          className="btn btn-danger"
                          data-testid="fup-override-remove-btn"
                          aria-label={t('admin.fup.removeOverrideFor', {
                            member: ov.member_id,
                          })}
                          onClick={() =>
                            setOverrides((prev) =>
                              prev.filter((x) => x.member_id !== ov.member_id),
                            )
                          }
                        >
                          {t('admin.fup.removeTierBtn')}
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </TableRegion>
          )}
        </div>

        <div style={{ marginTop: '1rem' }}>
          <button type="submit" className="btn btn-primary" data-testid="fup-submit-btn">
            {t('admin.fup.validateAndPublishBtn')}
          </button>
        </div>
      </form>

      {/* Plan revision: starts from the plan's newest revision (§14.2, §15.2) */}
      <section className="card" data-testid="plan-policy-creator-card">
        <h2>{t('admin.fup.planSectionTitle')}</h2>
        <p className="page-subtitle" data-testid="plan-form-source">
          {planDef && planRev
            ? t('admin.fup.planStartsFrom', {
                code: planDef.code,
                revision: planRev.revision,
              })
            : t('admin.fup.planFirst')}
        </p>
        {fupPin && dnsPin && (
          <p className="page-subtitle" data-testid="plan-form-pins">
            {t('admin.fup.planPins', {
              fairUse: fupPin.revision,
              dns: dnsPin.revision,
            })}
          </p>
        )}
        {planCreatedRevision !== null && (
          <div
            className="alert alert-success"
            role="status"
            data-testid="plan-revision-created"
          >
            {t('admin.fup.planCreated', { revision: planCreatedRevision })}
          </div>
        )}
        <form
          onSubmit={(e) => void handleCreatePlanRevision(e)}
          style={{ marginTop: '0.75rem' }}
          noValidate
        >
          <div className="form-grid">
            {!planDef && (
              <div className="form-group">
                <label htmlFor="plan-code-input">{t('admin.fup.planCodeLabel')}</label>
                <input
                  id="plan-code-input"
                  className="mono"
                  value={planCode}
                  onChange={(e) => setPlanCode(e.target.value)}
                />
              </div>
            )}
            <div className="form-group">
              <label htmlFor="plan-name-zh-input">{t('admin.fup.planNameZhLabel')}</label>
              <input
                id="plan-name-zh-input"
                value={planDraft.nameZh}
                onChange={(e) => updatePlan({ nameZh: e.target.value })}
              />
            </div>
            <div className="form-group">
              <label htmlFor="plan-name-en-input">{t('admin.fup.planNameEnLabel')}</label>
              <input
                id="plan-name-en-input"
                value={planDraft.nameEn}
                onChange={(e) => updatePlan({ nameEn: e.target.value })}
              />
            </div>
            <div className="form-group">
              <label htmlFor="plan-device-limit-input">
                {t('admin.fup.planDeviceLimitLabel')}
              </label>
              <input
                id="plan-device-limit-input"
                inputMode="numeric"
                className="mono"
                value={planDraft.deviceLimit}
                onChange={(e) => updatePlan({ deviceLimit: e.target.value })}
              />
            </div>
            <div className="form-group">
              <label htmlFor="plan-price-minor-input">
                {t('admin.fup.planPriceLabel')}
              </label>
              <input
                id="plan-price-minor-input"
                inputMode="numeric"
                className="mono"
                value={planDraft.amountMinor}
                onChange={(e) => updatePlan({ amountMinor: e.target.value })}
              />
            </div>
            <div className="form-group">
              <label htmlFor="plan-currency-input">
                {t('admin.fup.planCurrencyLabel')}
              </label>
              <input
                id="plan-currency-input"
                className="mono"
                value={planDraft.currency}
                onChange={(e) => updatePlan({ currency: e.target.value })}
              />
            </div>
            <div className="form-group">
              <label htmlFor="plan-interval-select">
                {t('admin.fup.planIntervalLabel')}
              </label>
              <select
                id="plan-interval-select"
                value={planDraft.billingInterval}
                onChange={(e) =>
                  updatePlan({
                    billingInterval:
                      e.target.value === 'month' || e.target.value === 'year'
                        ? e.target.value
                        : '',
                  })
                }
              >
                <option value="">{t('admin.fup.planInterval.choose')}</option>
                <option value="month">{t('admin.fup.planInterval.month')}</option>
                <option value="year">{t('admin.fup.planInterval.year')}</option>
              </select>
            </div>
            <div className="form-group">
              <label htmlFor="plan-price-ref-input">
                {t('admin.fup.planPriceRefLabel')}
              </label>
              <input
                id="plan-price-ref-input"
                className="mono"
                aria-describedby="plan-price-ref-hint"
                value={planDraft.providerPriceRef}
                onChange={(e) => updatePlan({ providerPriceRef: e.target.value })}
              />
              <div
                id="plan-price-ref-hint"
                style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
              >
                {t('admin.fup.planPriceRefHint')}
              </div>
            </div>
            <div className="form-group">
              <label htmlFor="plan-reason-input">{t('admin.policies.reasonLabel')}</label>
              <input
                id="plan-reason-input"
                data-testid="plan-reason-input"
                value={planReason}
                onChange={(e) => setPlanReason(e.target.value)}
              />
            </div>
            <fieldset
              className="form-group"
              style={{ gridColumn: '1 / -1' }}
              data-testid="plan-exit-groups"
            >
              <legend>{t('admin.fup.planExitGroupsLabel')}</legend>
              <ApiErrorAlert
                error={groupsQuery.error}
                testId="plan-exit-groups-error"
                onRetry={loadRetry(groupsQuery.error, groupsQuery.refetch)}
              />
              {groupsQuery.isLoading && (
                <div role="status">{t('admin.fup.planGroupsLoading')}</div>
              )}
              {!groupsQuery.isLoading &&
                !groupsQuery.error &&
                groups.length === 0 &&
                unlistedGroupIds.length === 0 && (
                  <div data-testid="plan-no-exit-groups">
                    {t('admin.fup.planNoGroups')}{' '}
                    <Link to="/admin/groups">{t('nav.admin.groups')}</Link>
                  </div>
                )}
              {groups.map((g) => (
                <div key={g.group_id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`plan-exit-group-${g.group_id}`}
                      checked={planDraft.exitGroupIds.includes(g.group_id)}
                      onChange={(e) =>
                        updatePlan({
                          exitGroupIds: toggleExitGroup(
                            planDraft.exitGroupIds,
                            g.group_id,
                            e.target.checked,
                          ),
                        })
                      }
                    />{' '}
                    {g.name} <span className="mono">{g.code}</span>
                  </label>
                </div>
              ))}
              {unlistedGroupIds.map((id) => (
                <div key={id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`plan-exit-group-${id}`}
                      checked
                      onChange={(e) =>
                        updatePlan({
                          exitGroupIds: toggleExitGroup(
                            planDraft.exitGroupIds,
                            id,
                            e.target.checked,
                          ),
                        })
                      }
                    />{' '}
                    <span className="mono">{id}</span> {t('admin.fup.planGroupNotListed')}
                  </label>
                </div>
              ))}
            </fieldset>
          </div>
          {planDraft.rateLimit && (
            <p className="page-subtitle" data-testid="plan-rate-kept">
              {t('admin.fup.planRateKept', {
                down: formatBpsMbps(String(planDraft.rateLimit.down_bps)),
                up: formatBpsMbps(String(planDraft.rateLimit.up_bps)),
              })}
            </p>
          )}
          {planProblems.length > 0 && (
            <div
              className="text-danger"
              role="alert"
              style={{ fontSize: '0.85rem', margin: '0.5rem 0' }}
              data-testid="plan-form-problems"
            >
              {t('admin.fup.planProblemsTitle')}
              <ul style={{ margin: '4px 0 0', paddingLeft: '18px' }}>
                {planProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
          <button
            type="submit"
            className="btn btn-secondary"
            data-testid="create-plan-revision-btn"
          >
            {t('admin.fup.createPlanBtn')}
          </button>
        </form>
      </section>

      <PolicyActivationCard
        definitions={fupQuery.data.items}
        allowedTypes={['fair_use', 'plan']}
      />
    </div>
  );
}
