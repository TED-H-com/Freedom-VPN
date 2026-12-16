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

function isUtcMonthStart(date: Date): boolean {
  return (
    date.getUTCDate() === 1 &&
    date.getUTCHours() === 0 &&
    date.getUTCMinutes() === 0 &&
    date.getUTCSeconds() === 0 &&
    date.getUTCMilliseconds() === 0
  );
}

/**
 * The UTC calendar month an accounting period covers, named in the chosen
 * language ("December 2026", "2026年12月"), or null when the period from
 * `start` (inclusive) to `end` (exclusive) is not exactly one calendar month
 * or either time does not parse.
 */
export function formatUtcCalendarMonth(
  start: string,
  end: string,
  locale: 'zh-TW' | 'en',
): string | null {
  const from = new Date(start);
  const until = new Date(end);
  if (Number.isNaN(from.getTime()) || Number.isNaN(until.getTime())) {
    return null;
  }
  if (!isUtcMonthStart(from) || !isUtcMonthStart(until)) {
    return null;
  }
  const months =
    (until.getUTCFullYear() - from.getUTCFullYear()) * 12 +
    (until.getUTCMonth() - from.getUTCMonth());
  if (months !== 1) {
    return null;
  }
  try {
    return new Intl.DateTimeFormat(locale, {
      year: 'numeric',
      month: 'long',
      timeZone: 'UTC',
    }).format(from);
  } catch {
    return null;
  }
}
