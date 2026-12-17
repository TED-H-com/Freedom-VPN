import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// A member sees every device on the account, a page at a time, and each
// device's times say in words when it was never seen, authorized or revoked.

// Seeded by the contract example the mocks load; this device was never seen.
const NEVER_SEEN_DEVICE_ID = '18fa8abd-79d4-43a5-8403-886930f651f9';

// An opaque token as control returns it; the screen must never show it.
const PAGE_TWO_TOKEN = 'AZ3x-opaque-token-page-2';

const FIRST_PAGE_PHONE_ID = '0b0e8f1e-3c55-4d0e-8a51-6a1f0b6f0a01';
const FIRST_PAGE_LAPTOP_ID = '0b0e8f1e-3c55-4d0e-8a51-6a1f0b6f0a02';
const SECOND_PAGE_ID = '0b0e8f1e-3c55-4d0e-8a51-6a1f0b6f0a03';
const PENDING_ID = '5a2c0e4b-6d0f-4c5e-9b1a-2f3e4d5c6b01';
const REVOKED_ID = '5a2c0e4b-6d0f-4c5e-9b1a-2f3e4d5c6b02';
const REVOKED_AT = '2026-11-02T08:30:00Z';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    page1: 'Page 1',
    page2: 'Page 2',
    neverSeen: 'Last seen: Never',
    authorizedPrefix: 'Authorized: ',
    revokedPrefix: 'Revoked: ',
    empty: 'No device has signed in with this account yet.',
    limitReached:
      'All 3 of your device places are in use. A new device can still sign in to the app, but it gets no exit until you revoke one of the devices below. The service then authorizes the new device the next time it checks for new devices.',
  },
  'zh-TW': {
    page1: '第 1 頁',
    page2: '第 2 頁',
    neverSeen: '最近活動：從未',
    authorizedPrefix: '授權時間：',
    revokedPrefix: '撤銷時間：',
    empty: '此帳號尚無裝置登入。',
    limitReached:
      '您的 3 個裝置名額已全部使用。新裝置仍可登入應用程式，但在您撤銷下方其中一台裝置之前無法使用出口。撤銷後，服務下次檢查新裝置時就會授權這台新裝置。',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function renderDevices(locale: Locale) {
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
          <MemoryRouter initialEntries={['/member/devices']}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
}

type Device = (typeof CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDeviceList.items)[number];

function device(id: string, name: string, changes: Partial<Device> = {}): Device {
  return {
    ...structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDeviceList.items[0]),
    device_id: id,
    name,
    ...changes,
  } as Device;
}

function list(items: Device[], nextCursor: string | null): unknown {
  return {
    ...structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.MemberDeviceList),
    items,
    next_cursor: nextCursor,
  };
}

describe('member device list pages and times', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestMEM02_DeviceListPagesThroughEveryDevice_${locale}`, async () => {
      const cursorsAsked: Array<string | null> = [];
      server.use(
        http.get('/api/v1/member/devices', ({ request }) => {
          const cursor = new URL(request.url).searchParams.get('cursor');
          cursorsAsked.push(cursor);
          if (cursor === PAGE_TWO_TOKEN) {
            return HttpResponse.json(list([device(SECOND_PAGE_ID, 'Tablet')], null));
          }
          return HttpResponse.json(
            list(
              [
                device(FIRST_PAGE_PHONE_ID, 'Phone'),
                device(FIRST_PAGE_LAPTOP_ID, 'Laptop'),
              ],
              PAGE_TWO_TOKEN,
            ),
          );
        }),
      );
      const user = userEvent.setup();
      const { container } = renderDevices(locale);

      expect(
        await screen.findByTestId(`member-device-row-${FIRST_PAGE_PHONE_ID}`),
      ).toBeInTheDocument();
      expect(screen.getByTestId('member-devices-page-number').textContent).toBe(
        copy.page1,
      );
      expect(screen.getByTestId('member-devices-prev-page-btn')).toBeDisabled();
      expect(screen.getByTestId('member-devices-next-page-btn')).toBeEnabled();
      await assertAccessible(container);

      await user.click(screen.getByTestId('member-devices-next-page-btn'));
      expect(
        await screen.findByTestId(`member-device-row-${SECOND_PAGE_ID}`),
      ).toBeInTheDocument();
      expect(screen.queryByTestId(`member-device-row-${FIRST_PAGE_PHONE_ID}`)).toBeNull();
      expect(screen.getByTestId('member-devices-page-number').textContent).toBe(
        copy.page2,
      );
      expect(screen.getByTestId('member-devices-next-page-btn')).toBeDisabled();
      expect(screen.getByTestId('member-devices-prev-page-btn')).toBeEnabled();
      expect(container.textContent).not.toContain(PAGE_TWO_TOKEN);
      expect(cursorsAsked).toContain(PAGE_TWO_TOKEN);

      await user.click(screen.getByTestId('member-devices-prev-page-btn'));
      expect(
        await screen.findByTestId(`member-device-row-${FIRST_PAGE_LAPTOP_ID}`),
      ).toBeInTheDocument();
      await waitFor(() =>
        expect(screen.getByTestId('member-devices-page-number').textContent).toBe(
          copy.page1,
        ),
      );
    }, 20000);

    it(`TestMEM02_OnePageOfDevicesShowsNoPageButtons_${locale}`, async () => {
      renderDevices(locale);
      expect(
        await screen.findByTestId(`member-device-row-${NEVER_SEEN_DEVICE_ID}`),
      ).toBeInTheDocument();
      expect(screen.queryByTestId('member-devices-next-page-btn')).toBeNull();
      expect(screen.queryByTestId('member-devices-page-number')).toBeNull();
    }, 20000);

    it(`TestMEM02_ADeviceNeverSeenSaysNever_${locale}`, async () => {
      renderDevices(locale);
      const lastSeen = await screen.findByTestId(
        `member-device-last-seen-${NEVER_SEEN_DEVICE_ID}`,
      );
      expect(lastSeen.textContent).toBe(copy.neverSeen);
    }, 20000);

    it(`TestMEM02_DeviceTimesShowOnlyWhatHappened_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () =>
          HttpResponse.json(
            list(
              [
                device(PENDING_ID, 'New phone', {
                  status: 'pending',
                  authorized_at: null,
                  last_seen_at: null,
                }),
                device(REVOKED_ID, 'Old laptop', {
                  status: 'revoked',
                  revoked_at: REVOKED_AT,
                }),
              ],
              null,
            ),
          ),
        ),
      );
      renderDevices(locale);
      const pendingRow = await screen.findByTestId(`member-device-row-${PENDING_ID}`);
      expect(
        screen.queryByTestId(`member-device-authorized-at-${PENDING_ID}`),
      ).toBeNull();
      expect(screen.queryByTestId(`member-device-revoked-at-${PENDING_ID}`)).toBeNull();
      expect(pendingRow.textContent).not.toContain('—');

      const revokedAt = screen.getByTestId(`member-device-revoked-at-${REVOKED_ID}`);
      expect(revokedAt.textContent).toBe(
        `${copy.revokedPrefix}${formatLocaleWithUtc(REVOKED_AT, locale)}`,
      );
      expect(
        screen.getByTestId(`member-device-authorized-at-${REVOKED_ID}`).textContent,
      ).toMatch(new RegExp(`^${copy.authorizedPrefix}`));
    }, 20000);

    it(`TestMEM02_APendingDeviceShowsNoEarlierAuthorizationTime_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () =>
          HttpResponse.json(
            list(
              [
                device(PENDING_ID, 'Restored phone', {
                  status: 'pending',
                  authorization_unconfirmed: true,
                }),
              ],
              null,
            ),
          ),
        ),
      );
      renderDevices(locale);
      expect(
        await screen.findByTestId(`device-auth-unconfirmed-badge-${PENDING_ID}`),
      ).toBeInTheDocument();
      expect(
        screen.queryByTestId(`member-device-authorized-at-${PENDING_ID}`),
      ).toBeNull();
    }, 20000);

    it(`TestMEM02_ALaterPageThatFailsKeepsTheWayBack_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', ({ request }) => {
          const cursor = new URL(request.url).searchParams.get('cursor');
          if (cursor === PAGE_TWO_TOKEN) {
            return HttpResponse.json(
              {
                error: {
                  code: 'INTERNAL_ERROR',
                  message: 'Internal error.',
                  request_id: 'b7c1a7e2-3f4d-4e5a-9b6c-7d8e9f0a1b2c',
                  retryable: false,
                  details: {},
                },
              },
              { status: 500 },
            );
          }
          return HttpResponse.json(
            list(
              [
                device(FIRST_PAGE_PHONE_ID, 'Phone'),
                device(FIRST_PAGE_LAPTOP_ID, 'Laptop'),
              ],
              PAGE_TWO_TOKEN,
            ),
          );
        }),
      );
      const user = userEvent.setup();
      renderDevices(locale);
      await user.click(await screen.findByTestId('member-devices-next-page-btn'));
      expect(await screen.findByTestId('member-devices-error')).toBeInTheDocument();
      await user.click(screen.getByTestId('member-devices-prev-page-btn'));
      expect(
        await screen.findByTestId(`member-device-row-${FIRST_PAGE_PHONE_ID}`),
      ).toBeInTheDocument();
      expect(screen.getByTestId('member-devices-page-number').textContent).toBe(
        copy.page1,
      );
    }, 20000);

    it(`TestMEM02_AFullAllowanceSaysWhatHappensToANewDevice_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () =>
          HttpResponse.json({
            ...(list(
              [
                device(FIRST_PAGE_PHONE_ID, 'Phone'),
                device(FIRST_PAGE_LAPTOP_ID, 'Laptop'),
                device(SECOND_PAGE_ID, 'Tablet'),
              ],
              null,
            ) as object),
            device_limit: 3,
            authorized_count: 3,
          }),
        ),
      );
      const { container } = renderDevices(locale);
      const warning: HTMLElement = await screen.findByTestId('device-limit-warning');
      expect(warning.textContent).toBe(copy.limitReached);
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM02_ADeviceListWithRoomShowsNoFullAllowanceWarning_${locale}`, async () => {
      const { container } = renderDevices(locale);
      await screen.findByTestId('device-quota-badge');
      expect(screen.queryByTestId('device-limit-warning')).toBeNull();
      await assertAccessible(container);
    }, 20000);

    it(`TestMEM02_NoDevicesSaysHowToAddOne_${locale}`, async () => {
      server.use(
        http.get('/api/v1/member/devices', () => HttpResponse.json(list([], null))),
      );
      const { container } = renderDevices(locale);
      const empty = await screen.findByTestId('member-devices-empty');
      expect(empty.textContent).toContain(copy.empty);
      expect(screen.getByTestId('member-devices-add-guide')).toBeInTheDocument();
      await assertAccessible(container);
    }, 20000);
  }
});
