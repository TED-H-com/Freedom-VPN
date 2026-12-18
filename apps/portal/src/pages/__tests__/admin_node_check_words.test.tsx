import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The node page names each of the node's own checks and its result in the
// operator's language, shows when the node ran it in the local format next
// to the UTC time, and keeps the error code exactly as control reports it.

const SEEDED_OBSERVED_AT = '2026-10-28T14:06:30Z';

function renderNode(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/nodes/${SAFETY_FAILED_NODE_ID}`]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin node check words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodePageNamesChecksResultsAndTimesInWords_${locale}`, async () => {
      const { container } = renderNode(locale);
      const internetOnly = dict['admin.updates.healthCheck.internetOnly'];
      const meterPath = dict['admin.nodeDetail.checkName.meterPath'];
      const passed = dict['admin.updates.healthResult.passed'];
      const failed = dict['admin.updates.healthResult.failed'];

      const name = await screen.findByTestId('node-check-name-internet_only');
      expect(name).toHaveTextContent(internetOnly);
      expect(name).not.toHaveTextContent('internet_only');
      expect(screen.getByTestId('node-check-name-meter_path')).toHaveTextContent(
        meterPath,
      );

      const failedBadge = screen.getByTestId('node-check-status-internet_only');
      expect(failedBadge).toHaveTextContent(failed);
      expect(failedBadge).toHaveAttribute('data-status', 'failed');
      expect(failedBadge).toHaveClass('badge-danger');
      const passedBadge = screen.getByTestId('node-check-status-meter_path');
      expect(passedBadge).toHaveTextContent(passed);
      expect(passedBadge).toHaveAttribute('data-status', 'passed');
      expect(passedBadge).toHaveClass('badge-success');

      // The local time is compared with the page's own text, because it can
      // hold a thin space that toHaveTextContent would turn into a plain space.
      expect(
        screen.getByTestId('node-check-observed-at-internet_only').textContent,
      ).toContain(formatLocaleWithUtc(SEEDED_OBSERVED_AT, locale));
      // The error code is what an operator searches logs and docs for.
      expect(screen.getByTestId('node-check-error-code-internet_only')).toHaveTextContent(
        'NODE_NOT_SERVICEABLE',
      );

      const item = (check: string, result: string) =>
        dict['admin.nodeDetail.checkResult']
          .replace('{check}', check)
          .replace('{result}', result);
      const checks = screen.getByTestId('node-latest-error-checks');
      expect(checks.textContent).toBe(
        `${dict['admin.nodeDetail.checksLabel']} ${item(internetOnly, failed)}${
          dict['admin.nodeDetail.checkResultSeparator']
        }${item(meterPath, passed)}`,
      );
      expect(checks).not.toHaveTextContent('internet_only=failed');

      await assertAccessible(container);
    });
  }
});
