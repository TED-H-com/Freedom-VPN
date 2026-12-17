import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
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
  PRIMARY_NODE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node list offers a node's publication changes from its own row (§18.1):
// publish, unpublish and stop forwarding, each the intents other than the
// node's own, and none for a revoked node, which offers its reinstall code
// instead. Each asks first, says what the change does, takes the operator's
// reason, and sends the version the row was read at, so a change someone made
// since then is a conflict to reload, never overwritten. The node's member
// groups are left as they are. Revoking from a row has its own tests.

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

interface SentPublication {
  nodeId: string;
  ifMatch: string | null;
  body: Record<string, unknown>;
}

function capturePublications(): { sent: SentPublication[]; stop: () => void } {
  const sent: SentPublication[] = [];
  const listener = ({ request }: { request: Request }) => {
    const match = /\/api\/v1\/admin\/nodes\/([^/]+)\/publication$/.exec(
      new URL(request.url).pathname,
    );
    if (request.method.toUpperCase() !== 'PUT' || !match) return;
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

describe('node list publication changes', () => {
  for (const [locale, dict] of LOCALES) {
    const rowButtonName = (button: keyof typeof en, node: string): string =>
      fill(dict['admin.nodes.rowAction.forNode'], { action: dict[button], node });

    it(`TestNODE03_EachRowOffersOnlyThePublicationChangesThatFit_${locale}`, async () => {
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
        lifecycle_state: 'revoked',
        publication_intent: 'disabled',
      });
      const { container } = renderAdmin(locale, '/admin/nodes');
      await screen.findByTestId(`node-row-${PRIMARY_NODE_ID}`);

      // Tokyo 1 is published: it can be unpublished or stop forwarding.
      expect(
        screen.getByRole('button', {
          name: rowButtonName('admin.nodeDetail.pubActions.unpublishBtn', 'Tokyo 1'),
        }),
      ).toHaveTextContent(dict['admin.nodeDetail.pubActions.unpublishBtn']);
      expect(
        screen.getByTestId(`node-row-disabled-${PRIMARY_NODE_ID}`),
      ).toHaveAccessibleName(
        rowButtonName('admin.nodeDetail.pubActions.disableBtn', 'Tokyo 1'),
      );
      expect(screen.queryByTestId(`node-row-published-${PRIMARY_NODE_ID}`)).toBeNull();
      // Any node still enrolled can also be revoked; only a revoked one is
      // reinstalled.
      expect(
        screen.getByTestId(`node-row-revoke-${PRIMARY_NODE_ID}`),
      ).toHaveAccessibleName(rowButtonName('admin.nodes.rowAction.revokeBtn', 'Tokyo 1'));
      expect(screen.queryByTestId(`node-row-reinstall-${PRIMARY_NODE_ID}`)).toBeNull();

      // Singapore 3 has stopped forwarding: it can be published or unpublished.
      expect(
        screen.getByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
      ).toHaveAccessibleName(
        rowButtonName('admin.nodeDetail.pubActions.publishBtn', 'Singapore 3'),
      );
      expect(screen.getByTestId(`node-row-unpublished-${OFFLINE_NODE_ID}`)).toBeVisible();
      expect(screen.queryByTestId(`node-row-disabled-${OFFLINE_NODE_ID}`)).toBeNull();
      expect(screen.getByTestId(`node-row-revoke-${OFFLINE_NODE_ID}`)).toBeVisible();

      // A revoked node offers none; it comes back only through a reinstall,
      // which its row opens.
      const revokedRow = screen.getByTestId(`node-row-${SAFETY_FAILED_NODE_ID}`);
      for (const kind of ['published', 'unpublished', 'disabled', 'revoke']) {
        expect(
          within(revokedRow).queryByTestId(`node-row-${kind}-${SAFETY_FAILED_NODE_ID}`),
        ).toBeNull();
      }
      const reinstall = within(revokedRow).getByTestId(
        `node-row-reinstall-${SAFETY_FAILED_NODE_ID}`,
      );
      expect(reinstall).toHaveAccessibleName(
        rowButtonName('admin.nodeDetail.reinstall.link', 'Taipei 2'),
      );
      expect(reinstall).toHaveTextContent(dict['admin.nodeDetail.reinstall.link']);
      expect(reinstall).toHaveAttribute(
        'href',
        `/admin/nodes/new?reinstall=${SAFETY_FAILED_NODE_ID}`,
      );
      await assertAccessible(container);
    });

    it(`TestNODE03_PublishingFromTheListAsksForAReasonAndKeepsTheGroups_${locale}`, async () => {
      const capture = capturePublications();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/nodes');
        const publish = await screen.findByTestId(
          `node-row-published-${OFFLINE_NODE_ID}`,
        );
        await user.click(publish);

        const dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.nodes.rowAction.publishTitle'], { node: 'Singapore 3' }),
        });
        expect(within(dialog).getByTestId('node-row-action-explain')).toHaveTextContent(
          dict['admin.nodes.rowAction.publishExplain'],
        );
        expect(within(dialog).getByTestId('node-row-action-identity')).toHaveTextContent(
          OFFLINE_NODE_ID,
        );
        const reason = within(dialog).getByLabelText(
          dict['admin.nodeDetail.pubActions.reason'],
        );
        expect(reason).toHaveFocus();
        await assertAccessible(container);

        // Nothing is sent without a reason.
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));
        expect(
          within(dialog).getByTestId('node-row-action-reason-required'),
        ).toBeVisible();
        expect(capture.sent).toHaveLength(0);

        await user.type(reason, 'Back in service after the move');
        await user.click(
          within(dialog).getByRole('button', {
            name: dict['admin.nodeDetail.pubActions.publishBtn'],
          }),
        );

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        const [sent] = capture.sent;
        expect(sent?.nodeId).toBe(OFFLINE_NODE_ID);
        expect(sent?.ifMatch).toBe(`"${initialVersion(OFFLINE_NODE_ID)}"`);
        // No group list, so the node's member groups stay as they are.
        expect(sent?.body).toEqual({
          publication_intent: 'published',
          reason: 'Back in service after the move',
        });

        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('node-row-action-started-text')).toHaveTextContent(
          fill(dict['admin.nodes.rowAction.started'], { node: 'Singapore 3' }),
        );
        expect(screen.getByTestId('operation-banner')).toBeVisible();
        // The row reads the new intent, and offers the changes from it.
        await waitFor(() =>
          expect(
            screen.getByTestId(`node-publication-desired-${OFFLINE_NODE_ID}`),
          ).toHaveTextContent(dict['node.publicationIntent.published']),
        );
        expect(screen.queryByTestId(`node-row-published-${OFFLINE_NODE_ID}`)).toBeNull();
        expect(screen.getByTestId(`node-row-disabled-${OFFLINE_NODE_ID}`)).toBeVisible();
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE03_StoppingForwardingSaysWhatWaitsAndCanBeCancelled_${locale}`, async () => {
      const capture = capturePublications();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        const stop = await screen.findByTestId(`node-row-disabled-${PRIMARY_NODE_ID}`);
        await user.click(stop);

        let dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.nodes.rowAction.disableTitle'], { node: 'Tokyo 1' }),
        });
        expect(within(dialog).getByTestId('node-row-action-explain')).toHaveTextContent(
          dict['admin.nodes.rowAction.disableExplain'],
        );
        await user.type(within(dialog).getByTestId('node-row-action-reason'), 'Typo');
        await user.click(
          within(dialog).getByRole('button', {
            name: dict['admin.nodes.rowAction.cancel'],
          }),
        );
        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );
        expect(stop).toHaveFocus();
        expect(capture.sent).toHaveLength(0);

        // Opening it again starts with an empty reason; Escape closes it too.
        await user.click(stop);
        dialog = await screen.findByTestId('node-row-action-dialog');
        expect(within(dialog).getByTestId('node-row-action-reason')).toHaveValue('');
        fireEvent(dialog, new Event('cancel', { cancelable: true }));
        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );
        expect(capture.sent).toHaveLength(0);

        await user.click(stop);
        dialog = await screen.findByTestId('node-row-action-dialog');
        await user.type(
          within(dialog).getByTestId('node-row-action-reason'),
          'Provider maintenance tonight',
        );
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          publication_intent: 'disabled',
          reason: 'Provider maintenance tonight',
        });
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE03_AChangeMadeSinceTheListWasReadIsAConflictToReload_${locale}`, async () => {
      const capture = capturePublications();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        const unpublish = await screen.findByTestId(
          `node-row-unpublished-${PRIMARY_NODE_ID}`,
        );
        // Someone else changes Tokyo 1 after this list was read.
        const before = initialVersion(PRIMARY_NODE_ID);
        const changed = String(BigInt(before) + 5n);
        setMockNodeOverride(PRIMARY_NODE_ID, {
          resource_version: changed,
          region: 'jp-osaka',
        });

        await user.click(unpublish);
        let dialog = await screen.findByTestId('node-row-action-dialog');
        await user.type(within(dialog).getByTestId('node-row-action-reason'), 'Rotate');
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));

        const conflict = await screen.findByTestId('conflict-dialog');
        expect(conflict).toHaveTextContent(dict['conflict.dialog.title']);
        expect(screen.queryByTestId('node-row-action-dialog')).toBeNull();
        expect(capture.sent).toHaveLength(1);
        expect(capture.sent[0]?.ifMatch).toBe(`"${before}"`);
        expect(screen.queryByTestId('operation-banner')).toBeNull();

        // Reloading reads the list again; the next try sends the new version.
        await user.click(within(conflict).getByTestId('conflict-reload-btn'));
        await waitFor(() => expect(screen.queryByTestId('conflict-dialog')).toBeNull());
        await waitFor(() =>
          expect(screen.getByTestId(`node-region-${PRIMARY_NODE_ID}`)).toHaveTextContent(
            'jp-osaka',
          ),
        );
        await user.click(screen.getByTestId(`node-row-unpublished-${PRIMARY_NODE_ID}`));
        dialog = await screen.findByTestId('node-row-action-dialog');
        await user.type(within(dialog).getByTestId('node-row-action-reason'), 'Rotate');
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));
        await waitFor(() => expect(capture.sent).toHaveLength(2));
        expect(capture.sent[1]?.ifMatch).toBe(`"${changed}"`);
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE03_ARefusedChangeShowsInsideTheDialog_${locale}`, async () => {
      server.use(
        http.put(`/api/v1/admin/nodes/${OFFLINE_NODE_ID}/publication`, () =>
          HttpResponse.json(
            {
              error: {
                code: 'NODE_NOT_SERVICEABLE',
                message: 'Node is not serviceable.',
                request_id: '7c0e5a52-3f7d-4a5e-9b8c-2d1f0e6a4b31',
                retryable: false,
                details: {},
              },
            },
            { status: 422 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderAdmin(locale, '/admin/nodes');
      await user.click(
        await screen.findByTestId(`node-row-published-${OFFLINE_NODE_ID}`),
      );
      const dialog = await screen.findByTestId('node-row-action-dialog');
      await user.type(within(dialog).getByTestId('node-row-action-reason'), 'Try it');
      await user.click(within(dialog).getByTestId('node-row-action-confirm'));

      const alert = await within(dialog).findByTestId('node-row-action-error');
      expect(
        within(alert).getByTestId('node-row-action-error-message'),
      ).toHaveTextContent(getUserErrorMessage('NODE_NOT_SERVICEABLE', locale));
      // The dialog stays open with the reason, so the operator can fix and retry.
      expect(screen.getByTestId('node-row-action-dialog')).toBeVisible();
      expect(within(dialog).getByTestId('node-row-action-reason')).toHaveValue('Try it');
      expect(screen.queryByTestId('operation-banner')).toBeNull();
    });
  }
});
