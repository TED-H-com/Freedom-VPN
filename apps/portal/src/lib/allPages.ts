// Pickers and overview counts need the whole list, not its first page. Control
// pages these lists with an opaque cursor (default 50 a page), so a picker that
// reads only the first page silently drops every later group, release or
// policy, and the overview undercounts nodes and members.
//
// readAllPages follows next_cursor at the largest page the contract allows and
// returns one response of the same shape holding every item. It stops after
// maxPages pages, or when control returns a cursor it already returned. Either
// way the result keeps that cursor in next_cursor, so a screen can tell that
// the list was cut short. A list read to its end has next_cursor null. Fields
// other than items and next_cursor (such as the release list's fleet) come from
// the first page.

export const ALL_PAGES_LIMIT = 100;
export const ALL_PAGES_MAX_PAGES = 20;

export interface CursorPage {
  items: unknown[];
  next_cursor?: string | null;
}

export function pageQuery(cursor: string | undefined): {
  limit: number;
  cursor?: string;
} {
  return cursor ? { limit: ALL_PAGES_LIMIT, cursor } : { limit: ALL_PAGES_LIMIT };
}

export async function readAllPages<R extends CursorPage>(
  fetchPage: (cursor: string | undefined) => Promise<R>,
  maxPages: number = ALL_PAGES_MAX_PAGES,
): Promise<R> {
  const first = await fetchPage(undefined);
  const items: Array<R['items'][number]> = [...first.items];
  const seen = new Set<string>();
  let next = first.next_cursor ?? null;
  let pages = 1;
  while (next && pages < maxPages && !seen.has(next)) {
    seen.add(next);
    const page = await fetchPage(next);
    items.push(...page.items);
    next = page.next_cursor ?? null;
    pages += 1;
  }
  return { ...first, items, next_cursor: next } as R;
}

// listCutShort is true when readAllPages stopped before the end of the list.
export function listCutShort(list: CursorPage | undefined): boolean {
  return Boolean(list?.next_cursor);
}
