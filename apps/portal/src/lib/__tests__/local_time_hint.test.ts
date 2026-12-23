import { describe, expect, it } from 'vitest';
import { formatLocaleWithUtc, formatTypedTimeInLocalZone } from '../datetime';

describe('src/lib/datetime typed times', () => {
  it('TestFUP_CompleteUtcTimesReadOnTheOperatorsClock', () => {
    for (const locale of ['en', 'zh-TW'] as const) {
      for (const typed of [
        '2027-01-02T03:04:05Z',
        '2027-01-02T03:04:05.250Z',
        '2027-01-02T11:04:05+08:00',
        '  2027-01-02T03:04:05Z  ',
      ]) {
        const local = formatTypedTimeInLocalZone(typed, locale);
        expect(local, typed).not.toBeNull();
        // The same instant reads the same on the clock, whatever offset it was typed in.
        expect(local).toBe(formatTypedTimeInLocalZone('2027-01-02T03:04:05Z', locale));
        // The hint names the time zone, which the UTC form does not.
        expect(formatLocaleWithUtc('2027-01-02T03:04:05Z', locale)).not.toContain(local!);
      }
    }
  });

  it('TestFUP_IncompleteOrImpossibleTimesGiveNoHint', () => {
    for (const typed of [
      '',
      '2027',
      '2027-01-02',
      '2027-01-02T03:04Z',
      '2027-01-02T03:04:05',
      '2027-01-02 03:04:05Z',
      '2027-13-02T03:04:05Z',
      'tomorrow',
    ]) {
      expect(formatTypedTimeInLocalZone(typed, 'en'), typed).toBeNull();
    }
  });
});
