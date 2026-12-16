import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { AppRoutes } from '../../App';
import {
  type DnsProfilePayload,
  type DomainRuleSetPayload,
  type PolicyDefinitionListResponse,
  type PolicyRevisionCreate,
  type ThreatFeedPayload,
} from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §12.4: the admin DNS page shows what control reports and nothing it does not.
// Control has no resolver list; each exit reports the resolver document it
// applied on its own node page.

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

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

// Policies whose DNS profile and rules use the code `family`.
function policiesWithProfile(code: string): PolicyDefinitionListResponse {
  const policies = buildInitialPolicyDefinitions();
  for (const def of policies.items) {
    for (const rev of [def.active_revision, def.latest_revision]) {
      if (rev?.type === 'dns_profile') {
        (rev.payload as DnsProfilePayload).profile_code = code;
      }
      if (rev?.type === 'domain_rule_set') {
        for (const rule of (rev.payload as DomainRuleSetPayload).rules) {
          if (rule.profile_id) rule.profile_id = code;
        }
      }
    }
  }
  return policies;
}

function capturePolicyCreates(): {
  bodies: PolicyRevisionCreate[];
  stop: () => void;
} {
  const bodies: PolicyRevisionCreate[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/policies') {
      void request
        .clone()
        .json()
        .then((b) => bodies.push(b as PolicyRevisionCreate));
    }
  };
  server.events.on('request:start', listener);
  return { bodies, stop: () => server.events.removeListener('request:start', listener) };
}

afterEach(() => {
  cleanup();
});

// Replaces a text field's value the way an operator pastes one in.
async function replaceText(
  user: ReturnType<typeof userEvent.setup>,
  testId: string,
  text: string,
) {
  const field = screen.getByTestId(testId);
  await user.clear(field);
  await user.click(field);
  await user.paste(text);
}

async function openThreatFeedForm(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByTestId('admin-dns-policy-page');
  await user.selectOptions(
    screen.getByTestId('extra-policy-schema-select'),
    'threat_feed',
  );
}

describe('Admin DNS policy page (§12.4)', () => {
  for (const [locale, invented, link] of [
    ['en', 'Controlled Resolver', 'Open the node list'],
    ['zh-TW', 'Controlled Resolver', '開啟節點列表'],
  ] as const) {
    it(`TestAdminDnsPolicy_ShowsNoInventedResolverStatus_${locale}`, async () => {
      const { container } = renderDnsPage(locale);
      const page = await screen.findByTestId('admin-dns-policy-page');
      expect(page).not.toHaveTextContent(invented);
      expect(page).not.toHaveTextContent('resolver-primary');
      expect(page).not.toHaveTextContent('example.net');

      const note = screen.getByTestId('dns-resolver-evidence-note');
      const nodes = within(note).getByRole('link', { name: link });
      expect(nodes).toHaveAttribute('href', '/admin/nodes');
      await assertAccessible(container);
    });
  }

  it('TestAdminDnsPolicy_NewRuleGetsAFreshIdForTheActiveProfile', async () => {
    const user = userEvent.setup();
    const policies = policiesWithProfile('family');
    server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
    const existing = new Set(
      policies.items.flatMap((d) =>
        d.active_revision?.type === 'domain_rule_set'
          ? (d.active_revision.payload as DomainRuleSetPayload).rules.map(
              (r) => r.rule_id,
            )
          : [],
      ),
    );
    const capture = capturePolicyCreates();
    try {
      renderDnsPage('en');
      await screen.findByTestId('admin-dns-policy-page');

      for (const domain of ['tracker.example.org', 'ads.example.org']) {
        await user.clear(screen.getByTestId('dns-domain-input'));
        await user.type(screen.getByTestId('dns-domain-input'), domain);
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        await waitFor(() =>
          expect(screen.getByTestId('dns-domain-input')).toHaveValue(''),
        );
      }
      await waitFor(() => expect(capture.bodies).toHaveLength(2));
    } finally {
      capture.stop();
    }

    const added = capture.bodies.map((body) => {
      expect(body.type).toBe('domain_rule_set');
      const rule = (body.payload as DomainRuleSetPayload).rules[0];
      if (rule === undefined) throw new Error('the new revision has no rules');
      return rule;
    });
    expect(added.map((r) => r.domain)).toEqual([
      'tracker.example.org',
      'ads.example.org',
    ]);
    for (const rule of added) {
      expect(rule.rule_id).toMatch(UUID);
      expect(existing.has(rule.rule_id)).toBe(false);
      expect(rule.profile_id).toBe('family');
    }
    expect(new Set(added.map((r) => r.rule_id)).size).toBe(2);
  });

  it('TestAdminDnsPolicy_NewProfileRevisionKeepsTheProfilesOwnSettings', async () => {
    const user = userEvent.setup();
    const policies = policiesWithProfile('family');
    const profileDef = policies.items.find((d) => d.type === 'dns_profile');
    const ruleSetDef = policies.items.find((d) => d.type === 'domain_rule_set');
    const current = profileDef?.active_revision?.payload as DnsProfilePayload;
    current.display_name = { en: 'Family Profile', 'zh-TW': '家庭設定檔' };
    current.blocked_ttl_seconds = 300;
    // The profile pins two of the three feeds; the third stays out.
    const failingFeed = policies.items.find((d) => d.code === 'botnet-c2-feed');
    current.threat_feed_revision_ids = [
      ...current.threat_feed_revision_ids,
      failingFeed?.active_revision_id ?? '',
    ];
    const pinnedFeeds = [...current.threat_feed_revision_ids];
    server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
    const capture = capturePolicyCreates();
    try {
      renderDnsPage('en');
      await screen.findByTestId('admin-dns-policy-page');
      await user.selectOptions(
        screen.getByTestId('extra-policy-schema-select'),
        'dns_profile',
      );
      await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
    } finally {
      capture.stop();
    }

    const body = capture.bodies[0];
    if (body === undefined) throw new Error('no revision was created');
    expect(body.type).toBe('dns_profile');
    expect(body.definition_id).toBe(profileDef?.definition_id);
    const payload = body.payload as DnsProfilePayload;
    expect(payload.profile_code).toBe('family');
    expect(payload.display_name).toEqual({ en: 'Family Profile', 'zh-TW': '家庭設定檔' });
    expect(payload.blocked_ttl_seconds).toBe(300);
    expect(payload.block_response).toBe(current.block_response);
    expect(payload.domain_rule_set_revision_ids).toEqual([
      ruleSetDef?.active_revision_id,
    ]);
    expect(payload.threat_feed_revision_ids).toEqual(pinnedFeeds);
  });

  it('TestDNS_ThreatFeedFormStartsFromTheFeedAndSendsOnlyWhatChanged', async () => {
    const user = userEvent.setup();
    const policies = buildInitialPolicyDefinitions();
    const feedDef = policies.items.find((d) => d.type === 'threat_feed');
    const rev = feedDef?.latest_revision ?? feedDef?.active_revision;
    if (feedDef === undefined || rev?.type !== 'threat_feed') {
      throw new Error('the mock has no threat feed');
    }
    const original = rev.payload as ThreatFeedPayload;
    server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
    const capture = capturePolicyCreates();
    try {
      renderDnsPage('en');
      await openThreatFeedForm(user);

      expect(screen.getByTestId('threat-feed-target-select')).toHaveValue(
        feedDef.definition_id,
      );
      expect(screen.queryByTestId('threat-feed-code-input')).toBeNull();
      expect(screen.getByTestId('threat-feed-provider-input')).toHaveValue(
        original.provider,
      );
      expect(screen.getByTestId('threat-feed-source-url-input')).toHaveValue(
        original.source_url,
      );
      expect(screen.getByTestId('threat-feed-valid-until-input')).toHaveValue(
        original.valid_until.slice(0, 10),
      );
      // A number input reports its value as a number.
      expect(screen.getByTestId('threat-feed-update-interval-input')).toHaveValue(
        original.update_interval_seconds,
      );

      await replaceText(
        user,
        'threat-feed-source-url-input',
        'https://intel.example.org/domains.txt',
      );
      await replaceText(user, 'threat-feed-content-sha256-input', 'AB'.repeat(32));
      await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
    } finally {
      capture.stop();
    }

    const body = capture.bodies[0];
    if (body === undefined) throw new Error('no revision was created');
    expect(body.type).toBe('threat_feed');
    expect(body.definition_id).toBe(feedDef.definition_id);
    expect(body.code).toBeUndefined();
    expect(body.payload).toEqual({
      ...original,
      source_url: 'https://intel.example.org/domains.txt',
      content_sha256: 'ab'.repeat(32),
    });
  }, 15000);

  it('TestDNS_ThreatFeedFormCreatesANewFeedFromWhatTheOperatorTyped', async () => {
    const user = userEvent.setup();
    const policies = buildInitialPolicyDefinitions();
    server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
    const capture = capturePolicyCreates();
    try {
      renderDnsPage('en');
      await openThreatFeedForm(user);
      await user.selectOptions(
        screen.getByTestId('threat-feed-target-select'),
        'new-feed',
      );
      expect(screen.getByTestId('threat-feed-provider-input')).toHaveValue('');
      expect(screen.getByTestId('threat-feed-update-interval-input')).toHaveValue(21600);

      await replaceText(user, 'threat-feed-code-input', 'urlhaus-domains');
      await replaceText(user, 'threat-feed-provider-input', 'Example Intel Co');
      await replaceText(
        user,
        'threat-feed-source-url-input',
        'https://intel.example.org/urlhaus.txt',
      );
      await user.selectOptions(screen.getByTestId('threat-feed-format-select'), 'hosts');
      await user.click(screen.getByTestId('threat-feed-category-malware'));
      await replaceText(user, 'threat-feed-content-sha256-input', 'cd'.repeat(32));
      await replaceText(user, 'threat-feed-max-size-input', '1048576');
      fireEvent.change(screen.getByTestId('threat-feed-valid-from-input'), {
        target: { value: '2027-01-01' },
      });
      fireEvent.change(screen.getByTestId('threat-feed-valid-until-input'), {
        target: { value: '2027-03-31' },
      });
      await replaceText(user, 'threat-feed-license-name-input', 'CC-BY-4.0');
      await replaceText(
        user,
        'threat-feed-license-url-input',
        'https://creativecommons.org/licenses/by/4.0/',
      );
      await replaceText(
        user,
        'threat-feed-commercial-basis-input',
        'Permitted under CC-BY-4.0 with attribution',
      );
      await replaceText(user, 'threat-feed-attribution-input', 'Example Intel Co');
      await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
    } finally {
      capture.stop();
    }

    const body = capture.bodies[0];
    if (body === undefined) throw new Error('no revision was created');
    expect(body.type).toBe('threat_feed');
    expect(body.definition_id).toBeUndefined();
    expect(body.code).toBe('urlhaus-domains');
    expect(body.payload).toEqual({
      provider: 'Example Intel Co',
      feed_code: 'urlhaus-domains',
      license_name: 'CC-BY-4.0',
      license_url: 'https://creativecommons.org/licenses/by/4.0/',
      commercial_use_basis: 'Permitted under CC-BY-4.0 with attribution',
      attribution: 'Example Intel Co',
      source_url: 'https://intel.example.org/urlhaus.txt',
      format: 'hosts',
      categories: ['malware'],
      content_sha256: 'cd'.repeat(32),
      max_size_bytes: '1048576',
      valid_from: '2027-01-01T00:00:00Z',
      valid_until: '2027-03-31T23:59:59Z',
      update_interval_seconds: 21600,
    });
  }, 15000);

  for (const [locale, lines] of [
    [
      'en',
      [
        'Code: Required',
        'Provider: Required',
        'Source address: Required',
        'Categories: Required',
        'File SHA-256: Required',
        'Commercial use basis: Required',
      ],
    ],
    ['zh-TW', ['代碼：必須填寫', '提供者：必須填寫', '授權網址：必須填寫']],
  ] as const) {
    it(`TestDNS_ThreatFeedFormNamesMissingFieldsAndSendsNothing_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await openThreatFeedForm(user);
        await user.selectOptions(
          screen.getByTestId('threat-feed-target-select'),
          'new-feed',
        );
        await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
        const problems = await screen.findByTestId('threat-feed-form-problems');
        for (const line of lines) {
          expect(problems).toHaveTextContent(line);
        }
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 15000);
  }
});
