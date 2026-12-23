import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  createInitialMockState,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The node page names what the node reports about itself: its connection to
// control, the check on its member traffic path, how far it has applied its
// settings, its system, both exit addresses seen and when it was added or
// retired. It lists where the node or its route differs from the target, as
// control records it, and says when a value has not been reported yet.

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

function cellTexts(row: HTMLElement): Array<string | null> {
  return Array.from(row.querySelectorAll('td')).map((c) => c.textContent);
}

const NEW_NODE_ID = '22222222-0000-4000-8000-000000000153';
const RETIRED_NODE_ID = '22222222-0000-4000-8000-000000000154';

describe('admin node status', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodePageNamesConnectionTrafficPathSetupAndSystem_${locale}`, async () => {
      const primary = createInitialMockState('admin').nodes[PRIMARY_NODE_ID];
      if (!primary?.platform) throw new Error('primary node has no platform');
      expect(primary.control_status).toBe('online');
      expect(primary.data_health).toBe('healthy');
      expect(primary.provisioning_state).toBe('ready');
      expect(primary.platform).toEqual({
        os: 'ubuntu',
        os_version: '24.04',
        arch: 'arm64',
      });
      expect(primary.observed_exit_ipv4).not.toBeNull();
      expect(primary.observed_exit_ipv6).toBeNull();
      expect(primary.retired_at).toBeNull();

      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const section = await screen.findByTestId('node-status-section');
      expect(
        within(section).getByRole('heading', {
          name: dict['admin.nodeDetail.status.title'],
        }),
      ).toBeInTheDocument();

      expect(screen.getByTestId('node-status-control').textContent).toBe(
        dict['node.controlStatus.online'],
      );
      expect(screen.getByTestId('node-status-data-health').textContent).toBe(
        dict['node.dataHealth.healthy'],
      );
      expect(screen.getByTestId('node-status-provisioning').textContent).toBe(
        dict['node.provisioningState.ready'],
      );
      expect(screen.getByTestId('node-status-platform').textContent).toBe(
        fill(dict['admin.nodeDetail.status.platformValue'], {
          os: dict['node.platformOs.ubuntu'],
          version: '24.04',
          arch: dict['node.architecture.arm64'],
        }),
      );
      expect(screen.getByTestId('node-status-exit-ipv4').textContent).toBe(
        primary.observed_exit_ipv4,
      );
      expect(screen.getByTestId('node-status-exit-ipv6').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-added-at').textContent).toBe(
        formatLocaleWithUtc(primary.created_at, locale),
      );
      expect(screen.queryByTestId('node-status-retired-at')).toBeNull();

      // A node whose forwarding control has seen says so.
      expect(screen.getByTestId('observed-member-forwarding').textContent).toContain(
        fill(dict['admin.nodeDetail.forwardingObserved'], { value: dict['common.yes'] }),
      );
      // No raw codes stand in for the states.
      for (const raw of ['online', 'healthy', 'ready', 'ubuntu', 'arm64']) {
        expect(section.textContent).not.toContain(raw);
      }

      await assertAccessible(container);
    });

    it(`TestEXIT02_NodePageNamesTheExitAsMembersSeeItInTheApp_${locale}`, async () => {
      const primary = createInitialMockState('admin').nodes[PRIMARY_NODE_ID];
      expect(primary?.exit_id).toBe('caba5aec-4b2b-432c-9512-211a7b3e96db');

      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const section: HTMLElement = await screen.findByTestId('node-status-section');
      // The route network ID NetBird lists the exit under; TestEXIT02_ in
      // internal/netbird pins the same value on the control side.
      expect(screen.getByTestId('node-status-app-exit-name').textContent).toBe(
        'fvpn-exit-525d4b183cc1becbd640b559',
      );
      const labels = Array.from(section.querySelectorAll('dt'), (dt) => dt.textContent);
      expect(labels).toContain(dict['admin.nodeDetail.status.appExitName']);
      await assertAccessible(container);
    });

    it(`TestNODE02_NodePageSaysWhatANewNodeHasNotReported_${locale}`, async () => {
      setMockNodeOverride(NEW_NODE_ID, {
        exit_id: null,
        control_status: 'stale',
        data_health: 'unknown',
        provisioning_state: 'pending',
        platform: null,
        observed_exit_ipv4: null,
        observed_exit_ipv6: null,
        member_forwarding_observed: null,
        drift: [],
      });
      renderAdmin(locale, `/admin/nodes/${NEW_NODE_ID}`);

      const control = await screen.findByTestId('node-status-control');
      expect(control.textContent).toBe(dict['node.controlStatus.stale']);
      expect(screen.getByTestId('node-status-data-health').textContent).toBe(
        dict['node.dataHealth.unknown'],
      );
      expect(screen.getByTestId('node-status-provisioning').textContent).toBe(
        dict['node.provisioningState.pending'],
      );
      expect(screen.getByTestId('node-status-platform').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-exit-ipv4').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-exit-ipv6').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-app-exit-name').textContent).toBe(
        dict['common.notReported'],
      );
      // Forwarding the node never reported is not shown as switched off.
      const forwarding = screen.getByTestId('observed-member-forwarding');
      // Compare the full label. "No" also starts "Not yet reported".
      expect(forwarding.firstElementChild?.textContent).toBe(
        fill(dict['admin.nodeDetail.forwardingObserved'], {
          value: dict['common.notReported'],
        }),
      );
      expect(forwarding.firstElementChild?.textContent).not.toBe(
        fill(dict['admin.nodeDetail.forwardingObserved'], { value: dict['common.no'] }),
      );
      expect(screen.getByTestId('node-drift-none').textContent).toBe(
        dict['admin.nodeDetail.drift.none'],
      );
    });

    it(`TestNODE02_RetiredNodeSaysWhenItWasRetired_${locale}`, async () => {
      const retiredAt = '2026-11-02T10:00:00Z';
      setMockNodeOverride(RETIRED_NODE_ID, {
        lifecycle_state: 'retired',
        retired_at: retiredAt,
        data_health: 'failed',
        provisioning_state: 'failed',
        control_status: 'offline',
        platform: { os: 'ubuntu', os_version: '22.04', arch: 'amd64' },
        observed_exit_ipv4: null,
        observed_exit_ipv6: '2001:db8::10',
      });
      renderAdmin(locale, `/admin/nodes/${RETIRED_NODE_ID}`);

      const retired = await screen.findByTestId('node-status-retired-at');
      expect(retired.textContent).toBe(formatLocaleWithUtc(retiredAt, locale));
      expect(screen.getByTestId('node-status-control').textContent).toBe(
        dict['node.controlStatus.offline'],
      );
      expect(screen.getByTestId('node-status-data-health').textContent).toBe(
        dict['node.dataHealth.failed'],
      );
      expect(screen.getByTestId('node-status-provisioning').textContent).toBe(
        dict['node.provisioningState.failed'],
      );
      expect(screen.getByTestId('node-status-platform').textContent).toBe(
        fill(dict['admin.nodeDetail.status.platformValue'], {
          os: dict['node.platformOs.ubuntu'],
          version: '22.04',
          arch: dict['node.architecture.amd64'],
        }),
      );
      expect(screen.getByTestId('node-status-exit-ipv4').textContent).toBe(
        dict['common.notReported'],
      );
      expect(screen.getByTestId('node-status-exit-ipv6').textContent).toBe(
        '2001:db8::10',
      );
    });

    it(`TestNODE02_NodePageListsDifferencesFromTheTarget_${locale}`, async () => {
      // The mock node whose published route NetBird no longer has.
      const failed = createInitialMockState('admin').nodes[SAFETY_FAILED_NODE_ID];
      expect(failed?.drift).toEqual([
        { field: 'netbird_route', desired: 'published', observed: 'withdrawn' },
      ]);
      const { container } = renderAdmin(locale, `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);

      const section = await screen.findByTestId('node-drift-section');
      const table = within(section).getByRole('table', {
        name: dict['admin.nodeDetail.drift.title'],
      });
      const row = within(table).getByTestId('node-drift-row-0');
      expect(cellTexts(row)).toEqual([
        dict['node.driftField.netbirdRoute'],
        dict['node.publicationIntent.published'],
        dict['node.publicationObserved.withdrawn'],
      ]);
      expect(within(section).queryByTestId('node-drift-none')).toBeNull();

      await assertAccessible(container);
    });

    it(`TestNODE02_DifferencesNameEachFieldAndKeepWhatControlWrote_${locale}`, async () => {
      setMockNodeOverride(NEW_NODE_ID, {
        drift: [
          {
            field: 'netbird_route_evidence',
            desired: 'published',
            observed: 'readback_failed:unavailable',
          },
          {
            field: 'desired_state_restore_observation',
            desired: 'observation received after 2026-11-01T00:00:00Z',
            observed: null,
          },
          { field: 'netbird_route_config', desired: null, observed: '0a1b2c3d4e5f6071' },
          { field: 'future_field', desired: 'x', observed: 'y' },
        ],
      });
      renderAdmin(locale, `/admin/nodes/${NEW_NODE_ID}`);

      const section = await screen.findByTestId('node-drift-section');
      const rows = within(section)
        .getAllByRole('row')
        .slice(1)
        .map((row: HTMLElement) => cellTexts(row));
      expect(rows).toEqual([
        [
          dict['node.driftField.netbirdRouteEvidence'],
          dict['node.publicationIntent.published'],
          'readback_failed:unavailable',
        ],
        [
          dict['node.driftField.restoreObservation'],
          'observation received after 2026-11-01T00:00:00Z',
          dict['common.notReported'],
        ],
        [
          dict['node.driftField.netbirdRouteConfig'],
          dict['common.none'],
          '0a1b2c3d4e5f6071',
        ],
        // A field the portal does not know yet shows as control names it.
        ['future_field', 'x', 'y'],
      ]);
    });
  }
});
