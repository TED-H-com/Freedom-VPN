import { expect, it } from 'vitest';
import { FreedomVpnApiClient, NetworkError } from '../../api';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS, PRIMARY_MEMBER_ID } from '../../mocks/data';

const interrupted = () =>
  new Response(
    new ReadableStream({
      start(controller) {
        controller.error(new TypeError('Interrupted response'));
      },
    }),
    { status: 202 },
  );

for (const [name, response] of [
  ['interrupted', interrupted],
  ['truncated', () => new Response('{"operation_id":', { status: 202 })],
  ['empty', () => new Response(null, { status: 202 })],
  ['missing operation', () => Response.json({}, { status: 202 })],
  ['invalid operation', () => Response.json({ operation_id: 42 }, { status: 202 })],
  ...[{ operation_id: 'incomplete' }, { status: 1 }, { resource: null }].map(
    (fields) =>
      [
        'malformed ' + Object.keys(fields)[0],
        () =>
          Response.json(
            { ...CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation, ...fields },
            { status: 202 },
          ),
      ] as const,
  ),
] as const) {
  it(`TestAPI02_RetryAfter202_${name}`, async () => {
    const grants = new Map<string, string>();
    const keys: string[] = [];
    const client = new FreedomVpnApiClient({
      fetchImpl: async (_, init) => {
        const key = new Headers(init?.headers).get('Idempotency-Key')!;
        keys.push(key);
        if (!grants.has(key)) grants.set(key, crypto.randomUUID());
        if (keys.length === 1) return response();
        return Response.json(
          { ...CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation, operation_id: grants.get(key) },
          { status: 202 },
        );
      },
    });
    const validUntil = new Date(Date.now() + 86400000).toISOString();
    const submit = () =>
      client.createMemberGrant(PRIMARY_MEMBER_ID, {
        source: 'admin_grant',
        reason: 'Access',
        valid_until: validUntil,
      });
    await expect(submit()).rejects.toBeInstanceOf(NetworkError);
    await submit();
    expect(keys[0]).toBeTruthy();
    expect(keys[1]).toBe(keys[0]);
    expect(grants.size).toBe(1);
    await submit();
    expect(grants.size).toBe(2);
  });
}
