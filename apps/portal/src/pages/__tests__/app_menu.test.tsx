import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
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

// On a narrow screen the menu folds behind a Menu button, so a member on a
// phone sees the page first. Expected copy is written out here, not read from
// the dictionaries.

const WORDS: Readonly<Record<Locale, { menu: string; service: string; exits: string }>> =
  {
    en: { menu: 'Menu', service: 'My Service', exits: 'Available Exits' },
    'zh-TW': { menu: '選單', service: '我的服務', exits: '可用出口' },
  };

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

function menuParts(locale: Locale) {
  const button = screen.getByRole('button', { name: WORDS[locale].menu });
  const nav = button.closest('nav');
  const menu = document.getElementById('primary-menu');
  if (!nav || !menu) throw new Error('the menu is missing');
  return { button, nav, menu };
}

afterEach(() => {
  cleanup();
});

describe('The menu on a narrow screen (§18.1, §18.4)', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    it(`Test18_TheMenuButtonSaysWhetherTheMenuIsOpen_${locale}`, async () => {
      const user = userEvent.setup();
      renderAt('/member', locale, 'member_active');
      await screen.findByTestId('member-service-page');
      const { button, nav, menu } = menuParts(locale);

      expect(button).toHaveAttribute('aria-expanded', 'false');
      expect(button).toHaveAttribute('aria-controls', 'primary-menu');
      expect(nav).toContainElement(menu);
      expect(nav).not.toHaveClass('nav-open');
      expect(
        within(menu)
          .getAllByRole('link')
          .map((link: HTMLElement) => link.textContent?.trim()),
      ).toEqual(expect.arrayContaining([WORDS[locale].service, WORDS[locale].exits]));

      await user.click(button);
      expect(button).toHaveAttribute('aria-expanded', 'true');
      expect(nav).toHaveClass('nav-open');
      await assertAccessible(nav);

      await user.click(button);
      expect(button).toHaveAttribute('aria-expanded', 'false');
      expect(nav).not.toHaveClass('nav-open');
    });

    it(`Test18_ChoosingAPageClosesTheMenu_${locale}`, async () => {
      const user = userEvent.setup();
      renderAt('/member', locale, 'member_active');
      await screen.findByTestId('member-service-page');
      const { button, menu } = menuParts(locale);

      await user.click(button);
      await user.click(within(menu).getByRole('link', { name: WORDS[locale].exits }));
      await screen.findByTestId('member-exits-page');
      await waitFor(() => expect(button).toHaveAttribute('aria-expanded', 'false'));
      await waitFor(() => expect(document.getElementById('main-content')).toHaveFocus());

      // The page already showing closes the menu too.
      await user.click(button);
      expect(button).toHaveAttribute('aria-expanded', 'true');
      await user.click(within(menu).getByRole('link', { name: WORDS[locale].exits }));
      expect(button).toHaveAttribute('aria-expanded', 'false');
    });
  }

  it('Test18_EscapeInsideTheMenuClosesItAndReturnsToItsButton', async () => {
    const user = userEvent.setup();
    renderAt('/member', 'en', 'member_active');
    await screen.findByTestId('member-service-page');
    const { button, menu } = menuParts('en');

    await user.click(button);
    within(menu).getByRole('link', { name: WORDS.en.exits }).focus();
    await user.keyboard('{Escape}');
    expect(button).toHaveAttribute('aria-expanded', 'false');
    expect(button).toHaveFocus();

    // Escape somewhere else on the page leaves the menu as it is.
    await user.click(button);
    document.getElementById('main-content')?.focus();
    await user.keyboard('{Escape}');
    expect(button).toHaveAttribute('aria-expanded', 'true');
  });

  it('Test18_AnAdminSeesBothMenusBehindTheSameButton', async () => {
    renderAt('/admin', 'en', 'admin');
    await screen.findByTestId('admin-overview-page');
    const { menu } = menuParts('en');
    const names = within(menu)
      .getAllByRole('link')
      .map((link: HTMLElement) => link.textContent?.trim());
    expect(names).toEqual(expect.arrayContaining(['Overview', 'Nodes', 'My Service']));
  });

  it('Test18_TheMenuFoldsOnlyOnANarrowScreen', () => {
    const styles = readFileSync(
      join(resolve(dirname(fileURLToPath(import.meta.url)), '../..'), 'styles.css'),
      'utf8',
    ).replace(/\/\*[\s\S]*?\*\//g, '');
    const start = styles.indexOf('@media (max-width: 768px) {');
    expect(start).toBeGreaterThan(-1);
    let depth = 0;
    let end = styles.indexOf('{', start);
    for (; end < styles.length; end++) {
      if (styles[end] === '{') depth++;
      if (styles[end] === '}') depth--;
      if (depth === 0) break;
    }
    const narrow = styles.slice(start, end + 1);
    const wide = styles.slice(0, start) + styles.slice(end + 1);
    const rule = (css: string, selector: string): string => {
      const at = css.indexOf(`${selector} {`);
      return at < 0 ? '' : css.slice(at, css.indexOf('}', at));
    };

    // On a wide screen the button is hidden and the menu always shows.
    expect(rule(wide, '.nav-toggle')).toMatch(/display:\s*none/);
    expect(wide).not.toMatch(/\.nav-menu\s*\{[^}]*display:\s*none/);
    // On a narrow screen the button shows and a closed menu folds away.
    expect(rule(narrow, '.nav-toggle')).toMatch(/display:\s*inline-flex/);
    expect(rule(narrow, '.sidebar:not(.nav-open) .nav-menu')).toMatch(/display:\s*none/);
  });
});
