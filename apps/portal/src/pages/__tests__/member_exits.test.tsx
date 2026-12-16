import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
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

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    none: 'None',
    loading: 'Loading exits…',
    empty: 'No exit is available to you right now.',
  },
  'zh-TW': {
    none: '無',
    loading: '正在載入出口節點…',
    empty: '目前沒有可用的出口節點。',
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

function exitList(note: unknown, items?: unknown[]): unknown {
  const list = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberExitList);
  if (items !== undefined) {
    return { ...list, items };
  }
  return { ...list, items: list.items.map((item) => ({ ...item, note })) };
}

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
