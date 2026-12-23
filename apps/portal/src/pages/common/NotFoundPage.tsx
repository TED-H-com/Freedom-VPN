import React from 'react';
import { Link } from 'react-router-dom';
import { useI18n } from '../../i18n';

// An address the portal has no page for says so and offers the way back,
// rather than showing an empty frame.
export function NotFoundPage(): React.ReactElement {
  const { t } = useI18n();
  return (
    <div data-testid="not-found-page">
      <div className="page-header">
        <div>
          <h1>{t('notFound.title')}</h1>
          <p className="page-subtitle">{t('notFound.body')}</p>
        </div>
      </div>
      <Link to="/" className="btn btn-primary" data-testid="not-found-home-link">
        {t('notFound.home')}
      </Link>
    </div>
  );
}
