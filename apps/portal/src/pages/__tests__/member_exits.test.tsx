import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member exit list says in words when it is loading, when no exit is
// available, and when an exit has no note, and never shows a dash.

// Seeded by the contract example the mocks load; its note is null.
const EXIT_ID = 'caba5aec-4b2b-432c-9512-211a7b3e96db';
// An exit that control returns on the second page of the list.
const LATER_EXIT_ID = '00000000-0000-4000-8000-000000000301';
// The route network ID NetBird lists EXIT_ID under; TestEXIT02_ in
// internal/netbird pins the same value on the control side.
const EXIT_APP_NAME = 'fvpn-exit-525d4b183cc1becbd640b559';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    none: 'None',
    loading: 'Loading exits…',
    incomplete: 'Only part of the exit list is shown.',
    empty: 'No exit is available to you right now.',
    appNameHeader: 'Name in the app',
    noticeAppName: 'where each exit is listed by its name in the app',
    copyButton: 'Copy',
    copyName: 'Copy the app name of Tokyo 1',
    copied: 'Copied to clipboard',
    copyFailed:
      'Copying did not work in this browser. Select the name in the app and copy it yourself.',
    noName: 'No name given',
    noRegion: 'No region given',
    copyUnnamed: `Copy the app name of ${EXIT_APP_NAME}`,
  },
  'zh-TW': {
    none: '無',
    loading: '正在載入出口節點…',
    incomplete: '目前只顯示部分出口。',
    empty: '目前沒有可用的出口節點。',
    appNameHeader: '應用程式中的名稱',
    noticeAppName: '應用程式列出的是各出口在應用程式中的名稱',
    copyButton: '複製',
    copyName: '複製 Tokyo 1 在應用程式中的名稱',
    copied: '已複製至剪貼簿',
    copyFailed: '這個瀏覽器無法自動複製。請選取應用程式中的名稱後自行複製。',
    noName: '未提供名稱',
    noRegion: '未提供地區',
    copyUnnamed: `複製 ${EXIT_APP_NAME} 在應用程式中的名稱`,
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function renderExits(locale: Locale) {
  cleanup();
  setMockPersona('member_active');
  return render(
    <QueryClientProvider
      client={
        new QueryClient({
          defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
        })
      }
    >
      <I18nProvider initialLocale={locale}>
        <SessionProvider>
          <MemoryRouter initialEntries={['/member/exits']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

function exitList(note: unknown, items?: unknown[]) {
  const list = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList);
  if (items !== undefined) {
    return { ...list, items };
  }
  return { ...list, items: list.items.map((item) => ({ ...item, note })) };
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('member exit list in words', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestEXIT02_AnExitWithoutANoteSaysNone_${locale}`, async () => {
      const { container } = renderExits(locale);
      const note = await screen.findByTestId(`member-exit-note-${EXIT_ID}`);
      expect(note.textContent).toBe(copy.none);
      expect(screen.getByTestId('member-exits-table').textContent).not.toMatch(
        /(^|\s)[-—](\s|$)/,
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_EachExitShowsItsNameInTheApp_${locale}`, async () => {
      const { container } = renderExits(locale);
      const appName: HTMLElement = await screen.findByTestId(
        `member-exit-app-name-${EXIT_ID}`,
      );
      expect(appName.textContent).toBe(EXIT_APP_NAME);
      const table: HTMLElement = screen.getByTestId('member-exits-table');
      const headers = Array.from(table.querySelectorAll('th'), (th) => th.textContent);
      expect(headers).toContain(copy.appNameHeader);
      const notice: HTMLElement = screen.getByTestId('manual-exit-selection-notice');
      expect(notice.textContent).toContain(copy.noticeAppName);
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_CopiesAnExitsNameInTheApp_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderExits(locale);
      const button: HTMLElement = await screen.findByRole('button', {
        name: copy.copyName,
      });
      expect(button.textContent).toBe(copy.copyButton);
      await user.click(button);
      expect(await navigator.clipboard.readText()).toBe(EXIT_APP_NAME);
      const copied: HTMLElement = screen.getByTestId(
        `member-exit-copy-app-name-${EXIT_ID}`,
      );
      expect(copied.textContent).toBe(copy.copied);
      expect(
        screen.queryByTestId(`member-exit-copy-app-name-failed-${EXIT_ID}`),
      ).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_SaysToCopyTheNameByHandWhenCopyingFails_${locale}`, async () => {
      const user = userEvent.setup();
      vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
        new Error('denied by the browser'),
      );
      const { container } = renderExits(locale);
      const button: HTMLElement = await screen.findByRole('button', {
        name: copy.copyName,
      });
      await user.click(button);
      const failed: HTMLElement = await screen.findByTestId(
        `member-exit-copy-app-name-failed-${EXIT_ID}`,
      );
      expect(failed.textContent).toBe(copy.copyFailed);
      expect(button.textContent).toBe(copy.copyButton);
      const appName: HTMLElement = screen.getByTestId(`member-exit-app-name-${EXIT_ID}`);
      expect(appName.textContent).toBe(EXIT_APP_NAME);
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_ExitsInIdOrderDisplayByRegionThenName_${locale}`, async () => {
      const exit = (id: number, region: string, display_name: string) => ({
        ...CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList.items[0]!,
        exit_id: `00000000-0000-4000-8000-00000000000${id}`,
        region,
        display_name,
      });
      const unassigned = exit(1, ' ', 'Alpha');
      const taipei = exit(2, 'tw-tpe', 'Taipei');
      const tokyoB = exit(3, 'jp-tokyo', 'Tokyo B');
      const tokyoA = exit(4, 'jp-tokyo', 'Tokyo A');
      const tokyoZh = exit(5, 'jp-tokyo', '東京');
      server.use(
        http.get('/api/v1/member/exits', ({ request }) =>
          HttpResponse.json(
            new URL(request.url).searchParams.has('cursor')
              ? { items: [tokyoA, tokyoZh], next_cursor: null }
              : { items: [unassigned, taipei, tokyoB], next_cursor: 'later-page' },
          ),
        ),
      );
      renderExits(locale);
      const rows = await screen.findAllByTestId(/^member-exit-row-/);
      const tokyo =
        locale === 'en' ? [tokyoA, tokyoB, tokyoZh] : [tokyoZh, tokyoA, tokyoB];
      expect(rows.map((row) => row.dataset.testid)).toEqual(
        [...tokyo, taipei, unassigned].map((item) => `member-exit-row-${item.exit_id}`),
      );
    }, 20000);

    it(`TestEXIT02_ExitsOnALaterPageAreListed_${locale}`, async () => {
      const first = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList.items);
      const later = first.map((item) => ({ ...item, exit_id: LATER_EXIT_ID }));
      const cursors: Array<string | null> = [];
      server.use(
        http.get('/api/v1/member/exits', ({ request }) => {
          const cursor = new URL(request.url).searchParams.get('cursor');
          cursors.push(cursor);
          return HttpResponse.json(
            cursor
              ? { items: later, next_cursor: null }
              : { items: first, next_cursor: 'later-page' },
          );
        }),
      );
      const { container } = renderExits(locale);
      expect(
        await screen.findByTestId(`member-exit-row-${LATER_EXIT_ID}`),
      ).toBeInTheDocument();
      expect(screen.getByTestId(`member-exit-row-${EXIT_ID}`)).toBeInTheDocument();
      // The two exits have the same region and name. The smaller ID comes first.
      expect(screen.getAllByTestId(/^member-exit-row-/)[0]).toHaveAttribute(
        'data-testid',
        `member-exit-row-${LATER_EXIT_ID}`,
      );
      expect(cursors).toEqual([null, 'later-page']);
      expect(document.body.textContent).not.toContain('later-page');
      await assertAccessible(container);
    }, 20000);

    it.each([true, false])(
      `TestEXIT02_ExitListNoticeAtPageLimit_${locale}_hasMore=%s`,
      async (hasMore) => {
        const exit = CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList.items[0]!;
        const totalPages = hasMore ? 21 : 20;
        let pages = 0;
        server.use(
          http.get('/api/v1/member/exits', () => {
            const offset = pages * 100;
            pages += 1;
            const items = Array.from({ length: 100 }, (_, i) => ({
              ...exit,
              exit_id: `00000000-0000-4000-8000-${String(offset + i).padStart(12, '0')}`,
            }));
            return HttpResponse.json({
              items,
              next_cursor: pages < totalPages ? `more-${pages}` : null,
            });
          }),
        );
        renderExits(locale);
        const table = await screen.findByTestId('member-exits-table', undefined, {
          timeout: 10000,
        });
        expect(pages).toBe(20);
        expect(table.querySelectorAll('tbody tr')).toHaveLength(2000);
        expect(screen.queryAllByText(copy.incomplete)).toHaveLength(hasMore ? 1 : 0);
      },
      20000,
    );

    it(`TestEXIT02_ANoteShowsInTheChosenLanguage_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/exits', () =>
          HttpResponse.json(
            exitList({ 'zh-TW': '晚間較繁忙', en: 'Busier in the evening' }),
          ),
        ),
      );
      renderExits(locale);
      const note = await screen.findByTestId(`member-exit-note-${EXIT_ID}`);
      expect(note.textContent).toBe(
        locale === 'en' ? 'Busier in the evening' : '晚間較繁忙',
      );
    }, 20000);

    it(`TestEXIT02_ANoteWithoutEnglishFallsBackToChinese_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/exits', () =>
          HttpResponse.json(exitList({ 'zh-TW': '晚間較繁忙' })),
        ),
      );
      renderExits(locale);
      const note = await screen.findByTestId(`member-exit-note-${EXIT_ID}`);
      expect(note.textContent).toBe('晚間較繁忙');
    }, 20000);

    it(`TestEXIT02_NoExitAvailableSaysSoInWords_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/exits', () => HttpResponse.json(exitList(null, []))),
      );
      const { container } = renderExits(locale);
      const empty = await screen.findByTestId('member-exits-empty');
      expect(empty.textContent).toContain(copy.empty);
      expect(screen.getByTestId('manual-exit-selection-notice')).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_AnExitWithNoNameOrRegionSaysSoInWords_${locale}`, async () => {
      const user = userEvent.setup();
      const items = structuredClone(
        CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList.items,
      ).map((item) => ({ ...item, display_name: '', region: ' ' }));
      server.use(
        http.get('/api/v1/member/exits', () => HttpResponse.json(exitList(null, items))),
      );
      const { container } = renderExits(locale);
      const name: HTMLElement = await screen.findByTestId(`member-exit-name-${EXIT_ID}`);
      expect(name.textContent).toBe(copy.noName);
      const region: HTMLElement = screen.getByTestId(`member-exit-region-${EXIT_ID}`);
      expect(region.textContent).toBe(copy.noRegion);
      // The copy button still names the exit, by its name in the app.
      const button: HTMLElement = screen.getByRole('button', { name: copy.copyUnnamed });
      expect(button.textContent).toBe(copy.copyButton);
      await user.click(button);
      expect(await navigator.clipboard.readText()).toBe(EXIT_APP_NAME);
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_AnExitShowsItsOwnNameAndRegion_${locale}`, async () => {
      const { container } = renderExits(locale);
      const name: HTMLElement = await screen.findByTestId(`member-exit-name-${EXIT_ID}`);
      // The contract example the mocks load names the exit Tokyo 1 in jp-tokyo.
      expect(name.textContent).toBe('Tokyo 1');
      const region: HTMLElement = screen.getByTestId(`member-exit-region-${EXIT_ID}`);
      expect(region.textContent).toBe('jp-tokyo');
      await assertAccessible(container);
    }, 20000);

    it(`TestEXIT02_TheListSaysItIsLoading_${locale}`, async () => {
      let release: () => void = () => {};
      const gate = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get('/api/v1/member/exits', async () => {
          await gate;
          return HttpResponse.json(exitList(null));
        }),
      );
      renderExits(locale);
      const loading = await screen.findByTestId('member-exits-loading');
      expect(loading.textContent).toBe(copy.loading);
      expect(screen.queryByTestId('member-exits-table')).toBeNull();
      release();
      expect(await screen.findByTestId(`member-exit-row-${EXIT_ID}`)).toBeInTheDocument();
      expect(screen.queryByTestId('member-exits-loading')).toBeNull();
    }, 20000);
  }
});
