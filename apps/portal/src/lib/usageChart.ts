import type { UsageDay } from '../api/types';

// One bar of the member's daily usage chart.
export interface UsageBar {
  date: string;
  totalBytes: string;
  // The bar's height as a share of the busiest day, from 0 to 1.
  share: number;
  // False while the day's data is incomplete, estimated or being checked, so
  // the bar shows only what was recorded so far.
  final: boolean;
}

export interface UsageChart {
  // One bar for each day the server lists, oldest first.
  bars: UsageBar[];
  // The day with the most recorded bytes (the earliest on a tie), or null when
  // nothing has been recorded.
  busiest: UsageBar | null;
  // True when at least one day's data is not final.
  anyNotFinal: boolean;
}

export function dayIsFinal(day: UsageDay): boolean {
  return (
    !day.quality.gap && !day.quality.estimated && !day.quality.reconciliation_in_progress
  );
}

// Builds the chart from the days the server sent. Byte counts are decimal
// strings that can exceed 2^53, so the busiest day is found with BigInt and
// each bar's share keeps three decimal places. A day the server did not list
// gets no bar: the chart never fills a missing day with an invented value.
export function usageChart(days: readonly UsageDay[]): UsageChart {
  const sorted = [...days].sort((a: UsageDay, b: UsageDay) =>
    a.date < b.date ? -1 : a.date > b.date ? 1 : 0,
  );
  let max = 0n;
  let busiestDate: string | null = null;
  for (const day of sorted) {
    const total = BigInt(day.total_bytes);
    if (total > max) {
      max = total;
      busiestDate = day.date;
    }
  }
  const bars: UsageBar[] = sorted.map((day: UsageDay) => ({
    date: day.date,
    totalBytes: day.total_bytes,
    share: max === 0n ? 0 : Number((BigInt(day.total_bytes) * 1000n) / max) / 1000,
    final: dayIsFinal(day),
  }));
  return {
    bars,
    busiest: bars.find((bar: UsageBar) => bar.date === busiestDate) ?? null,
    anyNotFinal: bars.some((bar: UsageBar) => !bar.final),
  };
}
