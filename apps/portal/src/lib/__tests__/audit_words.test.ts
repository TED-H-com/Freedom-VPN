import { describe, expect, it } from 'vitest';
import type { AuditEvent, ResourceType } from '../../api';
import { en, type TranslationKey, zhTW } from '../../i18n';
import {
  AUDIT_RESOURCE_TYPES,
  auditActorLabel,
  auditChangeLines,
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

  it('TestSEC01_AuditChangesNameEachFieldOnceWithBothSides', () => {
    expect(
      auditChangeLines({
        before: { publication_intent: 'unpublished' },
        after: { publication_intent: 'published' },
      }),
    ).toEqual([
      {
        field: 'publication_intent',
        before: { kind: 'text', text: 'unpublished' },
        after: { kind: 'text', text: 'published' },
        same: false,
      },
    ]);

    // Fields before the change come first, then fields only the after side
    // has. A missing field and a null are both "not set"; control's
    // placeholder for a value it does not record is "hidden", never shown.
    expect(
      auditChangeLines({
        before: { state: 'active', note: null, setup_key: '[REDACTED]' },
        after: {
          reason: 'Planned work',
          state: 'active',
          enabled: false,
          limits: { up: 10 },
        },
      }),
    ).toEqual([
      {
        field: 'state',
        before: { kind: 'text', text: 'active' },
        after: { kind: 'text', text: 'active' },
        same: true,
      },
      {
        field: 'note',
        before: { kind: 'notSet' },
        after: { kind: 'notSet' },
        same: true,
      },
      {
        field: 'setup_key',
        before: { kind: 'hidden' },
        after: { kind: 'notSet' },
        same: false,
      },
      {
        field: 'reason',
        before: { kind: 'notSet' },
        after: { kind: 'text', text: 'Planned work' },
        same: false,
      },
      {
        field: 'enabled',
        before: { kind: 'notSet' },
        after: { kind: 'no' },
        same: false,
      },
      {
        field: 'limits',
        before: { kind: 'notSet' },
        after: { kind: 'text', text: '{"up":10}' },
        same: false,
      },
    ]);

    expect(
      auditChangeLines({
        before: { max: 1800, on: true },
        after: { max: 3600, on: true },
      }),
    ).toEqual([
      {
        field: 'max',
        before: { kind: 'text', text: '1800' },
        after: { kind: 'text', text: '3600' },
        same: false,
      },
      { field: 'on', before: { kind: 'yes' }, after: { kind: 'yes' }, same: true },
    ]);
  });

  it('TestSEC01_AuditChangesWithNothingRecordedHaveNoLines', () => {
    expect(auditChangeLines({ before: null, after: null })).toEqual([]);
    expect(auditChangeLines({ before: {}, after: {} })).toEqual([]);
    expect(auditChangeLines(undefined)).toEqual([]);
    expect(auditChangeLines(null)).toEqual([]);
  });
});
