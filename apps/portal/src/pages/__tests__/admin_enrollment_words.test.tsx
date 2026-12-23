import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS, PRIMARY_ENROLLMENT_ID } from '../../mocks/data';
import { setMockEnrollment, setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// The enrollment page names the token's state in the operator's language,
// shows its expiry in the local format next to the UTC time, and answers
// whether the secret can still be viewed in words rather than `false`.

const SEEDED_EXPIRES_AT = '2026-11-04T15:00:00Z';

function renderEnrollment(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`]}>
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

describe('admin enrollment words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestENR01_EnrollmentPageNamesStateExpiryAndSecretInWords_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderEnrollment(locale);
      const badge = await screen.findByTestId('enrollment-state-badge');
      expect(badge).toHaveTextContent(dict['admin.enrollment.state.pending']);
      expect(badge).toHaveAttribute('data-state', 'pending');
      expect(badge).not.toHaveTextContent('pending');

      // The local time is compared with the page's own text, because it can
      // hold a thin space that toHaveTextContent would turn into a plain space.
      expect(screen.getByTestId('enrollment-expires-at').textContent).toContain(
        formatLocaleWithUtc(SEEDED_EXPIRES_AT, locale),
      );
      const secret = screen.getByTestId('secret-available-flag');
      expect(secret).toHaveTextContent(dict['common.no']);
      expect(secret).toHaveAttribute('data-value', 'false');
      expect(secret).not.toHaveTextContent('false');

      await assertAccessible(container);

      await user.click(screen.getByTestId('revoke-enrollment-btn'));
      await user.type(
        screen.getByTestId('enrollment-revoke-reason'),
        'Install was cancelled',
      );
      await user.click(screen.getByTestId('enrollment-revoke-confirm'));
      await waitFor(() =>
        expect(screen.getByTestId('enrollment-state-badge')).toHaveAttribute(
          'data-state',
          'revoked',
        ),
      );
      expect(screen.getByTestId('enrollment-state-badge')).toHaveTextContent(
        dict['admin.enrollment.state.revoked'],
      );
      expect(screen.queryByTestId('revoke-enrollment-btn')).toBeNull();
    });
  }
});

// The enrollment page also says how the code was meant to reach the node, the
// groups and notes the operator gave it, when it was made, and opens the node
// it reserved. While a pre-installed box's code is unused, it says what the
// box's network must give it to enroll by itself (§18.2); the advice to revoke
// a lost code and make a new one shows only while nobody has used the code.
const SEEDED_CREATED_AT = '2026-10-28T15:00:00Z';
const SEEDED_NODE_ID = '93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb';

describe('the enrollment page names what the operator set and what a box needs (§18.2)', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestAT06_TheEnrollmentPageNamesItsDeliveryGroupsNotesAndNode_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderEnrollment(locale);
      const delivery = await screen.findByTestId('enrollment-delivery');
      expect(delivery).toHaveTextContent(
        dict['admin.enrollment.detail.deliveryPreinstalled'],
      );
      expect(delivery).toHaveAttribute('data-value', 'preinstalled');
      expect(delivery).not.toHaveTextContent('preinstalled');

      const groups = screen.getByTestId('enrollment-planned-groups');
      expect(
        await within(groups).findByText('standard-exits (Standard Member Exits)'),
      ).toBeInTheDocument();
      expect(groups).not.toHaveTextContent('63575bae');
      expect(screen.getByTestId('enrollment-notes')).toHaveTextContent(
        dict['common.none'],
      );
      expect(screen.getByTestId('enrollment-created-at').textContent).toContain(
        formatLocaleWithUtc(SEEDED_CREATED_AT, locale),
      );

      const notice = screen.getByTestId('enrollment-secret-gone-notice');
      expect(notice).toHaveTextContent(dict['admin.enrollment.detail.secretGone']);
      expect(screen.getByTestId('enrollment-secret-lost')).toHaveTextContent(
        dict['admin.enrollment.detail.secretLost'],
      );
      expect(screen.getByTestId('enrollment-preinstalled-network')).toHaveTextContent(
        dict['admin.enrollment.detail.preinstalledNetwork'],
      );

      await assertAccessible(container);

      const nodeLink = screen.getByTestId('enrollment-node-link');
      expect(nodeLink).toHaveTextContent(dict['admin.updates.openNodePage']);
      expect(nodeLink).toHaveAttribute('href', `/admin/nodes/${SEEDED_NODE_ID}`);
      await user.click(nodeLink);
      expect(await screen.findByTestId('admin-node-detail-page')).toBeInTheDocument();
    });

    it(`TestAT06_AnInstallerCodeHasNoBoxNetworkNote_${locale}`, async () => {
      setMockEnrollment({
        ...CONTRACT_EXAMPLES_USED_BY_MOCKS.Enrollment,
        delivery: 'installer',
      });
      const { container } = renderEnrollment(locale);
      const delivery = await screen.findByTestId('enrollment-delivery');
      expect(delivery).toHaveTextContent(
        dict['admin.enrollment.detail.deliveryInstaller'],
      );
      expect(delivery).toHaveAttribute('data-value', 'installer');
      expect(screen.getByTestId('enrollment-secret-lost')).toBeInTheDocument();
      expect(screen.queryByTestId('enrollment-preinstalled-network')).toBeNull();
      await assertAccessible(container);
    });

    it(`TestAT06_AUsedCodeDropsTheLostCodeAdviceAndTheNetworkNote_${locale}`, async () => {
      setMockEnrollment({
        ...CONTRACT_EXAMPLES_USED_BY_MOCKS.Enrollment,
        state: 'consumed',
        consumed_at: '2026-10-29T03:00:00Z',
        member_group_ids: [],
        notes: 'Rack 3, shelf 2',
      });
      const { container } = renderEnrollment(locale);
      const badge = await screen.findByTestId('enrollment-state-badge');
      expect(badge).toHaveAttribute('data-state', 'consumed');
      expect(screen.getByTestId('enrollment-consumed-at').textContent).toContain(
        formatLocaleWithUtc('2026-10-29T03:00:00Z', locale),
      );
      expect(screen.getByTestId('enrollment-notes')).toHaveTextContent('Rack 3, shelf 2');
      expect(screen.getByTestId('enrollment-planned-groups')).toHaveTextContent(
        dict['admin.nodeDetail.attachedGroups.none'],
      );
      expect(screen.getByTestId('enrollment-secret-gone-notice')).toHaveTextContent(
        dict['admin.enrollment.detail.secretGone'],
      );
      expect(screen.queryByTestId('enrollment-secret-lost')).toBeNull();
      expect(screen.queryByTestId('enrollment-preinstalled-network')).toBeNull();
      expect(screen.queryByTestId('revoke-enrollment-btn')).toBeNull();
      expect(screen.getByTestId('enrollment-node-link')).toHaveAttribute(
        'href',
        `/admin/nodes/${SEEDED_NODE_ID}`,
      );
      await assertAccessible(container);
    });
  }
});
