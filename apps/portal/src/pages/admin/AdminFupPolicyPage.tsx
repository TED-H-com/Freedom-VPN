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
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useSession } from '../../context/SessionContext';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatBpsMbps, formatBytesDual } from '../../lib/decimal';
import {
  describeFieldError,
  fupLocation,
  type FieldErrorLike,
} from '../../lib/fieldErrors';
import { validateFupPolicyDraft, type FupValidationError } from '../../lib/fup';
import {
  planDraftFrom,
  planDraftProblems,
  planPayloadFrom,
  toggleExitGroup,
  type PlanDraft,
} from '../../lib/planDraft';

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

const DEFAULT_FALLBACK_TIERS: FupTierDraftViewModel[] = [
  {
    tier_index: 0,
    name_zh: '標準速率',
    name_en: 'Normal Speed',
    threshold_bytes: '0',
    down_bps: '300000000',
    up_bps: '300000000',
    priority: 1,
  },
  {
    tier_index: 1,
    name_zh: '公平使用調整級距 1',
    name_en: 'Fair Use Adjusted Tier 1',
    threshold_bytes: '1000000000000',
    down_bps: '25000000',
    up_bps: '10000000',
    priority: 3,
  },
];

export function AdminFupPolicyPage(): React.ReactElement {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const { session } = useSession();
  const adminId = session?.admin_id ?? null;

  const fupQuery = useQuery({
    queryKey: ['admin', 'policies'],
    queryFn: () => apiClient.listPolicies(),
  });

  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => apiClient.listAdminGroups({ limit: 100 }),
  });

  const [mode, setMode] = useState<PolicyMode>('shadow');
  const [effectiveAt, setEffectiveAt] = useState('2026-11-01T00:00:00Z');
  const [minimumRateBps, setMinimumRateBps] = useState('5000000');
  // Reasons go into the audit log, so they start empty for the operator.
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  const [tiers, setTiers] = useState<FupTierDraftViewModel[]>(DEFAULT_FALLBACK_TIERS);
  const [overrides, setOverrides] = useState<FairUseOverride[]>([]);

  const [newOverrideMemberId, setNewOverrideMemberId] = useState('');
  const [newOverrideDownBps, setNewOverrideDownBps] = useState('100000000');
  const [newOverrideUpBps, setNewOverrideUpBps] = useState('100000000');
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
        <ApiErrorAlert error={fupQuery.error} testId="admin-fup-error" />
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
      {
        tier_index: prev.length,
        name_zh: '新公平使用級距',
        name_en: 'New Fair Use Tier',
        threshold_bytes: '2500000000000',
        down_bps: '10000000',
        up_bps: '5000000',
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
    if (!newOverrideMemberId.trim()) return;
    // Record who added the override and why; never invent either.
    const overrideReason = newOverrideReason.trim();
    setOverrideNeedsAdmin(!adminId);
    setOverrideReasonMissing(overrideReason === '');
    if (!adminId || overrideReason === '') {
      return;
    }
    const actorId = adminId;
    setOverrides((prev) => [
      ...prev.filter((o) => o.member_id !== newOverrideMemberId.trim()),
      {
        member_id: newOverrideMemberId.trim(),
        down_bps: Number.parseInt(newOverrideDownBps, 10) || 100000000,
        up_bps: Number.parseInt(newOverrideUpBps, 10) || 100000000,
        priority: 1,
        valid_until: newOverrideValidUntil.trim(),
        reason: overrideReason,
        actor_id: actorId,
      },
    ]);
    setNewOverrideMemberId('');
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
    if (!validation.valid || revisionReason === '') {
      return;
    }

    setValidationPassed(true);

    try {
      const createPayload: PolicyRevisionCreate = fupDef
        ? buildFairUseRevisionCreate(fupDef, {
            mode,
            effective_at: effectiveAt,
            minimum_rate_bps: minimumRateBps,
            tiers,
            reason: revisionReason,
          })
        : {
            code: 'standard-fup',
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
              overrides,
            },
          };
      if (createPayload.type === 'fair_use') {
        createPayload.payload.overrides = overrides;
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
          <h1>{t('admin.fup.title')}</h1>
          <p className="page-subtitle mono">
            {t('admin.fup.activeRevision', {
              revision: String(fupVm?.revision ?? '0'),
              generation: String(fupVm?.generation ?? '0'),
            })}
          </p>
        </div>
      </div>

      {/* Mandatory TEST ONLY notice (AGENTS.md §1) */}
      <div className="alert alert-warning" role="note" data-testid="fup-test-only-banner">
        {t('admin.fup.testOnlyBanner')}
      </div>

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
              className="mono"
              value={effectiveAt}
              onChange={(e) => setEffectiveAt(e.target.value)}
            />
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

        <div className="table-wrapper">
          <table className="data-table" data-testid="fup-tiers-table">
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
                      onChange={(e) =>
                        updateTier(idx, { threshold_bytes: e.target.value })
                      }
                    />
                    <div style={{ fontSize: '0.7rem', color: 'var(--color-text-muted)' }}>
                      {(() => {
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
            </tbody>
          </table>
        </div>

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
                className="mono"
                value={newOverrideDownBps}
                onChange={(e) => setNewOverrideDownBps(e.target.value)}
              />
            </div>
            <div className="form-group" style={{ marginBottom: 0 }}>
              <label htmlFor="fup-override-up">{t('admin.fup.col.up')}</label>
              <input
                id="fup-override-up"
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
                value={newOverrideValidUntil}
                onChange={(e) => setNewOverrideValidUntil(e.target.value)}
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

          {overrides.length > 0 && (
            <div className="table-wrapper" style={{ marginTop: '0.75rem' }}>
              <table className="data-table" data-testid="fup-overrides-table">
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
                  {overrides.map((ov) => (
                    <tr
                      key={ov.member_id}
                      data-testid={`fup-override-row-${ov.member_id}`}
                    >
                      <td className="mono">{ov.member_id}</td>
                      <td className="mono">
                        {ov.down_bps} / {ov.up_bps}
                      </td>
                      <td className="mono">{ov.valid_until}</td>
                      <td>{ov.reason}</td>
                      <td>
                        <button
                          type="button"
                          className="btn btn-danger"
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
                  ))}
                </tbody>
              </table>
            </div>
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
              <ApiErrorAlert error={groupsQuery.error} testId="plan-exit-groups-error" />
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
