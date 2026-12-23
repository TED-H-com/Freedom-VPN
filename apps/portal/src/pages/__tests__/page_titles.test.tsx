import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider, type MockPersona } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The browser tab names the page in the chosen language, and an address the
// portal has no page for says so instead of showing an empty frame.

function renderAt(path: string, locale: Locale, persona: MockPersona = 'admin') {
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

afterEach(() => {
  cleanup();
});

// Each page in the menu has one name, the page name the product spec gives it:
// the menu entry, the page's heading and the browser tab all show it. Expected
// copy is written out here, not read from the dictionaries.
const MENU_PAGES: ReadonlyArray<
  readonly [path: string, persona: MockPersona, names: Readonly<Record<Locale, string>>]
> = [
  ['/admin', 'admin', { en: 'Overview', 'zh-TW': '總覽' }],
  ['/admin/nodes', 'admin', { en: 'Nodes', 'zh-TW': '節點列表' }],
  ['/admin/groups', 'admin', { en: 'Member & Exit Groups', 'zh-TW': '會員與出口群組' }],
  ['/admin/nodes/new', 'admin', { en: 'Add a Node', 'zh-TW': '新增節點' }],
  ['/admin/updates', 'admin', { en: 'Releases & Updates', 'zh-TW': '發行與更新' }],
  ['/admin/members', 'admin', { en: 'Members', 'zh-TW': '會員列表' }],
  ['/admin/devices', 'admin', { en: 'Member Devices', 'zh-TW': '會員裝置' }],
  ['/admin/policies/fup', 'admin', { en: 'Plans & Fair Use', 'zh-TW': '方案與公平使用' }],
  [
    '/admin/policies/dns',
    'admin',
    { en: 'Web & DNS Policy', 'zh-TW': '網站與 DNS 政策' },
  ],
  ['/admin/audit', 'admin', { en: 'Operations & Audit', 'zh-TW': '操作與稽核' }],
  ['/admin/settings', 'admin', { en: 'Fleet Settings', 'zh-TW': '系統設定' }],
  ['/member', 'member_active', { en: 'My Service', 'zh-TW': '我的服務' }],
  [
    '/member/getting-started',
    'member_active',
    { en: 'Getting Started', 'zh-TW': '開始使用' },
  ],
  ['/member/exits', 'member_active', { en: 'Available Exits', 'zh-TW': '可用出口' }],
  ['/member/devices', 'member_active', { en: 'My Devices', 'zh-TW': '我的裝置' }],
  ['/member/usage', 'member_active', { en: 'Usage & Speed', 'zh-TW': '用量與速度' }],
  [
    '/member/billing',
    'member_active',
    { en: 'Billing & Subscription', 'zh-TW': '付款與訂閱' },
  ],
  [
    '/member/dns-protection',
    'member_active',
    { en: 'Web Protection Info', 'zh-TW': '網站防護說明' },
  ],
];

describe('Browser tab names and the missing page (§18.1, §18.4)', () => {
  it('Test18_TheBrowserTabNamesThePageInTheChosenLanguage', async () => {
    const user = userEvent.setup();
    renderAt('/admin/nodes', 'en');
    await screen.findByTestId('locale-switcher');
    await waitFor(() => expect(document.title).toBe('Nodes | Freedom VPN'));

    await user.selectOptions(screen.getByTestId('locale-switcher'), 'zh-TW');
    await waitFor(() => expect(document.title).toBe('節點列表 | Freedom VPN'));
  });

  it('Test18_AnUnknownAdminAddressDoesNotAskForSignIn', async () => {
    renderAt('/admin/no-such-page', 'en', 'anonymous');
    expect(await screen.findByTestId('not-found-page')).toBeVisible();
    expect(screen.queryByTestId('login-redirect-btn')).toBeNull();
    await waitFor(() => expect(document.title).toBe('Page not found | Freedom VPN'));
  });

  it('Test18_AMemberPageNamesItselfInTheTab', async () => {
    renderAt('/member/devices', 'en', 'member_active');
    await screen.findByTestId('locale-switcher');
    await waitFor(() => expect(document.title).toBe('My Devices | Freedom VPN'));
  });

  for (const locale of ['en', 'zh-TW'] as const) {
    it(`Test18_EachMenuPageIsHeadedByItsMenuName_${locale}`, async () => {
      for (const [path, persona, names] of MENU_PAGES) {
        const { container } = renderAt(path, locale, persona);
        const heading = await screen.findByRole(
          'heading',
          { level: 1 },
          { timeout: 5000 },
        );
        expect(heading.textContent?.trim(), path).toBe(names[locale]);

        const menu = container.querySelector('nav.sidebar');
        expect(menu, path).not.toBeNull();
        const current = within(menu as HTMLElement)
          .getAllByRole('link')
          .filter((link) => link.getAttribute('aria-current') === 'page');
        expect(
          current.map((link) => link.textContent?.trim()),
          path,
        ).toEqual([names[locale]]);

        await waitFor(() =>
          expect(document.title, path).toBe(`${names[locale]} | Freedom VPN`),
        );
      }
    }, 90000);
  }

  for (const [locale, title, body, home] of [
    [
      'en',
      'Page not found',
      'There is no page at this address. It may have moved, or the address may be mistyped.',
      'Go to the start page',
    ],
    [
      'zh-TW',
      '找不到這個頁面',
      '這個網址沒有對應的頁面，可能已經移動，或網址打錯了。',
      '回到首頁',
    ],
  ] as const) {
    it(`Test18_AnUnknownAddressSaysThePageWasNotFound_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAt('/admin/no-such-page', locale);
      const page = await screen.findByTestId('not-found-page');
      expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(title);
      expect(page).toHaveTextContent(body);
      const link = screen.getByTestId('not-found-home-link');
      expect(link).toHaveTextContent(home);
      expect(link).toHaveAttribute('href', '/');
      await waitFor(() => expect(document.title).toBe(`${title} | Freedom VPN`));
      await assertAccessible(container);

      await user.click(link);
      expect(await screen.findByTestId('admin-overview-page')).toBeInTheDocument();
      expect(screen.queryByTestId('not-found-page')).not.toBeInTheDocument();
    }, 20000);
  }
});
