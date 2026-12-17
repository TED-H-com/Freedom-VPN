import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { PolicyDefinition } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The threat feed table says when each feed's verified copy was last
// updated, and what its last refresh error means in words before the code.

// Seeded by the mock threat feeds.
const FAILING_FEED = 'botnet-c2-feed';
const FAILING_FEED_LAST_GOOD_AT = '2026-10-28T10:00:00Z';
const NEW_FEED = 'phishing-bootstrap';
const SERVER_MESSAGE = 'Feed refresh failed; retaining last-good content.';

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

function renderDnsPage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/policies/dns']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function healthyFeed(policies: { items: PolicyDefinition[] }): PolicyDefinition {
  const feed = policies.items.find(
    (d) => d.type === 'threat_feed' && d.threat_feed_status?.last_result === 'success',
  );
  if (!feed?.threat_feed_status?.last_good_at) throw new Error('no healthy feed');
  return feed;
}

describe('admin threat feed words', () => {
  for (const [locale, dict] of LOCALES) {
    const at = (iso: string) => formatLocaleWithUtc(iso, locale);

    it(`TestDNS01_ThreatFeedSaysWhenItsCopyWasLastUpdated_${locale}`, async () => {
      const { container } = renderDnsPage(locale);
      const failing = await screen.findByTestId(
        `threat-feed-updated-${FAILING_FEED}`,
        undefined,
        { timeout: 10000 },
      );
      expect(failing.textContent).toBe(
        fill(dict['admin.dns.feed.updated'], { at: at(FAILING_FEED_LAST_GOOD_AT) }),
      );
      const healthy = healthyFeed(buildInitialPolicyDefinitions());
      expect(screen.getByTestId(`threat-feed-updated-${healthy.code}`).textContent).toBe(
        fill(dict['admin.dns.feed.updated'], {
          at: at(healthy.threat_feed_status?.last_good_at ?? ''),
        }),
      );
      // A feed with no verified copy has no update time to show.
      expect(screen.queryByTestId(`threat-feed-updated-${NEW_FEED}`)).toBeNull();
      expect(
        screen.getByRole('columnheader', {
          name: dict['admin.dns.threatFeedStatus.col.lastGoodSha256'],
        }),
      ).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_ThreatFeedErrorSaysWhatWentWrongThenItsCode_${locale}`, async () => {
      const { container } = renderDnsPage(locale);
      const words = await screen.findByTestId(
        `threat-feed-error-${FAILING_FEED}`,
        undefined,
        {
          timeout: 10000,
        },
      );
      expect(words.textContent).toBe(dict['admin.dns.feed.error.hashMismatch']);
      expect(
        screen.getByTestId(`threat-feed-error-code-${FAILING_FEED}`).textContent,
      ).toBe(fill(dict['admin.dns.feed.errorCode'], { code: 'HASH_MISMATCH' }));
      // The words come before the code, and control's English message, which
      // only repeats the status badge, is left out.
      const cell = screen.getByTestId(`threat-feed-failures-${FAILING_FEED}`);
      const text = cell.textContent ?? '';
      expect(text.indexOf(dict['admin.dns.feed.error.hashMismatch'])).toBeLessThan(
        text.indexOf('HASH_MISMATCH'),
      );
      expect(text).not.toContain(SERVER_MESSAGE);
      // A feed with no failure shows no error.
      expect(screen.queryByTestId(`threat-feed-error-${NEW_FEED}`)).toBeNull();
      expect(screen.queryByTestId(`threat-feed-error-code-${NEW_FEED}`)).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_ThreatFeedErrorWithNoWordsShowsControlMessage_${locale}`, async () => {
      const policies = buildInitialPolicyDefinitions();
      const failing = policies.items.find((d) => d.code === FAILING_FEED);
      if (!failing?.threat_feed_status) throw new Error('no failing feed');
      // NOT_IMPLEMENTED is a contract code control never sends for a feed.
      failing.threat_feed_status.last_error_code = 'NOT_IMPLEMENTED';
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderDnsPage(locale);
      const words = await screen.findByTestId(
        `threat-feed-error-${FAILING_FEED}`,
        undefined,
        {
          timeout: 10000,
        },
      );
      expect(words.textContent).toBe(SERVER_MESSAGE);
      expect(
        screen.getByTestId(`threat-feed-error-code-${FAILING_FEED}`).textContent,
      ).toBe(fill(dict['admin.dns.feed.errorCode'], { code: 'NOT_IMPLEMENTED' }));
      await assertAccessible(container);
    }, 20000);
  }
});
