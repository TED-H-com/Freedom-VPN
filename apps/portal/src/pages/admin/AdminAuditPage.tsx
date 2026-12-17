import React, { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { apiClient, type AuditEvent } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PageNumber } from '../../components/common/PageNumber';
import { type TranslateFn, useI18n } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  AUDIT_RESOURCE_TYPES,
  auditActionLabel,
  auditActorLabel,
  auditChangeLines,
  auditResourceFilter,
  auditResourceLabel,
  auditResourceScope,
  auditResultLabel,
  type AuditChangeValue,
} from '../../lib/auditWords';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

function changeWords(value: AuditChangeValue, t: TranslateFn): React.ReactNode {
  switch (value.kind) {
    case 'notSet':
      return <em>{t('admin.audit.changes.notSet')}</em>;
    case 'hidden':
      return <em>{t('admin.audit.changes.hidden')}</em>;
    case 'yes':
      return t('common.yes');
    case 'no':
      return t('common.no');
    case 'text':
      return value.text;
  }
}

/**
 * What an audit event changed, one field per line: the field as control
 * records it, then the value before and after. A value control does not
 * record is named as hidden, never shown as its placeholder.
 */
function AuditChanges({
  id,
  changes,
  t,
}: {
  id: string;
  changes: AuditEvent['changes'];
  t: TranslateFn;
}): React.ReactElement {
  const lines = auditChangeLines(changes);
  if (lines.length === 0) {
    return (
      <span className="text-muted" data-testid={`audit-changes-${id}`}>
        {t('admin.audit.changes.none')}
      </span>
    );
  }
  return (
    <ul className="audit-changes" data-testid={`audit-changes-${id}`}>
      {lines.map((line) => (
        <li key={line.field} data-testid={`audit-change-${id}-${line.field}`}>
          <code>{line.field}</code>:{' '}
          {line.same ? (
            changeWords(line.after, t)
          ) : (
            <>
              {changeWords(line.before, t)} → {changeWords(line.after, t)}
            </>
          )}
        </li>
      ))}
    </ul>
  );
}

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

  // An address from a node or member page limits the log to that one record.
  // The record changes together with the page, as the type filter does, so
  // a page token is never sent for another record.
  const [scope, setScope] = useState(() =>
    auditResourceScope(
      searchParams.get('resource_type'),
      searchParams.get('resource_id'),
    ),
  );

  useEffect(() => {
    const paramFilter = auditResourceFilter(searchParams.get('resource_type')) ?? 'all';
    const paramScope = auditResourceScope(
      searchParams.get('resource_type'),
      searchParams.get('resource_id'),
    );
    if (paramFilter !== resourceFilter || paramScope?.id !== scope?.id) {
      setResourceFilter(paramFilter);
      setScope(paramScope);
      setCursor(undefined);
      setCursorHistory([]);
    }
  }, [searchParams, resourceFilter, scope]);

  const auditQuery = useQuery({
    queryKey: ['admin', 'audit', resourceFilter, scope?.id ?? null, cursor],
    queryFn: () =>
      apiClient.listAuditEvents({
        resource_type: auditResourceFilter(resourceFilter) ?? undefined,
        resource_id: scope?.id,
        cursor,
      }),
  });
  const scopeLabel = scope ? auditResourceLabel(scope.type) : null;

  // A recorded change that control carried out in the background names its
  // operation. The admin can open that operation to see each step, such as
  // a member's new access reaching NetBird and the exit nodes.
  const [openProgress, setOpenProgress] = useState<{
    operationId: string;
    action: string;
  } | null>(null);
  const progressHeadingRef = useRef<HTMLHeadingElement>(null);
  const progressOpenerRef = useRef<HTMLButtonElement | null>(null);
  const operationQuery = useQuery({
    queryKey: ['admin', 'operation', openProgress?.operationId ?? null],
    queryFn: () => apiClient.getOperation(openProgress?.operationId ?? ''),
    enabled: openProgress !== null,
  });
  useEffect(() => {
    if (openProgress !== null) {
      progressHeadingRef.current?.focus();
    }
  }, [openProgress]);
  const closeProgress = () => {
    setOpenProgress(null);
    progressOpenerRef.current?.focus();
    progressOpenerRef.current = null;
  };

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
          <h1>{t('nav.admin.audit')}</h1>
          <p className="page-subtitle">{t('admin.audit.subtitle')}</p>
        </div>
      </div>

      <ApiErrorAlert
        error={auditQuery.error}
        testId="admin-audit-error"
        onRetry={loadRetry(auditQuery.error, auditQuery.refetch)}
      />

      {openProgress && (
        <section
          className="card"
          data-testid="audit-operation"
          aria-labelledby="audit-operation-title"
        >
          <h2 id="audit-operation-title" tabIndex={-1} ref={progressHeadingRef}>
            {t('admin.audit.progressTitle', { action: openProgress.action })}
          </h2>
          {operationQuery.isPending && (
            <p role="status" data-testid="audit-operation-loading">
              {t('admin.audit.progressLoading')}
            </p>
          )}
          <ApiErrorAlert
            error={operationQuery.error}
            testId="audit-operation-error"
            onRetry={loadRetry(operationQuery.error, operationQuery.refetch)}
          />
          {operationQuery.data && <OperationBanner operation={operationQuery.data} />}
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="audit-operation-close"
            onClick={closeProgress}
          >
            {t('admin.audit.progressClose')}
          </button>
        </section>
      )}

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
                setScope(null);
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

        {scope && (
          <div
            style={{
              display: 'flex',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: '0.5rem',
              marginBottom: '1rem',
            }}
            data-testid="audit-scope"
          >
            <span data-testid="audit-scope-text">
              {t('admin.audit.scope.one', {
                resource: scopeLabel ? t(scopeLabel) : scope.type,
                id: scope.id,
              })}
            </span>
            <button
              type="button"
              className="btn btn-secondary"
              style={{ fontSize: '0.8rem' }}
              data-testid="audit-scope-clear"
              onClick={() => setSearchParams({ resource_type: scope.type })}
            >
              {t('admin.audit.scope.showAll')}
            </button>
          </div>
        )}

        <TableRegion label={t('nav.admin.audit')} testId="audit-table">
          <thead>
            <tr>
              <th>{t('admin.audit.col.time')}</th>
              <th>{t('admin.audit.col.actor')}</th>
              <th>{t('admin.audit.col.action')}</th>
              <th>{t('admin.audit.col.trace')}</th>
              <th>{t('admin.audit.col.result')}</th>
              <th>{t('admin.audit.col.changes')}</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((evt) => {
              const actionLabel = auditActionLabel(evt.action);
              const actorLabel = auditActorLabel(evt.actor.type);
              const resourceLabel = auditResourceLabel(evt.resource.type);
              const resultLabel = auditResultLabel(evt.result);
              const actionWords = actionLabel ? t(actionLabel) : evt.action;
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
                      id={`audit-action-${evt.audit_event_id}`}
                      data-testid={`audit-action-${evt.audit_event_id}`}
                    >
                      {actionWords}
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
                  <td
                    className="mono"
                    style={{ fontSize: '0.75rem' }}
                    data-testid={`audit-trace-${evt.audit_event_id}`}
                  >
                    {evt.request_id && (
                      <div>{t('admin.audit.requestRef', { id: evt.request_id })}</div>
                    )}
                    {evt.operation_id && (
                      <div>
                        <div>
                          {t('admin.audit.operationRef', { id: evt.operation_id })}
                        </div>
                        <button
                          type="button"
                          className="btn btn-secondary"
                          style={{ fontSize: '0.8rem', marginTop: '0.25rem' }}
                          data-testid={`audit-operation-btn-${evt.audit_event_id}`}
                          aria-describedby={`audit-action-${evt.audit_event_id}`}
                          onClick={(e) => {
                            const operationId = evt.operation_id;
                            if (operationId) {
                              progressOpenerRef.current = e.currentTarget;
                              setOpenProgress({ operationId, action: actionWords });
                            }
                          }}
                        >
                          {t('admin.audit.showProgress')}
                        </button>
                      </div>
                    )}
                    {!evt.request_id && !evt.operation_id && t('common.none')}
                  </td>
                  <td>
                    <span
                      className={`badge ${
                        evt.result === 'succeeded' ? 'badge-success' : 'badge-danger'
                      }`}
                    >
                      {resultLabel ? t(resultLabel) : evt.result}
                    </span>
                  </td>
                  <td>
                    <AuditChanges id={evt.audit_event_id} changes={evt.changes} t={t} />
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>

        {auditQuery.data && filtered.length === 0 && (
          <p
            className="text-muted"
            style={{ marginTop: '0.75rem' }}
            data-testid="audit-empty"
          >
            {t('admin.audit.empty')}
          </p>
        )}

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
