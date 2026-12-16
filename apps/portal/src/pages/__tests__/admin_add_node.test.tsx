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
import { PRIMARY_GROUP_ID, SECONDARY_GROUP_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §6.1: an enrollment needs only its delivery. The node's name, region and
// groups are the operator's to choose, so the form starts empty and offers
// the groups control lists.

function renderAddNodePage(locale: Locale) {
  cleanup();
  setMockPersona('admin');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/admin/nodes/new']}>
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

afterEach(() => {
  cleanup();
});

describe('Admin add node page (§6.1)', () => {
  it('TestAT06_AddNodeFormStartsEmptyAndSendsNoInventedDetails', async () => {
    const user = userEvent.setup();
    const capture = captureEnrollments();
    const { container } = renderAddNodePage('en');
    try {
      await screen.findByTestId('admin-add-node-page');
      for (const id of ['enr-name', 'enr-region', 'enr-notes']) {
        expect(field(container, id), id).toHaveValue('');
      }
      const groups = screen.getByTestId('enr-groups');
      expect(
        await within(groups).findByTestId(`enr-group-${PRIMARY_GROUP_ID}`),
      ).not.toBeChecked();
      expect(
        within(groups).getByTestId(`enr-group-${SECONDARY_GROUP_ID}`),
      ).not.toBeChecked();
      await assertAccessible(container);

      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      const sent = capture.bodies[0];
      expect(sent).toMatchObject({ delivery: 'preinstalled', member_group_ids: [] });
      expect(sent).not.toHaveProperty('name');
      expect(sent).not.toHaveProperty('region');
      expect(sent).not.toHaveProperty('notes');
    } finally {
      capture.stop();
    }
  }, 15000);

  it('TestAT06_AddNodeSendsTheGroupsTheOperatorChose', async () => {
    const user = userEvent.setup();
    const capture = captureEnrollments();
    const { container } = renderAddNodePage('zh-TW');
    try {
      await screen.findByTestId('admin-add-node-page');
      await user.click(field(container, 'enr-name'));
      await user.paste('Exit Taipei 1');
      await user.click(field(container, 'enr-region'));
      await user.paste('tw-north');
      const primary = await screen.findByTestId(`enr-group-${PRIMARY_GROUP_ID}`);
      const secondary = screen.getByTestId(`enr-group-${SECONDARY_GROUP_ID}`);
      await user.click(secondary);
      await user.click(primary);
      await user.click(secondary);
      expect(primary).toBeChecked();
      expect(secondary).not.toBeChecked();

      await user.click(screen.getByTestId('create-enrollment-submit-btn'));
      await screen.findByTestId('one-time-enrollment-banner');
      await waitFor(() => expect(capture.bodies).toHaveLength(1));
      expect(capture.bodies[0]).toMatchObject({
        name: 'Exit Taipei 1',
        region: 'tw-north',
        member_group_ids: [PRIMARY_GROUP_ID],
      });
    } finally {
      capture.stop();
    }
  }, 15000);

  for (const [locale, text] of [
    ['en', 'There are no groups yet.'],
    ['zh-TW', '目前還沒有群組。'],
  ] as const) {
    it(`TestAT06_AddNodeSaysWhenThereAreNoGroups_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/groups', () =>
          HttpResponse.json({ items: [], next_cursor: null }),
        ),
      );
      renderAddNodePage(locale);
      await screen.findByTestId('admin-add-node-page');
      const empty = await screen.findByTestId('enr-no-groups');
      expect(empty).toHaveTextContent(text);
      expect(within(empty).getByRole('link')).toHaveAttribute('href', '/admin/groups');
      expect(screen.getByTestId('create-enrollment-submit-btn')).toBeEnabled();
    });
  }
});
