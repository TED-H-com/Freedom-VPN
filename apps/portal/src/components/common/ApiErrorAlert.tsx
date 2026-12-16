import React from 'react';
import { ApiError, NetworkError, errorAsksForHelp } from '../../api';
import { useOptionalSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { describeFieldError } from '../../lib/fieldErrors';
import { MemberSupportLine } from './MemberSupportContact';

interface ApiErrorAlertProps {
  error: unknown;
  testId?: string;
  onRetry?: () => void;
}

export function ApiErrorAlert({
  error,
  testId = 'api-error-alert',
  onRetry,
}: ApiErrorAlertProps): React.ReactElement | null {
  const { t, locale } = useI18n();
  const isMember = useOptionalSession()?.session?.role === 'member';

  if (!error) {
    return null;
  }

  const apiErr = error instanceof ApiError ? error : null;
  // Only the server's answer carries a reference support can look up.
  const requestId =
    apiErr && apiErr.requestId !== 'unknown' && apiErr.requestId.trim() !== ''
      ? apiErr.requestId
      : null;
  // Without an answer the screen says so in the chosen language; the
  // browser's own text, often English, is only kept for support.
  const humanMessage = apiErr
    ? apiErr.messageForLocale(locale)
    : error instanceof NetworkError
      ? t('api.error.unreachable')
      : t('api.error.unexpected');
  const browserMessage = apiErr
    ? null
    : error instanceof Error
      ? error.message
      : String(error);
  const retryAfterSeconds = apiErr?.retryAfterSeconds ?? null;
  // A member told to ask for help is told where; an admin runs the service.
  const showMemberHelp =
    isMember &&
    (apiErr ? errorAsksForHelp(apiErr.code) : !(error instanceof NetworkError));

  return (
    <div className="alert alert-danger" role="alert" data-testid={testId}>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'flex-start',
          gap: '12px',
          flexWrap: 'wrap',
        }}
      >
        <div>
          <strong>{t('api.error.title')}: </strong>
          <span data-testid={`${testId}-message`}>{humanMessage}</span>
          {apiErr && apiErr.fieldErrors.length > 0 && (
            <ul
              style={{
                fontSize: '0.82rem',
                marginTop: '6px',
                marginBottom: 0,
                paddingLeft: '18px',
              }}
              data-testid={`${testId}-fields`}
            >
              {apiErr.fieldErrors.map((fe, idx) => (
                <li key={`${fe.field}-${idx}`}>{describeFieldError(fe, t)}</li>
              ))}
            </ul>
          )}
          {requestId !== null && (
            <div style={{ fontSize: '0.82rem', marginTop: '6px' }}>
              <span data-testid={`${testId}-request-id`}>
                {t('api.error.requestIdLabel', { requestId })}
              </span>
            </div>
          )}
          {showMemberHelp && (
            <div style={{ marginTop: '6px' }} data-testid={`${testId}-support`}>
              <MemberSupportLine />
            </div>
          )}
          <details
            style={{ fontSize: '0.8rem', marginTop: '6px' }}
            data-testid={`${testId}-details`}
          >
            <summary>{t('api.error.detailsLabel')}</summary>
            {apiErr && (
              <div data-testid={`${testId}-code`}>
                {t('api.error.codeLabel', { code: apiErr.code })}
              </div>
            )}
            {browserMessage && (
              <div data-testid={`${testId}-browser-message`}>
                {t('api.error.browserMessageLabel', { message: browserMessage })}
              </div>
            )}
            {apiErr?.serverMessage && apiErr.serverMessage !== humanMessage && (
              <div data-testid={`${testId}-server-message`}>
                {t('api.error.serverMessageLabel', { message: apiErr.serverMessage })}
              </div>
            )}
            {apiErr?.fieldErrors.map((fe, idx) => (
              <div key={`${fe.field}-${idx}`} className="mono">
                {t('api.error.fieldPathLabel', { field: fe.field, reason: fe.reason })}
              </div>
            ))}
          </details>
          {retryAfterSeconds !== null && (
            <div
              style={{ fontSize: '0.85rem', fontWeight: 700, marginTop: '6px' }}
              data-testid={`${testId}-retry-after`}
            >
              {t('api.error.retryAfterNotice', { seconds: retryAfterSeconds })}
            </div>
          )}
        </div>
        {onRetry && (
          <button
            type="button"
            className="btn btn-secondary"
            data-testid={`${testId}-retry-btn`}
            onClick={onRetry}
          >
            {t('common.retry')}
          </button>
        )}
      </div>
    </div>
  );
}
