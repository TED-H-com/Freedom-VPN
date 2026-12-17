import { describe, expect, it } from 'vitest';
import type { FairUseStatus } from '../../api';
import { memberTierWords, speedName, speedReasonKey } from '../speedWords';

function status(over: Partial<FairUseStatus>): FairUseStatus {
  return {
    state: 'normal',
    tier_index: 0,
    tier_name: null,
    rate: null,
    reason: null,
    applying: false,
    resets_at: null,
    as_of: null,
    ...over,
  };
}

describe('speedWords', () => {
  it('TestFUP_SpeedNameIsTheOperatorsTierNameInTheReadersLanguage', () => {
    const named = status({ tier_name: { 'zh-TW': '標準', en: 'Standard' } });
    expect(speedName(named, 'en')).toEqual({ name: 'Standard' });
    expect(speedName(named, 'zh-TW')).toEqual({ name: '標準' });
    // A tier named only in Chinese still shows that name to an English reader.
    const zhOnly = status({
      tier_name: { 'zh-TW': '標準' } as FairUseStatus['tier_name'],
    });
    expect(speedName(zhOnly, 'en')).toEqual({ name: '標準' });
  });

  it('TestFUP_AdjustedSpeedWithoutATierNameIsNeverCalledNormal', () => {
    for (const tier_name of [null, { 'zh-TW': ' ', en: '' }]) {
      expect(speedName(status({ state: 'adjusted', tier_name }), 'en')).toEqual({
        key: 'member.service.fupAdjustedLabel',
      });
      expect(speedName(status({ state: 'normal', tier_name }), 'en')).toEqual({
        key: 'member.service.normalSpeed',
      });
    }
  });

  it('TestFUP_SpeedReasonNamesWhoAdjustedItOnce', () => {
    const tier = { name: 'Heavy use' };
    expect(speedReasonKey(status({ state: 'normal' }), tier)).toBeNull();
    expect(
      speedReasonKey(status({ state: 'adjusted', reason: 'fair_use_tier' }), tier),
    ).toBeNull();
    expect(
      speedReasonKey(status({ state: 'adjusted', reason: 'admin_override' }), tier),
    ).toBe('member.service.fupOverrideLabel');
    expect(speedReasonKey(status({ state: 'adjusted', reason: null }), tier)).toBe(
      'member.service.fupAdjustedLabel',
    );
    // The speed line already says "Speed adjusted", so the note is not repeated.
    const adjusted = status({ state: 'adjusted', reason: null });
    expect(speedReasonKey(adjusted, speedName(adjusted, 'en'))).toBeNull();
    const override = status({ state: 'adjusted', reason: 'admin_override' });
    expect(speedReasonKey(override, speedName(override, 'en'))).toBe(
      'member.service.fupOverrideLabel',
    );
  });

  it('TestFUP_MemberTierWithoutAnAppliedTierIsNeverCalledNormal', () => {
    // Shadow mode and members not evaluated this month report no tier.
    expect(memberTierWords(null)).toEqual({
      key: 'admin.members.fupNoTier',
      adjusted: false,
    });
    expect(memberTierWords(0)).toEqual({
      key: 'admin.members.fupNormal',
      adjusted: false,
    });
    expect(memberTierWords(2)).toEqual({
      key: 'admin.members.fupAdjusted',
      index: 2,
      adjusted: true,
    });
  });
});
