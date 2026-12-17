import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { type Release, type ReleaseListResponse } from '../../api';
import { getUserErrorMessage } from '../../api/errors';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  PRIMARY_RELEASE_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The release and update page lists every registered release, as the spec's
// admin page table asks (available releases, architectures, compatibility and
// the current fleet default): its version and sequence, architectures,
// signature check, approval for updates, whether nodes may keep running it and
// what it needs, all in words. A code the portal does not know keeps what
// control sent.

function renderUpdatesPage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/updates']}>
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

function fill(text: string, params: Record<string, string | number>): string {
  return Object.entries(params).reduce(
    (out, [name, value]) => out.replace(`{${name}}`, String(value)),
    text,
  );
}

function serveReleases(list: ReleaseListResponse): void {
  server.use(http.get('/api/v1/admin/releases', () => HttpResponse.json(list)));
}

const NEW_RELEASE_ID = '22222222-0000-4000-8000-000000000157';
const REGISTERED_AT = '2026-10-28T14:02:00Z';

afterEach(() => {
  cleanup();
});

describe('release and update page lists every registered release', () => {
  it('TestUPD02_MockReleasesHaveTheStatesTheseTestsExpect', () => {
    const list = createInitialMockState('admin').releaseList;
    expect(list.items.map((r) => r.release_id)).toEqual([
      PRIMARY_RELEASE_ID,
      FALLBACK_RELEASE_ID,
    ]);
    const [primary, fallback] = list.items as [Release, Release];
    expect(primary).toMatchObject({
      product_version: '1.1.0',
      release_sequence: '42',
      registered_at: REGISTERED_AT,
      verification_state: 'verified',
      verification_error: null,
      support_state: 'approved',
      serving_allowed: true,
      is_fleet_default: false,
      architectures: ['amd64', 'arm64'],
    });
    expect(primary.compatibility).toMatchObject({
      control_api_major: 1,
      minimum_updater_version: '1.0.0',
      state_schema_from: [1],
      state_schema_to: 1,
      requires_service_restart: true,
    });
    expect(fallback).toMatchObject({
      product_version: '1.0.9',
      release_sequence: '41',
      is_fleet_default: true,
    });
    expect(fallback.compatibility.requires_service_restart).toBe(false);
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestUPD02_UpdatePageListsEveryRegisteredReleaseInWords_${locale}`, async () => {
      const { container } = renderUpdatesPage(locale);
      const table = await screen.findByTestId('registered-releases-table', undefined, {
        timeout: 10000,
      });
      expect(
        screen.getByRole('table', { name: dict['admin.updates.releases.title'] }),
      ).toBe(table);
      for (const column of [
        'release',
        'architectures',
        'signature',
        'support',
        'serving',
        'compatibility',
        'registered',
      ] as const) {
        expect(
          within(table).getByRole('columnheader', {
            name: dict[`admin.updates.releases.col.${column}`],
          }),
        ).toBeInTheDocument();
      }
      expect(within(table).getAllByRole('row')).toHaveLength(3);

      const primary = PRIMARY_RELEASE_ID;
      const name = screen.getByTestId(`release-name-${primary}`);
      expect(name).toHaveTextContent('1.1.0');
      expect(name).toHaveTextContent(
        fill(dict['admin.updates.releases.sequence'], { sequence: '42' }),
      );
      expect(screen.queryByTestId(`release-fleet-default-${primary}`)).toBeNull();
      const architectures = `${dict['node.architecture.amd64']}, ${dict['node.architecture.arm64']}`;
      expect(screen.getByTestId(`release-architectures-${primary}`).textContent).toBe(
        architectures,
      );
      expect(screen.getByTestId(`release-signature-${primary}`).textContent).toBe(
        dict['admin.dns.releaseSupportForm.verification.verified'],
      );
      expect(screen.getByTestId(`release-support-${primary}`).textContent).toBe(
        dict['admin.updates.support.approved'],
      );
      expect(screen.getByTestId(`release-serving-${primary}`).textContent).toBe(
        dict['common.yes'],
      );
      const compatibility = screen.getByTestId(`release-compatibility-${primary}`);
      for (const line of [
        fill(dict['admin.updates.releases.controlApi'], { major: 1 }),
        fill(dict['admin.updates.releases.minimumUpdater'], { version: '1.0.0' }),
        fill(dict['admin.updates.releases.stateSchema'], { from: '1', to: 1 }),
        dict['admin.updates.restartRequiredYes'],
      ]) {
        expect(within(compatibility).getByText(line)).toBeInTheDocument();
      }
      expect(screen.getByTestId(`release-registered-${primary}`).textContent).toBe(
        formatLocaleWithUtc(REGISTERED_AT, locale),
      );

      const fallback = FALLBACK_RELEASE_ID;
      expect(screen.getByTestId(`release-name-${fallback}`)).toHaveTextContent('1.0.9');
      expect(screen.getByTestId(`release-fleet-default-${fallback}`).textContent).toBe(
        dict['admin.updates.releases.fleetDefault'],
      );
      expect(
        within(screen.getByTestId(`release-compatibility-${fallback}`)).getByText(
          dict['admin.updates.restartRequiredNo'],
        ),
      ).toBeInTheDocument();

      // The table shows no code in place of words.
      for (const code of ['amd64', 'arm64', 'verified', 'not_approved', 'true']) {
        expect(table.textContent).not.toContain(code);
      }

      // The release picker names architectures in words too.
      expect(
        within(screen.getByTestId('target-release-select')).getByRole('option', {
          name: fill(dict['admin.updates.releaseOption'], {
            version: '1.1.0',
            sequence: '42',
            arch: architectures,
          }),
        }),
      ).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_ReleaseStatesInWordsAndUnknownCodesKept_${locale}`, async () => {
      const list = createInitialMockState('admin').releaseList;
      const [primary, fallback] = list.items as [Release, Release];
      primary.architectures = [
        'amd64',
        'riscv64' as unknown as Release['architectures'][number],
      ];
      primary.verification_state = 'rejected';
      primary.verification_error = 'SIGNATURE_INVALID';
      primary.support_state = 'revoked';
      primary.serving_allowed = false;
      fallback.verification_state = 'verifying';
      fallback.support_state = 'not_approved';
      const later = structuredClone(primary);
      later.release_id = NEW_RELEASE_ID;
      later.product_version = '1.2.0';
      later.release_sequence = '43';
      later.verification_state =
        'later_state' as unknown as Release['verification_state'];
      later.verification_error =
        'SOME_LATER_ERROR' as unknown as Release['verification_error'];
      later.support_state = 'later_support' as unknown as Release['support_state'];
      list.items.push(later);
      serveReleases(list);

      const { container } = renderUpdatesPage(locale);
      await screen.findByTestId('registered-releases-table', undefined, {
        timeout: 10000,
      });
      const id = PRIMARY_RELEASE_ID;
      expect(screen.getByTestId(`release-architectures-${id}`).textContent).toBe(
        `${dict['node.architecture.amd64']}, riscv64`,
      );
      expect(screen.getByTestId(`release-signature-${id}`)).toHaveTextContent(
        dict['admin.dns.releaseSupportForm.verification.rejected'],
      );
      expect(screen.getByTestId(`release-signature-error-${id}`).textContent).toBe(
        getUserErrorMessage('SIGNATURE_INVALID', locale),
      );
      expect(screen.getByTestId(`release-support-${id}`).textContent).toBe(
        dict['admin.updates.support.revoked'],
      );
      expect(screen.getByTestId(`release-serving-${id}`).textContent).toBe(
        dict['common.no'],
      );

      expect(
        screen.getByTestId(`release-signature-${FALLBACK_RELEASE_ID}`).textContent,
      ).toBe(dict['admin.dns.releaseSupportForm.verification.verifying']);
      expect(
        screen.getByTestId(`release-support-${FALLBACK_RELEASE_ID}`).textContent,
      ).toBe(dict['admin.updates.support.notApproved']);

      expect(screen.getByTestId(`release-signature-${NEW_RELEASE_ID}`)).toHaveTextContent(
        'later_state',
      );
      expect(
        screen.getByTestId(`release-signature-error-${NEW_RELEASE_ID}`).textContent,
      ).toBe('SOME_LATER_ERROR');
      expect(screen.getByTestId(`release-support-${NEW_RELEASE_ID}`).textContent).toBe(
        'later_support',
      );
      // No release is approved, so the picker offers none.
      expect(screen.getByTestId('no-approved-release-note')).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_NoRegisteredReleaseSaysSo_${locale}`, async () => {
      const list = createInitialMockState('admin').releaseList;
      list.items = [];
      list.fleet.fleet_default_release_id = null;
      list.fleet.serving_release_ids = [];
      serveReleases(list);

      const { container } = renderUpdatesPage(locale);
      const none = await screen.findByTestId('registered-releases-none', undefined, {
        timeout: 10000,
      });
      expect(none.textContent).toBe(dict['admin.updates.releases.none']);
      expect(screen.queryByTestId('registered-releases-table')).toBeNull();
      expect(screen.getByTestId('fleet-default-release')).toHaveTextContent(
        fill(dict['admin.updates.currentFleetDefault'], {
          release: dict['common.none'],
        }),
      );
      await assertAccessible(container);
    }, 20000);
  }
});
