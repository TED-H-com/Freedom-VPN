import { describe, expect, it } from 'vitest';
import { en, type TranslationKey, zhTW } from '../../i18n';
import {
  architectureLabel,
  CONTROL_STATUSES,
  controlStatusLabel,
  dataHealthLabel,
  driftFieldLabel,
  driftValueLabel,
  incarnationRetireReasonLabel,
  incarnationStateBadgeClass,
  incarnationStateLabel,
  LIFECYCLE_STATES,
  lifecycleStateLabel,
  platformOsLabel,
  provisioningStateLabel,
  PUBLICATION_INTENTS,
  publicationIntentLabel,
  publicationObservedLabel,
  safetyStatusLabel,
} from '../nodeStateWords';

// Every node state the contract defines has words in both languages, and a
// value the contract does not define gives no words, so a screen falls back
// to the value itself instead of showing an empty badge.

const CASES: Array<[string, (code: string) => TranslationKey | null, string[]]> = [
  [
    'publication intent',
    publicationIntentLabel,
    ['published', 'unpublished', 'disabled'],
  ],
  [
    'publication observed',
    publicationObservedLabel,
    ['absent', 'applying', 'active', 'withdrawn', 'error'],
  ],
  ['control status', controlStatusLabel, ['online', 'stale', 'offline']],
  ['safety status', safetyStatusLabel, ['unknown', 'passed', 'failed', 'expired']],
  [
    'lifecycle state',
    lifecycleStateLabel,
    ['enrolling', 'registered', 'revoked', 'retired'],
  ],
  ['traffic path check', dataHealthLabel, ['unknown', 'healthy', 'degraded', 'failed']],
  [
    'settings on the node',
    provisioningStateLabel,
    ['pending', 'applying', 'ready', 'failed'],
  ],
  ['system', platformOsLabel, ['ubuntu']],
  ['processor type', architectureLabel, ['amd64', 'arm64']],
  [
    'difference from the target',
    driftFieldLabel,
    [
      'netbird_route',
      'netbird_route_config',
      'netbird_route_evidence',
      'desired_state_restore_observation',
    ],
  ],
  ['install state', incarnationStateLabel, ['active', 'retired']],
  [
    'install retire reason',
    incarnationRetireReasonLabel,
    ['reinstall', 'revocation', 'supersession'],
  ],
];

describe('node state words', () => {
  it('TestNODE01_EveryNodeStateHasWordsInBothLanguages', () => {
    for (const [, label, codes] of CASES) {
      for (const code of codes) {
        const key = label(code);
        expect(key, code).not.toBeNull();
        if (!key) continue;
        expect(en[key], `${key} en`).toBeTruthy();
        expect(zhTW[key], `${key} zh-TW`).toBeTruthy();
        expect(en[key]).not.toBe(code);
      }
    }
  });

  it('TestNODE01_UnknownNodeStatesGiveNoWords', () => {
    for (const [name, label] of CASES) {
      for (const code of ['', 'revoked_soon', '__proto__', 'constructor', 'toString']) {
        expect(label(code), `${name} ${code}`).toBeNull();
      }
    }
    // Control status is only online, stale or offline. A revoked node is a
    // lifecycle state, so the control filter must not offer it.
    expect(controlStatusLabel('revoked')).toBeNull();
  });

  it('TestNODE01_FilterChoicesAreContractValuesWithWords', () => {
    expect([...PUBLICATION_INTENTS].sort()).toEqual([
      'disabled',
      'published',
      'unpublished',
    ]);
    expect([...CONTROL_STATUSES].sort()).toEqual(['offline', 'online', 'stale']);
    expect([...LIFECYCLE_STATES].sort()).toEqual([
      'enrolling',
      'registered',
      'retired',
      'revoked',
    ]);
    for (const v of PUBLICATION_INTENTS) expect(publicationIntentLabel(v)).not.toBeNull();
    for (const v of CONTROL_STATUSES) expect(controlStatusLabel(v)).not.toBeNull();
    for (const v of LIFECYCLE_STATES) expect(lifecycleStateLabel(v)).not.toBeNull();
  });

  it('TestNODE02_RouteDifferencesNamePublicationStatesAndKeepOtherValues', () => {
    expect(driftValueLabel('netbird_route', 'published')).toBe(
      publicationIntentLabel('published'),
    );
    expect(driftValueLabel('netbird_route', 'withdrawn')).toBe(
      publicationObservedLabel('withdrawn'),
    );
    expect(driftValueLabel('netbird_route_evidence', 'unpublished')).toBe(
      publicationIntentLabel('unpublished'),
    );
    // A read-back failure, a settings fingerprint and a restore note stay as
    // control wrote them.
    expect(
      driftValueLabel('netbird_route_evidence', 'readback_failed:unavailable'),
    ).toBeNull();
    expect(driftValueLabel('netbird_route_config', '0a1b2c3d4e5f6071')).toBeNull();
    expect(driftValueLabel('desired_state_restore_observation', 'published')).toBeNull();
    expect(driftValueLabel('netbird_route', 'constructor')).toBeNull();
  });

  it('TestNODE02_InstallStatesHaveTheirOwnBadges', () => {
    expect(incarnationStateBadgeClass('active')).toBe('badge-success');
    expect(incarnationStateBadgeClass('retired')).toBe('badge-neutral');
    expect(incarnationStateBadgeClass('constructor')).toBe('badge-neutral');
  });
});
