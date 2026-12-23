import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Publishing, unpublishing and stopping forwarding each send the operator's
// own reason, which control keeps in the audit log. Nothing is sent until a
// reason is typed, and the reason is cleared once control accepts the change.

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

const PUBLICATION_API_PATH = `/api/v1/admin/nodes/${PRIMARY_NODE_ID}/publication`;

function capturePublication(): {
  bodies: unknown[];
  count: () => number;
  stop: () => void;
} {
  const bodies: unknown[] = [];
  let sent = 0;
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method.toUpperCase() === 'PUT' && url.pathname === PUBLICATION_API_PATH) {
      sent += 1;
      void request
        .clone()
        .json()
        .then((b: unknown) => bodies.push(b));
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies,
    count: () => sent,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const NODE_PATH = `/admin/nodes/${PRIMARY_NODE_ID}`;

describe('node publication sends the operator reason', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE03_PublicationAsksForAReasonFirst_${locale}`, async () => {
      const capture = capturePublication();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, NODE_PATH);
        const reasonInput = await screen.findByTestId('node-publication-reason');
        expect(reasonInput).toHaveValue('');
        expect(screen.getByLabelText(dict['admin.nodeDetail.pubActions.reason'])).toBe(
          reasonInput,
        );

        for (const button of [
          'publish-node-btn',
          'unpublish-node-btn',
          'disable-node-btn',
        ]) {
          await user.click(screen.getByTestId(button));
          expect(
            await screen.findByTestId('node-publication-reason-required'),
          ).toBeInTheDocument();
        }
        // Spaces alone are no reason either.
        await user.type(reasonInput, '   ');
        await user.click(screen.getByTestId('publish-node-btn'));
        expect(screen.getByTestId('node-publication-reason')).toHaveAttribute(
          'aria-invalid',
          'true',
        );
        expect(capture.count()).toBe(0);
        expect(screen.queryByTestId('operation-banner')).toBeNull();
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestNODE03_UnpublishSendsTheOperatorsReason_${locale}`, async () => {
      const capture = capturePublication();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, NODE_PATH);
        await user.type(
          await screen.findByTestId('node-publication-reason'),
          '  Moving members to the new exit  ',
        );
        await user.click(screen.getByTestId('unpublish-node-btn'));

        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        await waitFor(() =>
          expect(screen.getByTestId('desired-publication')).toHaveTextContent(
            dict['node.publicationIntent.unpublished'],
          ),
        );
        expect(screen.getByTestId('node-publication-reason')).toHaveValue('');
        expect(screen.queryByTestId('node-publication-reason-required')).toBeNull();
        expect(capture.count()).toBe(1);
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        expect(capture.bodies[0]).toEqual(
          expect.objectContaining({
            publication_intent: 'unpublished',
            reason: 'Moving members to the new exit',
          }),
        );
      } finally {
        capture.stop();
      }
    }, 20000);
  }
});
