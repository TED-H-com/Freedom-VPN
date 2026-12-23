import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { AppRoutes } from '../../App';
import { type MemberSelf } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { buildMemberSelfForPersona } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A member is told the operator's own NetBird management address and contact
// address from MemberSelf.connection (contract revision 17), never an example.
function withConnection(connection: MemberSelf['connection']): MemberSelf {
  const me = buildMemberSelfForPersona('member_active');
  if (connection === undefined) {
    delete me.connection;
  } else {
    me.connection = connection;
  }
  return me;
}

function renderPage(
  path: string,
  locale: Locale,
  me: MemberSelf,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  cleanup();
  setMockPersona('member_active');
  server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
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

afterEach(() => {
  vi.restoreAllMocks();
  cleanup();
});

describe('Member connection details (§7.3, §9.4)', () => {
  it('TestMEM01_GettingStartedShowsTheOperatorsManagementAddress', async () => {
    const user = userEvent.setup();
    const me = withConnection({
      management_url: 'https://vpn-mgmt.example.net:8443',
      support_email: null,
    });
    renderPage('/member/getting-started', 'en', me);
    const code = await screen.findByTestId('management-url-code');
    expect(code).toHaveTextContent('https://vpn-mgmt.example.net:8443');
    expect(screen.queryByTestId('management-url-missing')).not.toBeInTheDocument();
    expect(screen.getByTestId('member-getting-started-page')).not.toHaveTextContent(
      'netbird.vpn.example.com',
    );

    await user.click(screen.getByTestId('copy-mgmt-url-btn'));
    expect(await navigator.clipboard.readText()).toBe(
      'https://vpn-mgmt.example.net:8443',
    );
    expect(screen.getByTestId('copy-mgmt-url-btn')).toHaveTextContent(
      'Copied to clipboard',
    );
    expect(screen.queryByTestId('copy-mgmt-url-failed')).not.toBeInTheDocument();
  });

  for (const [locale, copy, failed] of [
    [
      'en',
      'Copy server address',
      'Copying did not work in this browser. Select the address above and copy it yourself.',
    ],
    ['zh-TW', '複製伺服器網址', '這個瀏覽器無法自動複製。請選取上方的網址後自行複製。'],
  ] as const) {
    it(`TestMEM01_ARefusedCopySaysToCopyTheAddressByHand_${locale}`, async () => {
      const user = userEvent.setup();
      vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
        new Error('denied by the browser'),
      );
      const { container } = renderPage(
        '/member/getting-started',
        locale,
        withConnection({
          management_url: 'https://vpn-mgmt.example.net:8443',
          support_email: null,
        }),
      );
      await screen.findByTestId('management-url-code');
      await user.click(screen.getByTestId('copy-mgmt-url-btn'));
      expect(await screen.findByTestId('copy-mgmt-url-failed')).toHaveTextContent(failed);
      expect(screen.getByTestId('copy-mgmt-url-btn')).toHaveTextContent(copy);
      expect(screen.getByTestId('management-url-code')).toHaveTextContent(
        'https://vpn-mgmt.example.net:8443',
      );
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, missing] of [
    [
      'en',
      'The server address is not available yet. Please ask the team that runs this service for it.',
    ],
    ['zh-TW', '目前尚無法取得伺服器網址，請向營運此服務的團隊索取。'],
  ] as const) {
    it(`TestMEM01_GettingStartedWithoutAnAddressSaysToAsk_${locale}`, async () => {
      const { container } = renderPage(
        '/member/getting-started',
        locale,
        withConnection(undefined),
      );
      expect(await screen.findByTestId('management-url-missing')).toHaveTextContent(
        missing,
      );
      expect(screen.queryByTestId('management-url-code')).not.toBeInTheDocument();
      expect(screen.queryByTestId('copy-mgmt-url-btn')).not.toBeInTheDocument();
      // The page body only: the header shows the signed-in member's own address.
      expect(screen.getByTestId('member-getting-started-page')).not.toHaveTextContent(
        'example.com',
      );
      await assertAccessible(container);
    });
  }

  for (const [locale, withEmail, withoutEmail] of [
    [
      'en',
      'send only its site name to help@vpn.example.net so the team that runs this service can review it.',
      'send only its site name to the team that runs this service so they can review it.',
    ],
    [
      'zh-TW',
      '請只把網站名稱寄到 help@vpn.example.net，讓營運此服務的團隊審核。',
      '請只把網站名稱告訴營運此服務的團隊，讓他們審核。',
    ],
  ] as const) {
    it(`TestMEM01_WebProtectionNamesTheOperatorsContactAddress_${locale}`, async () => {
      renderPage(
        '/member/dns-protection',
        locale,
        withConnection({
          management_url: 'https://vpn-mgmt.example.net',
          support_email: 'help@vpn.example.net',
        }),
      );
      await waitFor(() =>
        expect(screen.getByTestId('dns-false-positive-body')).toHaveTextContent(
          withEmail,
        ),
      );
    });

    it(`TestMEM01_WebProtectionWithoutAContactAddressNamesTheTeam_${locale}`, async () => {
      for (const connection of [
        undefined,
        { management_url: 'https://vpn-mgmt.example.net', support_email: null },
      ]) {
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        renderPage('/member/dns-protection', locale, withConnection(connection), client);
        const page = await screen.findByTestId('member-dns-protection-page');
        // The text is checked once the member read has answered, not while it loads.
        await waitFor(() => {
          const reads = client.getQueryCache().findAll({ queryKey: ['member', 'me'] });
          expect(reads.length).toBeGreaterThan(0);
          expect(reads.every((q) => q.state.status === 'success')).toBe(true);
        });
        expect(screen.getByTestId('dns-false-positive-body')).toHaveTextContent(
          withoutEmail,
        );
        expect(page).not.toHaveTextContent('example.com');
      }
    });
  }
});
