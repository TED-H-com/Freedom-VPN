import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { I18nProvider, type Locale } from '../../i18n';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';
import { assertAccessible } from '../../test/setup';

// Revoking one of my devices cannot be undone, so the button opens a panel
// that names the device and says what stops before anything is sent.

// Seeded by the contract example the mocks load.
const PHONE_ID = '2df6c7df-e7e8-4bd4-9f2c-a5836dd0d8ea';
const LAPTOP_ID = '18fa8abd-79d4-43a5-8403-886930f651f9';

// Independent expected copy: do not derive expectations from the dictionaries.
const COPY = {
  en: {
    phoneTitle: 'Revoke Phone?',
    laptopTitle: 'Revoke Laptop?',
    explain: 'cannot be authorized again',
  },
  'zh-TW': {
    phoneTitle: '要撤銷「Phone」嗎？',
    laptopTitle: '要撤銷「Laptop」嗎？',
    explain: '已撤銷的裝置無法重新授權',
  },
} as const;

const LOCALES: Locale[] = ['en', 'zh-TW'];

function renderDevices(locale: Locale) {
  cleanup();
  setMockPersona('member_active');
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  });
  return render(
    <QueryClientProvider client={client}>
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

function captureRevokes(): {
  sent: Array<{ path: string; key: string | null }>;
  stop: () => void;
} {
  const sent: Array<{ path: string; key: string | null }> = [];
  const listener = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (
      request.method.toUpperCase() === 'DELETE' &&
      url.pathname.startsWith('/api/v1/member/devices/')
    ) {
      sent.push({ path: url.pathname, key: request.headers.get('Idempotency-Key') });
    }
  };
  server.events.on('request:start', listener);
  return { sent, stop: () => server.events.removeListener('request:start', listener) };
}

describe('member device revoke', () => {
  for (const locale of LOCALES) {
    const copy = COPY[locale];

    it(`TestMEM03_RevokeAsksFirstAndNamesTheDevice_${locale}`, async () => {
      const capture = captureRevokes();
      try {
        const user = userEvent.setup();
        const { container } = renderDevices(locale);
        const button = await screen.findByTestId(`revoke-own-device-${PHONE_ID}`);
        expect(button).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByTestId('member-device-revoke-panel')).toBeNull();

        await user.click(button);
        expect(button).toHaveAttribute('aria-expanded', 'true');
        const panel = screen.getByTestId('member-device-revoke-panel');
        expect(panel).toHaveTextContent(copy.phoneTitle);
        expect(screen.getByTestId('member-device-revoke-explain')).toHaveTextContent(
          copy.explain,
        );
        expect(screen.getByTestId('member-device-revoke-confirm')).toHaveFocus();
        expect(capture.sent).toHaveLength(0);
        await assertAccessible(container);

        // Asking about another device names that one instead.
        await user.click(screen.getByTestId(`revoke-own-device-${LAPTOP_ID}`));
        expect(screen.getByTestId('member-device-revoke-panel')).toHaveTextContent(
          copy.laptopTitle,
        );

        await user.click(screen.getByTestId('member-device-revoke-cancel'));
        expect(screen.queryByTestId('member-device-revoke-panel')).toBeNull();
        expect(capture.sent).toHaveLength(0);
        expect(screen.getByTestId(`device-status-${PHONE_ID}`)).toHaveAttribute(
          'data-status',
          'authorized',
        );
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_ConfirmRevokesThatDeviceOnce_${locale}`, async () => {
      const capture = captureRevokes();
      try {
        const user = userEvent.setup();
        renderDevices(locale);
        await user.click(await screen.findByTestId(`revoke-own-device-${LAPTOP_ID}`));
        await user.click(screen.getByTestId('member-device-revoke-confirm'));

        expect(await screen.findByTestId('operation-banner')).toBeInTheDocument();
        expect(screen.queryByTestId('member-device-revoke-panel')).toBeNull();
        await waitFor(() =>
          expect(screen.getByTestId(`device-status-${LAPTOP_ID}`)).toHaveAttribute(
            'data-status',
            'revoked',
          ),
        );
        expect(screen.getByTestId(`device-status-${PHONE_ID}`)).toHaveAttribute(
          'data-status',
          'authorized',
        );
        expect(capture.sent).toHaveLength(1);
        expect(capture.sent[0]?.path).toBe(`/api/v1/member/devices/${LAPTOP_ID}`);
        expect(capture.sent[0]?.key).toBeTruthy();
        expect(screen.queryByTestId(`revoke-own-device-${LAPTOP_ID}`)).toBeNull();
      } finally {
        capture.stop();
      }
    }, 20000);

    it(`TestMEM03_ARefusedRevokeKeepsThePanelAndSaysWhy_${locale}`, async () => {
      server.use(
        http.delete('/api/v1/member/devices/:deviceId', () =>
          HttpResponse.json(
            {
              error: {
                code: 'STATE_CONFLICT',
                message: 'The device changed; reload and try again.',
                retryable: false,
                details: {},
                request_id: 'req-member-device-revoke-refused',
              },
            },
            { status: 409 },
          ),
        ),
      );
      const user = userEvent.setup();
      renderDevices(locale);
      await user.click(await screen.findByTestId(`revoke-own-device-${PHONE_ID}`));
      await user.click(screen.getByTestId('member-device-revoke-confirm'));

      expect(await screen.findByTestId('member-device-action-error')).toBeInTheDocument();
      expect(screen.getByTestId('member-device-revoke-panel')).toHaveTextContent(
        copy.phoneTitle,
      );
      expect(screen.getByTestId('member-device-revoke-confirm')).toBeEnabled();
      expect(screen.queryByTestId('operation-banner')).toBeNull();
    }, 20000);
  }
});
