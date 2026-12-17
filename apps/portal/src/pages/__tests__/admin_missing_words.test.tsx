import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { NodeDetail, OperationResource, PolicyDefinition } from '../../api';
import { AppRoutes } from '../../App';
import { OperationBanner } from '../../components/common/OperationBanner';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { updateStateLabel } from '../../lib/updateWords';
import {
  buildInitialPolicyDefinitions,
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  createInitialMockState,
  PRIMARY_DEVICE_ID,
  PRIMARY_NODE_ID,
  PRIMARY_RELEASE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Admin screens say in words what control has not reported or what is not set,
// where they used to show a dash: a node with no install, applied generation,
// release or capacity yet, an update target with no reported release or error,
// a threat feed with no refresh status or no verified copy, a policy with no
// active revision and an operation no node has confirmed yet.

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

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

const SPARSE_NODE_ID = '22222222-0000-4000-8000-000000000152';

function sparseNode(): NodeDetail {
  const primary = createInitialMockState('admin').nodes[PRIMARY_NODE_ID];
  if (!primary?.usage_outbox) throw new Error('primary node has no usage outbox');
  return setMockNodeOverride(SPARSE_NODE_ID, {
    current_incarnation_id: null,
    config_generation: { desired: '3', applied: null },
    releases: {
      current_release_id: null,
      desired_release_id: null,
      last_good_release_id: null,
    },
    capacity: null,
    // A fleet-default sync job belongs to no batch.
    update: {
      batch_id: null,
      job_id: '73986232-fd84-4add-b639-9f2cc23476a0',
      generation: '7',
      state: 'downloading',
      last_result_at: null,
      last_observed_at: null,
      last_error_code: null,
    },
    checks: [
      {
        name: 'internet_only',
        status: 'passed',
        observed_at: '2026-10-28T14:06:30Z',
        error_code: null,
      },
    ],
    usage_outbox: {
      ...primary.usage_outbox,
      unacked_event_count: 0,
      unacked_payload_bytes: '0',
      oldest_unacked_at: null,
    },
  });
}

// A threat feed that is only a draft has no active revision, so control
// reports no refresh status for it; a second definition has no revisions.
const DRAFT_FEED_ID = 'd5e85d12-74ef-4b99-a88b-b6842fe89462';
const EMPTY_FEED_ID = 'e5e85d12-74ef-4b99-a88b-b6842fe89463';

function policiesWithDraftFeed() {
  const policies = buildInitialPolicyDefinitions();
  const feed = policies.items.find((d) => d.code === 'phishing-bootstrap');
  if (!feed?.active_revision) throw new Error('no threat feed to copy');
  const draftRevision = {
    ...structuredClone(feed.active_revision),
    revision_id: DRAFT_FEED_ID,
    definition_id: DRAFT_FEED_ID,
    revision: '1',
  };
  const draft: PolicyDefinition = {
    ...structuredClone(feed),
    definition_id: DRAFT_FEED_ID,
    code: 'draft-feed',
    active_revision_id: null,
    generation: '0',
    resource_version: '1',
    latest_revision: draftRevision,
    revisions: [
      {
        revision_id: DRAFT_FEED_ID,
        revision: '1',
        schema_version: draftRevision.schema_version,
        payload_sha256: draftRevision.payload_sha256,
        reason: draftRevision.reason,
        created_by: draftRevision.created_by,
        created_at: draftRevision.created_at,
      },
    ],
    threat_feed_status: null,
  };
  delete draft.active_revision;
  const empty: PolicyDefinition = {
    ...structuredClone(draft),
    definition_id: EMPTY_FEED_ID,
    code: 'empty-feed',
    revisions: [],
  };
  delete empty.latest_revision;
  policies.items.push(draft, empty);
  return policies;
}

describe('admin screens name missing values in words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodePageSaysWhatIsNotReportedOrSet_${locale}`, async () => {
      sparseNode();
      const { container } = renderAdmin(locale, `/admin/nodes/${SPARSE_NODE_ID}`);

      const meta = await screen.findByTestId('node-detail-meta');
      const metaTemplate = dict['admin.nodeDetail.meta'];
      expect(meta.textContent).toContain(
        fill(metaTemplate.slice(0, metaTemplate.indexOf('{etag}')), {
          nodeId: SPARSE_NODE_ID,
          incarnationId: dict['common.noneYet'],
        }),
      );
      expect(screen.getByTestId('observed-config-gen').textContent).toBe(
        dict['common.noneYet'],
      );
      expect(screen.getByTestId('node-desired-release').textContent).toBe(
        dict['admin.nodeDetail.noReleaseTargeted'],
      );
      expect(screen.getByTestId('node-observed-release').textContent).toBe(
        fill(dict['admin.nodeDetail.releaseObserved'], {
          current: dict['admin.nodeDetail.releaseNotReported'],
          lastGood: dict['admin.nodeDetail.releaseNotReported'],
        }),
      );
      expect(screen.getByTestId('node-capacity').textContent).toBe(
        dict['admin.nodeDetail.capacityNotSet'],
      );

      const stateKey = updateStateLabel('downloading');
      if (!stateKey) throw new Error('no words for downloading');
      expect(screen.getByTestId('node-update-summary').textContent).toBe(
        fill(dict['admin.nodeDetail.updateSummaryNoBatch'], {
          generation: '7',
          state: dict[stateKey],
        }),
      );

      expect(screen.getByTestId('node-check-error-code-internet_only').textContent).toBe(
        dict['common.none'],
      );
      expect(screen.getByTestId('node-check-detail-internet_only').textContent).toBe(
        dict['common.none'],
      );
      expect(screen.getByTestId('node-dns-evidence-error-code').textContent).toBe(
        dict['common.none'],
      );
      expect(screen.getByTestId('node-usage-outbox-oldest-age').textContent).toBe(
        dict['common.none'],
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_UpdateTargetSaysWhenReleaseAndErrorAreMissing_${locale}`, async () => {
      const batch = structuredClone(createInitialMockState('admin').updateBatch);
      const target = batch.targets[0];
      if (!target) throw new Error('no update target');
      target.current_release_id = null;
      target.current_job = null;
      server.use(
        http.get('/api/v1/admin/update-batches/:batchId', () => HttpResponse.json(batch)),
      );
      const { container } = renderAdmin(locale, '/admin/updates');
      const versions = await screen.findByTestId(
        `target-versions-${target.node_id}`,
        undefined,
        { timeout: 10000 },
      );
      // The batch's release is named by its version from the release list.
      expect(batch.release_id).toBe(PRIMARY_RELEASE_ID);
      expect(versions.textContent).toBe(`${dict['common.notReported']} → 1.1.0`);
      const error = screen.getByTestId(`target-error-${target.node_id}`);
      expect(error.textContent?.startsWith(`${dict['common.none']} (`)).toBe(true);
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_FeedWithNoRefreshStatusSaysSo_${locale}`, async () => {
      const policies = policiesWithDraftFeed();
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderAdmin(locale, '/admin/policies/dns');
      const state = await screen.findByTestId('threat-feed-state-draft-feed', undefined, {
        timeout: 10000,
      });
      expect(state.textContent).toBe(dict['admin.dns.threatFeedStatus.noStatus']);
      expect(state).toHaveClass('badge-neutral');
      for (const cell of ['approved-sha', 'last-good', 'failures', 'schedule']) {
        expect(screen.getByTestId(`threat-feed-${cell}-draft-feed`).textContent).toBe(
          dict['common.notReported'],
        );
      }
      // A feed with a status keeps its own failure count.
      expect(screen.getByTestId('threat-feed-failures-botnet-c2-feed')).toHaveTextContent(
        fill(dict['admin.dns.feed.failures'], { count: 3 }),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS_PolicyWithNoActiveRevisionSaysSo_${locale}`, async () => {
      const user = userEvent.setup();
      const policies = policiesWithDraftFeed();
      server.use(http.get('/api/v1/admin/policies', () => HttpResponse.json(policies)));
      const { container } = renderAdmin(locale, '/admin/policies/dns');
      const active = await screen.findByTestId(
        `policy-def-active-${DRAFT_FEED_ID}`,
        undefined,
        { timeout: 10000 },
      );
      expect(active.textContent).toBe(
        fill(dict['admin.policies.noActiveSummary'], { generation: '0' }),
      );
      expect(
        screen.getByTestId(`policy-def-revisions-${DRAFT_FEED_ID}`).textContent,
      ).toBe('#1');
      expect(
        screen.getByTestId(`policy-def-revisions-${EMPTY_FEED_ID}`).textContent,
      ).toBe(dict['common.none']);
      await assertAccessible(container);

      await user.click(screen.getByTestId(`prepare-activate-${DRAFT_FEED_ID}-1`));
      expect(screen.getByTestId('policy-activate-no-active-revision').textContent).toBe(
        dict['admin.policies.noActiveRevisionPayload'],
      );
      const summary = screen.getByTestId('policy-activate-summary');
      expect(summary).toHaveTextContent(
        fill(dict['admin.policies.confirmSummary'], {
          code: 'draft-feed',
          type: dict['admin.policies.type.threatFeed'],
          etag: '1',
          active: dict['common.none'],
          target: '1',
          targetId: DRAFT_FEED_ID,
        }),
      );
    }, 20000);

    it(`TestD077_DeviceNotWaitingForConfirmationSaysNone_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/devices');
      const since = await screen.findByTestId(
        `admin-device-unconfirmed-since-${PRIMARY_DEVICE_ID}`,
        undefined,
        { timeout: 10000 },
      );
      expect(since.textContent).toBe(dict['common.none']);
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE02_OperationNoNodeHasConfirmedSaysNoneYet_${locale}`, () => {
      const op: OperationResource = structuredClone(
        CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation,
      );
      // A finished operation, so the banner does not poll during the test.
      op.status = 'failed';
      op.desired_generation = '5';
      op.observed_generation = null;
      render(
        <I18nProvider initialLocale={locale}>
          <OperationBanner operation={op} scope="admin" />
        </I18nProvider>,
      );
      expect(screen.getByTestId('op-generations').textContent).toBe(
        fill(dict['op.generationsLabel'], {
          desired: '5',
          observed: dict['common.noneYet'],
        }),
      );
    });
  }
});
