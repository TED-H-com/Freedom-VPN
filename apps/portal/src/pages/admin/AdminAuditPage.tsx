import React, { useEffect, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { apiClient } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { PageNumber } from '../../components/common/PageNumber';
import { useI18n } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  AUDIT_RESOURCE_TYPES,
  auditActionLabel,
  auditActorLabel,
  auditResourceFilter,
  auditResourceLabel,
  auditResultLabel,
} from '../../lib/auditWords';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

export function AdminAuditPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const [searchParams, setSearchParams] = useSearchParams();
  // A resource type control does not know lists everything, since control
  // would refuse the filter.
  const initialResourceFilter =
    auditResourceFilter(searchParams.get('resource_type')) ?? 'all';
  const [resourceFilter, setResourceFilter] = useState(initialResourceFilter);
  const [search, setSearch] = useState('');
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([]);

  useEffect(() => {
    const paramFilter = auditResourceFilter(searchParams.get('resource_type')) ?? 'all';
    if (paramFilter !== resourceFilter) {
      setResourceFilter(paramFilter);
      setCursor(undefined);
      setCursorHistory([]);
    }
  }, [searchParams, resourceFilter]);

  const auditQuery = useQuery({
    queryKey: ['admin', 'audit', resourceFilter, cursor],
    queryFn: () =>
      apiClient.listAuditEvents({
        resource_type: auditResourceFilter(resourceFilter) ?? undefined,
        cursor,
      }),
  });

  const allItems = auditQuery.data?.items ?? [];
  const nextCursor = auditQuery.data?.next_cursor ?? null;
  const filtered = allItems.filter((evt) => {
    if (!search.trim()) return true;
    const q = search.trim().toLowerCase();
    // An action is found by its words in the chosen language or by the
    // action name control records.
    const actionLabel = auditActionLabel(evt.action);
    return (
      (evt.request_id ?? '').toLowerCase().includes(q) ||
      (evt.actor.id ?? '').toLowerCase().includes(q) ||
      evt.action.toLowerCase().includes(q) ||
      (actionLabel !== null && t(actionLabel).toLowerCase().includes(q)) ||
      evt.resource.id.toLowerCase().includes(q)
    );
  });

  return (
    <div data-testid="admin-audit-page">
      <div className="page-header">
        <div>
          <h1>{t('admin.audit.title')}</h1>
          <p className="page-subtitle">{t('admin.audit.subtitle')}</p>
        </div>
      </div>

      <ApiErrorAlert
        error={auditQuery.error}
        testId="admin-audit-error"
        onRetry={loadRetry(auditQuery.error, auditQuery.refetch)}
      />

      <div className="card">
        <div className="form-grid" style={{ marginBottom: '1rem' }}>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="audit-resource-filter">
              {t('admin.audit.filter.resource')}
            </label>
            <select
              id="audit-resource-filter"
              data-testid="audit-resource-filter"
              value={resourceFilter}
              onChange={(e) => {
                const next = e.target.value;
                setResourceFilter(next);
                setCursor(undefined);
                setCursorHistory([]);
                if (next === 'all') {
                  setSearchParams({});
                } else {
                  setSearchParams({ resource_type: next });
                }
              }}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {AUDIT_RESOURCE_TYPES.map(([type, label]) => (
                <option key={type} value={type}>
                  {t(label)}
                </option>
              ))}
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="audit-search">{t('admin.audit.filter.search')}</label>
            <input
              id="audit-search"
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
          </div>
        </div>

        <TableRegion label={t('admin.audit.title')} testId="audit-table">
          <thead>
            <tr>
              <th>{t('admin.audit.col.time')}</th>
              <th>{t('admin.audit.col.actor')}</th>
              <th>{t('admin.audit.col.action')}</th>
              <th>{t('admin.audit.col.trace')}</th>
              <th>{t('admin.audit.col.result')}</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((evt) => {
              const actionLabel = auditActionLabel(evt.action);
              const actorLabel = auditActorLabel(evt.actor.type);
              const resourceLabel = auditResourceLabel(evt.resource.type);
              const resultLabel = auditResultLabel(evt.result);
              return (
                <tr
                  key={evt.audit_event_id}
                  data-testid={`audit-row-${evt.audit_event_id}`}
                >
                  <td
                    style={{ fontSize: '0.8rem' }}
                    data-testid={`audit-occurred-at-${evt.audit_event_id}`}
                  >
                    {formatLocaleWithUtc(evt.occurred_at, locale)}
                  </td>
                  <td>
                    <div className="mono">{evt.actor.id}</div>
                    <span className="badge badge-neutral">
                      {actorLabel ? t(actorLabel) : evt.actor.type}
                    </span>
                  </td>
                  <td>
                    <div
                      style={{ fontWeight: 600 }}
                      data-testid={`audit-action-${evt.audit_event_id}`}
                    >
                      {actionLabel ? t(actionLabel) : evt.action}
                    </div>
                    {actionLabel && (
                      <div
                        className="mono"
                        style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                        data-testid={`audit-action-code-${evt.audit_event_id}`}
                      >
                        {evt.action}
                      </div>
                    )}
                    <div style={{ fontSize: '0.75rem' }}>
                      {resourceLabel ? t(resourceLabel) : evt.resource.type}{' '}
                      <span className="mono">{evt.resource.id}</span>
                    </div>
                  </td>
                  <td className="mono" style={{ fontSize: '0.75rem' }}>
                    <div>
                      {t('admin.audit.requestRef', { id: String(evt.request_id) })}
                    </div>
                    <div>
                      {t('admin.audit.operationRef', {
                        id: String(evt.operation_id ?? '-'),
                      })}
                    </div>
                  </td>
                  <td>
                    <span
                      className={`badge ${
                        evt.result === 'succeeded' ? 'badge-success' : 'badge-danger'
                      }`}
                    >
                      {resultLabel ? t(resultLabel) : evt.result}
                    </span>
                    <div
                      className="mono"
                      style={{
                        fontSize: '0.75rem',
                        marginTop: '0.25rem',
                        color: 'var(--color-text-muted)',
                      }}
                    >
                      {JSON.stringify(evt.changes?.before ?? null)} →{' '}
                      {JSON.stringify(evt.changes?.after ?? null)}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>

        {(cursorHistory.length > 0 || nextCursor) && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginTop: '1rem',
            }}
            data-testid="audit-pagination"
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="audit-prev-page-btn"
              disabled={cursorHistory.length === 0}
              onClick={() => {
                const prev = cursorHistory[cursorHistory.length - 1];
                setCursorHistory((h) => h.slice(0, -1));
                setCursor(prev);
              }}
            >
              {t('common.pagination.prev')}
            </button>
            <PageNumber pagesBack={cursorHistory.length} testId="audit-page-number" />
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="audit-next-page-btn"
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
