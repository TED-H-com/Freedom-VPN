import React from 'react';
import { useI18n, type TranslationKey } from '../../i18n';

/**
 * What members see of an exit before an admin publishes it: the name and
 * region members pick it by, and the member groups that may choose it.
 * Control publishes a node that has no name, no region or no member group,
 * so the screen says what that means first: an exit with no group reaches no
 * member, and one with no name or region shows members a blank where its
 * name or region would be.
 */
export function ExitMemberPreview({
  name,
  region,
  groupNames,
  noGroupWarning,
  unnamedWarning,
  testId,
}: {
  name: string | null;
  region: string | null;
  groupNames: readonly string[];
  noGroupWarning: TranslationKey;
  unnamedWarning: TranslationKey;
  testId: string;
}): React.ReactElement {
  const { t } = useI18n();
  return (
    <div data-testid={testId} style={{ margin: '0.75rem 0' }}>
      <div style={{ fontWeight: 600, marginBottom: '0.35rem' }}>
        {t('admin.exitPreview.title')}
      </div>
      <dl className="usage-outbox-values">
        <div>
          <dt>{t('admin.exitPreview.name')}</dt>
          <dd data-testid={`${testId}-name`}>{name ?? t('admin.nodes.noName')}</dd>
        </div>
        <div>
          <dt>{t('admin.exitPreview.region')}</dt>
          <dd data-testid={`${testId}-region`}>{region ?? t('admin.nodes.noRegion')}</dd>
        </div>
        <div>
          <dt>{t('admin.exitPreview.groups')}</dt>
          <dd data-testid={`${testId}-groups`}>
            {groupNames.length === 0 ? t('common.none') : groupNames.join(', ')}
          </dd>
        </div>
      </dl>
      {groupNames.length === 0 && (
        <p
          className="alert alert-warning"
          style={{ margin: '0.5rem 0 0' }}
          data-testid={`${testId}-no-group`}
        >
          {t(noGroupWarning)}
        </p>
      )}
      {(name === null || region === null) && (
        <p
          className="alert alert-warning"
          style={{ margin: '0.5rem 0 0' }}
          data-testid={`${testId}-unnamed`}
        >
          {t(unnamedWarning)}
        </p>
      )}
    </div>
  );
}
