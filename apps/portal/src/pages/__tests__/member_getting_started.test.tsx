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
import {
  buildMemberSelfForPersona,
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
} from '../../mocks/data';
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

// Each system's last step also says how to stop using an exit, and the guide
// says what to do with a lost or replaced device (§18.5).
describe('Member setup guide: stopping an exit and replacing a device (§18.5)', () => {
  const DESKTOP_STOP: Record<Locale, string> = {
    en: 'To stop using it, open "Exit Nodes" again and deselect it.',
    'zh-TW': '若要停止使用出口，請再次開啟「Exit Nodes」並取消選取。',
  };
  const STOP_PHRASE: Record<Locale, Record<MemberSystem, string>> = {
    en: {
      windows: DESKTOP_STOP.en,
      macos: DESKTOP_STOP.en,
      linux:
        'To stop using it, deselect it under "Exit Nodes", or run "netbird networks deselect" followed by the same name.',
      ios: 'Choose None to stop using an exit.',
      android: 'Choose None to stop using an exit.',
    },
    'zh-TW': {
      windows: DESKTOP_STOP['zh-TW'],
      macos: DESKTOP_STOP['zh-TW'],
      linux:
        '若要停止使用，請在「Exit Nodes」取消選取，或執行「netbird networks deselect」加上同一個出口名稱。',
      ios: '選擇 None 即停止使用出口。',
      android: '選擇 None 即停止使用出口。',
    },
  };

  for (const locale of ['en', 'zh-TW'] as const) {
    it(`TestMEM01_EverySystemSaysHowToStopUsingAnExit_${locale}`, async () => {
      const user = userEvent.setup();
      renderGuide(locale, withConnection(ADDRESS), AGENTS.chromeos);
      await screen.findByTestId('management-url-code');

      for (const system of MEMBER_SYSTEMS) {
        await user.selectOptions(screen.getByTestId('os-platform-select'), system);
        const items = within(screen.getByTestId(`setup-steps-${system}`)).getAllByRole(
          'listitem',
        );
        expect(items).toHaveLength(4);
        // The exit is the last step, and it ends with how to stop using one.
        expect(items[3] as HTMLElement).toHaveTextContent(STOP_PHRASE[locale][system]);
        expect(items[2] as HTMLElement).not.toHaveTextContent(
          STOP_PHRASE[locale][system],
        );
      }
    }, 30000);
  }

  for (const [locale, title, body, devices] of [
    [
      'en',
      'A lost or replaced device',
      'If you lose a device or stop using it, revoke it on My Devices. It loses its VPN connection and frees its place in your device allowance. To connect a new device instead, follow the steps above on that device.',
      'My Devices',
    ],
    [
      'zh-TW',
      '裝置遺失或更換',
      '若裝置遺失或不再使用，請到「我的裝置」撤銷它。這台裝置會中斷 VPN 連線，並釋出它占用的裝置名額。要改用新裝置時，請在新裝置上依照上方步驟設定。',
      '我的裝置',
    ],
  ] as const) {
    it(`TestMEM01_ALostOrReplacedDeviceIsRevokedOnMyDevices_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderGuide(locale, withConnection(ADDRESS), AGENTS.chromeos);
      const section = await screen.findByTestId('device-replace');

      // It shows before a system is chosen: it is the same on every system.
      expect(screen.getByTestId('os-unknown')).toBeInTheDocument();
      expect(
        within(section).getByRole('heading', { level: 2, name: title }),
      ).toBeInTheDocument();
      expect(screen.getByTestId('device-replace-body')).toHaveTextContent(body);
      // The guide never says a revoked device can be authorized again.
      expect(section).not.toHaveTextContent(
        locale === 'en' ? 'authorized again' : '重新授權',
      );
      await assertAccessible(container);

      const link = within(section).getByRole('link', { name: devices });
      expect(link).toHaveAttribute('href', '/member/devices');
      await user.click(link);
      expect(await screen.findByTestId('device-quota-badge')).toBeInTheDocument();
      expect(
        screen.getByRole('heading', { level: 1, name: devices }),
      ).toBeInTheDocument();
    }, 20000);
  }
});

describe('Member setup guide: exit names in the NetBird app (§18.5)', () => {
  // The contract example exit the mocks load, and the name NetBird lists it by.
  const EXIT_ID = 'caba5aec-4b2b-432c-9512-211a7b3e96db';
  const EXIT_APP_NAME = 'fvpn-exit-525d4b183cc1becbd640b559';

  for (const [locale, body, exits] of [
    [
      'en',
      "The app lists each exit by a name that starts with fvpn-exit-, not by the exit name shown on this portal. Available Exits shows each exit's name in the app.",
      'Available Exits',
    ],
    [
      'zh-TW',
      '應用程式會以 fvpn-exit- 開頭的名稱列出各個出口，而不是本入口網站顯示的出口名稱。可用出口頁面會列出每個出口在應用程式中的名稱。',
      '可用出口',
    ],
  ] as const) {
    it(`TestEXIT02_TheGuideSaysWhereToFindEachExitsNameInTheApp_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderGuide(locale, withConnection(ADDRESS), AGENTS.linux);
      const section: HTMLElement = await screen.findByTestId('exit-names');
      expect(screen.getByTestId('exit-names-note')).toHaveTextContent(body);
      await assertAccessible(container);

      const link: HTMLElement = within(section).getByRole('link', { name: exits });
      expect(link).toHaveAttribute('href', '/member/exits');
      await user.click(link);
      const appName: HTMLElement = await screen.findByTestId(
        `member-exit-app-name-${EXIT_ID}`,
      );
      expect(appName.textContent).toBe(EXIT_APP_NAME);
    }, 20000);
  }
});

describe('Member setup checks (§18.4)', () => {
  const exit = {
    exit_id: 'caba5aec-4b2b-432c-9512-211a7b3e96db',
    display_name: 'Tokyo',
    region: 'jp-tokyo',
    availability: 'available',
    note: null,
  };
  const name = 'fvpn-exit-525d4b183cc1becbd640b559';

  for (const [locale, scope, changed] of [
    ['en', 'cannot confirm which exit', 'previous exit is missing'],
    ['zh-TW', '無法據此確認', '找不到剛才的出口'],
  ] as const) {
    it(`TestEXIT02_CopyOnlyAvailableThenRefreshAfterWithdrawal_${locale}`, async () => {
      const user = userEvent.setup();
      const unavailable = {
        ...exit,
        exit_id: '14a965bb-f6b8-435d-b4f7-c78a55ece335',
        display_name: 'Offline',
        availability: 'temporarily_unavailable',
      };
      let withdrawn = false;
      server.use(
        http.get('/api/v1/member/usage', () =>
          HttpResponse.json(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberUsage),
        ),
        http.get('/api/v1/member/exits', ({ request }) => {
          if (new URL(request.url).searchParams.get('cursor') === 'second') {
            return HttpResponse.json({
              items: withdrawn ? [] : [exit],
              next_cursor: null,
            });
          }
          return HttpResponse.json({ items: [unavailable], next_cursor: 'second' });
        }),
      );
      renderGuide(locale, withConnection(ADDRESS), AGENTS.linux);
      const picker = await screen.findByTestId('setup-exit');
      expect(picker).not.toHaveTextContent('Offline');
      expect(picker).not.toHaveTextContent(exit.exit_id);
      expect(screen.queryByTestId('member-exit-copy-app-name-setup')).toBeNull();
      await user.selectOptions(picker, name);
      await user.click(screen.getByTestId('member-exit-copy-app-name-setup'));
      expect(await navigator.clipboard.readText()).toBe(name);
      const usage = await screen.findByTestId('setup-usage');
      expect(usage).toHaveTextContent('9,007,199,255,728,647');
      expect(usage).toHaveTextContent('2026-10-28T14:00:10Z');
      expect(usage).toHaveTextContent(scope);
      withdrawn = true;
      await user.click(screen.getByTestId('setup-refresh'));
      expect(await screen.findByText(new RegExp(changed))).toBeVisible();
      expect(screen.queryByTestId('member-exit-copy-app-name-setup')).toBeNull();
      expect(screen.queryByTestId('setup-exit')).toBeNull();
    });
  }

  it('TestMEM01_RefreshReplacesStaleEvidenceAndRestoresAfterFailure', async () => {
    const user = userEvent.setup();
    const me = withConnection(ADDRESS);
    me.limits.authorized_device_count = me.limits.device_limit = 3;
    renderGuide('en', me, AGENTS.linux);
    const picker = await screen.findByTestId('setup-exit');
    expect(screen.getByTestId('setup-check')).toHaveTextContent('3 / 3');
    await user.selectOptions(picker, name);
    server.use(
      http.get('/api/v1/member/usage', () => HttpResponse.error(), { once: true }),
      http.get('/api/v1/member/exits', () => HttpResponse.error(), { once: true }),
    );
    await user.click(screen.getByTestId('setup-refresh'));
    expect(await screen.findByTestId('setup-usage-error')).toBeVisible();
    expect(await screen.findByTestId('setup-exits-error')).toBeVisible();
    expect(screen.queryByTestId('member-exit-copy-app-name-setup')).toBeNull();
    expect(screen.queryByTestId('setup-usage')).toBeNull();
    await user.click(screen.getByTestId('setup-refresh'));
    expect(await screen.findByTestId('setup-usage')).toBeVisible();
    expect(await screen.findByTestId('member-exit-app-name-setup')).toHaveTextContent(
      name,
    );
    me.entitlement.state = 'suspended';
    await user.click(screen.getByTestId('setup-refresh'));
    expect(await screen.findByText('Suspended')).toBeVisible();
    expect(screen.queryByTestId('setup-usage')).toBeNull();
    expect(screen.queryByTestId('setup-exit')).toBeNull();
  });
});

it('TestEXIT02_PartialExitReadNeverAnnouncesAnEmptyList', async () => {
  server.use(
    http.get('/api/v1/member/exits', () =>
      HttpResponse.json({ items: [], next_cursor: 'repeat' }),
    ),
  );
  renderGuide('en', withConnection(ADDRESS), AGENTS.ios);
  const exits = await screen.findByTestId('exit-names');
  expect(exits).toHaveTextContent('Only part of the exit list is shown.');
  expect(exits).not.toHaveTextContent('No exit is available');
  expect(screen.queryByTestId('setup-exit')).toBeNull();
});
