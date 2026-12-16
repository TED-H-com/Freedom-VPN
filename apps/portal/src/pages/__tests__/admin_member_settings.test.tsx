import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  PRIMARY_GROUP_ID,
  PRIMARY_MEMBER_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member settings form offers the operator's own groups, sends only
// what changed, and can clear the notes. A notes change alone must not send
// the groups, because a group change recomputes the member's entitlement.

function renderMember(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/members/${PRIMARY_MEMBER_ID}`]}>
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

function capturePatches(): { sent: Sent[]; stop: () => void } {
  const sent: Sent[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    const method = request.method.toUpperCase();
    if (method !== 'PATCH' || !path.startsWith('/api/v1/admin/members/')) {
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
  if (text !== '') {
    await user.click(el);
    await user.paste(text);
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

async function openSettings() {
  await screen.findByTestId('admin-member-detail-page');
  await screen.findByTestId(`member-group-${SECONDARY_GROUP_ID}`);
}

afterEach(() => {
  cleanup();
});

const LOCALES = [
  {
    locale: 'en',
    nameRequired: 'Name: Required',
    unchanged: 'Nothing changed, so nothing was saved.',
    saved: 'Member settings saved.',
    groupName: 'Standard Member Exits',
  },
  {
    locale: 'zh-TW',
    nameRequired: '名稱：必須填寫',
    unchanged: '沒有變更，所以沒有儲存。',
    saved: '已儲存會員設定。',
    groupName: 'Standard Member Exits',
  },
] as const;

describe('Admin member settings form', () => {
  for (const c of LOCALES) {
    it(`TestD057_MemberSettingsOffersTheOperatorsGroupsAndSendsOnlyTheNotes_${c.locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePatches();
      const { container } = renderMember(c.locale);
      try {
        await openSettings();
        const groups = screen.getByTestId('member-groups');
        expect(within(groups).getByText(c.groupName)).toBeInTheDocument();
        expect(screen.getByTestId(`member-group-${PRIMARY_GROUP_ID}`)).toBeChecked();
        expect(
          screen.getByTestId(`member-group-${SECONDARY_GROUP_ID}`),
        ).not.toBeChecked();
        expect(screen.getByTestId('member-display-name-input')).toHaveValue('Member A');

        // Saving before any change sends nothing and says so.
        await user.click(screen.getByTestId('save-member-patch-btn'));
        expect(await screen.findByTestId('member-settings-unchanged')).toHaveTextContent(
          c.unchanged,
        );
        await settle();
        expect(capture.sent).toHaveLength(0);

        await typeInto(
          user,
          screen.getByTestId('member-notes-input'),
          'Called on Monday',
        );
        await user.click(screen.getByTestId('save-member-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({ notes: 'Called on Monday' });
        expect(await screen.findByTestId('member-settings-saved')).toHaveTextContent(
          c.saved,
        );
        expect(screen.queryByTestId('operation-banner')).not.toBeInTheDocument();
        expect(screen.queryByTestId('member-settings-unchanged')).not.toBeInTheDocument();
        await waitFor(() =>
          expect(screen.getByTestId('member-notes-input')).toHaveValue(
            'Called on Monday',
          ),
        );

        // An empty notes field clears the notes.
        await typeInto(user, screen.getByTestId('member-notes-input'), '');
        await user.click(screen.getByTestId('save-member-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(2));
        expect(capture.sent[1]?.body).toEqual({ notes: '' });
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestD057_MemberSettingsGroupChangeStartsAnOperation_${c.locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePatches();
      renderMember(c.locale);
      try {
        await openSettings();
        await user.click(screen.getByTestId(`member-group-${SECONDARY_GROUP_ID}`));
        await user.click(screen.getByTestId('save-member-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]?.body).toEqual({
          member_group_ids: [PRIMARY_GROUP_ID, SECONDARY_GROUP_ID],
        });
        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        expect(screen.queryByTestId('member-settings-saved')).not.toBeInTheDocument();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestD057_MemberSettingsRefusesAnEmptyName_${c.locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePatches();
      renderMember(c.locale);
      try {
        await openSettings();
        await typeInto(user, screen.getByTestId('member-display-name-input'), '   ');
        await user.click(screen.getByTestId('save-member-patch-btn'));
        expect(await screen.findByTestId('member-settings-problems')).toHaveTextContent(
          c.nameRequired,
        );
        await settle();
        expect(capture.sent).toHaveLength(0);
      } finally {
        capture.stop();
      }
    }, 20000);
  }

  it('TestD057_MemberSettingsKeepsASavedGroupMissingFromTheList', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/admin/groups', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
    );
    renderMember('en');
    const saved = await screen.findByTestId(`member-group-${PRIMARY_GROUP_ID}`);
    expect(saved).toBeChecked();
    expect(screen.getByTestId('member-groups')).toHaveTextContent(PRIMARY_GROUP_ID);
    expect(screen.queryByTestId('member-no-groups')).not.toBeInTheDocument();

    // Unticking it can be undone, because the row stays.
    await user.click(saved);
    expect(screen.getByTestId(`member-group-${PRIMARY_GROUP_ID}`)).not.toBeChecked();
    await user.click(screen.getByTestId(`member-group-${PRIMARY_GROUP_ID}`));
    expect(screen.getByTestId(`member-group-${PRIMARY_GROUP_ID}`)).toBeChecked();
  });

  it('TestD057_MemberSettingsPointsToTheGroupsPageWhenThereAreNone', async () => {
    const member = {
      ...CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDetail,
      member_group_ids: [],
    };
    server.use(
      http.get('/api/v1/admin/groups', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.get('/api/v1/admin/members/:memberId', () =>
        HttpResponse.json(member, { headers: { ETag: `"${member.resource_version}"` } }),
      ),
    );
    renderMember('en');
    const empty = await screen.findByTestId('member-no-groups');
    expect(within(empty).getByRole('link')).toHaveAttribute('href', '/admin/groups');
  });
});
