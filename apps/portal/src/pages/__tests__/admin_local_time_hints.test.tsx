import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider, type Locale, zhTW } from '../../i18n';
import { formatLocaleWithUtc, formatTypedTimeInLocalZone } from '../../lib/datetime';
import { PRIMARY_MEMBER_ID } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { assertAccessible } from '../../test/setup';

// UTC time fields say what the typed time is on the operator's own clock, and
// the fair-use override list shows its speeds and end time the way people
// read them.

const MEMBER_ID = '2c1b0a9f-8e7d-4c6b-9a5f-4e3d2c1b0a9f';
const ENDS_AT = '2027-01-02T03:04:05Z';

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

async function typeInto(
  user: ReturnType<typeof userEvent.setup>,
  el: HTMLElement,
  text: string,
) {
  await user.clear(el);
  await user.click(el);
  await user.paste(text);
}

function input(container: HTMLElement, id: string): HTMLInputElement {
  const el = container.querySelector<HTMLInputElement>(`#${id}`);
  if (!el) {
    throw new Error(`no #${id}`);
  }
  return el;
}

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

describe('admin UTC time fields', () => {
  for (const [locale, dict] of LOCALES) {
    const hint = (typed: string) =>
      dict['common.localTimeHint'].replace(
        '{time}',
        formatTypedTimeInLocalZone(typed, locale) ?? 'not a time',
      );

    it(`TestFUP_OverrideShowsItsEndOnYourClockAndItsSpeedsInMbps_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, '/admin/policies/fup');
      await screen.findByTestId('admin-fup-policy-page');

      // The start time field describes whatever it holds once it is a full time.
      const startsAt = screen.getByTestId('fup-effective-at-input');
      expect(startsAt).toHaveAttribute('aria-describedby', 'fup-effective-at-local');
      await typeInto(user, startsAt, '2027-01-01T00:00:00Z');
      expect(screen.getByTestId('fup-effective-at-local').textContent).toBe(
        hint('2027-01-01T00:00:00Z'),
      );

      const until = input(container, 'fup-override-until');
      expect(until).toHaveAttribute('aria-describedby', 'fup-override-until-local');
      await typeInto(user, until, '2027-01-02');
      expect(screen.getByTestId('fup-override-until-local').textContent).toBe('');
      await typeInto(user, until, ENDS_AT);
      expect(screen.getByTestId('fup-override-until-local').textContent).toBe(
        hint(ENDS_AT),
      );

      await typeInto(user, screen.getByTestId('fup-override-member-id-input'), MEMBER_ID);
      await typeInto(user, screen.getByTestId('fup-override-down-input'), '50000000');
      await typeInto(user, screen.getByTestId('fup-override-up-input'), '20000000');
      await typeInto(user, screen.getByTestId('fup-override-reason'), 'Exam week');
      await user.click(screen.getByTestId('fup-add-override-btn'));

      expect(screen.getByTestId(`fup-override-rates-${MEMBER_ID}`).textContent).toBe(
        '50 Mbps / 20 Mbps',
      );
      expect(screen.getByTestId(`fup-override-until-${MEMBER_ID}`).textContent).toBe(
        formatLocaleWithUtc(ENDS_AT, locale),
      );
      await assertAccessible(container);
    }, 20000);

    it(`TestENT01_GrantEndShowsTheTypedTimeOnYourClock_${locale}`, async () => {
      const user = userEvent.setup();
      const { container } = renderAdmin(locale, `/admin/members/${PRIMARY_MEMBER_ID}`);
      await screen.findByTestId('member-paid-through');
      const ends = input(container, 'grant-valid-until');
      expect(ends).toHaveAttribute('aria-describedby', 'grant-valid-until-local');
      // The field starts with a full UTC time, so the hint already reads it.
      expect(screen.getByTestId('grant-valid-until-local').textContent).toBe(
        hint(ends.value),
      );

      await typeInto(user, ends, '2027-01-02T03:04');
      expect(screen.getByTestId('grant-valid-until-local').textContent).toBe('');
      await typeInto(user, ends, '2027-01-02T11:04:05+08:00');
      expect(screen.getByTestId('grant-valid-until-local').textContent).toBe(
        hint(ENDS_AT),
      );
      await assertAccessible(container);
    }, 15000);
  }
});
