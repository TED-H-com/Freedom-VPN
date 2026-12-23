import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockMemberGrants, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';
import type { EntitlementGrant } from '../../api/types';

// An admin can withdraw a manual access grant that is in effect or starts
// later. Each grant says in words whether it is in effect, starts later, has
// ended or was withdrawn, and withdrawing one asks for the operator's reason.

const ACTIVE_ID = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c01';
const UPCOMING_ID = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c02';
const ENDED_ID = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c03';
const WITHDRAWN_ID = '1f0c7a52-4b1e-4c33-9d0a-6a2f3e9b1c04';
const ACTIVE_UNTIL = '2099-01-01T00:00:00Z';
const WITHDRAWN_AT = '2026-11-02T08:30:00Z';

function grant(
  grantId: string,
  source: EntitlementGrant['source'],
  validFrom: string,
  validUntil: string,
  revokedAt: string | null = null,
): EntitlementGrant {
  return {
    grant_id: grantId,
    member_id: PRIMARY_MEMBER_ID,
    source,
    valid_from: validFrom,
    valid_until: validUntil,
    reason: `Grant ${grantId.slice(-2)}`,
    plan_revision_id: null,
    created_by: '6a7d5389-5347-41a4-9cd7-768e07072254',
    created_at: '2026-10-01T00:00:00Z',
    revoked_at: revokedAt,
  };
}

function seedFourGrants(): void {
  setMockMemberGrants([
    grant(ACTIVE_ID, 'admin_grant', '2026-01-01T00:00:00Z', ACTIVE_UNTIL),
    grant(UPCOMING_ID, 'compensation', '2098-01-01T00:00:00Z', '2098-06-01T00:00:00Z'),
    grant(ENDED_ID, 'trial', '2026-01-01T00:00:00Z', '2026-02-01T00:00:00Z'),
    grant(
      WITHDRAWN_ID,
      'migration',
      '2026-01-01T00:00:00Z',
      '2099-01-01T00:00:00Z',
      WITHDRAWN_AT,
    ),
  ]);
}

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

function captureWithdrawals(): { bodies: unknown[]; paths: string[]; stop: () => void } {
  const bodies: unknown[] = [];
  const paths: string[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method.toUpperCase() === 'POST' && url.pathname.endsWith('/revoke')) {
      paths.push(url.pathname);
      void request
        .clone()
        .json()
        .then((b: unknown) => bodies.push(b));
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies,
    paths,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const MEMBER_PATH = `/admin/members/${PRIMARY_MEMBER_ID}`;

describe('admin withdraws a member access grant', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestMEM03_OnlyCurrentAndLaterGrantsCanBeWithdrawn_${locale}`, async () => {
      seedFourGrants();
      const { container } = renderAdmin(locale, MEMBER_PATH);
      const active = await screen.findByTestId(`admin-grant-standing-${ACTIVE_ID}`);
      expect(active).toHaveAttribute('data-standing', 'active');
      expect(active).toHaveTextContent(dict['admin.memberDetail.grants.standing.active']);

      const upcoming = screen.getByTestId(`admin-grant-standing-${UPCOMING_ID}`);
      expect(upcoming).toHaveAttribute('data-standing', 'upcoming');
      expect(upcoming).toHaveTextContent(
        dict['admin.memberDetail.grants.standing.upcoming'],
      );

      const ended = screen.getByTestId(`admin-grant-standing-${ENDED_ID}`);
      expect(ended).toHaveAttribute('data-standing', 'ended');
      expect(ended).toHaveTextContent(dict['admin.memberDetail.grants.standing.ended']);

      const withdrawn = screen.getByTestId(`admin-grant-standing-${WITHDRAWN_ID}`);
      expect(withdrawn).toHaveAttribute('data-standing', 'withdrawn');
      expect(withdrawn).toHaveTextContent(
        dict['admin.memberDetail.grants.standing.withdrawn'],
      );
      expect(withdrawn.textContent).toContain(
        dict['admin.memberDetail.grants.withdrawnAt'].replace(
          '{time}',
          formatLocaleWithUtc(WITHDRAWN_AT, locale),
        ),
      );

      expect(screen.getByTestId(`admin-grant-withdraw-${ACTIVE_ID}`)).toHaveTextContent(
        dict['admin.memberDetail.grants.withdrawBtn'],
      );
      expect(
        screen.getByTestId(`admin-grant-withdraw-${UPCOMING_ID}`),
      ).toBeInTheDocument();
      expect(screen.queryByTestId(`admin-grant-withdraw-${ENDED_ID}`)).toBeNull();
      expect(screen.queryByTestId(`admin-grant-withdraw-${WITHDRAWN_ID}`)).toBeNull();
      expect(screen.queryByTestId('grant-withdraw-panel')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM03_WithdrawAsksForAReasonFirst_${locale}`, async () => {
      seedFourGrants();
      const capture = captureWithdrawals();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, MEMBER_PATH);
        await user.click(await screen.findByTestId(`admin-grant-withdraw-${ACTIVE_ID}`));
        const panel = await screen.findByTestId('grant-withdraw-panel');
        expect(
          within(panel).getByText(dict['admin.memberDetail.grants.withdrawTitle']),
        ).toBeInTheDocument();
        const explain = within(panel).getByTestId('grant-withdraw-explain');
        expect(explain).toHaveTextContent(
          dict['admin.memberDetail.grants.source.adminGrant'],
        );
        expect(explain.textContent).toContain(formatLocaleWithUtc(ACTIVE_UNTIL, locale));

        await user.click(within(panel).getByTestId('grant-withdraw-confirm'));
        expect(
          await screen.findByTestId('grant-withdraw-reason-required'),
        ).toBeInTheDocument();
        expect(screen.getByTestId('grant-withdraw-reason')).toHaveAttribute(
          'aria-invalid',
          'true',
        );
        expect(capture.paths).toHaveLength(0);
        await assertAccessible(container);

        await user.click(within(panel).getByTestId('grant-withdraw-cancel'));
        expect(screen.queryByTestId('grant-withdraw-panel')).toBeNull();
        expect(capture.paths).toHaveLength(0);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_WithdrawSendsTheReasonAndTheGrantEnds_${locale}`, async () => {
      seedFourGrants();
      const capture = captureWithdrawals();
      try {
        const user = userEvent.setup();
        renderAdmin(locale, MEMBER_PATH);
        await user.click(
          await screen.findByTestId(`admin-grant-withdraw-${UPCOMING_ID}`),
        );
        await user.type(
          await screen.findByTestId('grant-withdraw-reason'),
          'Compensation given twice',
        );
        await user.click(screen.getByTestId('grant-withdraw-confirm'));

        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        await waitFor(() =>
          expect(
            screen.getByTestId(`admin-grant-standing-${UPCOMING_ID}`),
          ).toHaveAttribute('data-standing', 'withdrawn'),
        );
        expect(screen.queryByTestId(`admin-grant-withdraw-${UPCOMING_ID}`)).toBeNull();
        expect(screen.queryByTestId('grant-withdraw-panel')).toBeNull();
        expect(capture.paths).toEqual([
          `/api/v1/admin/members/${PRIMARY_MEMBER_ID}/grants/${UPCOMING_ID}/revoke`,
        ]);
        await waitFor(() =>
          expect(capture.bodies).toEqual([{ reason: 'Compensation given twice' }]),
        );
        // The grant that stays in effect is untouched.
        expect(screen.getByTestId(`admin-grant-standing-${ACTIVE_ID}`)).toHaveAttribute(
          'data-standing',
          'active',
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_ARefusedWithdrawalSaysWhy_${locale}`, async () => {
      seedFourGrants();
      server.use(
        http.post('/api/v1/admin/members/:memberId/grants/:grantId/revoke', () =>
          HttpResponse.json(
            {
              error: {
                code: 'STATE_CONFLICT',
                message: 'The grant is already withdrawn or has ended.',
                retryable: false,
                details: {},
                request_id: '0b6f2d1e-6c4a-4c3b-9a55-2f1d7e8c9a10',
              },
            },
            { status: 409 },
          ),
        ),
      );
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, MEMBER_PATH);
      await user.click(await screen.findByTestId(`admin-grant-withdraw-${ACTIVE_ID}`));
      await user.type(await screen.findByTestId('grant-withdraw-reason'), 'Ended early');
      await user.click(screen.getByTestId('grant-withdraw-confirm'));
      expect(await screen.findByTestId('grant-withdraw-error')).toBeInTheDocument();
      expect(screen.queryByTestId('operation-banner')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM03_AMemberWithoutGrantsSaysSo_${locale}`, async () => {
      setMockMemberGrants([]);
      const { container } = renderAdmin(locale, MEMBER_PATH);
      expect(await screen.findByTestId('admin-grants-none')).toHaveTextContent(
        dict['admin.memberDetail.grants.none'],
      );
      expect(screen.queryByTestId(/^admin-grant-row-/)).toBeNull();
      await assertAccessible(container);
    }, 20000);
  }
});
