import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import type { NodeIncarnation } from '../../api/types';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatBytesDual } from '../../lib/decimal';
import { PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockNodeIncarnations, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node page lists every install the node has had, newest first: whether
// each is in service, why a retired one stopped, when it was installed and
// retired, its key fingerprint and the usage it reported, in both languages.
// The seeded node carries the contract's example list.

const CURRENT_ID = 'd1c5d642-f6ac-4ca4-bcd6-5460d491a2e0';
const REPLACED_ID = '658afaf6-d9e7-4bd0-aedf-72b713c22868';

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

function captureInstallQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === `/api/v1/admin/nodes/${PRIMARY_NODE_ID}/incarnations`
    ) {
      sent.push(url.searchParams);
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

function manyInstalls(count: number): NodeIncarnation[] {
  const out: NodeIncarnation[] = [];
  for (let i = 0; i < count; i += 1) {
    const n = String(i).padStart(12, '0');
    const day = String(1 + (i % 28)).padStart(2, '0');
    out.push({
      incarnation_id: `7a1e0c3d-5b2f-4e8a-9c61-${n}`,
      state: i === 0 ? 'active' : 'retired',
      enrollment_id: `3c9d2b14-8e7f-4a05-b6d3-${n}`,
      created_at: `2026-09-${day}T10:00:00Z`,
      bound_at: `2026-09-${day}T10:00:01Z`,
      retired_at: i === 0 ? null : `2026-09-${day}T11:00:00Z`,
      retire_reason: i === 0 ? null : 'reinstall',
      bound_public_key_sha256: 'ab'.repeat(32),
      current: i === 0,
      usage: { upload_bytes: '0', download_bytes: '0', through: null },
    });
  }
  return out;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const NODE_PATH = `/admin/nodes/${PRIMARY_NODE_ID}`;

describe('node installs on the node page', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_InstallsAreListedNewestFirstInWords_${locale}`, async () => {
      const { container } = renderAdmin(locale, NODE_PATH);
      const section = await screen.findByTestId('node-installs-section');
      expect(
        within(section).getByText(dict['admin.nodeDetail.installs.title']),
      ).toBeInTheDocument();
      await within(section).findByTestId(`node-install-row-${CURRENT_ID}`);
      const rows = within(section).getAllByTestId(/^node-install-row-/);
      expect(rows.map((r) => r.getAttribute('data-testid'))).toEqual([
        `node-install-row-${CURRENT_ID}`,
        `node-install-row-${REPLACED_ID}`,
      ]);

      // The install in service is the current one and has no retire time.
      const current = screen.getByTestId(`node-install-state-${CURRENT_ID}`);
      expect(current).toHaveAttribute('data-state', 'active');
      expect(current).toHaveTextContent(dict['node.incarnationState.active']);
      expect(screen.getByTestId(`node-install-current-${CURRENT_ID}`)).toHaveTextContent(
        dict['admin.nodeDetail.installs.current'],
      );
      expect(screen.queryByTestId(`node-install-reason-${CURRENT_ID}`)).toBeNull();
      expect(
        screen.getByTestId(`node-install-installed-${CURRENT_ID}`).textContent,
      ).toContain(formatLocaleWithUtc('2026-10-30T16:00:01Z', locale));
      expect(screen.getByTestId(`node-install-retired-${CURRENT_ID}`)).toHaveTextContent(
        dict['admin.nodeDetail.installs.notRetired'],
      );
      expect(
        screen.getByTestId(`node-install-usage-${CURRENT_ID}`).textContent,
      ).toContain(
        dict['admin.nodeDetail.installs.lastReport'].replace(
          '{time}',
          formatLocaleWithUtc('2026-10-30T18:00:00Z', locale),
        ),
      );

      // The earlier install was replaced by a reinstall and keeps its own usage.
      const replaced = screen.getByTestId(`node-install-state-${REPLACED_ID}`);
      expect(replaced).toHaveAttribute('data-state', 'retired');
      expect(replaced).toHaveTextContent(dict['node.incarnationState.retired']);
      expect(screen.getByTestId(`node-install-reason-${REPLACED_ID}`)).toHaveTextContent(
        dict['node.incarnationRetireReason.reinstall'],
      );
      expect(screen.queryByTestId(`node-install-current-${REPLACED_ID}`)).toBeNull();
      expect(
        screen.getByTestId(`node-install-retired-${REPLACED_ID}`).textContent,
      ).toContain(formatLocaleWithUtc('2026-10-30T15:30:00Z', locale));
      const usage = screen.getByTestId(`node-install-usage-${REPLACED_ID}`);
      expect(usage).toHaveTextContent(formatBytesDual('9007199254740993'));
      expect(usage).toHaveTextContent(dict['admin.nodeDetail.installs.noReport']);
      expect(screen.getByTestId(`node-install-key-${REPLACED_ID}`)).toHaveTextContent(
        '756457d39c4df7c0ca274fff8eec70c39283272892107b7682081dee80defacf',
      );
      expect(screen.queryByTestId('node-installs-pagination')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE02_ANodeNeverInstalledSaysSo_${locale}`, async () => {
      setMockNodeIncarnations(PRIMARY_NODE_ID, []);
      renderAdmin(locale, NODE_PATH);
      expect(await screen.findByTestId('node-installs-none')).toHaveTextContent(
        dict['admin.nodeDetail.installs.none'],
      );
      expect(screen.queryByTestId(/^node-install-row-/)).toBeNull();
    }, 20000);

    it(`TestNODE02_InstallsArePagedWithAPageNumber_${locale}`, async () => {
      const installs = manyInstalls(55);
      setMockNodeIncarnations(PRIMARY_NODE_ID, installs);
      const capture = captureInstallQueries();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, NODE_PATH);
        const section = await screen.findByTestId('node-installs-section');
        await within(section).findByTestId(
          `node-install-row-${installs[0]!.incarnation_id}`,
        );
        expect(within(section).getAllByTestId(/^node-install-row-/)).toHaveLength(50);
        expect(screen.getByTestId('node-installs-page-number')).toHaveTextContent(
          dict['common.pagination.page'].replace('{page}', '1'),
        );
        expect(screen.getByTestId('node-installs-prev-page-btn')).toBeDisabled();

        await user.click(screen.getByTestId('node-installs-next-page-btn'));
        await within(section).findByTestId(
          `node-install-row-${installs[50]!.incarnation_id}`,
        );
        expect(within(section).getAllByTestId(/^node-install-row-/)).toHaveLength(5);
        expect(screen.getByTestId('node-installs-page-number')).toHaveTextContent(
          dict['common.pagination.page'].replace('{page}', '2'),
        );
        expect(screen.getByTestId('node-installs-next-page-btn')).toBeDisabled();

        await user.click(screen.getByTestId('node-installs-prev-page-btn'));
        await within(section).findByTestId(
          `node-install-row-${installs[0]!.incarnation_id}`,
        );

        const sentLimits = capture.sent.map((q) => q.get('limit'));
        expect(new Set(sentLimits)).toEqual(new Set(['50']));
        expect(
          capture.sent.some((q) => q.get('cursor') === installs[49]!.incarnation_id),
        ).toBe(true);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE02_RevokingTheNodeEndsItsInstallInService_${locale}`, async () => {
      const user = userEvent.setup();
      renderAdmin(locale, NODE_PATH);
      await screen.findByTestId(`node-install-state-${CURRENT_ID}`);
      await user.click(screen.getByTestId('revoke-node-identity-btn'));
      await user.type(screen.getByTestId('node-revoke-reason'), 'Host decommissioned');
      await user.click(screen.getByTestId('node-revoke-confirm'));
      await waitFor(() =>
        expect(screen.getByTestId(`node-install-state-${CURRENT_ID}`)).toHaveAttribute(
          'data-state',
          'retired',
        ),
      );
      expect(screen.getByTestId(`node-install-reason-${CURRENT_ID}`)).toHaveTextContent(
        dict['node.incarnationRetireReason.revocation'],
      );
      // Control keeps it as the node's current install; only a new enrollment replaces it.
      expect(
        screen.getByTestId(`node-install-current-${CURRENT_ID}`),
      ).toBeInTheDocument();
      expect(
        screen.getByTestId(`node-install-retired-${CURRENT_ID}`),
      ).not.toHaveTextContent(dict['admin.nodeDetail.installs.notRetired']);
      // The install a reinstall replaced keeps its own reason.
      expect(screen.getByTestId(`node-install-reason-${REPLACED_ID}`)).toHaveTextContent(
        dict['node.incarnationRetireReason.reinstall'],
      );
    }, 20000);

    it(`TestNODE02_AnInstallsReadErrorStaysInItsSection_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/nodes/:nodeId/incarnations', () => HttpResponse.error()),
      );
      const { container } = renderAdmin(locale, NODE_PATH);
      expect(await screen.findByTestId('node-installs-error')).toBeInTheDocument();
      // The rest of the node page still shows.
      expect(screen.getByTestId('node-recent-errors-section')).toBeInTheDocument();
      await waitFor(() =>
        expect(screen.queryByTestId('node-installs-loading')).toBeNull(),
      );
      expect(screen.queryByTestId('node-installs-none')).toBeNull();
      await assertAccessible(container);
    }, 20000);
  }
});
