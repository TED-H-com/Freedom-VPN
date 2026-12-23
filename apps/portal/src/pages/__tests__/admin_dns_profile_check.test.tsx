import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

function fixture() {
  const policies = buildInitialPolicyDefinitions();
  const set = policies.items.find((d) => d.type === 'domain_rule_set');
  const profile = policies.items.find((d) => d.type === 'dns_profile')?.active_revision;
  if (
    set?.active_revision?.type !== 'domain_rule_set' ||
    profile?.type !== 'dns_profile'
  ) {
    throw new Error('Missing DNS fixture');
  }
  profile.payload.threat_feed_revision_ids = [];
  return { policies, set, profile: profile.payload, revision: set.active_revision };
}

async function check(policies: ReturnType<typeof buildInitialPolicyDefinitions>) {
  server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
  setMockPersona('admin');
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/policies/dns']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  fireEvent.change(await screen.findByTestId('dns-preview-input'), {
    target: { value: 'example.com' },
  });
  return screen.getByTestId('dns-preview-result');
}

it('TestDNS01_FirstDraftIsNeverAnActiveRule', async () => {
  const { policies, set, profile } = fixture();
  set.active_revision_id = null;
  delete set.active_revision;
  profile.domain_rule_set_revision_ids = [];
  const result = await check(policies);
  expect(result).toHaveTextContent(
    'No rule in use matches and no threat feed is enabled',
  );
  expect(screen.getByTestId('dns-rules-table')).not.toHaveTextContent('example.com');
  expect(screen.getByTestId('dns-pending-rules')).toHaveTextContent('example.com');
});

it('TestDNS01_ActiveRuleSetCannotReplaceTheMissingPinnedRevision', async () => {
  const { policies, set, revision } = fixture();
  set.active_revision_id = crypto.randomUUID();
  revision.revision_id = set.active_revision_id;
  revision.revision = '13';
  set.latest_revision = revision;
  const result = await check(policies);
  expect(result).toHaveTextContent('Unknown');
  expect(result).not.toHaveTextContent('Blocked');
  expect(screen.queryByTestId('dns-preview-remove-block-btn')).toBeNull();
});

it('TestDNS01_CheckUsesAllPinnedSetsWithProfileScopeAndOnlyPinnedFeeds', async () => {
  const { policies, set, revision, profile } = fixture();
  const rule = revision.payload.rules[0]!;
  rule.profile_id = 'other';
  const other = structuredClone(revision);
  other.revision_id = crypto.randomUUID();
  other.definition_id = crypto.randomUUID();
  other.payload.rules = [{ ...rule, profile_id: null, action: 'allow' }];
  profile.domain_rule_set_revision_ids.push(other.revision_id);
  policies.items.push({
    ...set,
    definition_id: other.definition_id,
    active_revision_id: other.revision_id,
    active_revision: other,
    latest_revision: other,
  });
  const result = await check(policies);
  expect(result).toHaveTextContent('Allowed by a rule');
  fireEvent.change(screen.getByTestId('dns-preview-input'), {
    target: { value: 'other.example.invalid' },
  });
  expect(result).toHaveTextContent(
    'No rule in use matches and no threat feed is enabled',
  );
});

it('TestDNS01_UnavailableFeedHasNoDefinitiveAnswer', async () => {
  const { policies, profile } = fixture();
  profile.domain_rule_set_revision_ids = [];
  profile.threat_feed_revision_ids = [crypto.randomUUID()];
  expect(await check(policies)).toHaveTextContent('Unknown');
});
