import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { getUserErrorMessage } from '../../api/errors';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The node page says in the operator's language what a reported error code
// means, next to what the node itself sent. The code and the step the node
// was at stay in its own column and in each error's reference line, where an
// operator can search for them. Every recent error shows, newest first.

const SEEDED_OBSERVED_AT = '2026-10-28T14:06:30Z';
const CHECK_DETAIL = 'RFC1918 route leak detected on 10.0.0.0/8';
const ERROR_MESSAGE =
  'RFC1918 isolation probe detected unexpected route leak; forwarding disabled fail-closed.';

function renderNode(locale: Locale, nodeId: string = SAFETY_FAILED_NODE_ID) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/nodes/${nodeId}`]}>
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
        dict['admin.nodeDetail.errors.referenceAtStep']
          .replace('{code}', 'NODE_NOT_SERVICEABLE')
          .replace('{stage}', 'enforce')
          .replace('{time}', formatLocaleWithUtc(SEEDED_OBSERVED_AT, locale)),
      );
      // One error needs no count and no list of earlier ones.
      expect(screen.queryByTestId('node-errors-count')).toBeNull();
      expect(screen.queryByTestId('node-earlier-errors')).toBeNull();

      await assertAccessible(container);
    });

    it(`TestNODE02_NodePageListsEveryRecentErrorNewestFirst_${locale}`, async () => {
      const earlier = '2026-10-28T14:00:00Z';
      const later = '2026-10-28T14:06:30Z';
      // The node's own errors come first in the list, then the one control
      // adds at the same time; the older isolation error was listed first.
      setMockNodeOverride(PRIMARY_NODE_ID, {
        recent_errors: [
          {
            code: 'ISOLATION_POLICY_INVALID',
            stage: 'isolation_apply',
            message: 'Isolation rules did not match the policy.',
            observed_at: earlier,
          },
          {
            code: 'METER_PATH_INVALID',
            stage: 'meter',
            message: 'Counters were not on the forwarding hook.',
            observed_at: later,
          },
          {
            code: 'NODE_NOT_SERVICEABLE',
            stage: ' ',
            message: 'Forwarding stopped.',
            observed_at: later,
          },
        ],
      });
      const { container } = renderNode(locale, PRIMARY_NODE_ID);
      const reference = (code: string, time: string, stage?: string) =>
        (stage
          ? dict['admin.nodeDetail.errors.referenceAtStep'].replace('{stage}', stage)
          : dict['admin.nodeDetail.errors.reference']
        )
          .replace('{code}', code)
          .replace('{time}', formatLocaleWithUtc(time, locale));
      const text = (code: string, message: string) =>
        `${dict['admin.nodeDetail.errors.badge']}${getUserErrorMessage(code, locale)} (${message})`;

      expect(await screen.findByTestId('node-errors-count')).toHaveTextContent(
        dict['admin.nodeDetail.errors.count'].replace('{count}', '3'),
      );
      expect(screen.getByTestId('node-latest-error-summary').textContent).toBe(
        text('METER_PATH_INVALID', 'Counters were not on the forwarding hook.'),
      );
      expect(screen.getByTestId('node-latest-error-reference').textContent).toBe(
        reference('METER_PATH_INVALID', later, 'meter'),
      );

      const earlierList = screen.getByTestId('node-earlier-errors');
      expect(within(earlierList).getAllByRole('listitem')).toHaveLength(2);
      expect(screen.getByTestId('node-error-summary-1').textContent).toBe(
        text('NODE_NOT_SERVICEABLE', 'Forwarding stopped.'),
      );
      expect(screen.getByTestId('node-error-badge-1')).toHaveClass('badge-danger');
      // A node that names no step leaves the step out of the reference.
      expect(screen.getByTestId('node-error-reference-1').textContent).toBe(
        reference('NODE_NOT_SERVICEABLE', later),
      );
      expect(screen.getByTestId('node-error-summary-2').textContent).toBe(
        text('ISOLATION_POLICY_INVALID', 'Isolation rules did not match the policy.'),
      );
      expect(screen.getByTestId('node-error-reference-2').textContent).toBe(
        reference('ISOLATION_POLICY_INVALID', earlier, 'isolation_apply'),
      );

      await assertAccessible(container);
    });
  }
});
