import { describe, expect, it } from 'vitest';
import type { EnrollmentState } from '../../api';
import { en, zhTW } from '../../i18n';
import { enrollmentBadgeClass, enrollmentStateLabel } from '../enrollmentWords';

// Typed as a full record so the type check fails when the contract adds or
// drops an enrollment state and this list is not updated with it.
const CONTRACT_STATES: Record<EnrollmentState, true> = {
  pending: true,
  consumed: true,
  expired: true,
  revoked: true,
};

describe('src/lib/enrollmentWords', () => {
  it('TestENR01_EveryEnrollmentStateHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(CONTRACT_STATES).map((state) => {
        const key = enrollmentStateLabel(state);
        expect(key, state).not.toBeNull();
        const text = dict[key!];
        expect(text, state).toBeTruthy();
        expect(text).not.toBe(state);
        return text;
      });
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it('TestENR01_OnlyAnUnusedTokenShowsAsUsable', () => {
    expect(enrollmentBadgeClass('pending')).toBe('badge-info');
    expect(enrollmentBadgeClass('consumed')).toBe('badge-success');
    expect(enrollmentBadgeClass('expired')).toBe('badge-neutral');
    expect(enrollmentBadgeClass('revoked')).toBe('badge-neutral');
    expect(enrollmentBadgeClass('reissued')).toBe('badge-neutral');
  });

  it('TestENR01_UnknownEnrollmentStatesStayAsControlReportsThem', () => {
    expect(enrollmentStateLabel('reissued')).toBeNull();
    expect(enrollmentStateLabel('toString')).toBeNull();
    expect(enrollmentStateLabel('__proto__')).toBeNull();
  });
});
