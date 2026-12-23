import { describe, expect, it } from 'vitest';
import { en, type Locale, type TranslateFn, zhTW } from '../../i18n';
import { formatDurationWords, secondsBetween } from '../duration';

function translator(dict: typeof en): TranslateFn {
  return (key, params) => {
    let text: string = dict[key];
    for (const [k, v] of Object.entries(params ?? {})) {
      text = text.replaceAll(`{${k}}`, String(v));
    }
    return text;
  };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('src/lib/duration', () => {
  it('TestD065_LengthsOfTimeReadInWordsInBothLanguages', () => {
    const cases: Array<[number | string, string, string]> = [
      [0, '0 seconds', '0 秒'],
      [1, '1 second', '1 秒'],
      [45, '45 seconds', '45 秒'],
      [60, '1 minute', '1 分鐘'],
      [61, '1 minute 1 second', '1 分鐘 1 秒'],
      [1800, '30 minutes', '30 分鐘'],
      [3600, '1 hour', '1 小時'],
      [3725, '1 hour 2 minutes', '1 小時 2 分鐘'],
      ['18000', '5 hours', '5 小時'],
      [86400, '1 day', '1 天'],
      // Only the largest unit and the next one down are shown.
      [86460, '1 day', '1 天'],
      [90061, '1 day 1 hour', '1 天 1 小時'],
      [172800, '2 days', '2 天'],
    ];
    for (const [seconds, english, chinese] of cases) {
      expect(formatDurationWords(seconds, 'en', translator(en)), String(seconds)).toBe(
        english,
      );
      expect(
        formatDurationWords(seconds, 'zh-TW', translator(zhTW)),
        String(seconds),
      ).toBe(chinese);
    }
  });

  it('TestD065_UnreadableLengthsShowADashAndHugeOnesStayInSeconds', () => {
    for (const [locale, dict] of LOCALES) {
      const t = translator(dict);
      for (const value of [
        null,
        undefined,
        -1,
        Number.NaN,
        '',
        '-5',
        '1.5',
        '01',
        'abc',
      ]) {
        expect(formatDurationWords(value, locale, t), String(value)).toBe('—');
      }
      const huge = '99999999999999999999';
      expect(formatDurationWords(huge, locale, t)).toBe(
        dict['common.duration.second.other'].replace('{n}', huge),
      );
    }
  });

  it('TestSECOPS19_SecondsBetweenTwoReportedTimes', () => {
    expect(secondsBetween('2026-10-28T14:06:00Z', '2026-10-28T14:06:30Z')).toBe(30);
    expect(secondsBetween('2026-10-28T13:00:00Z', '2026-10-28T14:06:30Z')).toBe(3990);
    // A clock that reads earlier than the oldest event still counts as no wait.
    expect(secondsBetween('2026-10-28T14:06:30Z', '2026-10-28T14:06:00Z')).toBe(0);
    expect(secondsBetween(null, '2026-10-28T14:06:30Z')).toBeNull();
    expect(secondsBetween('2026-10-28T14:06:00Z', undefined)).toBeNull();
    expect(secondsBetween('not a time', '2026-10-28T14:06:30Z')).toBeNull();
  });
});
