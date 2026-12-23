import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Revoking a node identity and retiring a node cannot be undone, so each
// button opens a panel that says what will happen before anything is sent.
// A revoke sends the operator's own reason for the audit log; a retire has no
// body in the contract, so it only asks to confirm. Revoking explains how
// the machine joins again and that its history is kept, and promises no
// instant stop: control acts at once, but the node confirms only when it
// next reports.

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

const NODE_API_PATH = `/api/v1/admin/nodes/${PRIMARY_NODE_ID}`;

function captureEndCommands(): {
  sent: Array<{ method: string; path: string }>;
  bodies: unknown[];
  stop: () => void;
} {
  const sent: Array<{ method: string; path: string }> = [];
  const bodies: unknown[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    const method = request.method.toUpperCase();
    if (
      (method === 'POST' && url.pathname === `${NODE_API_PATH}/revoke`) ||
      (method === 'DELETE' && url.pathname === NODE_API_PATH)
    ) {
      sent.push({ method, path: url.pathname });
      if (method === 'POST') {
        void request
          .clone()
          .json()
          .then((b: unknown) => bodies.push(b));
      }
    }
  };
  server.events.on('request:start', listener);
  return {
    sent,
    bodies,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const NODE_PATH = `/admin/nodes/${PRIMARY_NODE_ID}`;

describe('admin revokes or retires a node', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE03_RevokeAsksForAReasonFirst_${locale}`, async () => {
      const capture = captureEndCommands();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, NODE_PATH);
        const revokeBtn = await screen.findByTestId('revoke-node-identity-btn');
        expect(revokeBtn).toHaveAttribute('aria-expanded', 'false');
        expect(screen.getByTestId('node-revoke-distinct-note')).toHaveTextContent(
          dict['admin.nodeDetail.pubActions.revokeDistinctNote'],
        );
        await user.click(revokeBtn);
        expect(revokeBtn).toHaveAttribute('aria-expanded', 'true');

        const panel = await screen.findByTestId('node-revoke-panel');
        expect(
          within(panel).getByText(dict['admin.nodeDetail.revoke.title']),
        ).toBeInTheDocument();
        expect(within(panel).getByTestId('node-revoke-explain')).toHaveTextContent(
          dict['admin.nodeDetail.revoke.explain'],
        );
        expect(within(panel).getByTestId('node-revoke-afterward')).toHaveTextContent(
          dict['admin.nodeDetail.revoke.afterward'],
        );
        expect(within(panel).getByTestId('node-revoke-reason')).toHaveValue('');

        // A reason of spaces only is no reason.
        await user.type(within(panel).getByTestId('node-revoke-reason'), '   ');
        await user.click(within(panel).getByTestId('node-revoke-confirm'));
        expect(
          await screen.findByTestId('node-revoke-reason-required'),
        ).toBeInTheDocument();
        expect(screen.getByTestId('node-revoke-reason')).toHaveAttribute(
          'aria-invalid',
          'true',
        );
        expect(capture.sent).toHaveLength(0);
        await assertAccessible(container);

        await user.click(within(panel).getByTestId('node-revoke-cancel'));
        expect(screen.queryByTestId('node-revoke-panel')).toBeNull();
        expect(revokeBtn).not.toBeDisabled();
        expect(capture.sent).toHaveLength(0);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE03_RevokeSendsTheOperatorsReason_${locale}`, async () => {
      const capture = captureEndCommands();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, NODE_PATH);
        await user.click(await screen.findByTestId('revoke-node-identity-btn'));
        await user.type(
          await screen.findByTestId('node-revoke-reason'),
          '  Host decommissioned by the provider  ',
        );
        await user.click(screen.getByTestId('node-revoke-confirm'));

        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        await waitFor(() =>
          expect(screen.getByTestId('node-detail-summary-badge')).toHaveTextContent(
            dict['node.summary.revoked_not_serving'],
          ),
        );
        expect(screen.queryByTestId('node-revoke-panel')).toBeNull();
        expect(screen.getByTestId('revoke-node-identity-btn')).toBeDisabled();
        expect(capture.sent).toEqual([
          { method: 'POST', path: `${NODE_API_PATH}/revoke` },
        ]);
        await waitFor(() =>
          expect(capture.bodies).toEqual([
            { reason: 'Host decommissioned by the provider' },
          ]),
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE03_ARefusedRevokeKeepsThePanelAndSaysWhy_${locale}`, async () => {
      server.use(
        http.post('/api/v1/admin/nodes/:nodeId/revoke', () =>
          HttpResponse.json(
            {
              error: {
                code: 'STATE_CONFLICT',
                message: 'The node is already revoked.',
                retryable: false,
                details: {},
                request_id: '5d0b8f3a-2c61-4e9d-8a17-3f6e0c9b2d41',
              },
            },
            { status: 409 },
          ),
        ),
      );
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, NODE_PATH);
      await user.click(await screen.findByTestId('revoke-node-identity-btn'));
      await user.type(await screen.findByTestId('node-revoke-reason'), 'Key exposed');
      await user.click(screen.getByTestId('node-revoke-confirm'));
      expect(await screen.findByTestId('node-action-error')).toBeInTheDocument();
      expect(screen.getByTestId('node-revoke-panel')).toBeInTheDocument();
      expect(screen.getByTestId('node-revoke-reason')).toHaveValue('Key exposed');
      expect(screen.queryByTestId('operation-banner')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE03_ARevokeWithNoAnswerKeepsItsKeyUntilTheReasonChanges_${locale}`, async () => {
      const keys: string[] = [];
      server.use(
        http.post('/api/v1/admin/nodes/:nodeId/revoke', ({ request }) => {
          keys.push(request.headers.get('Idempotency-Key') ?? '');
          if (keys.length <= 2) {
            return HttpResponse.error();
          }
          return undefined;
        }),
      );
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, NODE_PATH);
      await user.click(await screen.findByTestId('revoke-node-identity-btn'));
      const reason = await screen.findByTestId('node-revoke-reason');
      await user.type(reason, 'Key exposed');
      await user.click(screen.getByTestId('node-revoke-confirm'));
      expect(await screen.findByTestId('node-action-error')).toHaveTextContent(
        dict['api.error.unreachable'],
      );
      expect(screen.getByTestId('node-revoke-panel')).toBeInTheDocument();

      // The same reason again replays the same request.
      await user.click(screen.getByTestId('node-revoke-confirm'));
      await waitFor(() => expect(keys).toHaveLength(2));
      expect(keys[0]).not.toBe('');
      expect(keys[1]).toBe(keys[0]);

      // A new reason is a new request, so the server does not refuse it as a
      // different body under the same key.
      await user.clear(screen.getByTestId('node-revoke-reason'));
      await user.type(
        screen.getByTestId('node-revoke-reason'),
        'Key found in a public log',
      );
      await user.click(screen.getByTestId('node-revoke-confirm'));
      expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
      expect(keys).toHaveLength(3);
      expect(keys[2]).not.toBe('');
      expect(keys[2]).not.toBe(keys[0]);
      expect(screen.queryByTestId('node-revoke-panel')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE03_RetireAsksBeforeRetiring_${locale}`, async () => {
      const capture = captureEndCommands();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, NODE_PATH);
        await user.click(await screen.findByTestId('retire-node-btn'));
        const panel = await screen.findByTestId('node-retire-panel');
        expect(
          within(panel).getByText(dict['admin.nodeDetail.retire.title']),
        ).toBeInTheDocument();
        expect(within(panel).getByTestId('node-retire-explain')).toHaveTextContent(
          dict['admin.nodeDetail.retire.explain'],
        );
        expect(capture.sent).toHaveLength(0);
        await assertAccessible(container);

        // Opening the other action closes this one: only one panel at a time.
        await user.click(screen.getByTestId('revoke-node-identity-btn'));
        expect(screen.queryByTestId('node-retire-panel')).toBeNull();
        expect(await screen.findByTestId('node-revoke-panel')).toBeInTheDocument();

        await user.click(screen.getByTestId('retire-node-btn'));
        await user.click(await screen.findByTestId('node-retire-confirm'));
        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        await waitFor(() => expect(screen.getByTestId('retire-node-btn')).toBeDisabled());
        expect(screen.queryByTestId('node-retire-panel')).toBeNull();
        expect(capture.sent).toEqual([{ method: 'DELETE', path: NODE_API_PATH }]);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE03_CancellingARetireSendsNothing_${locale}`, async () => {
      const capture = captureEndCommands();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, NODE_PATH);
        await user.click(await screen.findByTestId('retire-node-btn'));
        await user.click(await screen.findByTestId('node-retire-cancel'));
        expect(screen.queryByTestId('node-retire-panel')).toBeNull();
        expect(screen.getByTestId('retire-node-btn')).not.toBeDisabled();
        expect(capture.sent).toHaveLength(0);
      } finally {
        capture.stop();
      }
    }, 20000);
  }
});
