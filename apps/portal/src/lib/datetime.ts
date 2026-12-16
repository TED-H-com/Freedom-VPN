/**
 * Locale-aware timestamp formatting that renders dates in the user's selected
 * locale (`zh-TW` or `en`) alongside the canonical UTC RFC 3339 ledger timestamp (§14.1, §18.4).
 */

const DATE_TIME_PARTS: Intl.DateTimeFormatOptions = {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
};

export function formatLocaleWithUtc(
  isoString: string | null | undefined,
  locale: 'zh-TW' | 'en' = 'zh-TW',
): string {
  if (!isoString) {
    return '—';
  }
  const date = new Date(isoString);
  if (Number.isNaN(date.getTime())) {
    return isoString;
  }
  try {
    const formatted = new Intl.DateTimeFormat(locale, DATE_TIME_PARTS).format(date);
    return `${formatted} (${isoString})`;
  } catch {
    return isoString;
  }
}

// The RFC 3339 date-time form control accepts: a date, a time to the second
// with optional fractions, and Z or a numeric offset.
const RFC3339 = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/;

/**
 * What a typed RFC 3339 time is on the operator's own clock, with the time
 * zone named, or null while the text is not yet a complete RFC 3339 time.
 */
export function formatTypedTimeInLocalZone(
  typed: string,
  locale: 'zh-TW' | 'en',
): string | null {
  const text = typed.trim();
  if (!RFC3339.test(text)) {
    return null;
  }
  const date = new Date(text);
  if (Number.isNaN(date.getTime())) {
    return null;
  }
  try {
    return new Intl.DateTimeFormat(locale, {
      ...DATE_TIME_PARTS,
      timeZoneName: 'short',
    }).format(date);
  } catch {
    return null;
  }
}
