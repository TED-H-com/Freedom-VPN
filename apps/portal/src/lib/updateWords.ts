import type {
  HealthCheckStatus,
  Release,
  UpdateBatchState,
  UpdateHealth,
  UpdateJobState,
  UpdateTargetBucket,
} from '../api';
import type { TranslationKey } from '../i18n';

const STATE_LABELS: Readonly<
  Record<UpdateJobState | UpdateTargetBucket, TranslationKey>
> = {
  queued: 'admin.updates.state.queued',
  waiting_online: 'admin.updates.state.waitingOnline',
  downloading: 'admin.updates.state.downloading',
  verifying: 'admin.updates.state.verifying',
  applying: 'admin.updates.state.applying',
  checking: 'admin.updates.state.checking',
  succeeded: 'admin.updates.state.succeeded',
  already_current: 'admin.updates.state.alreadyCurrent',
  failed: 'admin.updates.state.failed',
  rolled_back: 'admin.updates.state.rolledBack',
  superseded: 'admin.updates.state.superseded',
  superseded_incarnation: 'admin.updates.state.supersededIncarnation',
  cancelled: 'admin.updates.state.cancelled',
  cancelled_revoked: 'admin.updates.state.cancelledRevoked',
  cancelled_retired: 'admin.updates.state.cancelledRetired',
};

const BATCH_STATE_LABELS: Readonly<Record<UpdateBatchState, TranslationKey>> = {
  accepted: 'admin.updates.batchState.accepted',
  waiting: 'admin.updates.batchState.waiting',
  running: 'admin.updates.batchState.running',
  completed: 'admin.updates.batchState.completed',
  completed_with_exceptions: 'admin.updates.batchState.completedWithExceptions',
};

const HEALTH_CHECK_LABELS: Readonly<Record<keyof UpdateHealth, TranslationKey>> = {
  processes: 'admin.updates.healthCheck.processes',
  identity_and_state: 'admin.updates.healthCheck.identityAndState',
  internet_only: 'admin.updates.healthCheck.internetOnly',
  dns_policy: 'admin.updates.healthCheck.dnsPolicy',
  tunnel_probe: 'admin.updates.healthCheck.tunnelProbe',
};

const HEALTH_RESULT_LABELS: Readonly<Record<HealthCheckStatus, TranslationKey>> = {
  passed: 'admin.updates.healthResult.passed',
  failed: 'admin.updates.healthResult.failed',
  not_run: 'admin.updates.healthResult.notRun',
};

// The release support form on the DNS page names the signature check with the
// same words.
const RELEASE_VERIFICATION_LABELS: Readonly<
  Record<Release['verification_state'], TranslationKey>
> = {
  verifying: 'admin.dns.releaseSupportForm.verification.verifying',
  verified: 'admin.dns.releaseSupportForm.verification.verified',
  rejected: 'admin.dns.releaseSupportForm.verification.rejected',
};

const RELEASE_SUPPORT_LABELS: Readonly<Record<Release['support_state'], TranslationKey>> =
  {
    approved: 'admin.updates.support.approved',
    not_approved: 'admin.updates.support.notApproved',
    revoked: 'admin.updates.support.revoked',
  };

// Every update job state the contract lists, in the order a target moves
// through them. The fleet page offers them as its target filter, and control
// filters a batch's targets by exactly one of them.
const UPDATE_JOB_STATE_SET: Readonly<Record<UpdateJobState, true>> = {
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

export const UPDATE_JOB_STATES: readonly UpdateJobState[] = Object.keys(
  UPDATE_JOB_STATE_SET,
) as UpdateJobState[];

/** The update job state an address names, or undefined for any other value. */
export function updateJobStateFilter(value: string | null): UpdateJobState | undefined {
  return value !== null && Object.hasOwn(UPDATE_JOB_STATE_SET, value)
    ? (value as UpdateJobState)
    : undefined;
}

/**
 * The release and update page's address for one batch. Given an update state,
 * the page shows only that batch's nodes in that state; any other value, or
 * none, opens the whole batch.
 */
export function batchTargetsAddress(batchId: string, state?: string | null): string {
  const params = new URLSearchParams({ batch_id: batchId });
  const shown = updateJobStateFilter(state ?? null);
  if (shown !== undefined) params.set('target_state', shown);
  return `/admin/updates?${params.toString()}`;
}

function lookup<K extends string>(
  table: Readonly<Record<K, TranslationKey>>,
  code: string,
): TranslationKey | null {
  return Object.hasOwn(table, code) ? (table[code as K] ?? null) : null;
}

/**
 * The words for an update job state or a batch progress count. A code the
 * portal does not know gives null, and the page then shows the code as
 * control reports it; the same holds for the functions below.
 */
export function updateStateLabel(code: string): TranslationKey | null {
  return lookup(STATE_LABELS, code);
}

/** The words for a batch's state. */
export function updateBatchStateLabel(code: string): TranslationKey | null {
  return lookup(BATCH_STATE_LABELS, code);
}

/** The words for one of the health checks an agent runs after an update. */
export function updateHealthCheckLabel(code: string): TranslationKey | null {
  return lookup(HEALTH_CHECK_LABELS, code);
}

/** The words for a health check's result. */
export function updateHealthResultLabel(code: string): TranslationKey | null {
  return lookup(HEALTH_RESULT_LABELS, code);
}

/** The words for a registered release's signature check. */
export function releaseVerificationLabel(code: string): TranslationKey | null {
  return lookup(RELEASE_VERIFICATION_LABELS, code);
}

/** The words for whether the release support policy approves a release for updates. */
export function releaseSupportLabel(code: string): TranslationKey | null {
  return lookup(RELEASE_SUPPORT_LABELS, code);
}
