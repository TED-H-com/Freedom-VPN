import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  createInitialMockState,
  OFFLINE_NODE_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A node may be added with no name or region. The admin screens then say so
// in words: the node list names neither the ID twice nor an empty region, and
// the node page and the fleet update target say the node has no name.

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

function occurrences(text: string, part: string): number {
  return text.split(part).length - 1;
}

const NEW_NODE_ID = '22222222-0000-4000-8000-000000000157';

// The batch read with the offline node's target carrying no name.
function useBatchWithUnnamedTarget() {
  const batch = structuredClone(createInitialMockState('admin').updateBatch);
  const target = batch.targets.find((item) => item.node_id === OFFLINE_NODE_ID);
  if (!target) throw new Error('mock batch has no offline node target');
  target.node_name = null;
  server.use(
    http.get('/api/v1/admin/update-batches/:batchId', () => HttpResponse.json(batch)),
  );
}

describe('admin screens name an unnamed node in words', () => {
  it('TestNODE01_MockNodesHaveTheNamesAndRegionsTheseTestsExpect', () => {
    const state = createInitialMockState('admin');
    expect(state.nodes[PRIMARY_NODE_ID]?.name).toBe('Tokyo 1');
    expect(state.nodes[PRIMARY_NODE_ID]?.region).toBe('jp-tokyo');
    expect(state.nodes[OFFLINE_NODE_ID]?.name).toBe('Singapore 3');
    expect(
      state.updateBatch.targets.map((target) => [target.node_id, target.node_name]),
    ).toEqual([
      [PRIMARY_NODE_ID, 'Tokyo 1'],
      [SAFETY_FAILED_NODE_ID, 'Taipei 2'],
      [OFFLINE_NODE_ID, 'Singapore 3'],
    ]);
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_NodeListNamesAnUnnamedNodeInWords_${locale}`, async () => {
      setMockNodeOverride(NEW_NODE_ID, { name: null, region: null });

      const { container } = renderAdmin(locale, '/admin/nodes');
      const unnamed = await screen.findByTestId(`node-name-${NEW_NODE_ID}`);
      expect(unnamed.textContent).toBe(dict['admin.nodes.noName']);
      expect(screen.getByTestId(`node-region-${NEW_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.noRegion'],
      );
      // The row shows the node's ID once, in the identity line.
      const row = screen.getByTestId(`node-row-${NEW_NODE_ID}`);
      expect(occurrences(row.textContent ?? '', NEW_NODE_ID)).toBe(1);
      expect(
        within(screen.getByTestId(`node-identity-${NEW_NODE_ID}`)).getByText(NEW_NODE_ID),
      ).toBeInTheDocument();

      // A named node keeps its name and region.
      expect(screen.getByTestId(`node-name-${PRIMARY_NODE_ID}`).textContent).toBe(
        'Tokyo 1',
      );
      expect(screen.getByTestId(`node-region-${PRIMARY_NODE_ID}`).textContent).toBe(
        'jp-tokyo',
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_NodePageTitleNamesAnUnnamedNodeInWords_${locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, { name: null });

      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const title = await screen.findByRole(
        'heading',
        {
          level: 1,
          name: fill(dict['admin.nodeDetail.title'], {
            name: dict['admin.nodes.noName'],
          }),
        },
        { timeout: 10000 },
      );
      expect(title.textContent).not.toContain(PRIMARY_NODE_ID);
      // The ID is still shown below the title.
      expect(screen.getByTestId('node-detail-meta')).toHaveTextContent(PRIMARY_NODE_ID);
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_UpdateTargetWithNoNodeNameSaysSo_${locale}`, async () => {
      useBatchWithUnnamedTarget();
      const user = userEvent.setup();

      const { container } = renderAdmin(locale, '/admin/updates');
      const table = await screen.findByTestId('batch-targets-table', undefined, {
        timeout: 10000,
      });
      expect(
        within(table).getByRole('columnheader', { name: dict['admin.updates.col.node'] }),
      ).toBeInTheDocument();
      expect(screen.getByTestId(`target-node-name-${OFFLINE_NODE_ID}`).textContent).toBe(
        dict['admin.nodes.noName'],
      );
      expect(screen.getByTestId(`target-node-name-${PRIMARY_NODE_ID}`).textContent).toBe(
        'Tokyo 1',
      );

      await user.click(screen.getByTestId(`inspect-target-${OFFLINE_NODE_ID}`));
      expect(
        await screen.findByRole('heading', {
          level: 3,
          name: fill(dict['admin.updates.targetDetailTitle'], {
            hostname: dict['admin.nodes.noName'],
          }),
        }),
      ).toBeInTheDocument();
      const link = screen.getByTestId('target-detail-node-link');
      expect(link.textContent).toBe(`${dict['admin.updates.openNodePage']} →`);
      expect(link.getAttribute('href')).toBe(`/admin/nodes/${OFFLINE_NODE_ID}`);

      // A named target links to its node by name.
      await user.click(screen.getByTestId(`inspect-target-${SAFETY_FAILED_NODE_ID}`));
      expect(
        await screen.findByRole('heading', {
          level: 3,
          name: fill(dict['admin.updates.targetDetailTitle'], { hostname: 'Taipei 2' }),
        }),
      ).toBeInTheDocument();
      expect(screen.getByTestId('target-detail-node-link').textContent).toBe(
        'Taipei 2 →',
      );
      await assertAccessible(container);
    }, 20000);
  }
});
