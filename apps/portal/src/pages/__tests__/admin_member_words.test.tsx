import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member list and member page name each member's access state in the
// operator's language, and the state filter offers every state control
// reports. Grace used to be missing from the filter.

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

function captureMemberListQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === '/api/v1/admin/members'
    ) {
      sent.push(url.searchParams);
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin member access state words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestENT01_MemberListNamesAccessStatesInWords_${locale}`, async () => {
      const capture = captureMemberListQueries();
      try {
        const user = userEvent.setup();
        const { container } = renderAdmin(locale, '/admin/members');
        const badge = await screen.findByTestId(`member-row-state-${PRIMARY_MEMBER_ID}`);
        expect(badge).toHaveTextContent(dict['member.service.state.active']);
        expect(badge).toHaveAttribute('data-state', 'active');
        expect(badge).toHaveClass('badge-success');

        const filter = screen.getByLabelText(dict['admin.members.filter.state']);
        const options = within(filter).getAllByRole('option') as HTMLOptionElement[];
        expect(options.map((o) => o.value)).toEqual([
          'all',
          'pending_payment',
          'active',
          'cancel_at_period_end',
          'past_due',
          'grace',
          'expired',
          'suspended',
          'closed',
        ]);
        for (const option of options.slice(1)) {
          expect(option.textContent).not.toBe(option.value);
        }
        expect(
          within(filter).getByRole('option', {
            name: dict['member.service.state.grace'],
          }),
        ).toHaveValue('grace');

        await assertAccessible(container);
        expect(capture.sent.length).toBeGreaterThan(0);
        expect(capture.sent[0]!.has('entitlement_state')).toBe(false);

        await user.selectOptions(filter, 'grace');
        await waitFor(() =>
          expect(capture.sent.some((q) => q.get('entitlement_state') === 'grace')).toBe(
            true,
          ),
        );
      } finally {
        capture.stop();
      }
    }, 15000);

    it(`TestENT01_MemberPageNamesTheAccessStateInWords_${locale}`, async () => {
      renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      const badge = await screen.findByTestId('member-detail-entitlement-badge');
      expect(badge).toHaveTextContent(dict['member.service.state.active']);
      expect(badge).toHaveAttribute('data-state', 'active');
      expect(badge).toHaveClass('badge-success');
    });
  }
});
