import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { NetworkError, parseApiError } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider, type MockPersona } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { retryCanHelp } from '../../lib/loadRetry';
import {
  PRIMARY_ENROLLMENT_ID,
  PRIMARY_MEMBER_ID,
  PRIMARY_NODE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §18: a page whose main read failed still names itself, so the reader knows
// where they are, and offers a retry when reading again could help: no
// answer, a server failure, a busy server or an answer the server marked as
// worth retrying. A refusal or a missing record would answer the same way
// again, so it gets no retry.

const LOCALES: ReadonlyArray<readonly [Locale, Record<TranslationKey, string>]> = [
  ['zh-TW', zhTW],
  ['en', en],
];

function renderAt(path: string, persona: MockPersona, locale: Locale) {
  cleanup();
  setMockPersona(persona);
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

function errorBody(code: string, requestId: string, retryable: boolean) {
  return {
    error: { code, message: 'Read failed.', request_id: requestId, retryable },
  };
}

// Fails reads of `endpoint` with a server failure until the switch turns it
// off; after that the usual mock answers.
function failReads(endpoint: string, requestId: string): { stop: () => void } {
  let failing = true;
  server.use(
    http.get(endpoint, () =>
      failing
        ? HttpResponse.json(errorBody('DEPENDENCY_UNAVAILABLE', requestId, true), {
            status: 503,
          })
        : undefined,
    ),
  );
  return {
    stop: () => {
      failing = false;
    },
  };
}

describe('when a retry can help', () => {
  it('Test18_RetryHelpsOnlyWhenReadingAgainCould', () => {
    expect(retryCanHelp(new NetworkError(new TypeError('Failed to fetch')))).toBe(true);
    for (const status of [500, 502, 503, 408, 429]) {
      expect(retryCanHelp(parseApiError(status, errorBody('X', 'r', false)))).toBe(true);
    }
    expect(retryCanHelp(parseApiError(409, errorBody('X', 'r', true)))).toBe(true);
    for (const status of [400, 403, 404, 409]) {
      expect(retryCanHelp(parseApiError(status, errorBody('X', 'r', false)))).toBe(false);
    }
    expect(retryCanHelp(null)).toBe(false);
  });
});

const PAGES: ReadonlyArray<{
  name: string;
  path: string;
  persona: MockPersona;
  endpoint: string;
  title: TranslationKey;
  testId: string;
}> = [
  {
    name: 'Overview',
    path: '/admin',
    persona: 'admin',
    endpoint: '/api/v1/admin/nodes',
    title: 'nav.admin.overview',
    testId: 'admin-overview-error',
  },
  {
    name: 'AdminDevices',
    path: '/admin/devices?connections_only=true&traffic_only=true',
    persona: 'admin',
    endpoint: '/api/v1/admin/devices',
    title: 'nav.admin.devices',
    testId: 'admin-devices-query-error',
  },
  {
    name: 'NodePage',
    path: `/admin/nodes/${PRIMARY_NODE_ID}`,
    persona: 'admin',
    endpoint: '/api/v1/admin/nodes/:nodeId',
    title: 'pageTitle.adminNode',
    testId: 'node-detail-error',
  },
  {
    name: 'MemberPage',
    path: `/admin/members/${PRIMARY_MEMBER_ID}`,
    persona: 'admin',
    endpoint: '/api/v1/admin/members/:memberId',
    title: 'pageTitle.adminMember',
    testId: 'member-detail-error',
  },
  {
    name: 'EnrollmentPage',
    path: `/admin/enrollments/${PRIMARY_ENROLLMENT_ID}`,
    persona: 'admin',
    endpoint: '/api/v1/admin/enrollments/:enrollmentId',
    title: 'admin.enrollment.detail.title',
    testId: 'enrollment-detail-error',
  },
  {
    name: 'FleetUpdates',
    path: '/admin/updates',
    persona: 'admin',
    endpoint: '/api/v1/admin/releases',
    title: 'nav.admin.updates',
    testId: 'admin-updates-error',
  },
  {
    name: 'FairUse',
    path: '/admin/policies/fup',
    persona: 'admin',
    endpoint: '/api/v1/admin/policies',
    title: 'nav.admin.fup',
    testId: 'admin-fup-error',
  },
  {
    name: 'DnsProtection',
    path: '/admin/policies/dns',
    persona: 'admin',
    endpoint: '/api/v1/admin/policies',
    title: 'nav.admin.dns',
    testId: 'admin-dns-error',
  },
  {
    name: 'MyService',
    path: '/member/service',
    persona: 'member_active',
    endpoint: '/api/v1/member/me',
    title: 'nav.member.service',
    testId: 'member-service-error',
  },
  {
    name: 'Billing',
    path: '/member/billing',
    persona: 'member_active',
    endpoint: '/api/v1/member/me',
    title: 'nav.member.billing',
    testId: 'member-billing-error',
  },
  {
    name: 'MyDevices',
    path: '/member/devices',
    persona: 'member_active',
    endpoint: '/api/v1/member/devices',
    title: 'nav.member.devices',
    testId: 'member-devices-error',
  },
];

describe('a page whose main read failed', () => {
  for (const page of PAGES) {
    for (const [locale, dict] of LOCALES) {
      it(`Test18_${page.name}KeepsItsHeadingAndLoadsOnRetry_${locale}`, async () => {
        const reads = failReads(page.endpoint, `req-${page.testId}`);
        const user = userEvent.setup();
        const { container } = renderAt(page.path, page.persona, locale);

        const alert = await screen.findByTestId(page.testId);
        expect(alert).toHaveTextContent(`req-${page.testId}`);
        expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(
          dict[page.title],
        );
        await assertAccessible(container);

        reads.stop();
        await user.click(screen.getByTestId(`${page.testId}-retry-btn`));

        await waitFor(() =>
          expect(screen.queryByTestId(page.testId)).not.toBeInTheDocument(),
        );
      }, 20000);
    }
  }

  it('Test18_AMissingNodeKeepsTheHeadingAndOffersNoRetry', async () => {
    renderAt('/admin/nodes/00000000-0000-4000-8000-000000000000', 'admin', 'en');

    expect(await screen.findByTestId('node-detail-error')).toBeInTheDocument();
    expect(screen.getByRole('heading', { level: 1 })).toHaveTextContent(
      en['pageTitle.adminNode'],
    );
    expect(screen.queryByTestId('node-detail-error-retry-btn')).not.toBeInTheDocument();
  });

  it('Test18_ARefusedReadOffersNoRetry', async () => {
    server.use(
      http.get('/api/v1/admin/members/:memberId', () =>
        HttpResponse.json(errorBody('FORBIDDEN', 'req-forbidden', false), {
          status: 403,
        }),
      ),
    );
    renderAt(`/admin/members/${PRIMARY_MEMBER_ID}`, 'admin', 'en');

    expect(await screen.findByTestId('member-detail-error')).toBeInTheDocument();
    expect(screen.queryByTestId('member-detail-error-retry-btn')).not.toBeInTheDocument();
  });
});

describe('a list or section whose read failed', () => {
  for (const [locale] of LOCALES) {
    it(`Test18_TheNodeListLoadsOnRetry_${locale}`, async () => {
      const reads = failReads('/api/v1/admin/nodes', 'req-node-list');
      const user = userEvent.setup();
      renderAt('/admin/nodes', 'admin', locale);

      expect(await screen.findByTestId('admin-nodes-error')).toHaveTextContent(
        'req-node-list',
      );
      reads.stop();
      await user.click(screen.getByTestId('admin-nodes-error-retry-btn'));

      expect(
        await screen.findByTestId(`node-identity-${PRIMARY_NODE_ID}`),
      ).toBeInTheDocument();
      expect(screen.queryByTestId('admin-nodes-error')).not.toBeInTheDocument();
    }, 20000);

    it(`Test18_TheMemberListLoadsOnRetry_${locale}`, async () => {
      const reads = failReads('/api/v1/admin/members', 'req-member-list');
      const user = userEvent.setup();
      renderAt('/admin/members', 'admin', locale);

      expect(await screen.findByTestId('admin-members-error')).toHaveTextContent(
        'req-member-list',
      );
      reads.stop();
      await user.click(screen.getByTestId('admin-members-error-retry-btn'));

      await waitFor(() =>
        expect(screen.queryByTestId('admin-members-error')).not.toBeInTheDocument(),
      );
    }, 20000);
  }
});
