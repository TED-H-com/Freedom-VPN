import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Every admin action that the server records with a reason starts with an
// empty reason. Nothing is sent until the operator writes their own.

function renderAt(path: string, locale: Locale) {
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

interface Sent {
  method: string;
  path: string;
  body: Record<string, unknown>;
}

function captureWrites(): { sent: Sent[]; stop: () => void } {
  const sent: Sent[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    const method = request.method.toUpperCase();
    if (method === 'GET' || !path.startsWith('/api/v1/admin/')) {
      return;
    }
    void request
      .clone()
      .json()
      .then((body) => sent.push({ method, path, body: body as Sent['body'] }))
      .catch(() => sent.push({ method, path, body: {} }));
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

async function typeInto(
  user: ReturnType<typeof userEvent.setup>,
  el: HTMLElement,
  text: string,
) {
  await user.clear(el);
  await user.click(el);
  await user.paste(text);
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

afterEach(() => {
  cleanup();
});

const REQUIRED = [
  ['en', 'Reason: Required'],
  ['zh-TW', '原因：必須填寫'],
] as const;

describe("Admin actions wait for the operator's own reason", () => {
  for (const [locale, line] of REQUIRED) {
    it(`TestAT04_SuspendResumeAndGrantWaitForTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureWrites();
      const { container } = renderAt(`/admin/members/${PRIMARY_MEMBER_ID}`, locale);
      try {
        await screen.findByTestId('admin-member-detail-page');
        await screen.findByTestId('suspend-member-btn');
        expect(screen.getByTestId('suspend-reason-input')).toHaveValue('');
        expect(screen.getByTestId('grant-reason')).toHaveValue('');

        await user.click(screen.getByTestId('suspend-member-btn'));
        expect(screen.getByTestId('suspend-reason-required')).toHaveTextContent(line);
        expect(screen.getByTestId('suspend-reason-input')).toHaveAttribute(
          'aria-invalid',
          'true',
        );
        // A member who is not suspended is offered no resume.
        expect(screen.queryByTestId('resume-member-btn')).not.toBeInTheDocument();

        await typeInto(user, screen.getByTestId('grant-reason'), '   ');
        await user.click(screen.getByTestId('create-grant-btn'));
        expect(screen.getByTestId('grant-reason-required')).toHaveTextContent(line);

        await settle();
        expect(capture.sent).toHaveLength(0);

        await typeInto(
          user,
          screen.getByTestId('suspend-reason-input'),
          'Card dispute under review',
        );
        await user.click(screen.getByTestId('suspend-member-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]).toMatchObject({
          method: 'PATCH',
          path: `/api/v1/admin/members/${PRIMARY_MEMBER_ID}`,
          body: { admin_suspended: true, suspension_reason: 'Card dispute under review' },
        });
        expect(screen.queryByTestId('suspend-reason-required')).not.toBeInTheDocument();

        // The suspension reason is not reused: the resume waits for its own.
        await screen.findByTestId('resume-member-btn');
        expect(screen.queryByTestId('suspend-member-btn')).not.toBeInTheDocument();
        expect(screen.getByTestId('suspend-reason-input')).toHaveValue('');
        await user.click(screen.getByTestId('resume-member-btn'));
        expect(screen.getByTestId('suspend-reason-required')).toHaveTextContent(line);
        await settle();
        expect(capture.sent).toHaveLength(1);
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestPolicy_ActivationWaitsForTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureWrites();
      const { container } = renderAt('/admin/policies/dns', locale);
      try {
        await screen.findByTestId('policy-revisions-activation-card');
        const prepare = await waitFor(() => {
          const button = container.querySelector<HTMLButtonElement>(
            '[data-testid^="prepare-activate-"]',
          );
          if (!button) {
            throw new Error('no revision to activate');
          }
          return button;
        });
        await user.click(prepare);
        await screen.findByTestId('policy-activate-confirm-modal');
        expect(screen.getByTestId('policy-activate-reason-input')).toHaveValue('');
        expect(screen.getByTestId('policy-activate-confirm-btn')).toBeEnabled();

        await user.click(screen.getByTestId('policy-activate-confirm-btn'));
        expect(screen.getByTestId('policy-activate-reason-required')).toHaveTextContent(
          line,
        );
        await settle();
        expect(capture.sent).toHaveLength(0);

        await typeInto(
          user,
          screen.getByTestId('policy-activate-reason-input'),
          'Rolled back after the diff review',
        );
        await user.click(screen.getByTestId('policy-activate-confirm-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.method).toBe('POST');
        expect(capture.sent[0]?.path).toMatch(
          /^\/api\/v1\/admin\/policies\/[^/]+\/activate$/,
        );
        expect(capture.sent[0]?.body.reason).toBe('Rolled back after the diff review');
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 15000);
  }
});
