import { describe, expect, it } from 'vitest';
import { formatUtcCalendarMonth } from '../datetime';

// A member's accounting period is one UTC calendar month, from its first
// instant (inclusive) to the next month's first instant (exclusive). The usage
// page names that month instead of printing both boundary times.

describe('src/lib/datetime accounting month', () => {
  it('TestMTR04_OneCalendarMonthIsNamedInTheChosenLanguage', () => {
    expect(
      formatUtcCalendarMonth('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z', 'en'),
    ).toBe('December 2026');
    expect(
      formatUtcCalendarMonth('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z', 'zh-TW'),
    ).toBe('2026年12月');
    // February, and a boundary written with fractions of a second.
    expect(
      formatUtcCalendarMonth('2028-02-01T00:00:00.000Z', '2028-03-01T00:00:00Z', 'en'),
    ).toBe('February 2028');
  });

  it('TestMTR04_TheMonthIsTheUtcMonthOnEveryClock', () => {
    // The first instant of a UTC month is still the previous month west of
    // UTC; the name follows the period's UTC month, not the reader's clock.
    const saved = process.env.TZ;
    try {
      for (const zone of ['America/Los_Angeles', 'Pacific/Honolulu', 'Asia/Taipei']) {
        process.env.TZ = zone;
        expect(
          formatUtcCalendarMonth('2026-01-01T00:00:00Z', '2026-02-01T00:00:00Z', 'en'),
          zone,
        ).toBe('January 2026');
        expect(
          formatUtcCalendarMonth('2026-01-01T00:00:00Z', '2026-02-01T00:00:00Z', 'zh-TW'),
          zone,
        ).toBe('2026年1月');
      }
    } finally {
      if (saved === undefined) {
        delete process.env.TZ;
      } else {
        process.env.TZ = saved;
      }
    }
  });

  it('TestMTR04_APeriodThatIsNotOneWholeMonthIsNotNamedAsOne', () => {
    for (const [start, end] of [
      // Two months.
      ['2026-11-01T00:00:00Z', '2027-01-01T00:00:00Z'],
      // A month that does not start on the first.
      ['2026-12-02T00:00:00Z', '2027-01-01T00:00:00Z'],
      // An end that is not a month boundary.
      ['2026-12-01T00:00:00Z', '2026-12-31T23:59:59Z'],
      ['2026-12-01T00:00:01Z', '2027-01-01T00:00:00Z'],
      // Backwards and empty.
      ['2027-01-01T00:00:00Z', '2026-12-01T00:00:00Z'],
      ['2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'],
      // Not a time.
      ['', '2027-01-01T00:00:00Z'],
      ['2026-12-01T00:00:00Z', 'next month'],
    ]) {
      for (const locale of ['en', 'zh-TW'] as const) {
        expect(
          formatUtcCalendarMonth(start!, end!, locale),
          `${start} ${end}`,
        ).toBeNull();
      }
    }
  });
});
