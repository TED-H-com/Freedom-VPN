import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import React, { useEffect } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { sessionRoleForPath } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider, type MockPersona } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { buildPersonaSession } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The start address waits for the sign-in check before it sends the reader on.
// A signed-in administrator goes to the administrator pages and everyone else
// to the member pages, so a member who opens the bare address is never sent to
// the administrator sign-in, which control refuses for an account without the
// administrator claim.

const LOCALES: ReadonlyArray<readonly [Locale, Record<TranslationKey, string>]> = [
  ['zh-TW', zhTW],
  ['en', en],
];

function LocationProbe({ visited }: { visited: string[] }): React.ReactElement {
  const location = useLocation();
  useEffect(() => {
    visited.push(location.pathname);
  }, [location.pathname, visited]);
  return <span data-testid="location-probe">{location.pathname}</span>;
}

function renderStart(persona: MockPersona, locale: Locale = 'zh-TW') {
  cleanup();
  setMockPersona(persona);
  const visited: string[] = [];
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/']}>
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

describe('the start address', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestAUTH01_TheStartAddressWaitsForTheSignInCheck_${locale}`, async () => {
      let release: () => void = () => undefined;
      const gate = new Promise<void>((resolve) => {
        release = resolve;
      });
      const askedRoles: Array<string | null> = [];
      server.use(
        http.get('/auth/session', async ({ request }) => {
          askedRoles.push(new URL(request.url).searchParams.get('role'));
          await gate;
          return HttpResponse.json(buildPersonaSession('member_active'), {
            headers: { 'Cache-Control': 'no-store' },
          });
        }),
      );
      const { visited } = renderStart('member_active', locale);

      const waiting = await screen.findByTestId('session-check-in-progress');
      expect(waiting).toHaveTextContent(dict['auth.loadingSession']);
      expect(screen.getByTestId('location-probe')).toHaveTextContent(/^\/$/);

      release();
      expect(
        await screen.findByTestId('member-service-page', undefined, { timeout: 10000 }),
      ).toBeInTheDocument();
      expect(screen.getByTestId('location-probe')).toHaveTextContent('/member');
      expect(screen.queryByTestId('role-guard-forbidden')).toBeNull();
      expect(visited).not.toContain('/admin');
      // With both roles signed in, control refuses a check that names neither.
      expect(askedRoles[0]).toBe('member');
    }, 20000);
  }

  it('TestAUTH01_AVisitorWhoIsNotSignedInGetsTheMemberSignIn', async () => {
    const { container, visited } = renderStart('anonymous');

    const prompt = await screen.findByTestId('auth-anonymous-prompt');
    expect(prompt).toHaveTextContent(zhTW['auth.anonymous.title']);
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/member');
    expect(screen.getByTestId('login-redirect-btn')).toHaveAttribute(
      'href',
      '/auth/login?return_to=%2Fmember',
    );
    expect(visited).not.toContain('/admin');
    await assertAccessible(container);
  });

  it('TestAUTH01_ASignedInAdministratorGoesToTheAdministratorPages', async () => {
    const { visited } = renderStart('admin');

    expect(await screen.findByTestId('admin-overview-page')).toBeInTheDocument();
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/admin');
    expect(visited).not.toContain('/member');
  });

  it('TestAUTH01_ASignedInMemberGoesToTheMemberPages', async () => {
    const { visited } = renderStart('member_active');

    expect(await screen.findByTestId('member-service-page')).toBeInTheDocument();
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/member');
    expect(visited).not.toContain('/admin');
  });

  it('TestAUTH01_AFailedSignInCheckAtTheStartAddressOffersARetry', async () => {
    server.use(
      http.get('/auth/session', () =>
        HttpResponse.json(
          {
            error: {
              code: 'DEPENDENCY_UNAVAILABLE',
              message: 'Session store unavailable.',
              request_id: 'req-session-503',
              retryable: true,
            },
          },
          { status: 503 },
        ),
      ),
    );
    const { visited } = renderStart('member_active');

    expect(await screen.findByTestId('auth-session-check-failed')).toBeInTheDocument();
    expect(screen.getByTestId('auth-session-check-error-retry-btn')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId('location-probe')).toHaveTextContent('/member'),
    );
    expect(screen.queryByTestId('auth-anonymous-prompt')).toBeNull();
    expect(visited).not.toContain('/admin');
  });
});

describe('the role a sign-in check asks for', () => {
  it('TestAUTH01_TheStartAddressAsksForTheMemberSession', () => {
    expect(sessionRoleForPath('/')).toBe('member');
    expect(sessionRoleForPath('')).toBe('member');
    expect(sessionRoleForPath('/member')).toBe('member');
    expect(sessionRoleForPath('/member/devices')).toBe('member');
    expect(sessionRoleForPath('/admin')).toBe('admin');
    expect(sessionRoleForPath('/admin/nodes/abc')).toBe('admin');
    expect(sessionRoleForPath('/administrator')).toBeUndefined();
    expect(sessionRoleForPath('/no-such-page')).toBeUndefined();
  });
});
