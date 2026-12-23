import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// Admin screens give a length of time in words in the chosen language
// instead of a bare count of seconds.

function renderAdmin(locale: Locale, path: string) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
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

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin lengths of time in words', () => {
  for (const [locale, dict] of LOCALES) {
    const words = (key: keyof typeof en, n: number) =>
      dict[key].replace('{n}', String(n));

    it(`TestDNS01_ThreatFeedAgeInWords_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/policies/dns');
      // The mock feed last refreshed 18000 seconds before control reported it.
      const failing = await screen.findByTestId(
        'threat-feed-last-good-botnet-c2-feed',
        undefined,
        { timeout: 10000 },
      );
      expect(failing).toHaveTextContent(
        dict['admin.dns.feed.age'].replace(
          '{age}',
          words('common.duration.hour.other', 5),
        ),
      );
      expect(failing).not.toHaveTextContent('18000');
      // A feed that has never refreshed says it has no verified copy, not an age.
      expect(
        screen.getByTestId('threat-feed-last-good-phishing-bootstrap').textContent,
      ).toBe(dict['admin.dns.feed.noLastGood']);
      await assertAccessible(container);
    }, 20000);

    it(`TestD065_OfflineServingLimitInSecondsAndWords_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/settings');
      const current = await screen.findByTestId('fleet-config-current-seconds');
      const oneDay = dict['admin.settings.secondsInWords']
        .replace('{seconds}', '86400')
        .replace('{words}', words('common.duration.day.one', 1));
      expect(current.textContent).toBe(oneDay);
      expect(screen.getByTestId('fleet-config-default-seconds').textContent).toBe(oneDay);
      await assertAccessible(container);
    });

    it(`TestSECOPS19_UsageOutboxOldestAgeInWords_${locale}`, async () => {
      renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const age = await screen.findByTestId('node-usage-outbox-oldest-age');
      // The oldest unsent usage event is 30 seconds older than the report.
      expect(age.textContent).toBe(
        `${words('common.duration.second.other', 30)} (2026-10-28T14:06:00Z)`,
      );
    });
  }
});
