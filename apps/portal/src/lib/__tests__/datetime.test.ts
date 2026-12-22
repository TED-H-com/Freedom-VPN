import { expect, it } from 'vitest';
import { formatLocaleWithUtc } from '../datetime';

it('keeps local time and the exact ledger timestamp across locale changes', () => {
  const iso = '2026-10-25T01:30:00.123456Z';
  for (const locale of ['en', 'zh-TW', 'en'] as const) {
    const local = new Date(iso).toLocaleString(locale, {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hour12: false,
    });
    expect(formatLocaleWithUtc(iso, locale)).toBe(`${local} (${iso})`);
  }
  expect(formatLocaleWithUtc(null)).toBe('—');
  expect(formatLocaleWithUtc('invalid')).toBe('invalid');
});
