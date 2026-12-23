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

/**
 * Every action the server records in the audit log, with its words. Actions
 * are an open dotted pattern; TestAudit_EveryRecordedActionHasAdminWords fails
 * when the server records one that is not listed here.
 */
const ACTION_LABELS: Readonly<Record<string, TranslationKey>> = {
  'billing.checkout': 'admin.audit.action.billing.checkout',
  'billing.checkout_closed': 'admin.audit.action.billing.checkout_closed',
  'billing.checkout_completed': 'admin.audit.action.billing.checkout_completed',
  'billing.portal': 'admin.audit.action.billing.portal',
  'billing.portal_completed': 'admin.audit.action.billing.portal_completed',
  'billing.reconciled': 'admin.audit.action.billing.reconciled',
  'bootstrap.claimed': 'admin.audit.action.bootstrap.claimed',
  'device.authorization.external_withdrawal':
    'admin.audit.action.device.authorization.external_withdrawal',
  'device.authorize': 'admin.audit.action.device.authorize',
  'device.revoke': 'admin.audit.action.device.revoke',
  'dns.feed.refresh_failed': 'admin.audit.action.dns.feed.refresh_failed',
  'dns.feed.refreshed': 'admin.audit.action.dns.feed.refreshed',
  'dns.publish': 'admin.audit.action.dns.publish',
  'dns.publish_failed': 'admin.audit.action.dns.publish_failed',
  'dns.withdraw': 'admin.audit.action.dns.withdraw',
  'enrollment.consumed': 'admin.audit.action.enrollment.consumed',
  'enrollment.created': 'admin.audit.action.enrollment.created',
  'enrollment.revoked': 'admin.audit.action.enrollment.revoked',
  'fleet_config.update': 'admin.audit.action.fleet_config.update',
  'fup.generation.issued': 'admin.audit.action.fup.generation.issued',
  'fup.override.revoked': 'admin.audit.action.fup.override.revoked',
  'fup.override.set': 'admin.audit.action.fup.override.set',
  'fup.tier.relaxed': 'admin.audit.action.fup.tier.relaxed',
  'group.create': 'admin.audit.action.group.create',
  'identity_binding.created': 'admin.audit.action.identity_binding.created',
  'identity_binding.proof_updated': 'admin.audit.action.identity_binding.proof_updated',
  'identity_binding.rejected': 'admin.audit.action.identity_binding.rejected',
  'member.close': 'admin.audit.action.member.close',
  'member.entitlement_changed': 'admin.audit.action.member.entitlement_changed',
  'member.grant': 'admin.audit.action.member.grant',
  'member.grant_revoke': 'admin.audit.action.member.grant_revoke',
  'member.nodes_completed': 'admin.audit.action.member.nodes_completed',
  'member.patch': 'admin.audit.action.member.patch',
  'member.policy_compiled': 'admin.audit.action.member.policy_compiled',
  'member.register': 'admin.audit.action.member.register',
  'netbird.observed': 'admin.audit.action.netbird.observed',
  'netbird_peer.withdraw_paid_groups':
    'admin.audit.action.netbird_peer.withdraw_paid_groups',
  'netbird_route.disable': 'admin.audit.action.netbird_route.disable',
  'node.desired_state_compiled': 'admin.audit.action.node.desired_state_compiled',
  'node.disable': 'admin.audit.action.node.disable',
  'node.generation_hold.escalated': 'admin.audit.action.node.generation_hold.escalated',
  'node.identity.conflict': 'admin.audit.action.node.identity.conflict',
  'node.identity_withdrawal_failed': 'admin.audit.action.node.identity_withdrawal_failed',
  'node.identity_withdrawn': 'admin.audit.action.node.identity_withdrawn',
  'node.lease_renewed': 'admin.audit.action.node.lease_renewed',
  'node.observation_applied': 'admin.audit.action.node.observation_applied',
  'node.operation_target_acknowledged':
    'admin.audit.action.node.operation_target_acknowledged',
  'node.operation_target_unconfirmed':
    'admin.audit.action.node.operation_target_unconfirmed',
  'node.peer_discovered': 'admin.audit.action.node.peer_discovered',
  'node.peer_discovery_failed': 'admin.audit.action.node.peer_discovery_failed',
  'node.publish': 'admin.audit.action.node.publish',
  'node.resolver_document_issued': 'admin.audit.action.node.resolver_document_issued',
  'node.retired': 'admin.audit.action.node.retired',
  'node.revoke_isolation_pending': 'admin.audit.action.node.revoke_isolation_pending',
  'node.revoke_isolation_resolved': 'admin.audit.action.node.revoke_isolation_resolved',
  'node.revoked': 'admin.audit.action.node.revoked',
  'node.unpublish': 'admin.audit.action.node.unpublish',
  'node.update': 'admin.audit.action.node.update',
  'outbox.dead_letter': 'admin.audit.action.outbox.dead_letter',
  'policy.activate': 'admin.audit.action.policy.activate',
  'policy.revision.create': 'admin.audit.action.policy.revision.create',
  'release.register': 'admin.audit.action.release.register',
  'release.verify': 'admin.audit.action.release.verify',
  'release_support.activate': 'admin.audit.action.release_support.activate',
  'retention.purge': 'admin.audit.action.retention.purge',
  'session.login': 'admin.audit.action.session.login',
  'session.logout': 'admin.audit.action.session.logout',
  'update_batch.create': 'admin.audit.action.update_batch.create',
  'update_batch.first_sync': 'admin.audit.action.update_batch.first_sync',
  'update_batch.retry': 'admin.audit.action.update_batch.retry',
  'update_observation.unexpected_release':
    'admin.audit.action.update_observation.unexpected_release',
  'update_result.accept': 'admin.audit.action.update_result.accept',
  'update_result.conflict': 'admin.audit.action.update_result.conflict',
  'update_result.rollback_refused': 'admin.audit.action.update_result.rollback_refused',
  'usage.adjustment.create': 'admin.audit.action.usage.adjustment.create',
  'usage.ingest_rejected': 'admin.audit.action.usage.ingest_rejected',
  'usage_ledger.begin_recovery': 'admin.audit.action.usage_ledger.begin_recovery',
  'usage_ledger.complete_recovery': 'admin.audit.action.usage_ledger.complete_recovery',
  'usage_ledger.freeze': 'admin.audit.action.usage_ledger.freeze',
  'usage_ledger.queue_projection_rebuild':
    'admin.audit.action.usage_ledger.queue_projection_rebuild',
  'worker.hold': 'admin.audit.action.worker.hold',
  'worker.release': 'admin.audit.action.worker.release',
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

const RESOURCE_ID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * True for a whole ID as control records it. Control filters the audit log by
 * request ID and actor ID only when given the whole ID.
 */
export function isWholeId(value: string): boolean {
  return RESOURCE_ID.test(value);
}

/**
 * The start of a local calendar day, from a date field's YYYY-MM-DD, as the
 * UTC time control takes for occurred_from and occurred_to. plusDays 1 gives
 * the start of the next day, so an until date includes its whole day. Null for
 * a value that is not a day control can take.
 */
export function localDayStartUtc(day: string, plusDays = 0): string | null {
  const parts = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!parts) return null;
  const start = new Date(
    Number(parts[1]),
    Number(parts[2]) - 1,
    Number(parts[3]) + plusDays,
  );
  const year = start.getUTCFullYear();
  if (Number.isNaN(start.getTime()) || year < 1 || year > 9999) return null;
  return start.toISOString().replace('.000Z', 'Z');
}

/**
 * The one record an address limits the audit log to, or null. Control takes
 * a record ID only as a UUID, and the page names the record by its type, so
 * an ID without a known type, or one that is not a UUID, limits nothing.
 */
export function auditResourceScope(
  type: string | null,
  id: string | null,
): { type: ResourceType; id: string } | null {
  const resourceType = auditResourceFilter(type);
  if (!resourceType || !id || !RESOURCE_ID.test(id)) return null;
  return { type: resourceType, id };
}

/** The audit log address that lists one record's events. */
export function auditHistoryPath(type: ResourceType, id: string): string {
  const query = new URLSearchParams({ resource_type: type, resource_id: id });
  return `/admin/audit?${query.toString()}`;
}

/**
 * The audit log address that lists what one request recorded. Control writes
 * the request that created an operation into the operation and into the
 * audit events of that change, so this finds the change's own record.
 */
export function auditRequestPath(requestId: string): string {
  const query = new URLSearchParams({ request_id: requestId });
  return `/admin/audit?${query.toString()}`;
}

/**
 * The portal page of a record that the audit log names, with the words of its
 * link, or null when the portal has no page for that kind of record or the ID
 * is not a whole ID as control records it. A node, an enrollment and a member
 * each have their own page; an update batch opens on the release and update
 * page. Other records, such as a release, a policy or a device, have no page
 * of their own to open.
 */
export function auditRecordPage(
  type: string,
  id: string | null,
): { path: string; label: TranslationKey } | null {
  if (!id || !RESOURCE_ID.test(id)) return null;
  switch (type) {
    case 'node':
      return { path: `/admin/nodes/${id}`, label: 'admin.updates.openNodePage' };
    case 'enrollment':
      return {
        path: `/admin/enrollments/${id}`,
        label: 'admin.audit.openEnrollmentPage',
      };
    case 'member':
      return { path: `/admin/members/${id}`, label: 'admin.audit.openMemberPage' };
    case 'update_batch':
      return {
        path: `/admin/updates?${new URLSearchParams({ batch_id: id }).toString()}`,
        label: 'admin.nodeDetail.openBatch',
      };
    default:
      return null;
  }
}

/**
 * The page of the node that recorded an audit event itself, or null for any
 * other actor. Control records a node's own reports with the node's ID as the
 * actor, so the log can open that node even when the record is something else,
 * such as one node's part in an update.
 */
export function auditActorPage(
  actor: AuditEvent['actor'],
): { path: string; label: TranslationKey } | null {
  if (actor.type !== 'node') return null;
  const page = auditRecordPage('node', actor.id);
  return page ? { path: page.path, label: 'admin.audit.openActingNodePage' } : null;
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

/**
 * The words for an audit action. An action the portal does not know gives
 * null, and the page then shows only the action as control records it.
 */
export function auditActionLabel(code: string): TranslationKey | null {
  return lookup(ACTION_LABELS, code);
}

/** What one side of a recorded change holds, ready to put into words. */
export type AuditChangeValue =
  | { kind: 'notSet' }
  | { kind: 'hidden' }
  | { kind: 'yes' }
  | { kind: 'no' }
  | { kind: 'text'; text: string };

/** One field of an audit event's changes, before and after. */
export interface AuditChangeLine {
  field: string;
  before: AuditChangeValue;
  after: AuditChangeValue;
  /** Both sides hold the same value, so the line shows it once. */
  same: boolean;
}

// Control writes this in place of a value it must not record.
const REDACTED = '[REDACTED]';

function changeValue(
  side: Record<string, unknown> | null | undefined,
  field: string,
): AuditChangeValue {
  const value = side && Object.hasOwn(side, field) ? side[field] : undefined;
  if (value === null || value === undefined) return { kind: 'notSet' };
  if (value === REDACTED) return { kind: 'hidden' };
  if (value === true) return { kind: 'yes' };
  if (value === false) return { kind: 'no' };
  if (typeof value === 'string') return { kind: 'text', text: value };
  if (typeof value === 'number') return { kind: 'text', text: String(value) };
  return { kind: 'text', text: JSON.stringify(value) };
}

function sameValue(a: AuditChangeValue, b: AuditChangeValue): boolean {
  if (a.kind !== b.kind) return false;
  return a.kind !== 'text' || a.text === (b as { text: string }).text;
}

/**
 * The fields an audit event's changes name, one line each, in the order the
 * record lists them: the fields before the change first, then any field only
 * the after side has. A field missing on one side, or recorded as null,
 * was not set there.
 */
export function auditChangeLines(
  changes: AuditEvent['changes'] | null | undefined,
): AuditChangeLine[] {
  const before = changes?.before ?? null;
  const after = changes?.after ?? null;
  const fields: string[] = [];
  for (const side of [before, after]) {
    for (const field of Object.keys(side ?? {})) {
      if (!fields.includes(field)) fields.push(field);
    }
  }
  return fields.map((field) => {
    const b = changeValue(before, field);
    const a = changeValue(after, field);
    return { field, before: b, after: a, same: sameValue(b, a) };
  });
}
