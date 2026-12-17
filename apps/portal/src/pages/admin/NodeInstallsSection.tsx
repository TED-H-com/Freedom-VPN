import React, { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { apiClient } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { PageNumber } from '../../components/common/PageNumber';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatBytesDual } from '../../lib/decimal';
import {
  incarnationRetireReasonLabel,
  incarnationStateBadgeClass,
  incarnationStateLabel,
} from '../../lib/nodeStateWords';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

const INSTALLS_PAGE_LIMIT = 50;

/**
 * Every install the node has had, newest first. Each enrollment that the node
 * agent completes is a new install; usage stays with the install that
 * reported it, so an operator can tell what an earlier install carried.
 */
export function NodeInstallsSection({ nodeId }: { nodeId: string }): React.ReactElement {
  const { t, locale } = useI18n();
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorHistory, setCursorHistory] = useState<Array<string | undefined>>([]);

  // The key sits under the node's own key, so anything that reads the node
  // again (a revoke, a retire) reads its installs again too.
  const installsQuery = useQuery({
    queryKey: ['admin', 'node', nodeId, 'incarnations', cursor],
    queryFn: () =>
      apiClient.listNodeIncarnations(
        nodeId,
        cursor ? { cursor, limit: INSTALLS_PAGE_LIMIT } : { limit: INSTALLS_PAGE_LIMIT },
      ),
    enabled: Boolean(nodeId),
  });
  const items = installsQuery.data?.items ?? [];
  const nextCursor = installsQuery.data?.next_cursor ?? null;

  return (
    <section className="card" data-testid="node-installs-section">
      <h2>{t('admin.nodeDetail.installs.title')}</h2>
      <p style={{ fontSize: '0.85rem' }}>{t('admin.nodeDetail.installs.explain')}</p>
      <ApiErrorAlert
        error={installsQuery.error}
        testId="node-installs-error"
        onRetry={loadRetry(installsQuery.error, installsQuery.refetch)}
      />
      {installsQuery.isLoading && (
        <div data-testid="node-installs-loading">
          {t('admin.nodeDetail.installs.loading')}
        </div>
      )}
      {installsQuery.isSuccess && items.length === 0 && cursorHistory.length === 0 && (
        <div data-testid="node-installs-none">{t('admin.nodeDetail.installs.none')}</div>
      )}
      {items.length > 0 && (
        <TableRegion label={t('admin.nodeDetail.installs.title')}>
          <thead>
            <tr>
              <th>{t('admin.nodeDetail.installs.col.install')}</th>
              <th>{t('admin.nodeDetail.installs.col.state')}</th>
              <th>{t('admin.nodeDetail.installs.col.installedAt')}</th>
              <th>{t('admin.nodeDetail.installs.col.retiredAt')}</th>
              <th>{t('admin.nodeDetail.installs.col.key')}</th>
              <th>{t('admin.nodeDetail.installs.col.usage')}</th>
            </tr>
          </thead>
          <tbody>
            {items.map((install) => {
              const id = install.incarnation_id;
              return (
                <tr key={id} data-testid={`node-install-row-${id}`}>
                  <td>
                    <div className="mono" style={{ fontSize: '0.75rem' }}>
                      {id}
                    </div>
                    {install.current && (
                      <span
                        className="badge badge-info"
                        data-testid={`node-install-current-${id}`}
                      >
                        {t('admin.nodeDetail.installs.current')}
                      </span>
                    )}
                    {/* The enrollment that created this install; its page says
                        when it was used and what it was for. */}
                    <div style={{ fontSize: '0.75rem' }}>
                      <Link
                        to={`/admin/enrollments/${install.enrollment_id}`}
                        data-testid={`node-install-enrollment-${id}`}
                      >
                        {t('admin.nodeDetail.installs.enrollment', {
                          id: install.enrollment_id,
                        })}
                      </Link>
                    </div>
                  </td>
                  <td data-testid={`node-install-state-${id}`} data-state={install.state}>
                    <span
                      className={`badge ${incarnationStateBadgeClass(install.state)}`}
                    >
                      {inWords(incarnationStateLabel(install.state), install.state)}
                    </span>
                    {install.retire_reason !== null && (
                      <div
                        style={{ fontSize: '0.75rem' }}
                        data-testid={`node-install-reason-${id}`}
                        data-reason={install.retire_reason}
                      >
                        {inWords(
                          incarnationRetireReasonLabel(install.retire_reason),
                          install.retire_reason,
                        )}
                      </div>
                    )}
                  </td>
                  <td
                    style={{ fontSize: '0.75rem' }}
                    data-testid={`node-install-installed-${id}`}
                  >
                    {formatLocaleWithUtc(install.bound_at, locale)}
                  </td>
                  <td
                    style={{ fontSize: '0.75rem' }}
                    data-testid={`node-install-retired-${id}`}
                  >
                    {install.retired_at !== null
                      ? formatLocaleWithUtc(install.retired_at, locale)
                      : t('admin.nodeDetail.installs.notRetired')}
                  </td>
                  <td
                    className="mono"
                    style={{ fontSize: '0.7rem', wordBreak: 'break-all' }}
                    data-testid={`node-install-key-${id}`}
                  >
                    {install.bound_public_key_sha256}
                  </td>
                  <td
                    style={{ fontSize: '0.75rem' }}
                    data-testid={`node-install-usage-${id}`}
                  >
                    <div>
                      {t('admin.nodeDetail.installs.usage', {
                        up: formatBytesDual(install.usage.upload_bytes),
                        down: formatBytesDual(install.usage.download_bytes),
                      })}
                    </div>
                    <div>
                      {install.usage.through !== null
                        ? t('admin.nodeDetail.installs.lastReport', {
                            time: formatLocaleWithUtc(install.usage.through, locale),
                          })
                        : t('admin.nodeDetail.installs.noReport')}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>
      )}
      {(cursorHistory.length > 0 || nextCursor) && (
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
            marginTop: '1rem',
          }}
          data-testid="node-installs-pagination"
        >
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="node-installs-prev-page-btn"
            disabled={cursorHistory.length === 0}
            onClick={() => {
              const prev = cursorHistory[cursorHistory.length - 1];
              setCursorHistory((h) => h.slice(0, -1));
              setCursor(prev);
            }}
          >
            {t('common.pagination.prev')}
          </button>
          <PageNumber
            pagesBack={cursorHistory.length}
            testId="node-installs-page-number"
          />
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="node-installs-next-page-btn"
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
    </section>
  );
}
