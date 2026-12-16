import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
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

// The fleet update progress names each state, health check and result in
// the operator's language, says whether a node was online when the batch
// started, and shows no raw field names.

function renderUpdates(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/updates']}>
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

describe('admin fleet update progress words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_UpdateProgressNamesStatesChecksAndOnlineStatusInWords_${locale}`, async () => {
      setMockRolledBackCandidateHealth('populated');
      const user = userEvent.setup();
      const { container } = renderUpdates(locale);
      const table = await screen.findByTestId('batch-targets-table', undefined, {
        timeout: 10000,
      });

      expect(
        screen.getByText(
          dict['admin.updates.batchStateLabel'].replace(
            '{state}',
            dict['admin.updates.batchState.waiting'],
          ),
          { exact: false },
        ),
      ).toBeInTheDocument();
      expect(screen.getByTestId('bucket-waiting_online')).toHaveTextContent(
        dict['admin.updates.state.waitingOnline'],
      );
      expect(screen.getByTestId('bucket-rolled_back')).toHaveTextContent(
        dict['admin.updates.state.rolledBack'],
      );

      expect(screen.getByTestId(`target-bucket-${PRIMARY_NODE_ID}`)).toHaveTextContent(
        dict['admin.updates.state.succeeded'],
      );
      expect(
        screen.getByTestId(`target-bucket-${SAFETY_FAILED_NODE_ID}`),
      ).toHaveTextContent(dict['admin.updates.state.rolledBack']);
      expect(screen.getByTestId(`target-bucket-${OFFLINE_NODE_ID}`)).toHaveTextContent(
        dict['admin.updates.state.waitingOnline'],
      );
      expect(
        screen.getByTestId(`target-online-at-start-${PRIMARY_NODE_ID}`),
      ).toHaveTextContent(dict['admin.updates.onlineAtStart']);
      expect(
        screen.getByTestId(`target-online-at-start-${OFFLINE_NODE_ID}`),
      ).toHaveTextContent(dict['admin.updates.offlineAtStart']);
      expect(
        within(table).getByRole('columnheader', {
          name: dict['admin.updates.col.onlineAtStart'],
        }),
      ).toBeInTheDocument();
      expect(
        screen.getByTestId(`target-policy-gen-${PRIMARY_NODE_ID}`),
      ).toHaveTextContent(dict['admin.updates.rowPolicyGen']);
      for (const raw of [
        'online_at_snapshot',
        'policy_generation',
        'policy_refs',
        'rolled_back',
      ]) {
        expect(table).not.toHaveTextContent(raw);
      }

      await user.click(screen.getByTestId(`inspect-target-${SAFETY_FAILED_NODE_ID}`));
      expect(await screen.findByTestId('target-detail-state')).toHaveTextContent(
        dict['admin.updates.state.rolledBack'],
      );
      const probe = screen.getByTestId('candidate-health-check-tunnel_probe');
      expect(probe).toHaveTextContent(dict['admin.updates.healthCheck.tunnelProbe']);
      expect(
        within(probe).getByText(dict['admin.updates.healthResult.failed']),
      ).toBeInTheDocument();
      const processes = screen.getByTestId('restored-health-check-processes');
      expect(processes).toHaveTextContent(dict['admin.updates.healthCheck.processes']);
      expect(
        within(processes).getByText(dict['admin.updates.healthResult.passed']),
      ).toBeInTheDocument();
      expect(processes).not.toHaveTextContent('processes');

      // A node that has reported nothing for this batch names each missing
      // item in words.
      await user.click(screen.getByTestId(`inspect-target-${OFFLINE_NODE_ID}`));
      const panel = await screen.findByTestId('target-detail-no-receipt-evidence');
      expect(panel).toHaveTextContent(dict['admin.updates.previousReleaseLabel']);
      expect(panel).toHaveTextContent(dict['admin.updates.candidateHealthLabel']);
      for (const raw of ['previous_release_id', 'candidate_health']) {
        expect(panel).not.toHaveTextContent(raw);
      }

      await assertAccessible(container);
    }, 20000);
  }
});
