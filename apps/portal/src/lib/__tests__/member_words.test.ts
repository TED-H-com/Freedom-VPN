import { describe, expect, it } from 'vitest';
import type { DnsPolicyEvidence, EntitlementState } from '../../api';
import { en, zhTW } from '../../i18n';
import {
  dnsApplyResultLabel,
  ENTITLEMENT_STATES,
  entitlementBadgeClass,
  entitlementStateFilter,
  entitlementStateLabel,
} from '../memberWords';

// Typed as full records so the type check fails when the contract adds or
// drops a state or an apply result and these lists are not updated with it.
const CONTRACT_STATES: Record<EntitlementState, true> = {
  pending_payment: true,
  active: true,
  cancel_at_period_end: true,
  past_due: true,
  grace: true,
  expired: true,
  suspended: true,
  closed: true,
};

const APPLY_RESULTS: Record<DnsPolicyEvidence['outcome'], true> = {
  applied: true,
  partial: true,
  failed: true,
  not_run: true,
};

describe('src/lib/memberWords', () => {
  it('TestENT01_StateFilterOffersExactlyTheContractAccessStates', () => {
    const offered = ENTITLEMENT_STATES.map(([state]) => state);
    expect([...offered].sort()).toEqual(Object.keys(CONTRACT_STATES).sort());
    expect(new Set(offered).size).toBe(offered.length);
    // The filter used to leave grace out, so members in their grace period
    // could not be listed on their own.
    expect(offered).toContain('grace');
  });

  it('TestENT01_StateFilterRefusesAStateControlWouldRefuse', () => {
    expect(entitlementStateFilter('grace')).toBe('grace');
    expect(entitlementStateFilter('closed')).toBe('closed');
    expect(entitlementStateFilter('refunded')).toBeNull();
    expect(entitlementStateFilter('all')).toBeNull();
    expect(entitlementStateFilter('')).toBeNull();
    expect(entitlementStateFilter(null)).toBeNull();
    expect(entitlementStateFilter('toString')).toBeNull();
    expect(entitlementStateFilter('__proto__')).toBeNull();
  });

  it('TestENT01_EveryAccessStateHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(CONTRACT_STATES).map((state) => {
        const key = entitlementStateLabel(state);
        expect(key, state).not.toBeNull();
        const text = dict[key!];
        expect(text, state).toBeTruthy();
        expect(text).not.toBe(state);
        return text;
      });
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it('TestENT01_OnlyStatesThatStillServeShowAsRunning', () => {
    const running = Object.keys(CONTRACT_STATES).filter(
      (state) => entitlementBadgeClass(state) === 'badge-success',
    );
    expect(running.sort()).toEqual(['active', 'cancel_at_period_end']);
    for (const state of ['pending_payment', 'past_due', 'grace']) {
      expect(entitlementBadgeClass(state), state).toBe('badge-warning');
    }
    for (const state of ['expired', 'suspended', 'closed']) {
      expect(entitlementBadgeClass(state), state).toBe('badge-danger');
    }
    // A state this build does not know is never shown as running.
    expect(entitlementBadgeClass('refunded')).toBe('badge-danger');
  });

  it('TestDNS01_EveryApplyResultHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(APPLY_RESULTS).map((result) => {
        const key = dnsApplyResultLabel(result);
        expect(key, result).not.toBeNull();
        const text = dict[key!];
        expect(text, result).toBeTruthy();
        expect(text).not.toBe(result);
        return text;
      });
      // partial, failed and not_run never read as applied.
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it('TestENT01_UnknownCodesStayAsControlReportsThem', () => {
    expect(entitlementStateLabel('refunded')).toBeNull();
    expect(entitlementStateLabel('hasOwnProperty')).toBeNull();
    expect(dnsApplyResultLabel('skipped')).toBeNull();
    expect(dnsApplyResultLabel('__proto__')).toBeNull();
  });
});
