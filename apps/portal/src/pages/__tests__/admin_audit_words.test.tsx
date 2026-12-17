import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { auditActionLabel } from '../../lib/auditWords';
import { assertAccessible } from '../../test/setup';

// The audit log names who acted, what they did, what was touched and how it
// ended in the operator's language, and its resource filter offers only the
// resource types control accepts. `policy` used to be offered and control
// refuses it.

function renderAudit(locale: Locale, path = '/admin/audit') {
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

function captureAuditQueries(): { sent: URLSearchParams[]; stop: () => void } {
  const sent: URLSearchParams[] = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'GET' &&
      url.pathname === '/api/v1/admin/audit-events'
    ) {
      sent.push(url.searchParams);
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin audit log words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestSEC01_AuditLogNamesActorsResultsAndResourcesInWords_${locale}`, async () => {
      const { container } = renderAudit(locale);
      const table = await screen.findByTestId('audit-table');
      const [row] = await within(table).findAllByTestId(/^audit-row-/);
      expect(row).toBeDefined();
      const cells = within(row!);
      expect(cells.getByText(dict['admin.audit.actor.admin'])).toBeInTheDocument();
      expect(cells.getByText(dict['admin.audit.result.succeeded'])).toBeInTheDocument();
      expect(row).toHaveTextContent(dict['admin.audit.resource.node']);
      expect(cells.queryByText('admin')).toBeNull();
      expect(cells.queryByText('succeeded')).toBeNull();
      expect(row).not.toHaveTextContent('node:');

      const filter = screen.getByTestId('audit-resource-filter');
      const values = within(filter)
        .getAllByRole('option')
        .map((o) => (o as HTMLOptionElement).value);
      expect(values).not.toContain('policy');
      expect(values).toContain('update_target');
      expect(values).toContain('checkout_session');
      expect(
        within(filter).getByRole('option', {
          name: dict['admin.audit.resource.fleetConfig'],
        }),
      ).toHaveValue('fleet_config');

      await assertAccessible(container);
    });

    it(`TestSEC01_AuditLogNamesEachActionInWords_${locale}`, async () => {
      const user = userEvent.setup();
      renderAudit(locale);
      const table = await screen.findByTestId('audit-table');
      const [row] = await within(table).findAllByTestId(/^audit-row-/);
      expect(row).toBeDefined();
      const id = row!.getAttribute('data-testid')!.replace('audit-row-', '');
      const words = dict['admin.audit.action.node.publish'];

      // The words lead; the action name control records stays beside them
      // so an admin can still match it to logs and documentation.
      expect(screen.getByTestId(`audit-action-${id}`)).toHaveTextContent(words);
      expect(screen.getByTestId(`audit-action-code-${id}`)).toHaveTextContent(
        'node.publish',
      );

      // Search finds the row by its words (the last four letters appear in
      // no ID and not in the action name) and by the action name.
      const search = screen.getByLabelText(dict['admin.audit.filter.search']);
      await user.type(search, words.slice(-4));
      expect(within(table).getByTestId(`audit-row-${id}`)).toBeInTheDocument();
      await user.clear(search);
      await user.type(search, 'node.publish');
      expect(within(table).getByTestId(`audit-row-${id}`)).toBeInTheDocument();
      await user.clear(search);
      await user.type(search, 'no such action words');
      expect(within(table).queryAllByTestId(/^audit-row-/)).toHaveLength(0);
    });

    it(`TestSEC01_AuditFilterIgnoresATypeControlWouldRefuse_${locale}`, async () => {
      const capture = captureAuditQueries();
      try {
        const user = userEvent.setup();
        renderAudit(locale, '/admin/audit?resource_type=policy');
        const table = await screen.findByTestId('audit-table');
        await within(table).findAllByTestId(/^audit-row-/);
        const filter = screen.getByTestId('audit-resource-filter');
        expect(filter).toHaveValue('all');
        expect(capture.sent.length).toBeGreaterThan(0);
        for (const query of capture.sent) {
          expect(query.has('resource_type')).toBe(false);
        }

        await user.selectOptions(filter, 'update_target');
        await waitFor(() =>
          expect(
            capture.sent.some((q) => q.get('resource_type') === 'update_target'),
          ).toBe(true),
        );
      } finally {
        capture.stop();
      }
    });
  }
});

describe('audit action words', () => {
  it('TestSEC01_AnActionThePortalDoesNotKnowHasNoWords', () => {
    expect(auditActionLabel('node.publish')).toBe('admin.audit.action.node.publish');
    expect(auditActionLabel('future.action')).toBeNull();
    // An inherited object property is not an action.
    expect(auditActionLabel('constructor')).toBeNull();
  });
});
