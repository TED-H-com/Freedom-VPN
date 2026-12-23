import React from 'react';
import { ApiErrorAlert } from './ApiErrorAlert';

interface PageLoadFailedProps {
  /** The page's own heading, so the reader still knows where they are. */
  title: string;
  error: unknown;
  testId: string;
  onRetry?: () => void;
}

/** A page whose main read failed: its heading and what went wrong. */
export function PageLoadFailed({
  title,
  error,
  testId,
  onRetry,
}: PageLoadFailedProps): React.ReactElement {
  return (
    <>
      <div className="page-header">
        <div>
          <h1>{title}</h1>
        </div>
      </div>
      <ApiErrorAlert error={error} testId={testId} onRetry={onRetry} />
    </>
  );
}
