import React, { useEffect, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiClient, ApiError, type OperationResource } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ConflictDialog } from '../../components/common/ConflictDialog';
import { MemberTierBadge } from '../../components/common/MemberTierBadge';
import { UsageQualityBadges } from '../../components/common/UsageQualityBadges';
import { OperationBanner } from '../../components/common/OperationBanner';
import { LocalTimeHint } from '../../components/common/LocalTimeHint';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useI18n, type TranslationKey } from '../../i18n';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { describeFieldError, type FieldErrorLike } from '../../lib/fieldErrors';
import {
  memberSettingsDraftFrom,
  memberSettingsPatch,
  type MemberSettingsDraft,
} from '../../lib/memberSettings';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatBytesDual } from '../../lib/decimal';
import {
  entitlementBadgeClass,
  entitlementStateLabel,
  grantCanBeWithdrawn,
  grantSourceLabel,
  grantStanding,
  grantStandingBadgeClass,
  grantStandingLabel,
  planName,
  providerLabel,
  providerStatusLabel,
  reconciliationBadgeClass,
  reconciliationLabel,
} from '../../lib/memberWords';
import { toggleExitGroup } from '../../lib/planDraft';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { auditHistoryPath } from '../../lib/auditWords';
import { TableRegion } from '../../components/common/TableRegion';
import { useGrantPlan } from './AdminMembersListPage';
import { useSession } from '../../context/SessionContext';

export function AdminMemberDetailPage(): React.ReactElement {
  const { memberId = '' } = useParams<{ memberId: string }>();
  const { t, locale } = useI18n();
  const { session } = useSession();
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const queryClient = useQueryClient();

  // Both reasons go into the audit log, so they start empty for the operator.
  const [suspendReason, setSuspendReason] = useState('');
  const [suspendReasonMissing, setSuspendReasonMissing] = useState(false);
  const [grantValidUntil, setGrantValidUntil] = useState(() =>
    new Date(Date.now() + 14 * 86400_000).toISOString().replace(/\.\d{3}Z$/, 'Z'),
  );
  const [grantReason, setGrantReason] = useState('');
  const [grantReasonMissing, setGrantReasonMissing] = useState(false);

  // Withdrawing a grant is written to the audit log with the operator's reason.
  const [withdrawGrantId, setWithdrawGrantId] = useState<string | null>(null);
  const [withdrawReason, setWithdrawReason] = useState('');
  const [withdrawReasonMissing, setWithdrawReasonMissing] = useState(false);
  const [withdrawError, setWithdrawError] = useState<unknown>(null);

  const [settings, setSettings] = useState<MemberSettingsDraft>({
    displayName: '',
    groupIds: [],
    notes: '',
  });
  const [settingsProblems, setSettingsProblems] = useState<FieldErrorLike[]>([]);
  const [settingsUnchanged, setSettingsUnchanged] = useState(false);
  const [settingsSaved, setSettingsSaved] = useState(false);

  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const [error, setError] = useState<unknown>(null);

  const memberQuery = useQuery({
    queryKey: ['admin', 'member', memberId],
    queryFn: () => apiClient.getMember(memberId),
    enabled: Boolean(memberId),
  });

  const m = memberQuery.data?.data;
  const plan = useGrantPlan(m);
  const etag = memberQuery.data?.etag ?? undefined;

  // The group choices come from the operator's own group list.
  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((cursor) => apiClient.listAdminGroups(pageQuery(cursor))),
  });

  // An exact code lookup is independent of the list's cursor, including
  // when control has repeated a cursor and continuing would loop.
  const incomplete = listCutShort(groupsQuery.data);
  const [groupCode, setGroupCode] = useState('');
  const [lookupCode, setLookupCode] = useState('');
  const lookup = useQuery({
    queryKey: ['admin', 'groups', 'code', lookupCode],
    queryFn: () => apiClient.listAdminGroups({ code: lookupCode }),
    enabled: incomplete && !!lookupCode,
  });
  const findGroup = () => {
    const code = groupCode.trim();
    if (!code || lookup.isFetching) return;
    if (code === lookupCode) void lookup.refetch();
    else setLookupCode(code);
  };

  useEffect(() => {
    if (m) {
      setSettings(memberSettingsDraftFrom(m));
    }
  }, [m]);

  if (memberQuery.error) {
    return (
      <div data-testid="admin-member-detail-page">
        <PageLoadFailed
          title={t('pageTitle.adminMember')}
          error={memberQuery.error}
          testId="member-detail-error"
          onRetry={loadRetry(memberQuery.error, memberQuery.refetch)}
        />
      </div>
    );
  }

  if (memberQuery.isLoading || !m) {
    return (
      <div className="card" role="status">
        {t('admin.memberDetail.loading')}
      </div>
    );
  }

  const handleSuspend = async () => {
    setError(null);
    const reason = suspendReason.trim();
    setSuspendReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    try {
      const res = await apiClient.suspendMember(m.member_id, reason, etag);
      // The next step, a resume, is written to the audit log with its own reason.
      setSuspendReason('');
      if ('operation_id' in res.data) {
        setActiveOp(res.data);
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) setConflictError(err);
      else setError(err);
    }
  };

  const handleResume = async () => {
    setError(null);
    const reason = suspendReason.trim();
    setSuspendReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    try {
      const res = await apiClient.resumeMember(m.member_id, reason, etag);
      setSuspendReason('');
      if ('operation_id' in res.data) {
        setActiveOp(res.data);
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) setConflictError(err);
      else setError(err);
    }
  };

  const groups = [...(groupsQuery.data?.items ?? [])];
  const found = lookup.data?.items.find((g) => g.code === lookupCode);
  if (incomplete && found && !groups.some((g) => g.group_id === found.group_id)) {
    groups.push(found);
  }
  const listedGroupIds = new Set(groups.map((g) => g.group_id));
  // A saved or chosen group missing from the list still shows, so unticking
  // it can be undone. Until the list arrives, every group would look unlisted.
  const unlistedGroupIds = groupsQuery.data
    ? [...new Set([...m.member_group_ids, ...settings.groupIds])].filter(
        (id) => !listedGroupIds.has(id),
      )
    : [];
  const toggleGroup = (groupId: string, checked: boolean) => {
    setSettings((prev) => ({
      ...prev,
      groupIds: toggleExitGroup(prev.groupIds, groupId, checked),
    }));
  };

  // Sends only what the operator changed: a change to the groups recomputes
  // the member's entitlement, so a note alone must not send them.
  const handleSavePatch = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSettingsSaved(false);
    const { patch, problems } = memberSettingsPatch(settings, m);
    setSettingsProblems(problems);
    const unchanged = problems.length === 0 && Object.keys(patch).length === 0;
    setSettingsUnchanged(unchanged);
    if (problems.length > 0 || unchanged) {
      return;
    }
    try {
      const res = await apiClient.updateMember(
        m.member_id,
        patch,
        etag,
        // The key follows the version and what is sent, so a retry after no
        // answer replays the same request and a different change is a new one.
        `patch-member:${m.member_id}:${etag ?? m.resource_version}:${JSON.stringify(patch)}`,
      );
      if ('operation_id' in res.data) {
        setActiveOp(res.data);
      } else {
        setSettingsSaved(true);
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) setConflictError(err);
      else setError(err);
    }
  };

  const handleCreateGrant = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setGrantReasonMissing(grantReason.trim() === '');
    if (grantReason.trim() === '' || plan.missing) {
      return;
    }
    try {
      const op = await apiClient.createMemberGrant(m.member_id, {
        source: 'admin_grant',
        ...plan.body,
        valid_until: grantValidUntil.trim(),
        reason: grantReason.trim(),
      });
      setActiveOp(op);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
    } catch (err) {
      setError(err);
    }
  };

  const startWithdraw = (grantId: string) => {
    setWithdrawGrantId(grantId);
    setWithdrawReason('');
    setWithdrawReasonMissing(false);
    setWithdrawError(null);
  };

  const handleWithdrawGrant = async (e: React.FormEvent) => {
    e.preventDefault();
    if (withdrawGrantId === null) {
      return;
    }
    setWithdrawError(null);
    const reason = withdrawReason.trim();
    setWithdrawReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    try {
      const op = await apiClient.revokeMemberGrant(m.member_id, withdrawGrantId, reason);
      setActiveOp(op);
      setWithdrawGrantId(null);
      setWithdrawReason('');
    } catch (err) {
      setWithdrawError(err);
    }
    // A refusal can mean the list is out of date, so it is read again either way.
    await queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
  };

  // Control refuses settings, suspension and new grants for a closed account.
  const closed = m.account_status === 'closed';
  const suspension = m.suspension;

  const nowMs = Date.now();
  const withdrawTarget =
    m.grants.find(
      (g) => g.grant_id === withdrawGrantId && grantCanBeWithdrawn(g, nowMs),
    ) ?? null;

  return (
    <div data-testid="admin-member-detail-page">
      <div
        style={{
          marginBottom: '0.75rem',
          display: 'flex',
          justifyContent: 'space-between',
          flexWrap: 'wrap',
          gap: '0.5rem',
        }}
      >
        <Link to="/admin/members">{t('admin.memberDetail.back')}</Link>
        <Link
          to={auditHistoryPath('member', m.member_id)}
          data-testid="member-detail-history-link"
        >
          {t('admin.memberDetail.history')} →
        </Link>
      </div>

      <div className="page-header">
        <div>
          <h1>
            {t('admin.memberDetail.title', { name: m.display_name ?? m.member_id })}
          </h1>
          <p className="page-subtitle mono">
            {m.member_id} · {m.email ?? t('admin.members.noEmail')} ·{' '}
            {t('common.version', { version: etag ?? `"${m.resource_version}"` })}
          </p>
        </div>
        <span
          className={`badge ${entitlementBadgeClass(m.entitlement.state)}`}
          data-testid="member-detail-entitlement-badge"
          data-state={m.entitlement.state}
        >
          {inWords(entitlementStateLabel(m.entitlement.state), m.entitlement.state)}
        </span>
      </div>

      <ConflictDialog
        error={conflictError}
        onReload={() => {
          setConflictError(null);
          void queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
        }}
      />

      <OperationBanner
        operation={activeOp}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'member', memberId] });
        }}
      />

      <ApiErrorAlert error={error} testId="member-detail-error" />

      {closed && (
        <div className="alert alert-warning" data-testid="member-closed-banner">
          {m.closed_at
            ? t('admin.memberDetail.closed', {
                time: formatLocaleWithUtc(m.closed_at, locale),
              })
            : t('admin.memberDetail.closedNoTime')}
        </div>
      )}

      {/* Access and service dates (§9.2, §15.2) */}
      <section className="card">
        <h2>{t('admin.memberDetail.entitlementBox')}</h2>
        <div className="form-grid" style={{ marginTop: '0.75rem' }}>
          <div data-testid="member-plan">
            {t('admin.memberDetail.plan', {
              plan: planName(m.entitlement.plan, locale) ?? t('admin.members.noPlan'),
            })}
          </div>
          <div data-testid="member-paid-through">
            {t('admin.memberDetail.paidThrough', {
              time: m.entitlement.paid_through
                ? formatLocaleWithUtc(m.entitlement.paid_through, locale)
                : t('common.none'),
            })}
          </div>
          <div data-testid="member-effective-service-end">
            {t('admin.memberDetail.effectiveEnd', {
              time: m.entitlement.effective_service_end
                ? formatLocaleWithUtc(m.entitlement.effective_service_end, locale)
                : t('common.none'),
            })}
          </div>
          {m.entitlement.grace_until !== null && (
            <div data-testid="member-grace-until">
              {t('admin.memberDetail.graceUntil', {
                time: formatLocaleWithUtc(m.entitlement.grace_until, locale),
              })}
            </div>
          )}
          {m.entitlement.cancel_at_period_end && (
            <div data-testid="member-cancels-at-period-end">
              {t('admin.memberDetail.cancelsAtPeriodEnd')}
            </div>
          )}
          <div data-testid="member-entitlement-computed-at">
            {t('admin.memberDetail.entitlementComputedAt', {
              time: formatLocaleWithUtc(m.entitlement.computed_at, locale),
            })}
          </div>
        </div>
      </section>

      <section className="card" data-testid="member-subscription-section">
        <h2>{t('admin.memberDetail.subscriptionSection')}</h2>
        {m.subscription === null ? (
          <p style={{ marginTop: '0.75rem' }} data-testid="member-no-subscription">
            {t('admin.memberDetail.noSubscription')}
          </p>
        ) : (
          <div className="form-grid" style={{ marginTop: '0.75rem' }}>
            <div data-testid="member-subscription-provider">
              {t('admin.memberDetail.subscriptionProvider', {
                provider: inWords(
                  providerLabel(m.subscription.provider),
                  m.subscription.provider,
                ),
              })}
            </div>
            <div data-testid="member-subscription-status">
              {t('admin.memberDetail.subscriptionStatus', {
                status: inWords(
                  providerStatusLabel(m.subscription.provider_status),
                  m.subscription.provider_status,
                ),
              })}
            </div>
            <div>
              {t('admin.memberDetail.reconciliationLabel')}{' '}
              <span
                className={`badge ${reconciliationBadgeClass(m.subscription.reconciliation_status)}`}
                data-testid="member-reconciliation-status"
                data-status={m.subscription.reconciliation_status}
              >
                {inWords(
                  reconciliationLabel(m.subscription.reconciliation_status),
                  m.subscription.reconciliation_status,
                )}
              </span>
            </div>
            <div data-testid="member-reconciled-at">
              {t('admin.memberDetail.reconciledAt', {
                time: m.subscription.last_reconciled_at
                  ? formatLocaleWithUtc(m.subscription.last_reconciled_at, locale)
                  : t('common.never'),
              })}
            </div>
          </div>
        )}
      </section>

      <section className="card" data-testid="member-usage-section">
        <h2>{t('admin.memberDetail.usageSection')}</h2>
        <div className="form-grid" style={{ marginTop: '0.75rem' }}>
          <div data-testid="member-usage-total">
            {t('admin.memberDetail.usageTotal', {
              amount: formatBytesDual(m.usage.total_bytes),
            })}
          </div>
          <div data-testid="member-usage-counted-to">
            {m.usage.aggregate_as_of
              ? t('admin.memberDetail.usageCountedTo', {
                  time: formatLocaleWithUtc(m.usage.aggregate_as_of, locale),
                })
              : t('admin.memberDetail.usageNotCountedYet')}
          </div>
          <div>
            {t('admin.memberDetail.usageQualityLabel')}{' '}
            <UsageQualityBadges
              quality={m.usage.quality}
              testId="member-usage-quality"
              showComplete
            />
          </div>
          <div>
            {t('admin.members.col.fupTier')}{' '}
            <MemberTierBadge
              index={m.usage.fair_use_tier_index}
              testId="member-detail-tier"
            />
          </div>
        </div>
      </section>

      {/* Admin Suspend / Resume */}
      <section className="card" data-testid="member-suspension-section">
        <h2>{t('admin.memberDetail.suspendSection')}</h2>
        <div
          style={{ marginTop: '0.75rem' }}
          data-testid="member-suspension-state"
          data-suspended={String(suspension.suspended)}
        >
          {suspension.suspended ? (
            <>
              <div data-testid="member-suspension-since">
                {suspension.suspended_at
                  ? t('admin.memberDetail.suspension.on', {
                      time: formatLocaleWithUtc(suspension.suspended_at, locale),
                    })
                  : t('admin.memberDetail.suspension.onNoTime')}
              </div>
              {suspension.suspended_by !== null && (
                <div data-testid="member-suspension-by">
                  {suspension.suspended_by === session?.admin_id
                    ? t('admin.memberDetail.suspension.byYou')
                    : t('admin.memberDetail.suspension.byAdmin', {
                        admin: suspension.suspended_by,
                      })}
                </div>
              )}
              <div data-testid="member-suspension-reason">
                {suspension.reason?.trim()
                  ? t('admin.memberDetail.suspension.reason', {
                      reason: suspension.reason,
                    })
                  : t('admin.memberDetail.suspension.noReason')}
              </div>
            </>
          ) : (
            <div data-testid="member-suspension-off">
              {t('admin.memberDetail.suspension.off')}
            </div>
          )}
        </div>
        {closed ? (
          <p style={{ marginTop: '0.75rem' }} data-testid="member-suspension-closed">
            {t('admin.memberDetail.suspension.closed')}
          </p>
        ) : (
          <>
            {/* The same words as the member list's row dialog: what the step
                stops or gives back, before the operator gives a reason. */}
            <p style={{ marginTop: '0.75rem' }} data-testid="member-suspension-explain">
              {t(
                suspension.suspended
                  ? 'admin.members.rowAction.resumeExplain'
                  : 'admin.members.rowAction.suspendExplain',
              )}
            </p>
            <div className="form-group" style={{ marginTop: '0.75rem' }}>
              <label htmlFor="suspend-reason-input">
                {t('admin.memberDetail.suspendReasonLabel')}
              </label>
              <input
                id="suspend-reason-input"
                data-testid="suspend-reason-input"
                value={suspendReason}
                aria-required="true"
                aria-invalid={suspendReasonMissing}
                onChange={(e) => setSuspendReason(e.target.value)}
              />
              <ReasonRequired
                show={suspendReasonMissing}
                testId="suspend-reason-required"
              />
            </div>
            <div style={{ display: 'flex', gap: '0.75rem' }}>
              {suspension.suspended ? (
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="resume-member-btn"
                  onClick={() => void handleResume()}
                >
                  {t('admin.memberDetail.resumeBtn')}
                </button>
              ) : (
                <button
                  type="button"
                  className="btn btn-danger"
                  data-testid="suspend-member-btn"
                  onClick={() => void handleSuspend()}
                >
                  {t('admin.memberDetail.suspendBtn')}
                </button>
              )}
            </div>
          </>
        )}
      </section>

      {/* Member Profile, Groups & Notes Patch */}
      <section className="card">
        <h2>{t('admin.memberDetail.patchSection')}</h2>
        <div
          style={{ fontSize: '0.8rem', marginTop: '0.35rem' }}
          data-testid="member-authorized-devices"
        >
          {m.entitlement.device_limit === null
            ? t('admin.memberDetail.authorizedDevicesCount', {
                count: m.authorized_device_count,
              })
            : t('admin.memberDetail.authorizedDevices', {
                count: m.authorized_device_count,
                limit: m.entitlement.device_limit,
              })}
        </div>
        <form onSubmit={(e) => void handleSavePatch(e)} style={{ marginTop: '0.75rem' }}>
          <fieldset
            disabled={closed}
            data-testid="member-settings-fields"
            style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}
          >
            <div className="form-grid">
              <div className="form-group">
                <label htmlFor="member-display-name-input">
                  {t('admin.memberDetail.displayNameLabel')}
                </label>
                <input
                  id="member-display-name-input"
                  data-testid="member-display-name-input"
                  value={settings.displayName}
                  onChange={(e) =>
                    setSettings((prev) => ({ ...prev, displayName: e.target.value }))
                  }
                />
              </div>
              <div className="form-group">
                <label htmlFor="member-notes-input">
                  {t('admin.memberDetail.notesLabel')}
                </label>
                <input
                  id="member-notes-input"
                  data-testid="member-notes-input"
                  aria-describedby="member-notes-hint"
                  value={settings.notes}
                  onChange={(e) =>
                    setSettings((prev) => ({ ...prev, notes: e.target.value }))
                  }
                />
                <div
                  id="member-notes-hint"
                  style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                >
                  {t('admin.memberDetail.notesHint')}
                </div>
              </div>
              <fieldset
                className="form-group"
                style={{ gridColumn: '1 / -1' }}
                data-testid="member-groups"
              >
                <legend>{t('admin.memberDetail.groupsLabel')}</legend>
                <ApiErrorAlert
                  error={groupsQuery.error}
                  testId="member-groups-error"
                  onRetry={loadRetry(groupsQuery.error, groupsQuery.refetch)}
                />
                {groupsQuery.isLoading && (
                  <div role="status">{t('admin.memberDetail.groupsLoading')}</div>
                )}
                {incomplete && (
                  <>
                    <p>{t('admin.memberDetail.groupsIncomplete')}</p>
                    <label htmlFor="member-group-code">
                      {t('admin.memberDetail.groupCode')}
                    </label>
                    <input
                      id="member-group-code"
                      data-testid="member-group-code"
                      value={groupCode}
                      onKeyDown={(event) => {
                        if (event.key !== 'Enter' || event.nativeEvent.isComposing)
                          return;
                        event.preventDefault();
                        findGroup();
                      }}
                      onChange={(e) => {
                        setGroupCode(e.target.value);
                        setLookupCode('');
                      }}
                    />
                    <button
                      type="button"
                      className="btn btn-secondary"
                      data-testid="member-group-lookup"
                      disabled={!groupCode.trim() || lookup.isFetching}
                      onClick={findGroup}
                    >
                      {t('admin.memberDetail.findGroup')}
                    </button>
                    <ApiErrorAlert
                      error={lookup.error}
                      onRetry={loadRetry(lookup.error, lookup.refetch)}
                    />
                    {lookup.isSuccess &&
                      !lookup.isFetching &&
                      !found &&
                      !listCutShort(lookup.data) && (
                        <p role="status">{t('admin.memberDetail.groupNotFound')}</p>
                      )}
                  </>
                )}
                {!incomplete &&
                  !groupsQuery.isLoading &&
                  !groupsQuery.error &&
                  groups.length === 0 &&
                  unlistedGroupIds.length === 0 && (
                    <div data-testid="member-no-groups">
                      {t('admin.memberDetail.noGroups')}{' '}
                      <Link to="/admin/groups">{t('nav.admin.groups')}</Link>
                    </div>
                  )}
                {groups.map((g) => (
                  <div key={g.group_id}>
                    <label>
                      <input
                        type="checkbox"
                        data-testid={`member-group-${g.group_id}`}
                        checked={settings.groupIds.includes(g.group_id)}
                        onChange={(e) => toggleGroup(g.group_id, e.target.checked)}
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
                        data-testid={`member-group-${id}`}
                        checked={settings.groupIds.includes(id)}
                        onChange={(e) => toggleGroup(id, e.target.checked)}
                      />{' '}
                      <span className="mono">{id}</span>{' '}
                      {t('admin.fup.planGroupNotListed')}
                    </label>
                  </div>
                ))}
              </fieldset>
            </div>
            {settingsProblems.length > 0 && (
              <div
                className="alert alert-danger"
                role="alert"
                data-testid="member-settings-problems"
              >
                <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
                  {settingsProblems.map((fe) => (
                    <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                  ))}
                </ul>
              </div>
            )}
            {settingsUnchanged && (
              <div role="status" data-testid="member-settings-unchanged">
                {t('admin.memberDetail.settingsUnchanged')}
              </div>
            )}
            {settingsSaved && (
              <div role="status" data-testid="member-settings-saved">
                {t('admin.memberDetail.settingsSaved')}
              </div>
            )}
            <button
              type="submit"
              className="btn btn-primary"
              data-testid="save-member-patch-btn"
            >
              {t('admin.memberDetail.savePatchBtn')}
            </button>
          </fieldset>
        </form>
      </section>

      {/* Access for a limited time: a finite grant (§9.2) */}
      <section className="card" data-testid="member-grant-section">
        <h2>{t('admin.memberDetail.grantSection')}</h2>
        {!closed && (
          <p style={{ marginTop: '0.75rem' }} data-testid="member-grant-explain">
            {t('admin.memberDetail.grantExplain')}
          </p>
        )}
        {closed ? (
          <p style={{ marginTop: '0.75rem' }} data-testid="grant-closed">
            {t('admin.memberDetail.grantClosed')}
          </p>
        ) : (
          <form
            onSubmit={(e) => void handleCreateGrant(e)}
            style={{ marginTop: '0.75rem' }}
          >
            <div className="form-grid">
              {plan.field}
              <div className="form-group">
                <label htmlFor="grant-valid-until">
                  {t('admin.memberDetail.grantValidUntil')}
                </label>
                <input
                  id="grant-valid-until"
                  className="mono"
                  aria-describedby="grant-valid-until-local"
                  value={grantValidUntil}
                  onChange={(e) => setGrantValidUntil(e.target.value)}
                />
                <LocalTimeHint value={grantValidUntil} id="grant-valid-until-local" />
              </div>
              <div className="form-group">
                <label htmlFor="grant-reason">
                  {t('admin.memberDetail.grantReason')}
                </label>
                <input
                  id="grant-reason"
                  data-testid="grant-reason"
                  value={grantReason}
                  aria-required="true"
                  aria-invalid={grantReasonMissing}
                  onChange={(e) => setGrantReason(e.target.value)}
                />
                <ReasonRequired
                  show={grantReasonMissing}
                  testId="grant-reason-required"
                />
              </div>
            </div>
            <button
              type="submit"
              className="btn btn-primary"
              data-testid="create-grant-btn"
              disabled={plan.missing}
            >
              {t('admin.memberDetail.grantSubmitBtn')}
            </button>
          </form>
        )}
      </section>

      {/* Member Devices */}
      <section className="card">
        <h2>{t('admin.memberDetail.devicesSection')}</h2>
        <div className="btn-row">
          <Link
            to={`/admin/devices?member_id=${encodeURIComponent(m.member_id)}`}
            data-testid="member-detail-view-devices-link"
          >
            {t('admin.memberDetail.viewMemberDevicesLink')}
          </Link>
          <Link
            to={`/admin/devices?member_id=${encodeURIComponent(m.member_id)}&traffic_only=true`}
            data-testid="member-detail-traffic-link"
          >
            {t('admin.memberDetail.checkExitTraffic')}
          </Link>
          <Link
            to="/admin/devices?authorization_unconfirmed=true"
            data-testid="member-detail-view-unconfirmed-devices-link"
          >
            {t('admin.memberDetail.viewUnconfirmedDevicesLink')}
          </Link>
        </div>
      </section>

      {/* Member Entitlement Grants */}
      <section className="card" data-testid="admin-grants-section">
        <h2>{t('admin.memberDetail.grants.title')}</h2>
        <ApiErrorAlert error={withdrawError} testId="grant-withdraw-error" />
        {m.grants.length === 0 ? (
          <div data-testid="admin-grants-none" style={{ marginTop: '0.75rem' }}>
            {t('admin.memberDetail.grants.none')}
          </div>
        ) : (
          <TableRegion
            label={t('admin.memberDetail.grants.title')}
            style={{ marginTop: '0.75rem' }}
          >
            <thead>
              <tr>
                <th>{t('admin.memberDetail.grants.col.id')}</th>
                <th>{t('admin.memberDetail.grants.col.source')}</th>
                <th>{t('admin.memberDetail.grants.col.reason')}</th>
                <th>{t('admin.memberDetail.grants.col.window')}</th>
                <th>{t('admin.memberDetail.grants.col.standing')}</th>
                <th>{t('admin.memberDetail.grants.col.action')}</th>
              </tr>
            </thead>
            <tbody>
              {m.grants.map((grant) => {
                const standing = grantStanding(grant, nowMs);
                return (
                  <tr
                    key={grant.grant_id}
                    data-testid={`admin-grant-row-${grant.grant_id}`}
                  >
                    <td
                      className="mono"
                      style={{ fontSize: '0.75rem' }}
                      id={`admin-grant-id-${grant.grant_id}`}
                    >
                      {grant.grant_id}
                    </td>
                    <td>
                      <span
                        className="badge badge-info"
                        data-testid={`admin-grant-source-${grant.grant_id}`}
                        data-source={grant.source}
                      >
                        {inWords(grantSourceLabel(grant.source), grant.source)}
                      </span>
                    </td>
                    <td>{grant.reason}</td>
                    <td
                      style={{ fontSize: '0.75rem' }}
                      data-testid={`admin-grant-window-${grant.grant_id}`}
                    >
                      {formatLocaleWithUtc(grant.valid_from, locale)} →{' '}
                      {formatLocaleWithUtc(grant.valid_until, locale)}
                    </td>
                    <td
                      data-testid={`admin-grant-standing-${grant.grant_id}`}
                      data-standing={standing}
                    >
                      <span className={`badge ${grantStandingBadgeClass(standing)}`}>
                        {t(grantStandingLabel(standing))}
                      </span>
                      {grant.revoked_at !== null && (
                        <div style={{ fontSize: '0.75rem' }}>
                          {t('admin.memberDetail.grants.withdrawnAt', {
                            time: formatLocaleWithUtc(grant.revoked_at, locale),
                          })}
                        </div>
                      )}
                    </td>
                    <td>
                      <div
                        style={{
                          display: 'flex',
                          flexWrap: 'wrap',
                          gap: '0.5rem',
                          alignItems: 'center',
                        }}
                      >
                        {/* Control records a grant and its withdrawal under the
                            grant itself, so its history is not in the member's. */}
                        <Link
                          to={auditHistoryPath('entitlement_grant', grant.grant_id)}
                          data-testid={`admin-grant-history-${grant.grant_id}`}
                          aria-describedby={`admin-grant-id-${grant.grant_id}`}
                        >
                          {t('admin.memberDetail.grants.history')}
                        </Link>
                        {grantCanBeWithdrawn(grant, nowMs) && (
                          <button
                            type="button"
                            className="btn btn-secondary"
                            data-testid={`admin-grant-withdraw-${grant.grant_id}`}
                            onClick={() => startWithdraw(grant.grant_id)}
                          >
                            {t('admin.memberDetail.grants.withdrawBtn')}
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </TableRegion>
        )}
        {withdrawTarget && (
          <form
            onSubmit={(e) => void handleWithdrawGrant(e)}
            style={{ marginTop: '1rem' }}
            aria-labelledby="grant-withdraw-title"
            data-testid="grant-withdraw-panel"
          >
            <h3 id="grant-withdraw-title">
              {t('admin.memberDetail.grants.withdrawTitle')}
            </h3>
            <p data-testid="grant-withdraw-explain">
              {t('admin.memberDetail.grants.withdrawExplain', {
                source: inWords(
                  grantSourceLabel(withdrawTarget.source),
                  withdrawTarget.source,
                ),
                end: formatLocaleWithUtc(withdrawTarget.valid_until, locale),
              })}
            </p>
            <div className="form-group">
              <label htmlFor="grant-withdraw-reason">
                {t('admin.memberDetail.grants.withdrawReason')}
              </label>
              <input
                id="grant-withdraw-reason"
                data-testid="grant-withdraw-reason"
                value={withdrawReason}
                aria-required="true"
                aria-invalid={withdrawReasonMissing}
                onChange={(e) => setWithdrawReason(e.target.value)}
              />
              <ReasonRequired
                show={withdrawReasonMissing}
                testId="grant-withdraw-reason-required"
              />
            </div>
            <div style={{ display: 'flex', gap: '0.75rem' }}>
              <button
                type="submit"
                className="btn btn-danger"
                data-testid="grant-withdraw-confirm"
              >
                {t('admin.memberDetail.grants.withdrawConfirm')}
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="grant-withdraw-cancel"
                onClick={() => setWithdrawGrantId(null)}
              >
                {t('admin.memberDetail.grants.withdrawCancel')}
              </button>
            </div>
          </form>
        )}
      </section>
    </div>
  );
}
