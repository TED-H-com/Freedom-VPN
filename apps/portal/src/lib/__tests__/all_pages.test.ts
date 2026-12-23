import { describe, expect, it } from 'vitest';
import {
  ALL_PAGES_LIMIT,
  ALL_PAGES_MAX_PAGES,
  listCutShort,
  pageQuery,
  readAllPages,
} from '../allPages';

// Pickers and overview counts read the whole list (§14 list conventions:
// opaque cursor, limit up to 100), not only its first page.

interface Page {
  items: string[];
  next_cursor: string | null;
  fleet?: { label: string };
}

function servePages(pages: Record<string, Page>) {
  const asked: Array<string | undefined> = [];
  const fetchPage = (cursor: string | undefined): Promise<Page> => {
    asked.push(cursor);
    const page = pages[cursor ?? ''];
    if (!page) {
      throw new Error(`no page for ${String(cursor)}`);
    }
    return Promise.resolve(page);
  };
  return { asked, fetchPage };
}

describe('readAllPages', () => {
  it('Test14_ReadAllPagesFollowsEveryCursorToTheEnd', async () => {
    const { asked, fetchPage } = servePages({
      '': { items: ['a', 'b'], next_cursor: 'c1' },
      c1: { items: ['c', 'd'], next_cursor: 'c2' },
      c2: { items: ['e'], next_cursor: null },
    });
    const all = await readAllPages(fetchPage);
    expect(all.items).toEqual(['a', 'b', 'c', 'd', 'e']);
    expect(all.next_cursor).toBeNull();
    expect(asked).toEqual([undefined, 'c1', 'c2']);
    expect(listCutShort(all)).toBe(false);
  });

  it('Test14_ReadAllPagesOnePageAsksOnce', async () => {
    const { asked, fetchPage } = servePages({
      '': { items: ['a'], next_cursor: null },
    });
    const all = await readAllPages(fetchPage);
    expect(all.items).toEqual(['a']);
    expect(asked).toEqual([undefined]);
  });

  it('Test14_ReadAllPagesKeepsTheFirstPageFields', async () => {
    const { fetchPage } = servePages({
      '': { items: ['a'], next_cursor: 'c1', fleet: { label: 'first' } },
      c1: { items: ['b'], next_cursor: null, fleet: { label: 'second' } },
    });
    const all = await readAllPages(fetchPage);
    expect(all.items).toEqual(['a', 'b']);
    expect(all.fleet).toEqual({ label: 'first' });
  });

  it('Test14_ReadAllPagesStopsAtThePageCapAndSaysSo', async () => {
    const pages: Record<string, Page> = {};
    for (let i = 0; i < 5; i += 1) {
      pages[i === 0 ? '' : `c${i}`] = { items: [`item${i}`], next_cursor: `c${i + 1}` };
    }
    const { asked, fetchPage } = servePages(pages);
    const all = await readAllPages(fetchPage, 3);
    expect(all.items).toEqual(['item0', 'item1', 'item2']);
    expect(asked).toEqual([undefined, 'c1', 'c2']);
    expect(all.next_cursor).toBe('c3');
    expect(listCutShort(all)).toBe(true);
  });

  it('Test14_ReadAllPagesStopsWhenACursorRepeats', async () => {
    const { asked, fetchPage } = servePages({
      '': { items: ['a'], next_cursor: 'loop' },
      loop: { items: ['b'], next_cursor: 'loop' },
    });
    const all = await readAllPages(fetchPage);
    expect(all.items).toEqual(['a', 'b']);
    expect(asked).toEqual([undefined, 'loop']);
    expect(listCutShort(all)).toBe(true);
  });

  it('Test14_ReadAllPagesPassesAFailedPageOn', async () => {
    const fetchPage = (cursor: string | undefined): Promise<Page> =>
      cursor
        ? Promise.reject(new Error('second page failed'))
        : Promise.resolve({ items: ['a'], next_cursor: 'c1' });
    await expect(readAllPages(fetchPage)).rejects.toThrow('second page failed');
  });

  it('Test14_PageQueryAsksForTheLargestPage', () => {
    expect(ALL_PAGES_LIMIT).toBe(100);
    expect(ALL_PAGES_MAX_PAGES).toBeGreaterThan(1);
    expect(pageQuery(undefined)).toEqual({ limit: 100 });
    expect(pageQuery('abc')).toEqual({ limit: 100, cursor: 'abc' });
  });

  it('Test14_ListCutShortReadsTheCursor', () => {
    expect(listCutShort(undefined)).toBe(false);
    expect(listCutShort({ items: [], next_cursor: null })).toBe(false);
    expect(listCutShort({ items: [], next_cursor: 'more' })).toBe(true);
  });
});
