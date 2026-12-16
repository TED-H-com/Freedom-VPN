import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// A new enrollment code is shown once. The panel says so in plain words,
// takes focus so a keyboard or screen reader user knows it is there, and
// never says the code was copied when the browser refused to copy it.

function renderAddNodePage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/nodes/new']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

const WORDS = {
  en: {
    title: 'Your enrollment code is ready. It is shown only this once.',
    copy: 'Copy the code',
    copied: 'Copied to clipboard',
    failed:
      'Copying did not work in this browser. Select the code above and copy it yourself.',
    status: 'Hide the code and show its status',
  },
  'zh-TW': {
    title: '啟用碼已建立，只會顯示這一次。',
    copy: '複製啟用碼',
    copied: '已複製至剪貼簿',
    failed: '這個瀏覽器無法自動複製。請選取上方的啟用碼後自行複製。',
    status: '隱藏啟用碼並查看狀態',
  },
} as const;

afterEach(() => {
  vi.restoreAllMocks();
  cleanup();
});

describe('New enrollment code panel (§6.1, §18.2)', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    const words = WORDS[locale];

    it(`TestAT06_NewCodePanelSpeaksPlainlyAndTakesFocus_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));

      const banner = await screen.findByTestId('one-time-enrollment-banner');
      const title = within(banner).getByTestId('one-time-enrollment-title');
      expect(title).toHaveTextContent(words.title);
      expect(title).toHaveFocus();
      expect(within(banner).getByTestId('copy-enrollment-token-btn')).toHaveTextContent(
        words.copy,
      );
      expect(
        within(banner).getByTestId('navigate-enrollment-status-link'),
      ).toHaveTextContent(words.status);
      expect(banner).not.toHaveTextContent(/simulat|模擬/i);
      expect(
        screen.queryByTestId('copy-enrollment-token-failed'),
      ).not.toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestAT06_CopyingTheCodeSaysCopiedOnlyWhenItWas_${locale}`, async () => {
      const user = userEvent.setup();
      renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      const token = (await screen.findByTestId('one-time-token-value')).textContent ?? '';
      expect(token).not.toBe('');

      await user.click(screen.getByTestId('copy-enrollment-token-btn'));
      expect(await navigator.clipboard.readText()).toBe(token);
      expect(screen.getByTestId('copy-enrollment-token-btn')).toHaveTextContent(
        words.copied,
      );
      expect(
        screen.queryByTestId('copy-enrollment-token-failed'),
      ).not.toBeInTheDocument();
    }, 15000);

    it(`TestAT06_ARefusedCopySaysToCopyByHand_${locale}`, async () => {
      const user = userEvent.setup();
      vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
        new Error('denied by the browser'),
      );
      const { container } = renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');

      await user.click(screen.getByTestId('copy-enrollment-token-btn'));
      expect(await screen.findByTestId('copy-enrollment-token-failed')).toHaveTextContent(
        words.failed,
      );
      expect(screen.getByTestId('copy-enrollment-token-btn')).toHaveTextContent(
        words.copy,
      );
      expect(screen.getByTestId('copy-enrollment-token-btn')).not.toHaveTextContent(
        words.copied,
      );
      // The code stays on screen so it can be copied by hand.
      expect(screen.getByTestId('one-time-token-value')).not.toBeEmptyDOMElement();
      await assertAccessible(container);
    }, 20000);
  }
});
