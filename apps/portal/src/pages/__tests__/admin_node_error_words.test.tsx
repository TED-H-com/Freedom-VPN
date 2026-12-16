import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { getUserErrorMessage } from '../../api/errors';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The node page says in the operator's language what a reported error code
// means, next to what the node itself sent. The code stays in its own column
// and in the latest error's reference line, where an operator can search for it.

const SEEDED_OBSERVED_AT = '2026-10-28T14:06:30Z';
const CHECK_DETAIL = 'RFC1918 route leak detected on 10.0.0.0/8';
const ERROR_MESSAGE =
  'RFC1918 isolation probe detected unexpected route leak; forwarding disabled fail-closed.';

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

describe('admin node error words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodePageSaysWhatEachErrorCodeMeans_${locale}`, async () => {
      const { container } = renderNode(locale);
      const words = getUserErrorMessage('NODE_NOT_SERVICEABLE', locale);

      const detail = await screen.findByTestId('node-check-detail-internet_only');
      expect(detail.textContent).toBe(`${words} — ${CHECK_DETAIL}`);
      expect(screen.getByTestId('node-check-error-code-internet_only')).toHaveTextContent(
        'NODE_NOT_SERVICEABLE',
      );
      // A passed check with no error code keeps the node's own detail alone.
      expect(screen.getByTestId('node-check-detail-meter_path').textContent).toBe(
        'forward_admission_v1 counters active on wg-nb0',
      );

      expect(
        screen.getByRole('heading', { name: dict['admin.nodeDetail.errors.title'] }),
      ).toBeInTheDocument();
      const badge = screen.getByTestId('node-latest-error-badge');
      expect(badge.textContent).toBe(dict['admin.nodeDetail.errors.badge']);
      expect(badge).toHaveClass('badge-danger');
      expect(screen.getByTestId('node-latest-error-summary').textContent).toBe(
        `${dict['admin.nodeDetail.errors.badge']}${words} (${ERROR_MESSAGE})`,
      );
      expect(screen.getByTestId('node-latest-error-reference').textContent).toBe(
        dict['admin.nodeDetail.errors.reference']
          .replace('{code}', 'NODE_NOT_SERVICEABLE')
          .replace('{time}', formatLocaleWithUtc(SEEDED_OBSERVED_AT, locale)),
      );

      await assertAccessible(container);
    });
  }
});
