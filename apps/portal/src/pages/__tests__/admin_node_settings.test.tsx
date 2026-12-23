import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { PRIMARY_GROUP_ID, PRIMARY_NODE_ID, SECONDARY_GROUP_ID } from '../../mocks/data';
import { setMockNodeOverride, setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The node settings form offers the operator's own groups, starts a node
// without a capacity with empty speed fields, and sends only what changed.
// Control recomputes the node's policy whenever the groups or the capacity
// are sent, so a new note alone must not send them.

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

function capturePatches(): { sent: Record<string, unknown>[]; stop: () => void } {
  const sent: Record<string, unknown>[] = [];
  const listener = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    if (
      request.method.toUpperCase() !== 'PATCH' ||
      path !== `/api/v1/admin/nodes/${PRIMARY_NODE_ID}`
    ) {
      return;
    }
    void request
      .clone()
      .json()
      .then((body) => sent.push(body as Record<string, unknown>))
      .catch(() => sent.push({}));
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

async function typeInto(
  user: ReturnType<typeof userEvent.setup>,
  el: HTMLElement,
  text: string,
) {
  await user.clear(el);
  if (text !== '') {
    await user.click(el);
    await user.paste(text);
  }
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

async function openSettings() {
  await screen.findByTestId('admin-node-detail-page');
  await screen.findByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`);
}

afterEach(() => {
  cleanup();
});

const LOCALES = [
  {
    locale: 'en',
    unchanged: 'Nothing changed, so nothing was saved.',
    saved:
      'Saved. The name, region and notes stay on the control server, so the node has nothing to apply.',
    downRequired: 'Download speed: Required',
    noCapacity: 'This node has no capacity set.',
    groupName: 'Standard Member Exits',
  },
  {
    locale: 'zh-TW',
    unchanged: '沒有變更，所以沒有儲存。',
    saved: '已儲存。名稱、地區與備註只保存在控制伺服器，節點不需要套用任何設定。',
    downRequired: '下行速率：必須填寫',
    noCapacity: '這個節點還沒有設定容量。',
    groupName: 'Standard Member Exits',
  },
] as const;

describe('Admin node settings form', () => {
  for (const c of LOCALES) {
    it(`TestNODE03_NodeSettingsOffersTheOperatorsGroupsAndSendsOnlyWhatChanged_${c.locale}`, async () => {
      const user = userEvent.setup();
      const capture = capturePatches();
      const { container } = renderNode(c.locale);
      try {
        await openSettings();
        const groups = screen.getByTestId('edit-node-groups');
        expect(within(groups).getByText(c.groupName)).toBeInTheDocument();
        expect(screen.getByTestId(`edit-node-group-${PRIMARY_GROUP_ID}`)).toBeChecked();
        expect(
          screen.getByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`),
        ).not.toBeChecked();
        expect(screen.getByTestId('edit-node-up')).toHaveValue('1000000000');
        expect(screen.getByTestId('edit-node-down')).toHaveValue('1000000000');

        // Saving before any change sends nothing and says so.
        await user.click(screen.getByTestId('save-node-patch-btn'));
        expect(await screen.findByTestId('node-settings-unchanged')).toHaveTextContent(
          c.unchanged,
        );
        await settle();
        expect(capture.sent).toHaveLength(0);

        await typeInto(user, screen.getByTestId('edit-node-notes'), 'Moved to rack 4');
        await user.click(screen.getByTestId('save-node-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]).toEqual({ notes: 'Moved to rack 4' });
        expect(await screen.findByTestId('node-saved-banner')).toHaveTextContent(c.saved);

        await waitFor(() =>
          expect(screen.getByTestId('edit-node-notes')).toHaveValue('Moved to rack 4'),
        );
        await user.click(screen.getByTestId(`edit-node-group-${SECONDARY_GROUP_ID}`));
        await user.click(screen.getByTestId('save-node-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(2));
        expect(capture.sent[1]).toEqual({
          member_group_ids: [PRIMARY_GROUP_ID, SECONDARY_GROUP_ID],
        });

        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestFUP04_NodeWithoutCapacityStartsEmptyAndNeedsBothSpeeds_${c.locale}`, async () => {
      setMockNodeOverride(PRIMARY_NODE_ID, { capacity: null });
      const user = userEvent.setup();
      const capture = capturePatches();
      const { container } = renderNode(c.locale);
      try {
        await openSettings();
        expect(screen.getByTestId('edit-node-up')).toHaveValue('');
        expect(screen.getByTestId('edit-node-down')).toHaveValue('');
        expect(screen.getByTestId('edit-node-capacity-hint')).toHaveTextContent(
          c.noCapacity,
        );
        expect(screen.getByTestId('clear-capacity-checkbox')).toBeDisabled();

        // A new name alone keeps the node without a capacity.
        await typeInto(user, screen.getByTestId('edit-node-name'), 'Tokyo 2');
        await user.click(screen.getByTestId('save-node-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(1));
        expect(capture.sent[0]).toEqual({ name: 'Tokyo 2' });

        await waitFor(() =>
          expect(screen.getByTestId('edit-node-name')).toHaveValue('Tokyo 2'),
        );
        await typeInto(user, screen.getByTestId('edit-node-up'), '300000000');
        await user.click(screen.getByTestId('save-node-patch-btn'));
        expect(await screen.findByTestId('node-settings-problems')).toHaveTextContent(
          c.downRequired,
        );
        await settle();
        expect(capture.sent).toHaveLength(1);

        await typeInto(user, screen.getByTestId('edit-node-down'), '600000000');
        await user.click(screen.getByTestId('save-node-patch-btn'));
        await waitFor(() => expect(capture.sent).toHaveLength(2));
        expect(capture.sent[1]).toEqual({
          capacity: {
            up_bps: 300000000,
            down_bps: 600000000,
            member_up_bps_cap: null,
            member_down_bps_cap: null,
          },
        });

        await assertAccessible(container);
      } finally {
        capture.stop();
      }
    }, 20000);
  }
});
