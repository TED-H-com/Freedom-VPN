import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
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

describe('Browser tab names and the missing page (§18.1, §18.4)', () => {
  it('Test18_TheBrowserTabNamesThePageInTheChosenLanguage', async () => {
    const user = userEvent.setup();
    renderAt('/admin/nodes', 'en');
    await screen.findByTestId('locale-switcher');
    await waitFor(() => expect(document.title).toBe('Nodes | Freedom VPN'));

    await user.selectOptions(screen.getByTestId('locale-switcher'), 'zh-TW');
    await waitFor(() => expect(document.title).toBe('節點列表 | Freedom VPN'));
  });

  it('Test18_AMemberPageNamesItselfInTheTab', async () => {
    renderAt('/member/devices', 'en', 'member_active');
    await screen.findByTestId('locale-switcher');
    await waitFor(() => expect(document.title).toBe('My Devices | Freedom VPN'));
  });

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
