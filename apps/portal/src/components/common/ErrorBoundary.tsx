import React from 'react';
import { useOptionalSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { MemberSupportLine } from './MemberSupportContact';

interface ErrorBoundaryState {
  hasError: boolean;
  errorMessage: string;
}

function ErrorFallback({
  message,
  onReset,
}: {
  message: string;
  onReset: () => void;
}): React.ReactElement {
  const { t } = useI18n();
  const isMember = useOptionalSession()?.session?.role === 'member';
  return (
    <div
      className="card alert-danger"
      role="alert"
      style={{ margin: '24px' }}
      data-testid="error-boundary-fallback"
    >
      <h2>{t('errorBoundary.title')}</h2>
      <p>{t('errorBoundary.body')}</p>
      {isMember && (
        <p data-testid="error-boundary-support">
          <MemberSupportLine />
        </p>
      )}
      {message && (
        <details style={{ marginBottom: '1rem' }}>
          <summary>{t('errorBoundary.details')}</summary>
          <p className="mono">{message}</p>
        </details>
      )}
      <button type="button" className="btn btn-primary" onClick={onReset}>
        {t('errorBoundary.reset')}
      </button>
    </div>
  );
}

export class ErrorBoundary extends React.Component<
  { children: React.ReactNode },
  ErrorBoundaryState
> {
  constructor(props: { children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, errorMessage: '' };
  }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return {
      hasError: true,
      errorMessage: error.message,
    };
  }

  override render(): React.ReactNode {
    if (this.state.hasError) {
      return (
        <ErrorFallback
          message={this.state.errorMessage}
          onReset={() => this.setState({ hasError: false, errorMessage: '' })}
        />
      );
    }
    return this.props.children;
  }
}
