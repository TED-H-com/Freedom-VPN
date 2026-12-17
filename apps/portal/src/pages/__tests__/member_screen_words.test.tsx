import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  buildMemberSelfForPersona,
  buildMemberUsageForPersona,
  type MockPersona,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Member screens name each device's operating system, the accounting month
// and a missing value in words, and never show a dash or a raw code where a
// value is missing.

// Seeded by the contract examples the mocks load.
const ANDROID_DEVICE_ID = '2df6c7df-e7e8-4bd4-9f2c-a5836dd0d8ea';
const MACOS_DEVICE_ID = '18fa8abd-79d4-43a5-8403-886930f651f9';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    android: 'Android',
    macos: 'macOS',
    unknown: 'Unknown system',
    month: 'October 2026',
    calendarMonthLabel: 'calendar month',
    rangeWords: 'until just before',
    authorizedTwo: 'Authorized devices: 2',
    notYet: 'Updated: not yet',
    none: 'None',
    speedLabel: 'Current speed and fair-use level',
    reasonLabel: 'About this status',
  },
  'zh-TW': {
    android: 'Android',
    macos: 'macOS',
    unknown: '未知系統',
    month: '2026年10月',
    calendarMonthLabel: '自然月',
    rangeWords: '前',
    authorizedTwo: '已授權裝置：2 台',
    notYet: '資料更新時間：尚未更新',
    none: '無',
    speedLabel: '目前速度與公平使用級距',
    reasonLabel: '狀態說明',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function renderAt(locale: Locale, path: string, persona: MockPersona = 'member_active') {
  cleanup();
  setMockPersona(persona);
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
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function deviceList(overrides: {
  device_limit?: number | null;
  platform?: string;
}): unknown {
  const list = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDeviceList);
  if (overrides.device_limit !== undefined) {
    (list as { device_limit: number | null }).device_limit = overrides.device_limit;
  }
  if (overrides.platform !== undefined) {
    (list.items[0] as { platform: string }).platform = overrides.platform;
  }
  return list;
}

describe('member screens in words', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestMEM02_DeviceListNamesEachDevicesSystem_${locale}`, async () => {
      const { container } = renderAt(locale, '/member/devices');
      const android = await screen.findByTestId(
        `member-device-platform-${ANDROID_DEVICE_ID}`,
      );
      expect(android.textContent).toBe(copy.android);
      expect(
        screen.getByTestId(`member-device-platform-${MACOS_DEVICE_ID}`).textContent,
      ).toBe(copy.macos);
      await assertAccessible(container);
    });

    it(`TestMEM02_ADeviceThatReportsNoSystemSaysSoInWords_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () =>
          HttpResponse.json(deviceList({ platform: 'unknown' })),
        ),
      );
      renderAt(locale, '/member/devices');
      const cell = await screen.findByTestId(
        `member-device-platform-${ANDROID_DEVICE_ID}`,
      );
      expect(cell.textContent).toBe(copy.unknown);
    });

    it(`TestMEM02_QuotaWithoutALimitCountsAuthorizedDevices_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () =>
          HttpResponse.json(deviceList({ device_limit: null })),
        ),
      );
      renderAt(locale, '/member/devices');
      const badge = await screen.findByTestId('device-quota-badge');
      expect(badge.textContent).toBe(copy.authorizedTwo);
      expect(badge.textContent).not.toContain('-');
    });

    it(`TestMEM02_AdminDeviceListNamesEachDevicesSystem_${locale}`, async () => {
      renderAt(locale, '/admin/devices', 'admin');
      const android = await screen.findByTestId(
        `admin-device-platform-${ANDROID_DEVICE_ID}`,
      );
      expect(android.textContent).toBe(copy.android);
      expect(
        screen.getByTestId(`admin-device-platform-${MACOS_DEVICE_ID}`).textContent,
      ).toBe(copy.macos);
    });

    it(`TestMTR04_UsagePageNamesTheAccountingMonth_${locale}`, async () => {
      const { container } = renderAt(locale, '/member/usage');
      const period = await screen.findByTestId('usage-period');
      expect(period.textContent).toContain(copy.month);
      expect(period.textContent).not.toContain('2026-10-01T00:00:00Z');
      expect(period.textContent).not.toContain('→');
      await assertAccessible(container);
    });

    it(`TestMTR04_APeriodThatIsNotOneMonthShowsBothTimes_${locale}`, async () => {
      const usage = buildMemberUsageForPersona('member_active');
      usage.period_start = '2026-10-01T00:00:00Z';
      usage.period_end = '2026-10-16T00:00:00Z';
      server.use(http.get('/api/v1/member/usage', () => HttpResponse.json(usage)));
      renderAt(locale, '/member/usage');
      const period = await screen.findByTestId('usage-period');
      expect(period.textContent).toContain(
        formatLocaleWithUtc(usage.period_start, locale),
      );
      expect(period.textContent).toContain(formatLocaleWithUtc(usage.period_end, locale));
      expect(period.textContent).not.toContain(copy.month);
      // A period that is not one month is not labelled as one, and says its
      // end is not part of it.
      expect(period.textContent).not.toContain(copy.calendarMonthLabel);
      expect(period.textContent).toContain(copy.rangeWords);
    });

    it(`TestMTR04_UsageNotYetCountedSaysSoInWords_${locale}`, async () => {
      const usage = buildMemberUsageForPersona('member_active');
      usage.aggregate_as_of = null;
      server.use(http.get('/api/v1/member/usage', () => HttpResponse.json(usage)));
      renderAt(locale, '/member/usage');
      const badge = await screen.findByTestId('usage-as-of-badge');
      expect(badge.textContent).toBe(copy.notYet);
    });

    it(`TestMTR04_SpeedCardAndBillingStatusNameThemselvesInPlainWords_${locale}`, async () => {
      renderAt(locale, '/member/usage');
      const card: HTMLElement = await screen.findByTestId('usage-speed-status-card');
      const label = card.querySelector('.stat-label');
      expect(label?.textContent).toBe(copy.speedLabel);
      expect(card.textContent).not.toContain('&');

      renderAt(locale, '/member/billing');
      const reason: HTMLElement = await screen.findByText(copy.reasonLabel, {
        selector: 'dt',
      });
      expect(reason.nextElementSibling?.tagName).toBe('DD');
    });

    it(`TestMEM01_ServicePageWithoutEmailOrPlanShowsNoDash_${locale}`, async () => {
      const me = buildMemberSelfForPersona('member_pending_payment');
      me.email = null;
      server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
      const { container } = renderAt(locale, '/member/service', 'member_pending_payment');
      const identity = await screen.findByTestId('member-identity');
      expect(identity.textContent).toBe(me.display_name);
      expect(screen.getByTestId('member-plan-name').textContent).toBe(copy.none);
      await assertAccessible(container);
    });

    it(`TestMEM01_ServicePageWithoutANameShowsOnlyTheEmail_${locale}`, async () => {
      const me = buildMemberSelfForPersona('member_active');
      me.display_name = null;
      server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
      renderAt(locale, '/member/service');
      const identity = await screen.findByTestId('member-identity');
      expect(identity.textContent).toBe(me.email);
      expect(identity.textContent).not.toContain('null');
    });
  }
});
