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
import { AppRoutes } from '../../App';
import { apiClient } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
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

// The member list suspends or resumes a member from the member's own row
// (§18.1). A suspension stops every device of the member (MEM03), so the row
// asks first: it says what stops and what a payment cannot undo, takes the
// operator's reason, and sends the version the row was read at. A closed
// account offers neither step, as on its member page.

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

interface SentPatch {
  ifMatch: string | null;
  body: Record<string, unknown>;
}

function capturePatches(): { sent: SentPatch[]; stop: () => void } {
  const sent: SentPatch[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    if (
      request.method.toUpperCase() !== 'PATCH' ||
      path !== `/api/v1/admin/members/${PRIMARY_MEMBER_ID}`
    ) {
      return;
    }
    const ifMatch = request.headers.get('If-Match');
    void request
      .clone()
      .json()
      .then((body: Record<string, unknown>) => sent.push({ ifMatch, body }));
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
const VERSION = mock.memberDetail.resource_version;
const NAME = mock.memberDetail.display_name ?? '';
const EMAIL = mock.memberDetail.email ?? '';

describe('member list suspend and resume', () => {
  it('TestMEM03_MockListRowMatchesTheMockMember', () => {
    const row = mock.memberList.items.find((m) => m.member_id === PRIMARY_MEMBER_ID);
    expect(row?.resource_version).toBe(VERSION);
    expect(row?.display_name).toBe(NAME);
    expect(row?.entitlement.admin_suspended).toBe(false);
    expect(NAME).not.toBe('');
    expect(EMAIL).not.toBe('');
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestMEM03_SuspendingFromTheListSaysWhatStopsAndAsksForAReason_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale);
        const suspend = await screen.findByTestId(
          `member-row-suspend-${PRIMARY_MEMBER_ID}`,
        );
        expect(suspend).toHaveAccessibleName(
          fill(dict['admin.members.rowAction.forMember'], {
            action: dict['admin.members.rowAction.suspendBtn'],
            member: NAME,
          }),
        );
        expect(screen.queryByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`)).toBeNull();
        await user.click(suspend);

        const dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.members.rowAction.suspendTitle'], { member: NAME }),
        });
        expect(within(dialog).getByTestId('member-row-action-explain').textContent).toBe(
          dict['admin.members.rowAction.suspendExplain'],
        );
        const identity = within(dialog).getByTestId('member-row-action-identity');
        expect(identity).toHaveTextContent(PRIMARY_MEMBER_ID);
        expect(identity).toHaveTextContent(EMAIL);
        const reason = within(dialog).getByLabelText(
          dict['admin.memberDetail.suspendReasonLabel'],
        );
        expect(reason).toHaveFocus();
        await assertAccessible(container);

        // Nothing is sent without a reason.
        const confirm = within(dialog).getByRole('button', {
          name: dict['admin.memberDetail.suspendBtn'],
        });
        await user.click(confirm);
        expect(
          within(dialog).getByTestId('member-row-action-reason-required'),
        ).toBeVisible();
        expect(capture.sent).toHaveLength(0);

        await user.type(reason, 'Chargeback under review');
        await user.click(confirm);

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.ifMatch).toBe(`"${VERSION}"`);
        expect(capture.sent[0]?.body).toEqual({
          admin_suspended: true,
          suspension_reason: 'Chargeback under review',
        });

        await waitFor(() =>
          expect(screen.queryByTestId('member-row-action-dialog')).toBeNull(),
        );
        expect(screen.getByTestId('member-row-action-started-text').textContent).toBe(
          fill(dict['admin.members.rowAction.started'], { member: NAME }),
        );
        expect(screen.getByTestId('operation-banner')).toBeVisible();

        // The row reads the member as suspended and now offers resuming.
        await screen.findByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`);
        expect(
          screen.queryByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`),
        ).toBeNull();
        expect(
          screen.getByTestId(`member-row-state-${PRIMARY_MEMBER_ID}`),
        ).toHaveTextContent(dict['member.service.state.suspended']);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_ResumingFromTheListSaysWhenAccessComesBack_${locale}`, async () => {
      setMockMemberSuspension({
        suspended: true,
        reason: 'Chargeback under review',
        suspended_at: '2026-10-28T15:05:00Z',
        suspended_by: MOCK_ADMIN_ID,
      });
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale);
        const resume = await screen.findByTestId(
          `member-row-resume-${PRIMARY_MEMBER_ID}`,
        );
        expect(
          screen.queryByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`),
        ).toBeNull();
        await user.click(resume);

        const dialog = await screen.findByRole('dialog', {
          name: fill(dict['admin.members.rowAction.resumeTitle'], { member: NAME }),
        });
        expect(within(dialog).getByTestId('member-row-action-explain').textContent).toBe(
          dict['admin.members.rowAction.resumeExplain'],
        );
        await user.type(
          within(dialog).getByTestId('member-row-action-reason'),
          'Chargeback withdrawn',
        );
        await user.click(
          within(dialog).getByRole('button', {
            name: dict['admin.memberDetail.resumeBtn'],
          }),
        );

        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          admin_suspended: false,
          suspension_reason: 'Chargeback withdrawn',
        });
        await screen.findByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`);
        expect(screen.queryByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`)).toBeNull();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_KeepingTheMemberSendsNothingAndReturnsFocus_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale);
        const suspend = await screen.findByTestId(
          `member-row-suspend-${PRIMARY_MEMBER_ID}`,
        );
        await user.click(suspend);

        let dialog = await screen.findByTestId('member-row-action-dialog');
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
        expect(suspend).toHaveFocus();

        // Escape keeps the member as they are too, and the reason starts empty.
        await user.click(suspend);
        dialog = await screen.findByTestId('member-row-action-dialog');
        expect(within(dialog).getByTestId('member-row-action-reason')).toHaveValue('');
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

    it(`TestMEM03_ASuspensionAfterAChangeIsAConflictToReload_${locale}`, async () => {
      const capture = capturePatches();
      try {
        const user = userEvent.setup();
        renderAdmin(locale);
        const suspend = await screen.findByTestId(
          `member-row-suspend-${PRIMARY_MEMBER_ID}`,
        );
        // Someone else changes the member after this list was read.
        await apiClient.updateMember(
          PRIMARY_MEMBER_ID,
          { notes: 'Changed on another screen' },
          `"${VERSION}"`,
        );

        await user.click(suspend);
        const dialog = await screen.findByTestId('member-row-action-dialog');
        await user.type(within(dialog).getByTestId('member-row-action-reason'), 'Abuse');
        await user.click(within(dialog).getByTestId('member-row-action-confirm'));

        const conflict = await screen.findByTestId('conflict-dialog');
        expect(conflict).toHaveTextContent(dict['conflict.dialog.title']);
        expect(capture.sent.map((patch) => patch.ifMatch)).toEqual([
          `"${VERSION}"`,
          `"${VERSION}"`,
        ]);
        // Nothing was suspended: no progress, and the row still offers it.
        expect(screen.queryByTestId('operation-banner')).toBeNull();
        expect(
          screen.getByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`),
        ).toBeVisible();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_ASuspensionThatChangesNoAccessSaysSo_${locale}`, async () => {
      // A member whose access has already ended: control stores the
      // suspension and answers with the member, since no access changes.
      server.use(
        http.patch(`/api/v1/admin/members/${PRIMARY_MEMBER_ID}`, () =>
          HttpResponse.json(mock.memberDetail, {
            headers: { ETag: `"${BigInt(VERSION) + 1n}"` },
          }),
        ),
      );
      const user = userEvent.setup();
      renderAdmin(locale);
      await user.click(
        await screen.findByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`),
      );
      const dialog = await screen.findByTestId('member-row-action-dialog');
      await user.type(within(dialog).getByTestId('member-row-action-reason'), 'Abuse');
      await user.click(within(dialog).getByTestId('member-row-action-confirm'));

      const text = await screen.findByTestId('member-row-action-started-text');
      expect(text.textContent).toBe(
        fill(dict['admin.members.rowAction.saved'], { member: NAME }),
      );
      expect(screen.queryByTestId('operation-banner')).toBeNull();
    }, 20000);

    it(`TestMEM03_AClosedAccountOffersNeitherStep_${locale}`, async () => {
      setMockMemberClosed('2026-11-02T09:30:00Z');
      renderAdmin(locale);
      await screen.findByTestId(`member-row-${PRIMARY_MEMBER_ID}`);
      expect(screen.queryByTestId(`member-row-suspend-${PRIMARY_MEMBER_ID}`)).toBeNull();
      expect(screen.queryByTestId(`member-row-resume-${PRIMARY_MEMBER_ID}`)).toBeNull();
      expect(screen.getByTestId(`manage-member-${PRIMARY_MEMBER_ID}`)).toHaveTextContent(
        dict['admin.members.manageBtn'],
      );
    }, 20000);
  }
});
