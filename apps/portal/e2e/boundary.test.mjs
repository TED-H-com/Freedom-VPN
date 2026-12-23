import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import test from 'node:test';
import { loadConfigFromFile } from 'vite';

test('TestSEC01_devStackRefusesInheritedCentralFilesBeforeConnecting', () => {
  for (const name of ['FVPN_DATABASE_URL_FILE', 'FVPN_MEMBERS_CONFIG_FILE']) {
    const result = spawnSync(process.execPath, ['e2e/dev-stack.mjs'], {
      env: { [name]: 'must-never-be-read' },
      encoding: 'utf8',
    });
    assert.equal(result.status, 1);
    assert.match(result.stderr, new RegExp(`TEST ONLY: unset ${name}`));
    assert.doesNotMatch(result.stderr, /must-never-be-read/);
  }
});

test('TestSEC01_buildRefusesMockOverridesEvenInTestMode', async (t) => {
  const old = process.env.VITE_API_MOCK;
  t.after(() => {
    if (old === undefined) delete process.env.VITE_API_MOCK;
    else process.env.VITE_API_MOCK = old;
  });
  for (const [mode, override] of [
    ['production', '1'],
    ['test', '0'],
  ]) {
    process.env.VITE_API_MOCK = override;
    await assert.rejects(
      loadConfigFromFile({ command: 'build', mode }, undefined, undefined, 'silent'),
      /TEST ONLY: VITE_API_MOCK/,
    );
  }
});

test('TestSEC01_mockSessionCannotUseRealSignInOrAPI', async () => {
  for (const name of ['VITE_API_BASE_URL', 'VITE_AUTH_BASE_URL']) {
    const old = process.env[name];
    try {
      process.env[name] = 'https://example.invalid';
      await assert.rejects(
        loadConfigFromFile(
          { command: 'serve', mode: 'test' },
          undefined,
          undefined,
          'silent',
        ),
        new RegExp(`TEST ONLY: unset ${name}`),
      );
    } finally {
      if (old === undefined) delete process.env[name];
      else process.env[name] = old;
    }
  }
});

test('TestSEC01_devStackRefusesDatabaseOverridesBeforeConnecting', () => {
  for (const field of ['database', 'dbname']) {
    const result = spawnSync(process.execPath, ['e2e/dev-stack.mjs'], {
      env: { FVPN_TEST_DATABASE_URL: `postgres://127.0.0.1:0/admin?${field}=foreign` },
      encoding: 'utf8',
    });
    assert.equal(result.status, 1);
    assert.match(result.stderr, /FVPN_TEST_DATABASE_URL must not override/);
    assert.doesNotMatch(result.stderr, /foreign/);
  }
});
