import type { Locale, TranslateFn, TranslationKey } from '../i18n';

type UnitWords = readonly [seconds: number, one: TranslationKey, other: TranslationKey];

const SECONDS_ONLY: UnitWords = [
  1,
  'common.duration.second.one',
  'common.duration.second.other',
];

const UNITS: ReadonlyArray<UnitWords> = [
  [86400, 'common.duration.day.one', 'common.duration.day.other'],
  [3600, 'common.duration.hour.one', 'common.duration.hour.other'],
  [60, 'common.duration.minute.one', 'common.duration.minute.other'],
  SECONDS_ONLY,
];

function unitWords(
  n: number | string,
  unit: UnitWords,
  locale: Locale,
  t: TranslateFn,
): string {
  const form =
    new Intl.PluralRules(locale).select(Number(n)) === 'one' ? unit[1] : unit[2];
  return t(form, { n: String(n) });
}

/**
 * A length of time in words in the chosen language, read at a glance: the
 * largest unit it holds and, when it is not zero, the next one down, for
 * example "1 day 2 hours", "5 minutes" or "45 seconds". Smaller units are
 * left out. Control reports some lengths as decimal strings, so a string of
 * digits is accepted too; one too large to count exactly is given in seconds
 * as reported. Anything else, or nothing, shows as a dash.
 */
export function formatDurationWords(
  totalSeconds: number | string | null | undefined,
  locale: Locale,
  t: TranslateFn,
): string {
  if (totalSeconds == null) {
    return '—';
  }
  if (typeof totalSeconds === 'string') {
    if (!/^(0|[1-9][0-9]*)$/.test(totalSeconds)) {
      return '—';
    }
    if (!Number.isSafeInteger(Number(totalSeconds))) {
      return unitWords(totalSeconds, SECONDS_ONLY, locale, t);
    }
  }
  const whole = Number(totalSeconds);
  if (!Number.isFinite(whole) || whole < 0) {
    return '—';
  }
  let rest = Math.floor(whole);
  const parts: string[] = [];
  for (const unit of UNITS) {
    const n = Math.floor(rest / unit[0]);
    rest -= n * unit[0];
    if (parts.length > 0) {
      // Only the unit right after the largest one is shown.
      if (n > 0) {
        parts.push(unitWords(n, unit, locale, t));
      }
      break;
    }
    if (n > 0) {
      parts.push(unitWords(n, unit, locale, t));
    }
  }
  return parts.length > 0 ? parts.join(' ') : unitWords(0, SECONDS_ONLY, locale, t);
}

/** Whole seconds from one time to a later one, or null when either is missing or unreadable. */
export function secondsBetween(
  fromIso: string | null | undefined,
  toIso: string | null | undefined,
): number | null {
  if (!fromIso || !toIso) {
    return null;
  }
  const from = Date.parse(fromIso);
  const to = Date.parse(toIso);
  if (Number.isNaN(from) || Number.isNaN(to)) {
    return null;
  }
  return Math.max(0, Math.floor((to - from) / 1000));
}
