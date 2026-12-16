import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { apiClient, type EntitlementState } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n } from '../../i18n';
import { formatBytesDual } from '../../lib/decimal';

export function AdminMembersListPage(): React.ReactElement {
  const { t } = useI18n();
  const [stateFilter, setStateFilter] = useState('all');
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([]);

  const membersQuery = useQuery({
    queryKey: ['admin', 'members', stateFilter, cursor],
    queryFn: () =>
      apiClient.listMembers({
        entitlement_state:
          stateFilter !== 'all' ? (stateFilter as EntitlementState) : undefined,
        cursor,
      }),
  });

  const items = membersQuery.data?.items ?? [];
  const nextCursor = membersQuery.data?.next_cursor ?? null;

  return (
    <div data-testid="admin-members-list-page">
      <div className="page-header">
        <div>
          <h1>{t('admin.members.title')}</h1>
          <p className="page-subtitle">{t('admin.members.subtitle')}</p>
        </div>
      </div>

      <ApiErrorAlert error={membersQuery.error} testId="admin-members-error" />

      <div className="card">
        <div className="form-group" style={{ maxWidth: '300px', marginBottom: '1rem' }}>
          <label htmlFor="member-state-filter">{t('admin.members.filter.state')}</label>
          <select
            id="member-state-filter"
            value={stateFilter}
            onChange={(e) => {
              setStateFilter(e.target.value);
              setCursor(undefined);
              setCursorHistory([]);
            }}
          >
            <option value="all">{t('admin.nodes.filter.all')}</option>
            <option value="active">active</option>
            <option value="pending_payment">pending_payment</option>
            <option value="cancel_at_period_end">cancel_at_period_end</option>
            <option value="past_due">past_due</option>
            <option value="expired">expired</option>
            <option value="suspended">suspended</option>
            <option value="closed">closed</option>
          </select>
        </div>

        <div className="table-wrapper">
          <table className="data-table" data-testid="members-table">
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
              {items.map((m) => (
                <tr key={m.member_id} data-testid={`member-row-${m.member_id}`}>
                  <td>
                    <div style={{ fontWeight: 600 }}>{m.display_name}</div>
                    <div
                      className="mono"
                      style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                    >
                      {m.member_id} · {m.email ?? '-'}
                    </div>
                  </td>
                  <td>
                    <span
                      className={`badge ${
                        m.entitlement.state === 'active'
                          ? 'badge-success'
                          : m.entitlement.state === 'suspended' ||
                              m.entitlement.state === 'expired'
                            ? 'badge-danger'
                            : 'badge-warning'
                      }`}
                    >
                      {m.entitlement.state}
                    </span>
                  </td>
                  <td className="mono" style={{ fontSize: '0.8rem' }}>
                    <div>{m.entitlement.plan?.code ?? '-'}</div>
                    <div>{m.entitlement.effective_service_end ?? '-'}</div>
                  </td>
                  <td className="mono">
                    {m.authorized_device_count} / {m.entitlement.device_limit ?? '-'}
                  </td>
                  <td className="mono">{formatBytesDual(m.usage.total_bytes)}</td>
                  <td>
                    <span
                      className={`badge ${
                        (m.usage.fair_use_tier_index ?? 0) > 0
                          ? 'badge-warning'
                          : 'badge-neutral'
                      }`}
                    >
                      {(m.usage.fair_use_tier_index ?? 0) > 0
                        ? t('admin.members.fupAdjusted')
                        : t('admin.members.fupNormal')}
                    </span>
                  </td>
                  <td className="mono" style={{ fontSize: '0.75rem' }}>
                    <div>
                      {t('admin.members.paidThrough', {
                        date: String(m.entitlement.paid_through ?? '-'),
                      })}
                    </div>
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
          </table>
        </div>

        {(cursorHistory.length > 0 || nextCursor) && (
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
              onClick={() => {
                const prev = cursorHistory[cursorHistory.length - 1];
                setCursorHistory((h) => h.slice(0, -1));
                setCursor(prev);
              }}
            >
              {t('common.pagination.prev')}
            </button>
            <span className="mono" style={{ fontSize: '0.8rem' }}>
              {t('common.pagination.position', {
                cursor: cursor ?? t('common.pagination.firstPage'),
              })}
            </span>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="members-next-page-btn"
              disabled={!nextCursor}
              onClick={() => {
                if (nextCursor) {
                  setCursorHistory((h) => [...h, cursor]);
                  setCursor(nextCursor);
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
