import React, { useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { apiClient } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { MemberTierBadge } from '../../components/common/MemberTierBadge';
import { PageNumber } from '../../components/common/PageNumber';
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

export function AdminMembersListPage(): React.ReactElement {
  const { t, locale } = useI18n();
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
            {items.map((m) => (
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
                  <Link
                    to={`/admin/members/${m.member_id}`}
                    className="btn btn-secondary"
                    data-testid={`manage-member-${m.member_id}`}
                  >
                    {t('admin.members.manageBtn')}
                  </Link>
                </td>
              </tr>
            ))}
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
