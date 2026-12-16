import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it } from 'vitest';
import { AppRoutes } from '../../../App';
import { SessionProvider, type MockPersona } from '../../../context/SessionContext';
import { I18nProvider, type Locale } from '../../../i18n';
import { setMockPersona } from '../../../mocks/handlers';
import { assertAccessible } from '../../../test/setup';
import { TableRegion } from '../TableRegion';

// Every table says what it lists, so a screen reader announces more than
// "table". A table wider than the screen scrolls inside a named region that a
// keyboard can reach; a table that fits adds no stop to the Tab order.

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../../..');

// jsdom lays nothing out, so every width reads 0 unless a test sets it.
function setTableBoxWidths(contentWidth: number, boxWidth: number): void {
  Object.defineProperty(HTMLElement.prototype, 'scrollWidth', {
    configurable: true,
    get(this: HTMLElement) {
      return this.classList.contains('table-wrapper') ? contentWidth : 0;
    },
  });
  Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
    configurable: true,
    get(this: HTMLElement) {
      return this.classList.contains('table-wrapper') ? boxWidth : 0;
    },
  });
}

afterEach(() => {
  Reflect.deleteProperty(HTMLElement.prototype, 'scrollWidth');
  Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth');
  cleanup();
});

function renderTable() {
  return render(
    <main>
      <button type="button">Before</button>
      <TableRegion label="Nodes" testId="nodes-table">
        <thead>
          <tr>
            <th>Name</th>
            <th>Region</th>
          </tr>
        </thead>
        <tbody>
          <tr>
            <td>node-a</td>
            <td>eu-west</td>
          </tr>
        </tbody>
      </TableRegion>
      <button type="button">After</button>
    </main>,
  );
}

// Independent expected copy: do not derive expectations from the dictionaries.
const PAGES: Array<{
  path: string;
  persona: MockPersona;
  names: Record<Locale, string>;
}> = [
  {
    path: '/member/exits',
    persona: 'member_active',
    names: { en: 'Available Exit Nodes', 'zh-TW': '可用出口節點' },
  },
  {
    path: '/admin/nodes',
    persona: 'admin',
    names: { en: 'Nodes', 'zh-TW': '節點列表' },
  },
  {
    path: '/admin/audit',
    persona: 'admin',
    names: { en: 'Operations & Security Audit Log', 'zh-TW': '操作與安全稽核紀錄' },
  },
];

function renderPage(path: string, persona: MockPersona, locale: Locale) {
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

// Every screen and shared component the portal ships, without its tests.
function screenFiles(dir: string): string[] {
  const files: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (name !== '__tests__') files.push(...screenFiles(path));
    } else if (name.endsWith('.tsx') && !name.endsWith('.test.tsx')) {
      files.push(path);
    }
  }
  return files;
}

describe('Tables say what they list (§18.4)', () => {
  it('Test18_ATableIsNamed', async () => {
    const { container } = renderTable();
    const table = screen.getByRole('table', { name: 'Nodes' });
    expect(table).toBe(screen.getByTestId('nodes-table'));
    expect(table.className).toBe('data-table');
    await assertAccessible(container);
  });

  it('Test18_ATableThatFitsAddsNoTabStop', async () => {
    setTableBoxWidths(300, 300);
    renderTable();
    const box = screen.getByTestId('nodes-table').parentElement as HTMLElement;
    expect(box.className).toBe('table-wrapper');
    expect(box.hasAttribute('tabindex')).toBe(false);
    expect(box.hasAttribute('role')).toBe(false);
    expect(screen.queryByRole('region')).toBeNull();

    const user = userEvent.setup();
    await user.tab();
    expect(screen.getByRole('button', { name: 'Before' })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: 'After' })).toHaveFocus();
  });

  it('Test18_AWideTableScrollsInANamedRegionTheKeyboardReaches', async () => {
    setTableBoxWidths(900, 320);
    const { container } = renderTable();
    const region = screen.getByRole('region', { name: 'Nodes' });
    expect(region).toBe(screen.getByTestId('nodes-table').parentElement);
    expect(region.getAttribute('tabindex')).toBe('0');
    expect(screen.getByRole('table', { name: 'Nodes' })).toBeInTheDocument();

    const user = userEvent.setup();
    await user.tab();
    expect(screen.getByRole('button', { name: 'Before' })).toHaveFocus();
    await user.tab();
    expect(region).toHaveFocus();
    await user.tab();
    expect(screen.getByRole('button', { name: 'After' })).toHaveFocus();
    await assertAccessible(container);
  });

  it('Test18_ATableKeepsTheClassesItIsGiven', () => {
    render(
      <TableRegion label="Devices" className="data-table device-table">
        <tbody>
          <tr>
            <td>laptop</td>
          </tr>
        </tbody>
      </TableRegion>,
    );
    expect(screen.getByRole('table', { name: 'Devices' }).className).toBe(
      'data-table device-table',
    );
  });

  for (const page of PAGES) {
    for (const locale of ['en', 'zh-TW'] as const) {
      it(`Test18_PageTableIsNamedInTheChosenLanguage_${page.path}_${locale}`, async () => {
        const { container } = renderPage(page.path, page.persona, locale);
        const table = await screen.findByRole(
          'table',
          { name: page.names[locale] },
          { timeout: 10000 },
        );
        expect(table.parentElement?.className).toBe('table-wrapper');
        await assertAccessible(container);
      }, 20000);
    }
  }

  it('Test18_EveryTableTheScreensDrawIsATableRegion', () => {
    const files = screenFiles(SRC);
    expect(files.length).toBeGreaterThan(30);
    const drawers: string[] = [];
    let regions = 0;
    for (const path of files) {
      const text = readFileSync(path, 'utf8');
      const name = path.slice(SRC.length + 1);
      regions += text.match(/<TableRegion\b/g)?.length ?? 0;
      if (name === join('components', 'common', 'TableRegion.tsx')) continue;
      if (/<table\b/.test(text) || text.includes('"table-wrapper"')) drawers.push(name);
    }
    expect(drawers).toEqual([]);
    expect(regions).toBeGreaterThanOrEqual(18);
  });
});
