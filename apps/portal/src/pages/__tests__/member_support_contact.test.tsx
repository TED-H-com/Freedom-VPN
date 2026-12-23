import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type MemberSelf, type OperationResource } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  buildMemberSelfForPersona,
} from '../../mocks/data';
import {
  FENCED_PENDING_DEVICE_ID,
  setMockDeviceStatesForRevision12,
  setMockPersona,
} from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Where a member screen says to get help, it names the address the operator
// configured (MemberSelf.connection.support_email) as a mail link, and
// otherwise says to ask the team that runs the service. It never invents one.

const ADDRESS = 'help@vpn.example.net';
const MAILTO = 'mailto:help@vpn.example.net';
// Seeded by the contract example the mocks load.
const LAPTOP_ID = '18fa8abd-79d4-43a5-8403-886930f651f9';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    withAddress: `For help, write to ${ADDRESS}.`,
    withoutAddress: 'For help, ask the team that runs this service.',
    noPlans: 'There is no plan to buy right now.',
    reauthorize:
      'An operator must re-authorize this device after a service restore. You cannot clear this state yourself.',
  },
  'zh-TW': {
    withAddress: `如需協助，請寄電子郵件至 ${ADDRESS}。`,
    withoutAddress: '如需協助，請洽詢營運此服務的團隊。',
    noPlans: '目前沒有可以購買的方案。',
    reauthorize: '服務還原後需由管理員重新確認此裝置授權。您無法自行解除此狀態。',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

type Connection = MemberSelf['connection'];

const WITH_ADDRESS: Connection = {
  management_url: 'https://vpn-mgmt.example.net',
  support_email: ADDRESS,
};

// An operator with no contact address, and a server that does not send the
// connection yet, both leave the member without an address to write to.
const WITHOUT_ADDRESS: ReadonlyArray<Connection> = [
  { management_url: 'https://vpn-mgmt.example.net', support_email: null },
  undefined,
];

function withConnection(me: MemberSelf, connection: Connection): MemberSelf {
  if (connection === undefined) {
    delete me.connection;
  } else {
    me.connection = connection;
  }
  return me;
}

function suspended(connection: Connection): MemberSelf {
  return withConnection(buildMemberSelfForPersona('member_suspended'), connection);
}

// An ended service whose subscription is over, with no plan to buy.
function noPlans(connection: Connection): MemberSelf {
  const me = buildMemberSelfForPersona('member_active');
  me.entitlement.state = 'expired';
  me.next_actions = ['renew_subscription'];
  me.subscription!.provider_status = 'canceled';
  me.checkout!.plans = [];
  return withConnection(me, connection);
}

function renderPage(path: string, locale: Locale, me: MemberSelf) {
  cleanup();
  setMockPersona('member_active');
  server.use(http.get('/api/v1/member/me', () => HttpResponse.json(me)));
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return {
    client,
    ...render(
      <QueryClientProvider client={client}>
        <I18nProvider initialLocale={locale}>
          <SessionProvider>
            <MemoryRouter initialEntries={[path]}>
              <AppRoutes />
            </MemoryRouter>
          </SessionProvider>
        </I18nProvider>
      </QueryClientProvider>,
    ),
  };
}

// The text is checked once the member read has answered, not while it loads.
async function memberReadAnswered(client: QueryClient): Promise<void> {
  await waitFor(() => {
    const reads = client.getQueryCache().findAll({ queryKey: ['member', 'me'] });
    expect(reads.length).toBeGreaterThan(0);
    expect(reads.every((q) => q.state.status === 'success')).toBe(true);
  });
}

function expectAddressLink(element: HTMLElement): void {
  const link = within(element).getByRole('link', { name: ADDRESS });
  expect(link).toHaveAttribute('href', MAILTO);
}

function expectNoLink(element: HTMLElement): void {
  expect(within(element).queryByRole('link')).toBeNull();
}

function failedRevoke(): OperationResource {
  const op = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation);
  op.kind = 'member.device_revoke';
  op.status = 'failed';
  op.steps = [
    {
      name: 'netbird',
      status: 'failed',
      required: true,
      observed_at: '2026-10-28T15:00:20Z',
      error_code: null,
      message: null,
    },
  ];
  return op;
}

describe('member help names the operator address', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestMEM01_HelpStepNamesTheOperatorsAddress_${locale}`, async () => {
      const { container } = renderPage(
        '/member/service',
        locale,
        suspended(WITH_ADDRESS),
      );
      const step = await screen.findByTestId('member-next-contact_support');
      expect(step.textContent).toBe(copy.withAddress);
      expectAddressLink(step);
      await assertAccessible(container);
    });

    it(`TestMEM01_UnknownNextStepStillSaysWhereToGetHelp_${locale}`, async () => {
      const me = suspended(WITH_ADDRESS);
      me.next_actions = ['future_action' as MemberSelf['next_actions'][number]];
      renderPage('/member/service', locale, me);
      const support = await screen.findByTestId('member-next-support');
      expect(support.textContent).toBe(copy.withAddress);
      expectAddressLink(support);
    });

    it(`TestMEM01_BillingSaysWhereToGetHelpWhenItOffersNothingToPay_${locale}`, async () => {
      renderPage('/member/billing', locale, suspended(WITH_ADDRESS));
      const support = await screen.findByTestId('billing-support');
      expect(support.textContent).toBe(copy.withAddress);
      expectAddressLink(support);
      expect(screen.queryByTestId('start-hosted-checkout-btn')).toBeNull();

      const { container } = renderPage('/member/billing', locale, noPlans(WITH_ADDRESS));
      expect((await screen.findByTestId('billing-no-plans')).textContent).toBe(
        copy.noPlans,
      );
      const second = screen.getByTestId('billing-support');
      expect(second.textContent).toBe(copy.withAddress);
      expectAddressLink(second);
      await assertAccessible(container);
    });

    it(`TestMEM01_BillingWithAPlanToBuyNamesNoHelpLine_${locale}`, async () => {
      const me = noPlans(WITH_ADDRESS);
      me.checkout = structuredClone(buildMemberSelfForPersona('member_active').checkout);
      renderPage('/member/billing', locale, me);
      expect(await screen.findByTestId('start-hosted-checkout-btn')).toBeVisible();
      expect(screen.queryByTestId('billing-support')).toBeNull();
    });

    it(`TestMEM01_DeviceAwaitingReauthorizationSaysWhereToGetHelp_${locale}`, async () => {
      setMockDeviceStatesForRevision12();
      const { client, container } = renderPage(
        '/member/devices',
        locale,
        suspended(WITH_ADDRESS),
      );
      const note = await screen.findByTestId(
        `device-auth-unconfirmed-note-${FENCED_PENDING_DEVICE_ID}`,
      );
      expect(note.textContent).toBe(copy.reauthorize);
      await memberReadAnswered(client);
      const support = screen.getByTestId(
        `device-auth-unconfirmed-support-${FENCED_PENDING_DEVICE_ID}`,
      );
      expect(support.textContent).toBe(copy.withAddress);
      expectAddressLink(support);
      await assertAccessible(container);
    });

    it(`TestMEM01_AFailedDeviceChangeSaysWhereToGetHelp_${locale}`, async () => {
      server.use(
        http.delete('/api/v1/member/devices/:deviceId', () =>
          HttpResponse.json(failedRevoke(), { status: 202 }),
        ),
      );
      const user = userEvent.setup();
      const { client } = renderPage(
        '/member/devices',
        locale,
        withConnection(buildMemberSelfForPersona('member_active'), WITH_ADDRESS),
      );
      await user.click(await screen.findByTestId(`revoke-own-device-${LAPTOP_ID}`));
      await user.click(screen.getByTestId('member-device-revoke-confirm'));
      const banner = await screen.findByTestId('operation-banner');
      expect(banner).toHaveAttribute('data-operation-status', 'failed');
      await memberReadAnswered(client);
      const support = within(banner).getByTestId('operation-support');
      expect(support.textContent).toBe(copy.withAddress);
      expectAddressLink(support);
    }, 20000);

    it(`TestMEM01_WebProtectionLinksTheOperatorsAddress_${locale}`, async () => {
      const { client } = renderPage(
        '/member/dns-protection',
        locale,
        suspended(WITH_ADDRESS),
      );
      await memberReadAnswered(client);
      expectAddressLink(screen.getByTestId('dns-false-positive-body'));
    });

    it(`TestMEM01_HelpWithoutAnAddressNamesTheTeam_${locale}`, async () => {
      for (const connection of WITHOUT_ADDRESS) {
        renderPage('/member/service', locale, suspended(connection));
        const step = await screen.findByTestId('member-next-contact_support');
        expect(step.textContent).toBe(copy.withoutAddress);
        expectNoLink(step);

        renderPage('/member/billing', locale, noPlans(connection));
        const support = await screen.findByTestId('billing-support');
        expect(support.textContent).toBe(copy.withoutAddress);
        expectNoLink(support);

        setMockDeviceStatesForRevision12();
        const { client } = renderPage('/member/devices', locale, suspended(connection));
        await screen.findByTestId(
          `device-auth-unconfirmed-note-${FENCED_PENDING_DEVICE_ID}`,
        );
        await memberReadAnswered(client);
        const device = screen.getByTestId(
          `device-auth-unconfirmed-support-${FENCED_PENDING_DEVICE_ID}`,
        );
        expect(device.textContent).toBe(copy.withoutAddress);
        expectNoLink(device);
      }
    }, 30000);
  }
});
