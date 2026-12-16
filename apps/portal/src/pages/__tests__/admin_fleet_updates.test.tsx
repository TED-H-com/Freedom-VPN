import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §13.3: an operator registers their own signed release. The form starts
// empty and says in words when the pasted manifest is not JSON.

function renderUpdatesPage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/updates']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function captureRegistrations(): { count: () => number; stop: () => void } {
  let posts = 0;
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/releases') {
      posts += 1;
    }
  };
  server.events.on('request:start', listener);
  return {
    count: () => posts,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

afterEach(() => {
  cleanup();
});

describe('Admin fleet updates page: register a release (§13.3)', () => {
  it('TestUPD_RegisterReleaseStartsEmptyAndNeedsBothFields', async () => {
    const user = userEvent.setup();
    renderUpdatesPage('en');
    await screen.findByTestId('admin-fleet-updates-page');

    const address = screen.getByTestId('register-manifest-url-input');
    const manifest = screen.getByTestId('register-manifest-json-input');
    const submit = screen.getByTestId('register-release-submit-btn');
    expect(address).toHaveValue('');
    expect(submit).toBeDisabled();

    await user.click(manifest);
    await user.paste('{"signed": {}, "signatures": []}');
    expect(submit).toBeDisabled();

    await user.click(address);
    await user.paste('https://releases.example.org/1.2.0/manifest.json');
    expect(submit).toBeEnabled();
  }, 15000);

  for (const [locale, text] of [
    ['en', 'The signed manifest is not valid JSON.'],
    ['zh-TW', '已簽章的版本清單不是有效的 JSON。'],
  ] as const) {
    it(`TestUPD_RegisterReleaseNamesABadManifestAndSendsNothing_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureRegistrations();
      const { container } = renderUpdatesPage(locale);
      try {
        await screen.findByTestId('admin-fleet-updates-page');
        await user.click(screen.getByTestId('register-manifest-url-input'));
        await user.paste('https://releases.example.org/1.2.0/manifest.json');
        const manifest = screen.getByTestId('register-manifest-json-input');
        await user.click(manifest);
        await user.paste('signed: yes');
        await user.click(screen.getByTestId('register-release-submit-btn'));

        const error = await screen.findByTestId('register-manifest-json-error');
        expect(error).toHaveTextContent(text);
        expect(error).not.toHaveTextContent(/SyntaxError|Unexpected token/);
        expect(manifest).toHaveAttribute('aria-invalid', 'true');
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.count()).toBe(0);

        await user.type(manifest, ' ');
        expect(screen.queryByTestId('register-manifest-json-error')).toBeNull();
      } finally {
        capture.stop();
      }
      await assertAccessible(container);
    }, 15000);
  }
});
