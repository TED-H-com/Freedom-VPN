import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The web protection page says when protection does not apply and, as the
// acceptance test for encrypted DNS asks (AT21, DNS04), what a member can do
// about it on Android, in the common browsers and in other apps. It never
// presents web protection as a filter that cannot be bypassed.

function renderPage(locale: Locale) {
  cleanup();
  setMockPersona('member_active');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/member/dns-protection']}>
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

const NAMES = ['Android', 'Chrome', 'Edge', 'Firefox'];

describe('Web protection says how to keep it working (AT21, DNS04)', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestAT21_WebProtectionSaysHowToTurnOffPrivateDnsAndSecureDns_${locale}`, async () => {
      const { container } = renderPage(locale);
      await screen.findByTestId('member-dns-protection-page');
      const card = screen.getByTestId('dns-keep-card');
      expect(within(card).getByRole('heading', { level: 2 })).toHaveTextContent(
        dict['member.dns.keepTitle'],
      );
      const steps = within(screen.getByTestId('dns-keep-steps')).getAllByRole('listitem');
      expect(steps).toHaveLength(5);
      expect(steps[0]).toHaveTextContent(dict['member.dns.keepAndroid']);
      expect(steps[1]).toHaveTextContent(dict['member.dns.keepChrome']);
      expect(steps[2]).toHaveTextContent(dict['member.dns.keepEdge']);
      expect(steps[3]).toHaveTextContent(dict['member.dns.keepFirefox']);
      expect(steps[4]).toHaveTextContent(dict['member.dns.keepApps']);
      for (const name of NAMES) {
        expect(card).toHaveTextContent(name);
      }
      expect(card).toHaveTextContent('Private DNS');
      expect(card).toHaveTextContent(dict['member.dns.keepRestart']);
      await assertAccessible(container);
    });

    it(`TestDNS04_WebProtectionSaysWhatItBlocksInPlainWords_${locale}`, async () => {
      const { container } = renderPage(locale);
      const page: HTMLElement = await screen.findByTestId('member-dns-protection-page');
      const headings = within(page)
        .getAllByRole('heading', { level: 2 })
        .map((h: HTMLElement) => h.textContent);
      expect(headings).toEqual([
        dict['member.dns.scopeTitle'],
        dict['member.dns.limitationsTitle'],
        dict['member.dns.keepTitle'],
        dict['member.dns.falsePositiveTitle'],
      ]);
      // No resolver, interception or allowlist jargon, and no "&".
      expect(page.textContent).not.toMatch(
        /MITM|man-in-the-middle|resolver|allowlist|false positive|&|中間人|解析器|允許清單/i,
      );
      // The contact arrives with the member record after the page renders.
      await within(page).findByRole('link', { name: 'support@example.com' });
      expect(screen.getByTestId('dns-false-positive-body').textContent).toBe(
        dict['member.dns.falsePositiveBody'].replace('{email}', 'support@example.com'),
      );
      await assertAccessible(container);
    });

    it(`TestDNS04_WebProtectionIsNotCalledAFilterThatCannotBeBypassed_${locale}`, async () => {
      renderPage(locale);
      await screen.findByTestId('member-dns-protection-page');
      expect(screen.getByTestId('dns-keep-limit')).toHaveTextContent(
        dict['member.dns.keepLimit'],
      );
      expect(screen.getByTestId('dns-limitations-card')).toHaveTextContent(
        dict['member.dns.limitationsBody'],
      );
      expect(screen.getByTestId('dns-scope-card')).toHaveTextContent(
        dict['member.dns.scopeBody'],
      );
    });
  }
});
