import React from 'react';
import type { ExitAvailability } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n, type TranslationKey } from '../../i18n';
import { listCutShort } from '../../lib/allPages';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';
import { AppExitName } from '../../components/common/AppExitName';
import { given, useMemberExits } from '../../lib/memberExits';

const AVAILABILITY_LABEL: Record<ExitAvailability, TranslationKey> = {
  available: 'member.exits.availability.available',
  temporarily_unavailable: 'member.exits.availability.temporarily_unavailable',
};

export function MemberExitsPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const { exitsQuery, items } = useMemberExits();

  return (
    <div data-testid="member-exits-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.member.exits')}</h1>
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

      {listCutShort(exitsQuery.data) && (
        <div
          className="alert alert-info"
          role="note"
          data-testid="member-exits-incomplete"
        >
          {t('member.exits.incomplete')}
        </div>
      )}

      {exitsQuery.data && (
        <div className="card">
          <TableRegion label={t('nav.member.exits')} testId="member-exits-table">
            <thead>
              <tr>
                <th>{t('member.exits.col.name')}</th>
                <th>{t('member.exits.col.appName')}</th>
                <th>{t('member.exits.col.region')}</th>
                <th>{t('member.exits.col.status')}</th>
                <th>{t('member.exits.col.notes')}</th>
              </tr>
            </thead>
            <tbody>
              {items.length === 0 && (
                <tr>
                  <td colSpan={5} data-testid="member-exits-empty">
                    {t('member.exits.empty')}
                  </td>
                </tr>
              )}
              {items.map((exit) => {
                const displayName = given(exit.display_name);
                const region = given(exit.region);
                return (
                  <tr key={exit.exit_id} data-testid={`member-exit-row-${exit.exit_id}`}>
                    <td data-testid={`member-exit-name-${exit.exit_id}`}>
                      {displayName === null ? (
                        <span className="text-muted">{t('member.exits.noName')}</span>
                      ) : (
                        <span style={{ fontWeight: 600 }}>{displayName}</span>
                      )}
                    </td>
                    {/* NetBird lists the exit by its route network ID, not by
                      its display name, so members need both (§18.4, §18.5). */}
                    <td>
                      <AppExitName
                        testSuffix={exit.exit_id}
                        exitId={exit.exit_id}
                        displayName={displayName}
                      />
                    </td>
                    <td data-testid={`member-exit-region-${exit.exit_id}`}>
                      {region === null ? (
                        <span className="text-muted">{t('member.exits.noRegion')}</span>
                      ) : (
                        <span className="mono">{region}</span>
                      )}
                    </td>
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
                );
              })}
            </tbody>
          </TableRegion>
        </div>
      )}
    </div>
  );
}
