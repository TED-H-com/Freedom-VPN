import React from 'react';
import { Link, useLocation } from 'react-router-dom';
import { ApiError, type SessionRole } from '../../api';
import { ApiErrorAlert } from '../common/ApiErrorAlert';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';

/** Shown while the portal checks whether the browser is signed in. */
export function SessionCheckInProgress(): React.ReactElement {
  const { t } = useI18n();
  return (
    <div
      className="card"
      role="status"
      aria-live="polite"
      data-testid="session-check-in-progress"
    >
      {t('auth.loadingSession')}
    </div>
  );
}

interface RoleGuardProps {
  requiredRole: SessionRole;
  children: React.ReactNode;
}

export function RoleGuard({
  requiredRole,
  children,
}: RoleGuardProps): React.ReactElement {
  const { session, isLoading, sessionError, retrySession, loginUrlForPath } =
    useSession();
  const { t } = useI18n();
  const location = useLocation();
  const currentRelativePath = `${location.pathname}${location.search}${location.hash}`;

  if (isLoading) {
    return <SessionCheckInProgress />;
  }

  // Only a refused sign-in means the browser is signed out; no answer, or a
  // server failure, says nothing either way, so the page does not ask for one.
  const signInRefused = sessionError instanceof ApiError && sessionError.status === 401;
  if (!session && sessionError && !signInRefused) {
    return (
      <section
        className="card"
        aria-labelledby="session-check-failed-heading"
        data-testid="auth-session-check-failed"
      >
        <h1 id="session-check-failed-heading">{t('auth.sessionCheckFailed.title')}</h1>
        <p style={{ marginTop: '0.5rem', marginBottom: '1rem' }}>
          {t('auth.sessionCheckFailed.description')}
        </p>
        <ApiErrorAlert
          error={sessionError}
          testId="auth-session-check-error"
          onRetry={retrySession}
        />
      </section>
    );
  }

  if (
    !session?.authenticated ||
    (requiredRole === 'member' && session.role !== 'member')
  ) {
    const loginHref = loginUrlForPath(currentRelativePath);
    return (
      <section
        className="card"
        aria-labelledby="anonymous-heading"
        data-testid="auth-anonymous-prompt"
      >
        <h1 id="anonymous-heading">{t('auth.anonymous.title')}</h1>
        <p style={{ marginTop: '0.5rem', marginBottom: '1rem' }}>
          {t('auth.anonymous.description')}
        </p>
        <a href={loginHref} className="btn btn-primary" data-testid="login-redirect-btn">
          {t('auth.anonymous.loginBtn')}
        </a>
      </section>
    );
  }

  if (requiredRole === 'admin' && session.role !== 'admin') {
    // The browser is signed in as a member. The account may also be an
    // administrator, so the page offers the administrator sign-in for this same
    // page; control refuses it, and says why, when the account is not one.
    const adminHref = loginUrlForPath(currentRelativePath, 'admin');
    return (
      <section
        className="card"
        role="alert"
        aria-labelledby="forbidden-heading"
        data-testid="role-guard-forbidden"
      >
        <h1 id="forbidden-heading" style={{ color: 'var(--color-danger)' }}>
          {t('auth.forbidden.title')}
        </h1>
        <p style={{ marginTop: '0.5rem', marginBottom: '1rem' }}>
          {t('auth.forbidden.description')}
        </p>
        <div className="btn-row">
          <a
            href={adminHref}
            className="btn btn-primary"
            data-testid="role-guard-admin-sign-in"
          >
            {t('auth.forbidden.signInAsAdmin')}
          </a>
          <Link
            reloadDocument
            to="/member"
            className="btn btn-secondary"
            data-testid="role-guard-member-pages"
          >
            {t('auth.forbidden.backToMember')}
          </Link>
        </div>
      </section>
    );
  }

  if (requiredRole === 'admin' && !session.mfa_verified) {
    const mfaHref = loginUrlForPath(currentRelativePath);
    return (
      <section
        className="card"
        role="alert"
        aria-labelledby="mfa-required-heading"
        data-testid="role-guard-mfa-required"
      >
        <h1 id="mfa-required-heading" style={{ color: 'var(--color-warning)' }}>
          {t('auth.mfaRequired.title')}
        </h1>
        <p style={{ marginTop: '0.5rem', marginBottom: '1rem' }}>
          {t('auth.mfaRequired.description')}
        </p>
        <a href={mfaHref} className="btn btn-primary" data-testid="mfa-login-btn">
          {t('auth.mfaRequired.verifyBtn')}
        </a>
      </section>
    );
  }

  return <>{children}</>;
}
