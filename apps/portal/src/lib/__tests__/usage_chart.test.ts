import { describe, expect, it } from 'vitest';
import type { UsageDay } from '../../api/types';
import { dayIsFinal, usageChart } from '../usageChart';

// The member's daily usage chart scales each listed day to the busiest day,
// marks a day whose data is not final, and never adds a day the server did not
// list (§18.4, MTR04).

function day(
  date: string,
  total: string,
  quality: Partial<UsageDay['quality']> = {},
): UsageDay {
  return {
    date,
    upload_bytes: '0',
    download_bytes: total,
    total_bytes: total,
    quality: {
      estimated: false,
      gap: false,
      reconciliation_in_progress: false,
      ...quality,
    },
  };
}

describe('Daily usage chart (§18.4, MTR04)', () => {
  it('TestMTR04_ChartScalesEachDayToTheBusiestDayOldestFirst', () => {
    // Values past 2^53 keep their exact order and share.
    const chart = usageChart([
      day('2026-10-03', '9007199254740993'),
      day('2026-10-01', '3002399751580331'),
      day('2026-10-02', '0'),
    ]);
    expect(chart.bars.map((bar) => bar.date)).toEqual([
      '2026-10-01',
      '2026-10-02',
      '2026-10-03',
    ]);
    expect(chart.bars.map((bar) => bar.share)).toEqual([0.333, 0, 1]);
    expect(chart.busiest?.date).toBe('2026-10-03');
    expect(chart.busiest?.totalBytes).toBe('9007199254740993');
    expect(chart.anyNotFinal).toBe(false);
  });

  it('TestMTR04_ChartNamesTheEarliestOfTwoBusiestDays', () => {
    const chart = usageChart([day('2026-10-05', '700'), day('2026-10-02', '700')]);
    expect(chart.busiest?.date).toBe('2026-10-02');
    expect(chart.bars.map((bar) => bar.share)).toEqual([1, 1]);
  });

  it('TestMTR04_ChartMarksEachDayWhoseDataIsNotFinal', () => {
    const chart = usageChart([
      day('2026-10-01', '10'),
      day('2026-10-02', '10', { gap: true }),
      day('2026-10-03', '10', { estimated: true }),
      day('2026-10-04', '10', { reconciliation_in_progress: true }),
    ]);
    expect(chart.bars.map((bar) => bar.final)).toEqual([true, false, false, false]);
    expect(chart.anyNotFinal).toBe(true);
    expect(dayIsFinal(day('2026-10-01', '10'))).toBe(true);
  });

  it('TestMTR04_ChartWithNothingRecordedNamesNoBusiestDay', () => {
    const chart = usageChart([day('2026-10-01', '0'), day('2026-10-02', '0')]);
    expect(chart.bars.map((bar) => bar.share)).toEqual([0, 0]);
    expect(chart.busiest).toBeNull();
    expect(usageChart([]).bars).toEqual([]);
  });

  it('TestMTR04_ChartDrawsOnlyTheDaysTheServerListed', () => {
    const chart = usageChart([day('2026-10-01', '5'), day('2026-10-09', '10')]);
    expect(chart.bars.map((bar) => bar.date)).toEqual(['2026-10-01', '2026-10-09']);
    expect(chart.bars.map((bar) => bar.share)).toEqual([0.5, 1]);
  });
});
