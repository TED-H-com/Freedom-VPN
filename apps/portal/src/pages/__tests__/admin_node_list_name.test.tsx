import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { getUserErrorMessage } from '../../api';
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

// The node list names a node, sets its region and picks its member groups
// from the node's own row (§18.1 naming and grouping, and §18.2 step 4: after
// its checks pass, the node gets the name, region and groups members will see
// before it is published). The dialog sends only what changed, at the version
// the row was read at, so a change someone made since then is a conflict to
// reload. It cannot clear a name or a region, and it leaves the node's
// capacity as it is. A new name or region is stored at once; a change of
// groups starts an operation the list follows. Publishing a node with no
// name, region or group offers to set them first.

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

interface SentPatch {
  nodeId: string;
  ifMatch: string | null;
  body: Record<string, unknown>;
}

function capturePatches(): { sent: SentPatch[]; stop: () => void } {
  const sent: SentPatch[] = [];
  const listener = ({ request }: { request: Request }) => {
    const match = /\/api\/v1\/admin\/nodes\/([^/]+)$/.exec(new URL(request.url).pathname);
    if (request.method.toUpperCase() !== 'PATCH' || !match) return;
    const nodeId = match[1] ?? '';
    const ifMatch = request.headers.get('If-Match');
    void request
      .clone()
      .json()
      .then((body: Record<string, unknown>) => sent.push({ nodeId, ifMatch, body }));
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const fill = (template: string, values: Record<string, string>): string =>
  Object.entries(values).reduce(
    (text, [key, value]) => text.replace(`{${key}}`, value),
    template,
  );

function initialVersion(nodeId: string): string {
  const node = createInitialMockState('admin').nodes[nodeId];
  if (!node) throw new Error(`no mock node ${nodeId}`);
  return node.resource_version;
}

describe('node list naming', () => {
  for (const [locale, dict] of LOCALES) {
    const nameButtonName = (node: string): string =>
      fill(dict['admin.nodes.rowAction.forNode'], {
        action: dict['admin.nodes.rowName.button'],
        node,
      });

    it(`TestNODE01_NodeListNamesANodeFromItsRow_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/nodes');
        const button: HTMLElement = await screen.findByRole('button', {
          name: nameButtonName('Singapore 3'),
        });
        expect(button).toHaveTextContent(dict['admin.nodes.rowName.button']);
        await user.click(button);

        const dialog: HTMLElement = await screen.findByRole('dialog', {
          name: fill(dict['admin.nodes.rowName.title'], { node: 'Singapore 3' }),
        });
        expect(within(dialog).getByTestId('node-row-name-identity')).toHaveTextContent(
          OFFLINE_NODE_ID,
        );
        expect(within(dialog).getByTestId('node-row-name-explain')).toHaveTextContent(
          dict['admin.nodes.rowName.explain'],
        );
        const name: HTMLElement = within(dialog).getByLabelText(
          dict['admin.nodeDetail.editForm.name'],
        );
        const region: HTMLElement = within(dialog).getByLabelText(
          dict['admin.nodeDetail.editForm.region'],
        );
        expect(name).toHaveValue('Singapore 3');
        expect(region).toHaveValue('sg-central');
        expect(name).toHaveFocus();
        // Singapore 3 has no member group yet: the operator's groups are
        // offered unticked, and the dialog says what that means.
        const groups: HTMLElement = within(dialog).getByRole('group', {
          name: dict['admin.nodeDetail.editForm.groups'],
        });
        const primary: HTMLElement = await within(groups).findByRole('checkbox', {
          name: /Standard Member Exits/,
        });
        expect(primary).toHaveAttribute(
          'data-testid',
          `node-row-name-group-${PRIMARY_GROUP_ID}`,
        );
        expect(primary).not.toBeChecked();
        expect(
          within(groups).getByTestId(`node-row-name-group-${SECONDARY_GROUP_ID}`),
        ).not.toBeChecked();
        expect(
          within(groups).getByTestId('node-row-name-no-group-ticked'),
        ).toHaveTextContent(dict['admin.exitPreview.noGroupTicked']);
        await assertAccessible(container);

        await user.clear(name);
        await user.type(name, 'Singapore 4');
        await user.click(
          within(dialog).getByRole('button', { name: dict['admin.nodes.rowName.save'] }),
        );

        await waitFor(() => expect(capture.sent).toHaveLength(1), { timeout: 10000 });
        const [sent] = capture.sent;
        expect(sent?.nodeId).toBe(OFFLINE_NODE_ID);
        expect(sent?.ifMatch).toBe(`"${initialVersion(OFFLINE_NODE_ID)}"`);
        // Only the new name: the region, member groups and capacity are left
        // out, so they stay as they are.
        expect(sent?.body).toEqual({ name: 'Singapore 4' });

        await waitFor(() =>
          expect(screen.queryByTestId('node-row-name-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('node-row-name-saved')).toHaveTextContent(
          fill(dict['admin.nodes.rowName.saved'], { node: 'Singapore 4' }),
        );
        // A name alone starts no operation.
        expect(screen.queryByTestId('operation-banner')).toBeNull();
        await waitFor(() =>
          expect(screen.getByTestId(`node-row-${OFFLINE_NODE_ID}`)).toHaveTextContent(
            'Singapore 4',
          ),
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE01_NodeListNameDialogSaysWhenNothingChangedOrAFieldIsCleared_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        await user.click(await screen.findByTestId(`node-row-name-${PRIMARY_NODE_ID}`));
        const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
        const save: HTMLElement = within(dialog).getByTestId('node-row-name-save');

        // Nothing changed: nothing is sent, and the dialog says so.
        await user.click(save);
        expect(within(dialog).getByTestId('node-row-name-unchanged')).toHaveTextContent(
          dict['admin.memberDetail.settingsUnchanged'],
        );

        // A cleared name is refused before anything is sent.
        await user.clear(within(dialog).getByTestId('node-row-name-name'));
        await user.click(save);
        const problems: HTMLElement = within(dialog).getByTestId(
          'node-row-name-problems',
        );
        expect(problems).toHaveTextContent(
          fill(dict['fieldError.line'], {
            field: dict['fieldError.field.name'],
            reason: dict['fieldError.reason.required'],
          }),
        );
        expect(within(dialog).queryByTestId('node-row-name-unchanged')).toBeNull();
        expect(capture.sent).toHaveLength(0);

        // Cancel closes the dialog and leaves the node as it was.
        await user.click(within(dialog).getByTestId('node-row-name-cancel'));
        expect(screen.queryByTestId('node-row-name-dialog')).toBeNull();
        expect(screen.getByTestId(`node-row-${PRIMARY_NODE_ID}`)).toHaveTextContent(
          'Tokyo 1',
        );
        expect(capture.sent).toHaveLength(0);
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE01_NodeListPicksANodesMemberGroupsFromItsRow_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        await user.click(await screen.findByTestId(`node-row-name-${PRIMARY_NODE_ID}`));
        const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
        const primary: HTMLElement = await within(dialog).findByTestId(
          `node-row-name-group-${PRIMARY_GROUP_ID}`,
        );
        const secondary: HTMLElement = within(dialog).getByTestId(
          `node-row-name-group-${SECONDARY_GROUP_ID}`,
        );
        // Tokyo 1 starts with its own group ticked.
        expect(primary).toBeChecked();
        expect(secondary).not.toBeChecked();
        expect(within(dialog).queryByTestId('node-row-name-no-group-ticked')).toBeNull();

        // Unticking every group says no member could choose the exit.
        await user.click(primary);
        expect(within(dialog).getByTestId('node-row-name-no-group-ticked')).toBeVisible();
        await user.click(primary);
        await user.click(secondary);
        await user.click(within(dialog).getByTestId('node-row-name-save'));

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        const [sent] = capture.sent;
        expect(sent?.ifMatch).toBe(`"${initialVersion(PRIMARY_NODE_ID)}"`);
        // Only the groups: the name and region are left out.
        expect(sent?.body).toEqual({
          member_group_ids: [PRIMARY_GROUP_ID, SECONDARY_GROUP_ID],
        });

        // A change of groups goes to the node, so the list follows its
        // progress instead of saying it is done.
        await waitFor(() =>
          expect(screen.queryByTestId('node-row-name-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('node-row-action-started-text')).toHaveTextContent(
          fill(dict['admin.nodes.rowAction.started'], { node: 'Tokyo 1' }),
        );
        expect(screen.getByTestId('operation-banner')).toBeVisible();
        expect(screen.queryByTestId('node-row-name-saved')).toBeNull();
        await waitFor(() =>
          expect(screen.getByTestId(`node-row-${PRIMARY_NODE_ID}`)).toHaveTextContent(
            'Default Members Group',
          ),
        );
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE01_PublishingAnUnnamedNodeOffersToNameItFirst_${locale}`, async () => {
      setMockNodeOverride(OFFLINE_NODE_ID, { name: null, region: null });
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        await user.click(
          await screen.findByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
        );
        const publish: HTMLElement = await screen.findByTestId('node-row-action-dialog');
        const first: HTMLElement = within(publish).getByTestId(
          'node-row-action-name-first',
        );
        expect(first).toHaveTextContent(dict['admin.nodes.rowName.first']);
        await user.click(first);

        // The publish dialog gives way to the name dialog, which starts empty.
        expect(screen.queryByTestId('node-row-action-dialog')).toBeNull();
        const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
        const name: HTMLElement = within(dialog).getByTestId('node-row-name-name');
        const region: HTMLElement = within(dialog).getByTestId('node-row-name-region');
        expect(name).toHaveValue('');
        expect(region).toHaveValue('');
        await user.type(name, 'Singapore 3');
        await user.type(region, 'sg-central');
        await user.click(
          await within(dialog).findByTestId(`node-row-name-group-${PRIMARY_GROUP_ID}`),
        );
        await user.click(within(dialog).getByTestId('node-row-name-save'));

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          name: 'Singapore 3',
          region: 'sg-central',
          member_group_ids: [PRIMARY_GROUP_ID],
        });
        // The progress names the node by its new name.
        await waitFor(() =>
          expect(screen.getByTestId('node-row-action-started-text')).toHaveTextContent(
            fill(dict['admin.nodes.rowAction.started'], { node: 'Singapore 3' }),
          ),
        );

        // Once named and grouped, publishing no longer offers to set them first.
        await waitFor(() =>
          expect(screen.getByTestId(`node-region-${OFFLINE_NODE_ID}`)).toHaveTextContent(
            'sg-central',
          ),
        );
        await waitFor(() =>
          expect(screen.getByTestId(`node-row-${OFFLINE_NODE_ID}`)).toHaveTextContent(
            'Standard Member Exits',
          ),
        );
        await user.click(screen.getByTestId(`node-row-published-${OFFLINE_NODE_ID}`));
        const again: HTMLElement = await screen.findByTestId('node-row-action-dialog');
        expect(within(again).queryByTestId('node-row-action-name-first')).toBeNull();
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE01_PublishingANodeWithNoGroupOffersToPickOneFirst_${locale}`, async () => {
      // Singapore 3 has a name and a region but no member group; Tokyo 1,
      // not published here, has all three.
      setMockNodeOverride(PRIMARY_NODE_ID, { publication_intent: 'unpublished' });
      const user = userEvent.setup();
      renderAdmin(locale, '/admin/nodes');
      await user.click(
        await screen.findByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
      );
      const publish: HTMLElement = await screen.findByTestId('node-row-action-dialog');
      await user.click(within(publish).getByTestId('node-row-action-name-first'));
      const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
      expect(within(dialog).getByTestId('node-row-name-name')).toHaveValue('Singapore 3');
      expect(within(dialog).getByTestId('node-row-name-no-group-ticked')).toBeVisible();

      // A named node with a group is published without the offer.
      await user.click(within(dialog).getByTestId('node-row-name-cancel'));
      await user.click(screen.getByTestId(`node-row-published-${PRIMARY_NODE_ID}`));
      const other: HTMLElement = await screen.findByTestId('node-row-action-dialog');
      expect(within(other).queryByTestId('node-row-action-name-first')).toBeNull();
    });

    it(`TestNODE01_NodeListNameChangedSinceReadIsAConflictToReload_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        const button: HTMLElement = await screen.findByTestId(
          `node-row-name-${PRIMARY_NODE_ID}`,
        );
        // Someone else changes Tokyo 1 after this list was read.
        const before = initialVersion(PRIMARY_NODE_ID);
        setMockNodeOverride(PRIMARY_NODE_ID, {
          resource_version: String(BigInt(before) + 3n),
          region: 'jp-osaka',
        });

        await user.click(button);
        const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
        const name: HTMLElement = within(dialog).getByTestId('node-row-name-name');
        await user.clear(name);
        await user.type(name, 'Tokyo 2');
        await user.click(within(dialog).getByTestId('node-row-name-save'));

        const conflict: HTMLElement = await screen.findByTestId('conflict-dialog');
        expect(conflict).toHaveTextContent(dict['conflict.dialog.title']);
        expect(screen.queryByTestId('node-row-name-dialog')).toBeNull();
        expect(capture.sent).toHaveLength(1);
        expect(capture.sent[0]?.ifMatch).toBe(`"${before}"`);
        expect(screen.queryByTestId('node-row-name-saved')).toBeNull();

        await user.click(within(conflict).getByTestId('conflict-reload-btn'));
        await waitFor(() => expect(screen.queryByTestId('conflict-dialog')).toBeNull());
        await waitFor(() =>
          expect(screen.getByTestId(`node-region-${PRIMARY_NODE_ID}`)).toHaveTextContent(
            'jp-osaka',
          ),
        );
        // The other change was kept: Tokyo 1 keeps its name.
        expect(screen.getByTestId(`node-row-${PRIMARY_NODE_ID}`)).toHaveTextContent(
          'Tokyo 1',
        );
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE01_ARefusedNameShowsInsideTheDialog_${locale}`, async () => {
      server.use(
        http.patch(`/api/v1/admin/nodes/${OFFLINE_NODE_ID}`, () =>
          HttpResponse.json(
            {
              error: {
                code: 'INTERNAL_ERROR',
                message: 'Internal error.',
                request_id: '3b6f1c2e-8d4a-4f0b-9e7c-5a1d2c3b4e6f',
                retryable: false,
                details: {},
              },
            },
            { status: 500 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderAdmin(locale, '/admin/nodes');
      await user.click(await screen.findByTestId(`node-row-name-${OFFLINE_NODE_ID}`));
      const dialog: HTMLElement = await screen.findByTestId('node-row-name-dialog');
      const region: HTMLElement = within(dialog).getByTestId('node-row-name-region');
      await user.clear(region);
      await user.type(region, 'sg-west');
      await user.click(within(dialog).getByTestId('node-row-name-save'));

      const alert: HTMLElement = await within(dialog).findByTestId('node-row-name-error');
      expect(alert).toHaveTextContent(getUserErrorMessage('INTERNAL_ERROR', locale));
      // The dialog stays open with what was typed, so the operator can retry.
      expect(screen.getByTestId('node-row-name-dialog')).toBeVisible();
      expect(region).toHaveValue('sg-west');
      expect(screen.queryByTestId('node-row-name-saved')).toBeNull();
    });

    it(`TestNODE01_ARevokedNodeOffersNoNameChangeFromItsRow_${locale}`, async () => {
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
        lifecycle_state: 'revoked',
        publication_intent: 'disabled',
      });
      renderAdmin(locale, '/admin/nodes');
      const revokedRow: HTMLElement = await screen.findByTestId(
        `node-row-${SAFETY_FAILED_NODE_ID}`,
      );
      expect(
        within(revokedRow).queryByTestId(`node-row-name-${SAFETY_FAILED_NODE_ID}`),
      ).toBeNull();
      expect(screen.getByTestId(`node-row-name-${PRIMARY_NODE_ID}`)).toHaveAccessibleName(
        nameButtonName('Tokyo 1'),
      );
    });
  }
});
