import { describe, expect, it } from 'vitest';
import type {
  DeviceStatus,
  DnsPolicyEvidence,
  EntitlementState,
  GrantSource,
  MemberDevice,
  PlanRef,
  SubscriptionSummary,
} from '../../api';
import { en, zhTW } from '../../i18n';
import {
  DEVICE_STATUSES,
  devicePlatformLabel,
  deviceStatusFilter,
  deviceStatusLabel,
  dnsApplyResultLabel,
  ENTITLEMENT_STATES,
  entitlementBadgeClass,
  entitlementStateFilter,
  entitlementStateLabel,
  grantCanBeWithdrawn,
  grantSourceLabel,
  grantStanding,
  grantStandingBadgeClass,
  grantStandingLabel,
  planName,
  providerLabel,
  providerStatusLabel,
  reconciliationBadgeClass,
  reconciliationLabel,
  usageQualityLabels,
  type GrantStanding,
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

const DEVICE_STATUS_CODES: Record<DeviceStatus, true> = {
  pending: true,
  authorized: true,
  rejected_over_limit: true,
  revoked: true,
};

const GRANT_SOURCES: Record<GrantSource, true> = {
  admin_grant: true,
  trial: true,
  compensation: true,
  migration: true,
};

const DEVICE_PLATFORMS: Record<MemberDevice['platform'], true> = {
  windows: true,
  macos: true,
  ios: true,
  android: true,
  linux: true,
  unknown: true,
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

  it('TestMEM01_DeviceFilterOffersExactlyTheContractStatuses', () => {
    const offered = DEVICE_STATUSES.map(([status]) => status);
    expect([...offered].sort()).toEqual(Object.keys(DEVICE_STATUS_CODES).sort());
    expect(new Set(offered).size).toBe(offered.length);
    expect(deviceStatusFilter('revoked')).toBe('revoked');
    expect(deviceStatusFilter('rejected_over_limit')).toBe('rejected_over_limit');
    expect(deviceStatusFilter('approved')).toBeNull();
    expect(deviceStatusFilter('all')).toBeNull();
    expect(deviceStatusFilter(null)).toBeNull();
    expect(deviceStatusFilter('constructor')).toBeNull();
  });

  it('TestMEM01_EveryDeviceStatusAndGrantSourceHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      for (const [codes, label] of [
        [Object.keys(DEVICE_STATUS_CODES), deviceStatusLabel],
        [Object.keys(GRANT_SOURCES), grantSourceLabel],
      ] as const) {
        const words = codes.map((code) => {
          const key = label(code);
          expect(key, code).not.toBeNull();
          const text = dict[key!];
          expect(text, code).toBeTruthy();
          expect(text).not.toBe(code);
          return text;
        });
        expect(new Set(words).size).toBe(words.length);
      }
    }
  });

  it('TestMEM02_EveryDevicePlatformHasItsNameInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(DEVICE_PLATFORMS).map((platform) => {
        const key = devicePlatformLabel(platform);
        expect(key, platform).not.toBeNull();
        const text = dict[key!];
        expect(text, platform).toBeTruthy();
        expect(text).not.toBe(platform);
        return text;
      });
      expect(new Set(words).size).toBe(words.length);
    }
    // Operating system names read the same in both languages, written the
    // way their makers write them.
    expect(en[devicePlatformLabel('macos')!]).toBe('macOS');
    expect(zhTW[devicePlatformLabel('ios')!]).toBe('iOS');
    expect(en[devicePlatformLabel('unknown')!]).not.toBe(
      zhTW[devicePlatformLabel('unknown')!],
    );
  });

  it('TestENT01_UnknownCodesStayAsControlReportsThem', () => {
    expect(entitlementStateLabel('refunded')).toBeNull();
    expect(entitlementStateLabel('hasOwnProperty')).toBeNull();
    expect(dnsApplyResultLabel('skipped')).toBeNull();
    expect(dnsApplyResultLabel('__proto__')).toBeNull();
    expect(deviceStatusLabel('approved')).toBeNull();
    expect(grantSourceLabel('gift')).toBeNull();
    expect(grantSourceLabel('valueOf')).toBeNull();
    expect(devicePlatformLabel('freebsd')).toBeNull();
    expect(devicePlatformLabel('toString')).toBeNull();
  });
});

describe('access grant standing', () => {
  const NOW = Date.parse('2026-12-16T12:00:00Z');
  const times = (from: string, until: string, revoked: string | null = null) => ({
    valid_from: from,
    valid_until: until,
    revoked_at: revoked,
  });

  it('TestMEM03_GrantStandingFollowsItsTimes', () => {
    expect(
      grantStanding(times('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z'), NOW),
    ).toBe('active');
    expect(
      grantStanding(times('2026-12-20T00:00:00Z', '2027-01-01T00:00:00Z'), NOW),
    ).toBe('upcoming');
    expect(
      grantStanding(times('2026-11-01T00:00:00Z', '2026-12-01T00:00:00Z'), NOW),
    ).toBe('ended');
    // A grant ends at its valid_until, as control counts it.
    expect(
      grantStanding(times('2026-11-01T00:00:00Z', '2026-12-16T12:00:00Z'), NOW),
    ).toBe('ended');
    // A withdrawn grant reads as withdrawn even when its window had not ended.
    expect(
      grantStanding(
        times('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z', '2026-12-10T00:00:00Z'),
        NOW,
      ),
    ).toBe('withdrawn');
  });

  it('TestMEM03_OnlyCurrentAndLaterGrantsCanBeWithdrawn', () => {
    expect(
      grantCanBeWithdrawn(times('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z'), NOW),
    ).toBe(true);
    expect(
      grantCanBeWithdrawn(times('2026-12-20T00:00:00Z', '2027-01-01T00:00:00Z'), NOW),
    ).toBe(true);
    expect(
      grantCanBeWithdrawn(times('2026-11-01T00:00:00Z', '2026-12-01T00:00:00Z'), NOW),
    ).toBe(false);
    expect(
      grantCanBeWithdrawn(
        times('2026-12-01T00:00:00Z', '2027-01-01T00:00:00Z', '2026-12-10T00:00:00Z'),
        NOW,
      ),
    ).toBe(false);
  });

  it('TestMEM03_EveryGrantStandingHasWordsInBothLanguages', () => {
    const standings: GrantStanding[] = ['active', 'upcoming', 'ended', 'withdrawn'];
    const seen = new Set<string>();
    for (const standing of standings) {
      const key = grantStandingLabel(standing);
      expect(en[key]).toBeTruthy();
      expect(zhTW[key]).toBeTruthy();
      seen.add(en[key]);
      expect(grantStandingBadgeClass(standing)).toMatch(/^badge-/);
    }
    expect(seen.size).toBe(standings.length);
  });
});

// The subscription statuses the billing worker accepts from Stripe
// (internal/billing); any other value is shown as the provider sent it.
const PROVIDER_STATUSES = [
  'incomplete',
  'incomplete_expired',
  'trialing',
  'active',
  'past_due',
  'canceled',
  'unpaid',
  'paused',
] as const;

const RECONCILIATION_STATES: Record<SubscriptionSummary['reconciliation_status'], true> =
  {
    ok: true,
    pending: true,
    anomaly: true,
  };

function plan(display_name: PlanRef['display_name'], code = 'standard'): PlanRef {
  return {
    plan_id: '22222222-0000-4000-8000-000000000001',
    plan_revision_id: '22222222-0000-4000-8000-000000000002',
    code,
    display_name,
  };
}

describe('plan, payment and usage words', () => {
  it('TestENT01_PlanIsNamedInTheReadersLanguage', () => {
    const both = plan({ 'zh-TW': '標準方案', en: 'Standard' });
    expect(planName(both, 'en')).toBe('Standard');
    expect(planName(both, 'zh-TW')).toBe('標準方案');
    // A plan with no English name falls back to its Traditional Chinese name,
    // and a plan whose name is blank falls back to its code.
    expect(planName(plan({ 'zh-TW': '標準方案' }), 'en')).toBe('標準方案');
    expect(planName(plan({ 'zh-TW': '  ' }, 'basic'), 'zh-TW')).toBe('basic');
    expect(planName(plan({ 'zh-TW': '標準方案', en: ' ' }, 'basic'), 'en')).toBe('basic');
    expect(planName(null, 'en')).toBeNull();
  });

  it('TestMTR04_UsageQualityNotesComeMostImportantFirst', () => {
    expect(
      usageQualityLabels({
        estimated: false,
        gap: false,
        reconciliation_in_progress: false,
      }),
    ).toEqual([]);
    expect(
      usageQualityLabels({
        estimated: true,
        gap: true,
        reconciliation_in_progress: true,
      }),
    ).toEqual([
      'member.usage.quality.gap',
      'member.usage.quality.reconciling',
      'member.usage.quality.estimated',
    ]);
    expect(
      usageQualityLabels({
        estimated: true,
        gap: false,
        reconciliation_in_progress: false,
      }),
    ).toEqual(['member.usage.quality.estimated']);
  });

  it('TestBILL01_EveryProviderStatusHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = PROVIDER_STATUSES.map((status) => {
        const key = providerStatusLabel(status);
        expect(key, status).not.toBeNull();
        const text = dict[key!];
        expect(text, status).toBeTruthy();
        expect(text).not.toBe(status);
        return text;
      });
      expect(new Set(words).size).toBe(words.length);
      expect(dict[providerLabel('stripe')!]).toBe('Stripe');
    }
  });

  it('TestBILL01_EveryCheckResultHasDistinctWordsAndAColour', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(RECONCILIATION_STATES).map((status) => {
        const key = reconciliationLabel(status);
        expect(key, status).not.toBeNull();
        expect(dict[key!], status).toBeTruthy();
        return dict[key!];
      });
      expect(new Set(words).size).toBe(words.length);
    }
    expect(reconciliationBadgeClass('ok')).toBe('badge-success');
    expect(reconciliationBadgeClass('pending')).toBe('badge-neutral');
    expect(reconciliationBadgeClass('anomaly')).toBe('badge-danger');
    // A result this build does not know is shown as one that needs a look.
    expect(reconciliationBadgeClass('drifted')).toBe('badge-danger');
    expect(reconciliationBadgeClass('constructor')).toBe('badge-danger');
  });

  it('TestBILL01_UnknownProviderValuesStayAsTheProviderSentThem', () => {
    expect(providerStatusLabel('refunded')).toBeNull();
    expect(providerStatusLabel('toString')).toBeNull();
    expect(providerLabel('paypal')).toBeNull();
    expect(providerLabel('__proto__')).toBeNull();
    expect(reconciliationLabel('drifted')).toBeNull();
    expect(reconciliationLabel('hasOwnProperty')).toBeNull();
  });
});
