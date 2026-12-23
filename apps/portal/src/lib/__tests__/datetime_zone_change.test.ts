import { expect, it, vi } from 'vitest';
import {
  formatLocaleWithUtc,
  formatTypedTimeInLocalZone,
  formatUtcCalendarMonth,
} from '../datetime';

it('TestENT01_SameLocaleFollowsChangedLocalZoneButLedgerMonthsStayUtc', () => {
  // Simulate the browser changing its default zone without changing the host.
  const original = Intl.DateTimeFormat;
  const offsetSpy = vi.spyOn(Date.prototype, 'getTimezoneOffset');
  let zone = 'UTC';
  function setZone(timeZone: string) {
    zone = timeZone;
    // Use the real zone rules for each instant, outside the construction count.
    const clock = new original('en', { timeZone, timeZoneName: 'longOffset' });
    offsetSpy.mockImplementation(function (this: Date) {
      const offset = clock
        .formatToParts(this)
        .find((part) => part.type === 'timeZoneName')!.value;
      if (offset === 'GMT') return 0;
      // GMT±hh:mm has the opposite sign to getTimezoneOffset().
      const minutes = Number(offset.slice(4, 6)) * 60 + Number(offset.slice(7));
      return offset[3] === '+' ? -minutes : minutes;
    });
  }

  const builds = { local: 0, named: 0, month: 0 };
  function formatter(
    locales?: Intl.LocalesArgument,
    options?: Intl.DateTimeFormatOptions,
  ) {
    if (options?.timeZone === 'UTC') builds.month++;
    else if (options?.timeZoneName === 'short') builds.named++;
    else builds.local++;
    return new original(locales, { timeZone: zone, ...options });
  }
  const spy = vi
    .spyOn(Intl, 'DateTimeFormat')
    .mockImplementation(formatter as typeof Intl.DateTimeFormat);
  try {
    const iso = '2026-11-01T11:12:13.123456Z';
    const read = (time = iso, locale: 'en' | 'zh-TW' = 'en') => [
      formatLocaleWithUtc(time, locale),
      formatTypedTimeInLocalZone(time, locale),
    ];
    setZone('UTC');
    const first = read();
    expect(read()).toEqual(first);
    expect(builds).toEqual({ local: 1, named: 1, month: 0 });

    setZone('Asia/Taipei');
    const second = read();
    expect(builds).toEqual({ local: 2, named: 2, month: 0 });
    expect(first[0]).toContain('11:12:13');
    expect(second[0]).toContain('19:12:13');
    expect(second[0]).toContain(iso);
    expect(second[1]).toContain('19:12:13');
    expect(second[1]).not.toBe(first[1]);

    setZone('UTC');
    expect(read()).toEqual(first);
    expect(builds).toEqual({ local: 3, named: 3, month: 0 });

    // London matches UTC in January, but moves an hour ahead in July.
    const summer = '2026-07-01T11:12:13Z';
    expect(read(summer)[0]).toContain('11:12:13');
    setZone('Europe/London');
    for (const text of read(summer)) expect(text).toContain('12:12:13');
    expect(builds).toEqual({ local: 4, named: 4, month: 0 });

    // Alternate languages and rows on either side of the spring clock change.
    for (const locale of ['en', 'zh-TW', 'en', 'zh-TW'] as const) {
      for (const text of read('2026-03-28T11:12:13Z', locale))
        expect(text).toContain('11:12:13');
      for (const text of read('2026-03-29T11:12:13Z', locale))
        expect(text).toContain('12:12:13');
    }
    expect(builds).toEqual({ local: 5, named: 5, month: 0 });

    const month = () =>
      formatUtcCalendarMonth('2026-11-01T00:00:00Z', '2026-12-01T00:00:00Z', 'en');
    setZone('America/Los_Angeles');
    expect(month()).toBe('November 2026');
    setZone('Asia/Taipei');
    expect(month()).toBe('November 2026');
    expect(builds).toEqual({ local: 5, named: 5, month: 1 });
  } finally {
    spy.mockRestore();
    offsetSpy.mockRestore();
  }
});
