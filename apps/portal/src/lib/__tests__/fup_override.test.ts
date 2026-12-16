import { describe, expect, it } from 'vitest';
import { fupOverrideProblems } from '../fupOverride';

const MEMBER_ID = '2c1b0a9f-8e7d-4c6b-9a5f-4e3d2c1b0a9f';

const FILLED = {
  memberId: MEMBER_ID,
  downBps: '50000000',
  upBps: '20000000',
  validUntil: '2027-01-08T00:00:00Z',
};

describe('src/lib/fupOverride', () => {
  it('TestFUP_OverrideFilledDraftHasNoProblems', () => {
    expect(fupOverrideProblems(FILLED)).toEqual([]);
    expect(
      fupOverrideProblems({ ...FILLED, memberId: `  ${MEMBER_ID.toUpperCase()}  ` }),
    ).toEqual([]);
    expect(fupOverrideProblems({ ...FILLED, downBps: '0', upBps: ' 1 ' })).toEqual([]);
  });

  it('TestFUP_OverrideEmptySpeedsAreRequiredNotGuessed', () => {
    expect(fupOverrideProblems({ ...FILLED, downBps: '', upBps: '   ' })).toEqual([
      { field: '/down_bps', reason: 'required' },
      { field: '/up_bps', reason: 'required' },
    ]);
  });

  it('TestFUP_OverrideSpeedsMustBeWholeBitsPerSecond', () => {
    for (const bad of ['50 Mbps', '-1', '1.5', '007', '9007199254740992']) {
      expect(fupOverrideProblems({ ...FILLED, downBps: bad }), bad).toEqual([
        { field: '/down_bps', reason: 'invalid' },
      ]);
    }
    expect(fupOverrideProblems({ ...FILLED, upBps: '9007199254740991' })).toEqual([]);
  });

  it('TestFUP_OverrideNeedsAMemberIdAndAUtcEndTime', () => {
    expect(fupOverrideProblems({ ...FILLED, memberId: ' ', validUntil: '' })).toEqual([
      { field: '/member_id', reason: 'required' },
      { field: '/valid_until', reason: 'required' },
    ]);
    expect(
      fupOverrideProblems({
        ...FILLED,
        memberId: 'member-a',
        validUntil: '2027-01-08 00:00',
      }),
    ).toEqual([
      { field: '/member_id', reason: 'format' },
      { field: '/valid_until', reason: 'format' },
    ]);
    expect(
      fupOverrideProblems({ ...FILLED, validUntil: '2027-01-08T00:00:00.5Z' }),
    ).toEqual([]);
  });
});
