import { describe, expect, it } from 'vitest';
import type { AuditEvent, ResourceType } from '../../api';
import { en, type TranslationKey, zhTW } from '../../i18n';
import {
  AUDIT_RESOURCE_TYPES,
  auditActorLabel,
  auditResourceFilter,
  auditResourceLabel,
  auditResultLabel,
} from '../auditWords';

// Typed as a full record so the type check fails when the contract adds or
// drops a resource type and this list is not updated with it.
const CONTRACT_RESOURCE_TYPES: Record<ResourceType, true> = {
  node: true,
  enrollment: true,
  exit: true,
  member: true,
  member_device: true,
  entitlement_grant: true,
  policy_definition: true,
  policy_revision: true,
  release: true,
  update_batch: true,
  update_target: true,
  checkout_session: true,
  fleet_config: true,
  admin_identity: true,
  member_group: true,
};

const ACTORS: Record<AuditEvent['actor']['type'], true> = {
  admin: true,
  member: true,
  node: true,
  system: true,
};

const RESULTS: Record<AuditEvent['result'], true> = {
  succeeded: true,
  failed: true,
  denied: true,
};

describe('src/lib/auditWords', () => {
  it('TestSEC01_AuditFilterOffersExactlyTheContractResourceTypes', () => {
    const offered = AUDIT_RESOURCE_TYPES.map(([type]) => type);
    expect([...offered].sort()).toEqual(Object.keys(CONTRACT_RESOURCE_TYPES).sort());
    expect(new Set(offered).size).toBe(offered.length);
  });

  it('TestSEC01_AuditFilterRefusesATypeControlWouldRefuse', () => {
    expect(auditResourceFilter('fleet_config')).toBe('fleet_config');
    expect(auditResourceFilter('member_group')).toBe('member_group');
    // `policy` is not a resource type; control answers 400 for it.
    expect(auditResourceFilter('policy')).toBeNull();
    expect(auditResourceFilter('all')).toBeNull();
    expect(auditResourceFilter('')).toBeNull();
    expect(auditResourceFilter(null)).toBeNull();
    expect(auditResourceFilter('toString')).toBeNull();
  });

  it('TestSEC01_EveryAuditCodeHasWordsInBothLanguages', () => {
    const keys: Array<[string, TranslationKey | null]> = [
      ...Object.keys(CONTRACT_RESOURCE_TYPES).map(
        (c): [string, TranslationKey | null] => [c, auditResourceLabel(c)],
      ),
      ...Object.keys(ACTORS).map((c): [string, TranslationKey | null] => [
        c,
        auditActorLabel(c),
      ]),
      ...Object.keys(RESULTS).map((c): [string, TranslationKey | null] => [
        c,
        auditResultLabel(c),
      ]),
    ];
    for (const [code, key] of keys) {
      expect(key, code).not.toBeNull();
      for (const dict of [en, zhTW]) {
        const words = dict[key!];
        expect(words, `${code} ${key}`).toBeTruthy();
        expect(words).not.toBe(code);
      }
    }
  });

  it('TestSEC01_ResourceTypeWordsAreDistinctInEachLanguage', () => {
    for (const dict of [en, zhTW]) {
      const words = AUDIT_RESOURCE_TYPES.map(([, key]) => dict[key]);
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it('TestSEC01_UnknownAuditCodesStayAsControlReportsThem', () => {
    expect(auditActorLabel('robot')).toBeNull();
    expect(auditResultLabel('pending')).toBeNull();
    expect(auditResourceLabel('policy')).toBeNull();
    expect(auditActorLabel('hasOwnProperty')).toBeNull();
    expect(auditResultLabel('__proto__')).toBeNull();
  });
});
