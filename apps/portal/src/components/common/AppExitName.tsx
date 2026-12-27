import React from 'react';
import { useI18n } from '../../i18n';
import { appExitName } from '../../lib/appExitName';
import { useCopyText } from '../../lib/copyText';

// The exit's name in the NetBird app, with a button that copies it, for
// members who select the exit from the command line (§18.5).
export function AppExitName({
  testSuffix,
  exitId,
  displayName,
}: {
  testSuffix: string;
  exitId: string;
  displayName: string | null;
}): React.ReactElement {
  const { t } = useI18n();
  const nameCopy = useCopyText();
  const name = appExitName(exitId);
  return (
    <>
      <span className="mono" data-testid={`member-exit-app-name-${testSuffix}`}>
        {name}
      </span>{' '}
      <button
        type="button"
        className="btn btn-secondary btn-sm"
        data-testid={`member-exit-copy-app-name-${testSuffix}`}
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
          data-testid={`member-exit-copy-app-name-failed-${testSuffix}`}
        >
          {t('member.exits.copyAppNameFailed')}
        </div>
      )}
    </>
  );
}
