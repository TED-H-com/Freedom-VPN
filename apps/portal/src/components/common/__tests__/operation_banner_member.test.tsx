import { cleanup, render, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { OperationResource } from '../../../api';
import { I18nProvider, LOCALE_STORAGE_KEY } from '../../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../../mocks/data';
import { OperationBanner } from '../OperationBanner';

// The spec's member screens show what happened in plain words; operation_id
// may be shown, but internal step names, request IDs and generations are not (§18, §18.3).
function memberRevoke(
  status: OperationResource['status'],
  nodes: OperationResource['steps'][number]['status'],
): OperationResource {
  const op = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation);
  op.kind = 'member.device_revoke';
  op.status = status;
  op.steps = [
    {
      name: 'netbird',
      status: 'succeeded',
      required: true,
      observed_at: '2026-10-28T15:00:20Z',
      error_code: null,
      message: null,
    },
    {
      name: 'nodes',
      status: nodes,
      required: true,
      observed_at: null,
      error_code: nodes === 'failed' ? 'NODE_NOT_SERVICEABLE' : null,
      message:
        nodes === 'failed' ? 'member_forwarding_unconfirmed (lease_unconfirmed)' : null,
    },
    {
      name: 'future_internal_step',
      status: 'not_required',
      required: false,
      observed_at: null,
      error_code: null,
      message: null,
    },
  ];
  return op;
}

function renderBanner(
  op: OperationResource,
  scope: 'admin' | 'member',
  supportEmail?: string | null,
) {
  return render(
    <I18nProvider>
      <OperationBanner operation={op} scope={scope} supportEmail={supportEmail} />
    </I18nProvider>,
  );
}

describe('TestMEM01_MemberProgressPanelUsesPlainWords', () => {
  it('shows a member a plain headline, a reference and plain step names', () => {
    const op = memberRevoke('succeeded', 'succeeded');
    renderBanner(op, 'member');
    const banner = screen.getByTestId('operation-banner');
    expect(screen.getByTestId('operation-status-headline')).toHaveTextContent(
      '已完成，變更已生效。',
    );
    expect(screen.getByTestId('operation-reference')).toHaveTextContent(op.operation_id);
    expect(banner).toHaveTextContent('參考編號');
    expect(within(banner).queryByRole('link')).toBeNull();
    expect(banner).not.toHaveTextContent(op.request_id);
    expect(banner).not.toHaveTextContent('operation_id');
    expect(banner).not.toHaveTextContent('request_id');
    expect(within(banner).getByRole('list')).toHaveAccessibleName('處理進度');

    const netbird = screen.getByTestId('op-step-netbird');
    expect(netbird).toHaveAttribute('data-step-status', 'succeeded');
    expect(netbird).toHaveTextContent('已完成');
    expect(netbird).toHaveTextContent('網路存取設定');
    expect(netbird).not.toHaveTextContent('netbird');
    expect(screen.getByTestId('op-step-nodes')).toHaveTextContent('出口伺服器');
    const other = screen.getByTestId('op-step-future_internal_step');
    expect(other).toHaveTextContent('其他處理步驟');
    expect(other).toHaveTextContent('不需要');
    expect(other).not.toHaveTextContent('future_internal_step');
  });

  it('keeps diagnostics away from members and explains an unconfirmed exit server', () => {
    renderBanner(memberRevoke('partially_succeeded', 'failed'), 'member');
    const banner = screen.getByTestId('operation-banner');
    expect(screen.getByTestId('operation-status-headline')).toHaveTextContent(
      '部分完成：有些步驟尚未完成。',
    );
    expect(screen.getByTestId('op-step-nodes')).toHaveTextContent('未完成');
    expect(banner).not.toHaveTextContent('NODE_NOT_SERVICEABLE');
    expect(banner).not.toHaveTextContent('lease_unconfirmed');
  });

  it.each([
    ['running', 'We received your request and are working on it.'],
    ['pending', 'We received your request and are working on it.'],
    ['succeeded', 'Done. The change is in effect.'],
    ['superseded', 'A newer request replaced this one.'],
    [
      'failed',
      'This change could not be completed. Try again, and if it still fails, ask for help and give the reference below.',
    ],
  ] as const)('shows an English member headline for %s', (status, headline) => {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, 'en');
    renderBanner(memberRevoke(status, 'pending'), 'member');
    expect(screen.getByTestId('operation-status-headline')).toHaveTextContent(headline);
    expect(screen.getByTestId('operation-banner')).toHaveTextContent('Reference');
  });

  it('leaves the admin panel with its operation link, request ID and diagnostics', () => {
    const op = memberRevoke('partially_succeeded', 'failed');
    renderBanner(op, 'admin');
    const banner = screen.getByTestId('operation-banner');
    expect(screen.getByTestId('operation-status-headline')).toHaveTextContent(
      '部分完成（請檢視下方步驟與租約限制說明）',
    );
    expect(within(banner).getByRole('link')).toHaveAttribute(
      'href',
      `/api/v1/admin/operations/${op.operation_id}`,
    );
    expect(banner).toHaveTextContent(op.request_id);
    expect(screen.getByTestId('op-step-nodes')).toHaveTextContent(
      'NODE_NOT_SERVICEABLE: member_forwarding_unconfirmed (lease_unconfirmed)',
    );
    expect(screen.getByTestId('op-step-nodes')).toHaveTextContent('未完成');
    expect(screen.getByTestId('op-step-nodes')).toHaveTextContent('已更新出口節點');
    expect(screen.queryByTestId('operation-reference')).toBeNull();
  });
});

describe('TestMEM01_AFailedMemberChangeSaysWhereToGetHelp', () => {
  it('names the operator address as a mail link when the change failed', () => {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, 'en');
    renderBanner(memberRevoke('failed', 'failed'), 'member', 'help@vpn.example.net');
    const support = screen.getByTestId('operation-support');
    expect(support.textContent).toBe('For help, write to help@vpn.example.net.');
    expect(within(support).getByRole('link')).toHaveAttribute(
      'href',
      'mailto:help@vpn.example.net',
    );
  });

  it('names the team that runs the service when there is no address', () => {
    for (const supportEmail of [null, undefined]) {
      renderBanner(memberRevoke('failed', 'failed'), 'member', supportEmail);
      const support = screen.getByTestId('operation-support');
      expect(support.textContent).toBe('如需協助，請洽詢營運此服務的團隊。');
      expect(within(support).queryByRole('link')).toBeNull();
      cleanup();
    }
  });

  it.each([
    'pending',
    'running',
    'succeeded',
    'partially_succeeded',
    'superseded',
  ] as const)('adds no help line while a member change is %s', (status) => {
    renderBanner(memberRevoke(status, 'pending'), 'member', 'help@vpn.example.net');
    expect(screen.queryByTestId('operation-support')).toBeNull();
  });

  it('adds no help line to the admin panel', () => {
    renderBanner(memberRevoke('failed', 'failed'), 'admin', 'help@vpn.example.net');
    expect(screen.queryByTestId('operation-support')).toBeNull();
  });
});
