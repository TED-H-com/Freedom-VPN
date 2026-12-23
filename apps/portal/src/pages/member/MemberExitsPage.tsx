import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient, type ExitAvailability } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n, type TranslationKey } from '../../i18n';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';
import { appExitName } from '../../lib/appExitName';
import { useCopyText } from '../../lib/copyText';

const AVAILABILITY_LABEL: Record<ExitAvailability, TranslationKey> = {
  available: 'member.exits.availability.available',
  temporarily_unavailable: 'member.exits.availability.temporarily_unavailable',
};

// Control lists a published exit even when the operator gave it no name or
// no region, so the page says so in words rather than leaving a blank cell.
function given(value: string): string | null {
  return value.trim() === '' ? null : value;
}

// The exit's name in the NetBird app, with a button that copies it, for
// members who select the exit from the command line (§18.5).
function AppExitNameCell({
  exitId,
  displayName,
}: {
  exitId: string;
  displayName: string | null;
}): React.ReactElement {
  const { t } = useI18n();
  const nameCopy = useCopyText();
  const name = appExitName(exitId);
  return (
    <td>
      <span className="mono" data-testid={`member-exit-app-name-${exitId}`}>
        {name}
      </span>{' '}
      <button
        type="button"
        className="btn btn-secondary btn-sm"
        data-testid={`member-exit-copy-app-name-${exitId}`}
        aria-label={
          nameCopy.state === 'copied'
            ? undefined
            : t('member.exits.copyAppNameFor', { name: displayName ?? name })
        }
        onClick={() => void nameCopy.copy(name)}
      >
        {nameCopy.state === 'copied'
          ? t('common.copied')
          : t('member.exits.copyAppNameBtn')}
      </button>
      {nameCopy.state === 'failed' && (
        <div
          className="alert alert-warning"
          role="alert"
          style={{ marginTop: '0.5rem' }}
          data-testid={`member-exit-copy-app-name-failed-${exitId}`}
        >
          {t('member.exits.copyAppNameFailed')}
        </div>
      )}
    </td>
  );
}

export function MemberExitsPage(): React.ReactElement {
  const { t, locale } = useI18n();

  const exitsQuery = useQuery({
    queryKey: ['member', 'exits'],
    queryFn: () => readAllPages((cursor) => apiClient.listMemberExits(pageQuery(cursor))),
  });

  // Control pages by ID. Sort the collected rows without reordering the query cache.
  const { compare } = new Intl.Collator(locale);
  const items = [...(exitsQuery.data?.items ?? [])].sort((a, b) => {
    const regionA = given(a.region);
    const regionB = given(b.region);
    if (regionA === null && regionB !== null) return 1;
    if (regionB === null && regionA !== null) return -1;
    return (
      compare(regionA ?? '', regionB ?? '') ||
      compare(a.display_name, b.display_name) ||
      compare(a.exit_id, b.exit_id)
    );
  });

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
                    <AppExitNameCell exitId={exit.exit_id} displayName={displayName} />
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
