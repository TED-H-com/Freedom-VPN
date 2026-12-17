import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { OperationResource } from '../../api';
import { AppRoutes } from '../../App';
import { OperationBanner } from '../../components/common/OperationBanner';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  PRIMARY_NODE_ID,
  SECONDARY_GROUP_ID,
} from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Control stores a node's name, region or notes at once and answers 200, so
// the node has nothing to apply. A group or capacity change gets a new
// configuration generation and an operation that ends only when the node
// reports that generation applied. The page follows that operation: saved and
// waiting to apply until the node confirms, then applied, with the time it
// was confirmed kept in view.

function renderNode(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={[`/admin/nodes/${PRIMARY_NODE_ID}`]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

// Holds every operation read until released, so the panel stays on the
// operation control first answered with: the node has not confirmed yet.
function holdOperationReads(): { release: () => void } {
  let held = true;
  server.use(
    http.get('/api/v1/admin/operations/:operationId', () => {
      if (!held) {
        return undefined;
      }
      const envelope = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.ErrorEnvelope);
      return HttpResponse.json(
        {
          error: {
            ...envelope.error,
            code: 'SERVICE_UNAVAILABLE',
            message: 'Held by the test.',
            retryable: true,
            details: {},
          },
        },
        { status: 503 },
      );
    }),
  );
  return {
    release: () => {
      held = false;
    },
  };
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

// The mock marks a settings change confirmed at this time.
const CONFIRMED_AT = '2026-10-28T15:05:10Z';

describe('node settings until the node applies them', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE03_GroupChangeWaitsForTheNodeThenSaysWhenItApplied_${locale}`, async () => {
      const hold = holdOperationReads();
      const user = userEvent.setup();
      const { container } = renderNode(locale);
      await screen.findByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`);
      expect(screen.getByTestId('desired-config-gen')).toHaveTextContent('128');
      expect(screen.getByTestId('observed-config-gen')).toHaveTextContent('128');

      await user.click(screen.getByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`));
      await user.click(screen.getByTestId('save-node-patch-btn'));

      // Saved, waiting to apply: the node has not confirmed the new generation.
      const banner = await screen.findByTestId('operation-banner');
      expect(banner).toHaveAttribute('data-operation-status', 'running');
      expect(within(banner).getByTestId('operation-status-headline')).toHaveTextContent(
        dict['op.savedPendingApply'],
      );
      expect(within(banner).getByTestId('op-generations').textContent).toBe(
        fill(dict['op.generationsLabel'], { desired: '129', observed: '128' }),
      );
      const step = within(banner).getByTestId('op-step-agent_policy');
      expect(step).toHaveAttribute('data-step-status', 'pending');
      expect(step).toHaveTextContent(dict['op.step.agent_policy']);
      expect(within(banner).queryByTestId('operation-confirmed-at')).toBeNull();
      expect(screen.queryByTestId('node-saved-banner')).toBeNull();
      await waitFor(() =>
        expect(screen.getByTestId('desired-config-gen')).toHaveTextContent('129'),
      );
      expect(screen.getByTestId('observed-config-gen')).toHaveTextContent('128');

      // The node confirms: applied, with the time it was confirmed.
      hold.release();
      await waitFor(
        () =>
          expect(screen.getByTestId('operation-banner')).toHaveAttribute(
            'data-operation-status',
            'succeeded',
          ),
        { timeout: 8000 },
      );
      const done = screen.getByTestId('operation-banner');
      expect(within(done).getByTestId('operation-status-headline')).toHaveTextContent(
        dict['op.completedApplied'],
      );
      expect(within(done).getByTestId('operation-confirmed-at').textContent).toBe(
        fill(dict['op.confirmedAt'], {
          time: formatLocaleWithUtc(CONFIRMED_AT, locale),
        }),
      );
      await waitFor(() =>
        expect(screen.getByTestId('observed-config-gen')).toHaveTextContent('129'),
      );

      await assertAccessible(container);
    }, 20000);

    it(`TestNODE03_NameChangeIsSavedAtOnceWithNothingToApply_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderNode(locale);
      await screen.findByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`);

      const name = screen.getByTestId('edit-node-name');
      await user.clear(name);
      await user.click(name);
      await user.paste('Tokyo 2');
      await user.click(screen.getByTestId('save-node-patch-btn'));

      expect((await screen.findByTestId('node-saved-banner')).textContent).toBe(
        dict['admin.nodeDetail.savedDataOnly'],
      );
      expect(screen.queryByTestId('operation-banner')).toBeNull();
      expect(screen.getByTestId('desired-config-gen')).toHaveTextContent('128');
      expect(screen.getByTestId('observed-config-gen')).toHaveTextContent('128');

      await assertAccessible(container);
    }, 20000);

    it(`TestNODE02_FinishedChangeKeepsTheTimeItWasConfirmed_${locale}`, () => {
      const op: OperationResource = structuredClone(
        CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation,
      );
      op.status = 'succeeded';
      op.completed_at = '2026-10-28T16:01:00Z';
      const { rerender } = render(
        <I18nProvider initialLocale={locale}>
          <OperationBanner operation={op} scope="admin" />
        </I18nProvider>,
      );
      expect(screen.getByTestId('operation-confirmed-at').textContent).toBe(
        fill(dict['op.confirmedAt'], {
          time: formatLocaleWithUtc('2026-10-28T16:01:00Z', locale),
        }),
      );

      // A failed change has no confirmation time to show.
      const failed: OperationResource = { ...op, status: 'failed' };
      rerender(
        <I18nProvider initialLocale={locale}>
          <OperationBanner operation={failed} scope="admin" />
        </I18nProvider>,
      );
      expect(screen.queryByTestId('operation-confirmed-at')).toBeNull();

      // Members read their own words for a finished change.
      rerender(
        <I18nProvider initialLocale={locale}>
          <OperationBanner operation={op} scope="member" />
        </I18nProvider>,
      );
      expect(screen.queryByTestId('operation-confirmed-at')).toBeNull();
      cleanup();
    });
  }
});
