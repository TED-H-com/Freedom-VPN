import { describe, expect, it } from 'vitest';
import type { ReleaseSupportPayload } from '../../api';
import {
  releaseIdsIn,
  releaseSupportChoicesFrom,
  releaseSupportPayloadFrom,
  releaseSupportProblems,
} from '../releaseSupportDraft';

const A = '6d2797d0-b9a5-4724-96af-9b3039d351b1';
const B = 'cdb25ffa-5395-400c-ad3e-b32899f14bb8';
const C = '4a1f6c2e-8d3b-4f7a-9c1e-2b5d7e9f0a13';
const D = '9e3b1d7a-2c4f-4e8b-a6d0-5f1c3b7e9a24';

const CURRENT: ReleaseSupportPayload = {
  approved_release_ids: [A],
  revoked_release_ids: [D],
  minimum_serving_version: { serving_release_ids: [B, A] },
};

describe('src/lib/releaseSupportDraft (§13.2)', () => {
  it('TestUPD_ReleaseSupportChoicesStartWhereThePolicyPutsEachRelease', () => {
    expect(releaseIdsIn(CURRENT)).toEqual([B, A, D]);
    expect(releaseIdsIn(undefined)).toEqual([]);
    expect(releaseSupportChoicesFrom(CURRENT, [A, C])).toEqual({
      [A]: 'approved',
      [B]: 'serving',
      [C]: 'unlisted',
      [D]: 'revoked',
    });
    expect(releaseSupportChoicesFrom(undefined, [C])).toEqual({ [C]: 'unlisted' });
  });

  it('TestUPD_ReleaseSupportPayloadKeepsUnchangedListsAsTheyWere', () => {
    const choices = releaseSupportChoicesFrom(CURRENT, [C]);
    expect(releaseSupportPayloadFrom(choices, CURRENT)).toEqual(CURRENT);
  });

  it('TestUPD_ReleaseSupportPayloadMovesAReleaseToTheEndOfItsNewList', () => {
    const choices = {
      ...releaseSupportChoicesFrom(CURRENT, [C]),
      [B]: 'revoked' as const,
      [C]: 'approved' as const,
      [D]: 'unlisted' as const,
    };
    expect(releaseSupportPayloadFrom(choices, CURRENT)).toEqual({
      approved_release_ids: [A, C],
      revoked_release_ids: [B],
      minimum_serving_version: { serving_release_ids: [A, C] },
    });
  });

  it('TestUPD_ReleaseSupportPayloadNeverOverlapsAndApprovedStaysServing', () => {
    // A policy that names a release in two lists comes back with it in one.
    const messy: ReleaseSupportPayload = {
      approved_release_ids: [A, A],
      revoked_release_ids: [A, B],
      minimum_serving_version: { serving_release_ids: [] },
    };
    const payload = releaseSupportPayloadFrom(
      releaseSupportChoicesFrom(messy, []),
      messy,
    );
    expect(payload).toEqual({
      approved_release_ids: [A],
      revoked_release_ids: [B],
      minimum_serving_version: { serving_release_ids: [A] },
    });
  });

  it('TestUPD_ReleaseSupportProblemsNeedOneReleaseNodesMayRun', () => {
    expect(releaseSupportProblems({})).toEqual([
      {
        field: '/payload/minimum_serving_version/serving_release_ids',
        reason: 'release_serving_empty',
      },
    ]);
    expect(releaseSupportProblems({ [A]: 'revoked', [B]: 'unlisted' })).toHaveLength(1);
    expect(releaseSupportProblems({ [A]: 'serving' })).toEqual([]);
    expect(releaseSupportProblems({ [A]: 'approved' })).toEqual([]);
  });
});
