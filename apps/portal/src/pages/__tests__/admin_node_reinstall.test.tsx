import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import type { EnrollmentCreateRequest } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { PRIMARY_NODE_ID, SAFETY_FAILED_NODE_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// AT07: a node is reinstalled under the same node with a new install. Control
// accepts that only for a node whose installs are all revoked, and it keeps the
// node's own name, region and groups. So the add node page offers the revoked
// nodes by name instead of asking for a node ID, asks only what a reinstall
// uses, and a revoked node's page opens it. A code may last from one minute to
// 30 days; an empty field leaves the default to control.

function renderAt(path: string, locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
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

function captureEnrollments(): {
  bodies: EnrollmentCreateRequest[];
  stop: () => void;
} {
  const bodies: EnrollmentCreateRequest[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (request.method === 'POST' && url.pathname === '/api/v1/admin/enrollments') {
      void request
        .clone()
        .json()
        .then((body) => bodies.push(body as EnrollmentCreateRequest));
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

function revokeTaipei2(): void {
  setMockNodeOverride(SAFETY_FAILED_NODE_ID, {
    lifecycle_state: 'revoked',
    publication_intent: 'disabled',
  });
}

const WORDS = {
  en: {
    targetNew: 'A new node',
    group: 'Reinstall a revoked node',
    option: 'Taipei 2, tw-taipei',
    keeps:
      'The node keeps its name, region, member groups and history, so this form does not ask for them. Once it enrolls again it stays disabled until you publish it on its node page.',
    open: 'Open the node page',
    nodeNote: 'This node is revoked. To bring the same node back, make a reinstall code',
    link: 'Make a reinstall code',
    unavailable: "The node in this link can't be reinstalled.",
    expiresInvalid: 'The code can be valid from 1 minute to 720 hours.',
  },
  'zh-TW': {
    targetNew: '新節點',
    group: '重新安裝已撤銷的節點',
    option: 'Taipei 2，tw-taipei',
    keeps:
      '節點會保留其名稱、地區、會員群組與紀錄，因此表單不會再詢問這些資料。重新註冊後，節點仍維持已停用，直到您在節點頁面將它上架。',
    open: '開啟節點頁面',
    nodeNote: '此節點已撤銷。若要讓同一個節點恢復運作，請產生重新安裝的啟用碼',
    link: '產生重新安裝的啟用碼',
    unavailable: '此連結中的節點無法重新安裝。',
    expiresInvalid: '啟用碼的有效時間須介於 1 分鐘至 720 小時。',
  },
} as const;

afterEach(() => {
  cleanup();
});

describe('Reinstalling a node (§6.1, §18.2, AT07)', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    const words = WORDS[locale];

    it(`TestAT07_ReinstallPicksARevokedNodeByName_${locale}`, async () => {
      const user = userEvent.setup();
      revokeTaipei2();
      const { container } = renderAt('/admin/nodes/new', locale);
      const target = await screen.findByTestId('enr-target-select');
      const option = await within(target).findByRole('option', { name: words.option });
      // Only revoked nodes are offered beside a new node.
      expect(within(target).getAllByRole('option')).toHaveLength(2);
      expect(
        within(target).getByRole('option', { name: words.targetNew }),
      ).toBeInTheDocument();
      expect(target.querySelector('optgroup')).toHaveAttribute('label', words.group);
      expect(target).toHaveValue('');

      await user.selectOptions(target, option);
      const keeps = screen.getByTestId('enr-reinstall-keeps');
      expect(keeps).toHaveTextContent(words.keeps);
      const nodeLink = within(keeps).getByTestId('enr-reinstall-node-link');
      expect(nodeLink).toHaveAttribute('href', `/admin/nodes/${SAFETY_FAILED_NODE_ID}`);
      expect(nodeLink).toHaveTextContent(words.open);
      // Control keeps the node's own name, region and groups on a reinstall,
      // so the form does not ask for them.
      expect(container.querySelector('#enr-name')).toBeNull();
      expect(container.querySelector('#enr-region')).toBeNull();
      expect(screen.queryByTestId('enr-groups')).not.toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestAT07_NodePageOpensTheReinstallForARevokedNode_${locale}`, async () => {
      const user = userEvent.setup();
      revokeTaipei2();
      renderAt(`/admin/nodes/${SAFETY_FAILED_NODE_ID}`, locale);
      const block = await screen.findByTestId('node-reinstall');
      expect(block).toHaveTextContent(words.nodeNote);
      const link = within(block).getByTestId('node-reinstall-link');
      expect(link).toHaveTextContent(words.link);
      expect(link).toHaveAttribute(
        'href',
        `/admin/nodes/new?reinstall=${SAFETY_FAILED_NODE_ID}`,
      );

      await user.click(link);
      await screen.findByTestId('admin-add-node-page');
      expect(await screen.findByTestId('enr-reinstall-keeps')).toHaveTextContent(
        words.keeps,
      );
      expect(screen.getByTestId('enr-target-select')).toHaveValue(SAFETY_FAILED_NODE_ID);
    }, 20000);

    it(`TestAT07_ALinkToANodeThatIsNotRevokedMakesANewNode_${locale}`, async () => {
      const { container } = renderAt(
        `/admin/nodes/new?reinstall=${PRIMARY_NODE_ID}`,
        locale,
      );
      expect(await screen.findByTestId('enr-reinstall-unavailable')).toHaveTextContent(
        words.unavailable,
      );
      expect(screen.getByTestId('enr-target-select')).toHaveValue('');
      expect(container.querySelector('#enr-name')).not.toBeNull();
      expect(screen.getByTestId('enr-groups')).toBeInTheDocument();
      expect(screen.queryByTestId('enr-reinstall-keeps')).not.toBeInTheDocument();
    }, 20000);

    it(`TestAT06_AValidityOver30DaysIsRefusedInWords_${locale}`, async () => {
      const user = userEvent.setup();
      const capture = captureEnrollments();
      const { container } = renderAt('/admin/nodes/new', locale);
      try {
        await screen.findByTestId('admin-add-node-page');
        const expires = field(container, 'enr-expires');
        await user.clear(expires);
        await user.type(expires, '721');
        expect(screen.getByTestId('enr-expires-problem')).toHaveTextContent(
          words.expiresInvalid,
        );
        expect(expires).toHaveAttribute('aria-invalid', 'true');
        await assertAccessible(container);

        await user.click(screen.getByTestId('create-enrollment-submit-btn'));
        await new Promise((resolve) => setTimeout(resolve, 50));
        expect(capture.bodies).toHaveLength(0);
        expect(
          screen.queryByTestId('one-time-enrollment-banner'),
        ).not.toBeInTheDocument();
      } finally {
        capture.stop();
      }
    }, 20000);
  }

  it('TestAT07_ReinstallSendsOnlyTheNodeAndKeepsItsDetails', async () => {
    const user = userEvent.setup();
    revokeTaipei2();
    const capture = captureEnrollments();
    const { container } = renderAt(
      `/admin/nodes/new?reinstall=${SAFETY_FAILED_NODE_ID}`,
      'en',
    );
    try {
      await screen.findByTestId('enr-reinstall-keeps');
      expect(screen.getByTestId('enr-target-select')).toHaveValue(SAFETY_FAILED_NODE_ID);
      await user.type(field(container, 'enr-notes'), 'Replaced the disk');
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      expect(capture.bodies[0]).toEqual({
        node_id: SAFETY_FAILED_NODE_ID,
        delivery: 'preinstalled',
        expires_in_seconds: 604800,
        notes: 'Replaced the disk',
      });
    } finally {
      capture.stop();
    }
  }, 20000);

  it('TestAT07_ANodeRetiredMeanwhileIsRefusedInWords', async () => {
    const user = userEvent.setup();
    revokeTaipei2();
    renderAt(`/admin/nodes/new?reinstall=${SAFETY_FAILED_NODE_ID}`, 'en');
    await screen.findByTestId('enr-reinstall-keeps');
    // Another administrator retires the node before this code is made.
    setMockNodeOverride(SAFETY_FAILED_NODE_ID, { lifecycle_state: 'retired' });
    await user.click(screen.getByTestId('create-enrollment-submit-btn'));
    expect(await screen.findByTestId('create-enrollment-error')).toHaveTextContent(
      'This node is retired and cannot be reinstalled. Add it as a new node instead.',
    );
    expect(screen.queryByTestId('one-time-enrollment-banner')).not.toBeInTheDocument();
  }, 20000);

  it('TestAT07_AnUnreadNodeListKeepsTheNodeFromTheLinkAndWaits', async () => {
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/admin/nodes', () =>
        HttpResponse.json(
          {
            code: 'INTERNAL_ERROR',
            message: 'Internal error',
            request_id: 'req-test',
            retryable: false,
          },
          { status: 500 },
        ),
      ),
    );
    const capture = captureEnrollments();
    const { container } = renderAt(
      `/admin/nodes/new?reinstall=${SAFETY_FAILED_NODE_ID}`,
      'en',
    );
    try {
      expect(await screen.findByTestId('enr-target-error')).toBeInTheDocument();
      const target = screen.getByTestId('enr-target-select');
      // The node from the link stays chosen, and nothing is made for a new
      // node until the operator chooses one.
      expect(target).toHaveValue(SAFETY_FAILED_NODE_ID);
      expect(
        within(target).getByRole('option', { name: 'The node from the link' }),
      ).toBeInTheDocument();
      expect(container.querySelector('#enr-name')).toBeNull();
      const submit = screen.getByTestId('create-enrollment-submit-btn');
      expect(submit).toBeDisabled();

      await user.selectOptions(target, '');
      expect(submit).toBeEnabled();
      expect(container.querySelector('#enr-name')).not.toBeNull();
      expect(capture.bodies).toHaveLength(0);
    } finally {
      capture.stop();
    }
  }, 20000);

  it('TestAT07_ANodeStillInServiceOffersNoReinstall', async () => {
    renderAt(`/admin/nodes/${PRIMARY_NODE_ID}`, 'en');
    await screen.findByTestId('revoke-node-identity-btn');
    expect(screen.queryByTestId('node-reinstall')).not.toBeInTheDocument();
  }, 20000);

  it('TestAT06_EnrollmentCodeCanLastUpTo30Days', async () => {
    const user = userEvent.setup();
    const capture = captureEnrollments();
    const { container } = renderAt('/admin/nodes/new', 'en');
    try {
      await screen.findByTestId('admin-add-node-page');
      const expires = field(container, 'enr-expires');
      await user.clear(expires);
      await user.type(expires, '720');
      expect(screen.queryByTestId('enr-expires-problem')).not.toBeInTheDocument();
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      expect(capture.bodies[0]).toMatchObject({ expires_in_seconds: 2592000 });
    } finally {
      capture.stop();
    }
  }, 20000);

  it('TestAT06_AnEmptyValidityLeavesTheDefaultToControl', async () => {
    const user = userEvent.setup();
    const capture = captureEnrollments();
    const { container } = renderAt('/admin/nodes/new', 'en');
    try {
      await screen.findByTestId('admin-add-node-page');
      await user.selectOptions(screen.getByTestId('enr-delivery-select'), 'installer');
      const expires = field(container, 'enr-expires');
      expect(expires).toHaveValue(0.25);
      await user.clear(expires);
      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      expect(capture.bodies[0]).toMatchObject({ delivery: 'installer' });
      expect(capture.bodies[0]).not.toHaveProperty('expires_in_seconds');
    } finally {
      capture.stop();
    }
  }, 20000);
});
