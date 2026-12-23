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
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  createInitialMockState,
  OFFLINE_NODE_ID,
  PRIMARY_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node list revokes a node's identity from its own row (§18.1), as the
// node page does: it asks first in the node page's own words, says what
// happens at once and how the machine rejoins, takes the operator's reason,
// and sends the version the row was read at. Once revoked, the row offers no
// more changes, only the reinstall code that brings the node back.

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

interface SentRevoke {
  nodeId: string;
  ifMatch: string | null;
  body: Record<string, unknown>;
}

function captureRevokes(): { sent: SentRevoke[]; stop: () => void } {
  const sent: SentRevoke[] = [];
  const listener = ({ request }: { request: Request }) => {
    const match = /\/api\/v1\/admin\/nodes\/([^/]+)\/revoke$/.exec(
      new URL(request.url).pathname,
    );
    if (request.method.toUpperCase() !== 'POST' || !match) return;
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

describe('node list revoke', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE03_RevokingFromTheListSaysWhatHappensAndAsksForAReason_${locale}`, async () => {
      const capture = captureRevokes();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/nodes');
        await user.click(await screen.findByTestId(`node-row-revoke-${PRIMARY_NODE_ID}`));

        const dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.nodes.rowAction.revokeTitle'], { node: 'Tokyo 1' }),
        });
        // The node page's own words: what stops at once, what waits for the
        // node, and how the machine rejoins.
        const explain = within(dialog).getByTestId('node-row-action-explain');
        expect(explain).toHaveTextContent(dict['admin.nodeDetail.revoke.explain']);
        expect(explain).toHaveTextContent(dict['admin.nodeDetail.revoke.afterward']);
        expect(within(dialog).getByTestId('node-row-action-identity')).toHaveTextContent(
          PRIMARY_NODE_ID,
        );
        const reason = within(dialog).getByLabelText(
          dict['admin.nodeDetail.revoke.reason'],
        );
        expect(reason).toHaveFocus();
        await assertAccessible(container);

        // Nothing is sent without a reason.
        const confirm = within(dialog).getByRole('button', {
          name: dict['admin.nodeDetail.revoke.confirm'],
        });
        await user.click(confirm);
        expect(
          within(dialog).getByTestId('node-row-action-reason-required'),
        ).toBeVisible();
        expect(capture.sent).toHaveLength(0);

        await user.type(reason, 'Machine returned to the provider');
        await user.click(confirm);

        await waitFor(() => expect(capture.sent).toHaveLength(1), { timeout: 10000 });
        const [sent] = capture.sent;
        expect(sent?.nodeId).toBe(PRIMARY_NODE_ID);
        expect(sent?.ifMatch).toBe(`"${initialVersion(PRIMARY_NODE_ID)}"`);
        expect(sent?.body).toEqual({ reason: 'Machine returned to the provider' });

        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('node-row-action-started-text')).toHaveTextContent(
          fill(dict['admin.nodes.rowAction.started'], { node: 'Tokyo 1' }),
        );
        expect(screen.getByTestId('operation-banner')).toBeVisible();

        // The row reads the node as revoked: no more changes, only the
        // reinstall code that brings it back.
        const reinstall = await screen.findByTestId(
          `node-row-reinstall-${PRIMARY_NODE_ID}`,
        );
        expect(reinstall).toHaveAttribute(
          'href',
          `/admin/nodes/new?reinstall=${PRIMARY_NODE_ID}`,
        );
        expect(screen.getByTestId(`node-identity-${PRIMARY_NODE_ID}`)).toHaveTextContent(
          dict['node.lifecycle.revoked'],
        );
        for (const kind of ['published', 'unpublished', 'disabled', 'revoke']) {
          expect(screen.queryByTestId(`node-row-${kind}-${PRIMARY_NODE_ID}`)).toBeNull();
        }
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE03_KeepingTheNodeSendsNothingAndReturnsFocus_${locale}`, async () => {
      const capture = captureRevokes();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        const revoke = await screen.findByTestId(`node-row-revoke-${OFFLINE_NODE_ID}`);
        await user.click(revoke);

        let dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.nodes.rowAction.revokeTitle'], { node: 'Singapore 3' }),
        });
        await user.type(
          within(dialog).getByTestId('node-row-action-reason'),
          'Wrong row',
        );
        await user.click(
          within(dialog).getByRole('button', {
            name: dict['admin.nodeDetail.revoke.cancel'],
          }),
        );
        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );
        expect(revoke).toHaveFocus();

        // Escape keeps the node too.
        await user.click(revoke);
        dialog = await screen.findByTestId('node-row-action-dialog');
        expect(within(dialog).getByTestId('node-row-action-reason')).toHaveValue('');
        fireEvent(dialog, new Event('cancel', { cancelable: true }));
        await waitFor(() =>
          expect(screen.queryByTestId('node-row-action-dialog')).toBeNull(),
        );

        expect(capture.sent).toHaveLength(0);
        expect(screen.getByTestId(`node-row-revoke-${OFFLINE_NODE_ID}`)).toBeVisible();
        expect(screen.queryByTestId(`node-row-reinstall-${OFFLINE_NODE_ID}`)).toBeNull();
      } finally {
        capture.stop();
      }
    });

    it(`TestNODE03_ARevokeAfterAChangeIsAConflictToReload_${locale}`, async () => {
      const capture = captureRevokes();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, '/admin/nodes');
        const revoke = await screen.findByTestId(`node-row-revoke-${OFFLINE_NODE_ID}`);
        // Someone else changes Singapore 3 after this list was read.
        const before = initialVersion(OFFLINE_NODE_ID);
        setMockNodeOverride(OFFLINE_NODE_ID, {
          resource_version: String(BigInt(before) + 3n),
        });

        await user.click(revoke);
        const dialog = await screen.findByTestId('node-row-action-dialog');
        await user.type(within(dialog).getByTestId('node-row-action-reason'), 'Retire');
        await user.click(within(dialog).getByTestId('node-row-action-confirm'));

        const conflict = await screen.findByTestId('conflict-dialog');
        expect(conflict).toHaveTextContent(dict['conflict.dialog.title']);
        expect(capture.sent).toHaveLength(1);
        expect(capture.sent[0]?.ifMatch).toBe(`"${before}"`);
        // Nothing was revoked: no progress, and the row still offers revoking.
        expect(screen.queryByTestId('operation-banner')).toBeNull();
        expect(screen.queryByTestId(`node-row-reinstall-${OFFLINE_NODE_ID}`)).toBeNull();
        expect(screen.getByTestId(`node-row-revoke-${OFFLINE_NODE_ID}`)).toBeVisible();
      } finally {
        capture.stop();
      }
    });
  }
});
