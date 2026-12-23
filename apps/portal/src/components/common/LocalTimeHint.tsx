import React from 'react';
import { useI18n } from '../../i18n';
import { formatTypedTimeInLocalZone } from '../../lib/datetime';

/**
 * Says under a UTC time field what the typed time is on the operator's own
 * clock, so a time zone mistake shows before the form is sent. It stays empty
 * until the field holds a complete RFC 3339 time. Point the field's
 * aria-describedby at `id`.
 */
export function LocalTimeHint({
  value,
  id,
}: {
  value: string;
  id: string;
}): React.ReactElement {
  const { t, locale } = useI18n();
  const local = formatTypedTimeInLocalZone(value, locale);
  return (
    <div
      id={id}
      data-testid={id}
      aria-live="polite"
      style={{
        fontSize: '0.75rem',
        color: 'var(--color-text-muted)',
        marginTop: '0.25rem',
      }}
    >
      {local ? t('common.localTimeHint', { time: local }) : ''}
    </div>
  );
}
