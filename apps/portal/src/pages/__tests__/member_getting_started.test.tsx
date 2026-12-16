import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import { AppRoutes } from '../../App';
import { type MemberSelf } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  MEMBER_SYSTEMS,
  NETBIRD_INSTALL_PAGES,
  netbirdUpCommand,
  shellWord,
  systemFromBrowser,
  type MemberSystem,
} from '../../lib/memberSystem';
import { buildMemberSelfForPersona } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The setup guide gives each system its own steps from NetBird's own apps
// (§7.3), starts on the system this browser runs on and numbers each step once.

const ADDRESS = 'https://vpn-mgmt.example.net:8443';

const AGENTS = {
  windows:
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36',
  macos:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15',
  linux: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0',
  ios: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1',
  android:
    'Mozilla/5.0 (Linux; Android 15; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Mobile Safari/537.36',
  chromeos:
    'Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36',
} as const;

function withConnection(managementUrl: string | null): MemberSelf {
  const me = buildMemberSelfForPersona('member_active');
  if (managementUrl === null) {
    delete me.connection;
  } else {
    me.connection = { management_url: managementUrl, support_email: null };
  }
  return me;
}

function renderGuide(locale: Locale, me: MemberSelf, userAgent: string) {
  cleanup();
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(userAgent);
  setMockPersona('member_active');
  server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/member/getting-started']}>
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

// A phrase only that system's steps use, in each language.
const OWN_PHRASE: Record<Locale, Record<MemberSystem, string>> = {
  en: {
    windows: 'taskbar tray',
    macos: 'menu bar',
    linux: 'netbird networks list',
    ios: 'App Store',
    android: 'Google Play',
  },
  'zh-TW': {
    windows: '工作列通知區域',
    macos: '選單列',
    linux: 'netbird networks list',
    ios: 'App Store',
    android: 'Google Play',
  },
};

describe('Member setup guide steps for each system (§7.3)', () => {
  it('TestMEM01_SystemFromTheBrowser', () => {
    expect(systemFromBrowser({ userAgent: AGENTS.windows })).toBe('windows');
    expect(systemFromBrowser({ userAgent: AGENTS.macos, maxTouchPoints: 0 })).toBe(
      'macos',
    );
    expect(systemFromBrowser({ userAgent: AGENTS.linux })).toBe('linux');
    expect(systemFromBrowser({ userAgent: AGENTS.ios })).toBe('ios');
    expect(systemFromBrowser({ userAgent: AGENTS.android })).toBe('android');
    // An iPad asking for desktop pages names itself a Mac but has a touch screen.
    expect(systemFromBrowser({ userAgent: AGENTS.macos, maxTouchPoints: 5 })).toBe('ios');
    // The guide has no steps for ChromeOS, and an unknown browser picks nothing.
    expect(systemFromBrowser({ userAgent: AGENTS.chromeos })).toBeNull();
    expect(systemFromBrowser({ userAgent: 'SomeBot/1.0' })).toBeNull();
    expect(systemFromBrowser({})).toBeNull();
    // The browser's own platform name wins over the agent string.
    expect(
      systemFromBrowser({
        userAgent: AGENTS.linux,
        userAgentData: { platform: 'Windows' },
      }),
    ).toBe('windows');
    expect(
      systemFromBrowser({
        userAgent: AGENTS.linux,
        userAgentData: { platform: 'Chrome OS' },
      }),
    ).toBeNull();
  });

  it('TestMEM01_LinuxCommandQuotesOnlyAnUnusualAddress', () => {
    expect(netbirdUpCommand(ADDRESS)).toBe(
      'netbird up --management-url https://vpn-mgmt.example.net:8443',
    );
    expect(shellWord("https://vpn.example.net/a b'c")).toBe(
      "'https://vpn.example.net/a b'\\''c'",
    );
    expect(shellWord('https://vpn.example.net/$(id)')).toBe(
      "'https://vpn.example.net/$(id)'",
    );
  });

  for (const locale of ['en', 'zh-TW'] as const) {
    it(`TestMEM01_EachSystemGetsItsOwnSteps_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderGuide(locale, withConnection(ADDRESS), AGENTS.chromeos);
      await screen.findByTestId('management-url-code');

      // Nothing picked: the guide asks which system before showing steps.
      expect(screen.getByTestId('os-platform-select')).toHaveValue('');
      expect(screen.getByTestId('os-unknown')).toBeInTheDocument();
      expect(screen.queryByTestId('os-picked-from-browser')).not.toBeInTheDocument();
      await assertAccessible(container);

      for (const system of MEMBER_SYSTEMS) {
        await user.selectOptions(screen.getByTestId('os-platform-select'), system);
        const steps = screen.getByTestId(`setup-steps-${system}`);
        const items = within(steps).getAllByRole('listitem');
        expect(items).toHaveLength(4);
        for (const item of items) {
          // The list numbers each step; the text does not number it again.
          expect(item.textContent ?? '').not.toMatch(/^\s*\d/);
        }
        expect(steps).toHaveTextContent(OWN_PHRASE[locale][system]);
        for (const other of MEMBER_SYSTEMS) {
          if (
            other !== system &&
            OWN_PHRASE[locale][other] !== OWN_PHRASE[locale][system]
          ) {
            expect(steps).not.toHaveTextContent(OWN_PHRASE[locale][other]);
          }
        }

        const link = within(items[0] as HTMLElement).getByTestId(
          'netbird-install-page-link',
        );
        expect(link).toHaveAttribute('href', NETBIRD_INSTALL_PAGES[system]);
        expect(link).toHaveAttribute('target', '_blank');
        expect(link.getAttribute('rel') ?? '').toContain('noopener');

        if (system === 'android') {
          expect(screen.getByTestId('android-private-dns-warning')).toBeInTheDocument();
        } else {
          expect(
            screen.queryByTestId('android-private-dns-warning'),
          ).not.toBeInTheDocument();
        }
        if (system === 'linux') {
          expect(screen.getByTestId('linux-command-code')).toHaveTextContent(
            `netbird up --management-url ${ADDRESS}`,
          );
        } else {
          expect(screen.queryByTestId('linux-command')).not.toBeInTheDocument();
        }
        expect(screen.getByTestId('app-labels-note')).toBeInTheDocument();
        expect(screen.queryByTestId('os-unknown')).not.toBeInTheDocument();
        await assertAccessible(container);
      }
    }, 30000);
  }

  for (const [locale, hint] of [
    [
      'en',
      'Picked from this browser. Choose another system if you are setting up a different device.',
    ],
    ['zh-TW', '已依這個瀏覽器選好系統。若要設定其他裝置，請改選該裝置的系統。'],
  ] as const) {
    it(`TestMEM01_GuideStartsOnTheBrowsersSystem_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderGuide(locale, withConnection(ADDRESS), AGENTS.ios);
      await screen.findByTestId('management-url-code');

      const select = screen.getByTestId('os-platform-select');
      expect(select).toHaveValue('ios');
      expect(screen.getByTestId('os-picked-from-browser')).toHaveTextContent(hint);
      expect(select).toHaveAttribute('aria-describedby', 'os-picked-from-browser');
      expect(screen.getByTestId('setup-steps-ios')).toHaveTextContent('App Store');
      expect(screen.queryByTestId('os-unknown')).not.toBeInTheDocument();
      await assertAccessible(container);

      // Setting up another device: the hint goes, the steps follow the choice.
      await user.selectOptions(select, 'android');
      expect(screen.queryByTestId('os-picked-from-browser')).not.toBeInTheDocument();
      expect(select).not.toHaveAttribute('aria-describedby');
      expect(screen.getByTestId('setup-steps-android')).toHaveTextContent('Google Play');
      expect(screen.getByTestId('android-private-dns-warning')).toBeInTheDocument();
    });
  }

  it('TestMEM01_LinuxCommandCopiesTheOperatorsAddress', async () => {
    const user = userEvent.setup();
    renderGuide('en', withConnection(ADDRESS), AGENTS.linux);
    expect(await screen.findByTestId('linux-command-code')).toHaveTextContent(
      `netbird up --management-url ${ADDRESS}`,
    );
    await user.click(screen.getByTestId('copy-linux-command-btn'));
    expect(await navigator.clipboard.readText()).toBe(
      `netbird up --management-url ${ADDRESS}`,
    );
    expect(screen.getByTestId('copy-linux-command-btn')).toHaveTextContent(
      'Copied to clipboard',
    );
    expect(screen.queryByTestId('copy-linux-command-failed')).not.toBeInTheDocument();
  });

  for (const [locale, failed] of [
    [
      'en',
      'Copying did not work in this browser. Select the command above and copy it yourself.',
    ],
    ['zh-TW', '這個瀏覽器無法自動複製。請選取上方的指令後自行複製。'],
  ] as const) {
    it(`TestMEM01_ARefusedCommandCopySaysToCopyItByHand_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderGuide(locale, withConnection(ADDRESS), AGENTS.linux);
      await screen.findByTestId('linux-command-code');
      vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
        new Error('denied by the browser'),
      );
      await user.click(screen.getByTestId('copy-linux-command-btn'));
      expect(await screen.findByTestId('copy-linux-command-failed')).toHaveTextContent(
        failed,
      );
      expect(screen.getByTestId('linux-command-code')).toHaveTextContent(ADDRESS);
      await assertAccessible(container);
    }, 20000);
  }

  for (const [locale, missing] of [
    ['en', 'The command appears here once the server address is available.'],
    ['zh-TW', '取得伺服器網址後，指令會顯示在這裡。'],
  ] as const) {
    it(`TestMEM01_LinuxWithoutAnAddressShowsNoCommand_${locale}`, async () => {
      const { container } = renderGuide(locale, withConnection(null), AGENTS.linux);
      expect(await screen.findByTestId('linux-command-missing')).toHaveTextContent(
        missing,
      );
      expect(screen.queryByTestId('linux-command-code')).not.toBeInTheDocument();
      expect(screen.queryByTestId('copy-linux-command-btn')).not.toBeInTheDocument();
      expect(screen.getByTestId('member-getting-started-page')).not.toHaveTextContent(
        'example.com',
      );
      await assertAccessible(container);
    });
  }
});
