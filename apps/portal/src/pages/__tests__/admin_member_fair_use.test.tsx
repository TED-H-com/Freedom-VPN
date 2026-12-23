import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import type { MemberDetail, MemberListResponse } from '../../api';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatBytesDual } from '../../lib/decimal';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS, PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// The member list and member page show the fair-use tier control reports for
// each member this month. A member with no applied tier (shadow mode, or not
// evaluated yet) used to be called normal, as was every member while control
// left the tier out.

function renderAdmin(locale: Locale, path: string) {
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

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const NO_TIER_ID = '11111111-0000-4000-8000-000000000001';
const TIER_0_ID = '11111111-0000-4000-8000-000000000002';
const TIER_2_ID = '11111111-0000-4000-8000-000000000003';

function listWithTiers(): MemberListResponse {
  const base = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberList).items[0]!;
  const row = (member_id: string, fair_use_tier_index: number | null) => ({
    ...structuredClone(base),
    member_id,
    usage: { ...structuredClone(base.usage), fair_use_tier_index },
  });
  return {
    items: [row(NO_TIER_ID, null), row(TIER_0_ID, 0), row(TIER_2_ID, 2)],
    next_cursor: null,
  };
}

function detailWithTier(fair_use_tier_index: number | null): MemberDetail {
  const detail = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDetail);
  return { ...detail, usage: { ...detail.usage, fair_use_tier_index } };
}

describe('admin member fair-use tier', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestFUP03_MemberListNamesEachMembersTier_${locale}`, async () => {
      server.use(
        http.get('/api/v1/admin/members', () => HttpResponse.json(listWithTiers())),
      );
      const { container } = renderAdmin(locale, '/admin/members');

      const none = await screen.findByTestId(`member-row-tier-${NO_TIER_ID}`);
      expect(none.textContent).toBe(dict['admin.members.fupNoTier']);
      expect(none).toHaveClass('badge-neutral');
      expect(none).toHaveAttribute('data-tier', 'none');

      const normal = screen.getByTestId(`member-row-tier-${TIER_0_ID}`);
      expect(normal.textContent).toBe(dict['admin.members.fupNormal']);
      expect(normal).toHaveClass('badge-neutral');

      const slowed = screen.getByTestId(`member-row-tier-${TIER_2_ID}`);
      expect(slowed.textContent).toBe(
        dict['admin.members.fupAdjusted'].replace('{index}', '2'),
      );
      expect(slowed).toHaveClass('badge-warning');

      await assertAccessible(container);
    });

    for (const [index, key] of [
      [null, 'admin.members.fupNoTier'],
      [0, 'admin.members.fupNormal'],
      [1, 'admin.members.fupAdjusted'],
    ] as const) {
      it(`TestFUP03_MemberPageNamesTheTierAndTheMonthsUsage_${String(index)}_${locale}`, async () => {
        server.use(
          http.get('/api/v1/admin/members/:memberId', () =>
            HttpResponse.json(detailWithTier(index), {
              headers: { ETag: `"${detailWithTier(index).resource_version}"` },
            }),
          ),
        );
        const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);

        const badge = await screen.findByTestId('member-detail-tier');
        expect(badge.textContent).toBe(dict[key].replace('{index}', String(index)));
        expect(badge).toHaveClass(index ? 'badge-warning' : 'badge-neutral');
        const section = screen.getByTestId('member-usage-section');
        expect(section).toHaveTextContent(dict['admin.memberDetail.usageSection']);
        expect(section).toHaveTextContent(dict['admin.members.col.fupTier']);
        expect(screen.getByTestId('member-usage-total').textContent).toBe(
          dict['admin.memberDetail.usageTotal'].replace(
            '{amount}',
            formatBytesDual(detailWithTier(index).usage.total_bytes),
          ),
        );

        await assertAccessible(container);
      });
    }
  }
});
