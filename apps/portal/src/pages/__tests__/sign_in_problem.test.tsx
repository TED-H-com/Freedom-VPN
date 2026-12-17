import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import React, { useEffect } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// When control refuses a sign-in a browser started, it sends the browser to
// /sign-in-problem?reason=<reason>&request=<request ID>. The page says what
// happened in the reader's language and offers the one step that can help,
// without asking anyone to sign in first.

const REQUEST_ID = '0190c0de-0000-7000-8000-0000000000aa';
const SIGN_IN_AGAIN = '/auth/login';
const SIGN_IN_AS_ADMIN = '/auth/login?return_to=%2Fadmin&role=admin';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    pageTitle: 'Sign-in problem | Freedom VPN',
    reference: `Reference: ${REQUEST_ID}`,
    help: 'For help, ask the team that runs this service.',
    not_finished: {
      title: 'Sign-in did not finish',
      body: 'The sign-in was cancelled, took too long, or was opened more than once. Nothing in your account changed.',
      next: ['Sign in again', SIGN_IN_AGAIN],
      help: false,
    },
    not_admin: {
      title: 'This account is not an administrator',
      body: 'The administrator pages need an account with the administrator role. You can still use the member pages.',
      next: ['Go to the member pages', '/member'],
      help: false,
    },
    admin_mfa: {
      title: 'Administrators need a second sign-in step',
      body: 'Administrator sign-in needs a second step, such as an authenticator app or a security key. Turn one on with your sign-in provider, then sign in again.',
      next: ['Sign in again as an administrator', SIGN_IN_AS_ADMIN],
      help: false,
    },
    too_many: {
      title: 'Too many sign-ins',
      body: 'This account signed in too many times in a short time. Wait a minute, then sign in again.',
      next: ['Sign in again', SIGN_IN_AGAIN],
      help: false,
    },
    closed: {
      title: 'This account is closed',
      body: 'This account was closed, so it can no longer sign in.',
      next: null,
      help: true,
    },
    unavailable: {
      title: 'Sign-in could not be completed',
      body: 'Something went wrong on the server while signing you in. Try again in a few minutes.',
      next: ['Sign in again', SIGN_IN_AGAIN],
      help: true,
    },
    unknown: {
      title: 'Sign-in did not finish',
      body: 'Sign-in did not finish. You can try again.',
      next: ['Sign in again', SIGN_IN_AGAIN],
      help: false,
    },
  },
  'zh-TW': {
    pageTitle: '登入問題 | Freedom VPN',
    reference: `參考編號：${REQUEST_ID}`,
    help: '如需協助，請洽詢營運此服務的團隊。',
    not_finished: {
      title: '登入沒有完成',
      body: '登入已取消、等候太久，或被開啟了不只一次。您的帳號沒有任何變更。',
      next: ['重新登入', SIGN_IN_AGAIN],
      help: false,
    },
    not_admin: {
      title: '這個帳號不是管理員',
      body: '管理員頁面需要具有管理員角色的帳號。您仍然可以使用會員頁面。',
      next: ['前往會員頁面', '/member'],
      help: false,
    },
    admin_mfa: {
      title: '管理員登入需要第二道驗證',
      body: '管理員登入需要第二道驗證，例如驗證器應用程式或安全金鑰。請先在您的登入服務啟用，再重新登入。',
      next: ['以管理員身分重新登入', SIGN_IN_AS_ADMIN],
      help: false,
    },
    too_many: {
      title: '登入次數過多',
      body: '這個帳號在短時間內登入太多次。請等候一分鐘後再登入。',
      next: ['重新登入', SIGN_IN_AGAIN],
      help: false,
    },
    closed: {
      title: '這個帳號已關閉',
      body: '這個帳號已關閉，因此無法再登入。',
      next: null,
      help: true,
    },
    unavailable: {
      title: '無法完成登入',
      body: '登入時伺服器發生問題。請過幾分鐘再試一次。',
      next: ['重新登入', SIGN_IN_AGAIN],
      help: true,
    },
    unknown: {
      title: '登入沒有完成',
      body: '登入沒有完成。您可以再試一次。',
      next: ['重新登入', SIGN_IN_AGAIN],
      help: false,
    },
  },
} as const;

const LOCALES: Locale[] = ['zh-TW', 'en'];
const REASONS = [
  'not_finished',
  'not_admin',
  'admin_mfa',
  'too_many',
  'closed',
  'unavailable',
] as const;

function LocationProbe({ visited }: { visited: string[] }): React.ReactElement {
  const location = useLocation();
  useEffect(() => {
    visited.push(location.pathname);
  }, [location.pathname, visited]);
  return <span data-testid="location-probe">{location.pathname}</span>;
}

function renderProblem(address: string, locale: Locale) {
  cleanup();
  setMockPersona('anonymous');
  const visited: string[] = [];
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[address]}>
            <AppRoutes />
            <LocationProbe visited={visited} />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  return { ...view, visited };
}

afterEach(() => {
  cleanup();
});

describe('the sign-in problem page', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];
    for (const reason of REASONS) {
      const want = copy[reason];
      it(`TestAUTH01_ARefusedSignInSaysWhy_${reason}_${locale}`, async () => {
        const { visited } = renderProblem(
          `/sign-in-problem?reason=${reason}&request=${REQUEST_ID}`,
          locale,
        );
        const page = await screen.findByTestId('sign-in-problem-page');
        expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(want.title);
        expect(screen.getByTestId('sign-in-problem-body').textContent).toBe(want.body);
        expect(screen.getByTestId('sign-in-problem-reference').textContent).toBe(
          copy.reference,
        );
        if (want.help) {
          expect(screen.getByTestId('sign-in-problem-help').textContent).toBe(copy.help);
        } else {
          expect(screen.queryByTestId('sign-in-problem-help')).toBeNull();
        }
        if (want.next === null) {
          expect(screen.queryByTestId('sign-in-problem-next')).toBeNull();
        } else {
          const next = screen.getByTestId('sign-in-problem-next');
          expect(next.textContent).toBe(want.next[0]);
          expect(next.getAttribute('href')).toBe(want.next[1]);
        }
        await waitFor(() => expect(document.title).toBe(copy.pageTitle));
        // Nobody has to sign in to read why their sign-in was refused.
        expect(visited.every((path) => path === '/sign-in-problem')).toBe(true);
        expect(page.textContent).not.toContain('reason=');
      });
    }

    it(`TestAUTH01_AnUnknownSignInProblemGetsTheGeneralAnswer_${locale}`, async () => {
      for (const address of [
        '/sign-in-problem',
        '/sign-in-problem?reason=something_new',
        '/sign-in-problem?reason=toString',
        '/sign-in-problem?reason=__proto__',
      ]) {
        renderProblem(address, locale);
        await screen.findByTestId('sign-in-problem-page');
        expect(screen.getByRole('heading', { level: 1 }).textContent, address).toBe(
          copy.unknown.title,
        );
        expect(screen.getByTestId('sign-in-problem-body').textContent, address).toBe(
          copy.unknown.body,
        );
        const next = screen.getByTestId('sign-in-problem-next');
        expect(next.textContent, address).toBe(copy.unknown.next[0]);
        expect(next.getAttribute('href'), address).toBe(copy.unknown.next[1]);
        expect(screen.queryByTestId('sign-in-problem-reference'), address).toBeNull();
      }
    });
  }

  it('TestAUTH01_TheProblemPageShowsOnlyARequestIDAsTheReference', async () => {
    for (const request of [
      'not-a-request-id',
      `${REQUEST_ID}x`,
      '<b>support</b>',
      'Call 555-0100 for help',
    ]) {
      renderProblem(
        `/sign-in-problem?reason=not_finished&request=${encodeURIComponent(request)}`,
        'en',
      );
      const page = await screen.findByTestId('sign-in-problem-page');
      expect(screen.queryByTestId('sign-in-problem-reference'), request).toBeNull();
      expect(page.textContent, request).not.toContain(request);
    }
  });

  it('TestAUTH01_TheClosedAccountPageAsksForNoMemberRead', async () => {
    let memberReads = 0;
    server.use(
      http.get('/api/v1/member/me', () => {
        memberReads += 1;
        return HttpResponse.json({}, { status: 401 });
      }),
    );
    renderProblem(`/sign-in-problem?reason=closed&request=${REQUEST_ID}`, 'en');
    await screen.findByTestId('sign-in-problem-help');
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(memberReads).toBe(0);
  });

  it('TestAUTH01_TheSignInProblemPageIsAccessible', async () => {
    const { container } = renderProblem(
      `/sign-in-problem?reason=unavailable&request=${REQUEST_ID}`,
      'zh-TW',
    );
    await screen.findByTestId('sign-in-problem-page');
    await assertAccessible(container);
  });
});
