import { describe, expect, it } from 'vitest';
import { fupOverrideHasEnded, fupOverrideProblems } from '../fupOverride';

const MEMBER_ID = '2c1b0a9f-8e7d-4c6b-9a5f-4e3d2c1b0a9f';
// A fixed "now", so the drafts below stay in the future whenever the tests run.
const NOW = Date.parse('2026-12-17T09:00:00Z');

const FILLED = {
  memberId: MEMBER_ID,
  downBps: '50000000',
  upBps: '20000000',
  validUntil: '2027-01-08T00:00:00Z',
};

describe('src/lib/fupOverride', () => {
  it('TestFUP_OverrideFilledDraftHasNoProblems', () => {
    expect(fupOverrideProblems(FILLED, NOW)).toEqual([]);
    expect(
      fupOverrideProblems({ ...FILLED, memberId: `  ${MEMBER_ID.toUpperCase()}  ` }, NOW),
    ).toEqual([]);
    expect(fupOverrideProblems({ ...FILLED, downBps: '0', upBps: ' 1 ' }, NOW)).toEqual(
      [],
    );
  });

  it('TestFUP_OverrideEmptySpeedsAreRequiredNotGuessed', () => {
    expect(fupOverrideProblems({ ...FILLED, downBps: '', upBps: '   ' }, NOW)).toEqual([
      { field: '/down_bps', reason: 'required' },
      { field: '/up_bps', reason: 'required' },
    ]);
  });

  it('TestFUP_OverrideSpeedsMustBeWholeBitsPerSecond', () => {
    for (const bad of ['50 Mbps', '-1', '1.5', '007', '9007199254740992']) {
      expect(fupOverrideProblems({ ...FILLED, downBps: bad }, NOW), bad).toEqual([
        { field: '/down_bps', reason: 'invalid' },
      ]);
    }
    expect(fupOverrideProblems({ ...FILLED, upBps: '9007199254740991' }, NOW)).toEqual(
      [],
    );
  });

  it('TestFUP_OverrideNeedsAMemberIdAndAUtcEndTime', () => {
    expect(
      fupOverrideProblems({ ...FILLED, memberId: ' ', validUntil: '' }, NOW),
    ).toEqual([
      { field: '/member_id', reason: 'required' },
      { field: '/valid_until', reason: 'required' },
    ]);
    expect(
      fupOverrideProblems(
        {
          ...FILLED,
          memberId: 'member-a',
          validUntil: '2027-01-08 00:00',
        },
        NOW,
      ),
    ).toEqual([
      { field: '/member_id', reason: 'format' },
      { field: '/valid_until', reason: 'format' },
    ]);
    expect(
      fupOverrideProblems({ ...FILLED, validUntil: '2027-01-08T00:00:00.5Z' }, NOW),
    ).toEqual([]);
  });
});

describe('src/lib/fupOverride: overrides that have ended (§11.1)', () => {
  it('TestFUP04_OverrideMustEndAfterNow', () => {
    for (const ended of [
      '2026-12-17T09:00:00Z',
      '2026-12-17T08:59:59.999Z',
      '2026-11-01T00:00:00Z',
    ]) {
      expect(fupOverrideProblems({ ...FILLED, validUntil: ended }, NOW), ended).toEqual([
        { field: '/valid_until', reason: 'fair_use_expired_override' },
      ]);
    }
    expect(
      fupOverrideProblems({ ...FILLED, validUntil: '2026-12-17T09:00:00.001Z' }, NOW),
    ).toEqual([]);
  });

  it('TestFUP04_OverrideHasEndedAtItsEndTime', () => {
    expect(fupOverrideHasEnded({ valid_until: '2026-11-01T00:00:00Z' }, NOW)).toBe(true);
    expect(fupOverrideHasEnded({ valid_until: '2026-12-17T09:00:00Z' }, NOW)).toBe(true);
    expect(fupOverrideHasEnded({ valid_until: '2026-12-17T09:00:01Z' }, NOW)).toBe(false);
    expect(fupOverrideHasEnded({ valid_until: '2027-01-08T00:00:00Z' }, NOW)).toBe(false);
  });
});
