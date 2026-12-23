import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import {
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  OFFLINE_NODE_ID,
  PRIMARY_NODE_ID,
  PRIMARY_RELEASE_ID,
  SAFETY_FAILED_NODE_ID,
} from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Admin screens name each release by its version from the release list (the
// node list, the node page and an update batch with its targets), not by the
// release ID. A release the list does not have, or every release while the
// list cannot be read, keeps its ID, so a screen never names a version it
// cannot see.

function renderAdmin(locale: Locale, path: string) {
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

// The mock release list names the primary release 1.1.0 and the fallback
// release, the fleet default, 1.0.9.
const PRIMARY_VERSION = '1.1.0';
const FALLBACK_VERSION = '1.0.9';
const UNLISTED_RELEASE_ID = '0f8c2a7e-4b1d-4e6a-9c3f-5d2e8b7a1c91';
const UNLISTED_NODE_ID = '22222222-0000-4000-8000-000000000155';

describe('admin screens name releases by version', () => {
  it('TestUPD02_MockReleasesHaveTheVersionsTheseTestsExpect', () => {
    const state = createInitialMockState('admin');
    const versions = Object.fromEntries(
      state.releaseList.items.map((r) => [r.release_id, r.product_version]),
    );
    expect(versions[PRIMARY_RELEASE_ID]).toBe(PRIMARY_VERSION);
    expect(versions[FALLBACK_RELEASE_ID]).toBe(FALLBACK_VERSION);
    expect(state.nodes[PRIMARY_NODE_ID]?.releases).toEqual({
      current_release_id: PRIMARY_RELEASE_ID,
      desired_release_id: PRIMARY_RELEASE_ID,
      last_good_release_id: FALLBACK_RELEASE_ID,
    });
    expect(state.updateBatch.release_id).toBe(PRIMARY_RELEASE_ID);
  });

  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodeListNamesCurrentAndTargetReleaseByVersion_${locale}`, async () => {
      const { container } = renderAdmin(locale, '/admin/nodes');
      await screen.findByTestId(`node-releases-${PRIMARY_NODE_ID}`);
      await waitFor(() =>
        expect(screen.getByTestId(`node-releases-${PRIMARY_NODE_ID}`).textContent).toBe(
          `${PRIMARY_VERSION} → ${PRIMARY_VERSION}`,
        ),
      );
      const text = container.textContent ?? '';
      expect(text).not.toContain(PRIMARY_RELEASE_ID);
      expect(text).not.toContain(FALLBACK_RELEASE_ID);
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE02_NodePageNamesTargetCurrentAndLastGoodReleaseByVersion_${locale}`, async () => {
      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      await screen.findByTestId('node-desired-release');
      await waitFor(() =>
        expect(screen.getByTestId('node-desired-release').textContent).toBe(
          PRIMARY_VERSION,
        ),
      );
      expect(screen.getByTestId('node-observed-release').textContent).toBe(
        fill(dict['admin.nodeDetail.releaseObserved'], {
          current: PRIMARY_VERSION,
          lastGood: FALLBACK_VERSION,
        }),
      );
      const text = container.textContent ?? '';
      expect(text).not.toContain(PRIMARY_RELEASE_ID);
      expect(text).not.toContain(FALLBACK_RELEASE_ID);
      await assertAccessible(container);
    }, 20000);

    it(`TestNODE02_ReleaseMissingFromTheListKeepsItsId_${locale}`, async () => {
      setMockNodeOverride(UNLISTED_NODE_ID, {
        name: 'Unlisted release node',
        releases: {
          current_release_id: null,
          desired_release_id: UNLISTED_RELEASE_ID,
          last_good_release_id: FALLBACK_RELEASE_ID,
        },
      });

      renderAdmin(locale, `/admin/nodes/${UNLISTED_NODE_ID}`);
      await screen.findByTestId('node-observed-release');
      // The last good release is listed, so its version shows once the list
      // has loaded; the unlisted target keeps its ID.
      await waitFor(() =>
        expect(screen.getByTestId('node-observed-release').textContent).toBe(
          fill(dict['admin.nodeDetail.releaseObserved'], {
            current: dict['admin.nodeDetail.releaseNotReported'],
            lastGood: FALLBACK_VERSION,
          }),
        ),
      );
      expect(screen.getByTestId('node-desired-release').textContent).toBe(
        UNLISTED_RELEASE_ID,
      );

      renderAdmin(locale, '/admin/nodes');
      await screen.findByTestId(`node-releases-${UNLISTED_NODE_ID}`);
      await waitFor(() =>
        expect(screen.getByTestId(`node-releases-${PRIMARY_NODE_ID}`).textContent).toBe(
          `${PRIMARY_VERSION} → ${PRIMARY_VERSION}`,
        ),
      );
      // A release the node has not reported says so; it is not "None".
      expect(screen.getByTestId(`node-releases-${UNLISTED_NODE_ID}`).textContent).toBe(
        `${dict['common.notReported']} → ${UNLISTED_RELEASE_ID}`,
      );
    }, 20000);

    it(`TestNODE02_NodePageKeepsReleaseIdsWhenTheReleaseListCannotBeRead_${locale}`, async () => {
      let releaseReads = 0;
      server.use(
        http.get('/api/v1/admin/releases', () => {
          releaseReads += 1;
          return HttpResponse.json(
            {
              error: {
                code: 'INTERNAL_ERROR',
                message: 'Internal error.',
                request_id: 'c7d1a7e2-3f4d-4e5a-9b6c-7d8e9f0a1b2d',
                retryable: false,
                details: {},
              },
            },
            { status: 500 },
          );
        }),
      );

      const { container } = renderAdmin(locale, `/admin/nodes/${PRIMARY_NODE_ID}`);
      await screen.findByTestId('node-desired-release');
      await waitFor(() => expect(releaseReads).toBe(1));
      // The node page still loads; each release keeps its ID.
      expect(screen.getByTestId('node-desired-release').textContent).toBe(
        PRIMARY_RELEASE_ID,
      );
      expect(screen.getByTestId('node-observed-release').textContent).toBe(
        fill(dict['admin.nodeDetail.releaseObserved'], {
          current: PRIMARY_RELEASE_ID,
          lastGood: FALLBACK_RELEASE_ID,
        }),
      );
      expect(screen.getByTestId('node-status-section')).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestUPD02_UpdateBatchNamesItsReleaseAndEachTargetsReleaseByVersion_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, '/admin/updates');
      const batchRelease = await screen.findByTestId('batch-release', undefined, {
        timeout: 10000,
      });
      expect(batchRelease.textContent).toBe(
        fill(dict['admin.updates.batchRelease'], { release: PRIMARY_VERSION }),
      );
      expect(screen.getByTestId(`target-versions-${PRIMARY_NODE_ID}`).textContent).toBe(
        `${PRIMARY_VERSION} → ${PRIMARY_VERSION}`,
      );
      // The rolled back node runs the fallback release again.
      expect(
        screen.getByTestId(`target-versions-${SAFETY_FAILED_NODE_ID}`).textContent,
      ).toBe(`${FALLBACK_VERSION} → ${PRIMARY_VERSION}`);
      expect(screen.getByTestId(`target-versions-${OFFLINE_NODE_ID}`).textContent).toBe(
        `${FALLBACK_VERSION} → ${PRIMARY_VERSION}`,
      );

      await user.click(screen.getByTestId(`inspect-target-${SAFETY_FAILED_NODE_ID}`));
      await screen.findByTestId('target-detail-rollback-health-section');
      expect(screen.getByTestId('target-detail-restored-release-id').textContent).toBe(
        FALLBACK_VERSION,
      );
      expect(screen.getByTestId('target-detail-previous-release-id').textContent).toBe(
        PRIMARY_VERSION,
      );

      const text = container.textContent ?? '';
      expect(text).not.toContain(PRIMARY_RELEASE_ID);
      expect(text).not.toContain(FALLBACK_RELEASE_ID);
      await assertAccessible(container);
    }, 20000);
  }
});
