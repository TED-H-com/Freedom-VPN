import React from 'react';
import { useI18n } from '../../i18n';
import { describeFieldError } from '../../lib/fieldErrors';

/**
 * Says in words that a reason is needed. Every admin change records the
 * operator's own reason in the audit log, so the forms start with an empty
 * reason and send nothing until one is typed.
 */
export function ReasonRequired({
  show,
  testId,
}: {
  show: boolean;
  testId: string;
}): React.ReactElement | null {
  const { t } = useI18n();
  if (!show) {
    return null;
  }
  return (
    <div
      className="text-danger"
      role="alert"
      style={{ fontSize: '0.85rem', marginTop: '0.25rem' }}
      data-testid={testId}
    >
      {describeFieldError({ field: '/reason', reason: 'required' }, t)}
    </div>
  );
}
