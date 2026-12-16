import type { AuditEvent, ResourceType } from '../api';
import type { TranslationKey } from '../i18n';

/**
 * Every resource type the audit log can be filtered by, in the contract's
 * order, with its words. Control refuses any other `resource_type`.
 */
export const AUDIT_RESOURCE_TYPES: ReadonlyArray<
  readonly [ResourceType, TranslationKey]
> = [
  ['node', 'admin.audit.resource.node'],
  ['enrollment', 'admin.audit.resource.enrollment'],
  ['exit', 'admin.audit.resource.exit'],
  ['member', 'admin.audit.resource.member'],
  ['member_device', 'admin.audit.resource.memberDevice'],
  ['entitlement_grant', 'admin.audit.resource.entitlementGrant'],
  ['policy_definition', 'admin.audit.resource.policyDefinition'],
  ['policy_revision', 'admin.audit.resource.policyRevision'],
  ['release', 'admin.audit.resource.release'],
  ['update_batch', 'admin.audit.resource.updateBatch'],
  ['update_target', 'admin.audit.resource.updateTarget'],
  ['checkout_session', 'admin.audit.resource.checkoutSession'],
  ['fleet_config', 'admin.audit.resource.fleetConfig'],
  ['admin_identity', 'admin.audit.resource.adminIdentity'],
  ['member_group', 'admin.audit.resource.memberGroup'],
];

const ACTOR_LABELS: Readonly<Record<AuditEvent['actor']['type'], TranslationKey>> = {
  admin: 'admin.audit.actor.admin',
  member: 'admin.audit.actor.member',
  node: 'admin.audit.actor.node',
  system: 'admin.audit.actor.system',
};

const RESULT_LABELS: Readonly<Record<AuditEvent['result'], TranslationKey>> = {
  succeeded: 'admin.audit.result.succeeded',
  failed: 'admin.audit.result.failed',
  denied: 'admin.audit.result.denied',
};

function lookup<K extends string>(
  table: Readonly<Record<K, TranslationKey>>,
  code: string,
): TranslationKey | null {
  return Object.hasOwn(table, code) ? (table[code as K] ?? null) : null;
}

/** The resource type a filter value names, or null for one control refuses. */
export function auditResourceFilter(value: string | null): ResourceType | null {
  return AUDIT_RESOURCE_TYPES.find(([type]) => type === value)?.[0] ?? null;
}

/**
 * The words for an audit resource type, actor type or result. A code the
 * portal does not know gives null, and the page then shows the code as
 * control reports it.
 */
export function auditResourceLabel(code: string): TranslationKey | null {
  return AUDIT_RESOURCE_TYPES.find(([type]) => type === code)?.[1] ?? null;
}

export function auditActorLabel(code: string): TranslationKey | null {
  return lookup(ACTOR_LABELS, code);
}

export function auditResultLabel(code: string): TranslationKey | null {
  return lookup(RESULT_LABELS, code);
}
