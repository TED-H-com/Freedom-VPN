import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../../App';
import { SessionProvider, type MockPersona } from '../../../context/SessionContext';
import { I18nProvider } from '../../../i18n';
import { setMockPersona } from '../../../mocks/handlers';
import { assertAccessible } from '../../../test/setup';
import { BrandMark } from '../BrandMark';

// The browser tab and the top bar carry the product's mark, the same drawing
// in both places, and screen readers hear the product name once.

const PORTAL = resolve(dirname(fileURLToPath(import.meta.url)), '../../../..');
const INDEX_HTML = readFileSync(resolve(PORTAL, 'index.html'), 'utf8');
const FAVICON = readFileSync(resolve(PORTAL, 'public/favicon.svg'), 'utf8');

function attributes(el: Element): Record<string, string> {
  return Object.fromEntries([...el.attributes].map((a) => [a.name, a.value]));
}

function renderAt(path: string, persona: MockPersona) {
  cleanup();
  setMockPersona(persona);
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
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

describe('Product mark (§18.1, §18.4)', () => {
  it('Test18_TheTabIconIsThePortalsOwnFile', () => {
    expect(INDEX_HTML).toContain(
      '<link rel="icon" href="/favicon.svg" type="image/svg+xml" />',
    );
    const icon = new DOMParser().parseFromString(FAVICON, 'image/svg+xml');
    expect(icon.getElementsByTagName('parsererror')).toHaveLength(0);
    expect(icon.documentElement.tagName).toBe('svg');
    expect(icon.documentElement.getAttribute('viewBox')).toBe('0 0 32 32');
  });

  it('Test18_TheTopBarMarkIsDrawnLikeTheTabIcon', () => {
    const icon = new DOMParser().parseFromString(
      FAVICON,
      'image/svg+xml',
    ).documentElement;
    render(<BrandMark />);
    const mark = screen.getByTestId('brand-mark');
    expect(mark.getAttribute('viewBox')).toBe(icon.getAttribute('viewBox'));
    const drawn = [...mark.children].map((el) => [el.tagName, attributes(el)]);
    const shapes = [...icon.children].map((el) => [el.tagName, attributes(el)]);
    expect(shapes.length).toBeGreaterThan(0);
    expect(drawn).toEqual(shapes);
  });

  it.each([
    ['/admin/nodes', 'admin'],
    ['/member/service', 'member_active'],
  ] as const)(
    'Test18_TheTopBarShowsTheMarkBesideTheName (%s)',
    async (path: string, persona: MockPersona) => {
      renderAt(path, persona);
      const name = await screen.findByTestId('brand-name');
      expect(name).toHaveTextContent(/^Freedom VPN$/);
      const mark = within(name).getByTestId('brand-mark');
      expect(mark).toHaveAttribute('aria-hidden', 'true');
      expect(mark).toHaveAttribute('focusable', 'false');
      const topBar = name.closest('header');
      expect(topBar).not.toBeNull();
      expect(within(topBar!).getAllByText('Freedom VPN')).toHaveLength(1);
      await screen.findByTestId('session-role-badge');
      await assertAccessible(topBar!);
    },
  );
});
