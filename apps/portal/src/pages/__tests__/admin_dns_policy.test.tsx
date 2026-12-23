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
  getUserErrorMessage,
  type DnsProfilePayload,
  type DomainRuleSetPayload,
  type PolicyActivateRequest,
  type PolicyDefinitionListResponse,
  type PolicyRevisionCreate,
  type Release,
  type ReleaseListResponse,
  type ReleaseSupportPayload,
  type ThreatFeedPayload,
} from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  buildInitialPolicyDefinitions,
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  PRIMARY_DNS_RULESET_DEFINITION_ID,
  PRIMARY_RELEASE_ID,
} from '../../mocks/data';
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

function captureRuleSetActivations(): {
  bodies: PolicyActivateRequest[];
  stop: () => void;
} {
  const bodies: PolicyActivateRequest[] = [];
  const path = `/api/v1/admin/policies/${PRIMARY_DNS_RULESET_DEFINITION_ID}/activate`;
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === path) {
      void request
        .clone()
        .json()
        .then((b) => bodies.push(b as PolicyActivateRequest));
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

async function openReleaseSupportForm(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByTestId('admin-dns-policy-page');
  await user.selectOptions(
    screen.getByTestId('extra-policy-schema-select'),
    'release_support',
  );
}

// The mock fleet's releases: 1.1.0 (approved) and 1.0.9 (may keep running),
// plus any extra release a test registers.
function releaseList(...extra: Release[]): ReleaseListResponse {
  const list = createInitialMockState('admin').releaseList;
  list.items.push(...extra);
  return list;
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

      await replaceText(user, 'dns-reason-input', 'Ad networks seen on the family plan');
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
      await replaceText(user, 'extra-policy-reason-input', 'Weekly feed review');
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

  for (const [locale, lines] of [
    [
      'en',
      [
        'Profile code: Required',
        'Chinese name: Required',
        'How long devices keep a blocked answer: Required',
      ],
    ],
    [
      'zh-TW',
      ['設定檔代碼：必須填寫', '中文名稱：必須填寫', '裝置保留封鎖回應的時間：必須填寫'],
    ],
  ] as const) {
    it(`TestDNS_FirstProfileTakesTheOperatorsSettings_${locale}`, async () => {
      const user = userEvent.setup();
      const policies = buildInitialPolicyDefinitions();
      policies.items = policies.items.filter((d) => d.type !== 'dns_profile');
      const ruleSetDef = policies.items.find((d) => d.type === 'domain_rule_set');
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        await user.selectOptions(
          screen.getByTestId('extra-policy-schema-select'),
          'dns_profile',
        );
        // §12.5: nothing is filled in for the operator, and the blocked
        // answer starts at the contract's recommended value.
        expect(screen.getByTestId('dns-profile-new-fields')).toBeInTheDocument();
        expect(screen.getByTestId('dns-profile-code-input')).toHaveValue('');
        expect(screen.getByTestId('dns-profile-name-zh-input')).toHaveValue('');
        expect(screen.getByTestId('dns-profile-name-en-input')).toHaveValue('');
        expect(screen.getByTestId('dns-profile-blocked-ttl-input')).toHaveValue('');
        expect(screen.getByTestId('dns-profile-block-response-select')).toHaveValue(
          'nxdomain',
        );

        await replaceText(user, 'extra-policy-reason-input', 'First profile');
        await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
        const problems = await screen.findByTestId('dns-profile-form-problems');
        for (const line of lines) {
          expect(problems).toHaveTextContent(line);
        }
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);

        await replaceText(user, 'dns-profile-code-input', 'family');
        await replaceText(user, 'dns-profile-name-zh-input', '家庭設定檔');
        await replaceText(user, 'dns-profile-blocked-ttl-input', '300');
        await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
      } finally {
        capture.stop();
      }

      const body = capture.bodies[0];
      if (body === undefined) throw new Error('no revision was created');
      expect(body.type).toBe('dns_profile');
      expect(body.definition_id).toBeUndefined();
      expect(body.code).toBe('family');
      expect(body.payload).toEqual({
        profile_code: 'family',
        display_name: { 'zh-TW': '家庭設定檔' },
        block_response: 'nxdomain',
        blocked_ttl_seconds: 300,
        domain_rule_set_revision_ids: [ruleSetDef?.active_revision_id],
        // The first profile pins every threat feed that is active now.
        threat_feed_revision_ids: policies.items
          .filter((d) => d.type === 'threat_feed' && d.active_revision_id)
          .map((d) => d.active_revision_id),
      });
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, codeRequired] of [
    ['en', 'Code: Required'],
    ['zh-TW', '代碼：必須填寫'],
  ] as const) {
    it(`TestDNS_FreshInstallCreatesTheRuleSetFromTheFirstRule_${locale}`, async () => {
      const user = userEvent.setup();
      const policies = buildInitialPolicyDefinitions();
      policies.items = policies.items.filter(
        (d) => d.type !== 'domain_rule_set' && d.type !== 'dns_profile',
      );
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        // The page opens with nothing to publish or roll back.
        await screen.findByTestId('admin-dns-policy-page');
        expect(screen.getByTestId('dns-no-rule-set-note')).toBeInTheDocument();
        expect(screen.getByTestId('dns-publish-bundle-btn')).toBeDisabled();
        expect(screen.getByTestId('dns-rollback-btn')).toBeDisabled();
        expect(screen.getByTestId('dns-rule-set-code-input')).toHaveValue('');

        await replaceText(user, 'dns-domain-input', 'tracker.example.com');
        await replaceText(user, 'dns-reason-input', 'First block');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        expect(await screen.findByTestId('dns-rule-set-code-problem')).toHaveTextContent(
          codeRequired,
        );
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);

        await replaceText(user, 'dns-rule-set-code-input', 'family-rules');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
      } finally {
        capture.stop();
      }

      const body = capture.bodies[0];
      if (body === undefined) throw new Error('no revision was created');
      expect(body.type).toBe('domain_rule_set');
      expect(body.definition_id).toBeUndefined();
      expect(body.code).toBe('family-rules');
      const rules = (body.payload as DomainRuleSetPayload).rules;
      expect(rules).toHaveLength(1);
      // With no profile yet the rule applies to every profile, and it is the
      // first revision of the new rule set.
      expect(rules[0]).toMatchObject({
        profile_id: null,
        domain: 'tracker.example.com',
        include_subdomains: true,
        action: 'block',
        reason: 'admin_rule',
        revision: '1',
      });
      expect(rules[0]?.rule_id).toMatch(UUID);
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, text] of [
    [
      'en',
      {
        block: 'Block',
        allow: 'Allow',
        yes: 'Yes',
        no: 'No',
        admin: 'Added by an admin',
        falsePositive: 'A threat feed blocked it by mistake',
        remove: 'Remove',
        types: ['DNS profile', 'Threat feed', 'Release support'],
      },
    ],
    [
      'zh-TW',
      {
        block: '封鎖',
        allow: '允許',
        yes: '是',
        no: '否',
        admin: '管理員新增',
        falsePositive: '威脅名單誤擋',
        remove: '移除',
        types: ['DNS 設定檔', '威脅情報名單', '發行支援'],
      },
    ],
  ] as const) {
    it(`TestDNS_RulesAndPolicyTypesInWords_${locale}`, async () => {
      const policies = buildInitialPolicyDefinitions();
      const ruleSetDef = policies.items.find((d) => d.type === 'domain_rule_set');
      const rev = ruleSetDef?.active_revision;
      if (rev?.type !== 'domain_rule_set') throw new Error('the mock has no rule set');
      const payload = rev.payload as DomainRuleSetPayload;
      const first = payload.rules[0];
      if (first === undefined) throw new Error('the mock rule set has no rules');
      payload.rules = [
        {
          ...first,
          domain: 'ads.example.com',
          include_subdomains: true,
          action: 'block',
          reason: 'admin_rule',
        },
        {
          ...first,
          rule_id: '7c1e2f4a-9b3d-4e8f-a1c2-3d4e5f6a7b8c',
          domain: 'shop.example.com',
          include_subdomains: false,
          action: 'allow',
          reason: 'false_positive',
        },
        {
          ...first,
          rule_id: '8d2f3a5b-0c4e-4f9a-b2d3-4e5f6a7b8c9d',
          domain: 'partner.example.com',
          include_subdomains: true,
          action: 'block',
          reason: 'partner_request',
        },
      ];
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderDnsPage(locale);
      await screen.findByTestId('admin-dns-policy-page');

      const rows = within(screen.getByTestId('dns-rules-table')).getAllByRole('row');
      const cells = rows.slice(1).map((row) =>
        within(row)
          .getAllByRole('cell')
          .map((c) => c.textContent),
      );
      // Nothing waits to be published, so each rule in use can be removed
      // from the next revision.
      expect(cells).toEqual([
        ['ads.example.com', text.block, text.yes, text.admin, text.remove],
        ['shop.example.com', text.allow, text.no, text.falsePositive, text.remove],
        // A reason code the portal does not know stays as control reports it.
        ['partner.example.com', text.block, text.yes, 'partner_request', text.remove],
      ]);

      const options = within(screen.getByTestId('extra-policy-schema-select'))
        .getAllByRole('option')
        .map((o) => o.textContent);
      expect(options).toEqual([...text.types]);
      await assertAccessible(container);
    }, 15000);
  }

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
      await replaceText(user, 'extra-policy-reason-input', 'Weekly feed review');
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
      await replaceText(user, 'extra-policy-reason-input', 'Weekly feed review');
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
  it('TestDNS_ReleaseSupportFormStartsFromThePolicyAndSendsTheOperatorsChoice', async () => {
    const user = userEvent.setup();
    const policies = buildInitialPolicyDefinitions();
    const relDef = policies.items.find((d) => d.type === 'release_support');
    const rev = relDef?.latest_revision ?? relDef?.active_revision;
    if (relDef === undefined || rev?.type !== 'release_support') {
      throw new Error('the mock has no release support policy');
    }
    const original = rev.payload as ReleaseSupportPayload;
    expect(original.approved_release_ids).toEqual([PRIMARY_RELEASE_ID]);
    const base = releaseList().items[0];
    if (base === undefined) throw new Error('the mock has no release');
    const newRelease: Release = {
      ...base,
      release_id: '4a1f6c2e-8d3b-4f7a-9c1e-2b5d7e9f0a13',
      product_version: '1.2.0',
      release_sequence: '43',
      support_state: 'not_approved',
      serving_allowed: false,
      is_fleet_default: false,
    };
    server.use(
      http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)),
      http.get('/api/v1/admin/releases', () =>
        HttpResponse.json(releaseList(newRelease)),
      ),
    );
    const capture = capturePolicyCreates();
    try {
      renderDnsPage('en');
      await openReleaseSupportForm(user);

      const rows = await screen.findByTestId('release-support-releases');
      const primary = await within(rows).findByLabelText('1.1.0 (sequence 42)');
      expect(primary).toHaveValue('approved');
      expect(within(rows).getByLabelText('1.0.9 (sequence 41)')).toHaveValue('serving');
      expect(within(rows).getByLabelText('1.2.0 (sequence 43)')).toHaveValue('unlisted');
      expect(rows).toHaveTextContent('Signature checked');
      expect(rows).not.toHaveTextContent('Not in the release list');

      await user.selectOptions(
        screen.getByTestId(`release-support-choice-${FALLBACK_RELEASE_ID}`),
        'revoked',
      );
      await user.selectOptions(
        screen.getByTestId(`release-support-choice-${newRelease.release_id}`),
        'approved',
      );
      await replaceText(user, 'extra-policy-reason-input', 'Weekly feed review');
      await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
    } finally {
      capture.stop();
    }

    const body = capture.bodies[0];
    if (body === undefined) throw new Error('no revision was created');
    expect(body.type).toBe('release_support');
    expect(body.definition_id).toBe(relDef.definition_id);
    expect(body.payload).toEqual({
      approved_release_ids: [PRIMARY_RELEASE_ID, newRelease.release_id],
      revoked_release_ids: [FALLBACK_RELEASE_ID],
      minimum_serving_version: {
        serving_release_ids: [PRIMARY_RELEASE_ID, newRelease.release_id],
      },
    });
  }, 15000);

  it('TestDNS_ReleaseSupportFormKeepsAPolicyReleaseMissingFromTheList', async () => {
    const user = userEvent.setup();
    const policies = buildInitialPolicyDefinitions();
    const capture = capturePolicyCreates();
    // The list shows only 1.1.0; the policy also names 1.0.9.
    const onlyPrimary = releaseList();
    onlyPrimary.items = onlyPrimary.items.filter(
      (r) => r.release_id === PRIMARY_RELEASE_ID,
    );
    server.use(
      http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)),
      http.get('/api/v1/admin/releases', () => HttpResponse.json(onlyPrimary)),
    );
    try {
      renderDnsPage('en');
      await openReleaseSupportForm(user);
      const rows = await screen.findByTestId('release-support-releases');
      await within(rows).findByLabelText('1.1.0 (sequence 42)');
      expect(within(rows).getByLabelText(FALLBACK_RELEASE_ID)).toHaveValue('serving');
      expect(rows).toHaveTextContent('Not in the release list');
      await replaceText(user, 'extra-policy-reason-input', 'Weekly feed review');
      await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
    } finally {
      capture.stop();
    }
    const body = capture.bodies[0];
    if (body === undefined) throw new Error('no revision was created');
    // Nothing changed, so the lists go back as the policy has them.
    expect(body.payload).toEqual({
      approved_release_ids: [PRIMARY_RELEASE_ID],
      revoked_release_ids: [],
      minimum_serving_version: {
        serving_release_ids: [FALLBACK_RELEASE_ID, PRIMARY_RELEASE_ID],
      },
    });
  }, 15000);

  for (const [locale, link, line] of [
    [
      'en',
      'Releases & Updates',
      'Releases nodes may run: At least one release is needed',
    ],
    ['zh-TW', '發行與更新', '節點可執行的版本：至少需要一個版本'],
  ] as const) {
    it(`TestDNS_ReleaseSupportFormWithoutReleasesSendsNothing_${locale}`, async () => {
      const user = userEvent.setup();
      const policies = buildInitialPolicyDefinitions();
      policies.items = policies.items.filter((d) => d.type !== 'release_support');
      const empty = releaseList();
      empty.items = [];
      server.use(
        http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)),
        http.get('/api/v1/admin/releases', () => HttpResponse.json(empty)),
      );
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await openReleaseSupportForm(user);
        const note = await screen.findByTestId('release-support-no-releases');
        expect(within(note).getByRole('link', { name: link })).toHaveAttribute(
          'href',
          '/admin/updates',
        );
        await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
        const problems = await screen.findByTestId('release-support-form-problems');
        expect(problems).toHaveTextContent(line);
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);
      } finally {
        capture.stop();
      }
      expect(container).not.toHaveTextContent('0195f100');
      await assertAccessible(container);
    }, 15000);
  }
  for (const [locale, line] of [
    ['en', 'Reason: Required'],
    ['zh-TW', '原因：必須填寫'],
  ] as const) {
    it(`TestDNS_RuleAndRevisionWaitForTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        expect(screen.getByTestId('dns-reason-input')).toHaveValue('');
        expect(screen.getByTestId('extra-policy-reason-input')).toHaveValue('');

        await replaceText(user, 'dns-domain-input', 'tracker.example.org');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        expect(await screen.findByTestId('dns-reason-required')).toHaveTextContent(line);
        expect(screen.getByTestId('dns-reason-input')).toHaveAttribute(
          'aria-invalid',
          'true',
        );

        await user.selectOptions(
          screen.getByTestId('extra-policy-schema-select'),
          'dns_profile',
        );
        await replaceText(user, 'extra-policy-reason-input', '   ');
        await user.click(screen.getByTestId('create-extra-policy-revision-btn'));
        expect(
          await screen.findByTestId('extra-policy-reason-required'),
        ).toHaveTextContent(line);

        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);

        await replaceText(
          user,
          'dns-reason-input',
          'Ad networks seen on the family plan',
        );
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        expect(capture.bodies[0]?.reason).toBe('Ad networks seen on the family plan');
        expect(screen.queryByTestId('dns-reason-required')).toBeNull();
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 15000);
  }

  for (const [locale, text] of [
    [
      'en',
      {
        nothing: 'No new revision to publish',
        rollback: 'Roll back to revision 11',
        required: 'Reason: Required',
      },
    ],
    [
      'zh-TW',
      {
        nothing: '沒有新的版本可以發布',
        rollback: '回復至第 11 版',
        required: '原因：必須填寫',
      },
    ],
  ] as const) {
    it(`TestDNS_RollBackGoesToTheRevisionBeforeTheActiveOneWithTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureRuleSetActivations();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        // Revision 12 is active and newest, so there is nothing to publish.
        const publish = screen.getByTestId('dns-publish-bundle-btn');
        expect(publish).toBeDisabled();
        expect(publish).toHaveTextContent(text.nothing);
        const rollback = screen.getByTestId('dns-rollback-btn');
        expect(rollback).toHaveTextContent(text.rollback);
        expect(screen.getByTestId('dns-activation-reason-input')).toHaveValue('');

        await user.click(rollback);
        expect(
          await screen.findByTestId('dns-activation-reason-required'),
        ).toHaveTextContent(text.required);
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);

        await replaceText(
          user,
          'dns-activation-reason-input',
          'Revision 12 blocks a bank',
        );
        await user.click(screen.getByTestId('dns-rollback-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        expect(capture.bodies[0]).toEqual({
          revision_id: '1198841d-bd48-4a11-97a4-87c59517157a',
          reason: 'Revision 12 blocks a bank',
        });
        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        expect(screen.queryByTestId('dns-activation-reason-required')).toBeNull();
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 15000);
  }

  it('TestDNS_PublishSendsTheNewRuleSetRevision', async () => {
    const user = userEvent.setup();
    const activations = captureRuleSetActivations();
    renderDnsPage('en');
    try {
      await screen.findByTestId('admin-dns-policy-page');
      expect(screen.getByTestId('dns-publish-bundle-btn')).toBeDisabled();

      await replaceText(user, 'dns-reason-input', 'Ad networks seen on the family plan');
      await replaceText(user, 'dns-domain-input', 'tracker.example.org');
      await user.click(screen.getByTestId('dns-add-rule-btn'));

      const publish = await screen.findByRole('button', {
        name: /^Publish revision \d+$/,
      });
      expect(publish).toBeEnabled();
      const revision = /(\d+)$/.exec(publish.textContent ?? '')?.[1] ?? '';
      // Rolling back still goes to the revision before the active one.
      expect(screen.getByTestId('dns-rollback-btn')).toHaveTextContent(
        'Roll back to revision 11',
      );

      await replaceText(
        user,
        'dns-activation-reason-input',
        'Publish the family plan rules',
      );
      await user.click(publish);
      await waitFor(() => expect(activations.bodies).toHaveLength(1));
      expect(activations.bodies[0]?.reason).toBe('Publish the family plan rules');
      expect(activations.bodies[0]?.revision_id).toBe(
        `8d3b9d9a-d489-4583-a054-${revision.padStart(12, '0')}`,
      );
      expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
    } finally {
      activations.stop();
    }
  }, 15000);

  for (const [locale, waiting] of [
    [
      'en',
      (revision: number, count: number) =>
        `Revision ${revision} is waiting to be published (${count} rules)`,
    ],
    [
      'zh-TW',
      (revision: number, count: number) => `第 ${revision} 版等待發布（${count} 條規則）`,
    ],
  ] as const) {
    it(`TestDNS_RulesAddedOneAfterAnotherStayInTheWaitingRevision_${locale}`, async () => {
      const user = userEvent.setup();
      const ruleSet = buildInitialPolicyDefinitions().items.find(
        (d) => d.type === 'domain_rule_set',
      );
      const inUse =
        ruleSet?.active_revision?.type === 'domain_rule_set'
          ? (ruleSet.active_revision.payload as DomainRuleSetPayload).rules.length
          : 0;
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        expect(screen.queryByTestId('dns-pending-rules')).toBeNull();

        await replaceText(
          user,
          'dns-reason-input',
          'Ad networks seen on the family plan',
        );
        await replaceText(user, 'dns-domain-input', 'tracker.example.org');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        const pending = await screen.findByTestId('dns-pending-rules');
        expect(within(pending).getByRole('heading', { level: 2 })).toHaveTextContent(
          waiting(13, inUse + 1),
        );
        expect(screen.getByTestId('dns-pending-rules-table')).toHaveTextContent(
          'tracker.example.org',
        );

        await replaceText(user, 'dns-domain-input', 'ads.example.org');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(2));
        const second = (capture.bodies[1]?.payload as DomainRuleSetPayload).rules;
        expect(second.map((r) => r.domain).slice(0, 2)).toEqual([
          'ads.example.org',
          'tracker.example.org',
        ]);
        expect(second).toHaveLength(inUse + 2);

        await waitFor(() =>
          expect(
            within(screen.getByTestId('dns-pending-rules')).getByRole('heading', {
              level: 2,
            }),
          ).toHaveTextContent(waiting(14, inUse + 2)),
        );
        // The resolvers keep the active rules until the revision is published.
        expect(
          within(screen.getByTestId('dns-rules-table')).queryByText(
            'tracker.example.org',
          ),
        ).toBeNull();
        expect(
          within(screen.getByTestId('dns-rules-table')).getAllByRole('row'),
        ).toHaveLength(inUse + 1);
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, text] of [
    [
      'en',
      {
        invalid: 'Enter a domain name only, without https://, a port, a path or a query.',
        feeds: 'No rule in use matches. Each resolver checks the enabled threat feeds',
        blocked: 'Blocked by a rule in use',
        matched: 'Checked as sub.example.com, matched by the rule for example.com',
      },
    ],
    [
      'zh-TW',
      {
        invalid: '只輸入網域名稱',
        feeds: '沒有使用中的規則符合。已啟用的威脅名單由各解析器檢查',
        blocked: '使用中的規則會阻擋',
        matched: '以 sub.example.com 檢查，符合 example.com 的規則',
      },
    ],
  ] as const) {
    it(`TestDNS_DomainCheckUsesOnlyTheRulesInUse_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderDnsPage(locale);
      await screen.findByTestId('admin-dns-policy-page');
      expect(screen.getByTestId('dns-preview-input')).toHaveValue('');
      expect(screen.queryByTestId('dns-preview-result')).toBeNull();
      expect(screen.queryByTestId('dns-preview-invalid')).toBeNull();

      await replaceText(user, 'dns-preview-input', 'https://bad.example.com/login');
      expect(screen.getByTestId('dns-preview-invalid')).toHaveTextContent(text.invalid);
      expect(screen.queryByTestId('dns-preview-result')).toBeNull();

      // No rule matches and a feed is enabled: the page does not guess the feed.
      await replaceText(
        user,
        'dns-preview-input',
        'login.phishing-login.example.invalid',
      );
      expect(screen.queryByTestId('dns-preview-invalid')).toBeNull();
      expect(screen.getByTestId('dns-preview-result')).toHaveTextContent(text.feeds);

      await replaceText(user, 'dns-preview-input', 'Sub.Example.COM.');
      const result = screen.getByTestId('dns-preview-result');
      expect(result).toHaveTextContent(text.blocked);
      expect(result).toHaveTextContent(text.matched);
      await assertAccessible(container);
    }, 15000);
  }
});

// §12.5 and §18.1: the domain check is where an operator finds a false block,
// so it offers the fix the priority order allows. An admin allow outranks the
// threat feeds but never an admin block.
describe('Fixing a false block from the domain check (§12.5, §18.1)', () => {
  for (const [locale, text] of [
    [
      'en',
      {
        fix: 'If an enabled threat feed blocks this domain by mistake, add an allow rule for it.',
        allow: 'Allow this domain',
        subdomains: 'Include all subdomains (matches whole name parts only)',
        waiting:
          'Revision 13, waiting to be published, allows this domain by the rule for login.phishing-login.example.invalid.',
      },
    ],
    [
      'zh-TW',
      {
        fix: '如果已啟用的威脅名單誤擋這個網域，請為它新增允許規則。',
        allow: '允許這個網域',
        subdomains: '涵蓋所有子網域（只比對完整的網域層級）',
        waiting:
          '等待發布的第 13 版會以 login.phishing-login.example.invalid 的規則放行這個網域。',
      },
    ],
  ] as const) {
    it(`TestDNS01_DomainCheckOffersAnAllowRuleForAThreatFeedFalseBlock_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        expect(screen.queryByTestId('dns-preview-allow-btn')).toBeNull();

        await replaceText(
          user,
          'dns-preview-input',
          'Login.Phishing-Login.Example.INVALID.',
        );
        const fix = screen.getByTestId('dns-preview-fix');
        expect(fix).toHaveTextContent(text.fix);
        await user.click(within(fix).getByRole('button', { name: text.allow }));

        // The form holds an allow rule for the exact name checked and waits
        // for the operator's reason: nothing is sent yet.
        expect(screen.getByTestId('dns-domain-input')).toHaveValue(
          'login.phishing-login.example.invalid',
        );
        expect(container.querySelector('#dns-action-select')).toHaveValue('allow');
        expect(screen.getByLabelText(text.subdomains)).not.toBeChecked();
        expect(screen.getByTestId('dns-reason-input')).toHaveFocus();
        expect(capture.bodies).toHaveLength(0);

        await user.paste('The feed lists the bank sign-in page by mistake');
        await user.click(screen.getByTestId('dns-add-rule-btn'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        const body = capture.bodies[0];
        expect(body?.reason).toBe('The feed lists the bank sign-in page by mistake');
        expect((body?.payload as DomainRuleSetPayload).rules[0]).toMatchObject({
          domain: 'login.phishing-login.example.invalid',
          action: 'allow',
          include_subdomains: false,
          reason: 'false_positive',
        });

        // The rules in use still leave the domain to the feeds, but the
        // waiting revision allows it: the check says so and offers no second
        // rule.
        expect(await screen.findByTestId('dns-preview-waiting')).toHaveTextContent(
          text.waiting,
        );
        expect(screen.queryByTestId('dns-preview-fix')).toBeNull();
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);
  }

  for (const [locale, blockWins] of [
    [
      'en',
      'An allow rule cannot override a block rule. To let this domain through, the block rule for example.com has to come out of the rule set.',
    ],
    [
      'zh-TW',
      '允許規則無法覆蓋封鎖規則。若要放行這個網域，必須從規則集移除 example.com 的封鎖規則。',
    ],
  ] as const) {
    it(`TestDNS01_DomainCheckSaysAnAllowCannotOverrideABlockRule_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderDnsPage(locale);
      await screen.findByTestId('admin-dns-policy-page');

      await replaceText(user, 'dns-preview-input', 'Sub.Example.COM.');
      expect(screen.getByTestId('dns-preview-block-wins')).toHaveTextContent(blockWins);
      expect(screen.queryByTestId('dns-preview-fix')).toBeNull();
      expect(screen.queryByTestId('dns-preview-waiting')).toBeNull();
      await assertAccessible(container);
    }, 15000);
  }

  for (const [locale, normal] of [
    ['en', 'No rule in use matches and no threat feed is enabled'],
    ['zh-TW', '沒有使用中的規則符合，也沒有啟用威脅名單'],
  ] as const) {
    it(`TestDNS01_WithNoThreatFeedTheCheckOffersNoFix_${locale}`, async () => {
      const user = userEvent.setup();
      const policies = buildInitialPolicyDefinitions();
      server.use(
        http.get('/api/v1/admin/policies', () =>
          HttpResponse.json({
            ...policies,
            items: policies.items.filter((d) => d.type !== 'threat_feed'),
          }),
        ),
      );
      renderDnsPage(locale);
      await screen.findByTestId('admin-dns-policy-page');

      await replaceText(
        user,
        'dns-preview-input',
        'login.phishing-login.example.invalid',
      );
      expect(screen.getByTestId('dns-preview-result')).toHaveTextContent(normal);
      expect(screen.queryByTestId('dns-preview-fix')).toBeNull();
      expect(screen.queryByTestId('dns-preview-block-wins')).toBeNull();
    }, 15000);
  }
});

// §12.5 and §18.1: the draft is edited before it is published, so an operator
// can take a rule out of the next revision, with a reason, from the rules
// table or from the domain check when a block rule wins.
describe('Removing a domain rule (§12.5, §18.1)', () => {
  // The mock rule set: a block rule for example.com and an allow rule.
  const ALLOW_RULE_ID = '723ffb37-6084-4601-b322-3b4e4f0d4565';

  for (const [locale, text] of [
    [
      'en',
      {
        removeFor: 'Remove the rule for example.com',
        title: 'Remove the rule for example.com?',
        identity: 'example.com · Block',
        explain: 'The resolvers keep using it until you publish that revision.',
        required: 'Reason: Required',
        waiting: (count: number) =>
          `Revision 13 is waiting to be published (${count} rules)`,
        noRule: 'Revision 13, waiting to be published, has no rule for this domain.',
      },
    ],
    [
      'zh-TW',
      {
        removeFor: '移除 example.com 的規則',
        title: '要移除 example.com 的規則嗎？',
        identity: 'example.com · 封鎖',
        explain: '在您發布該版本前，解析器仍會繼續使用它。',
        required: '原因：必須填寫',
        waiting: (count: number) => `第 13 版等待發布（${count} 條規則）`,
        noRule: '等待發布的第 13 版沒有這個網域的規則。',
      },
    ],
  ] as const) {
    it(`TestDNS01_RemovingARuleMakesTheNextRevisionWithoutIt_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      const { container } = renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        const inUse = screen.getByTestId('dns-rules-table');
        await user.click(within(inUse).getByRole('button', { name: text.removeFor }));

        const dialog = await screen.findByTestId('dns-remove-rule-dialog');
        expect(within(dialog).getByRole('heading', { level: 2 })).toHaveTextContent(
          text.title,
        );
        expect(within(dialog).getByTestId('dns-remove-rule-identity')).toHaveTextContent(
          text.identity,
        );
        expect(dialog).toHaveTextContent(text.explain);
        expect(within(dialog).getByTestId('dns-remove-rule-reason')).toHaveFocus();

        // No reason, nothing sent.
        await user.click(within(dialog).getByTestId('dns-remove-rule-confirm'));
        expect(
          within(dialog).getByTestId('dns-remove-rule-reason-required'),
        ).toHaveTextContent(text.required);
        expect(capture.bodies).toHaveLength(0);

        await user.type(
          within(dialog).getByTestId('dns-remove-rule-reason'),
          'The partner site moved to its own domain',
        );
        await user.click(within(dialog).getByTestId('dns-remove-rule-confirm'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        const body = capture.bodies[0];
        expect(body?.definition_id).toBe(PRIMARY_DNS_RULESET_DEFINITION_ID);
        expect(body?.type).toBe('domain_rule_set');
        expect(body?.reason).toBe('The partner site moved to its own domain');
        expect(
          (body?.payload as DomainRuleSetPayload).rules.map((r) => r.rule_id),
        ).toEqual([ALLOW_RULE_ID]);
        await waitFor(() =>
          expect(screen.queryByTestId('dns-remove-rule-dialog')).toBeNull(),
        );

        // The waiting revision now holds one rule and is where rules come
        // out; the rules in use stay until it is published.
        const pending = await screen.findByTestId('dns-pending-rules');
        expect(within(pending).getByRole('heading', { level: 2 })).toHaveTextContent(
          text.waiting(1),
        );
        expect(
          within(screen.getByTestId('dns-pending-rules-table')).getAllByTestId(
            'dns-remove-rule-btn',
          ),
        ).toHaveLength(1);
        expect(
          within(screen.getByTestId('dns-rules-table')).queryByTestId(
            'dns-remove-rule-btn',
          ),
        ).toBeNull();
        expect(
          within(screen.getByTestId('dns-rules-table')).getAllByRole('row'),
        ).toHaveLength(3);

        // The domain check says what changes once the revision is published.
        await replaceText(user, 'dns-preview-input', 'Sub.Example.COM.');
        expect(screen.getByTestId('dns-preview-waiting')).toHaveTextContent(text.noRule);
        expect(screen.queryByTestId('dns-preview-block-wins')).toBeNull();
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);
  }

  for (const [locale, button, keep] of [
    ['en', 'Remove this block rule', 'Keep the rule'],
    ['zh-TW', '移除這條封鎖規則', '保留規則'],
  ] as const) {
    it(`TestDNS01_DomainCheckOpensTheBlockRuleRemoval_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      renderDnsPage(locale);
      try {
        await screen.findByTestId('admin-dns-policy-page');
        await replaceText(user, 'dns-preview-input', 'Sub.Example.COM.');
        const blockWins = screen.getByTestId('dns-preview-block-wins');
        const open = within(blockWins).getByRole('button', { name: button });
        await user.click(open);

        const dialog = await screen.findByTestId('dns-remove-rule-dialog');
        expect(within(dialog).getByTestId('dns-remove-rule-identity')).toHaveTextContent(
          'example.com',
        );
        await user.click(within(dialog).getByRole('button', { name: keep }));
        expect(screen.queryByTestId('dns-remove-rule-dialog')).toBeNull();
        expect(open).toHaveFocus();
        expect(capture.bodies).toHaveLength(0);
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestDNS01_ARefusedRemovalShowsInsideTheDialog_${locale}`, async () => {
      server.use(
        http.post('/api/v1/admin/policies', () =>
          HttpResponse.json(
            {
              error: {
                code: 'VALIDATION_FAILED',
                message: 'Rule set is not valid.',
                request_id: '5d2c8e1a-7b4f-4c3e-9a1d-6e0f2b3c4d5e',
                retryable: false,
                details: {},
              },
            },
            { status: 422 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderDnsPage(locale);
      await screen.findByTestId('admin-dns-policy-page');
      const row = within(screen.getByTestId('dns-rules-table'))
        .getAllByRole('row')
        .find((r) => r.textContent?.includes('xn--fiqs8s.example'));
      if (row === undefined) throw new Error('the mock has no allow rule');
      await user.click(within(row).getByTestId('dns-remove-rule-btn'));
      const dialog = await screen.findByTestId('dns-remove-rule-dialog');
      await user.type(within(dialog).getByTestId('dns-remove-rule-reason'), 'Try it');
      await user.click(within(dialog).getByTestId('dns-remove-rule-confirm'));

      const alert = await within(dialog).findByTestId('dns-remove-rule-error');
      expect(
        within(alert).getByTestId('dns-remove-rule-error-message'),
      ).toHaveTextContent(getUserErrorMessage('VALIDATION_FAILED', locale));
      // The dialog stays open with the reason, so the operator can retry.
      expect(screen.getByTestId('dns-remove-rule-dialog')).toBeVisible();
      expect(within(dialog).getByTestId('dns-remove-rule-reason')).toHaveValue('Try it');
      expect(screen.queryByTestId('dns-pending-rules')).toBeNull();
    }, 15000);
  }
});
