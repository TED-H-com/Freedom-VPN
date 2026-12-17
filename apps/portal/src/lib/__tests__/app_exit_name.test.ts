import { describe, expect, it } from 'vitest';
import { appExitName } from '../appExitName';
import { sha256Hex } from '../sha256';

describe('sha256Hex', () => {
  it('TestEXIT02_MatchesTheStandardTestVectors', () => {
    expect(sha256Hex('')).toBe(
      'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    );
    expect(sha256Hex('abc')).toBe(
      'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad',
    );
    // 56 bytes: the length no longer fits in the first block.
    expect(sha256Hex('abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq')).toBe(
      '248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1',
    );
    // 130 UTF-8 bytes over three blocks.
    expect(sha256Hex('台北出口 '.repeat(10))).toBe(
      'b94a0367d95c3eff60eb1d551a7665ba77e7477fd01bef122e2eda22113c25c0',
    );
  });
});

describe('appExitName', () => {
  it('TestEXIT02_NamesAnExitAsTheRouteNetworkIDThatNetBirdLists', () => {
    // The same example is pinned by TestEXIT02_ in internal/netbird.
    expect(appExitName('caba5aec-4b2b-432c-9512-211a7b3e96db')).toBe(
      'fvpn-exit-525d4b183cc1becbd640b559',
    );
  });
});
