import { errors } from '@playwright/test';
import assert from 'node:assert/strict';
import test from 'node:test';
import { readMemberSnapshot } from './member-screen-budget.mjs';

test('TestAT04_RetryOnlyPollingReadTimeoutsWithinTheOriginalBudget', async () => {
  const deadline = Date.now() + 5000;
  const timeout = new errors.TimeoutError('TEST ONLY timeout');
  let calls = 0;
  const request = {
    async get(url, opts) {
      calls++;
      assert.equal(url, '/me');
      assert.ok(opts.timeout <= 2000 && opts.timeout > 0);
      throw timeout;
    },
  };
  assert.equal(await readMemberSnapshot(request, '/me', deadline), null);
  await assert.rejects(readMemberSnapshot(request, '/me', 0), /deadline/);
  assert.equal(calls, 1);
  await assert.rejects(
    readMemberSnapshot(
      {
        get() {
          throw new Error('transport closed');
        },
      },
      '/me',
      deadline,
    ),
    /transport closed/,
  );
});

test('TestAT04_PollDisposesResponsesAndRejectsHTTPFailures', async () => {
  let disposed = 0;
  for (const status of [200, 403, 503]) {
    const request = {
      async get() {
        return {
          ok: () => status === 200,
          status: () => status,
          json: async () => ({ member_id: 'TEST ONLY' }),
          dispose: async () => {
            disposed++;
          },
        };
      },
    };
    const read = readMemberSnapshot(request, '/me', Date.now() + 5000);
    if (status === 200) assert.equal((await read).member_id, 'TEST ONLY');
    else await assert.rejects(read, new RegExp(String(status)));
  }
  assert.equal(disposed, 3);
});
