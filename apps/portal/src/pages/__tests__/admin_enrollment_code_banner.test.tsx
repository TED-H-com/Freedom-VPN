import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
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

// The panel says how the code reaches the node for its delivery, never on a
// command line, and until when it works (§18.2).
const USE = {
  en: {
    note: 'never put it on a command line, where it would stay in your shell history.',
    once: 'The code enrolls one node, once. It works until',
    installer: 'pass that file with --token-file',
    reenroll: "run the installer's reenroll command with --token-file instead.",
    preinstalled: 'save the code on it as /var/lib/vpn-node/firstboot.token',
  },
  'zh-TW': {
    note: '也不要把它放在命令列中，以免留在命令列歷史。',
    once: '這組啟用碼只能讓一台節點報到一次，有效至',
    installer: '再以 --token-file 指定該檔案',
    reenroll: '再以 --token-file 執行安裝程式的 reenroll 指令。',
    preinstalled: '把啟用碼存到設備上的「/var/lib/vpn-node/firstboot.token」',
  },
} as const;

describe('How to use a new enrollment code (§18.2)', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    const words = USE[locale];

    it(`TestAT06_APreinstalledBoxCodeGoesInTheFirstBootFile_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));

      const use = await screen.findByTestId('one-time-enrollment-use');
      const banner = screen.getByTestId('one-time-enrollment-banner');
      expect(banner).toHaveTextContent(words.note);
      // The code is no longer said to go into a config file.
      expect(banner).not.toHaveTextContent(/config file|設定檔/);
      expect(
        within(use).getByTestId('one-time-enrollment-valid-until'),
      ).toHaveTextContent(words.once);
      expect(
        within(use).getByTestId('one-time-enrollment-valid-until'),
      ).toHaveTextContent('(2026-11-04T15:00:00Z)');
      expect(
        within(use).getByTestId('one-time-enrollment-use-preinstalled'),
      ).toHaveTextContent(words.preinstalled);
      expect(
        within(use).queryByTestId('one-time-enrollment-use-installer'),
      ).not.toBeInTheDocument();
      expect(
        within(use).queryByTestId('one-time-enrollment-use-reenroll'),
      ).not.toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestAT06_AnInstallerCodeIsTypedAtThePromptOrReadFromAFile_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.selectOptions(screen.getByTestId('enr-delivery-select'), 'installer');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));

      const use = await screen.findByTestId('one-time-enrollment-use');
      expect(
        within(use).getByTestId('one-time-enrollment-use-installer'),
      ).toHaveTextContent(words.installer);
      expect(
        within(use).queryByTestId('one-time-enrollment-use-preinstalled'),
      ).not.toBeInTheDocument();
      // A new node has no earlier installation to re-enroll.
      expect(
        within(use).queryByTestId('one-time-enrollment-use-reenroll'),
      ).not.toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestAT07_AReinstallCodeAlsoNamesTheReenrollCommand_${locale}`, async () => {
      const user = userEvent.setup();
      setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
        lifecycle_state: 'revoked',
        publication_intent: 'disabled',
      });
      renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      await user.selectOptions(screen.getByTestId('enr-delivery-select'), 'installer');
      const target = screen.getByTestId('enr-target-select');
      await within(target).findByRole('option', { name: /Taipei 2/ });
      await user.selectOptions(target, SAFETY_FAILED_NODE_ID);
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));

      const use = await screen.findByTestId('one-time-enrollment-use');
      expect(
        within(use).getByTestId('one-time-enrollment-use-installer'),
      ).toHaveTextContent(words.installer);
      expect(
        within(use).getByTestId('one-time-enrollment-use-reenroll'),
      ).toHaveTextContent(words.reenroll);
    }, 20000);
  }
});
