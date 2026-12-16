import React from 'react';
import { useI18n } from '../../i18n';

interface PageNumberProps {
  /** How many pages the operator has moved forward from the first page. */
  pagesBack: number;
  testId: string;
}

/**
 * The page the operator is on, counted from the first page of the current
 * filters. The cursor control returns is an opaque token, so it is never shown.
 */
export function PageNumber({ pagesBack, testId }: PageNumberProps): React.ReactElement {
  const { t } = useI18n();
  return (
    <span style={{ fontSize: '0.8rem' }} data-testid={testId} aria-live="polite">
      {t('common.pagination.page', { page: String(pagesBack + 1) })}
    </span>
  );
}
