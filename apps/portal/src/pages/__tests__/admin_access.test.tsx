import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import React from 'react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona, type MockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// A browser signed in as a member that opens an administrator page cannot tell
// whether its account is also an administrator, so the page offers the
// administrator sign-in for that same page. An administrator sign-in without a
// second step is asked to sign in again with one, in plain words.

const PAGE = '/admin/nodes?filter=online';
const ADMIN_SIGN_IN =
  '/auth/login?return_to=%2Fadmin%2Fnodes%3Ffilter%3Donline&role=admin';
const SECOND_STEP_SIGN_IN = '/auth/login?return_to=%2Fadmin%2Fnodes%3Ffilter%3Donline';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    forbidden: {
      title: 'Access denied',
      body: 'This page is for administrators, and you are signed in as a member. If your account is also an administrator, sign in again as an administrator.',
      admin: 'Sign in as an administrator',
      member: 'Return to Member Area',
    },
    secondStep: {
      title: 'Administrators need a second sign-in step',
      body: 'Your account is an administrator, but this sign-in did not use a second step, such as an authenticator app or a security key. Every administrator page needs one.',
      button: 'Sign in again with a second step',
    },
  },
  'zh-TW': {
    forbidden: {
      title: '無法開啟此頁面',
      body: '此頁面僅供管理員使用，而您目前是以會員身分登入。如果您的帳號也是管理員，請以管理員身分重新登入。',
      admin: '以管理員身分登入',
      member: '返回會員中心',
    },
    secondStep: {
      title: '管理員登入需要第二道驗證',
      body: '您的帳號是管理員，但這次登入沒有使用第二道驗證，例如驗證器應用程式或安全金鑰。所有管理員頁面都需要第二道驗證。',
      button: '以第二道驗證重新登入',
    },
  },
} as const;

const LOCALES: Locale[] = ['zh-TW', 'en'];

function renderAs(persona: MockPersona, locale: Locale) {
  cleanup();
  setMockPersona(persona);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[PAGE]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
});

describe('administrator pages for a browser without an administrator sign-in', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestAUTH01_AMemberOnAnAdministratorPageCanSignInAsAnAdministrator_${locale}`, async () => {
      const { container } = renderAs('member_active', locale);
      const card = await screen.findByTestId('role-guard-forbidden');
      expect(within(card).getByRole('heading', { level: 1 }).textContent).toBe(
        copy.forbidden.title,
      );
      expect(card).toHaveTextContent(copy.forbidden.body);

      const admin = screen.getByTestId('role-guard-admin-sign-in');
      expect(admin.textContent).toBe(copy.forbidden.admin);
      // The same page, query included, with the administrator role named, so
      // control asks for the administrator role and returns here.
      expect(admin.getAttribute('href')).toBe(ADMIN_SIGN_IN);

      const member = screen.getByTestId('role-guard-member-pages');
      expect(member.textContent).toBe(copy.forbidden.member);
      expect(member.getAttribute('href')).toBe('/member');

      expect(screen.queryByTestId('nodes-table')).toBeNull();
      await assertAccessible(container);
    });

    it(`TestAUTH01_AnAdministratorWithoutASecondStepIsAskedForOneInPlainWords_${locale}`, async () => {
      const { container } = renderAs('admin_no_mfa', locale);
      const card = await screen.findByTestId('role-guard-mfa-required');
      expect(within(card).getByRole('heading', { level: 1 }).textContent).toBe(
        copy.secondStep.title,
      );
      expect(card).toHaveTextContent(copy.secondStep.body);
      const button = screen.getByTestId('mfa-login-btn');
      expect(button.textContent).toBe(copy.secondStep.button);
      expect(button.getAttribute('href')).toBe(SECOND_STEP_SIGN_IN);
      // The abbreviation means nothing to most readers.
      expect(card.textContent).not.toMatch(/MFA|multi-factor/i);
      expect(screen.queryByTestId('nodes-table')).toBeNull();
      await assertAccessible(container);
    });
  }

  it('TestAUTH01_AnAdministratorSignInIsNotOfferedToAnAdministrator', async () => {
    renderAs('admin', 'en');
    expect(await screen.findByTestId('nodes-table')).toBeInTheDocument();
    expect(screen.queryByTestId('role-guard-forbidden')).toBeNull();
    expect(screen.queryByTestId('role-guard-admin-sign-in')).toBeNull();
  });
});
