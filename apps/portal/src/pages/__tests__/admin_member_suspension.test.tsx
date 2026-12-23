import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { apiClient, ApiError } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  createInitialMockState,
  MOCK_ADMIN_ID,
  PRIMARY_MEMBER_ID,
} from '../../mocks/data';
import {
  setMockMemberClosed,
  setMockMemberSuspension,
  setMockPersona,
} from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The member page says whether the member is suspended, since when, by whom
// and why, and offers only the step that fits: suspend or resume. A closed
// account says so, and the page offers none of the steps control refuses for
// it: settings, suspension and a new access grant.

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

const PAGE = `/admin/members/${PRIMARY_MEMBER_ID}`;
const SUSPENDED_AT = '2026-10-28T15:05:00Z';
const CLOSED_AT = '2026-11-02T09:30:00Z';
const OTHER_ADMIN_ID = '0d6f4f0e-5a3b-4c1d-9e8f-7a6b5c4d3e21';
const mock = createInitialMockState('admin');

describe("the member page shows the member's suspension and a closed account", () => {
  it('TestAT04_MockMemberStartsActiveAndNotSuspended', () => {
    expect(mock.memberDetail.member_id).toBe(PRIMARY_MEMBER_ID);
    expect(mock.memberDetail.account_status).toBe('active');
    expect(mock.memberDetail.closed_at).toBeNull();
    expect(mock.memberDetail.suspension).toEqual({
      suspended: false,
      reason: null,
      suspended_at: null,
      suspended_by: null,
    });
    expect(OTHER_ADMIN_ID).not.toBe(MOCK_ADMIN_ID);
  });

  it('TestENT01_MockRefusesAClosedAccountsChangesLikeControl', async () => {
    setMockPersona('admin');
    setMockMemberClosed(CLOSED_AT);
    const { etag } = await apiClient.getMember(PRIMARY_MEMBER_ID);
    const refusals = await Promise.allSettled([
      apiClient.updateMember(
        PRIMARY_MEMBER_ID,
        { notes: 'TEST ONLY' },
        etag ?? undefined,
      ),
      apiClient.suspendMember(PRIMARY_MEMBER_ID, 'TEST ONLY', etag ?? undefined),
      apiClient.createMemberGrant(PRIMARY_MEMBER_ID, {
        source: 'admin_grant',
        valid_until: '2027-01-01T00:00:00Z',
        reason: 'TEST ONLY',
      }),
    ]);
    for (const result of refusals) {
      expect(result.status).toBe('rejected');
      const err = (result as PromiseRejectedResult).reason as ApiError;
      expect(err).toBeInstanceOf(ApiError);
      expect(err.status).toBe(409);
      expect(err.code).toBe('STATE_CONFLICT');
    }
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestAT04_MemberWhoIsNotSuspendedIsOfferedOnlySuspend_${locale}`, async () => {
      const { container } = renderAdmin(locale, PAGE);
      const state = await screen.findByTestId('member-suspension-state');
      expect(state).toHaveAttribute('data-suspended', 'false');
      expect(screen.getByTestId('member-suspension-off')).toHaveTextContent(
        dict['admin.memberDetail.suspension.off'],
      );
      expect(screen.getByTestId('suspend-member-btn')).toBeInTheDocument();
      expect(screen.queryByTestId('resume-member-btn')).not.toBeInTheDocument();
      expect(screen.queryByTestId('member-closed-banner')).not.toBeInTheDocument();
      await assertAccessible(container);
    });

    it(`TestMEM03_MemberPageNamesItsSectionsAndSaysWhatEachStepDoes_${locale}`, async () => {
      const { container } = renderAdmin(locale, PAGE);
      await screen.findByTestId('member-suspension-state');
      for (const key of [
        'admin.memberDetail.entitlementBox',
        'admin.memberDetail.suspendSection',
        'admin.memberDetail.grantSection',
        'admin.memberDetail.devicesSection',
      ] as const) {
        expect(screen.getByRole('heading', { level: 2, name: dict[key] })).toBeVisible();
      }
      // Before the reason: what a suspension stops, in the member list's words.
      expect(screen.getByTestId('member-suspension-explain').textContent).toBe(
        dict['admin.members.rowAction.suspendExplain'],
      );
      expect(screen.getByTestId('member-grant-explain').textContent).toBe(
        dict['admin.memberDetail.grantExplain'],
      );
      expect(
        screen.getByLabelText(dict['admin.memberDetail.grantValidUntil']),
      ).toBeVisible();
      expect(screen.getByLabelText(dict['admin.memberDetail.grantReason'])).toBeVisible();
      expect(screen.getByTestId('create-grant-btn').textContent).toBe(
        dict['admin.memberDetail.grantSubmitBtn'],
      );
      await assertAccessible(container);
    });

    it(`TestMEM03_SuspendedMemberPageSaysWhenResumingGivesAccessBack_${locale}`, async () => {
      setMockMemberSuspension({
        suspended: true,
        reason: 'Card dispute under review',
        suspended_at: SUSPENDED_AT,
        suspended_by: MOCK_ADMIN_ID,
      });
      renderAdmin(locale, PAGE);
      await screen.findByTestId('resume-member-btn');
      expect(screen.getByTestId('member-suspension-explain').textContent).toBe(
        dict['admin.members.rowAction.resumeExplain'],
      );
    });

    it(`TestAT04_SuspendedMemberShowsWhenByYouAndWhyAndIsOfferedOnlyResume_${locale}`, async () => {
      setMockMemberSuspension({
        suspended: true,
        reason: 'Card dispute under review',
        suspended_at: SUSPENDED_AT,
        suspended_by: MOCK_ADMIN_ID,
      });
      const { container } = renderAdmin(locale, PAGE);
      const state = await screen.findByTestId('member-suspension-state');
      expect(state).toHaveAttribute('data-suspended', 'true');
      expect(screen.getByTestId('member-suspension-since').textContent).toBe(
        fill(dict['admin.memberDetail.suspension.on'], {
          time: formatLocaleWithUtc(SUSPENDED_AT, locale),
        }),
      );
      await waitFor(() =>
        expect(screen.getByTestId('member-suspension-by').textContent).toBe(
          dict['admin.memberDetail.suspension.byYou'],
        ),
      );
      expect(screen.getByTestId('member-suspension-reason').textContent).toBe(
        fill(dict['admin.memberDetail.suspension.reason'], {
          reason: 'Card dispute under review',
        }),
      );
      expect(screen.getByTestId('resume-member-btn')).toBeInTheDocument();
      expect(screen.queryByTestId('suspend-member-btn')).not.toBeInTheDocument();
      expect(screen.queryByTestId('member-suspension-off')).not.toBeInTheDocument();
      await assertAccessible(container);
    });

    it(`TestAT04_SuspensionByAnotherAdministratorNamesThatAdministrator_${locale}`, async () => {
      setMockMemberSuspension({
        suspended: true,
        reason: 'Chargeback opened',
        suspended_at: SUSPENDED_AT,
        suspended_by: OTHER_ADMIN_ID,
      });
      renderAdmin(locale, PAGE);
      const by = await screen.findByTestId('member-suspension-by');
      expect(by.textContent).toBe(
        fill(dict['admin.memberDetail.suspension.byAdmin'], { admin: OTHER_ADMIN_ID }),
      );
    });

    it(`TestAT04_SuspensionWithoutAdministratorTimeOrReasonSaysWhatIsMissing_${locale}`, async () => {
      // An older suspension can lack who set it; the contract also lets the
      // time and the reason be missing.
      setMockMemberSuspension({
        suspended: true,
        reason: null,
        suspended_at: null,
        suspended_by: null,
      });
      renderAdmin(locale, PAGE);
      const since = await screen.findByTestId('member-suspension-since');
      expect(since.textContent).toBe(dict['admin.memberDetail.suspension.onNoTime']);
      expect(screen.queryByTestId('member-suspension-by')).not.toBeInTheDocument();
      expect(screen.getByTestId('member-suspension-reason').textContent).toBe(
        dict['admin.memberDetail.suspension.noReason'],
      );
      expect(screen.getByTestId('resume-member-btn')).toBeInTheDocument();
    });

    it(`TestAT04_SuspendThenResumeEachShowTheStateTheServerRecorded_${locale}`, async () => {
      const user = userEvent.setup();
      renderAdmin(locale, PAGE);
      await screen.findByTestId('member-suspension-off');
      await user.type(screen.getByTestId('suspend-reason-input'), 'Card dispute');
      await user.click(screen.getByTestId('suspend-member-btn'));

      await screen.findByTestId('resume-member-btn');
      expect(screen.getByTestId('member-suspension-reason').textContent).toBe(
        fill(dict['admin.memberDetail.suspension.reason'], { reason: 'Card dispute' }),
      );
      expect(screen.getByTestId('member-suspension-by').textContent).toBe(
        dict['admin.memberDetail.suspension.byYou'],
      );
      // The resume is recorded with its own reason, so the field starts empty.
      expect(screen.getByTestId('suspend-reason-input')).toHaveValue('');

      await user.type(screen.getByTestId('suspend-reason-input'), 'Dispute settled');
      await user.click(screen.getByTestId('resume-member-btn'));
      await screen.findByTestId('suspend-member-btn');
      expect(screen.getByTestId('member-suspension-off')).toHaveTextContent(
        dict['admin.memberDetail.suspension.off'],
      );
      expect(screen.queryByTestId('resume-member-btn')).not.toBeInTheDocument();
      expect(screen.getByTestId('suspend-reason-input')).toHaveValue('');
    }, 15000);

    it(`TestENT01_ClosedAccountSaysWhenAndOffersNoStepControlRefuses_${locale}`, async () => {
      setMockMemberClosed(CLOSED_AT);
      const { container } = renderAdmin(locale, PAGE);
      const banner = await screen.findByTestId('member-closed-banner');
      expect(banner.textContent).toBe(
        fill(dict['admin.memberDetail.closed'], {
          time: formatLocaleWithUtc(CLOSED_AT, locale),
        }),
      );
      expect(screen.getByTestId('member-suspension-closed')).toHaveTextContent(
        dict['admin.memberDetail.suspension.closed'],
      );
      expect(screen.queryByTestId('suspend-reason-input')).not.toBeInTheDocument();
      expect(screen.queryByTestId('suspend-member-btn')).not.toBeInTheDocument();
      expect(screen.queryByTestId('resume-member-btn')).not.toBeInTheDocument();
      expect(screen.getByTestId('member-settings-fields')).toBeDisabled();
      expect(screen.getByTestId('save-member-patch-btn')).toBeDisabled();
      expect(screen.getByTestId('member-display-name-input')).toBeDisabled();
      expect(screen.getByTestId('grant-closed')).toHaveTextContent(
        dict['admin.memberDetail.grantClosed'],
      );
      expect(screen.queryByTestId('create-grant-btn')).not.toBeInTheDocument();
      expect(screen.queryByTestId('grant-reason')).not.toBeInTheDocument();
      // Nothing explains a step the account no longer offers.
      expect(screen.queryByTestId('member-suspension-explain')).not.toBeInTheDocument();
      expect(screen.queryByTestId('member-grant-explain')).not.toBeInTheDocument();
      await assertAccessible(container);
    });

    it(`TestENT01_ClosedAccountWithoutACloseTimeStillSaysItIsClosed_${locale}`, async () => {
      setMockMemberClosed(null);
      renderAdmin(locale, PAGE);
      const banner = await screen.findByTestId('member-closed-banner');
      expect(banner.textContent).toBe(dict['admin.memberDetail.closedNoTime']);
      expect(screen.queryByTestId('suspend-member-btn')).not.toBeInTheDocument();
    });
  }
});
