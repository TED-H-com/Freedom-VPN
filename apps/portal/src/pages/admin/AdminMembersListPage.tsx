import React, { useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  apiClient,
  createUuidV4,
  ApiError,
  type MemberSummary,
  type OperationResource,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ConflictDialog } from '../../components/common/ConflictDialog';
import { LocalTimeHint } from '../../components/common/LocalTimeHint';
import { MemberTierBadge } from '../../components/common/MemberTierBadge';
import { ModalDialog } from '../../components/common/ModalDialog';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PageNumber } from '../../components/common/PageNumber';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { UsageQualityBadges } from '../../components/common/UsageQualityBadges';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { formatBytesDual } from '../../lib/decimal';
import {
  ENTITLEMENT_STATES,
  entitlementBadgeClass,
  entitlementStateFilter,
  entitlementStateLabel,
  planName,
} from '../../lib/memberWords';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

// What a row offers: suspending a member who is not suspended, or resuming
// one who is, and access for a limited time, in the member page's own words.
// A closed account offers none of them, as on its member page.
interface RowAction {
  kind: 'suspend' | 'resume' | 'grant';
  button: TranslationKey;
  title: TranslationKey;
  explain: TranslationKey;
  confirm: TranslationKey;
  reasonLabel: TranslationKey;
}

const SUSPEND: RowAction = {
  kind: 'suspend',
  button: 'admin.members.rowAction.suspendBtn',
  title: 'admin.members.rowAction.suspendTitle',
  explain: 'admin.members.rowAction.suspendExplain',
  confirm: 'admin.memberDetail.suspendBtn',
  reasonLabel: 'admin.memberDetail.suspendReasonLabel',
};

const RESUME: RowAction = {
  kind: 'resume',
  button: 'admin.members.rowAction.resumeBtn',
  title: 'admin.members.rowAction.resumeTitle',
  explain: 'admin.members.rowAction.resumeExplain',
  confirm: 'admin.memberDetail.resumeBtn',
  reasonLabel: 'admin.memberDetail.suspendReasonLabel',
};

// A grant is offered whether or not the member is suspended, as on the member
// page; the dialog says when a suspension keeps it from giving access.
const GRANT: RowAction = {
  kind: 'grant',
  button: 'admin.members.rowAction.grantBtn',
  title: 'admin.members.rowAction.grantTitle',
  explain: 'admin.memberDetail.grantExplain',
  confirm: 'admin.memberDetail.grantSubmitBtn',
  reasonLabel: 'admin.memberDetail.grantReason',
};

function rowActionsFor(member: MemberSummary): RowAction[] {
  if (member.account_status === 'closed') {
    return [];
  }
  return [member.entitlement.admin_suspended ? RESUME : SUSPEND, GRANT];
}

// The end the member page starts from: 14 days ahead, in UTC to the second.
function defaultGrantEnd(): string {
  return new Date(Date.now() + 14 * 86400_000).toISOString().replace(/\.\d{3}Z$/, 'Z');
}

// The contract's form for a grant's end: an RFC 3339 time in UTC.
const GRANT_END = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$/;

function isGrantEnd(value: string): boolean {
  return GRANT_END.test(value) && !Number.isNaN(Date.parse(value));
}

// Control can infer a plan only from an existing entitlement. A first grant
// must name an immutable plan revision, even when only one is available.
export function useGrantPlan(member?: MemberSummary) {
  const { t } = useI18n();
  const required =
    !!member && member.account_status !== 'closed' && !member.entitlement.plan;
  const [choice, setChoice] = useState<{ memberId: string; revision: string }>();
  const plans = useInfiniteQuery({
    queryKey: ['admin', 'policies', 'grant-plans'],
    enabled: required,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      readAllPages((cursor) =>
        apiClient.listPolicies({ ...pageQuery(cursor ?? pageParam), type: 'plan' }),
      ),
    getNextPageParam: (page) => page.next_cursor,
  });
  const options = plans.data?.pages.flatMap((page) =>
    page.items
      .filter((d) => d.type === 'plan')
      .flatMap((d) =>
        d.revisions.map(
          (r) =>
            [
              r.revision_id,
              t(
                d.active_revision_id === r.revision_id
                  ? 'admin.memberDetail.grantPlanActive'
                  : 'admin.memberDetail.grantPlanInactive',
                { code: d.code, revision: r.revision },
              ),
            ] as const,
        ),
      ),
  );
  const choices = new Map(options);
  const selected =
    required && choice?.memberId === member.member_id && choices.has(choice.revision)
      ? choice.revision
      : '';
  return {
    reset: () => setChoice(undefined),
    missing: required && !selected,
    body: selected ? { plan_revision_id: selected } : {},
    field: required && (
      <div className="form-group">
        <label htmlFor="grant-plan">{t('admin.memberDetail.grantPlan')}</label>
        <select
          id="grant-plan"
          data-testid="grant-plan"
          required
          disabled={!choices.size}
          value={selected}
          onChange={(event) =>
            setChoice({ memberId: member.member_id, revision: event.target.value })
          }
        >
          <option value="">{t('admin.memberDetail.chooseGrantPlan')}</option>
          {Array.from(choices, ([id, label]) => (
            <option key={id} value={id}>
              {label}
            </option>
          ))}
        </select>
        <ApiErrorAlert
          error={plans.error}
          onRetry={loadRetry(
            plans.error,
            plans.isFetchNextPageError ? plans.fetchNextPage : plans.refetch,
          )}
        />
        {plans.isLoading && <p role="status">{t('admin.memberDetail.loading')}</p>}
        {plans.hasNextPage && (
          <button
            type="button"
            className="btn btn-secondary"
            disabled={plans.isFetching}
            onClick={() => void plans.fetchNextPage()}
          >
            {t('admin.memberDetail.morePlans')}
          </button>
        )}
        {plans.isSuccess && !plans.hasNextPage && !choices.size && (
          <p role="status">{t('admin.memberDetail.noGrantPlans')}</p>
        )}
      </div>
    ),
  };
}

export function AdminMembersListPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const memberName = (member: MemberSummary): string =>
    member.display_name ?? t('admin.members.noName');
  // A change started from a row: the member, the change, and the operation
  // control accepted for it (none when access stays as it was).
  const [pending, setPending] = useState<{
    member: MemberSummary;
    action: RowAction;
    dialogId?: string;
  } | null>(null);
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  // When a grant from a row ends; the reason field above is its reason.
  const [until, setUntil] = useState('');
  const [untilInvalid, setUntilInvalid] = useState(false);
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState<unknown>(null);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const [started, setStarted] = useState<{
    member: MemberSummary;
    operation: OperationResource | null;
  } | null>(null);

  const plan = useGrantPlan(
    pending?.action.kind === 'grant' ? pending.member : undefined,
  );
  const openRowAction = (member: MemberSummary, action: RowAction) => {
    plan.reset();
    setPending({
      member,
      action,
      dialogId: action.kind === 'grant' ? createUuidV4() : undefined,
    });
    setReason('');
    setReasonMissing(false);
    setUntil(action.kind === 'grant' ? defaultGrantEnd() : '');
    setUntilInvalid(false);
    setSendError(null);
  };
  const closeRowAction = () => {
    if (!sending) setPending(null);
  };

  const sendRowAction = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!pending || sending) return;
    const typed = reason.trim();
    const { member, action } = pending;
    const end = until.trim();
    const endBad = action.kind === 'grant' && !isGrantEnd(end);
    setReasonMissing(typed === '');
    setUntilInvalid(endBad);
    if (typed === '' || endBad || plan.missing) return;
    if (action.kind === 'grant') {
      setSending(true);
      setSendError(null);
      try {
        // Only an unchanged submission in this dialog is a retry.
        const body = {
          source: 'admin_grant' as const,
          valid_until: end,
          reason: typed,
          ...plan.body,
        };
        const actionId = `row-grant:${pending.dialogId}:${JSON.stringify(body)}`;
        const operation = await apiClient.createMemberGrant(
          member.member_id,
          body,
          actionId,
        );
        apiClient.idempotencyStore.clear(actionId);
        setPending(null);
        setReason('');
        setStarted({ member, operation });
        await queryClient.invalidateQueries({ queryKey: ['admin', 'members'] });
        await queryClient.invalidateQueries({
          queryKey: ['admin', 'member', member.member_id],
        });
      } catch (err) {
        setSendError(err);
      } finally {
        setSending(false);
      }
      return;
    }
    // The version this row was read at: a change someone made since then is
    // a conflict to reload, never silently overwritten.
    const ifMatch = `"${member.resource_version}"`;
    const actionId = `row-${action.kind}:${member.member_id}:${member.resource_version}:${typed}`;
    setSending(true);
    setSendError(null);
    try {
      const res =
        action.kind === 'suspend'
          ? await apiClient.suspendMember(member.member_id, typed, ifMatch, actionId)
          : await apiClient.resumeMember(member.member_id, typed, ifMatch, actionId);
      setPending(null);
      setReason('');
      setStarted({
        member,
        operation: 'operation_id' in res.data ? res.data : null,
      });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'members'] });
      await queryClient.invalidateQueries({
        queryKey: ['admin', 'member', member.member_id],
      });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setPending(null);
        setConflictError(err);
      } else {
        setSendError(err);
      }
    } finally {
      setSending(false);
    }
  };
  const timeOrNone = (iso: string | null): string =>
    iso ? formatLocaleWithUtc(iso, locale) : t('common.none');
  const stateWords = (state: string): string => {
    const label = entitlementStateLabel(state);
    return label ? t(label) : state;
  };
  // The access state filter lives in the address, so the overview's member
  // card can open the list already filtered and a filtered list can be
  // shared or reloaded. A value the list does not know is ignored.
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const entitlementState = entitlementStateFilter(searchParams.get('entitlement_state'));
  const stateFilter = entitlementState ?? 'all';
  const setStateFilter = (value: string) => {
    const next = new URLSearchParams(searchParams);
    const state = entitlementStateFilter(value);
    if (state === null) {
      next.delete('entitlement_state');
    } else {
      next.set('entitlement_state', state);
    }
    setSearchParams(next, { replace: true });
  };
  // A page token belongs to one filter, so a change of address starts again
  // from the first page.
  const [paging, setPaging] = useState<{
    locationKey: string;
    cursor?: string;
    history: Array<string | undefined>;
  }>({ locationKey: location.key, history: [] });
  const cursor = paging.locationKey === location.key ? paging.cursor : undefined;
  const cursorHistory = paging.locationKey === location.key ? paging.history : [];

  const [search, setSearch] = useState('');
  const searchText = search.trim().toLowerCase();
  const searching = searchText !== '';

  const membersQuery = useQuery({
    queryKey: ['admin', 'members', stateFilter, cursor],
    queryFn: () =>
      apiClient.listMembers({
        entitlement_state: entitlementState ?? undefined,
        cursor,
      }),
  });

  // Control has no member search, so a search reads every member that fits
  // the state filter and matches here. Searching only the shown page would
  // miss a member on a later page and still say that nothing matched.
  const everyMemberQuery = useQuery({
    queryKey: ['admin', 'members', 'every', stateFilter],
    queryFn: () =>
      readAllPages((next) =>
        apiClient.listMembers({
          entitlement_state: entitlementState ?? undefined,
          ...pageQuery(next),
        }),
      ),
    enabled: searching,
  });

  const shownQuery = searching ? everyMemberQuery : membersQuery;
  const items = (shownQuery.data?.items ?? []).filter(
    (m) =>
      !searching ||
      (m.display_name ?? '').toLowerCase().includes(searchText) ||
      (m.email ?? '').toLowerCase().includes(searchText) ||
      m.member_id.toLowerCase().includes(searchText),
  );
  const nextCursor = membersQuery.data?.next_cursor ?? null;
  const emptyKey: TranslationKey = shownQuery.isPending
    ? 'admin.members.loading'
    : shownQuery.isError
      ? 'admin.members.loadFailed'
      : searching
        ? 'admin.members.noMatch'
        : entitlementState
          ? 'admin.members.noneInState'
          : 'admin.members.noneYet';

  return (
    <div data-testid="admin-members-list-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.members')}</h1>
          <p className="page-subtitle">{t('admin.members.subtitle')}</p>
        </div>
      </div>

      <ApiErrorAlert
        error={shownQuery.error}
        testId="admin-members-error"
        onRetry={loadRetry(shownQuery.error, shownQuery.refetch)}
      />

      <ConflictDialog
        error={conflictError}
        onReload={() => {
          setConflictError(null);
          void queryClient.invalidateQueries({ queryKey: ['admin', 'members'] });
        }}
      />

      {started && (
        <div data-testid="member-row-action-started">
          <p data-testid="member-row-action-started-text">
            {t(
              started.operation
                ? 'admin.members.rowAction.started'
                : 'admin.members.rowAction.saved',
              { member: memberName(started.member) },
            )}
          </p>
          {started.operation && (
            <OperationBanner
              operation={started.operation}
              onDismiss={() => setStarted(null)}
              onTerminal={() => {
                void queryClient.invalidateQueries({ queryKey: ['admin', 'members'] });
              }}
            />
          )}
        </div>
      )}

      {pending && (
        <ModalDialog
          labelledBy="member-row-action-title"
          testId="member-row-action-dialog"
          onCancel={closeRowAction}
        >
          <form onSubmit={(event) => void sendRowAction(event)}>
            <h2 id="member-row-action-title" style={{ marginTop: 0 }}>
              {t(pending.action.title, { member: memberName(pending.member) })}
            </h2>
            <p
              className="mono"
              style={{ fontSize: '0.8rem', color: 'var(--color-text-muted)' }}
              data-testid="member-row-action-identity"
            >
              {pending.member.member_id} ·{' '}
              {pending.member.email ?? t('admin.members.noEmail')}
            </p>
            <p data-testid="member-row-action-explain">{t(pending.action.explain)}</p>
            {pending.action.kind === 'grant' &&
              pending.member.entitlement.admin_suspended && (
                <p data-testid="member-row-grant-suspended">
                  {t('admin.members.rowAction.grantWhileSuspended')}
                </p>
              )}
            {plan.field}
            {pending.action.kind === 'grant' && (
              <div className="form-group">
                <label htmlFor="member-row-grant-until">
                  {t('admin.memberDetail.grantValidUntil')}
                </label>
                <input
                  id="member-row-grant-until"
                  data-testid="member-row-grant-until"
                  className="mono"
                  value={until}
                  aria-required="true"
                  aria-invalid={untilInvalid}
                  aria-describedby={
                    untilInvalid
                      ? 'member-row-grant-until-error member-row-grant-until-local'
                      : 'member-row-grant-until-local'
                  }
                  disabled={sending}
                  onChange={(event) => setUntil(event.target.value)}
                />
                {untilInvalid && (
                  <div
                    id="member-row-grant-until-error"
                    role="alert"
                    className="text-danger"
                    style={{ fontSize: '0.85rem', marginTop: '0.25rem' }}
                    data-testid="member-row-grant-until-error"
                  >
                    {t('admin.members.rowAction.grantUntilInvalid')}
                  </div>
                )}
                <LocalTimeHint value={until} id="member-row-grant-until-local" />
              </div>
            )}
            <div className="form-group">
              <label htmlFor="member-row-action-reason">
                {t(pending.action.reasonLabel)}
              </label>
              <input
                id="member-row-action-reason"
                data-testid="member-row-action-reason"
                value={reason}
                maxLength={500}
                aria-required="true"
                aria-invalid={reasonMissing}
                disabled={sending}
                onChange={(event) => setReason(event.target.value)}
              />
              <ReasonRequired
                show={reasonMissing}
                testId="member-row-action-reason-required"
              />
            </div>
            <ApiErrorAlert error={sendError} testId="member-row-action-error" />
            <div
              style={{
                display: 'flex',
                gap: '0.75rem',
                justifyContent: 'flex-end',
                marginTop: '1rem',
              }}
            >
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="member-row-action-cancel"
                disabled={sending}
                onClick={closeRowAction}
              >
                {t('admin.members.rowAction.cancel')}
              </button>
              <button
                type="submit"
                className={`btn ${
                  pending.action.kind === 'suspend' ? 'btn-danger' : 'btn-primary'
                }`}
                data-testid="member-row-action-confirm"
                disabled={sending || plan.missing}
              >
                {t(pending.action.confirm)}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      <div className="card">
        <div className="form-grid" style={{ marginBottom: '1rem' }}>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="member-search">{t('admin.members.filter.search')}</label>
            <input
              id="member-search"
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('admin.members.filter.searchPlaceholder')}
            />
          </div>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="member-state-filter">{t('admin.members.filter.state')}</label>
            <select
              id="member-state-filter"
              value={stateFilter}
              onChange={(e) => setStateFilter(e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {ENTITLEMENT_STATES.map(([state, label]) => (
                <option key={state} value={state}>
                  {t(label)}
                </option>
              ))}
            </select>
          </div>
        </div>

        {searching && everyMemberQuery.data && (
          <p
            className="text-muted"
            role="status"
            data-testid="members-search-scope"
            style={{ margin: '0 0 0.75rem' }}
          >
            {t(
              listCutShort(everyMemberQuery.data)
                ? 'admin.members.searchCutShort'
                : 'admin.members.searchScope',
              { matched: items.length, read: everyMemberQuery.data.items.length },
            )}
          </p>
        )}

        <TableRegion label={t('nav.admin.members')} testId="members-table">
          <thead>
            <tr>
              <th>{t('admin.members.col.member')}</th>
              <th>{t('admin.members.col.entitlement')}</th>
              <th>{t('admin.members.col.planAndEnd')}</th>
              <th>{t('admin.members.col.devices')}</th>
              <th>{t('admin.members.col.usage')}</th>
              <th>{t('admin.members.col.fupTier')}</th>
              <th>{t('admin.members.col.payment')}</th>
              <th>{t('admin.members.col.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 && (
              <tr>
                <td
                  colSpan={8}
                  data-testid="members-empty-row"
                  data-empty={emptyKey}
                  style={{ textAlign: 'center', color: 'var(--text-muted)' }}
                >
                  {t(emptyKey)}
                </td>
              </tr>
            )}
            {items.map((m) => {
              const actions = rowActionsFor(m);
              return (
                <tr key={m.member_id} data-testid={`member-row-${m.member_id}`}>
                  <td>
                    <div
                      style={{ fontWeight: 600 }}
                      data-testid={`member-row-name-${m.member_id}`}
                    >
                      {m.display_name ?? t('admin.members.noName')}
                    </div>
                    <div
                      className="mono"
                      style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                      data-testid={`member-row-contact-${m.member_id}`}
                    >
                      {m.member_id} · {m.email ?? t('admin.members.noEmail')}
                    </div>
                  </td>
                  <td>
                    <span
                      className={`badge ${entitlementBadgeClass(m.entitlement.state)}`}
                      data-testid={`member-row-state-${m.member_id}`}
                      data-state={m.entitlement.state}
                    >
                      {stateWords(m.entitlement.state)}
                    </span>
                  </td>
                  <td style={{ fontSize: '0.8rem' }}>
                    <div data-testid={`member-row-plan-${m.member_id}`}>
                      {planName(m.entitlement.plan, locale) ?? t('admin.members.noPlan')}
                    </div>
                    <div data-testid={`member-row-end-${m.member_id}`}>
                      {t('admin.memberDetail.effectiveEnd', {
                        time: timeOrNone(m.entitlement.effective_service_end),
                      })}
                    </div>
                  </td>
                  <td className="mono" data-testid={`member-row-devices-${m.member_id}`}>
                    {m.entitlement.device_limit === null
                      ? String(m.authorized_device_count)
                      : t('admin.members.devicesOfLimit', {
                          count: m.authorized_device_count,
                          limit: m.entitlement.device_limit,
                        })}
                  </td>
                  <td>
                    <div className="mono">{formatBytesDual(m.usage.total_bytes)}</div>
                    <UsageQualityBadges
                      quality={m.usage.quality}
                      testId={`member-row-quality-${m.member_id}`}
                    />
                  </td>
                  <td>
                    <MemberTierBadge
                      index={m.usage.fair_use_tier_index}
                      testId={`member-row-tier-${m.member_id}`}
                    />
                  </td>
                  <td
                    style={{ fontSize: '0.75rem' }}
                    data-testid={`member-row-payment-${m.member_id}`}
                  >
                    <div>
                      {t('admin.members.paidThrough', {
                        date: timeOrNone(m.entitlement.paid_through),
                      })}
                    </div>
                    {m.entitlement.grace_until !== null && (
                      <div>
                        {t('admin.memberDetail.graceUntil', {
                          time: timeOrNone(m.entitlement.grace_until),
                        })}
                      </div>
                    )}
                    {m.entitlement.cancel_at_period_end && (
                      <div>{t('admin.memberDetail.cancelsAtPeriodEnd')}</div>
                    )}
                    <div>
                      {t('admin.members.suspendedFlag', {
                        value: m.entitlement.admin_suspended
                          ? t('common.yes')
                          : t('common.no'),
                      })}
                    </div>
                  </td>
                  <td>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                      <Link
                        to={`/admin/members/${m.member_id}`}
                        className="btn btn-secondary"
                        data-testid={`manage-member-${m.member_id}`}
                      >
                        {t('admin.members.manageBtn')}
                      </Link>
                      {actions.map((action) => (
                        <button
                          key={action.kind}
                          type="button"
                          className="btn btn-secondary btn-sm"
                          data-testid={`member-row-${action.kind}-${m.member_id}`}
                          aria-label={t('admin.members.rowAction.forMember', {
                            action: t(action.button),
                            member: memberName(m),
                          })}
                          onClick={() => openRowAction(m, action)}
                        >
                          {t(action.button)}
                        </button>
                      ))}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>

        {!searching && (cursorHistory.length > 0 || nextCursor) && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginTop: '1rem',
            }}
            data-testid="members-pagination"
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="members-prev-page-btn"
              disabled={cursorHistory.length === 0}
              onClick={() =>
                setPaging({
                  locationKey: location.key,
                  cursor: cursorHistory[cursorHistory.length - 1],
                  history: cursorHistory.slice(0, -1),
                })
              }
            >
              {t('common.pagination.prev')}
            </button>
            <PageNumber pagesBack={cursorHistory.length} testId="members-page-number" />
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="members-next-page-btn"
              disabled={!nextCursor}
              onClick={() => {
                if (nextCursor) {
                  setPaging({
                    locationKey: location.key,
                    cursor: nextCursor,
                    history: [...cursorHistory, cursor],
                  });
                }
              }}
            >
              {t('common.pagination.next')}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
