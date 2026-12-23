import { server } from '../../mocks/server';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { apiClient } from '../../api';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider } from '../../i18n';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import {
  setMockMemberGrants,
  setMockMemberPendingPayment,
  setMockPersona,
} from '../../mocks/handlers';

const detail = '/admin/members/' + PRIMARY_MEMBER_ID;

function renderAdmin(path: string) {
  setMockPersona('admin');
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

it('TestENT01_ControlRequiresAPlanOnFirstGrant', async () => {
  setMockMemberPendingPayment();
  await expect(
    apiClient.createMemberGrant(PRIMARY_MEMBER_ID, {
      source: 'admin_grant',
      reason: 'Trial access',
      valid_until: new Date(Date.now() + 86400000).toISOString(),
    }),
  ).rejects.toMatchObject({ code: 'VALIDATION_FAILED' });
});

for (const list of [true, false]) {
  it(`TestENT01_PendingPaymentRequiresAPlan_${list ? 'list' : 'detail'}`, async () => {
    const planId = setMockMemberPendingPayment();
    renderAdmin(list ? '/admin/members' : detail);
    if (list)
      fireEvent.click(await screen.findByTestId('member-row-grant-' + PRIMARY_MEMBER_ID));
    fireEvent.change(
      await screen.findByTestId(list ? 'member-row-action-reason' : 'grant-reason'),
      { target: { value: 'Trial access' } },
    );
    const submit = screen.getByTestId(
      list ? 'member-row-action-confirm' : 'create-grant-btn',
    );
    expect(submit).toBeDisabled();
    expect((await apiClient.getMember(PRIMARY_MEMBER_ID)).data.grants).toHaveLength(0);
    const select = screen.getByTestId('grant-plan');
    await waitFor(() =>
      expect(select.querySelector('option[value="' + planId + '"]')).toBeTruthy(),
    );
    fireEvent.change(select, { target: { value: planId } });
    fireEvent.click(submit);
    await waitFor(async () => {
      const { data } = await apiClient.getMember(PRIMARY_MEMBER_ID);
      expect(data.grants).toMatchObject([{ plan_revision_id: planId }]);
      expect(data.entitlement.plan?.plan_revision_id).toBe(planId);
    });
  });
}

it('TestAPI02_MockReplaysTheSameGrantKey', async () => {
  const body = {
    source: 'admin_grant' as const,
    reason: 'Access',
    valid_until: new Date(Date.now() + 86400000).toISOString(),
  };
  const grant = () => apiClient.createMemberGrant(PRIMARY_MEMBER_ID, body, 'retry');
  const first = await grant();
  expect((await grant()).resource.id).toBe(first.resource.id);
  await expect(
    apiClient.createMemberGrant(
      PRIMARY_MEMBER_ID,
      { ...body, reason: 'Changed' },
      'retry',
    ),
  ).rejects.toMatchObject({ code: 'IDEMPOTENCY_CONFLICT' });
});

it('TestAPI02_IdenticalGrantAfterWithdrawalIsANewAction', async () => {
  setMockMemberGrants([]);
  const keys: string[] = [];
  const capture = ({ request }: { request: Request }) => {
    if (request.method === 'POST' && new URL(request.url).pathname.endsWith('/grants'))
      keys.push(request.headers.get('Idempotency-Key')!);
  };
  server.events.on('request:start', capture);
  const end = new Date(Date.now() + 86400000).toISOString();
  const grant = async () => {
    fireEvent.click(await screen.findByTestId('member-row-grant-' + PRIMARY_MEMBER_ID));
    fireEvent.change(screen.getByTestId('member-row-grant-until'), {
      target: { value: end },
    });
    fireEvent.change(screen.getByTestId('member-row-action-reason'), {
      target: { value: 'Access' },
    });
    fireEvent.click(screen.getByTestId('member-row-action-confirm'));
    await screen.findByTestId('member-row-action-started');
  };
  try {
    renderAdmin('/admin/members');
    await grant();
    const first = (await apiClient.getMember(PRIMARY_MEMBER_ID)).data.grants[0]!;
    fireEvent.click(screen.getByTestId('manage-member-' + PRIMARY_MEMBER_ID));
    fireEvent.click(await screen.findByTestId('admin-grant-withdraw-' + first.grant_id));
    fireEvent.change(screen.getByTestId('grant-withdraw-reason'), {
      target: { value: 'End access' },
    });
    fireEvent.click(screen.getByTestId('grant-withdraw-confirm'));
    await waitFor(() =>
      expect(
        screen.getByTestId('admin-grant-standing-' + first.grant_id),
      ).toHaveAttribute('data-standing', 'withdrawn'),
    );
    fireEvent.click(document.querySelector('nav a[href="/admin/members"]')!);
    await grant();
    expect(keys).toHaveLength(2);
    expect(new Set(keys).size).toBe(2);
    const { data } = await apiClient.getMember(PRIMARY_MEMBER_ID);
    expect(new Set(data.grants.map((g) => g.grant_id)).size).toBe(2);
    expect(data.grants.filter((g) => !g.revoked_at)).toHaveLength(1);
  } finally {
    server.events.removeListener('request:start', capture);
  }
});
