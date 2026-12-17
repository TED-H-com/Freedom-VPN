import type {
  Architecture,
  ControlStatus,
  DataHealth,
  LifecycleState,
  NodeIncarnationRetireReason,
  NodeIncarnationState,
  NodePlatform,
  ProvisioningState,
  PublicationIntent,
  PublicationObserved,
  SafetyStatus,
} from '../api';
import type { TranslationKey } from '../i18n';

// Record makes a state added to the contract later fail typecheck until it
// has words in both languages.
const PUBLICATION_INTENT_LABELS: Readonly<Record<PublicationIntent, TranslationKey>> = {
  published: 'node.publicationIntent.published',
  unpublished: 'node.publicationIntent.unpublished',
  disabled: 'node.publicationIntent.disabled',
};

const PUBLICATION_OBSERVED_LABELS: Readonly<Record<PublicationObserved, TranslationKey>> =
  {
    absent: 'node.publicationObserved.absent',
    applying: 'node.publicationObserved.applying',
    active: 'node.publicationObserved.active',
    withdrawn: 'node.publicationObserved.withdrawn',
    error: 'node.publicationObserved.error',
  };

const CONTROL_STATUS_LABELS: Readonly<Record<ControlStatus, TranslationKey>> = {
  online: 'node.controlStatus.online',
  stale: 'node.controlStatus.stale',
  offline: 'node.controlStatus.offline',
};

const DATA_HEALTH_LABELS: Readonly<Record<DataHealth, TranslationKey>> = {
  unknown: 'node.dataHealth.unknown',
  healthy: 'node.dataHealth.healthy',
  degraded: 'node.dataHealth.degraded',
  failed: 'node.dataHealth.failed',
};

const PROVISIONING_STATE_LABELS: Readonly<Record<ProvisioningState, TranslationKey>> = {
  pending: 'node.provisioningState.pending',
  applying: 'node.provisioningState.applying',
  ready: 'node.provisioningState.ready',
  failed: 'node.provisioningState.failed',
};

const PLATFORM_OS_LABELS: Readonly<Record<NodePlatform['os'], TranslationKey>> = {
  ubuntu: 'node.platformOs.ubuntu',
};

const ARCHITECTURE_LABELS: Readonly<Record<Architecture, TranslationKey>> = {
  amd64: 'node.architecture.amd64',
  arm64: 'node.architecture.arm64',
};

// The fields control records when what a node or its route reports differs
// from the target: the NetBird route checks and the fresh report a node owes
// after a restore. A field added later shows as control names it.
const DRIFT_FIELD_LABELS: Readonly<Record<string, TranslationKey>> = {
  netbird_route: 'node.driftField.netbirdRoute',
  netbird_route_config: 'node.driftField.netbirdRouteConfig',
  netbird_route_evidence: 'node.driftField.netbirdRouteEvidence',
  desired_state_restore_observation: 'node.driftField.restoreObservation',
};

const SAFETY_STATUS_LABELS: Readonly<Record<SafetyStatus, TranslationKey>> = {
  unknown: 'node.safetyStatus.unknown',
  passed: 'node.safetyStatus.passed',
  failed: 'node.safetyStatus.failed',
  expired: 'node.safetyStatus.expired',
};

const LIFECYCLE_LABELS: Readonly<Record<LifecycleState, TranslationKey>> = {
  enrolling: 'node.lifecycle.enrolling',
  registered: 'node.lifecycle.registered',
  revoked: 'node.lifecycle.revoked',
  retired: 'node.lifecycle.retired',
};

const INCARNATION_STATE_LABELS: Readonly<Record<NodeIncarnationState, TranslationKey>> = {
  active: 'node.incarnationState.active',
  retired: 'node.incarnationState.retired',
};

const INCARNATION_STATE_BADGES: Readonly<Record<NodeIncarnationState, string>> = {
  active: 'badge-success',
  retired: 'badge-neutral',
};

const INCARNATION_RETIRE_REASON_LABELS: Readonly<
  Record<NodeIncarnationRetireReason, TranslationKey>
> = {
  reinstall: 'node.incarnationRetireReason.reinstall',
  revocation: 'node.incarnationRetireReason.revocation',
  supersession: 'node.incarnationRetireReason.supersession',
};

/** The publication settings the node list can filter by, in contract order. */
export const PUBLICATION_INTENTS: readonly PublicationIntent[] = [
  'unpublished',
  'published',
  'disabled',
];

/** The control connection states the node list can filter by. */
export const CONTROL_STATUSES: readonly ControlStatus[] = ['online', 'stale', 'offline'];

/** The node identity states the node list can filter by. */
export const LIFECYCLE_STATES: readonly LifecycleState[] = [
  'enrolling',
  'registered',
  'revoked',
  'retired',
];

function lookup<K extends string>(
  table: Readonly<Record<K, TranslationKey>>,
  code: string,
): TranslationKey | null {
  return Object.hasOwn(table, code) ? (table[code as K] ?? null) : null;
}

/**
 * The words for the publication an operator set for a node. A state the
 * portal does not know gives null, and the page then shows it as control
 * reports it; the same holds for the functions below.
 */
export function publicationIntentLabel(code: string): TranslationKey | null {
  return lookup(PUBLICATION_INTENT_LABELS, code);
}

/** The words for what the network actually does with a node's exit. */
export function publicationObservedLabel(code: string): TranslationKey | null {
  return lookup(PUBLICATION_OBSERVED_LABELS, code);
}

/** The words for a node's connection to control. */
export function controlStatusLabel(code: string): TranslationKey | null {
  return lookup(CONTROL_STATUS_LABELS, code);
}

/** The words for the result of the checks on a node's member traffic path. */
export function dataHealthLabel(code: string): TranslationKey | null {
  return lookup(DATA_HEALTH_LABELS, code);
}

/** The words for how far a node has applied its local settings. */
export function provisioningStateLabel(code: string): TranslationKey | null {
  return lookup(PROVISIONING_STATE_LABELS, code);
}

/** The words for the operating system a node reports. */
export function platformOsLabel(code: string): TranslationKey | null {
  return lookup(PLATFORM_OS_LABELS, code);
}

/** The words for the processor type a node reports. */
export function architectureLabel(code: string): TranslationKey | null {
  return lookup(ARCHITECTURE_LABELS, code);
}

/** The words for what differs between a node's target and reported state. */
export function driftFieldLabel(field: string): TranslationKey | null {
  return lookup(DRIFT_FIELD_LABELS, field);
}

// The route differences carry publication states on one or both sides.
const DRIFT_FIELDS_WITH_PUBLICATION_STATES: ReadonlySet<string> = new Set([
  'netbird_route',
  'netbird_route_evidence',
]);

/**
 * The words for one side of a difference. Only the NetBird route differences
 * carry publication states; every other value, such as a read-back failure,
 * a settings fingerprint or a restore note, is shown as control wrote it.
 */
export function driftValueLabel(field: string, value: string): TranslationKey | null {
  if (!DRIFT_FIELDS_WITH_PUBLICATION_STATES.has(field)) return null;
  return publicationIntentLabel(value) ?? publicationObservedLabel(value);
}

/** The words for a node's isolation and policy check result. */
export function safetyStatusLabel(code: string): TranslationKey | null {
  return lookup(SAFETY_STATUS_LABELS, code);
}

/** The words for whether a node's identity is valid. */
export function lifecycleStateLabel(code: string): TranslationKey | null {
  return lookup(LIFECYCLE_LABELS, code);
}

/** The words for whether one install of a node is still in service. */
export function incarnationStateLabel(code: string): TranslationKey | null {
  return lookup(INCARNATION_STATE_LABELS, code);
}

/** The badge colour for an install's state; an unknown state stays neutral. */
export function incarnationStateBadgeClass(code: string): string {
  return Object.hasOwn(INCARNATION_STATE_BADGES, code)
    ? INCARNATION_STATE_BADGES[code as NodeIncarnationState]
    : 'badge-neutral';
}

/** The words for why an install stopped. */
export function incarnationRetireReasonLabel(code: string): TranslationKey | null {
  return lookup(INCARNATION_RETIRE_REASON_LABELS, code);
}
