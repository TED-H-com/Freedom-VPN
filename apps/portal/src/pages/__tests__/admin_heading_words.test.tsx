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
import { setMockPersona, setMockRolledBackCandidateHealth } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// Policy, settings, DNS and update pages name their headings and buttons in
// plain words: no "&" joining two ideas, no "candidate" or "semantics".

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

const JARGON = /&|candidate|semantics|候選|語意|最後良好/i;

describe('admin heading words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`Test18_PolicyActivationNamesItsListButtonsAndDialogInPlainWords_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAt(locale, '/admin/policies/dns');
      const card: HTMLElement = await screen.findByTestId(
        'policy-revisions-activation-card',
        undefined,
        { timeout: 10000 },
      );
      const heading: HTMLElement = within(card).getByRole('heading', { level: 2 });
      expect(heading.textContent).toBe(dict['admin.policies.listTitle']);
      expect(within(card).getByRole('table').getAttribute('aria-label')).toBe(
        dict['admin.policies.listTitle'],
      );

      const prepare = await waitFor(() => {
        const button = card.querySelector<HTMLButtonElement>(
          '[data-testid^="prepare-activate-"]',
        );
        if (!button) {
          throw new Error('no revision to activate');
        }
        return button;
      });
      expect(prepare.textContent).toMatch(
        new RegExp(`^${dict['admin.policies.activateBtn']} #\\d+$`),
      );
      await user.click(prepare);
      const modal: HTMLElement = await screen.findByTestId(
        'policy-activate-confirm-modal',
      );
      const title: HTMLElement = within(modal).getByRole('heading', { level: 3 });
      expect(title.textContent).toBe(dict['admin.policies.confirmDialogTitle']);
      const confirm: HTMLElement = screen.getByTestId('policy-activate-confirm-btn');
      expect(confirm.textContent).toBe(dict['admin.policies.confirmActivateBtn']);
      for (const text of [heading.textContent, prepare.textContent, title.textContent]) {
        expect(text).not.toMatch(JARGON);
      }
      await assertAccessible(container);
    }, 20000);

    it(`TestDNS01_ThreatFeedSectionNamesItselfInPlainWords_${locale}`, async () => {
      const { container } = renderAt(locale, '/admin/policies/dns');
      const section: HTMLElement = await screen.findByTestId(
        'threat-feed-status-section',
        undefined,
        { timeout: 10000 },
      );
      const heading: HTMLElement = within(section).getByRole('heading', { level: 2 });
      expect(heading.textContent).toBe(dict['admin.dns.threatFeedStatus.title']);
      expect(heading.textContent).not.toMatch(JARGON);
      expect(
        screen.getByTestId('threat-feed-status-table').getAttribute('aria-label'),
      ).toBe(dict['admin.dns.threatFeedStatus.title']);
      await assertAccessible(container);
    }, 20000);

    it(`Test18_FairUsePublishButtonSaysWhatItDoes_${locale}`, async () => {
      renderAt(locale, '/admin/policies/fup');
      const submit: HTMLElement = await screen.findByTestId('fup-submit-btn', undefined, {
        timeout: 10000,
      });
      expect(submit.textContent).toBe(dict['admin.fup.validateAndPublishBtn']);
      expect(submit.textContent).not.toMatch(JARGON);
    }, 20000);

    it(`Test18_SettingsSayWhenANewLimitTakesEffect_${locale}`, async () => {
      const { container } = renderAt(locale, '/admin/settings');
      const copy: HTMLElement = await screen.findByTestId(
        'fleet-config-semantics-copy',
        undefined,
        { timeout: 10000 },
      );
      const title = copy.querySelector('.alert-title');
      expect(title?.textContent).toBe(dict['admin.settings.semanticsTitle']);
      expect(title?.textContent).not.toMatch(JARGON);
      expect(copy).toHaveTextContent(dict['admin.settings.semanticsExistingLeases']);
      expect(copy.textContent).not.toMatch(/monotonic|replay|防重放|溯及既往/i);
      const value: HTMLElement = screen.getByTestId('fleet-config-default-seconds');
      expect(value.previousElementSibling?.textContent).toBe(
        dict['admin.settings.defaultSecondsLabel'],
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_RolledBackNodeNamesTheReleaseThatFailedInPlainWords_${locale}`, async () => {
      setMockRolledBackCandidateHealth('null');
      const user = userEvent.setup();
      renderAt(locale, '/admin/updates');
      await screen.findByTestId('batch-targets-table', undefined, { timeout: 10000 });
      await user.click(
        await screen.findByTestId(`inspect-target-${SAFETY_FAILED_NODE_ID}`),
      );
      const card: HTMLElement = await screen.findByTestId(
        'target-detail-candidate-health',
      );
      expect(card).toHaveTextContent(dict['admin.updates.rollbackHealth.candidateTitle']);
      expect(card).toHaveTextContent(
        dict['admin.updates.rollbackHealth.candidateReleaseLabel'],
      );
      expect(screen.getByTestId('target-detail-candidate-health-null').textContent).toBe(
        dict['admin.updates.rollbackHealth.candidateNullNotice'],
      );
      expect(card.textContent).not.toMatch(JARGON);

      // A node with no update result yet names the new release's checks too.
      await user.click(await screen.findByTestId(`inspect-target-${OFFLINE_NODE_ID}`));
      await screen.findByTestId('target-detail-no-receipt-evidence');
      const missing: HTMLElement = screen.getByTestId(
        'target-detail-candidate-health-null',
      );
      expect(missing.textContent).toBe(
        `${dict['admin.updates.candidateHealthLabel']} ${dict['admin.updates.evidenceNotReported']}`,
      );
      expect(missing.textContent).not.toMatch(JARGON);
    }, 20000);

    it(`TestNODE01_NodeListNumbersItsCheckColumnsInPlainWords_${locale}`, async () => {
      renderAt(locale, '/admin/nodes');
      const policy: HTMLElement = await screen.findByRole(
        'columnheader',
        { name: dict['admin.nodes.col.policyValid'] },
        { timeout: 10000 },
      );
      const update: HTMLElement = screen.getByRole('columnheader', {
        name: dict['admin.nodes.col.updateComplete'],
      });
      for (const header of [policy, update]) {
        expect(header.textContent).not.toMatch(JARGON);
      }
    }, 20000);

    it(`TestNODE03_NodeNotesLabelSaysWhatTheNotesHold_${locale}`, async () => {
      renderAt(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const notes: HTMLElement = await screen.findByTestId('edit-node-notes', undefined, {
        timeout: 10000,
      });
      const label = document.querySelector(`label[for="${notes.id}"]`);
      expect(label?.textContent).toBe(dict['admin.nodeDetail.editForm.notes']);
      expect(label?.textContent).not.toMatch(JARGON);
    }, 20000);
  }
});
