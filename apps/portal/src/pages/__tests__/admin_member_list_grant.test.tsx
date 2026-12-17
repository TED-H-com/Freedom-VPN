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
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member list gives a member access for a limited time from the member's
// own row (§18.1). Every grant has an end (§9.2, §15.2), so the row asks for
// the end as a UTC time, shows it on the operator's own clock, and takes the
// operator's reason before anything is sent. A suspended member can still be
// given a grant, and the dialog says it counts only once they are resumed. A
// closed account is offered none, as on its member page.

function renderAdmin(locale: Locale, path = '/admin/members') {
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

interface SentGrant {
  idempotencyKey: string | null;
  body: Record<string, unknown>;
}

function captureGrants(): { sent: SentGrant[]; stop: () => void } {
  const sent: SentGrant[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    if (
      request.method.toUpperCase() !== 'POST' ||
      path !== `/api/v1/admin/members/${PRIMARY_MEMBER_ID}/grants`
    ) {
      return;
    }
    const idempotencyKey = request.headers.get('Idempotency-Key');
    void request
      .clone()
      .json()
      .then((body: Record<string, unknown>) => sent.push({ idempotencyKey, body }));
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

const mock = createInitialMockState('admin');
const NAME = mock.memberDetail.display_name ?? '';
const END = '2027-01-31T00:00:00Z';
const UTC_SECOND = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/;

describe('member list grant', () => {
  it('TestENT01_MockListRowEndsBeforeTheTestGrant', () => {
    const row = mock.memberList.items.find((m) => m.member_id === PRIMARY_MEMBER_ID);
    const end = row?.entitlement.effective_service_end ?? '';
    expect(end).not.toBe('');
    expect(end < END).toBe(true);
    expect(row?.account_status).not.toBe('closed');
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestENT01_GrantFromTheListTakesAnEndAndAReason_${locale}`, async () => {
      const capture = captureGrants();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale);
        const grant = await screen.findByTestId(`member-row-grant-${PRIMARY_MEMBER_ID}`);
        expect(grant).toHaveAccessibleName(
          fill(dict['admin.members.rowAction.forMember'], {
            action: dict['admin.members.rowAction.grantBtn'],
            member: NAME,
          }),
        );
        // Suspending stays on the row beside it.
        expect(
          screen.getByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`),
        ).toBeVisible();
        await user.click(grant);

        const dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.members.rowAction.grantTitle'], { member: NAME }),
        });
        expect(within(dialog).getByTestId('member-row-action-explain').textContent).toBe(
          dict['admin.memberDetail.grantExplain'],
        );
        expect(within(dialog).queryByTestId('member-row-grant-suspended')).toBeNull();
        expect(
          within(dialog).getByTestId('member-row-action-identity'),
        ).toHaveTextContent(PRIMARY_MEMBER_ID);

        // The end starts where the member page starts: 14 days ahead, in UTC.
        const until = within(dialog).getByLabelText(
          dict['admin.memberDetail.grantValidUntil'],
        );
        expect(until).toHaveFocus();
        const start = (until as HTMLInputElement).value;
        expect(start).toMatch(UTC_SECOND);
        const ahead = Date.parse(start) - Date.now();
        expect(ahead).toBeGreaterThan(14 * 86400_000 - 120_000);
        expect(ahead).toBeLessThanOrEqual(14 * 86400_000);
        expect(
          within(dialog).getByTestId('member-row-grant-until-local').textContent,
        ).not.toBe('');
        const reason = within(dialog).getByLabelText(
          dict['admin.memberDetail.grantReason'],
        );
        await assertAccessible(container);

        // Nothing is sent without a reason.
        const confirm = within(dialog).getByRole('button', {
          name: dict['admin.memberDetail.grantSubmitBtn'],
        });
        await user.click(confirm);
        expect(
          within(dialog).getByTestId('member-row-action-reason-required'),
        ).toBeVisible();
        expect(capture.sent).toHaveLength(0);

        // Nor with an end that is not a UTC time.
        await user.type(reason, 'Overlap while the member moves over');
        await user.clear(until);
        await user.type(until, '2027-01-31 09:00');
        await user.click(confirm);
        expect(
          within(dialog).getByTestId('member-row-grant-until-error').textContent,
        ).toBe(dict['admin.members.rowAction.grantUntilInvalid']);
        expect(until).toHaveAttribute('aria-invalid', 'true');
        expect(
          within(dialog).getByTestId('member-row-grant-until-local').textContent,
        ).toBe('');
        expect(capture.sent).toHaveLength(0);

        await user.clear(until);
        await user.type(until, END);
        expect(
          within(dialog).getByTestId('member-row-grant-until-local').textContent,
        ).not.toBe('');
        await user.click(confirm);

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          source: 'admin_grant',
          valid_until: END,
          reason: 'Overlap while the member moves over',
        });
        expect(capture.sent[0]?.idempotencyKey).toBeTruthy();

        await waitFor(() =>
          expect(screen.queryByTestId('member-row-action-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('member-row-action-started-text').textContent).toBe(
          fill(dict['admin.members.rowAction.started'], { member: NAME }),
        );
        expect(screen.getByTestId('operation-banner')).toBeVisible();

        // The row reads the member's new end of service.
        await waitFor(() =>
          expect(
            screen.getByTestId(`member-row-end-${PRIMARY_MEMBER_ID}`).textContent,
          ).toBe(
            fill(dict['admin.memberDetail.effectiveEnd'], {
              time: formatLocaleWithUtc(END, locale),
            }),
          ),
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENT01_ASuspendedMemberCanBeGivenAGrantThatCountsOnceResumed_${locale}`, async () => {
      setMockMemberSuspension({
        suspended: true,
        reason: 'Chargeback under review',
        suspended_at: '2026-10-28T15:05:00Z',
        suspended_by: MOCK_ADMIN_ID,
      });
      const capture = captureGrants();
      try {
        const user = userEvent.setup();
        renderAdmin(locale);
        await screen.findByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`);
        await user.click(screen.getByTestId(`member-row-grant-${PRIMARY_MEMBER_ID}`));

        const dialog = await screen.findByTestId('member-row-action-dialog');
        expect(within(dialog).getByTestId('member-row-grant-suspended').textContent).toBe(
          dict['admin.members.rowAction.grantWhileSuspended'],
        );
        const until = within(dialog).getByTestId('member-row-grant-until');
        await user.clear(until);
        await user.type(until, END);
        await user.type(
          within(dialog).getByTestId('member-row-action-reason'),
          'Credit for an outage',
        );
        await user.click(within(dialog).getByTestId('member-row-action-confirm'));

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          source: 'admin_grant',
          valid_until: END,
          reason: 'Credit for an outage',
        });
        // The grant leaves the suspension as it was.
        await screen.findByTestId('member-row-action-started');
        expect(
          screen.getByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`),
        ).toBeVisible();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENT01_KeepingTheMemberAsTheyAreSendsNoGrant_${locale}`, async () => {
      const capture = captureGrants();
      try {
        const user = userEvent.setup();
        renderAdmin(locale);
        const grant = await screen.findByTestId(`member-row-grant-${PRIMARY_MEMBER_ID}`);
        await user.click(grant);

        let dialog = await screen.findByTestId('member-row-action-dialog');
        const until = within(dialog).getByTestId('member-row-grant-until');
        await user.clear(until);
        await user.type(until, END);
        await user.type(
          within(dialog).getByTestId('member-row-action-reason'),
          'Wrong row',
        );
        await user.click(
          within(dialog).getByRole('button', {
            name: dict['admin.members.rowAction.cancel'],
          }),
        );
        await waitFor(() =>
          expect(screen.queryByTestId('member-row-action-dialog')).toBeNull(),
        );
        expect(grant).toHaveFocus();

        // Escape keeps the member as they are too; the form starts over.
        await user.click(grant);
        dialog = await screen.findByTestId('member-row-action-dialog');
        expect(within(dialog).getByTestId('member-row-action-reason')).toHaveValue('');
        expect(within(dialog).getByTestId('member-row-grant-until')).not.toHaveValue(END);
        fireEvent(dialog, new Event('cancel', { cancelable: true }));
        await waitFor(() =>
          expect(screen.queryByTestId('member-row-action-dialog')).toBeNull(),
        );

        expect(capture.sent).toHaveLength(0);
        expect(screen.queryByTestId('member-row-action-started')).toBeNull();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestENT01_AGrantControlRefusesShowsInTheDialog_${locale}`, async () => {
      const user = userEvent.setup();
      renderAdmin(locale);
      const grant = await screen.findByTestId(`member-row-grant-${PRIMARY_MEMBER_ID}`);
      // The account is closed on another screen after this list was read.
      setMockMemberClosed('2026-11-02T09:30:00Z');

      await user.click(grant);
      const dialog = await screen.findByTestId('member-row-action-dialog');
      await user.type(
        within(dialog).getByTestId('member-row-action-reason'),
        'Credit for an outage',
      );
      await user.click(within(dialog).getByTestId('member-row-action-confirm'));

      await within(dialog).findByTestId('member-row-action-error');
      expect(
        within(dialog).getByTestId('member-row-action-error-code'),
      ).toHaveTextContent('STATE_CONFLICT');
      expect(screen.getByTestId('member-row-action-dialog')).toBeVisible();
      expect(screen.queryByTestId('member-row-action-started')).toBeNull();
    }, 20000);

    it(`TestENT01_AClosedAccountOffersNoGrant_${locale}`, async () => {
      setMockMemberClosed('2026-11-02T09:30:00Z');
      renderAdmin(locale);
      await screen.findByTestId(`member-row-${PRIMARY_MEMBER_ID}`);
      expect(screen.queryByTestId(`member-row-grant-${PRIMARY_MEMBER_ID}`)).toBeNull();
    }, 20000);
  }
});
