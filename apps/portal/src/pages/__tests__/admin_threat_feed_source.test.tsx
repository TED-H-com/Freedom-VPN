import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { PolicyDefinition, ThreatFeedPayload } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslateFn, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatDurationWords } from '../../lib/duration';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The DNS page lists where each threat feed comes from, what it blocks, its
// license and why it may be used, and how long its approval lasts, so an
// operator can check a feed's terms and see when control stops using it.

const DAY = 86_400_000;

// Seeded by the mock threat feeds.
const APPROVED_FEED = 'standard';
const NOT_STARTED_FEED = 'phishing-bootstrap';
const ENDED_FEED = 'botnet-c2-feed';

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function translator(dict: typeof en): TranslateFn {
  return (key, params) => {
    let text: string = dict[key];
    for (const [k, v] of Object.entries(params ?? {})) {
      text = text.replaceAll(`{${k}}`, String(v));
    }
    return text;
  };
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

function feed(policies: { items: PolicyDefinition[] }, code: string): PolicyDefinition {
  const def = policies.items.find((d) => d.type === 'threat_feed' && d.code === code);
  if (!def) throw new Error(`no feed ${code}`);
  return def;
}

// Sets the payload a feed's active revision and newest revision carry.
function setPayload(
  def: PolicyDefinition,
  change: Partial<ThreatFeedPayload>,
): ThreatFeedPayload {
  for (const rev of [def.active_revision, def.latest_revision]) {
    if (rev?.type === 'threat_feed') rev.payload = { ...rev.payload, ...change };
  }
  const rev = def.active_revision ?? def.latest_revision;
  if (rev?.type !== 'threat_feed') throw new Error('no feed revision');
  return rev.payload;
}

function iso(ms: number): string {
  return new Date(ms).toISOString().replace(/\.\d{3}Z$/, 'Z');
}

// One feed approved for ten more days, one whose approval starts tomorrow and
// one whose approval ended yesterday.
function policiesWithWindows(now: number) {
  const policies = buildInitialPolicyDefinitions();
  const approved = setPayload(feed(policies, APPROVED_FEED), {
    valid_from: iso(now - DAY),
    valid_until: iso(now + 10 * DAY + 30 * 60_000),
    attribution: 'Feed data by Example Threat Intel',
  });
  const notStarted = setPayload(feed(policies, NOT_STARTED_FEED), {
    valid_from: iso(now + DAY),
    valid_until: iso(now + 30 * DAY),
  });
  const ended = setPayload(feed(policies, ENDED_FEED), {
    valid_from: iso(now - 30 * DAY),
    valid_until: iso(now - DAY),
  });
  server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
  return { approved, notStarted, ended };
}

describe('admin threat feed source', () => {
  for (const [locale, dict] of LOCALES) {
    const t = translator(dict);
    const at = (value: string) => formatLocaleWithUtc(value, locale);

    it(`TestDNS01_FeedSourceShowsProviderSourceLicenseAndBlocks_${locale}`, async () => {
      const { approved, ended } = policiesWithWindows(Date.now());
      const { container } = renderDnsPage(locale);
      const row = await screen.findByTestId(
        `threat-feed-source-row-${APPROVED_FEED}`,
        undefined,
        { timeout: 10000 },
      );
      expect(within(row).getByText(approved.provider)).toBeInTheDocument();
      expect(
        screen.getByTestId(`threat-feed-source-blocks-${APPROVED_FEED}`).textContent,
      ).toBe(
        approved.categories
          .map((c) => t(`admin.dns.threatFeedForm.category.${c}`))
          .join(t('admin.dns.feedSource.listSeparator')) +
          t('admin.dns.threatFeedForm.format.domainList'),
      );
      expect(
        screen.getByTestId(`threat-feed-source-url-${APPROVED_FEED}`).textContent,
      ).toBe(approved.source_url);
      const license = within(
        screen.getByTestId(`threat-feed-license-${APPROVED_FEED}`),
      ).getByRole('link', { name: approved.license_name });
      expect(license).toHaveAttribute('href', approved.license_url);
      expect(license).toHaveAttribute('target', '_blank');
      expect(license).toHaveAttribute('rel', 'noopener noreferrer');
      expect(
        screen.getByTestId(`threat-feed-commercial-basis-${APPROVED_FEED}`).textContent,
      ).toBe(
        t('admin.dns.feedSource.commercialBasis', {
          basis: approved.commercial_use_basis,
        }),
      );
      expect(
        screen.getByTestId(`threat-feed-attribution-${APPROVED_FEED}`).textContent,
      ).toBe(t('admin.dns.feedSource.attribution', { text: approved.attribution ?? '' }));
      // A feed with no attribution shows none.
      expect(ended.attribution).toBeNull();
      expect(screen.queryByTestId(`threat-feed-attribution-${ENDED_FEED}`)).toBeNull();
      for (const key of [
        'admin.dns.feedSource.col.feed',
        'admin.dns.feedSource.col.blocks',
        'admin.dns.feedSource.col.source',
        'admin.dns.feedSource.col.license',
        'admin.dns.feedSource.col.approval',
      ] as const) {
        expect(screen.getByRole('columnheader', { name: dict[key] })).toBeInTheDocument();
      }
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_FeedApprovalSaysWhetherControlUsesTheFeed_${locale}`, async () => {
      const { approved, notStarted, ended } = policiesWithWindows(Date.now());
      const { container } = renderDnsPage(locale);
      const state = await screen.findByTestId(
        `threat-feed-approval-state-${APPROVED_FEED}`,
        undefined,
        { timeout: 10000 },
      );
      expect(state.textContent).toBe(dict['admin.dns.feedSource.approval.approved']);
      expect(
        screen.getByTestId(`threat-feed-approval-period-${APPROVED_FEED}`).textContent,
      ).toBe(
        t('admin.dns.feedSource.period', {
          from: at(approved.valid_from),
          until: at(approved.valid_until),
        }),
      );
      expect(
        screen.getByTestId(`threat-feed-approval-left-${APPROVED_FEED}`).textContent,
      ).toBe(
        t('admin.dns.feedSource.timeLeft', {
          duration: formatDurationWords(10 * 86_400, locale, t),
        }),
      );
      expect(
        screen.queryByTestId(`threat-feed-approval-note-${APPROVED_FEED}`),
      ).toBeNull();

      expect(
        screen.getByTestId(`threat-feed-approval-state-${NOT_STARTED_FEED}`).textContent,
      ).toBe(dict['admin.dns.feedSource.approval.notStarted']);
      expect(
        screen.getByTestId(`threat-feed-approval-note-${NOT_STARTED_FEED}`).textContent,
      ).toBe(dict['admin.dns.feedSource.notStartedNote']);
      expect(
        screen.getByTestId(`threat-feed-approval-period-${NOT_STARTED_FEED}`).textContent,
      ).toBe(
        t('admin.dns.feedSource.period', {
          from: at(notStarted.valid_from),
          until: at(notStarted.valid_until),
        }),
      );
      expect(
        screen.queryByTestId(`threat-feed-approval-left-${NOT_STARTED_FEED}`),
      ).toBeNull();

      expect(
        screen.getByTestId(`threat-feed-approval-state-${ENDED_FEED}`).textContent,
      ).toBe(dict['admin.dns.feedSource.approval.ended']);
      const endedNote = screen.getByTestId(`threat-feed-approval-note-${ENDED_FEED}`);
      expect(endedNote.textContent).toBe(dict['admin.dns.feedSource.endedNote']);
      expect(endedNote).toHaveClass('text-danger');
      expect(
        screen.getByTestId(`threat-feed-approval-period-${ENDED_FEED}`).textContent,
      ).toBe(
        t('admin.dns.feedSource.period', {
          from: at(ended.valid_from),
          until: at(ended.valid_until),
        }),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_FeedSourceSaysWhenNoRevisionIsActiveOrOneWaits_${locale}`, async () => {
      const policies = buildInitialPolicyDefinitions();
      const inactive = feed(policies, NOT_STARTED_FEED);
      inactive.active_revision_id = null;
      inactive.active_revision = undefined;
      const waiting = feed(policies, APPROVED_FEED);
      const active = waiting.active_revision;
      if (active?.type !== 'threat_feed') throw new Error('no active feed');
      waiting.latest_revision = {
        ...active,
        revision_id: '0b7c4f5e-8d1a-4f3c-9a2b-6e5d4c3b2a10',
        revision: '5',
        payload: { ...active.payload, provider: 'Newer provider' },
      };
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderDnsPage(locale);
      const notActive = await screen.findByTestId(
        `threat-feed-source-inactive-${NOT_STARTED_FEED}`,
        undefined,
        { timeout: 10000 },
      );
      expect(notActive.textContent).toBe(dict['admin.dns.feedSource.notActive']);
      expect(
        screen.getByTestId(`threat-feed-source-waiting-${APPROVED_FEED}`).textContent,
      ).toBe(t('admin.dns.feedSource.waiting', { revision: '5' }));
      // The row shows what control uses, not the revision that waits.
      const row = screen.getByTestId(`threat-feed-source-row-${APPROVED_FEED}`);
      expect(within(row).queryByText('Newer provider')).toBeNull();
      expect(within(row).getByText(active.payload.provider)).toBeInTheDocument();
      // A feed in use with nothing waiting shows neither note.
      expect(
        screen.queryByTestId(`threat-feed-source-inactive-${ENDED_FEED}`),
      ).toBeNull();
      expect(screen.queryByTestId(`threat-feed-source-waiting-${ENDED_FEED}`)).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_FeedSourcesSayWhenThereAreNone_${locale}`, async () => {
      const policies = buildInitialPolicyDefinitions();
      policies.items = policies.items.filter((d) => d.type !== 'threat_feed');
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderDnsPage(locale);
      const empty = await screen.findByTestId('threat-feed-sources-empty', undefined, {
        timeout: 10000,
      });
      expect(empty.textContent).toBe(dict['admin.dns.feedSource.none']);
      await assertAccessible(container);
    }, 20000);
  }
});
