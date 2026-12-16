import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient, type ExitAvailability } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n, type TranslationKey } from '../../i18n';
import { pageQuery, readAllPages } from '../../lib/allPages';
import { loadRetry } from '../../lib/loadRetry';

const AVAILABILITY_LABEL: Record<ExitAvailability, TranslationKey> = {
  available: 'member.exits.availability.available',
  temporarily_unavailable: 'member.exits.availability.temporarily_unavailable',
};

export function MemberExitsPage(): React.ReactElement {
  const { t, locale } = useI18n();

  const exitsQuery = useQuery({
    queryKey: ['member', 'exits'],
    // A member picks from every exit, so the list is read to its end.
    queryFn: () => readAllPages((cursor) => apiClient.listMemberExits(pageQuery(cursor))),
  });

  const items = exitsQuery.data?.items ?? [];

  return (
    <div data-testid="member-exits-page">
      <div className="page-header">
        <div>
          <h1>{t('member.exits.title')}</h1>
        </div>
      </div>

      {/* Mandatory Manual App Exit Selection Disclosure (EXIT02, §18.4, §18.5) */}
      <div
        className="alert alert-info"
        role="note"
        data-testid="manual-exit-selection-notice"
      >
        {t('member.exits.manualSelectionNotice')}
      </div>

      <ApiErrorAlert
        error={exitsQuery.error}
        testId="member-exits-error"
        onRetry={loadRetry(exitsQuery.error, exitsQuery.refetch)}
      />

      {exitsQuery.isLoading && (
        <div className="card" role="status" data-testid="member-exits-loading">
          {t('member.exits.loading')}
        </div>
      )}

      {exitsQuery.data && (
        <div className="card">
          <div className="table-wrapper">
            <table className="data-table" data-testid="member-exits-table">
              <thead>
                <tr>
                  <th>{t('member.exits.col.name')}</th>
                  <th>{t('member.exits.col.region')}</th>
                  <th>{t('member.exits.col.status')}</th>
                  <th>{t('member.exits.col.notes')}</th>
                </tr>
              </thead>
              <tbody>
                {items.length === 0 && (
                  <tr>
                    <td colSpan={4} data-testid="member-exits-empty">
                      {t('member.exits.empty')}
                    </td>
                  </tr>
                )}
                {items.map((exit) => (
                  <tr key={exit.exit_id} data-testid={`member-exit-row-${exit.exit_id}`}>
                    <td style={{ fontWeight: 600 }}>{exit.display_name}</td>
                    <td className="mono">{exit.region}</td>
                    <td>
                      <span
                        className={`badge ${
                          exit.availability === 'available'
                            ? 'badge-success'
                            : 'badge-warning'
                        }`}
                        data-availability={exit.availability}
                      >
                        {t(AVAILABILITY_LABEL[exit.availability])}
                      </span>
                    </td>
                    <td data-testid={`member-exit-note-${exit.exit_id}`}>
                      {exit.note
                        ? (exit.note[locale] ?? exit.note['zh-TW'])
                        : t('common.none')}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}
