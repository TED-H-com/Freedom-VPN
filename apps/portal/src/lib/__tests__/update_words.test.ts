import { describe, expect, it } from 'vitest';
import type {
  HealthCheckStatus,
  Release,
  UpdateBatchState,
  UpdateHealth,
  UpdateJobState,
  UpdateTargetBucket,
} from '../../api';
import { en, type TranslationKey, zhTW } from '../../i18n';
import {
  releaseSupportLabel,
  releaseVerificationLabel,
  updateBatchStateLabel,
  updateHealthCheckLabel,
  updateHealthResultLabel,
  updateStateLabel,
} from '../updateWords';

// Typed as full records so the type check fails when the contract adds a
// state, count, check or result and these lists are not updated with it.
const JOB_STATES: Record<UpdateJobState, true> = {
  queued: true,
  waiting_online: true,
  downloading: true,
  verifying: true,
  applying: true,
  checking: true,
  succeeded: true,
  already_current: true,
  failed: true,
  rolled_back: true,
  superseded: true,
  superseded_incarnation: true,
  cancelled_revoked: true,
  cancelled_retired: true,
};

const COUNT_BUCKETS: Record<UpdateTargetBucket, true> = {
  queued: true,
  waiting_online: true,
  downloading: true,
  verifying: true,
  applying: true,
  checking: true,
  succeeded: true,
  already_current: true,
  failed: true,
  rolled_back: true,
  superseded: true,
  cancelled: true,
};

const BATCH_STATES: Record<UpdateBatchState, true> = {
  accepted: true,
  waiting: true,
  running: true,
  completed: true,
  completed_with_exceptions: true,
};

const HEALTH_CHECKS: Record<keyof UpdateHealth, true> = {
  processes: true,
  identity_and_state: true,
  internet_only: true,
  dns_policy: true,
  tunnel_probe: true,
};

const HEALTH_RESULTS: Record<HealthCheckStatus, true> = {
  passed: true,
  failed: true,
  not_run: true,
};

const RELEASE_VERIFICATION_STATES: Record<Release['verification_state'], true> = {
  verifying: true,
  verified: true,
  rejected: true,
};

const RELEASE_SUPPORT_STATES: Record<Release['support_state'], true> = {
  approved: true,
  not_approved: true,
  revoked: true,
};

type Words = (code: string) => TranslationKey | null;

const GROUPS: Array<[string, Record<string, true>, Words]> = [
  ['job state', JOB_STATES, updateStateLabel],
  ['count', COUNT_BUCKETS, updateStateLabel],
  ['batch state', BATCH_STATES, updateBatchStateLabel],
  ['health check', HEALTH_CHECKS, updateHealthCheckLabel],
  ['health result', HEALTH_RESULTS, updateHealthResultLabel],
  ['release signature check', RELEASE_VERIFICATION_STATES, releaseVerificationLabel],
  ['release approval', RELEASE_SUPPORT_STATES, releaseSupportLabel],
];

describe('src/lib/updateWords', () => {
  it('TestUPD02_EveryUpdateCodeHasWordsInBothLanguages', () => {
    for (const [group, codes, words] of GROUPS) {
      for (const code of Object.keys(codes)) {
        const key = words(code);
        expect(key, `${group} ${code}`).not.toBeNull();
        for (const dict of [en, zhTW]) {
          expect(dict[key!], `${group} ${code}`).toBeTruthy();
          expect(dict[key!]).not.toBe(code);
        }
      }
    }
  });

  it('TestUPD02_WordsTellEachStateApartInEachLanguage', () => {
    for (const [, codes, words] of GROUPS) {
      for (const dict of [en, zhTW]) {
        const shown = Object.keys(codes).map((code) => dict[words(code)!]);
        expect(new Set(shown).size).toBe(shown.length);
      }
    }
  });

  it('TestUPD05_RolledBackIsNeverWordedAsUpdated', () => {
    for (const dict of [en, zhTW]) {
      expect(dict[updateStateLabel('rolled_back')!]).not.toBe(
        dict[updateStateLabel('succeeded')!],
      );
    }
  });

  it('TestUPD02_UnknownUpdateCodesStayAsControlReportsThem', () => {
    expect(updateStateLabel('paused')).toBeNull();
    expect(updateBatchStateLabel('cancelled')).toBeNull();
    expect(updateHealthCheckLabel('disk_space')).toBeNull();
    expect(updateHealthResultLabel('skipped')).toBeNull();
    expect(updateStateLabel('constructor')).toBeNull();
    expect(releaseVerificationLabel('pending')).toBeNull();
    expect(releaseSupportLabel('serving')).toBeNull();
    expect(releaseSupportLabel('toString')).toBeNull();
  });
});
