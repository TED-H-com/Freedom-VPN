import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import userEvent from '@testing-library/user-event';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { AppRoutes } from '../../App';
import {
  apiClient,
  deriveMemberServiceReason,
  deriveMemberServiceState,
  type EntitlementState,
  type MemberSelf,
} from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  buildMemberSelfForPersona,
  buildMemberUsageForPersona,
  type MockPersona,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

const end = '2026-10-01T00:00:00Z';
const graceEnd = '2026-10-03T00:00:00Z';
const locales = ['zh-TW', 'en'] as const;
const usableText = [
  '目前服務資格允許使用出口。',
  'Your service currently includes exit access.',
] as const;
const unusableText = [
  '目前服務資格不允許使用出口。',
  'Your service does not include exit access right now.',
] as const;

// Independent expected copy: do not derive expectations from the dictionaries or view model.
const cases: Array<{
  name: string;
  state: EntitlementState;
  actions: MemberSelf['next_actions'];
  usable: boolean;
  labels: [string, string];
  reasons: [string, string];
}> = [
  {
    name: 'pending_payment_complete',
    state: 'pending_payment',
    actions: ['complete_payment'],
    usable: false,
    labels: ['待付款', 'Awaiting payment'],
    reasons: [
      '尚未確認付款，服務尚未開通。',
      'Payment has not been confirmed; service is not yet available.',
    ],
  },
  {
    name: 'pending_payment_confirming',
    state: 'pending_payment',
    actions: ['wait_for_payment_confirmation'],
    usable: false,
    labels: ['開通中', 'Confirmation in progress'],
    reasons: [
      '尚未確認付款，服務尚未開通。',
      'Payment has not been confirmed; service is not yet available.',
    ],
  },
  {
    name: 'active',
    state: 'active',
    actions: ['install_app', 'register_device'],
    usable: true,
    labels: ['有效', 'Active'],
    reasons: ['您的服務資格有效。', 'Your service is active.'],
  },
  {
    name: 'cancel_at_period_end',
    state: 'cancel_at_period_end',
    actions: ['install_app', 'register_device'],
    usable: true,
    labels: ['有效（期末取消）', 'Active (ends at period end)'],
    reasons: [
      '已設定期末取消，服務可繼續使用至 {end}。',
      'Cancellation is scheduled for period end; service continues until {end}.',
    ],
  },
  {
    name: 'grace',
    state: 'grace',
    actions: ['install_app', 'register_device'],
    usable: true,
    labels: ['寬限期', 'Grace period'],
    reasons: [
      '續費待確認，寬限期限為 {graceUntil}；有效服務期限至 {end}。',
      'Renewal is pending; the grace deadline is {graceUntil}. Your service runs until {end}.',
    ],
  },
  {
    name: 'past_due',
    state: 'past_due',
    actions: ['renew_subscription'],
    usable: false,
    labels: ['付款逾期', 'Payment overdue'],
    reasons: [
      '付款已逾期，目前無法使用服務。',
      'Payment is overdue and service is unavailable.',
    ],
  },
  {
    name: 'expired',
    state: 'expired',
    actions: ['renew_subscription'],
    usable: false,
    labels: ['到期', 'Expired'],
    reasons: [
      '服務期間已於 {end} 結束，無法再使用出口。',
      'Your service period ended at {end}; exit access is no longer available.',
    ],
  },
  {
    name: 'suspended',
    state: 'suspended',
    actions: ['contact_support'],
    usable: false,
    labels: ['停權', 'Suspended'],
    reasons: [
      '管理員已暫停您的服務；付款或續費不會解除停權。',
      'An administrator has suspended your service; payment or renewal does not lift the suspension.',
    ],
  },
  {
    name: 'closed',
    state: 'closed',
    actions: ['contact_support'],
    usable: false,
    labels: ['帳號已關閉', 'Account closed'],
    reasons: [
      '您的帳號已關閉，無法使用服務。',
      'Your account is closed and service is unavailable.',
    ],
  },
];

const steps = {
  complete_payment: {
    text: [
      '前往付款與訂閱頁面完成付款。',
      'Go to Billing & Subscription to complete payment.',
    ],
    to: '/member/billing',
    page: 'member-billing-page',
  },
  wait_for_payment_confirmation: {
    text: [
      '等待付款確認；確認前無法使用出口。',
      'Wait for payment confirmation; exit access is unavailable until confirmed.',
    ],
  },
  install_app: {
    text: ['前往開始使用頁面安裝 App。', 'Go to Getting Started to install the app.'],
    to: '/member/getting-started',
    page: 'member-getting-started-page',
  },
  register_device: {
    text: [
      '前往我的裝置頁面查看裝置授權。',
      'Go to My Devices to check device authorization.',
    ],
    to: '/member/devices',
    page: 'member-devices-page',
  },
  free_device_slot: {
    text: [
      '您的裝置名額已全部使用。若要新增裝置，請前往我的裝置頁面撤銷不再使用的裝置。',
      'All your device places are in use. To add another device, go to My Devices and revoke one you no longer use.',
    ],
    to: '/member/devices',
    page: 'member-devices-page',
  },
  renew_subscription: {
    text: [
      '前往付款與訂閱頁面續訂服務。',
      'Go to Billing & Subscription to renew service.',
    ],
    to: '/member/billing',
    page: 'member-billing-page',
  },
  contact_support: {
    text: [
      '如需協助，請寄電子郵件至 support@example.com。',
      'For help, write to support@example.com.',
    ],
    mailto: 'mailto:support@example.com',
  },
} satisfies Record<
  MemberSelf['next_actions'][number],
  { text: [string, string]; to?: string; page?: string; mailto?: string }
>;

function assertStep(action: keyof typeof steps, locale: Locale) {
  const step = steps[action];
  const element = screen.getByTestId(`member-next-${action}`);
  const index = locale === 'zh-TW' ? 0 : 1;
  expect(element.textContent).toBe(step.text[index]);
  expect(element).not.toHaveTextContent(step.text[1 - index]!);
  if ('to' in step)
    expect(within(element).getByRole('link')).toHaveAttribute('href', step.to);
  else if ('mailto' in step)
    expect(within(element).getByRole('link')).toHaveAttribute('href', step.mailto);
  else expect(within(element).queryByRole('link')).not.toBeInTheDocument();
  return element;
}

function member(
  state: EntitlementState,
  actions: MemberSelf['next_actions'],
): MemberSelf {
  const me = buildMemberSelfForPersona('member_active');
  me.entitlement = {
    ...me.entitlement,
    state,
    effective_service_end: end,
    grace_until: graceEnd,
    admin_suspended: state === 'suspended' || state === 'closed',
  };
  me.next_actions = actions;
  return me;
}

function renderMember(
  me: MemberSelf,
  locale: Locale,
  path = '/member/service',
  selfReady?: Promise<void>,
  usage = buildMemberUsageForPersona('member_active'),
) {
  setMockPersona('member_active');
  usage.fair_use.tier_name = null; // Exercise the localized fallback, not fixture copy.
  server.use(
    http.get('/api/v1/member/me', async () => {
      await selfReady;
      return HttpResponse.json(me);
    }),
    http.get('/api/v1/member/usage', () => HttpResponse.json(usage)),
  );
  return render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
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

async function renderedReason(path: string, locale: Locale): Promise<HTMLElement> {
  if (path === '/member/service') return screen.findByTestId('member-state-reason');
  const label = await screen.findByText(
    locale === 'zh-TW' ? '狀態說明' : 'About this status',
    { selector: 'dt' },
  );
  const reason = label.nextElementSibling;
  expect(reason?.tagName).toBe('DD');
  return reason as HTMLElement;
}

const reasonsWithoutDates = {
  expired: [
    '目前無有效的服務資格，無法使用出口。',
    'Your service is not active, so exit access is unavailable.',
  ],
  cancel_at_period_end: [
    '已設定期末取消，目前服務資格仍有效。',
    'Cancellation is scheduled for the end of the period; your service stays active until then.',
  ],
  grace: [
    '續費待確認，目前仍可在寬限期內使用服務。',
    'Renewal is pending; service remains available during the grace period.',
  ],
};

const allPersonas = {
  anonymous: true,
  admin_no_mfa: true,
  admin: true,
  member_active: true,
  member_throttled: true,
  member_pending_payment: true,
  member_cancel_at_period_end: true,
  member_grace: true,
  member_expired: true,
  member_suspended: true,
} satisfies Record<MockPersona, boolean>;

function expectedReason(row: (typeof cases)[number], locale: Locale): string {
  return row.reasons[locale === 'zh-TW' ? 0 : 1]
    .replace('{end}', formatLocaleWithUtc(end, locale))
    .replace('{graceUntil}', formatLocaleWithUtc(graceEnd, locale));
}

for (const locale of locales) {
  const i = locale === 'zh-TW' ? 0 : 1;
  const j = i === 0 ? 1 : 0;
  const other = locales[j];
  describe(`TestAT04_F404_MemberServiceScreen_${locale}`, () => {
    for (const row of cases) {
      it(row.name, async () => {
        const { container } = renderMember(member(row.state, row.actions), locale);
        const badge = await screen.findByTestId('member-entitlement-state-badge');
        const service = screen.getByTestId('member-service-page');
        if (locale === 'zh-TW') {
          expect(service).not.toHaveTextContent(
            /Devices:|None|Normal speed|Loading service status\.\.\./,
          );
        }
        expect(screen.getByTestId('member-device-quota').textContent).toBe(
          locale === 'zh-TW'
            ? '已授權裝置名額使用量：2 / 3 台'
            : 'Authorized device quota: 2 / 3 devices',
        );
        // The speed line waits for usage; it never assumes a normal speed first.
        await waitFor(() =>
          expect(screen.getByTestId('member-service-speed').textContent).toBe(
            locale === 'zh-TW' ? '正常速度' : 'Normal speed',
          ),
        );
        expect(screen.getByTestId('member-service-speed')).not.toHaveTextContent(
          locale === 'zh-TW' ? 'Normal speed' : '正常速度',
        );
        expect(badge).toHaveTextContent(row.labels[i]);
        expect(badge.textContent).toBe(row.labels[i]);
        expect(badge).not.toHaveTextContent(row.labels[j]);
        expect(badge).toHaveAttribute('data-state', row.state);
        expect(badge).toHaveClass(row.usable ? 'badge-success' : 'badge-danger');
        expect(
          within(screen.getByTestId('member-state-card')).getByText(row.labels[i], {
            exact: true,
          }),
        ).toBeVisible();
        const usable = screen.getByTestId('member-service-usable-now');
        expect(usable.textContent).toBe((row.usable ? usableText : unusableText)[i]);
        expect(usable).not.toHaveTextContent((row.usable ? usableText : unusableText)[j]);
        const reason = screen.getByTestId('member-state-reason');
        expect(reason.textContent).toBe(expectedReason(row, locale));
        expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
        expect(reason).not.toHaveTextContent(expectedReason(row, other));
        for (const [id, present] of [
          ['member-account-closed-banner', row.state === 'closed'],
          ['member-suspended-notice', row.state === 'suspended'],
          ['member-expired-notice', row.state === 'expired'],
        ] as const) {
          if (present) expect(screen.getByTestId(id)).toBeVisible();
          else expect(screen.queryByTestId(id)).not.toBeInTheDocument();
        }
        for (const action of row.actions) assertStep(action, locale);
        if (row.state === 'expired' || row.state === 'suspended') {
          const notice = screen.getByTestId(`member-${row.state}-notice`);
          expect(notice.textContent).toBe(expectedReason(row, locale));
          expect(notice).not.toHaveTextContent(expectedReason(row, other));
          const next = screen.getByTestId(`member-next-${row.actions[0]}`);
          const nextText =
            row.state === 'expired'
              ? [
                  '前往付款與訂閱頁面續訂服務。',
                  'Go to Billing & Subscription to renew service.',
                ]
              : ([
                  '如需協助，請寄電子郵件至 support@example.com。',
                  'For help, write to support@example.com.',
                ] as const);
          expect(next.textContent).toBe(nextText[i]);
          expect(next).not.toHaveTextContent(nextText[j]!);
          if (row.state === 'expired') {
            expect(screen.getByTestId('member-effective-end').textContent).toBe(
              formatLocaleWithUtc(end, locale),
            );
            expect(within(next).getByRole('link')).toHaveAttribute(
              'href',
              '/member/billing',
            );
          }
          await assertAccessible(container);
        }
      });
      it(`reason_${row.name}`, () => {
        expect(deriveMemberServiceReason(member(row.state, row.actions), locale)).toBe(
          expectedReason(row, locale),
        );
      });
    }

    for (const action of Object.keys(steps) as Array<keyof typeof steps>) {
      it(`NextActionExactCopyAndRealRoute_${action}`, async () => {
        renderMember(member('active', [action]), locale);
        await screen.findByTestId('member-entitlement-state-badge');
        const element = assertStep(action, locale);
        const step = steps[action];
        if ('to' in step) {
          await userEvent.click(within(element).getByRole('link'));
          expect(await screen.findByTestId(step.page)).toBeVisible();
          expect(screen.queryByTestId('member-service-page')).not.toBeInTheDocument();
        }
      });
    }

    for (const variant of [
      'grant_without_subscription',
      'grant_with_past_due_subscription',
      'paid_subscription',
    ] as const) {
      for (const path of ['/member/service', '/member/billing']) {
        it(`ActiveReasonOnlyClaimsEntitlement_${variant}_${path}`, async () => {
          const me = buildMemberSelfForPersona('member_active');
          if (variant === 'grant_without_subscription') {
            me.subscription = null;
            me.entitlement.paid_through = null;
          }
          if (variant === 'grant_with_past_due_subscription') {
            me.subscription!.provider_status = 'past_due';
            me.subscription!.paid_through = '2026-09-28T00:00:00Z';
            me.entitlement.paid_through = me.subscription!.paid_through;
          }
          const expected = cases[2]!.reasons[i];
          renderMember(me, locale, path);
          const reason = await screen.findByText(expected, { exact: true });
          expect(reason).toBeVisible();
          expect(reason).not.toHaveTextContent(/訂閱|付款|subscription|payment|billing/i);
          expect(
            screen.queryByText(cases[2]!.reasons[j], { exact: true }),
          ).not.toBeInTheDocument();
          expect(
            screen.queryByText(
              /訂閱狀態正常|subscription is in order|billing is in order/i,
            ),
          ).not.toBeInTheDocument();
        });
      }
    }

    for (const unknown of ['future_action', '__proto__', 'constructor', 'toString']) {
      it(`UnknownActionDoesNotInventFallback_${unknown}`, async () => {
        const { container } = renderMember(
          member('expired', [unknown as MemberSelf['next_actions'][number]]),
          locale,
        );
        const unavailable = await screen.findByTestId('member-next-unavailable');
        const texts = [
          '目前無法顯示下一步，請重新載入頁面。',
          'The next step cannot be shown. Reload the page.',
        ];
        expect(unavailable.textContent).toBe(texts[i]);
        expect(unavailable).not.toHaveTextContent(texts[j]!);
        const support = [
          '如需協助，請寄電子郵件至 support@example.com。',
          'For help, write to support@example.com.',
        ];
        expect(screen.getByTestId('member-next-support').textContent).toBe(support[i]);
        expect(
          screen.queryByTestId('member-next-renew_subscription'),
        ).not.toBeInTheDocument();
        // The only link is the operator's mail address; no page is invented.
        expect(
          within(screen.getByTestId('member-service-next-steps'))
            .getAllByRole('link')
            .map((link) => link.getAttribute('href')),
        ).toEqual(['mailto:support@example.com']);
        if (unknown === 'future_action') await assertAccessible(container);
      });
    }

    it('MixedActionsShowOnlyKnownServerActions', async () => {
      renderMember(
        member('expired', [
          'constructor',
          'install_app',
          'future_action',
        ] as MemberSelf['next_actions']),
        locale,
      );
      await screen.findByTestId('member-entitlement-state-badge');
      assertStep('install_app', locale);
      expect(screen.queryByTestId('member-next-unavailable')).not.toBeInTheDocument();
      expect(
        screen.queryByTestId('member-next-renew_subscription'),
      ).not.toBeInTheDocument();
      expect(
        screen.getByTestId('member-service-next-steps').querySelectorAll('p'),
      ).toHaveLength(1);
    });

    it('EmptyActionsUseStateFallback', async () => {
      renderMember(member('expired', []), locale);
      await screen.findByTestId('member-entitlement-state-badge');
      assertStep('renew_subscription', locale);
      expect(screen.queryByTestId('member-next-unavailable')).not.toBeInTheDocument();
    });

    for (const path of ['/member/service', '/member/billing']) {
      it(`FullRefundWithoutServiceEnd_${path}`, async () => {
        // Same shape as Compute's full_refund row: payment facts survive, rights do not.
        const me = buildMemberSelfForPersona('member_active');
        me.entitlement.state = 'expired';
        me.entitlement.valid_from = null;
        me.entitlement.effective_service_end = null;
        me.next_actions = ['renew_subscription'];
        me.limits.exit_count = 0;
        me.fair_use_reset_at = null;
        expect(Date.parse(me.entitlement.paid_through!)).toBeGreaterThan(
          Date.parse(me.entitlement.computed_at),
        );
        renderMember(me, locale, path);
        const reason = await renderedReason(path, locale);
        expect(reason.textContent).toBe(reasonsWithoutDates.expired[i]);
        expect(reason).not.toHaveTextContent(reasonsWithoutDates.expired[j]!);
        expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
        expect(reason).not.toHaveTextContent(me.entitlement.paid_through!);
        expect(reason).not.toHaveTextContent(
          /退款|refund|服務期間已於|service period ended/i,
        );
        if (path === '/member/service') {
          expect(screen.getByTestId('member-expired-notice').textContent).toBe(
            reasonsWithoutDates.expired[i],
          );
          expect(screen.getByTestId('member-effective-end').textContent).toBe(
            locale === 'zh-TW' ? '無' : 'None',
          );
          expect(screen.getByTestId('member-paid-through').textContent).toBe(
            formatLocaleWithUtc(me.entitlement.paid_through, locale),
          );
        }
      });

      for (const state of ['expired', 'cancel_at_period_end', 'grace'] as const) {
        it(`PresentDatesKeepDatedReason_${state}_${path}`, async () => {
          const row = cases.find((row) => row.state === state)!;
          renderMember(member(state, row.actions), locale, path);
          const reason = await renderedReason(path, locale);
          expect(reason.textContent).toBe(expectedReason(row, locale));
          expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
        });
        for (const missing of state === 'grace' ? ['end', 'grace', 'both'] : ['end']) {
          it(`MissingDatesUseStateReason_${state}_${missing}_${path}`, async () => {
            const me = member(state, []);
            if (missing !== 'grace') me.entitlement.effective_service_end = null;
            if (missing !== 'end') me.entitlement.grace_until = null;
            renderMember(me, locale, path);
            const reason = await renderedReason(path, locale);
            expect(reason.textContent).toBe(reasonsWithoutDates[state][i]);
            expect(reason).not.toHaveTextContent(reasonsWithoutDates[state][j]!);
            expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
            for (const date of [me.entitlement.paid_through, end, graceEnd]) {
              expect(reason).not.toHaveTextContent(date!);
            }
            expect(deriveMemberServiceReason(me, locale)).toBe(
              reasonsWithoutDates[state][i],
            );
          });
        }
      }

      for (const row of cases) {
        it(`NoReasonPlaceholder_State_${row.name}_${path}`, async () => {
          const me = member(row.state, row.actions);
          me.entitlement.effective_service_end = null;
          me.entitlement.grace_until = null;
          renderMember(me, locale, path);
          const reason = await renderedReason(path, locale);
          expect(reason.textContent).not.toBe('');
          expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
        });
      }
      for (const persona of Object.keys(allPersonas) as MockPersona[]) {
        it(`NoReasonPlaceholder_Persona_${persona}_${path}`, async () => {
          // Render every builder's MemberSelf response through the member routes.
          renderMember(buildMemberSelfForPersona(persona), locale, path);
          const reason = await renderedReason(path, locale);
          expect(reason.textContent).not.toBe('');
          expect(reason).not.toHaveTextContent(formatLocaleWithUtc(null, locale));
        });
      }
    }

    it('FairUseNoticeWithoutResetDateDoesNotInventOne', async () => {
      const me = buildMemberSelfForPersona('member_throttled');
      me.fair_use_reset_at = null;
      const usage = buildMemberUsageForPersona('member_throttled');
      usage.fair_use.resets_at = null;
      const { container } = renderMember(me, locale, '/member/service', undefined, usage);
      const banner = await screen.findByTestId('member-fup-throttled-banner');
      const texts = [
        '本期大量使用，速度已依公平使用政策調整。',
        'High usage this period: speed has been adjusted under the fair use policy.',
      ];
      expect(banner.textContent).toBe(texts[i]);
      expect(banner).not.toHaveTextContent(texts[j]!);
      expect(banner).not.toHaveTextContent(/下次重置|next reset|—| -/);
      await assertAccessible(container);
    });

    it('NoDeviceLimitShowsCountAndConsistentAbsentDates', async () => {
      const me = member('suspended', ['contact_support']);
      me.limits.device_limit = null;
      me.limits.authorized_device_count = 0;
      me.entitlement.effective_service_end = null;
      me.entitlement.paid_through = null;
      renderMember(me, locale);
      await screen.findByTestId('member-entitlement-state-badge');
      const quota = screen.getByTestId('member-device-quota');
      expect(quota.textContent).toBe(
        locale === 'zh-TW' ? '已授權裝置：0 台' : 'Authorized devices: 0',
      );
      expect(quota).not.toHaveTextContent('/');
      for (const id of ['member-effective-end', 'member-paid-through']) {
        expect(screen.getByTestId(id).textContent).toBe(
          locale === 'zh-TW' ? '無' : 'None',
        );
        expect(screen.getByTestId(id)).not.toHaveTextContent(
          locale === 'zh-TW' ? 'None' : '無',
        );
      }
      if (locale === 'zh-TW')
        expect(screen.getByTestId('member-service-page')).not.toHaveTextContent(
          /Devices:|None|Normal speed|Loading service status\.\.\./,
        );
    });

    it('DeviceLimitUsesExistingTranslatedQuota', async () => {
      const me = member('active', ['free_device_slot']);
      me.limits.device_limit = 3;
      me.limits.authorized_device_count = 3;
      renderMember(me, locale);
      await screen.findByTestId('member-entitlement-state-badge');
      expect(screen.getByTestId('member-device-quota').textContent).toBe(
        locale === 'zh-TW'
          ? '已授權裝置名額使用量：3 / 3 台'
          : 'Authorized device quota: 3 / 3 devices',
      );
    });

    it('LoadingServiceStatusIsLocalized', async () => {
      let release = () => {};
      const ready = new Promise<void>((resolve) => {
        release = resolve;
      });
      renderMember(member('active', []), locale, '/member/service', ready);
      try {
        const loading = await screen.findByTestId('member-service-loading');
        expect(loading.textContent).toBe(
          locale === 'zh-TW' ? '正在載入服務狀態…' : 'Loading service status...',
        );
        expect(loading).not.toHaveTextContent(
          locale === 'zh-TW' ? 'Loading service status...' : '正在載入服務狀態…',
        );
      } finally {
        await act(async () => {
          release();
        });
      }
      await screen.findByTestId('member-entitlement-state-badge');
    });

    it('ContactSupportDoesNotMeanClosed_regression', async () => {
      renderMember(buildMemberSelfForPersona('member_suspended'), locale);
      await screen.findByTestId('member-entitlement-state-badge');
      expect(
        screen.queryByTestId('member-account-closed-banner'),
      ).not.toBeInTheDocument();
      expect(screen.getByTestId('member-suspended-notice')).toHaveTextContent(
        cases[7]!.reasons[i],
      );
      expect(screen.getByTestId('member-service-page')).not.toHaveTextContent(
        /所有裝置授權已撤銷|All device authorizations are revoked/,
      );
    });

    it('GraceNamesDeadlineAndExtendedEffectiveServiceEnd', async () => {
      // §9.2 Compute extends the connected interval through a future grant.
      const me = buildMemberSelfForPersona('member_grace');
      me.entitlement.effective_service_end = '2026-11-04T00:00:00Z';
      const deadline = formatLocaleWithUtc(me.entitlement.grace_until!, locale);
      const effectiveEnd = formatLocaleWithUtc(
        me.entitlement.effective_service_end,
        locale,
      );
      const expected =
        locale === 'zh-TW'
          ? `續費待確認，寬限期限為 ${deadline}；有效服務期限至 ${effectiveEnd}。`
          : `Renewal is pending; the grace deadline is ${deadline}. Your service runs until ${effectiveEnd}.`;
      renderMember(me, locale);
      expect((await screen.findByTestId('member-state-reason')).textContent).toBe(
        expected,
      );
      expect(deriveMemberServiceReason(me, locale)).toBe(expected);
    });

    it('GraceIsUsable_regression', async () => {
      renderMember(buildMemberSelfForPersona('member_grace'), locale);
      expect(await screen.findByTestId('member-entitlement-state-badge')).toHaveClass(
        'badge-success',
      );
      expect(screen.getByTestId('member-service-usable-now').textContent).toBe(
        usableText[i],
      );
    });

    it('BillingUsesCorrectedSharedReason', async () => {
      const row = cases[5]!;
      renderMember(member(row.state, row.actions), locale, '/member/billing');
      expect(
        await screen.findByText(expectedReason(row, locale), { exact: true }),
      ).toBeVisible();
    });

    it('UnknownStateFailsClosed', async () => {
      // Deliberately simulate a newer server; the production Record stays exhaustive.
      const me = member('future_state' as EntitlementState, []);
      expect(deriveMemberServiceState(me).usable).toBe(false);
      renderMember(me, locale);
      expect(await screen.findByTestId('member-entitlement-state-badge')).toHaveClass(
        'badge-danger',
      );
      expect(screen.getByTestId('member-service-usable-now').textContent).toBe(
        unusableText[i],
      );
      expect(screen.getByTestId('member-entitlement-state-badge')).not.toHaveTextContent(
        'future_state',
      );
      expect(screen.getByTestId('member-state-reason').textContent).toBe(
        i === 0
          ? '目前無法確認服務資格，請重新載入頁面。'
          : 'We could not confirm your service status. Reload the page.',
      );
    });
  });
}

it.each(['expired', 'suspended', 'pending_payment'] as const)(
  'TestAT04_F404_EmptyActionsFallback_%s',
  async (state) => {
    renderMember(member(state, []), 'en');
    await screen.findByTestId('member-entitlement-state-badge');
    expect(
      screen.getByTestId(
        `member-next-${state === 'expired' ? 'renew_subscription' : state === 'suspended' ? 'contact_support' : 'complete_payment'}`,
      ),
    ).toBeVisible();
  },
);

it('TestAT04_F404_ServerActionsTakePrecedenceWithoutChangingState', async () => {
  renderMember(member('expired', ['contact_support']), 'en');
  expect(await screen.findByTestId('member-entitlement-state-badge')).toHaveAttribute(
    'data-state',
    'expired',
  );
  expect(screen.getByTestId('member-next-contact_support')).toBeVisible();
  expect(screen.queryByTestId('member-next-renew_subscription')).not.toBeInTheDocument();
  expect(screen.queryByTestId('member-account-closed-banner')).not.toBeInTheDocument();
});

// Independent expectations: only states where paying restores service offer a checkout.
const checkoutStates: ReadonlyArray<string> = ['pending_payment', 'past_due', 'expired'];

// The provider's own subscription status: an overdue subscription is still open
// and the API refuses a new checkout for it; a cancelled one has ended.
const subscriptionKinds = [
  ['no_subscription', null],
  ['open_subscription', 'past_due'],
  ['ended_subscription', 'canceled'],
] as const;

const settleText = {
  'zh-TW':
    '您在支付供應商那邊的訂閱還沒有結束，只是這期款項還沒付清。請按「前往支付供應商管理帳單」補繳款項或更新付款方式，付款確認後服務就會恢復，不需要重新訂閱。',
  en: 'Your subscription is still open with the payment provider, but this period\'s payment hasn\'t gone through. Choose "Manage billing with the payment provider" to pay it or update your payment method. Service comes back once the payment is confirmed, with no need to subscribe again.',
} as const;

const refusedText = {
  'zh-TW':
    '這次沒有建立新的付款：您在支付供應商那邊的訂閱還沒有結束。頁面已更新為最新狀態，請按「前往支付供應商管理帳單」管理訂閱或補繳款項。',
  en: 'No new payment was started because your subscription is still open with the payment provider. The page now shows the latest status; choose "Manage billing with the payment provider" to manage the subscription or pay what is due.',
} as const;

describe('TestBILL01_BillingPageOffersOnlyFittingActions', () => {
  for (const row of cases) {
    for (const [kind, providerStatus] of subscriptionKinds) {
      it(`${row.name}_${kind}`, async () => {
        const me = member(row.state, row.actions);
        if (providerStatus === null) {
          me.subscription = null;
        } else {
          me.subscription!.provider_status = providerStatus;
        }
        renderMember(me, 'en', '/member/billing');
        await screen.findByTestId('billing-entitlement-state');
        const checkout = screen.queryByTestId('start-hosted-checkout-btn');
        const portal = screen.queryByTestId('open-billing-portal-btn');
        const paysToRestore = checkoutStates.includes(row.state);
        const open = kind === 'open_subscription';
        const wantCheckout = paysToRestore && !open;
        expect(checkout !== null).toBe(wantCheckout);
        expect(portal !== null).toBe(providerStatus !== null && row.state !== 'closed');
        if (checkout) expect(checkout).toHaveClass('btn-primary');
        if (portal) {
          expect(portal).toHaveClass(wantCheckout ? 'btn-secondary' : 'btn-primary');
        }
        const confirming = row.actions.includes('wait_for_payment_confirmation');
        const hint = screen.queryByTestId('billing-settle-with-provider');
        expect(hint !== null).toBe(paysToRestore && open && !confirming);
        if (hint) expect(hint.textContent).toBe(settleText.en);
        expect(
          screen.queryByTestId('simulate-checkout-return-btn'),
        ).not.toBeInTheDocument();
      });
    }
  }

  for (const locale of locales) {
    it(`OpenSubscriptionSettlesWithProvider_${locale}`, async () => {
      const me = member('past_due', ['renew_subscription']);
      me.subscription!.provider_status = 'past_due';
      renderMember(me, locale, '/member/billing');
      expect(
        (await screen.findByTestId('billing-settle-with-provider')).textContent,
      ).toBe(settleText[locale]);
      expect(screen.queryByTestId('start-hosted-checkout-btn')).not.toBeInTheDocument();
      expect(screen.getByTestId('open-billing-portal-btn')).toHaveClass('btn-primary');
    });

    it(`RefusedCheckoutSaysTheSubscriptionIsOpen_${locale}`, async () => {
      // The page last saw an ended subscription; by the time the member presses
      // pay, the provider has reopened it and the API refuses the checkout.
      const me = member('expired', ['renew_subscription']);
      me.subscription!.provider_status = 'canceled';
      renderMember(me, locale, '/member/billing');
      server.use(
        http.post('/api/v1/member/checkout-sessions', () => {
          me.subscription!.provider_status = 'past_due';
          return HttpResponse.json(
            {
              error: {
                code: 'STATE_CONFLICT',
                message:
                  'A subscription is already active; manage it in the billing portal.',
                request_id: 'req-409',
                retryable: false,
              },
            },
            { status: 409 },
          );
        }),
      );
      await userEvent.click(await screen.findByTestId('start-hosted-checkout-btn'));
      expect((await screen.findByTestId('billing-checkout-refused')).textContent).toBe(
        refusedText[locale],
      );
      expect(screen.queryByTestId('billing-action-error')).not.toBeInTheDocument();
      await waitFor(() =>
        expect(screen.getByTestId('open-billing-portal-btn')).toHaveClass('btn-primary'),
      );
      expect(screen.queryByTestId('start-hosted-checkout-btn')).not.toBeInTheDocument();
      // The refusal already says what to do, so the standing hint stays hidden.
      expect(
        screen.queryByTestId('billing-settle-with-provider'),
      ).not.toBeInTheDocument();
    });
  }

  it('OtherCheckoutRefusalsKeepTheErrorBox', async () => {
    const me = member('expired', ['renew_subscription']);
    me.subscription = null;
    renderMember(me, 'en', '/member/billing');
    server.use(
      http.post('/api/v1/member/checkout-sessions', () =>
        HttpResponse.json(
          {
            error: {
              code: 'IDEMPOTENCY_CONFLICT',
              message: 'Idempotency key has a different payload.',
              request_id: 'req-409',
              retryable: false,
            },
          },
          { status: 409 },
        ),
      ),
    );
    await userEvent.click(await screen.findByTestId('start-hosted-checkout-btn'));
    expect(await screen.findByTestId('billing-action-error')).toBeVisible();
    expect(screen.queryByTestId('billing-checkout-refused')).not.toBeInTheDocument();
  });

  it('UnknownStateOffersNoCheckout', async () => {
    renderMember(member('future_state' as EntitlementState, []), 'en', '/member/billing');
    await screen.findByTestId('billing-entitlement-state');
    expect(screen.queryByTestId('start-hosted-checkout-btn')).not.toBeInTheDocument();
    expect(screen.getByTestId('open-billing-portal-btn')).toBeVisible();
  });

  for (const locale of locales) {
    it(`RedirectBannerIsLocalized_${locale}`, async () => {
      renderMember(member('active', ['install_app']), locale, '/member/billing');
      await userEvent.click(await screen.findByTestId('open-billing-portal-btn'));
      const banner = await screen.findByTestId('hosted-redirect-banner');
      expect(banner.textContent).toBe(
        (locale === 'zh-TW'
          ? '支付供應商頁面已就緒： '
          : 'Your payment provider page is ready: ') +
          'https://billing.example.com/p/TEST-ONLY',
      );
      expect(screen.getByTestId('hosted-redirect-url')).toHaveAttribute(
        'href',
        'https://billing.example.com/p/TEST-ONLY',
      );
    });
  }
});

// Independent expected copy for the plan choice (§16.2, §18.4).
const planText = {
  'zh-TW': {
    standard: ['標準方案', '每月 $150.00', '可加入的裝置：3 台'],
    yearly: ['標準方案（年繳）', '每年 $1,500.00', '可加入的裝置：3 台'],
    noPlans: '目前沒有可以購買的方案。',
    legend: '選擇方案',
  },
  en: {
    standard: ['Standard', 'NT$150.00 per month', 'Devices you can add: 3'],
    yearly: ['Standard, yearly', 'NT$1,500.00 per year', 'Devices you can add: 3'],
    noPlans: 'There is no plan to buy right now.',
    legend: 'Choose a plan',
  },
} as const;

const STANDARD_PLAN_ID = 'b4fe029a-ecbf-4b1a-9ee7-de399791ae6e';
const YEARLY_PLAN_ID = '0e6f0c1f-4a5f-4f43-9d48-3c1b7f7c2a10';
const LISTED_RETURN_URL = 'https://portal.example.com/member/billing';

// A member who can pay to restore service and has no subscription with the provider.
function payable(): MemberSelf {
  const me = member('expired', ['renew_subscription']);
  me.subscription = null;
  return me;
}

function captureCheckouts(): Array<Record<string, unknown>> {
  const bodies: Array<Record<string, unknown>> = [];
  server.use(
    http.post('/api/v1/member/checkout-sessions', async ({ request }) => {
      bodies.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json(
        structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.CheckoutSession),
        { status: 201 },
      );
    }),
  );
  return bodies;
}

function capturePortalSessions(): Array<Record<string, unknown>> {
  const bodies: Array<Record<string, unknown>> = [];
  server.use(
    http.post('/api/v1/member/billing-portal-sessions', async ({ request }) => {
      bodies.push((await request.json()) as Record<string, unknown>);
      return HttpResponse.json(
        structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.BillingPortalSession),
        { status: 201 },
      );
    }),
  );
  return bodies;
}

function planRowText(code: string): string[] {
  const row = screen.getByTestId(`billing-plan-${code}`);
  return Array.from(row.querySelectorAll('span')).map((span) => span.textContent ?? '');
}

describe('TestMEM01_BillingPageOffersTheServersPlans', () => {
  for (const locale of locales) {
    it(`ListsEveryPlanWithPriceAndDevices_${locale}`, async () => {
      renderMember(payable(), locale, '/member/billing');
      const choice = await screen.findByTestId('billing-plan-choice');
      expect(within(choice).getByText(planText[locale].legend).tagName).toBe('LEGEND');
      expect(planRowText('standard')).toEqual(planText[locale].standard);
      expect(planRowText('standard-yearly')).toEqual(planText[locale].yearly);
      const radios = within(choice).getAllByRole('radio');
      expect(radios).toHaveLength(2);
      // The server lists monthly plans first; the first plan starts chosen.
      expect(radios[0]).toBeChecked();
      expect(radios[1]).not.toBeChecked();
      expect(screen.queryByTestId('billing-no-plans')).not.toBeInTheDocument();
      await assertAccessible(choice);
    });

    it(`NoPlansMeansNoCheckout_${locale}`, async () => {
      const me = member('expired', ['renew_subscription']);
      me.subscription!.provider_status = 'canceled';
      me.checkout!.plans = [];
      renderMember(me, locale, '/member/billing');
      expect((await screen.findByTestId('billing-no-plans')).textContent).toBe(
        planText[locale].noPlans,
      );
      expect(screen.queryByTestId('start-hosted-checkout-btn')).not.toBeInTheDocument();
      expect(screen.queryByTestId('billing-plan-choice')).not.toBeInTheDocument();
      // The provider's billing page still opens, now as the main action.
      expect(screen.getByTestId('open-billing-portal-btn')).toHaveClass('btn-primary');
    });
  }

  it('CheckoutSendsTheChosenPlanAndAListedReturnUrl', async () => {
    renderMember(payable(), 'en', '/member/billing');
    const bodies = captureCheckouts();
    const yearly = await screen.findByTestId('billing-plan-standard-yearly');
    await userEvent.click(within(yearly).getByRole('radio'));
    expect(within(yearly).getByRole('radio')).toBeChecked();
    await userEvent.click(screen.getByTestId('start-hosted-checkout-btn'));
    await screen.findByTestId('hosted-redirect-banner');
    expect(bodies).toEqual([{ plan_id: YEARLY_PLAN_ID, return_url: LISTED_RETURN_URL }]);
  });

  it('ChangingThePlanStartsANewCheckoutRequest', async () => {
    renderMember(payable(), 'en', '/member/billing');
    const keys: Array<string | null> = [];
    server.use(
      http.post('/api/v1/member/checkout-sessions', ({ request }) => {
        keys.push(request.headers.get('Idempotency-Key'));
        return HttpResponse.json(
          {
            error: {
              code: 'DEPENDENCY_UNAVAILABLE',
              message: 'Billing is temporarily unavailable.',
              request_id: 'req-503',
              retryable: true,
            },
          },
          { status: 503 },
        );
      }),
    );
    await userEvent.click(await screen.findByTestId('start-hosted-checkout-btn'));
    await screen.findByTestId('billing-action-error');
    const yearly = screen.getByTestId('billing-plan-standard-yearly');
    await userEvent.click(within(yearly).getByRole('radio'));
    await userEvent.click(screen.getByTestId('start-hosted-checkout-btn'));
    await waitFor(() => expect(keys).toHaveLength(2));
    // A different plan is a different request, so it must not reuse the key the
    // API already tied to the first plan.
    expect(keys[0]).not.toBeNull();
    expect(keys[1]).not.toBeNull();
    expect(keys[1]).not.toBe(keys[0]);
  });

  it('OneOfferedPlanNeedsNoChoice', async () => {
    const me = payable();
    me.checkout!.plans = me.checkout!.plans.slice(0, 1);
    renderMember(me, 'en', '/member/billing');
    const bodies = captureCheckouts();
    await screen.findByTestId('billing-plan-standard');
    expect(screen.queryByRole('radio')).not.toBeInTheDocument();
    expect(planRowText('standard')).toEqual(planText.en.standard);
    await userEvent.click(screen.getByTestId('start-hosted-checkout-btn'));
    await screen.findByTestId('hosted-redirect-banner');
    expect(bodies).toEqual([
      { plan_id: STANDARD_PLAN_ID, return_url: LISTED_RETURN_URL },
    ]);
  });

  it('ReturnUrlPrefersThisPortalsBillingPage', async () => {
    // The test page runs at https://portal.example.com.
    const urls = [
      'https://other.example.com/member/billing',
      'https://portal.example.com/elsewhere',
      'https://portal.example.com/member/billing',
    ];
    const me = payable();
    me.checkout!.return_urls = urls;
    renderMember(me, 'en', '/member/billing');
    const bodies = captureCheckouts();
    await userEvent.click(await screen.findByTestId('start-hosted-checkout-btn'));
    await screen.findByTestId('hosted-redirect-banner');
    expect(bodies[0]?.return_url).toBe('https://portal.example.com/member/billing');
  });

  it('PortalUsesTheSameListedReturnUrl', async () => {
    const me = member('active', ['install_app']);
    me.checkout!.return_urls = [
      'https://other.example.com/member/billing',
      'https://portal.example.com/elsewhere',
    ];
    renderMember(me, 'en', '/member/billing');
    const bodies = capturePortalSessions();
    await userEvent.click(await screen.findByTestId('open-billing-portal-btn'));
    await screen.findByTestId('hosted-redirect-banner');
    expect(bodies).toEqual([{ return_url: 'https://portal.example.com/elsewhere' }]);
  });

  it('MissingCheckoutOptionsOfferNeitherSession', async () => {
    // A server that does not list checkout options yet gives the page no plan
    // and no return URL to send, so it offers neither request.
    const me = member('expired', ['renew_subscription']);
    me.subscription!.provider_status = 'canceled';
    delete me.checkout;
    renderMember(me, 'en', '/member/billing');
    expect((await screen.findByTestId('billing-no-plans')).textContent).toBe(
      planText.en.noPlans,
    );
    expect(screen.queryByTestId('start-hosted-checkout-btn')).not.toBeInTheDocument();
    expect(screen.queryByTestId('open-billing-portal-btn')).not.toBeInTheDocument();
  });

  it('MockCheckoutRefusesAPlanTheServerDidNotList', async () => {
    // The mock API, like the real one, refuses a plan or return URL it did not
    // list, so a page that invented either would fail here.
    setMockPersona('member_expired');
    await expect(
      apiClient.createCheckoutSession(
        {
          plan_id: '00000000-0000-4000-8000-000000000000',
          return_url: LISTED_RETURN_URL,
        },
        'mock-unlisted-plan',
      ),
    ).rejects.toMatchObject({ status: 422, code: 'VALIDATION_FAILED' });
    await expect(
      apiClient.createBillingPortalSession(
        { return_url: 'https://portal.example.com/elsewhere' },
        'mock-unlisted-return',
      ),
    ).rejects.toMatchObject({ status: 422, code: 'VALIDATION_FAILED' });
    await expect(
      apiClient.createCheckoutSession(
        { plan_id: STANDARD_PLAN_ID, return_url: LISTED_RETURN_URL },
        'mock-listed-plan',
      ),
    ).resolves.toHaveProperty('checkout_url');
  });
});
