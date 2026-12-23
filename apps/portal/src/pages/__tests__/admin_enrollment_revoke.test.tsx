import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS, PRIMARY_ENROLLMENT_ID } from '../../mocks/data';
import { apiClient } from '../../api/client';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Revoking an unused enrollment cannot be undone, so the button opens a panel
// that says what stops working and asks for the operator's reason, which
// control keeps in the audit log. Nothing is sent until a reason is typed.

function renderEnrollment(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

const REVOKE_API_PATH = `/api/v1/admin/enrollments/${PRIMARY_ENROLLMENT_ID}/revoke`;

function captureRevoke(): { bodies: unknown[]; count: () => number; stop: () => void } {
  const bodies: unknown[] = [];
  let sent = 0;
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method.toUpperCase() === 'POST' && url.pathname === REVOKE_API_PATH) {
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

describe('admin enrollment revoke', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestENR02_RevokeAsksForAReasonFirst_${locale}`, async () => {
      const capture = captureRevoke();
      try {
        const user = userEvent.setup();
        const { container } = renderEnrollment(locale);
        const button = await screen.findByTestId('revoke-enrollment-btn');
        expect(button).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByTestId('enrollment-revoked-at')).toBeNull();

        await user.click(button);
        expect(button).toHaveAttribute('aria-expanded', 'true');
        expect(screen.getByTestId('enrollment-revoke-explain')).toHaveTextContent(
          dict['admin.enrollment.revoke.explain'],
        );
        expect(screen.getByLabelText(dict['admin.enrollment.revoke.reason'])).toHaveValue(
          '',
        );

        await user.click(screen.getByTestId('enrollment-revoke-confirm'));
        expect(
          await screen.findByTestId('enrollment-revoke-reason-required'),
        ).toBeInTheDocument();
        await user.type(screen.getByTestId('enrollment-revoke-reason'), '   ');
        await user.click(screen.getByTestId('enrollment-revoke-confirm'));
        expect(screen.getByTestId('enrollment-revoke-reason')).toHaveAttribute(
          'aria-invalid',
          'true',
        );
        expect(capture.count()).toBe(0);
        await assertAccessible(container);

        await user.click(screen.getByTestId('enrollment-revoke-cancel'));
        expect(screen.queryByTestId('enrollment-revoke-panel')).toBeNull();
        expect(capture.count()).toBe(0);
        expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
          'data-state',
          'pending',
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENR02_RevokeSendsTheOperatorsReason_${locale}`, async () => {
      const capture = captureRevoke();
      try {
        const user = userEvent.setup();
        renderEnrollment(locale);
        await user.click(await screen.findByTestId('revoke-enrollment-btn'));
        await user.type(
          screen.getByTestId('enrollment-revoke-reason'),
          '  The planned host was cancelled  ',
        );
        await user.click(screen.getByTestId('enrollment-revoke-confirm'));

        await waitFor(() =>
          expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
            'data-state',
            'revoked',
          ),
        );
        expect(screen.getByTestId('enrollment-state-badge')).toHaveTextContent(
          dict['admin.enrollment.state.revoked'],
        );
        expect(screen.getByTestId('enrollment-revoked-at')).toBeInTheDocument();
        expect(screen.queryByTestId('enrollment-revoke-panel')).toBeNull();
        expect(screen.queryByTestId('revoke-enrollment-btn')).toBeNull();
        expect(capture.count()).toBe(1);
        await waitFor(() => expect(capture.bodies).toHaveLength(1));
        expect(capture.bodies[0]).toEqual({ reason: 'The planned host was cancelled' });
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENR02_RevokingFromAStalePageShowsItRevoked_${locale}`, async () => {
      const capture = captureRevoke();
      try {
        const user = userEvent.setup();
        renderEnrollment(locale);
        await user.click(await screen.findByTestId('revoke-enrollment-btn'));
        expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
          'data-state',
          'pending',
        );
        // Another operator revokes it while this page still shows it unused.
        const first = await apiClient.revokeEnrollment(
          PRIMARY_ENROLLMENT_ID,
          'Another operator cancelled the install',
        );
        expect(first.state).toBe('revoked');

        await user.type(
          screen.getByTestId('enrollment-revoke-reason'),
          'Install cancelled',
        );
        await user.click(screen.getByTestId('enrollment-revoke-confirm'));

        // Control answers with the enrollment as it already was, not a refusal.
        await waitFor(() =>
          expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
            'data-state',
            'revoked',
          ),
        );
        expect(screen.queryByTestId('enrollment-revoke-error')).toBeNull();
        expect(screen.queryByTestId('enrollment-revoke-panel')).toBeNull();
        expect(capture.count()).toBe(2);
        const again = await apiClient.getEnrollment(PRIMARY_ENROLLMENT_ID);
        expect(again.revoked_at).toBe(first.revoked_at);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENR01_MissingPlannedNameAndRegionReadAsNone_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/enrollments/:enrollmentId', () =>
          HttpResponse.json({
            ...CONTRACT_EXAMPLES_USED_BY_MOCKS.Enrollment,
            name: null,
            region: null,
          }),
        ),
      );
      renderEnrollment(locale);
      expect(await screen.findByTestId('enrollment-planned-name')).toHaveTextContent(
        dict['common.none'],
      );
      expect(screen.getByTestId('enrollment-planned-region')).toHaveTextContent(
        dict['common.none'],
      );
    });

    it(`TestENR02_ARefusedRevokeKeepsThePanelAndSaysWhy_${locale}`, async () => {
      server.use(
        http.post('/api/v1/admin/enrollments/:enrollmentId/revoke', () =>
          HttpResponse.json(
            {
              error: {
                code: 'STATE_CONFLICT',
                message:
                  'Only an unused enrollment can be revoked; revoke the node after consumption.',
                retryable: false,
                details: {},
                request_id: 'req-enrollment-revoke-refused',
              },
            },
            { status: 409 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderEnrollment(locale);
      await user.click(await screen.findByTestId('revoke-enrollment-btn'));
      await user.type(
        screen.getByTestId('enrollment-revoke-reason'),
        'Install was cancelled',
      );
      await user.click(screen.getByTestId('enrollment-revoke-confirm'));

      expect(await screen.findByTestId('enrollment-revoke-error')).toBeInTheDocument();
      expect(screen.getByTestId('enrollment-revoke-panel')).toBeInTheDocument();
      expect(screen.getByTestId('enrollment-revoke-reason')).toHaveValue(
        'Install was cancelled',
      );
      expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
        'data-state',
        'pending',
      );
    }, 20000);
  }
});
