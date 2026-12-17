import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import type { MemberUsageResponse, UsageDay } from '../../api/types';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { buildMemberUsageForPersona } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The usage page draws the month as one bar per listed day, names the busiest
// day, and marks a day whose data is not final instead of drawing it as
// complete (§18.4, MTR04).

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    about: "Each bar is one day's recorded total, upload and download together.",
    busiest: 'Busiest day: 2026-10-06, 7.20 GB',
    nothingYet: 'Nothing has been recorded on these days yet.',
    notFinal:
      'A bar with a dashed outline is a day whose data is not final yet, so it shows only what was recorded so far.',
  },
  'zh-TW': {
    about: '每個長條是一天記錄到的總用量，包含上傳與下載。',
    busiest: '用量最多的一天：2026-10-06，7.20 GB',
    nothingYet: '這些日子還沒有記錄到用量。',
    notFinal: '虛線外框的長條代表該日資料尚未確定，只顯示目前已記錄的用量。',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function renderUsage(locale: Locale, usage?: MemberUsageResponse) {
  cleanup();
  setMockPersona('member_active');
  if (usage) {
    server.use(http.get('/api/v1/member/usage', () => HttpResponse.json(usage)));
  }
  return render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
        })
      }
    >
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/member/usage']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function bar(date: string): HTMLElement {
  return screen.getByTestId(`usage-chart-bar-${date}`);
}

describe('Daily usage chart on the usage page (§18.4, MTR04)', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestMTR04_UsageChartDrawsEachDayAndNamesTheBusiest_${locale}`, async () => {
      const { container } = renderUsage(locale);
      const chart = await screen.findByTestId('usage-daily-chart');
      // The mock month lists 28 complete days.
      expect(chart.querySelectorAll('.usage-chart-bar')).toHaveLength(28);
      expect(chart.querySelectorAll('.usage-chart-bar-partial')).toHaveLength(0);
      expect(bar('2026-10-06').style.height).toBe('100%');
      expect(bar('2026-10-02').style.height).toBe('33.3%');
      expect(chart.textContent).toContain(copy.about);
      expect(screen.getByTestId('usage-chart-busiest').textContent).toContain(
        copy.busiest,
      );
      expect(screen.queryByTestId('usage-chart-not-final')).not.toBeInTheDocument();
      // The bars are drawn for the eye; the table below carries the figures.
      expect(chart.querySelector('.usage-chart-bars')?.getAttribute('aria-hidden')).toBe(
        'true',
      );
      expect(screen.getByTestId('usage-daily-table')).toBeInTheDocument();
      await assertAccessible(container);
    });

    it(`TestMTR04_UsageChartMarksADayWhoseDataIsNotFinal_${locale}`, async () => {
      const usage = buildMemberUsageForPersona('member_active');
      const last = usage.days[usage.days.length - 1];
      if (!last) throw new Error('the mock month lists no days');
      last.quality = { ...last.quality, gap: true };
      renderUsage(locale, usage);
      await screen.findByTestId('usage-daily-chart');
      expect(bar(last.date).className).toContain('usage-chart-bar-partial');
      expect(bar('2026-10-01').className).not.toContain('usage-chart-bar-partial');
      expect(screen.getByTestId('usage-chart-not-final').textContent).toBe(copy.notFinal);
    });

    it(`TestMTR04_UsageChartSaysWhenNothingIsRecorded_${locale}`, async () => {
      const usage = buildMemberUsageForPersona('member_active');
      usage.days = usage.days.slice(0, 3).map((day: UsageDay) => ({
        ...day,
        upload_bytes: '0',
        download_bytes: '0',
        total_bytes: '0',
      }));
      renderUsage(locale, usage);
      await screen.findByTestId('usage-daily-chart');
      expect(bar('2026-10-01').style.height).toBe('0%');
      expect(screen.getByTestId('usage-chart-busiest').textContent).toBe(copy.nothingYet);
    });
  }

  it('TestMTR04_UsageWithNoListedDaysDrawsNoChart', async () => {
    const usage = buildMemberUsageForPersona('member_active');
    usage.days = [];
    renderUsage('en', usage);
    await screen.findByTestId('usage-daily-table');
    expect(screen.queryByTestId('usage-daily-chart')).not.toBeInTheDocument();
  });
});
