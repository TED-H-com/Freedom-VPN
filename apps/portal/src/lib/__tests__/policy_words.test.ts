import { describe, expect, it } from 'vitest';
import type { PolicyType } from '../../api';
import { en, zhTW } from '../../i18n';
import {
  createInitialMockState,
  FALLBACK_RELEASE_ID,
  PRIMARY_RELEASE_ID,
} from '../../mocks/data';
import {
  dnsRuleReasonLabel,
  POLICY_TYPE_LABELS,
  releaseName,
  releaseNames,
} from '../policyWords';

const POLICY_TYPES: PolicyType[] = [
  'plan',
  'fair_use',
  'dns_profile',
  'domain_rule_set',
  'threat_feed',
  'release_support',
];

describe('src/lib/policyWords', () => {
  it('TestADM_EveryPolicyTypeHasWordsInBothLanguages', () => {
    for (const type of POLICY_TYPES) {
      const key = POLICY_TYPE_LABELS[type];
      for (const dict of [en, zhTW]) {
        expect(dict[key]).toBeTruthy();
        expect(dict[key]).not.toBe(type);
      }
    }
  });

  it('TestDNS_RuleReasonCodesInWordsOnlyWhenKnown', () => {
    expect(dnsRuleReasonLabel('admin_rule')).toBe('admin.dns.rules.reason.adminRule');
    expect(dnsRuleReasonLabel('false_positive')).toBe(
      'admin.dns.rules.reason.falsePositive',
    );
    // A code the portal does not know is shown as control reports it.
    expect(dnsRuleReasonLabel('partner_request')).toBeNull();
    expect(dnsRuleReasonLabel('toString')).toBeNull();
  });

  it('TestUPD_ReleasesNamedByVersionOrKeepTheirID', () => {
    const releases = createInitialMockState().releaseList.items;
    const missing = '0f8c2a7e-4b1d-4e6a-9c3f-5d2e8b7a1c90';
    expect(
      releaseNames([FALLBACK_RELEASE_ID, PRIMARY_RELEASE_ID, missing], releases),
    ).toEqual(['1.0.9', '1.1.0', missing]);
  });

  it('TestUPD_OneReleaseNamedByVersionOrKeepsItsID', () => {
    const releases = createInitialMockState().releaseList.items;
    expect(releaseName(PRIMARY_RELEASE_ID, releases)).toBe('1.1.0');
    expect(releaseName(FALLBACK_RELEASE_ID, releases)).toBe('1.0.9');
    // Before the release list loads, the release keeps its ID.
    expect(releaseName(PRIMARY_RELEASE_ID, [])).toBe(PRIMARY_RELEASE_ID);
    // A release listed with an empty version keeps its ID too.
    const unnamed = releases.map((r) =>
      r.release_id === PRIMARY_RELEASE_ID ? { ...r, product_version: '' } : r,
    );
    expect(releaseName(PRIMARY_RELEASE_ID, unnamed)).toBe(PRIMARY_RELEASE_ID);
    expect(releaseName(FALLBACK_RELEASE_ID, unnamed)).toBe('1.0.9');
  });
});
