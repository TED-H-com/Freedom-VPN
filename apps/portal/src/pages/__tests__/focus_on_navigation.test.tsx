import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider, type MockPersona } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';

// Moving to another page puts focus at the start of the new page; the first
// page, and a language switch, leave focus where the browser put it.

function renderAt(path: string, locale: Locale, persona: MockPersona) {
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

describe('Focus after moving to another page (§18.1, §18.4)', () => {
  it('Test18_TheFirstPageLeavesFocusWithTheBrowser', async () => {
    renderAt('/admin/nodes', 'en', 'admin');
    await screen.findByTestId('admin-nodes-list-page');
    expect(document.getElementById('main-content')).not.toHaveFocus();
  });

  it('Test18_TheStartAddressSendsTheReaderOnWithoutMovingFocus', async () => {
    renderAt('/', 'en', 'admin');
    await screen.findByTestId('admin-overview-page');
    expect(document.getElementById('main-content')).not.toHaveFocus();
  });

  it('Test18_AnAdminLinkMovesFocusToTheNewPage', async () => {
    const user = userEvent.setup();
    renderAt('/admin/nodes', 'en', 'admin');
    await screen.findByTestId('admin-nodes-list-page');

    await user.click(screen.getByTestId('nav-admin-groups'));
    await screen.findByTestId('admin-groups-page');
    await waitFor(() => expect(document.getElementById('main-content')).toHaveFocus());
  });

  it('Test18_ALinkInsideAMemberPageMovesFocusToTheNewPage', async () => {
    const user = userEvent.setup();
    renderAt('/member/service', 'zh-TW', 'member_active');
    const page = await screen.findByTestId('member-service-page');

    await user.click(within(page).getByRole('link', { name: '可用出口' }));
    await screen.findByTestId('member-exits-page');
    await waitFor(() => expect(document.getElementById('main-content')).toHaveFocus());
  });

  it('Test18_ALanguageSwitchKeepsFocusOnTheLanguageMenu', async () => {
    const user = userEvent.setup();
    renderAt('/admin/nodes', 'en', 'admin');
    await screen.findByTestId('admin-nodes-list-page');
    const menu = screen.getByTestId('locale-switcher');

    await user.selectOptions(menu, 'zh-TW');
    await waitFor(() => expect(document.title).toBe('節點列表 | Freedom VPN'));
    expect(menu).toHaveFocus();
    expect(document.getElementById('main-content')).not.toHaveFocus();
  });
});
