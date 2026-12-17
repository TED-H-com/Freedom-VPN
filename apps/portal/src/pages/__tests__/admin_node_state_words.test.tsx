import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  OFFLINE_NODE_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The node list and the node page name each node's states in the operator's
// language instead of showing the values control stores. The filters offer
// only values control accepts, each named in words.

function renderAt(locale: Locale, path: string) {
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

function optionTexts(select: HTMLElement): string[] {
  return Array.from(select.querySelectorAll('option')).map((o) => o.textContent ?? '');
}

describe('admin node state words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_NodeListNamesEachStateInWords_${locale}`, async () => {
      const { container } = renderAt(locale, '/admin/nodes');

      const identity = await screen.findByTestId(`node-identity-${PRIMARY_NODE_ID}`);
      expect(identity.textContent).toBe(
        `${PRIMARY_NODE_ID} · jp-tokyo · ${dict['node.lifecycle.registered']}`,
      );

      // A serving node.
      expect(
        screen.getByTestId(`node-publication-desired-${PRIMARY_NODE_ID}`).textContent,
      ).toBe(dict['node.publicationIntent.published']);
      expect(
        screen.getByTestId(`node-publication-observed-${PRIMARY_NODE_ID}`).textContent,
      ).toBe(dict['node.publicationObserved.active']);
      expect(screen.getByTestId(`node-control-${PRIMARY_NODE_ID}`).textContent).toBe(
        dict['node.controlStatus.online'],
      );
      expect(screen.getByTestId(`node-data-path-${PRIMARY_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.dataPath.forwarding'],
      );
      expect(screen.getByTestId(`node-policy-${PRIMARY_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.policy.valid'],
      );
      expect(screen.getByTestId(`node-update-${PRIMARY_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.update.current'],
      );

      // A node whose safety check failed and whose update is not finished.
      expect(
        screen.getByTestId(`node-publication-observed-${SAFETY_FAILED_NODE_ID}`)
          .textContent,
      ).toBe(dict['node.publicationObserved.withdrawn']);
      expect(
        screen.getByTestId(`node-data-path-${SAFETY_FAILED_NODE_ID}`).textContent,
      ).toBe(dict['admin.nodes.dataPath.stopped']);
      expect(screen.getByTestId(`node-policy-${SAFETY_FAILED_NODE_ID}`).textContent).toBe(
        dict['node.safetyStatus.failed'],
      );
      expect(screen.getByTestId(`node-update-${SAFETY_FAILED_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.update.attention'],
      );

      // An offline node that has never been checked.
      expect(
        screen.getByTestId(`node-publication-desired-${OFFLINE_NODE_ID}`).textContent,
      ).toBe(dict['node.publicationIntent.disabled']);
      const offline = screen.getByTestId(`node-control-${OFFLINE_NODE_ID}`);
      expect(offline.textContent).toBe(dict['node.controlStatus.offline']);
      expect(offline).toHaveClass('badge-danger');
      expect(screen.getByTestId(`node-policy-${OFFLINE_NODE_ID}`).textContent).toBe(
        dict['node.safetyStatus.unknown'],
      );

      const table = screen.getByTestId('nodes-table');
      for (const raw of ['registered', 'published', 'withdrawn', 'disabled', 'online']) {
        expect(within(table).queryByText(raw)).toBeNull();
      }

      await assertAccessible(container);
    });

    it(`TestNODE01_NodeListSaysWhenLatestSettingsAreNotApplied_${locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, {
        config_generation: { desired: '128', applied: '127' },
      });
      renderAt(locale, '/admin/nodes');
      const policy = await screen.findByTestId(`node-policy-${PRIMARY_NODE_ID}`);
      expect(policy.textContent).toBe(dict['admin.nodes.policy.notApplied']);
      expect(policy).toHaveClass('badge-danger');
    });

    it(`TestNODE01_NodeFiltersOfferOnlyContractValuesInWords_${locale}`, async () => {
      setMockNodeOverride(OFFLINE_NODE_ID, { lifecycle_state: 'retired' });
      const user = userEvent.setup();
      renderAt(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);

      const all = dict['admin.nodes.filter.all'];
      expect(
        optionTexts(screen.getByLabelText(dict['admin.nodes.filter.publication'])),
      ).toEqual([
        all,
        dict['node.publicationIntent.unpublished'],
        dict['node.publicationIntent.published'],
        dict['node.publicationIntent.disabled'],
      ]);
      const control = screen.getByLabelText(dict['admin.nodes.filter.control']);
      expect(optionTexts(control)).toEqual([
        all,
        dict['node.controlStatus.online'],
        dict['node.controlStatus.stale'],
        dict['node.controlStatus.offline'],
      ]);
      expect(control.querySelector('option[value="revoked"]')).toBeNull();
      const lifecycle = screen.getByLabelText(dict['admin.nodes.filter.lifecycle']);
      expect(optionTexts(lifecycle)).toEqual([
        all,
        dict['node.lifecycle.enrolling'],
        dict['node.lifecycle.registered'],
        dict['node.lifecycle.revoked'],
        dict['node.lifecycle.retired'],
      ]);

      await user.selectOptions(lifecycle, 'retired');
      await waitFor(() => {
        expect(screen.queryByTestId(`node-row-${PRIMARY_NODE_ID}`)).toBeNull();
      });
      expect(screen.getByTestId(`node-row-${OFFLINE_NODE_ID}`)).toBeInTheDocument();
      expect(screen.queryByTestId(`node-row-${SAFETY_FAILED_NODE_ID}`)).toBeNull();
      expect(screen.getByTestId(`node-identity-${OFFLINE_NODE_ID}`).textContent).toBe(
        `${OFFLINE_NODE_ID} · sg-central · ${dict['node.lifecycle.retired']}`,
      );
    }, 15000);

    it(`TestNODE01_NodePageNamesPublicationAndSafetyInWords_${locale}`, async () => {
      const { container } = renderAt(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);

      const desired = await screen.findByTestId('desired-publication');
      expect(desired.textContent).toBe(dict['node.publicationIntent.published']);
      expect(screen.getByTestId('observed-publication').textContent).toBe(
        `${dict['node.publicationObserved.withdrawn']} (${dict[
          'admin.nodeDetail.peerRef'
        ].replace('{peer}', 'peer-test-node-01')})`,
      );
      expect(screen.getByTestId('node-safety-check').textContent).toBe(
        dict['admin.nodeDetail.safetyCheck'].replace(
          '{safety}',
          dict['node.safetyStatus.failed'],
        ),
      );
      expect(screen.getByTestId('node-status-exit-ipv4').textContent).toBe(
        '203.0.113.10',
      );

      await assertAccessible(container);
    });

    it(`TestNODE01_NodePageSaysWhenExitAddressIsUnknown_${locale}`, async () => {
      setMockNodeOverride(OFFLINE_NODE_ID, {
        observed_exit_ipv4: null,
        observed_exit_ipv6: null,
      });
      renderAt(locale, `/admin/nodes/${OFFLINE_NODE_ID}`);
      const cell = await screen.findByTestId('node-safety-check');
      expect(cell.textContent).toBe(
        dict['admin.nodeDetail.safetyCheck'].replace(
          '{safety}',
          dict['node.safetyStatus.unknown'],
        ),
      );
      expect(screen.getByTestId('node-status-exit-ipv4').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-exit-ipv6').textContent).toBe(
        dict['common.notReported'],
      );
    });

    it(`TestNODE01_NodePagesNameTheirSectionsInPlainWords_${locale}`, async () => {
      const { container } = renderAt(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      await screen.findByTestId('admin-node-detail-page');
      for (const key of [
        'admin.nodeDetail.desiredVsObserved.title',
        'admin.nodeDetail.pubActions.title',
        'admin.nodeDetail.editForm.title',
        'admin.nodeDetail.checks.title',
        'admin.nodeDetail.servingRead.title',
        'admin.nodeDetail.dnsEvidence.title',
        'admin.nodeDetail.usageOutbox.title',
      ] as const) {
        expect(screen.getByRole('heading', { level: 2, name: dict[key] })).toBeVisible();
      }
      // No section heading uses an internal term.
      for (const heading of screen.getAllByRole('heading', { level: 2 })) {
        expect(heading.textContent ?? '').not.toMatch(/evidence|outbox|\bvs\b|&|證據/i);
      }
      expect(screen.getByTestId('node-dns-evidence-disclaimer').textContent).toBe(
        dict['admin.nodeDetail.dnsEvidence.disclaimer'],
      );
      expect(
        within(screen.getByTestId('node-dns-policy-evidence-section')).getByText(
          dict['admin.nodeDetail.dnsEvidence.feedsTitle'],
        ),
      ).toBeVisible();
      // The usage records section names each figure in words.
      expect(screen.getByTestId('node-usage-outbox-note').textContent).toBe(
        dict['admin.nodeDetail.usageOutbox.informationalNote'],
      );
      const usage: HTMLElement = screen.getByTestId('node-usage-outbox-values');
      const terms = Array.from(usage.querySelectorAll('dt')).map((dt) => dt.textContent);
      expect(terms).toEqual([
        dict['admin.nodeDetail.usageOutbox.unackedLabel'],
        dict['admin.nodeDetail.usageOutbox.ackedThroughLabel'],
        dict['admin.nodeDetail.usageOutbox.oldestUnackedAgeLabel'],
        dict['admin.nodeDetail.usageOutbox.archiveBytesLabel'],
        dict['admin.nodeDetail.usageOutbox.observedAtLabel'],
      ]);
      await assertAccessible(container);
    });

    it(`TestNODE01_NodePageNamesItsUpdateSectionInPlainWords_${locale}`, async () => {
      // The mock's first node has no update; this one is in the batch.
      renderAt(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      const section = await screen.findByTestId('node-update-target-evidence-section');
      expect(
        within(section).getByRole('heading', {
          level: 2,
          name: dict['admin.nodeDetail.updateEvidenceTitle'],
        }),
      ).toBeVisible();
      expect(
        within(section).getByTestId('node-detail-target-policy-gen'),
      ).toHaveTextContent(dict['admin.updates.targetDetailPolicyGenLabel']);
      expect(
        within(section).getByTestId('node-detail-target-policy-refs'),
      ).toHaveTextContent(dict['admin.updates.targetDetailPolicyRefsLabel']);
    });

    it(`TestNODE01_NodeListNamesThePublishingColumnInPlainWords_${locale}`, async () => {
      renderAt(locale, '/admin/nodes');
      const desired = await screen.findByTestId(
        `node-publication-desired-${PRIMARY_NODE_ID}`,
      );
      expect(
        screen.getByRole('columnheader', { name: dict['admin.nodes.col.publication'] }),
      ).toBeVisible();
      expect(desired.parentElement?.textContent).toBe(
        `${dict['admin.nodes.publicationDesired']} ${dict['node.publicationIntent.published']}`,
      );
      expect(
        screen.getByTestId(`node-publication-observed-${PRIMARY_NODE_ID}`).parentElement
          ?.textContent,
      ).toBe(
        `${dict['admin.nodes.publicationObserved']} ${dict['node.publicationObserved.active']}`,
      );
    });
  }
});
