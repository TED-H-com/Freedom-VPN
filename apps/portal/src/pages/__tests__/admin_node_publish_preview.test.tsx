import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { OFFLINE_NODE_ID, PRIMARY_GROUP_ID, PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Before an admin publishes a node (§18.2 step 4), the screen says what
// members will see of its exit: the name and region they pick it by and the
// member groups that may choose it. Control publishes a node with no name, no
// region or no member group, so the screen says what that means first: with
// no group no member can use the exit, and without a name or region members
// see a blank. Publishing still goes ahead when the admin chooses to.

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

function capturePublications(): { bodies: unknown[]; stop: () => void } {
  const bodies: unknown[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    if (request.method.toUpperCase() !== 'PUT' || !path.endsWith('/publication')) return;
    void request
      .clone()
      .json()
      .then((body: unknown) => bodies.push(body));
  };
  server.events.on('request:start', listener);
  return { bodies, stop: () => server.events.removeListener('request:start', listener) };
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

// The mock group list names these two groups.
const PRIMARY_GROUP = 'standard-exits (Standard Member Exits)';
const SECONDARY_GROUP = 'default-members (Default Members Group)';

describe('publishing a node says what members will see', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE01_NodeListPublishSaysWhatMembersWillSee_${locale}`, async () => {
      setMockNodeOverride(OFFLINE_NODE_ID, {
        group_ids: [PRIMARY_GROUP_ID],
        member_group_ids: [PRIMARY_GROUP_ID],
      });
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, '/admin/nodes');
      await user.click(
        await screen.findByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
      );

      const dialog: HTMLElement = await screen.findByRole('dialog', {
        name: fill(dict['admin.nodes.rowAction.publishTitle'], { node: 'Singapore 3' }),
      });
      const view: HTMLElement = within(dialog).getByTestId('node-row-action-member-view');
      expect(view).toHaveTextContent(dict['admin.exitPreview.title']);
      expect(
        within(view).getByTestId('node-row-action-member-view-name').textContent,
      ).toBe('Singapore 3');
      expect(
        within(view).getByTestId('node-row-action-member-view-region').textContent,
      ).toBe('sg-central');
      await waitFor(() =>
        expect(
          within(view).getByTestId('node-row-action-member-view-groups').textContent,
        ).toBe(PRIMARY_GROUP),
      );
      // Nothing is missing, so nothing warns.
      expect(
        within(view).queryByTestId('node-row-action-member-view-no-group'),
      ).toBeNull();
      expect(
        within(view).queryByTestId('node-row-action-member-view-unnamed'),
      ).toBeNull();
      await assertAccessible(container);

      // Unpublishing changes nothing members choose from, so it shows none of it.
      await user.click(within(dialog).getByTestId('node-row-action-cancel'));
      await user.click(screen.getByTestId(`node-row-unpublished-${OFFLINE_NODE_ID}`));
      const unpublish: HTMLElement = await screen.findByTestId('node-row-action-dialog');
      expect(within(unpublish).queryByTestId('node-row-action-member-view')).toBeNull();
    }, 20000);

    it(`TestNODE01_NodeListPublishWarnsWhenNoMemberCouldChooseTheExit_${locale}`, async () => {
      // Singapore 3 has no member group; here it has no name or region either.
      setMockNodeOverride(OFFLINE_NODE_ID, { name: null, region: null });
      const capture = capturePublications();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/nodes');
        await user.click(
          await screen.findByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
        );
        const dialog: HTMLElement = await screen.findByTestId('node-row-action-dialog');
        const view: HTMLElement = within(dialog).getByTestId(
          'node-row-action-member-view',
        );
        expect(
          within(view).getByTestId('node-row-action-member-view-name').textContent,
        ).toBe(dict['admin.nodes.noName']);
        expect(
          within(view).getByTestId('node-row-action-member-view-region').textContent,
        ).toBe(dict['admin.nodes.noRegion']);
        expect(
          within(view).getByTestId('node-row-action-member-view-groups').textContent,
        ).toBe(dict['common.none']);
        expect(
          within(view).getByTestId('node-row-action-member-view-no-group').textContent,
        ).toBe(dict['admin.exitPreview.noGroupOnNode']);
        expect(
          within(view).getByTestId('node-row-action-member-view-unnamed').textContent,
        ).toBe(dict['admin.exitPreview.unnamedOnNodePage']);
        await assertAccessible(container);

        // The warnings inform; the admin can still publish.
        await user.type(
          within(dialog).getByLabelText(dict['admin.nodeDetail.pubActions.reason']),
          'Testing the new box first',
        );
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        expect(capture.bodies[0]).toEqual({
          publication_intent: 'published',
          reason: 'Testing the new box first',
        });
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE01_NodePageSaysWhatMembersWillSeeOfTheTickedGroups_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const view: HTMLElement = await screen.findByTestId(
        'node-publication-member-view',
        undefined,
        { timeout: 10000 },
      );
      expect(
        within(view).getByTestId('node-publication-member-view-name').textContent,
      ).toBe('Tokyo 1');
      expect(
        within(view).getByTestId('node-publication-member-view-region').textContent,
      ).toBe('jp-tokyo');
      await waitFor(() =>
        expect(
          within(view).getByTestId('node-publication-member-view-groups').textContent,
        ).toBe(PRIMARY_GROUP),
      );
      expect(
        within(view).queryByTestId('node-publication-member-view-no-group'),
      ).toBeNull();

      // Unticking the node's only group would leave no member able to use it.
      await user.click(screen.getByTestId('pub-group-checkbox-standard-exits'));
      expect(
        within(view).getByTestId('node-publication-member-view-groups').textContent,
      ).toBe(dict['common.none']);
      expect(
        within(view).getByTestId('node-publication-member-view-no-group').textContent,
      ).toBe(dict['admin.exitPreview.noGroupTicked']);
      await assertAccessible(container);

      // Ticking another group names it, and the warning goes.
      await user.click(screen.getByTestId('pub-group-checkbox-default-members'));
      expect(
        within(view).getByTestId('node-publication-member-view-groups').textContent,
      ).toBe(SECONDARY_GROUP);
      expect(
        within(view).queryByTestId('node-publication-member-view-no-group'),
      ).toBeNull();
    }, 20000);

    it(`TestNODE01_NodePageSaysWhereToNameAnUnnamedNode_${locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, { name: null });
      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      const view: HTMLElement = await screen.findByTestId(
        'node-publication-member-view',
        undefined,
        { timeout: 10000 },
      );
      expect(
        within(view).getByTestId('node-publication-member-view-name').textContent,
      ).toBe(dict['admin.nodes.noName']);
      expect(
        within(view).getByTestId('node-publication-member-view-region').textContent,
      ).toBe('jp-tokyo');
      expect(
        within(view).getByTestId('node-publication-member-view-unnamed').textContent,
      ).toBe(dict['admin.exitPreview.unnamedHere']);
      // The node settings it points to are on the same page.
      expect(screen.getByTestId('edit-node-name')).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE01_RevokedNodePageShowsNoPublishPreview_${locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, {
        lifecycle_state: 'revoked',
        publication_intent: 'disabled',
      });
      renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      expect(
        await screen.findByTestId('publish-node-btn', undefined, { timeout: 10000 }),
      ).toBeDisabled();
      expect(screen.queryByTestId('node-publication-member-view')).toBeNull();
    }, 20000);
  }
});
