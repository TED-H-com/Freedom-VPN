import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PRIMARY_ENROLLMENT_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The enrollment page names the token's state in the operator's language,
// shows its expiry in the local format next to the UTC time, and answers
// whether the secret can still be viewed in words rather than `false`.

const SEEDED_EXPIRES_AT = '2026-11-04T15:00:00Z';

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

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin enrollment words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestENR01_EnrollmentPageNamesStateExpiryAndSecretInWords_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderEnrollment(locale);
      const badge = await screen.findByTestId('enrollment-state-badge');
      expect(badge).toHaveTextContent(dict['admin.enrollment.state.pending']);
      expect(badge).toHaveAttribute('data-state', 'pending');
      expect(badge).not.toHaveTextContent('pending');

      expect(screen.getByTestId('enrollment-expires-at')).toHaveTextContent(
        formatLocaleWithUtc(SEEDED_EXPIRES_AT, locale),
      );
      const secret = screen.getByTestId('secret-available-flag');
      expect(secret).toHaveTextContent(dict['common.no']);
      expect(secret).toHaveAttribute('data-value', 'false');
      expect(secret).not.toHaveTextContent('false');

      await assertAccessible(container);

      await user.click(screen.getByTestId('revoke-enrollment-btn'));
      await user.type(
        screen.getByTestId('enrollment-revoke-reason'),
        'Install was cancelled',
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
      expect(screen.queryByTestId('revoke-enrollment-btn')).toBeNull();
    });
  }
});
