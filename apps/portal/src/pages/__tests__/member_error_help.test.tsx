import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AppRoutes } from '../../App';
import { errorAsksForHelp } from '../../api';
import { ErrorBoundary } from '../../components/common/ErrorBoundary';
import { SessionProvider, useSession } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { buildMemberSelfForPersona } from '../../mocks/data';
import { setMockPersona, type MockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

// A failure on the server's side, or an answer the portal cannot read, tells
// the reader to ask for help. A member is told where: the operator's address
// as a mail link, or the team that runs the service. A refusal that says what
// to change, a server that could not be reached, and the admin console carry
// no help line.

const ADDRESS = 'help@vpn.example.net';
const MAILTO = 'mailto:help@vpn.example.net';
const REFERENCE = 'b7c1a7e2-3f4d-4e5a-9b6c-7d8e9f0a1b2c';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    internal:
      'Something went wrong on our side. Try again later, and if it keeps happening, ask for help and give the reference number.',
    unknownCode:
      'This could not be completed. Try again later, and if it keeps happening, ask for help and give the reference number.',
    reference: `Reference: ${REFERENCE}`,
    withAddress: `For help, write to ${ADDRESS}.`,
    withoutAddress: 'For help, ask the team that runs this service.',
    screenBroke:
      'Try again. If it keeps happening, reload the page, and ask for help if that does not fix it.',
  },
  'zh-TW': {
    internal: '系統發生錯誤，請稍後再試；若仍無法完成，請在尋求協助時附上參考編號。',
    unknownCode: '操作無法完成，請稍後再試；若仍無法完成，請在尋求協助時附上參考編號。',
    reference: `參考編號：${REFERENCE}`,
    withAddress: `如需協助，請寄電子郵件至 ${ADDRESS}。`,
    withoutAddress: '如需協助，請洽詢營運此服務的團隊。',
    screenBroke: '請再試一次。若持續發生，請重新整理頁面；若仍無法解決，請尋求協助。',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function failure(code: string, status: number) {
  return () =>
    HttpResponse.json(
      {
        error: {
          code,
          message: 'Server-side failure.',
          request_id: REFERENCE,
          retryable: false,
          details: {},
        },
      },
      { status },
    );
}

function memberWithAddress() {
  const me = buildMemberSelfForPersona('member_active');
  me.connection = {
    management_url: 'https://vpn-mgmt.example.net',
    support_email: ADDRESS,
  };
  return me;
}

function renderAt(path: string, locale: Locale, persona: MockPersona) {
  cleanup();
  setMockPersona(persona);
  return render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
        })
      }
    >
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

function expectAddressLink(element: HTMLElement): void {
  const link = within(element).getByRole('link', { name: ADDRESS });
  expect(link).toHaveAttribute('href', MAILTO);
}

describe('TestMEM01_WhichFailuresAskForHelp', () => {
  it('asks for help after a failure on the server side or an unknown code', () => {
    expect(errorAsksForHelp('INTERNAL_ERROR')).toBe(true);
    expect(errorAsksForHelp('A_CODE_THIS_PORTAL_DOES_NOT_KNOW')).toBe(true);
  });

  it('says what to do instead after a refusal or a busy service', () => {
    for (const code of [
      'VALIDATION_FAILED',
      'STATE_CONFLICT',
      'RATE_LIMITED',
      'DEPENDENCY_UNAVAILABLE',
      'FORBIDDEN',
    ]) {
      expect(errorAsksForHelp(code), code).toBe(false);
    }
  });
});

describe.each(LOCALES)('a member screen that fails (%s)', (locale: Locale) => {
  const copy = COPY[locale];

  beforeEach(() => {
    server.use(
      http.get('/api/v1/member/me', () => HttpResponse.json(memberWithAddress())),
    );
  });

  it(`TestMEM01_AServerFailureTellsAMemberWhereToGetHelp_${locale}`, async () => {
    server.use(http.get('/api/v1/member/exits', failure('INTERNAL_ERROR', 500)));
    renderAt('/member/exits', locale, 'member_active');

    const alert = await screen.findByTestId('member-exits-error');
    expect(screen.getByTestId('member-exits-error-message')).toHaveTextContent(
      copy.internal,
    );
    expect(screen.getByTestId('member-exits-error-request-id')).toHaveTextContent(
      copy.reference,
    );
    const help = await within(alert).findByTestId('member-exits-error-support');
    await waitFor(() => expect(help).toHaveTextContent(copy.withAddress));
    expectAddressLink(help);
  });

  it(`TestMEM01_AnUnknownFailureTellsAMemberWhereToGetHelp_${locale}`, async () => {
    server.use(
      http.get('/api/v1/member/exits', failure('A_CODE_THIS_PORTAL_DOES_NOT_KNOW', 500)),
    );
    renderAt('/member/exits', locale, 'member_active');

    await screen.findByTestId('member-exits-error');
    expect(screen.getByTestId('member-exits-error-message')).toHaveTextContent(
      copy.unknownCode,
    );
    const help = screen.getByTestId('member-exits-error-support');
    await waitFor(() => expect(help).toHaveTextContent(copy.withAddress));
  });

  it(`TestMEM01_AnAnswerThePortalCannotReadTellsAMemberWhereToGetHelp_${locale}`, async () => {
    server.use(
      http.get(
        '/api/v1/member/exits',
        () => new HttpResponse('<html>Bad gateway</html>', { status: 502 }),
      ),
    );
    renderAt('/member/exits', locale, 'member_active');

    await screen.findByTestId('member-exits-error');
    expect(screen.getByTestId('member-exits-error-message')).toHaveTextContent(
      copy.internal,
    );
    // The proxy's page carries no reference to give.
    expect(screen.queryByTestId('member-exits-error-request-id')).toBeNull();
    const help = screen.getByTestId('member-exits-error-support');
    await waitFor(() => expect(help).toHaveTextContent(copy.withAddress));
  });

  it(`TestMEM01_ABusyServiceOrNoAnswerNamesNoHelpLine_${locale}`, async () => {
    server.use(http.get('/api/v1/member/exits', failure('DEPENDENCY_UNAVAILABLE', 503)));
    renderAt('/member/exits', locale, 'member_active');
    await screen.findByTestId('member-exits-error');
    expect(screen.queryByTestId('member-exits-error-support')).toBeNull();

    server.use(http.get('/api/v1/member/exits', () => HttpResponse.error()));
    renderAt('/member/exits', locale, 'member_active');
    await screen.findByTestId('member-exits-error');
    expect(screen.queryByTestId('member-exits-error-support')).toBeNull();
  });

  it(`TestMEM01_AFailedMemberReadAsksTheTeamAndIsNotReadAgain_${locale}`, async () => {
    let reads = 0;
    server.use(
      http.get('/api/v1/member/me', () => {
        reads += 1;
        return failure('INTERNAL_ERROR', 500)();
      }),
    );
    renderAt('/member/service', locale, 'member_active');

    const help = await screen.findByTestId('member-service-error-support');
    expect(help).toHaveTextContent(copy.withoutAddress);
    expect(within(help).queryByRole('link')).toBeNull();
    const readsWhenShown = reads;
    // The help line must not start the failed read again: that would put the
    // page back to loading and show the failure, and read, over and over.
    await new Promise((resolve) => setTimeout(resolve, 300));
    expect(reads).toBe(readsWhenShown);
    expect(screen.getByTestId('member-service-error-support')).toBeInTheDocument();
  });
});

describe.each(LOCALES)('an admin screen that fails (%s)', (locale: Locale) => {
  it(`TestMEM01_AdminFailuresNameNoMemberHelpLine_${locale}`, async () => {
    server.use(http.get('/api/v1/admin/nodes', failure('INTERNAL_ERROR', 500)));
    renderAt('/admin/nodes', locale, 'admin');

    const alert = await screen.findByTestId('admin-nodes-error');
    expect(screen.getByTestId('admin-nodes-error-message')).toHaveTextContent(
      COPY[locale].internal,
    );
    expect(screen.queryByTestId('admin-nodes-error-support')).toBeNull();
    expect(within(alert).queryByRole('link')).toBeNull();
  });
});

function Broken(): React.ReactElement {
  throw new Error('render failed: exit list was undefined');
}

function SignedInRole(): React.ReactElement {
  const { session } = useSession();
  return <p data-testid="signed-in-role">{session?.role ?? ''}</p>;
}

function renderBrokenScreen(locale: Locale, persona: MockPersona) {
  cleanup();
  setMockPersona(persona);
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <SignedInRole />
          <ErrorBoundary>
            <Broken />
          </ErrorBoundary>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

describe.each(LOCALES)('a screen that breaks (%s)', (locale: Locale) => {
  const copy = COPY[locale];

  beforeEach(() => {
    // React reports the caught error to the console; keep test output clean.
    vi.spyOn(console, 'error').mockImplementation(() => undefined);
    server.use(
      http.get('/api/v1/member/me', () => HttpResponse.json(memberWithAddress())),
    );
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it(`TestMEM01_ABrokenScreenTellsAMemberWhereToGetHelp_${locale}`, async () => {
    renderBrokenScreen(locale, 'member_active');

    const fallback = screen.getByTestId('error-boundary-fallback');
    expect(fallback).toHaveTextContent(copy.screenBroke);
    const help = await within(fallback).findByTestId('error-boundary-support');
    await waitFor(() => expect(help).toHaveTextContent(copy.withAddress));
    expectAddressLink(help);
  });

  it(`TestMEM01_ABrokenAdminScreenNamesNoMemberHelpLine_${locale}`, async () => {
    renderBrokenScreen(locale, 'admin');

    await waitFor(() =>
      expect(screen.getByTestId('signed-in-role')).toHaveTextContent('admin'),
    );
    const fallback = screen.getByTestId('error-boundary-fallback');
    expect(fallback).toHaveTextContent(copy.screenBroke);
    expect(screen.queryByTestId('error-boundary-support')).toBeNull();
  });
});
