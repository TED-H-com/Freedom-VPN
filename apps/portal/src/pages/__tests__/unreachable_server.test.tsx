import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { FreedomVpnApiClient, NetworkError, parseApiError } from '../../api';
import { AppRoutes } from '../../App';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { SessionProvider, type MockPersona } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §18: a request that gets no answer says so in the chosen language. The
// browser's own text is often English and names no cause the reader can act
// on, so it only appears under the technical details, and a reference shows
// only when the server sent one.

const LOCALES: ReadonlyArray<readonly [Locale, Record<TranslationKey, string>]> = [
  ['zh-TW', zhTW],
  ['en', en],
];

function renderAt(path: string, persona: MockPersona, locale: Locale = 'zh-TW') {
  cleanup();
  setMockPersona(persona);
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

function renderAlert(error: unknown, locale: Locale) {
  cleanup();
  return render(
    <I18nProvider initialLocale={locale}>
      <ApiErrorAlert error={error} testId="probe" />
    </I18nProvider>,
  );
}

describe('a request with no answer', () => {
  it('Test18_TheClientNamesARequestThatGotNoAnswer', async () => {
    server.use(http.get('/api/v1/admin/fleet-config', () => HttpResponse.error()));
    const client = new FreedomVpnApiClient();

    const failure = await client.getFleetConfig().catch((err: unknown) => err);
    expect(failure).toBeInstanceOf(NetworkError);
  });

  it('Test18_ACancelledRequestStaysCancelled', async () => {
    const controller = new AbortController();
    controller.abort();
    // The browser rejects a cancelled request with an AbortError.
    const client = new FreedomVpnApiClient({
      fetchImpl: () =>
        Promise.reject(new DOMException('The operation was aborted.', 'AbortError')),
    });

    const failure = await client
      .request({ method: 'GET', path: '/admin/fleet-config', signal: controller.signal })
      .catch((err: unknown) => err);
    expect(failure).not.toBeInstanceOf(NetworkError);
    expect((failure as Error).name).toBe('AbortError');
  });

  for (const [locale, dict] of LOCALES) {
    it(`Test18_NoAnswerIsNamedInTheChosenLanguage_${locale}`, async () => {
      const { container } = renderAlert(
        new NetworkError(new TypeError('Failed to fetch')),
        locale,
      );

      expect(screen.getByTestId('probe-message')).toHaveTextContent(
        dict['api.error.unreachable'],
      );
      // No answer carries no reference and no server code.
      expect(screen.queryByTestId('probe-request-id')).toBeNull();
      expect(screen.queryByTestId('probe-code')).toBeNull();
      expect(screen.getByTestId('probe-message')).not.toHaveTextContent(
        'Failed to fetch',
      );
      expect(screen.getByTestId('probe-browser-message')).toHaveTextContent(
        'Failed to fetch',
      );
      await assertAccessible(container);
    });

    it(`Test18_AnUnexpectedFailureIsNamedInTheChosenLanguage_${locale}`, () => {
      renderAlert(new Error('x is undefined'), locale);

      expect(screen.getByTestId('probe-message')).toHaveTextContent(
        dict['api.error.unexpected'],
      );
      expect(screen.queryByTestId('probe-request-id')).toBeNull();
      expect(screen.getByTestId('probe-browser-message')).toHaveTextContent(
        'x is undefined',
      );
    });
  }

  it('Test18_AReferenceShowsOnlyWhenTheServerSentOne', () => {
    renderAlert(parseApiError(502, '<html>Bad gateway</html>'), 'en');
    expect(screen.queryByTestId('probe-request-id')).toBeNull();
    expect(screen.getByTestId('probe-code')).toBeInTheDocument();

    renderAlert(
      parseApiError(503, {
        error: {
          code: 'DEPENDENCY_UNAVAILABLE',
          message: 'Database unavailable.',
          request_id: 'req-503-a',
          retryable: true,
        },
      }),
      'en',
    );
    expect(screen.getByTestId('probe-request-id')).toHaveTextContent('req-503-a');
    expect(screen.queryByTestId('probe-browser-message')).toBeNull();
  });
});

describe('pages when the server cannot be reached', () => {
  it('Test18_SettingsPageSaysItCouldNotLoadAndLoadsOnRetry', async () => {
    const user = userEvent.setup();
    server.use(http.get('/api/v1/admin/fleet-config', () => HttpResponse.error()));
    renderAt('/admin/settings', 'admin');

    expect(
      await screen.findByTestId('fleet-config-load-error-message'),
    ).toHaveTextContent(zhTW['api.error.unreachable']);

    server.resetHandlers();
    await user.click(screen.getByTestId('fleet-config-load-error-retry-btn'));
    expect(await screen.findByTestId('admin-settings-page')).toBeInTheDocument();
  });

  it('Test18_SettingsSaveWithNoAnswerSaysItDidNotFinish', async () => {
    const user = userEvent.setup();
    renderAt('/admin/settings', 'admin', 'en');
    await screen.findByTestId('admin-settings-page');
    server.use(http.put('/api/v1/admin/fleet-config', () => HttpResponse.error()));

    const seconds = screen.getByTestId('fleet-config-lease-seconds-input');
    await user.clear(seconds);
    await user.type(seconds, '3600');
    await user.type(
      screen.getByTestId('fleet-config-reason-input'),
      'Shorter offline window',
    );
    await user.click(screen.getByTestId('fleet-config-submit-btn'));

    expect(await screen.findByTestId('fleet-config-api-error-message')).toHaveTextContent(
      en['api.error.unreachable'],
    );
    expect(screen.queryByTestId('fleet-config-saved-banner')).toBeNull();
  });

  it('Test18_GettingStartedSaysItCouldNotLoadAndLoadsOnRetry', async () => {
    const user = userEvent.setup();
    server.use(http.get('/api/v1/member/me', () => HttpResponse.error()));
    renderAt('/member/getting-started', 'member_active');

    expect(
      await screen.findByTestId('member-getting-started-error-message'),
    ).toHaveTextContent(zhTW['api.error.unreachable']);
    expect(screen.queryByText(zhTW['member.gettingStarted.loading'])).toBeNull();

    server.resetHandlers();
    await user.click(screen.getByTestId('member-getting-started-error-retry-btn'));
    expect(await screen.findByTestId('no-kill-switch-disclosure')).toBeInTheDocument();
  });

  it('Test18_AGroupCreateWithNoAnswerKeepsItsKeySoARetryReplaysIt', async () => {
    const user = userEvent.setup();
    const keys: string[] = [];
    let answered = false;
    server.use(
      http.post('/api/v1/admin/groups', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key') ?? '');
        if (!answered) {
          answered = true;
          return HttpResponse.error();
        }
        return undefined;
      }),
    );
    renderAt('/admin/groups', 'admin');
    await screen.findByTestId('admin-groups-page');

    await user.type(screen.getByTestId('group-code-input'), 'night-shift');
    await user.type(screen.getByTestId('group-name-input'), 'Night shift');
    await user.click(screen.getByTestId('group-create-submit-btn'));
    expect(await screen.findByTestId('groups-error-message')).toHaveTextContent(
      zhTW['api.error.unreachable'],
    );

    await user.click(screen.getByTestId('group-create-submit-btn'));
    await waitFor(() => expect(keys).toHaveLength(2));
    expect(keys[0]).not.toBe('');
    expect(keys[1]).toBe(keys[0]);
  });
});

describe('signing in and out when the server cannot be reached', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestAUTH01_ASignInCheckWithNoAnswerDoesNotAskToSignIn_${locale}`, async () => {
      const user = userEvent.setup();
      server.use(http.get('/auth/session', () => HttpResponse.error()));
      const { container } = renderAt('/member', 'member_active', locale);

      const panel = await screen.findByTestId('auth-session-check-failed');
      expect(panel).toHaveTextContent(dict['auth.sessionCheckFailed.title']);
      expect(screen.getByTestId('auth-session-check-error-message')).toHaveTextContent(
        dict['api.error.unreachable'],
      );
      expect(screen.queryByTestId('auth-anonymous-prompt')).toBeNull();
      await assertAccessible(container);

      server.resetHandlers();
      await user.click(screen.getByTestId('auth-session-check-error-retry-btn'));
      await waitFor(() =>
        expect(screen.queryByTestId('auth-session-check-failed')).toBeNull(),
      );
      expect(screen.queryByTestId('auth-anonymous-prompt')).toBeNull();
    });
  }

  it('TestAUTH01_ASignInCheckTheServerFailsDoesNotAskToSignIn', async () => {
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
    renderAt('/admin', 'admin');

    expect(await screen.findByTestId('auth-session-check-failed')).toBeInTheDocument();
    expect(screen.getByTestId('auth-session-check-error-request-id')).toHaveTextContent(
      'req-session-503',
    );
    expect(screen.queryByTestId('auth-anonymous-prompt')).toBeNull();
  });

  it('TestAUTH01_ARefusedSignInStillAsksToSignIn', async () => {
    server.use(
      http.get('/auth/session', () =>
        HttpResponse.json(
          {
            error: {
              code: 'UNAUTHENTICATED',
              message: 'Session expired.',
              request_id: 'req-session-401',
              retryable: false,
            },
          },
          { status: 401 },
        ),
      ),
    );
    renderAt('/admin', 'admin');

    expect(await screen.findByTestId('auth-anonymous-prompt')).toBeInTheDocument();
    expect(screen.queryByTestId('auth-session-check-failed')).toBeNull();
  });

  it('TestAUTH01_ASignOutThatDidNotFinishSaysYouAreStillSignedIn', async () => {
    const user = userEvent.setup();
    renderAt('/admin', 'admin');
    await screen.findByTestId('admin-overview-page');
    server.use(http.post('/auth/logout', () => HttpResponse.error()));

    await user.click(screen.getByTestId('logout-btn'));
    const notice = await screen.findByTestId('logout-failed');
    expect(notice).toHaveTextContent(zhTW['app.logoutFailed']);
    expect(screen.getByTestId('logout-error-message')).toHaveTextContent(
      zhTW['api.error.unreachable'],
    );
    expect(screen.getByTestId('admin-overview-page')).toBeInTheDocument();

    server.resetHandlers();
    await user.click(screen.getByTestId('logout-error-retry-btn'));
    expect(await screen.findByTestId('auth-anonymous-prompt')).toBeInTheDocument();
    expect(screen.queryByTestId('logout-failed')).toBeNull();
  });
});
