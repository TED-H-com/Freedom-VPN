import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, expect, it, vi } from 'vitest';
import { AppRoutes } from '../../App';
import { SessionProvider } from '../../context/SessionContext';
import { en, I18nProvider } from '../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../mocks/data';
import { setMockPersona } from '../../mocks/handlers';
import { server } from '../../mocks/server';

afterEach(() => vi.restoreAllMocks());

function openEnrollment(path = '/admin/nodes/new') {
  setMockPersona('admin');
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <I18nProvider initialLocale="en">
        <SessionProvider>
          <MemoryRouter initialEntries={[path]}>
            <AppRoutes />
          </MemoryRouter>
        </SessionProvider>
      </I18nProvider>
    </QueryClientProvider>,
  );
  return screen.findByTestId('create-enrollment-submit-btn');
}

function delay() {
  let finish!: () => void;
  const pending = new Promise<void>((resolve) => {
    finish = resolve;
  });
  return { pending, finish };
}

it('TestAT06_F2 issues one code at a time and ignores a previous clipboard write', async () => {
  const user = userEvent.setup();
  const second = delay();
  const clipboard = delay();
  const write = vi
    .spyOn(navigator.clipboard, 'writeText')
    .mockReturnValueOnce(clipboard.pending);
  let posts = 0;
  server.use(
    http.post('/api/v1/admin/enrollments', async () => {
      const number = ++posts;
      if (number >= 2) await second.pending;
      const created = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.EnrollmentCreated);
      created.enrollment.enrollment_id = crypto.randomUUID();
      created.token = number === 1 ? 'test-only-1' : 'test-only-2';
      return HttpResponse.json(created, { status: 201 });
    }),
  );
  const submit = await openEnrollment();
  await user.click(submit);
  await user.click(await screen.findByTestId('copy-enrollment-token-btn'));
  expect(write).toHaveBeenCalledWith('test-only-1');
  await user.click(submit);
  await waitFor(() => expect(posts).toBe(2), { timeout: 10000 });
  expect.soft(screen.queryByTestId('one-time-token-value')).toBeNull();
  expect.soft(submit).toBeDisabled();
  fireEvent.submit(submit.closest('form')!);
  second.finish();
  await screen.findByText('test-only-2', undefined, { timeout: 10000 });
  await act(async () => {
    clipboard.finish();
    await clipboard.pending;
  });
  expect.soft(posts).toBe(2);
  expect(screen.getByTestId('copy-enrollment-token-btn')).toHaveTextContent(
    en['admin.enrollment.oneTime.copyBtn'],
  );
  await user.click(screen.getByTestId('copy-enrollment-token-btn'));
  expect(write).toHaveBeenLastCalledWith('test-only-2');
  expect(screen.getByTestId('copy-enrollment-token-btn')).toHaveTextContent(
    en['common.copied'],
  );
}, 20000);

it('TestAT06_F9 recovers the existing enrollment after a lost response without offering an empty code', async () => {
  const submit = await openEnrollment();
  const send = globalThis.fetch;
  const keys: (string | null)[] = [];
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const response = await send(input, init);
    if (init?.method === 'POST' && String(input).endsWith('/admin/enrollments')) {
      keys.push(new Headers(init.headers).get('Idempotency-Key'));
      if (keys.length === 1) throw new TypeError('Lost response');
    }
    return response;
  });
  fireEvent.click(submit);
  await screen.findByTestId('create-enrollment-error');
  fireEvent.click(submit);
  const link = await screen.findByTestId('navigate-enrollment-status-link');
  expect(keys[0]).toBeTruthy();
  expect(keys).toEqual([keys[0], keys[0]]);
  expect(link).toHaveAttribute(
    'href',
    `/admin/enrollments/${CONTRACT_EXAMPLES_USED_BY_MOCKS.EnrollmentCreated.enrollment.enrollment_id}`,
  );
  expect(screen.queryByTestId('one-time-enrollment-banner')).toBeNull();
  expect(screen.queryByTestId('one-time-token-value')).toBeNull();
  expect(screen.queryByTestId('copy-enrollment-token-btn')).toBeNull();
  expect(screen.getByTestId('enrollment-replay')).toHaveTextContent(/revoke.*new/i);
});

it.each([
  [false, 'test-only'],
  [true, '   '],
] as const)(
  'TestAT06_F9 checks availability (%s) and token content before display',
  async (available, token) => {
    server.use(
      http.post('/api/v1/admin/enrollments', () =>
        HttpResponse.json(
          {
            ...CONTRACT_EXAMPLES_USED_BY_MOCKS.EnrollmentCreated,
            secret_available: available,
            token,
          },
          { status: 201 },
        ),
      ),
    );
    fireEvent.click(await openEnrollment());
    await screen.findByTestId('navigate-enrollment-status-link');
    expect(screen.queryByTestId('one-time-token-value')).toBeNull();
    expect(screen.queryByTestId('copy-enrollment-token-btn')).toBeNull();
  },
);
