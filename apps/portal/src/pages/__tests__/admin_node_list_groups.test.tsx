import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { UpdateJobState } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  createInitialMockState,
  OFFLINE_NODE_ID,
  PRIMARY_GROUP_ID,
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node list names each node's allowed member groups and its latest update
// job, as the spec's node list asks (group and update result). A group the
// group list does not have, or every group while the list cannot be read,
// keeps the ID control sent; an update state the portal does not know keeps
// its code; a node with no update job shows no update line.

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

function badgeTexts(cell: HTMLElement): Array<string | null> {
  return Array.from(cell.querySelectorAll('.badge')).map((b) => b.textContent);
}

// The mock group list has these two groups.
const PRIMARY_GROUP = 'standard-exits (Standard Member Exits)';
const SECONDARY_GROUP = 'default-members (Default Members Group)';
const UNLISTED_GROUP_ID = '5b7c9d1e-2f3a-4b4c-8d5e-6f7a8b9c0d15';
const NEW_NODE_ID = '22222222-0000-4000-8000-000000000156';

function updateJob(state: UpdateJobState) {
  return {
    batch_id: null,
    job_id: '7a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c56',
    generation: '9',
    state,
    last_result_at: '2026-10-28T14:06:00Z',
    last_observed_at: '2026-10-28T14:06:30Z',
    last_error_code: null,
  };
}

describe('the node list names groups and the latest update', () => {
  it('TestNODE01_MockNodesHaveTheGroupsAndUpdatesTheseTestsExpect', () => {
    const state = createInitialMockState('admin');
    expect(state.groups.map((g) => [g.group_id, `${g.code} (${g.name})`])).toEqual([
      [PRIMARY_GROUP_ID, PRIMARY_GROUP],
      [SECONDARY_GROUP_ID, SECONDARY_GROUP],
    ]);
    expect(state.nodes[PRIMARY_NODE_ID]?.member_group_ids).toEqual([PRIMARY_GROUP_ID]);
    expect(state.nodes[OFFLINE_NODE_ID]?.member_group_ids).toEqual([]);
    expect(state.nodes[PRIMARY_NODE_ID]?.update).toBeNull();
    expect(state.nodes[SAFETY_FAILED_NODE_ID]?.update?.state).toBe('downloading');
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_NodeListNamesEachNodesMemberGroups_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/nodes');
      const table = await screen.findByTestId('nodes-table');
      expect(
        within(table).getByRole('columnheader', { name: dict['admin.nodes.col.groups'] }),
      ).toBeInTheDocument();

      await waitFor(() =>
        expect(badgeTexts(screen.getByTestId(`node-groups-${PRIMARY_NODE_ID}`))).toEqual([
          PRIMARY_GROUP,
        ]),
      );
      // A node with no groups says so.
      const offline = screen.getByTestId(`node-groups-${OFFLINE_NODE_ID}`);
      expect(offline.textContent).toBe(dict['admin.nodeDetail.attachedGroups.none']);
      expect(badgeTexts(offline)).toEqual([]);
      expect(within(table).queryByText(PRIMARY_GROUP_ID)).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_GroupMissingFromTheListKeepsItsId_${locale}`, async () => {
      setMockNodeOverride(NEW_NODE_ID, {
        name: 'Unlisted group node',
        member_group_ids: [UNLISTED_GROUP_ID, SECONDARY_GROUP_ID],
      });
      renderAdmin(locale, '/admin/nodes');
      await screen.findByTestId(`node-groups-${NEW_NODE_ID}`);
      await waitFor(() =>
        expect(badgeTexts(screen.getByTestId(`node-groups-${NEW_NODE_ID}`))).toEqual([
          UNLISTED_GROUP_ID,
          SECONDARY_GROUP,
        ]),
      );
    }, 20000);

    it(`TestNODE01_NodeListKeepsGroupIdsWhenTheGroupListCannotBeRead_${locale}`, async () => {
      let groupReads = 0;
      server.use(
        http.get('/api/v1/admin/groups', () => {
          groupReads += 1;
          return HttpResponse.json(
            {
              error: {
                code: 'INTERNAL_ERROR',
                message: 'Internal error.',
                request_id: 'd8e2b8f3-4a5e-4f6b-8c7d-8e9f0a1b2c3e',
                retryable: false,
                details: {},
              },
            },
            { status: 500 },
          );
        }),
      );

      const { container } = renderAdmin(locale, '/admin/nodes');
      await screen.findByTestId(`node-groups-${PRIMARY_NODE_ID}`);
      await waitFor(() => expect(groupReads).toBe(1));
      // The list still loads; the group keeps its ID.
      expect(badgeTexts(screen.getByTestId(`node-groups-${PRIMARY_NODE_ID}`))).toEqual([
        PRIMARY_GROUP_ID,
      ]);
      expect(screen.getByTestId(`node-row-${OFFLINE_NODE_ID}`)).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_NodeListNamesEachNodesLatestUpdateInWords_${locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, { update: updateJob('rolled_back') });
      setMockNodeOverride(NEW_NODE_ID, {
        name: 'Future update state node',
        update: updateJob('future_state' as unknown as UpdateJobState),
      });
      setMockNodeOverride(OFFLINE_NODE_ID, { update: null });

      const { container } = renderAdmin(locale, '/admin/nodes');
      const primary = await screen.findByTestId(`node-update-job-${PRIMARY_NODE_ID}`);
      expect(primary.textContent).toBe(
        fill(dict['admin.nodes.updateJob'], {
          state: dict['admin.updates.state.rolledBack'],
        }),
      );
      // The mock node still downloading its update says so in words.
      expect(
        screen.getByTestId(`node-update-job-${SAFETY_FAILED_NODE_ID}`).textContent,
      ).toBe(
        fill(dict['admin.nodes.updateJob'], {
          state: dict['admin.updates.state.downloading'],
        }),
      );
      // A state the portal does not know keeps its code.
      expect(screen.getByTestId(`node-update-job-${NEW_NODE_ID}`).textContent).toBe(
        fill(dict['admin.nodes.updateJob'], { state: 'future_state' }),
      );
      // A node with no update job has no update line.
      expect(screen.getByTestId(`node-row-${OFFLINE_NODE_ID}`)).toBeInTheDocument();
      expect(screen.queryByTestId(`node-update-job-${OFFLINE_NODE_ID}`)).toBeNull();
      await assertAccessible(container);
    }, 20000);
  }
});
