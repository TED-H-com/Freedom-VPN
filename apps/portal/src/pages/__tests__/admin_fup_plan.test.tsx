import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import type { PlanPayload, PolicyDefinition, PolicyRevisionCreate } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import {
  MOCK_ADMIN_ID,
  PRIMARY_GROUP_ID,
  SECONDARY_GROUP_ID,
  buildInitialPolicyDefinitions,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §14.2: a plan revision is the operator's own price, device limit and exit
// groups. A new revision starts from the plan's newest one; a first plan
// starts empty. §11.1: a fair-use override records the signed-in admin.

const FAIR_USE_REVISION_ID = '8d3b9d9a-d489-4583-a054-d07a63b90415';
const DNS_PROFILE_REVISION_ID = '3dac5c85-4d8c-4424-9a8d-0b15a37f3495';
const PLAN_DEFINITION_ID = '5b0d8e7c-6a5f-4e3d-9c2b-1a0f9e8d7c6b';
const PLAN_REVISION_ID = '6c1e9f8d-7b6a-4f4e-8d3c-2b1a0f9e8d7c';
const RETIRED_GROUP_ID = '9e8d7c6b-5a4f-4e3d-8c2b-1a0f9e8d7c6b';
const MEMBER_ID = '2c1b0a9f-8e7d-4c6b-9a5f-4e3d2c1b0a9f';

const FAMILY_PLAN: PlanPayload = {
  display_name: { 'zh-TW': '家庭方案', en: 'Family plan' },
  device_limit: 5,
  exit_group_ids: [PRIMARY_GROUP_ID, RETIRED_GROUP_ID],
  price: {
    amount_minor: 29900,
    currency: 'TWD',
    billing_interval: 'year',
    provider: 'stripe',
    provider_price_ref: 'price_1Example',
  },
  rate_limit: { down_bps: 200000000, up_bps: 50000000 },
  fair_use_revision_id: FAIR_USE_REVISION_ID,
  dns_profile_revision_id: DNS_PROFILE_REVISION_ID,
};

function familyPlanDefinition(): PolicyDefinition {
  const revision = {
    type: 'plan',
    revision_id: PLAN_REVISION_ID,
    definition_id: PLAN_DEFINITION_ID,
    revision: '2',
    schema_version: 1,
    payload: FAMILY_PLAN,
    payload_sha256: 'a'.repeat(64),
    reason: 'Yearly family price',
    created_by: MOCK_ADMIN_ID,
    created_at: '2026-11-02T08:00:00Z',
  } as NonNullable<PolicyDefinition['active_revision']>;
  return {
    definition_id: PLAN_DEFINITION_ID,
    type: 'plan',
    code: 'family',
    active_revision_id: PLAN_REVISION_ID,
    generation: '2',
    resource_version: '2',
    active_revision: revision,
    latest_revision: structuredClone(revision),
    revisions: [
      {
        revision_id: PLAN_REVISION_ID,
        revision: '2',
        schema_version: 1,
        payload_sha256: 'a'.repeat(64),
        reason: 'Yearly family price',
        created_by: MOCK_ADMIN_ID,
        created_at: '2026-11-02T08:00:00Z',
      },
    ],
    created_at: '2026-11-01T00:00:00Z',
    updated_at: '2026-11-02T08:00:00Z',
  };
}

function renderFupPage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/policies/fup']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function capturePolicyCreates(): {
  bodies: PolicyRevisionCreate[];
  stop: () => void;
} {
  const bodies: PolicyRevisionCreate[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/policies') {
      void request
        .clone()
        .json()
        .then((body) => bodies.push(body as PolicyRevisionCreate));
    }
  };
  server.events.on('request:start', listener);
  return {
    bodies,
    stop: () => server.events.removeListener('request:start', listener),
  };
}

function field(container: HTMLElement, id: string): HTMLInputElement {
  const el = container.querySelector<HTMLInputElement>(`#${id}`);
  if (!el) {
    throw new Error(`no #${id}`);
  }
  return el;
}

async function typeInto(
  user: ReturnType<typeof userEvent.setup>,
  el: HTMLElement,
  text: string,
) {
  await user.clear(el);
  await user.click(el);
  await user.paste(text);
}

afterEach(() => {
  cleanup();
});

describe('Admin fair-use page: plan revisions (§14.2)', () => {
  it('TestMEM02_FirstPlanStartsEmptyAndSendsNothingUntilEveryFieldIsFilled', async () => {
    const user = userEvent.setup();
    const capture = capturePolicyCreates();
    const { container } = renderFupPage('en');
    try {
      await screen.findByTestId('admin-fup-policy-page');
      expect(screen.getByTestId('plan-form-source')).toHaveTextContent('No plan yet.');
      expect(screen.getByTestId('plan-form-pins')).toHaveTextContent(
        'Uses fair-use policy revision 3 and DNS profile revision 6.',
      );
      for (const id of [
        'plan-code-input',
        'plan-name-zh-input',
        'plan-device-limit-input',
        'plan-price-minor-input',
        'plan-currency-input',
        'plan-price-ref-input',
      ]) {
        expect(field(container, id), id).toHaveValue('');
      }
      const primary = await screen.findByTestId(`plan-exit-group-${PRIMARY_GROUP_ID}`);
      expect(primary).not.toBeChecked();
      expect(
        screen.getByTestId(`plan-exit-group-${SECONDARY_GROUP_ID}`),
      ).not.toBeChecked();

      await user.click(screen.getByTestId('create-plan-revision-btn'));
      const problems = await screen.findByTestId('plan-form-problems');
      for (const line of [
        'Code: Required',
        'Currency: Required',
        'Chinese name: Required',
        'Device limit: Required',
        'Exit groups: Required',
        'Price: Required',
        'How often members pay: Required',
        'Stripe price ID: Required',
        'Reason: Required',
      ]) {
        expect(problems).toHaveTextContent(line);
      }
      expect(capture.bodies).toHaveLength(0);

      await typeInto(user, field(container, 'plan-code-input'), 'family');
      await typeInto(user, field(container, 'plan-name-zh-input'), '家庭方案');
      await typeInto(user, field(container, 'plan-device-limit-input'), '5');
      await typeInto(user, field(container, 'plan-price-minor-input'), '29900');
      await typeInto(user, field(container, 'plan-currency-input'), 'twd');
      await user.selectOptions(field(container, 'plan-interval-select'), 'year');
      await typeInto(user, field(container, 'plan-price-ref-input'), 'price_1Example');
      await typeInto(user, field(container, 'plan-reason-input'), 'First family plan');
      await user.click(primary);
      await user.click(screen.getByTestId('create-plan-revision-btn'));

      expect(await screen.findByTestId('plan-revision-created')).toHaveTextContent(
        'Plan revision 4 is created.',
      );
      expect(screen.queryByTestId('plan-form-problems')).not.toBeInTheDocument();
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      const sent = capture.bodies[0];
      expect(sent).toMatchObject({
        code: 'family',
        type: 'plan',
        schema_version: 1,
        reason: 'First family plan',
      });
      expect(sent?.payload).toEqual({
        display_name: { 'zh-TW': '家庭方案' },
        device_limit: 5,
        exit_group_ids: [PRIMARY_GROUP_ID],
        price: {
          amount_minor: 29900,
          currency: 'TWD',
          billing_interval: 'year',
          provider: 'stripe',
          provider_price_ref: 'price_1Example',
        },
        rate_limit: null,
        fair_use_revision_id: FAIR_USE_REVISION_ID,
        dns_profile_revision_id: DNS_PROFILE_REVISION_ID,
      });
      await assertAccessible(container);
    } finally {
      capture.stop();
    }
  }, 20000);

  it('TestMEM02_PlanFormStartsFromTheOperatorsNewestRevision', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/admin/policies', () => {
        const list = buildInitialPolicyDefinitions();
        return HttpResponse.json({
          items: [...list.items, familyPlanDefinition()],
          next_cursor: null,
        });
      }),
    );
    const capture = capturePolicyCreates();
    const { container } = renderFupPage('zh-TW');
    try {
      await screen.findByTestId('admin-fup-policy-page');
      expect(screen.getByTestId('plan-form-source')).toHaveTextContent('family');
      expect(container.querySelector('#plan-code-input')).toBeNull();
      expect(field(container, 'plan-name-zh-input')).toHaveValue('家庭方案');
      expect(field(container, 'plan-name-en-input')).toHaveValue('Family plan');
      expect(field(container, 'plan-device-limit-input')).toHaveValue('5');
      expect(field(container, 'plan-price-minor-input')).toHaveValue('29900');
      expect(field(container, 'plan-currency-input')).toHaveValue('TWD');
      expect(field(container, 'plan-interval-select')).toHaveValue('year');
      expect(field(container, 'plan-price-ref-input')).toHaveValue('price_1Example');
      expect(screen.getByTestId('plan-rate-kept')).toBeInTheDocument();

      const groups = screen.getByTestId('plan-exit-groups');
      expect(
        await within(groups).findByTestId(`plan-exit-group-${PRIMARY_GROUP_ID}`),
      ).toBeChecked();
      expect(
        within(groups).getByTestId(`plan-exit-group-${SECONDARY_GROUP_ID}`),
      ).not.toBeChecked();
      const retired = within(groups).getByTestId(`plan-exit-group-${RETIRED_GROUP_ID}`);
      expect(retired).toBeChecked();

      await typeInto(user, field(container, 'plan-device-limit-input'), '6');
      await typeInto(user, field(container, 'plan-reason-input'), 'One more device');
      await user.click(retired);
      expect(
        within(groups).queryByTestId(`plan-exit-group-${RETIRED_GROUP_ID}`),
      ).not.toBeInTheDocument();
      await user.click(screen.getByTestId('create-plan-revision-btn'));

      await screen.findByTestId('plan-revision-created');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      const sent = capture.bodies[0];
      expect(sent).toMatchObject({ definition_id: PLAN_DEFINITION_ID, type: 'plan' });
      expect(sent).not.toHaveProperty('code');
      expect(sent?.payload).toEqual({
        ...FAMILY_PLAN,
        device_limit: 6,
        exit_group_ids: [PRIMARY_GROUP_ID],
      });
    } finally {
      capture.stop();
    }
  }, 20000);
});

describe('Admin fair-use page: overrides name the admin (§11.1)', () => {
  it('TestFUP_OverrideRecordsTheSignedInAdmin', async () => {
    const user = userEvent.setup();
    const capture = capturePolicyCreates();
    const { container } = renderFupPage('en');
    try {
      await screen.findByTestId('admin-fup-policy-page');
      await typeInto(user, screen.getByTestId('fup-override-member-id-input'), MEMBER_ID);
      await typeInto(user, screen.getByTestId('fup-override-reason'), 'Exam week');
      await user.click(screen.getByTestId('fup-add-override-btn'));
      expect(screen.getByTestId(`fup-override-row-${MEMBER_ID}`)).toBeInTheDocument();
      expect(screen.queryByTestId('fup-override-needs-admin')).not.toBeInTheDocument();

      await typeInto(user, screen.getByTestId('fup-reason'), 'Exam week override');
      await user.click(screen.getByTestId('fup-submit-btn'));
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      const sent = capture.bodies[0];
      expect(sent?.type).toBe('fair_use');
      const overrides = sent?.type === 'fair_use' ? (sent.payload.overrides ?? []) : [];
      const added = overrides.find((o) => o.member_id === MEMBER_ID);
      expect(added?.actor_id).toBe(MOCK_ADMIN_ID);
      expect(added?.reason).toBe('Exam week');
      expect(sent?.reason).toBe('Exam week override');
      expect(added?.valid_until).toMatch(/^\d{4}-\d{2}-\d{2}T00:00:00Z$/);
      expect(Date.parse(added?.valid_until ?? '')).toBeGreaterThan(Date.now());
      await assertAccessible(container);
    } finally {
      capture.stop();
    }
  }, 20000);

  for (const [locale, text] of [
    ['en', 'does not say which admin you are'],
    ['zh-TW', '無法記錄'],
  ] as const) {
    it(`TestFUP_OverrideRefusedWhenTheSignInNamesNoAdmin_${locale}`, async () => {
      const user = userEvent.setup();
      server.use(
        http.get('/auth/session', () =>
          HttpResponse.json(
            {
              authenticated: true,
              role: 'admin',
              display_label: 'ops-admin@example.com',
              mfa_verified: true,
            },
            { headers: { 'Cache-Control': 'no-store' } },
          ),
        ),
      );
      renderFupPage(locale);
      await screen.findByTestId('admin-fup-policy-page');
      await typeInto(user, screen.getByTestId('fup-override-member-id-input'), MEMBER_ID);
      await typeInto(user, screen.getByTestId('fup-override-reason'), 'Exam week');
      await user.click(screen.getByTestId('fup-add-override-btn'));
      expect(screen.getByTestId('fup-override-needs-admin')).toHaveTextContent(text);
      expect(
        screen.queryByTestId(`fup-override-row-${MEMBER_ID}`),
      ).not.toBeInTheDocument();
    }, 15000);
  }
  for (const [locale, line] of [
    ['en', 'Reason: Required'],
    ['zh-TW', '原因：必須填寫'],
  ] as const) {
    it(`TestFUP_OverrideAndRevisionWaitForTheOperatorsReason_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePolicyCreates();
      const { container } = renderFupPage(locale);
      try {
        await screen.findByTestId('admin-fup-policy-page');
        expect(screen.getByTestId('fup-reason')).toHaveValue('');
        expect(screen.getByTestId('fup-override-reason')).toHaveValue('');
        expect(field(container, 'plan-reason-input')).toHaveValue('');

        await typeInto(
          user,
          screen.getByTestId('fup-override-member-id-input'),
          MEMBER_ID,
        );
        await user.click(screen.getByTestId('fup-add-override-btn'));
        expect(screen.getByTestId('fup-override-reason-required')).toHaveTextContent(
          line,
        );
        expect(
          screen.queryByTestId(`fup-override-row-${MEMBER_ID}`),
        ).not.toBeInTheDocument();

        await typeInto(user, screen.getByTestId('fup-reason'), '   ');
        await user.click(screen.getByTestId('fup-submit-btn'));
        expect(await screen.findByTestId('fup-reason-required')).toHaveTextContent(line);
        expect(screen.getByTestId('fup-reason')).toHaveAttribute('aria-invalid', 'true');
        expect(screen.queryByTestId('fup-validation-passed')).not.toBeInTheDocument();

        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);
        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 15000);
  }
});
