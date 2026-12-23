import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { apiClient, buildAdminOverviewViewModel, type NodeSummaryItem } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { exitCountTone, FIRST_EXIT_STEPS } from '../../lib/firstExit';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// §18.1, §18.2: on a fresh install the overview's cards all read 0, which says
// nothing about what to do. While no node is published the overview names the
// steps that give members their first exit, marks those a node has already
// got through, and links only the next one. The count of exits that serve is
// green only when one serves.

function renderAt(locale: Locale, path: string) {
  cleanup();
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

function serveNodes(items: NodeSummaryItem[]): void {
  server.use(
    http.get('/api/v1/admin/nodes', () =>
      HttpResponse.json({ items, next_cursor: null }),
    ),
  );
}

function stepDone(step: string): string | null {
  return screen.getByTestId(`first-exit-step-${step}`).getAttribute('data-step-done');
}

afterEach(() => {
  cleanup();
});

describe('the overview guide to the first exit (§18.2)', () => {
  for (const locale of ['en', 'zh-TW'] as const) {
    const dict = locale === 'en' ? en : zhTW;

    it(`Test18_2_FreshInstallOverviewNamesTheStepsToTheFirstExit_${locale}`, async () => {
      setMockPersona('admin');
      serveNodes([]);
      server.use(
        http.get('/api/v1/admin/members', () =>
          HttpResponse.json({ items: [], next_cursor: null }),
        ),
      );
      const { container } = renderAt(locale, '/admin');
      const guide = await screen.findByTestId('admin-overview-first-exit');

      expect(within(guide).getByRole('heading', { level: 2 }).textContent).toBe(
        dict['admin.overview.firstExit.title'],
      );
      expect(guide.textContent).toContain(dict['admin.overview.firstExit.intro']);
      expect(
        within(guide).getByRole('list', {
          name: dict['admin.overview.firstExit.stepsLabel'],
        }).tagName,
      ).toBe('OL');
      for (const step of FIRST_EXIT_STEPS) {
        expect(stepDone(step)).toBe('false');
        expect(screen.getByTestId(`first-exit-step-${step}`).textContent).toContain(
          dict['admin.overview.firstExit.notYet'],
        );
      }

      // Only the next step links, and it opens the add node page.
      const links = within(guide).getAllByRole('link');
      expect(links).toHaveLength(1);
      expect(links[0]?.getAttribute('href')).toBe('/admin/nodes/new');
      expect(links[0]?.textContent).toContain(dict['admin.nodes.addBtn']);
      expect(within(screen.getByTestId('first-exit-step-enroll')).getByRole('link')).toBe(
        links[0],
      );

      const exits = screen.getByTestId('card-available-exits');
      expect(exits.querySelector('.stat-value')?.textContent).toBe('0 / 0');
      expect(exits.getAttribute('data-exit-tone')).toBe('none_published');

      await assertAccessible(container);
    }, 20000);

    it(`Test18_2_TheGuideMarksTheStepsANodeHasDone_${locale}`, async () => {
      setMockPersona('admin');
      const nodes = await apiClient.listNodes();
      const base = nodes.items[0];
      expect(base).toBeDefined();
      serveNodes([
        {
          ...base!,
          lifecycle_state: 'registered',
          provisioning_state: 'ready',
          publication_intent: 'unpublished',
        },
      ]);
      renderAt(locale, '/admin');
      const guide = await screen.findByTestId('admin-overview-first-exit');

      expect(stepDone('enroll')).toBe('true');
      expect(stepDone('join')).toBe('true');
      expect(stepDone('publish')).toBe('false');
      expect(screen.getByTestId('first-exit-step-enroll').textContent).toContain(
        dict['admin.overview.firstExit.done'],
      );

      const links = within(guide).getAllByRole('link');
      expect(links).toHaveLength(1);
      expect(links[0]?.getAttribute('href')).toBe('/admin/nodes');
      expect(
        within(screen.getByTestId('first-exit-step-publish')).getByRole('link'),
      ).toBe(links[0]);
      expect(
        screen.getByTestId('card-available-exits').getAttribute('data-exit-tone'),
      ).toBe('none_published');
    }, 20000);

    it(`Test18_2_AnEnrollingNodeLeavesItsSetupNext_${locale}`, async () => {
      setMockPersona('admin');
      const nodes = await apiClient.listNodes();
      const base = nodes.items[0];
      expect(base).toBeDefined();
      serveNodes([
        {
          ...base!,
          lifecycle_state: 'enrolling',
          provisioning_state: 'pending',
          publication_intent: 'unpublished',
        },
      ]);
      renderAt(locale, '/admin');
      const guide = await screen.findByTestId('admin-overview-first-exit');

      expect(stepDone('enroll')).toBe('true');
      expect(stepDone('join')).toBe('false');
      const links = within(guide).getAllByRole('link');
      expect(links).toHaveLength(1);
      expect(links[0]?.getAttribute('href')).toBe('/admin/nodes?attention=setup');
      expect(links[0]?.textContent).toContain(dict['admin.overview.link.goSetupNodes']);
    }, 20000);
  }

  it('Test18_2_AFleetWithAPublishedNodeShowsNoGuide', async () => {
    setMockPersona('admin');
    const nodes = await apiClient.listNodes();
    const members = await apiClient.listMembers();
    expect(nodes.items.some((n) => n.publication_intent === 'published')).toBe(true);
    const expected = buildAdminOverviewViewModel(nodes, members);

    renderAt('en', '/admin');
    const exits = await screen.findByTestId('card-available-exits');
    expect(screen.queryByTestId('admin-overview-first-exit')).toBeNull();
    expect(exits.getAttribute('data-exit-tone')).toBe(
      exitCountTone(nodes.items, expected.available_exits_count),
    );
  }, 20000);

  it('Test18_1_PublishedNodesThatDoNotServeShowTheCountInRed', async () => {
    setMockPersona('admin');
    const nodes = await apiClient.listNodes();
    const base = nodes.items[0];
    expect(base).toBeDefined();
    serveNodes([
      {
        ...base!,
        lifecycle_state: 'registered',
        provisioning_state: 'failed',
        publication_intent: 'published',
      },
    ]);
    renderAt('en', '/admin');
    const exits = await screen.findByTestId('card-available-exits');
    expect(exits.querySelector('.stat-value')?.textContent).toBe('0 / 1');
    expect(exits.getAttribute('data-exit-tone')).toBe('none_serving');
    expect(screen.queryByTestId('admin-overview-first-exit')).toBeNull();
  }, 20000);
});
