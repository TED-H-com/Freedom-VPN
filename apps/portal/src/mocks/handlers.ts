/**
 * MSW v2 request handlers for `/auth/*` and `/api/v1/*` backed by
 * `contracts/examples/valid/*.json` (Deliverables 3, 4, 5).
 */

import { http, HttpResponse } from 'msw';
import type {
  AuditEvent,
  BillingPortalSessionRequest,
  CheckoutSessionRequest,
  EnrollmentCreateRequest,
  EnrollmentRecord,
  EntitlementGrant,
  FleetConfigUpdate,
  GrantCreateRequest,
  MemberDetail,
  MemberGroupCreate,
  MemberListResponse,
  MemberPatchRequest,
  NodeDetail,
  NodeIdentityConflict,
  NodeIncarnation,
  NodePatchRequest,
  NodeSummaryItem,
  OperationResource,
  PolicyActivateRequest,
  PolicyRevision,
  PolicyRevisionCreate,
  PublicationRequest,
  ReasonRequest,
  UpdateBatchAccepted,
  UpdateBatchCreateRequest,
  UpdateBatchRetryRequest,
  UpdateJobState,
  UpdateTarget,
} from '../api/types';
import type {
  NodeDetailWithForwardingReasons,
  UpdateTargetWithResult,
} from '../api/view-models';
import { normalizeAndValidateDomain } from '../lib/dns';
import {
  buildMemberSelfForPersona,
  buildMemberUsageForPersona,
  buildPersonaSession,
  CONTRACT_EXAMPLES_USED_BY_MOCKS,
  createInitialMockState,
  MOCK_ADMIN_ID,
  PRIMARY_DEVICE_ID,
  PRIMARY_MEMBER_ID,
  PRIMARY_NODE_ID,
  type MockPersona,
  type MockState,
} from './data';

export type { MockPersona };

let state: MockState = createInitialMockState('admin');
let opCounter = 500;
let auditCounter = 500;

export function resetMockState(persona: MockPersona = 'admin'): void {
  state = createInitialMockState(persona);
  opCounter = 500;
  auditCounter = 500;
}

export function setMockRolledBackCandidateHealth(mode: 'populated' | 'null'): void {
  const target = state.updateBatch.targets.find((t) => t.state === 'rolled_back') as
    | UpdateTargetWithResult
    | undefined;
  if (!target) return;
  const source = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.UpdateResultRolledBack);
  if (mode === 'null') {
    source.candidate_health =
      CONTRACT_EXAMPLES_USED_BY_MOCKS.UpdateResultNullCandidateHealth.candidate_health ??
      null;
  }
  target.previous_release_id = source.previous_release_id;
  target.health = source.health;
  target.candidate_health = source.candidate_health ?? null;
  target.last_result = source;
}

type UpdateErrorCode = NonNullable<
  NonNullable<UpdateTarget['current_job']>['error_code']
>;

// Moves one count of the batch from a target's old state to its new one, so
// every target stays in exactly one count, as control reports them.
function moveBatchCount(from: string, to: string): void {
  const counts = state.updateBatch.counts as unknown as Record<string, number>;
  if ((counts[from] ?? 0) > 0) counts[from] = (counts[from] ?? 0) - 1;
  counts[to] = (counts[to] ?? 0) + 1;
}

// The update job states the contract lists; target_state takes one of them.
const UPDATE_JOB_STATES: ReadonlySet<string> = new Set<UpdateJobState>([
  'queued',
  'waiting_online',
  'downloading',
  'verifying',
  'applying',
  'checking',
  'succeeded',
  'already_current',
  'failed',
  'rolled_back',
  'superseded',
  'superseded_incarnation',
  'cancelled_revoked',
  'cancelled_retired',
]);

// Makes a node's batch target a failed job, as control reports one whose error
// a retry can fix (retryable) or cannot (not retryable).
export function setMockUpdateTargetFailed(
  nodeId: string,
  options: { retryable: boolean; errorCode?: UpdateErrorCode; attempts?: number },
): UpdateTarget {
  const target = state.updateBatch.targets.find((t) => t.node_id === nodeId);
  if (!target) throw new Error(`no update target for node ${nodeId}`);
  moveBatchCount(target.state, 'failed');
  target.state = 'failed';
  target.retryable = options.retryable;
  target.attempts = options.attempts ?? 1;
  if (target.current_job) {
    target.current_job.state = 'failed';
    target.current_job.attempt = target.attempts;
    target.current_job.error_code = options.errorCode ?? 'DEPENDENCY_UNAVAILABLE';
  }
  return structuredClone(target);
}

export function setMockNodeIdentityConflict(
  nodeId: string,
  identityConflict: NodeIdentityConflict | null | undefined,
): void {
  const detail = state.nodes[nodeId];
  if (!detail) return;
  if (identityConflict === undefined) {
    delete detail.identity_conflict;
  } else {
    detail.identity_conflict = identityConflict;
  }
}

export function setMockNodeServingRead(
  nodeId: string,
  servingRead: NodeDetail['serving_read'],
): void {
  const detail = state.nodes[nodeId];
  if (!detail) return;
  if (servingRead === undefined) {
    delete detail.serving_read;
  } else {
    detail.serving_read = servingRead;
  }
}

export function setMockNodeOverride(
  nodeId: string,
  overrides: Partial<NodeDetail>,
): NodeDetail {
  const base =
    state.nodes[nodeId] ??
    structuredClone(createInitialMockState('admin').nodes[PRIMARY_NODE_ID]!);
  const updated = Object.assign(base, overrides, { node_id: nodeId });
  state.nodes[nodeId] = updated;
  return updated;
}

export const FENCED_PENDING_DEVICE_ID = '33333333-e7e8-4bd4-9f2c-a5836dd0d8eb';
export const FRESH_PENDING_DEVICE_ID = '44444444-e7e8-4bd4-9f2c-a5836dd0d8ec';
export const REVOKED_DEVICE_ID = '55555555-e7e8-4bd4-9f2c-a5836dd0d8ed';
export const OVER_LIMIT_DEVICE_ID = '66666666-e7e8-4bd4-9f2c-a5836dd0d8ee';

/** Replaces the primary member's manual access grants. */
// Revoking or retiring a node ends its install in service, as control does;
// the install stays current until a reinstall replaces it.
function retireActiveInstall(nodeId: string, at: string): void {
  for (const install of state.nodeIncarnations[nodeId] ?? []) {
    if (install.state === 'active') {
      install.state = 'retired';
      install.retired_at = at;
      install.retire_reason = 'revocation';
    }
  }
}

// Stores an enrollment the way control would return it, for screens that read
// one in a state the add node flow cannot reach, such as a used code.
export function setMockEnrollment(record: EnrollmentRecord): void {
  state.enrollments[record.enrollment_id] = structuredClone(record);
}

export function setMockNodeIncarnations(nodeId: string, items: NodeIncarnation[]): void {
  state.nodeIncarnations[nodeId] = structuredClone(items);
}

// A new registration has no entitlement plan. Keep the former plan available
// to the administrator as an explicit grant choice.
export function setMockMemberPendingPayment(): string {
  const plan = state.memberDetail.entitlement.plan;
  const definition = state.policyDefinitions.items[0];
  if (!plan || !definition) throw new Error('Missing member plan fixture');
  const revision = {
    ...CONTRACT_EXAMPLES_USED_BY_MOCKS.PolicyRevision,
    ...CONTRACT_EXAMPLES_USED_BY_MOCKS.PolicyRevisionCreatePlan,
    type: 'plan',
    definition_id: plan.plan_id,
    revision_id: plan.plan_revision_id,
  } as PolicyRevision;
  state.policyDefinitions.items.push({
    ...definition,
    type: 'plan',
    definition_id: plan.plan_id,
    code: plan.code,
    active_revision_id: revision.revision_id,
    active_revision: revision,
    latest_revision: revision,
    revisions: [revision],
  });
  const pending = buildMemberSelfForPersona('member_pending_payment');
  state.memberDetail.entitlement = pending.entitlement;
  state.memberDetail.subscription = null;
  state.memberDetail.grants = [];
  const summary = primaryMemberSummary();
  if (summary) summary.entitlement = structuredClone(pending.entitlement);
  return plan.plan_revision_id;
}

export function setMockMemberGrants(grants: EntitlementGrant[]): void {
  state.memberDetail.grants = structuredClone(grants);
}

// The member list's row for the mock member, kept in step with its detail.
function primaryMemberSummary(): MemberListResponse['items'][number] | undefined {
  return state.memberList.items.find((m) => m.member_id === state.memberDetail.member_id);
}

// A suspension recorded the way control records one, for screens that read it.
export function setMockMemberSuspension(suspension: MemberDetail['suspension']): void {
  state.memberDetail.suspension = { ...suspension };
  state.memberDetail.entitlement.admin_suspended = suspension.suspended;
  state.memberDetail.entitlement.state = suspension.suspended ? 'suspended' : 'active';
  const summary = primaryMemberSummary();
  if (summary) {
    summary.entitlement.admin_suspended = suspension.suspended;
    summary.entitlement.state = state.memberDetail.entitlement.state;
  }
}

// A closed account; control refuses its settings, suspension and new grants.
export function setMockMemberClosed(closedAt: string | null): void {
  state.memberDetail.account_status = 'closed';
  state.memberDetail.closed_at = closedAt;
  state.memberDetail.entitlement.state = 'closed';
  const summary = primaryMemberSummary();
  if (summary) {
    summary.account_status = 'closed';
    summary.entitlement.state = 'closed';
  }
}

export function setMockDeviceStatesForRevision12(options?: {
  omitAbsentOnFreshPending?: boolean;
  deviceLimit?: number;
}): void {
  const omitAbsent = options?.omitAbsentOnFreshPending ?? false;
  if (options?.deviceLimit !== undefined) {
    state.memberDetail.entitlement.device_limit = options.deviceLimit;
    state.memberDevices.device_limit = options.deviceLimit;
  }
  const authorizedDevice = {
    device_id: PRIMARY_DEVICE_ID,
    name: 'Phone',
    platform: 'android' as const,
    status: 'authorized' as const,
    authorization_unconfirmed: false,
    authorized_at: '2026-10-20T01:00:00Z',
    revoked_at: null,
    last_seen_at: '2026-10-28T14:00:00Z',
    created_at: '2026-10-20T00:59:00Z',
  };
  const fencedPendingDevice = {
    device_id: FENCED_PENDING_DEVICE_ID,
    name: 'Restored Laptop',
    platform: 'macos' as const,
    status: 'pending' as const,
    authorization_unconfirmed: true,
    authorized_at: '2026-10-21T01:00:00Z',
    revoked_at: null,
    last_seen_at: '2026-10-29T10:00:00Z',
    created_at: '2026-10-21T00:59:00Z',
  };
  const freshPendingDevice = {
    device_id: FRESH_PENDING_DEVICE_ID,
    name: 'Fresh Tablet',
    platform: 'ios' as const,
    status: 'pending' as const,
    ...(omitAbsent ? {} : { authorization_unconfirmed: false }),
    authorized_at: null,
    revoked_at: null,
    last_seen_at: null,
    created_at: '2026-10-30T11:00:00Z',
  };
  const revokedDevice = {
    device_id: REVOKED_DEVICE_ID,
    name: 'Old Workstation',
    platform: 'linux' as const,
    status: 'revoked' as const,
    authorization_unconfirmed: false,
    authorized_at: '2026-10-15T01:00:00Z',
    revoked_at: '2026-10-25T01:00:00Z',
    last_seen_at: '2026-10-24T01:00:00Z',
    created_at: '2026-10-15T00:59:00Z',
  };
  const overLimitDevice = {
    device_id: OVER_LIMIT_DEVICE_ID,
    name: 'Extra Desktop',
    platform: 'windows' as const,
    status: 'pending' as const,
    authorization_unconfirmed: false,
    authorized_at: null,
    revoked_at: null,
    last_seen_at: null,
    created_at: '2026-10-30T12:00:00Z',
  };

  state.memberDevices.items = [
    authorizedDevice,
    fencedPendingDevice,
    freshPendingDevice,
    revokedDevice,
    overLimitDevice,
  ];
  state.memberDevices.authorized_count = 1;

  state.adminDevices = [
    {
      ...authorizedDevice,
      member_display_name: 'TEST member',
      last_peer_connected_at: '2026-10-27T10:12:00Z',
      last_traffic: { node_id: PRIMARY_NODE_ID, interval_end: '2026-10-27T10:15:00Z' },
      member_id: PRIMARY_MEMBER_ID,
      authorization_unconfirmed_since: null,
    },
    {
      ...fencedPendingDevice,
      member_id: PRIMARY_MEMBER_ID,
      authorization_unconfirmed_since: '2026-10-30T08:30:00Z',
    },
    {
      ...freshPendingDevice,
      member_id: PRIMARY_MEMBER_ID,
      authorization_unconfirmed: freshPendingDevice.authorization_unconfirmed ?? false,
      authorization_unconfirmed_since: null,
    },
    {
      ...revokedDevice,
      member_id: PRIMARY_MEMBER_ID,
      authorization_unconfirmed_since: null,
    },
    {
      ...overLimitDevice,
      member_id: PRIMARY_MEMBER_ID,
      authorization_unconfirmed_since: null,
    },
  ];
}

export function setMockNodeLeaseState(
  nodeId: string,
  mode: 'awaiting_member_grants' | 'lease_expired' | 'passed',
): void {
  const detail = state.nodes[nodeId] as NodeDetailWithForwardingReasons | undefined;
  if (!detail) return;
  const observedAt = '2026-10-30T18:00:00Z';
  if (mode === 'awaiting_member_grants') {
    detail.safety_status = 'passed';
    detail.member_forwarding_observed = false;
    detail.forwarding_block_reasons = ['awaiting_member_grants'];
    detail.checks = [
      {
        name: 'internet_only',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'inet fvpn table verified; RFC1918 egress blocked',
      },
      {
        name: 'lease',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'AWAITING_MEMBER_GRANTS',
        detail: 'Serving lease has no member grants yet.',
      },
      {
        name: 'qos',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'AWAITING_MEMBER_GRANTS',
        detail: 'Rate policy could not be applied.',
      },
      {
        name: 'source_binding',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'AWAITING_MEMBER_GRANTS',
        detail: 'No member binding was admitted.',
      },
    ];
    detail.recent_errors = [
      {
        code: 'AWAITING_MEMBER_GRANTS',
        stage: 'lease',
        message: 'Serving lease has no member grants yet.',
        observed_at: observedAt,
      },
    ];
  } else if (mode === 'lease_expired') {
    detail.safety_status = 'expired';
    detail.member_forwarding_observed = false;
    detail.forwarding_block_reasons = ['lease_expired'];
    detail.checks = [
      {
        name: 'internet_only',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'inet fvpn table verified; RFC1918 egress blocked',
      },
      {
        name: 'lease',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'LEASE_EXPIRED',
        detail: 'Serving lease expired at 2026-10-30T17:59:00Z.',
      },
      {
        name: 'qos',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'LEASE_EXPIRED',
        detail: 'Rate policy withdrawn on lease expiry.',
      },
      {
        name: 'source_binding',
        status: 'failed',
        observed_at: observedAt,
        error_code: 'LEASE_EXPIRED',
        detail: 'Member bindings withdrawn fail-closed.',
      },
    ];
    detail.recent_errors = [
      {
        code: 'LEASE_EXPIRED',
        stage: 'lease',
        message: 'Serving lease has expired; member forwarding has stopped.',
        observed_at: observedAt,
      },
    ];
  } else {
    detail.safety_status = 'passed';
    detail.member_forwarding_observed = true;
    delete detail.forwarding_block_reasons;
    detail.checks = [
      {
        name: 'internet_only',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'inet fvpn table verified; RFC1918 egress blocked',
      },
      {
        name: 'lease',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'Serving lease valid with active member grants.',
      },
      {
        name: 'qos',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'HTB + fq_codel applied for admitted members.',
      },
      {
        name: 'source_binding',
        status: 'passed',
        observed_at: observedAt,
        error_code: null,
        detail: 'Admitted member source bindings enforced.',
      },
    ];
    detail.recent_errors = [];
  }
}

export function setMockPersona(persona: MockPersona): void {
  state.persona = persona;
  state.forceSession401 = false;
}

export function getMockPersona(): MockPersona {
  return state.persona;
}

export function triggerMockSessionExpired(): void {
  state.forceSession401 = true;
}

function nextOperationId(): string {
  opCounter += 1;
  const suffix = String(opCounter).padStart(12, '0');
  return `8089f821-cd9b-4c3f-a526-${suffix}`;
}

// Like control, each command request gets its own request ID, which its
// operation and its audit record both carry.
function operationRequestId(operationId: string): string {
  return `c3d1f0a2-5e6b-4a7c-8d9e-${operationId.slice(-12)}`;
}

// Control records an admin's change in the audit log under the record it
// changes, with the operation that carries it out when there is one.
function recordMockAudit(entry: {
  action: string;
  resource: AuditEvent['resource'];
  operationId: string | null;
  // The request that made the change, when it is not the operation's own.
  requestId?: string;
  before: Record<string, unknown> | null;
  after: Record<string, unknown>;
}): void {
  auditCounter += 1;
  const suffix = String(auditCounter).padStart(12, '0');
  const requestId =
    (entry.operationId !== null
      ? state.operations[entry.operationId]?.request_id
      : undefined) ??
    entry.requestId ??
    `a12d4141-4f3e-487b-b638-${suffix}`;
  state.auditEvents.unshift({
    audit_event_id: `e65aa0a1-1ddb-4445-b7d9-${suffix}`,
    occurred_at: new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
    actor: { type: 'admin', id: MOCK_ADMIN_ID },
    action: entry.action,
    resource: entry.resource,
    request_id: requestId,
    operation_id: entry.operationId,
    result: 'succeeded',
    changes: { before: entry.before, after: entry.after },
  });
}

function makeErrorResponse(
  status: number,
  code: string,
  message: string,
  retryable = false,
  details: Record<string, unknown> = {},
  extraHeaders: Record<string, string> = {},
) {
  const baseEnvelope = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.ErrorEnvelope);
  return HttpResponse.json(
    {
      error: {
        ...baseEnvelope.error,
        code,
        message,
        retryable,
        details,
      },
    },
    { status, headers: extraHeaders },
  );
}

function checkSessionGuard(
  request: Request,
  requireAdmin: boolean,
): ReturnType<typeof makeErrorResponse> | null {
  if (state.forceSession401) {
    return makeErrorResponse(401, 'SESSION_EXPIRED', 'Session has expired.');
  }
  const session = buildPersonaSession(state.persona);
  if (!session.authenticated) {
    return makeErrorResponse(401, 'UNAUTHENTICATED', 'Authentication required.');
  }
  if (requireAdmin) {
    if (session.role !== 'admin') {
      return makeErrorResponse(
        403,
        'FORBIDDEN',
        'Member role is not permitted to access /api/v1/admin/* endpoints.',
      );
    }
    if (!session.mfa_verified) {
      return makeErrorResponse(
        403,
        'MFA_REQUIRED',
        'Administrator MFA verification is required.',
      );
    }
  }
  const method = request.method.toUpperCase();
  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)) {
    const idemKey = request.headers.get('Idempotency-Key');
    if (!idemKey || idemKey.trim().length === 0) {
      return makeErrorResponse(
        422,
        'VALIDATION_ERROR',
        'Missing required Idempotency-Key header on mutating request.',
      );
    }
  }
  return null;
}

function createTrackedOperation(
  kind: OperationResource['kind'],
  resourceType: OperationResource['resource']['type'],
  resourceId: string,
  steps: OperationResource['steps'],
  desiredGen = '129',
  observedGen: string | null = '128',
  resourceVersion: string | null = '43',
): OperationResource {
  const op = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation);
  const opId = nextOperationId();
  op.operation_id = opId;
  op.request_id = operationRequestId(opId);
  op.kind = kind;
  op.status = 'running';
  op.resource = {
    type: resourceType,
    id: resourceId,
  };
  op.resource_version = resourceVersion;
  op.desired_generation = desiredGen;
  op.observed_generation = observedGen;
  op.steps = steps;
  op.error = null;
  op.completed_at = null;
  state.operations[opId] = op;
  state.operationPolls[opId] = 0;
  return op;
}

function advanceAndGetOperation(operationId: string): OperationResource | null {
  const op = state.operations[operationId];
  if (!op) return null;

  const polls = (state.operationPolls[operationId] ?? 0) + 1;
  state.operationPolls[operationId] = polls;

  if (polls >= 1 && (op.status === 'pending' || op.status === 'running')) {
    const hasFailedStep = op.steps.some((s) => s.status === 'failed');
    if (hasFailedStep) {
      op.status = 'partially_succeeded';
    } else {
      op.status = 'succeeded';
      op.observed_generation = op.desired_generation;
      op.steps = op.steps.map((s) => ({
        ...s,
        status: 'succeeded',
        observed_at: '2026-10-28T15:05:10Z',
      }));
    }
    op.updated_at = '2026-10-28T15:05:10Z';
    op.completed_at = '2026-10-28T15:05:10Z';
    // A settings change succeeds when the node reports the new generation
    // applied, so the node shows it applied too.
    const node = op.kind === 'node.update' ? state.nodes[op.resource.id] : undefined;
    if (node && op.status === 'succeeded' && op.desired_generation) {
      node.config_generation.applied = op.desired_generation;
    }
  }
  return op;
}

function toNodeSummary(detail: (typeof state.nodes)[string]): NodeSummaryItem {
  return {
    node_id: detail.node_id,
    exit_id: detail.exit_id,
    name: detail.name,
    region: detail.region,
    member_group_ids: detail.member_group_ids,
    lifecycle_state: detail.lifecycle_state,
    provisioning_state: detail.provisioning_state,
    publication_intent: detail.publication_intent,
    publication_observed: detail.publication_observed,
    control_status: detail.control_status,
    data_health: detail.data_health,
    safety_status: detail.safety_status,
    member_forwarding_observed: detail.member_forwarding_observed,
    config_generation: detail.config_generation,
    releases: detail.releases,
    update: detail.update,
    last_seen_at: detail.last_seen_at,
    resource_version: detail.resource_version,
    created_at: detail.created_at,
  };
}

export const handlers = [
  // --- Browser Auth Session Routes (outside /api/v1) ---
  http.get('/auth/session', () => {
    if (state.forceSession401) {
      return makeErrorResponse(401, 'SESSION_EXPIRED', 'Session expired.');
    }
    const session = buildPersonaSession(state.persona);
    return HttpResponse.json(session, {
      status: 200,
      headers: {
        'Cache-Control': 'no-store',
      },
    });
  }),

  http.post('/auth/logout', () => {
    state.persona = 'anonymous';
    state.forceSession401 = false;
    return new HttpResponse(null, {
      status: 204,
      headers: {
        'Cache-Control': 'no-store',
      },
    });
  }),

  // --- Admin Groups (D-057) ---
  http.get('/api/v1/admin/groups', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    return HttpResponse.json({
      items: state.groups,
      next_cursor: null,
    });
  }),

  http.post('/api/v1/admin/groups', async ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const body = (await request.json()) as MemberGroupCreate;
    const code = (body.code ?? '').trim();
    const name = (body.name ?? '').trim();

    const codeValid = /^[a-z0-9][a-z0-9-]{1,63}$/.test(code);
    if (!codeValid) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Request validation failed.',
        false,
        {
          fields: [{ field: '/code', reason: 'invalid' }],
        },
      );
    }
    if (!name || name.length > 120) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Request validation failed.',
        false,
        {
          fields: [{ field: '/name', reason: 'invalid' }],
        },
      );
    }

    const dup = state.groups.find((g) => g.code === code || g.name === name);
    if (dup) {
      return makeErrorResponse(
        409,
        'STATE_CONFLICT',
        'Group code or name already exists.',
      );
    }

    const created = {
      group_id: `83575bae-2d23-45c0-ae11-${String(state.groups.length + 10).padStart(12, '0')}`,
      code,
      name,
      exit_count: 0,
    };
    state.groups.push(created);
    return HttpResponse.json(created, { status: 201 });
  }),

  // --- Admin Nodes ---
  http.get('/api/v1/admin/nodes', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const url = new URL(request.url);
    const pubFilter = url.searchParams.get('publication_intent');
    const controlFilter = url.searchParams.get('control_status');
    const lifecycleFilter = url.searchParams.get('lifecycle_state');
    const regionFilter = url.searchParams.get('region');

    let items = Object.values(state.nodes).map(toNodeSummary);
    if (pubFilter) {
      items = items.filter((n) => n.publication_intent === pubFilter);
    }
    if (controlFilter) {
      items = items.filter((n) => n.control_status === controlFilter);
    }
    if (lifecycleFilter) {
      items = items.filter((n) => n.lifecycle_state === lifecycleFilter);
    }
    // As control does: a region matches the node's region exactly.
    if (regionFilter) {
      items = items.filter((n) => n.region === regionFilter);
    }

    return HttpResponse.json({
      items,
      next_cursor: null,
    });
  }),

  http.get('/api/v1/admin/nodes/:nodeId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    const node = state.nodes[nodeId];
    if (!node) {
      return makeErrorResponse(404, 'NOT_FOUND', `Node ${nodeId} not found.`);
    }

    return HttpResponse.json(node, {
      headers: {
        ETag: `"${node.resource_version}"`,
      },
    });
  }),

  http.get('/api/v1/admin/nodes/:nodeId/incarnations', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    if (!state.nodes[nodeId]) {
      return makeErrorResponse(404, 'RESOURCE_NOT_FOUND', `Node ${nodeId} not found.`);
    }
    // Control pages a node's installs newest first; the mock's cursor is the
    // last install ID of the page before.
    const url = new URL(request.url);
    const cursorParam = url.searchParams.get('cursor');
    const limitParam = Number(url.searchParams.get('limit') ?? '50');
    if (!Number.isInteger(limitParam) || limitParam < 1 || limitParam > 100) {
      return makeErrorResponse(400, 'VALIDATION_FAILED', 'limit must be 1..100', false, {
        field: 'limit',
      });
    }
    const items = state.nodeIncarnations[nodeId] ?? [];
    let startIdx = 0;
    if (cursorParam) {
      const idx = items.findIndex((i) => i.incarnation_id === cursorParam);
      if (idx >= 0) {
        startIdx = idx + 1;
      }
    }
    const pageItems = items.slice(startIdx, startIdx + limitParam);
    const hasMore = startIdx + limitParam < items.length;
    return HttpResponse.json({
      items: pageItems,
      next_cursor:
        hasMore && pageItems.length > 0
          ? (pageItems[pageItems.length - 1]?.incarnation_id ?? null)
          : null,
    });
  }),

  http.patch('/api/v1/admin/nodes/:nodeId', async ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    const node = state.nodes[nodeId];
    if (!node) {
      return makeErrorResponse(404, 'NOT_FOUND', `Node ${nodeId} not found.`);
    }

    const currentEtag = `"${node.resource_version}"`;
    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required when updating node configuration.',
      );
    }
    if (ifMatch !== currentEtag) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Node configuration was modified by another process.',
        false,
        {
          current_resource_version: node.resource_version,
        },
      );
    }

    const body = (await request.json()) as NodePatchRequest;
    if (body.capacity && (body.capacity.up_bps <= 0 || body.capacity.down_bps <= 0)) {
      return makeErrorResponse(
        422,
        'VALIDATION_ERROR',
        'Capacity bps values must be positive integers.',
      );
    }

    if (body.name !== undefined) node.name = body.name;
    if (body.region !== undefined) node.region = body.region;
    if (body.member_group_ids !== undefined) {
      node.member_group_ids = body.member_group_ids;
      node.group_ids = [...body.member_group_ids];
    }
    if (body.clear_capacity) {
      node.capacity = null;
    } else if (body.capacity !== undefined) {
      node.capacity = body.capacity;
    }
    if (body.notes !== undefined) {
      node.notes = body.notes;
    }

    const nextVer = String(BigInt(node.resource_version) + 1n);
    node.resource_version = nextVer;

    // As control does: groups and capacity change the node's policy, so they
    // get a new generation and an operation that ends when the node applies
    // it; a name, region or notes change is stored at once.
    const policyAffected =
      body.member_group_ids !== undefined ||
      body.capacity !== undefined ||
      body.clear_capacity === true;
    if (!policyAffected) {
      return HttpResponse.json(node, {
        status: 200,
        headers: {
          ETag: `"${nextVer}"`,
        },
      });
    }

    const nextGen = String(BigInt(node.config_generation.desired) + 1n);
    node.config_generation.desired = nextGen;
    const op = createTrackedOperation(
      'node.update',
      'node',
      nodeId,
      [
        {
          name: 'agent_policy',
          status: 'pending',
          required: true,
          observed_at: null,
          error_code: null,
          message: null,
        },
      ],
      nextGen,
      node.config_generation.applied,
      nextVer,
    );
    return HttpResponse.json(op, {
      status: 202,
      headers: { Location: `/api/v1/admin/operations/${op.operation_id}` },
    });
  }),

  http.delete('/api/v1/admin/nodes/:nodeId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    const node = state.nodes[nodeId];
    if (!node) {
      return makeErrorResponse(404, 'NOT_FOUND', `Node ${nodeId} not found.`);
    }
    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required when retiring a node.',
      );
    }
    if (ifMatch !== `"${node.resource_version}"`) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Node version conflict.',
        false,
        { current_resource_version: node.resource_version },
      );
    }

    node.lifecycle_state = 'retired';
    node.publication_intent = 'disabled';
    node.publication_observed = 'withdrawn';
    node.member_forwarding_observed = false;
    node.retired_at = '2026-10-28T15:05:00Z';
    retireActiveInstall(nodeId, node.retired_at);
    const nextVer = String(BigInt(node.resource_version) + 1n);
    node.resource_version = nextVer;

    const op = createTrackedOperation(
      'node.retire',
      'node',
      nodeId,
      [
        {
          name: 'netbird_route_readback',
          status: 'succeeded',
          required: true,
          observed_at: '2026-10-28T15:05:01Z',
          error_code: null,
          message: null,
        },
      ],
      node.config_generation.desired,
      node.config_generation.applied ?? '0',
      nextVer,
    );
    return HttpResponse.json(op, {
      status: 202,
      headers: { ETag: `"${nextVer}"` },
    });
  }),

  http.put('/api/v1/admin/nodes/:nodeId/publication', async ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    const node = state.nodes[nodeId];
    if (!node) {
      return makeErrorResponse(404, 'NOT_FOUND', `Node ${nodeId} not found.`);
    }

    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required when changing node publication intent.',
      );
    }
    if (ifMatch !== `"${node.resource_version}"`) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Node version conflict.',
        false,
        { current_resource_version: node.resource_version },
      );
    }

    const body = (await request.json()) as PublicationRequest;
    const reason = typeof body.reason === 'string' ? body.reason.trim() : '';
    if (reason.length < 1 || reason.length > 500) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'reason must be 1..500 characters',
        false,
        { field: 'reason' },
      );
    }
    if (body.group_ids !== undefined) {
      const knownIds = new Set(state.groups.map((g) => g.group_id));
      for (const gid of body.group_ids) {
        if (!knownIds.has(gid)) {
          return makeErrorResponse(
            422,
            'VALIDATION_FAILED',
            `Unknown group_id: ${gid}`,
            false,
            {
              fields: [{ field: '/group_ids', reason: 'unknown_group' }],
            },
          );
        }
      }
      node.group_ids = [...body.group_ids];
      node.member_group_ids = [...body.group_ids];
      for (const grp of state.groups) {
        grp.exit_count = Object.values(state.nodes).filter((n) =>
          (n.group_ids ?? n.member_group_ids ?? []).includes(grp.group_id),
        ).length;
      }
    }
    const nextGen = String(BigInt(node.config_generation.desired) + 1n);
    const nextVer = String(BigInt(node.resource_version) + 1n);
    node.publication_intent = body.publication_intent;
    node.config_generation.desired = nextGen;
    node.resource_version = nextVer;

    if (body.publication_intent === 'published') {
      node.publication_observed = 'applying';
      const op = createTrackedOperation(
        'node.publish',
        'node',
        nodeId,
        [
          {
            name: 'agent_policy',
            status: 'succeeded',
            required: true,
            observed_at: '2026-10-28T15:05:01Z',
            error_code: null,
            message: null,
          },
          {
            name: 'netbird_route_readback',
            status: 'running',
            required: true,
            observed_at: null,
            error_code: null,
            message: null,
          },
          {
            name: 'data_path_probe',
            status: 'pending',
            required: true,
            observed_at: null,
            error_code: null,
            message: null,
          },
        ],
        nextGen,
        node.config_generation.applied ?? '0',
        nextVer,
      );
      return HttpResponse.json(op, {
        status: 202,
        headers: { ETag: `"${nextVer}"` },
      });
    }

    node.publication_observed = 'withdrawn';
    node.member_forwarding_observed = false;
    const isOffline = node.control_status === 'offline';
    const op = createTrackedOperation(
      'node.unpublish',
      'node',
      nodeId,
      [
        {
          name: 'netbird_route_readback',
          status: 'succeeded',
          required: true,
          observed_at: '2026-10-28T15:05:01Z',
          error_code: null,
          message: null,
        },
        {
          name: 'node_allowset_withdraw',
          status: isOffline ? 'failed' : 'running',
          required: true,
          observed_at: isOffline ? '2026-10-28T15:05:02Z' : null,
          error_code: isOffline ? 'DEPENDENCY_UNAVAILABLE' : null,
          message: isOffline ? '中央已撤銷路由；設備撤權尚未確認／受租約限制' : null,
        },
      ],
      nextGen,
      node.config_generation.applied ?? '0',
      nextVer,
    );
    return HttpResponse.json(op, {
      status: 202,
      headers: { ETag: `"${nextVer}"` },
    });
  }),

  http.post('/api/v1/admin/nodes/:nodeId/revoke', async ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const nodeId = String(params.nodeId);
    const node = state.nodes[nodeId];
    if (!node) {
      return makeErrorResponse(404, 'NOT_FOUND', `Node ${nodeId} not found.`);
    }

    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required when revoking node identity.',
      );
    }
    if (ifMatch !== `"${node.resource_version}"`) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Node version conflict.',
        false,
        { current_resource_version: node.resource_version },
      );
    }

    const body = (await request.json()) as ReasonRequest;
    const reason = typeof body.reason === 'string' ? body.reason.trim() : '';
    if (reason.length < 1 || reason.length > 500) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'reason must be 1..500 characters',
        false,
        { field: 'reason' },
      );
    }
    const nextGen = String(BigInt(node.config_generation.desired) + 1n);
    const nextVer = String(BigInt(node.resource_version) + 1n);
    node.lifecycle_state = 'revoked';
    node.publication_intent = 'disabled';
    node.publication_observed = 'withdrawn';
    node.member_forwarding_observed = false;
    retireActiveInstall(nodeId, new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'));
    node.config_generation.desired = nextGen;
    node.resource_version = nextVer;
    // Control keeps the reason in the audit log only; the node's notes stay as they are.

    const op = createTrackedOperation(
      'node.revoke',
      'node',
      nodeId,
      [
        {
          name: 'cert_and_peer_revoke',
          status: 'succeeded',
          required: true,
          observed_at: '2026-10-28T15:05:01Z',
          error_code: null,
          message: null,
        },
        {
          name: 'netbird_route_readback',
          status: 'succeeded',
          required: true,
          observed_at: '2026-10-28T15:05:02Z',
          error_code: null,
          message: null,
        },
      ],
      nextGen,
      node.config_generation.applied ?? '0',
      nextVer,
    );
    return HttpResponse.json(op, {
      status: 202,
      headers: { ETag: `"${nextVer}"` },
    });
  }),

  // --- Admin Enrollments (§14.5, §18.2) ---
  http.post('/api/v1/admin/enrollments', async ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const idemKey = request.headers.get('Idempotency-Key') ?? '';
    const existing = state.idempotencyRecords[`enrollment:${idemKey}`];
    if (existing) {
      const replay = structuredClone(
        CONTRACT_EXAMPLES_USED_BY_MOCKS.EnrollmentCreatedReplay,
      );
      return HttpResponse.json(replay, {
        status: 201,
        headers: { 'Cache-Control': 'no-store' },
      });
    }

    const body = (await request.json()) as EnrollmentCreateRequest;
    if (body.node_id !== undefined) {
      // A reinstall reserves an existing node (§6.1, AT07). Control refuses an
      // unknown node, a retired node and a node with an install still trusted.
      // The mock keeps every node's example install list, so it counts only a
      // node that is not revoked as still holding a trusted install.
      const node = state.nodes[body.node_id];
      if (!node) {
        return makeErrorResponse(404, 'RESOURCE_NOT_FOUND', 'Node not found.');
      }
      if (node.lifecycle_state === 'retired') {
        return makeErrorResponse(409, 'NODE_RETIRED', 'Node is retired.');
      }
      const installTrusted =
        node.lifecycle_state !== 'revoked' &&
        (state.nodeIncarnations[body.node_id] ?? []).some(
          (install) => install.state === 'active',
        );
      if (installTrusted) {
        return makeErrorResponse(
          409,
          'NODE_INCARNATION_ACTIVE',
          'Revoke the current incarnation before reinstalling.',
        );
      }
    }
    const created = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.EnrollmentCreated);
    created.enrollment.delivery = body.delivery;
    if (body.node_id !== undefined) {
      // Control stores only what the request names on the enrollment and leaves
      // the node's own name, region and groups as they are.
      created.enrollment.node_id = body.node_id;
      created.enrollment.name = body.name ?? null;
      created.enrollment.region = body.region ?? null;
      created.enrollment.member_group_ids = body.member_group_ids ?? [];
      created.enrollment.notes = body.notes ?? null;
    }
    if (body.name !== undefined) {
      created.enrollment.name = body.name;
    }
    if (body.region !== undefined) {
      created.enrollment.region = body.region;
    }
    if (body.member_group_ids !== undefined) {
      created.enrollment.member_group_ids = body.member_group_ids;
    }
    if (body.notes !== undefined) {
      created.enrollment.notes = body.notes;
    }

    // Store record without secret for subsequent GETs
    const storedRecord = structuredClone(created.enrollment);
    state.enrollments[storedRecord.enrollment_id] = storedRecord;
    state.idempotencyRecords[`enrollment:${idemKey}`] = {
      status: 201,
      body: created,
    };

    return HttpResponse.json(created, {
      status: 201,
      headers: {
        'Cache-Control': 'no-store',
      },
    });
  }),

  http.get('/api/v1/admin/enrollments/:enrollmentId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const enrollmentId = String(params.enrollmentId);
    const record = state.enrollments[enrollmentId];
    if (!record) {
      return makeErrorResponse(404, 'NOT_FOUND', `Enrollment ${enrollmentId} not found.`);
    }
    return HttpResponse.json(record, {
      headers: {
        'Cache-Control': 'no-store',
      },
    });
  }),

  http.post(
    '/api/v1/admin/enrollments/:enrollmentId/revoke',
    async ({ request, params }) => {
      const guard = checkSessionGuard(request, true);
      if (guard) return guard;

      const enrollmentId = String(params.enrollmentId);
      const record = state.enrollments[enrollmentId];
      if (!record) {
        return makeErrorResponse(
          404,
          'NOT_FOUND',
          `Enrollment ${enrollmentId} not found.`,
        );
      }
      // Control takes the operator's reason for the audit log and revokes only
      // an enrollment nobody has used yet. Revoking one already revoked
      // returns it unchanged.
      const body = (await request.json()) as { reason?: unknown };
      const reason = typeof body.reason === 'string' ? body.reason.trim() : '';
      if (reason.length < 1 || reason.length > 500) {
        return makeErrorResponse(
          422,
          'VALIDATION_FAILED',
          'reason must be 1..500 characters',
          false,
          { field: 'reason' },
        );
      }
      if (record.state === 'revoked') {
        return HttpResponse.json(record);
      }
      if (record.state !== 'pending') {
        return makeErrorResponse(
          409,
          'STATE_CONFLICT',
          'Only an unused enrollment can be revoked; revoke the node after consumption.',
        );
      }
      record.state = 'revoked';
      record.revoked_at = new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
      return HttpResponse.json(record);
    },
  ),

  // --- Admin Releases & Fleet Updates (§13.12) ---
  http.get('/api/v1/admin/releases', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;
    return HttpResponse.json(state.releaseList);
  }),

  http.post('/api/v1/admin/update-batches', async ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const body = (await request.json()) as UpdateBatchCreateRequest;
    // Control checks for a replay before testing the current generation (§14.5).
    const recordKey = `update-batch:${request.headers.get('Idempotency-Key')}`;
    const payload = JSON.stringify([
      body.release_id,
      body.scope,
      body.expected_generation,
      body.set_fleet_default,
      body.reason,
    ]);
    const previous = state.idempotencyRecords[recordKey]?.body as
      | { payload: string; accepted: UpdateBatchAccepted }
      | undefined;
    if (previous) {
      if (previous.payload !== payload) {
        return makeErrorResponse(409, 'IDEMPOTENCY_CONFLICT', 'Request payload changed.');
      }
      return HttpResponse.json(previous.accepted, { status: 202 });
    }
    const createReason = typeof body.reason === 'string' ? body.reason.trim() : '';
    if (createReason.length < 1 || createReason.length > 500) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'reason must be 1..500 characters',
        false,
        { field: 'reason' },
      );
    }
    const rel = state.releaseList.items.find((r) => r.release_id === body.release_id);
    if (!rel) {
      return makeErrorResponse(404, 'NOT_FOUND', `Release ${body.release_id} not found.`);
    }
    if (rel.support_state === 'revoked') {
      return makeErrorResponse(
        409,
        'RELEASE_REVOKED',
        'Cannot deploy a revoked release.',
      );
    }
    if (rel.support_state !== 'approved') {
      return makeErrorResponse(
        422,
        'RELEASE_NOT_APPROVED',
        'Only an approved release can be rolled out.',
      );
    }
    // Like control, an update starts only from the current fleet generation
    // and moves it on by one.
    if (body.expected_generation !== state.releaseList.fleet.generation) {
      return makeErrorResponse(409, 'STATE_CONFLICT', 'Fleet generation changed');
    }
    state.releaseList.fleet.generation = String(
      BigInt(state.releaseList.fleet.generation) + 1n,
    );

    state.releaseList.fleet.fleet_default_release_id = rel.release_id;
    state.updateBatch.release_id = rel.release_id;
    state.updateBatch.reason = body.reason;
    state.updateBatch.requires_service_restart =
      rel.compatibility.requires_service_restart;
    state.updateBatch.state = 'running';

    const accepted: UpdateBatchAccepted = {
      ...structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.UpdateBatchAccepted),
      batch_id: state.updateBatch.batch_id,
      release_id: rel.release_id,
      target_count: state.updateBatch.target_count,
      fleet_default_release_id: rel.release_id,
      fleet_generation: state.releaseList.fleet.generation,
    };
    state.idempotencyRecords[recordKey] = { status: 202, body: { payload, accepted } };

    return HttpResponse.json(accepted, { status: 202 });
  }),

  http.get('/api/v1/admin/update-batches/:batchId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const batchId = String(params.batchId);
    if (batchId !== state.updateBatch.batch_id) {
      return makeErrorResponse(404, 'NOT_FOUND', `Update batch ${batchId} not found.`);
    }
    // Like control, target_state returns only the targets in exactly that
    // state, and the counts still describe the whole batch.
    const targetState = new URL(request.url).searchParams.get('target_state');
    if (targetState !== null) {
      if (!UPDATE_JOB_STATES.has(targetState)) {
        return makeErrorResponse(
          422,
          'VALIDATION_FAILED',
          'Request does not match the API schema.',
        );
      }
      return HttpResponse.json({
        ...state.updateBatch,
        targets: state.updateBatch.targets.filter((t) => t.state === targetState),
        next_cursor: null,
      });
    }
    return HttpResponse.json(state.updateBatch);
  }),

  http.post(
    '/api/v1/admin/update-batches/:batchId/retry',
    async ({ request, params }) => {
      const guard = checkSessionGuard(request, true);
      if (guard) return guard;

      const batchId = String(params.batchId);
      if (batchId !== state.updateBatch.batch_id) {
        return makeErrorResponse(404, 'NOT_FOUND', `Update batch ${batchId} not found.`);
      }
      const retryBody = (await request.json()) as UpdateBatchRetryRequest;
      const retryReason =
        typeof retryBody.reason === 'string' ? retryBody.reason.trim() : '';
      if (retryReason.length < 1 || retryReason.length > 500) {
        return makeErrorResponse(
          422,
          'VALIDATION_FAILED',
          'reason must be 1..500 characters',
          false,
          { field: 'reason' },
        );
      }

      // As control: every named target must be in the batch and retryable;
      // with none named, every retryable target is retried, and a batch with
      // none is refused.
      const targetIds = retryBody.target_ids;
      if (targetIds !== undefined) {
        if (!Array.isArray(targetIds) || targetIds.length < 1) {
          return makeErrorResponse(
            422,
            'VALIDATION_FAILED',
            'target_ids must name at least one target',
            false,
            { field: 'target_ids' },
          );
        }
        for (const id of targetIds) {
          if (!state.updateBatch.targets.some((t) => t.target_id === id)) {
            return makeErrorResponse(
              404,
              'RESOURCE_NOT_FOUND',
              'Retry target is outside this batch',
            );
          }
        }
        if (
          state.updateBatch.targets.some(
            (t) => targetIds.includes(t.target_id) && !t.retryable,
          )
        ) {
          return makeErrorResponse(
            409,
            'STATE_CONFLICT',
            'Selected target is not retryable or has newer work',
          );
        }
      }
      const chosen = state.updateBatch.targets.filter(
        (t) =>
          t.retryable && (targetIds === undefined || targetIds.includes(t.target_id)),
      );
      if (chosen.length === 0) {
        return makeErrorResponse(
          409,
          'STATE_CONFLICT',
          'No retryable current failed targets',
        );
      }

      // Each retried target gets a new attempt, queued until its node takes it.
      for (const target of chosen) {
        moveBatchCount(target.state, 'queued');
        target.state = 'queued';
        target.retryable = false;
        target.attempts += 1;
        if (target.current_job) {
          target.current_job.state = 'queued';
          target.current_job.attempt = target.attempts;
          target.current_job.error_code = null;
          target.current_job.stage = null;
          target.current_job.started_at = null;
          target.current_job.finished_at = null;
        }
      }

      const op = createTrackedOperation('update_batch.retry', 'update_batch', batchId, [
        {
          name: 'agent_policy',
          status: 'running',
          required: true,
          observed_at: null,
          error_code: null,
          message: null,
        },
      ]);
      return HttpResponse.json(op, { status: 202 });
    },
  ),

  // --- Admin Members & Entitlements (§9.2, §14.2) ---
  http.get('/api/v1/admin/members', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const url = new URL(request.url);
    const stateFilter = url.searchParams.get('entitlement_state');
    let items = state.memberList.items;
    if (stateFilter) {
      items = items.filter((m) => m.entitlement.state === stateFilter);
    }
    return HttpResponse.json({
      items,
      next_cursor: null,
    });
  }),

  http.get('/api/v1/admin/members/:memberId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const memberId = String(params.memberId);
    if (memberId !== state.memberDetail.member_id) {
      return makeErrorResponse(404, 'NOT_FOUND', `Member ${memberId} not found.`);
    }
    return HttpResponse.json(state.memberDetail, {
      headers: {
        ETag: `"${state.memberDetail.resource_version}"`,
      },
    });
  }),

  http.patch('/api/v1/admin/members/:memberId', async ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const memberId = String(params.memberId);
    if (memberId !== state.memberDetail.member_id) {
      return makeErrorResponse(404, 'NOT_FOUND', `Member ${memberId} not found.`);
    }

    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required when updating member state.',
      );
    }
    if (ifMatch !== `"${state.memberDetail.resource_version}"`) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Member resource version conflict.',
        false,
        { current_resource_version: state.memberDetail.resource_version },
      );
    }
    // Like control, a closed account takes no settings or suspension change.
    if (state.memberDetail.account_status === 'closed') {
      return makeErrorResponse(
        409,
        'STATE_CONFLICT',
        'Resource state conflicts with this request.',
      );
    }

    const body = (await request.json()) as MemberPatchRequest;
    // Like control, an unknown group refuses the whole patch.
    const unknownGroup = (body.member_group_ids ?? []).some(
      (id) => !state.groups.some((g) => g.group_id === id),
    );
    if (unknownGroup) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Request validation failed.',
        false,
        {
          fields: [{ field: '/member_group_ids', reason: 'invalid' }],
        },
      );
    }
    const nextVer = String(BigInt(state.memberDetail.resource_version) + 1n);
    state.memberDetail.resource_version = nextVer;
    if (body.display_name !== undefined) {
      state.memberDetail.display_name = body.display_name;
    }
    if (body.notes !== undefined) {
      state.memberDetail.notes = body.notes;
    }
    if (body.member_group_ids !== undefined) {
      state.memberDetail.member_group_ids = [...body.member_group_ids];
    }
    const summary = state.memberList.items.find((m) => m.member_id === memberId);
    if (summary) {
      summary.resource_version = nextVer;
      if (body.display_name !== undefined) {
        summary.display_name = body.display_name;
      }
    }

    // Only a suspension or group change recomputes the entitlement and
    // answers with an operation; a name or notes change answers 200.
    if (body.admin_suspended === undefined && body.member_group_ids === undefined) {
      return HttpResponse.json(state.memberDetail, {
        headers: { ETag: `"${nextVer}"` },
      });
    }
    const nextRev = String(BigInt(state.memberDetail.entitlement.revision) + 1n);
    state.memberDetail.entitlement.revision = nextRev;

    const suspended = body.admin_suspended ?? state.memberDetail.suspension.suspended;
    const reason = body.suspension_reason ?? state.memberDetail.suspension.reason;
    state.memberDetail.entitlement.admin_suspended = suspended;
    state.memberDetail.entitlement.state = suspended ? 'suspended' : 'active';
    state.memberDetail.suspension = {
      suspended,
      reason: suspended ? reason : null,
      suspended_at: suspended ? '2026-10-28T15:05:00Z' : null,
      suspended_by: suspended ? '6a7d5389-5347-41a4-9cd7-768e07072254' : null,
    };

    if (summary) {
      summary.entitlement.admin_suspended = suspended;
      summary.entitlement.state = state.memberDetail.entitlement.state;
    }

    let kind: 'member.update' | 'member.suspend' | 'member.unsuspend' = 'member.update';
    if (body.admin_suspended !== undefined) {
      kind = body.admin_suspended ? 'member.suspend' : 'member.unsuspend';
    }
    const op = createTrackedOperation(
      kind,
      'member',
      memberId,
      [
        {
          name: 'policy_outbox_sync',
          status: 'running',
          required: true,
          observed_at: null,
          error_code: null,
          message: null,
        },
      ],
      nextRev,
      String(BigInt(nextRev) - 1n),
      nextVer,
    );
    return HttpResponse.json(op, {
      status: 202,
      headers: { ETag: `"${nextVer}"` },
    });
  }),

  http.post('/api/v1/admin/members/:memberId/grants', async ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const memberId = String(params.memberId);
    const body = (await request.json()) as GrantCreateRequest;
    const recordKey = `grant:${memberId}:${request.headers.get('Idempotency-Key')}`;
    const saved = state.idempotencyRecords[recordKey]?.body as
      | { request: string; operation: OperationResource }
      | undefined;
    const payload = JSON.stringify(body, Object.keys(body).sort());
    if (saved) {
      if (saved.request !== payload) {
        return makeErrorResponse(409, 'IDEMPOTENCY_CONFLICT', 'Grant request changed.');
      }
      return HttpResponse.json(saved.operation, { status: 202 });
    }
    if (
      !body.valid_until ||
      !body.valid_until.endsWith('Z') ||
      Number.isNaN(Date.parse(body.valid_until)) ||
      !body.reason?.trim()
    ) {
      return makeErrorResponse(
        422,
        'GRANT_INVALID_WINDOW',
        'Grant requires a finite UTC RFC 3339 valid_until timestamp and a non-empty reason.',
      );
    }
    // Like control, a closed account takes no new grant.
    if (state.memberDetail.account_status === 'closed') {
      return makeErrorResponse(
        409,
        'STATE_CONFLICT',
        'Resource state conflicts with this request.',
      );
    }

    const entitlement = state.memberDetail.entitlement;
    const planId = body.plan_revision_id ?? entitlement.plan?.plan_revision_id;
    if (!planId) {
      return makeErrorResponse(422, 'VALIDATION_FAILED', 'A plan revision is required.');
    }
    if (planId !== entitlement.plan?.plan_revision_id) {
      const def = state.policyDefinitions.items.find(
        (d) => d.type === 'plan' && d.revisions.some((r) => r.revision_id === planId),
      );
      const revision = [def?.active_revision, def?.latest_revision].find(
        (r) => r?.revision_id === planId,
      );
      if (!def || revision?.type !== 'plan') {
        return makeErrorResponse(404, 'RESOURCE_NOT_FOUND', 'Unknown plan revision.');
      }
      entitlement.plan = {
        plan_id: def.definition_id,
        plan_revision_id: planId,
        code: def.code,
        display_name: revision.payload.display_name,
      };
      entitlement.device_limit = revision.payload.device_limit;
      if (entitlement.state === 'pending_payment') entitlement.state = 'active';
    }

    const grantId = `3bc6d106-3081-443d-b9f4-${String(state.memberDetail.grants.length + 10).padStart(12, '0')}`;
    state.memberDetail.grants.push({
      grant_id: grantId,
      member_id: memberId,
      source: body.source,
      valid_from: body.valid_from ?? '2026-10-28T15:05:00Z',
      valid_until: body.valid_until,
      reason: body.reason,
      plan_revision_id: planId,
      created_by: '6a7d5389-5347-41a4-9cd7-768e07072254',
      created_at: '2026-10-28T15:05:00Z',
      revoked_at: null,
    });
    if (
      !state.memberDetail.entitlement.effective_service_end ||
      body.valid_until > state.memberDetail.entitlement.effective_service_end
    ) {
      state.memberDetail.entitlement.effective_service_end = body.valid_until;
    }
    const summary = primaryMemberSummary();
    if (summary && summary.member_id === memberId) {
      summary.entitlement = structuredClone(entitlement);
    }

    // Like control, the operation and the audit record belong to the new
    // grant, not to the member.
    const op = createTrackedOperation('member.grant', 'entitlement_grant', grantId, [
      {
        name: 'policy_outbox_sync',
        status: 'running',
        required: true,
        observed_at: null,
        error_code: null,
        message: null,
      },
    ]);
    state.idempotencyRecords[recordKey] = {
      status: 202,
      body: { request: payload, operation: op },
    };
    recordMockAudit({
      action: 'member.grant',
      resource: { type: 'entitlement_grant', id: grantId },
      operationId: op.operation_id,
      before: null,
      after: { grant_id: grantId, source: body.source, valid_until: body.valid_until },
    });
    return HttpResponse.json(op, { status: 202 });
  }),

  // Control withdraws a grant that is current or starts later; one already
  // withdrawn or ended is a state conflict.
  http.post(
    '/api/v1/admin/members/:memberId/grants/:grantId/revoke',
    async ({ request, params }) => {
      const guard = checkSessionGuard(request, true);
      if (guard) return guard;

      const body = (await request.json()) as ReasonRequest;
      const reason = typeof body.reason === 'string' ? body.reason.trim() : '';
      if (reason.length < 1 || reason.length > 500) {
        return makeErrorResponse(
          422,
          'VALIDATION_FAILED',
          'reason must be 1..500 characters',
          false,
          { field: 'reason' },
        );
      }
      const grant = state.memberDetail.grants.find(
        (g) =>
          g.grant_id === String(params.grantId) &&
          g.member_id === String(params.memberId),
      );
      if (!grant) {
        return makeErrorResponse(404, 'RESOURCE_NOT_FOUND', 'Grant not found.');
      }
      if (grant.revoked_at !== null || Date.parse(grant.valid_until) <= Date.now()) {
        return makeErrorResponse(
          409,
          'STATE_CONFLICT',
          'The grant is already withdrawn or has ended.',
        );
      }
      const revokedAt = new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
      grant.revoked_at = revokedAt;

      const op = createTrackedOperation(
        'member.grant_revoke',
        'entitlement_grant',
        grant.grant_id,
        [
          {
            name: 'policy_outbox_sync',
            status: 'running',
            required: true,
            observed_at: null,
            error_code: null,
            message: null,
          },
        ],
      );
      recordMockAudit({
        action: 'member.grant_revoke',
        resource: { type: 'entitlement_grant', id: grant.grant_id },
        operationId: op.operation_id,
        before: { revoked_at: null },
        after: {
          revoked_at: revokedAt,
          member_id: grant.member_id,
          grant_id: grant.grant_id,
          reason,
        },
      });
      return HttpResponse.json(op, { status: 202 });
    },
  ),

  http.get('/api/v1/admin/devices', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const url = new URL(request.url);
    const memberId = url.searchParams.get('member_id');
    const authUnconfirmedParam = url.searchParams.get('authorization_unconfirmed');
    const statusParam = url.searchParams.get('status');
    const cursorParam = url.searchParams.get('cursor');
    const limitParam = Number(url.searchParams.get('limit') ?? '50');
    const limit = Number.isFinite(limitParam) && limitParam > 0 ? limitParam : 50;

    let items = [...state.adminDevices].sort(
      (a, b) =>
        a.member_id.localeCompare(b.member_id) || a.device_id.localeCompare(b.device_id),
    );
    if (memberId) {
      items = items.filter((d) => d.member_id === memberId);
    }
    if (url.searchParams.get('connections_only') === 'true') {
      items = items.filter((d) => d.last_peer_connected_at);
    }
    if (url.searchParams.get('traffic_only') === 'true') {
      items = items.filter((d) => d.last_traffic);
    }
    if (authUnconfirmedParam === 'true') {
      items = items.filter((d) => d.authorization_unconfirmed === true);
    } else if (authUnconfirmedParam === 'false') {
      items = items.filter((d) => !d.authorization_unconfirmed);
    }
    if (statusParam) {
      items = items.filter((d) => d.status === statusParam);
    }

    let startIdx = 0;
    if (cursorParam) {
      const idx = items.findIndex((d) => d.device_id === cursorParam);
      if (idx >= 0) {
        startIdx = idx + 1;
      }
    }
    const pageItems = items.slice(startIdx, startIdx + limit);
    const hasMore = startIdx + limit < items.length;
    const nextCursor =
      hasMore && pageItems.length > 0
        ? (pageItems[pageItems.length - 1]?.device_id ?? null)
        : null;

    return HttpResponse.json({
      items: pageItems,
      next_cursor: nextCursor,
    });
  }),

  http.post(
    '/api/v1/admin/members/:memberId/devices/:deviceId/authorize',
    ({ request, params }) => {
      const guard = checkSessionGuard(request, true);
      if (guard) return guard;

      const idemKey = request.headers.get('Idempotency-Key');
      if (!idemKey) {
        return makeErrorResponse(
          400,
          'MALFORMED_REQUEST',
          'Idempotency-Key header is required.',
        );
      }

      const recordKey = `authorize:${request.url}:${idemKey}`;
      const existing = state.idempotencyRecords[recordKey];
      if (existing)
        return HttpResponse.json(existing.body as OperationResource, {
          status: existing.status,
        });

      const memberId = String(params.memberId);
      const deviceId = String(params.deviceId);
      const adminDev = state.adminDevices.find(
        (d) => d.device_id === deviceId && d.member_id === memberId,
      );
      if (!adminDev) {
        return makeErrorResponse(404, 'RESOURCE_NOT_FOUND', 'device not found');
      }

      if (adminDev.status === 'revoked') {
        return makeErrorResponse(
          409,
          'STATE_CONFLICT',
          'revoked devices cannot be re-authorized',
        );
      }

      const deviceLimit = state.memberDetail.entitlement.device_limit;
      const currentAuthorizedCount = state.adminDevices.filter(
        (d) =>
          d.member_id === memberId &&
          d.status === 'authorized' &&
          !d.authorization_unconfirmed &&
          d.device_id !== deviceId,
      ).length;
      if (deviceLimit != null && currentAuthorizedCount >= deviceLimit) {
        return makeErrorResponse(
          409,
          'DEVICE_LIMIT_REACHED',
          'member device limit reached',
        );
      }

      state.adminDevices = state.adminDevices.map((d) =>
        d.device_id === deviceId && d.member_id === memberId
          ? {
              ...d,
              status: 'authorized',
              authorization_unconfirmed: false,
              authorization_unconfirmed_since: null,
              authorized_at: '2026-10-28T15:05:00Z',
            }
          : d,
      );

      state.memberDevices.items = state.memberDevices.items.map((d) =>
        d.device_id === deviceId
          ? {
              ...d,
              status: 'authorized',
              authorization_unconfirmed: false,
              authorized_at: '2026-10-28T15:05:00Z',
            }
          : d,
      );
      state.memberDevices.authorized_count = state.memberDevices.items.filter(
        (d) => d.status === 'authorized' && !d.authorization_unconfirmed,
      ).length;

      const op = createTrackedOperation(
        'member.device_authorize',
        'member_device',
        deviceId,
        [
          {
            name: 'policy_outbox_sync',
            status: 'succeeded',
            required: true,
            observed_at: '2026-10-28T15:05:01Z',
            error_code: null,
            message: null,
          },
        ],
      );
      op.status = 'succeeded';
      // Control records a re-authorization under the device without an
      // operation.
      recordMockAudit({
        action: 'device.authorize',
        resource: { type: 'member_device', id: deviceId },
        operationId: null,
        requestId: op.request_id,
        before: { status: 'pending' },
        after: { member_id: memberId, status: 'authorized', reason: 'admin_authorized' },
      });
      state.idempotencyRecords[recordKey] = { status: 202, body: op };
      return HttpResponse.json(op, { status: 202 });
    },
  ),

  // --- Admin Policies (§11, §12, §14.2) ---
  http.get('/api/v1/admin/policies', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const url = new URL(request.url);
    const typeFilter = url.searchParams.get('type');
    const items = typeFilter
      ? state.policyDefinitions.items.filter((d) => d.type === typeFilter)
      : state.policyDefinitions.items;

    return HttpResponse.json({
      items,
      next_cursor: null,
    });
  }),

  http.post('/api/v1/admin/policies', async ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const body = (await request.json()) as PolicyRevisionCreate;
    if (body.type === 'domain_rule_set') {
      for (const r of body.payload.rules) {
        const norm = normalizeAndValidateDomain(r.domain);
        if (!norm.valid) {
          return makeErrorResponse(
            422,
            'DOMAIN_RULE_INVALID',
            `Invalid domain rule: ${r.domain}`,
          );
        }
      }
    }
    if (body.type === 'threat_feed') {
      const interval = body.payload.update_interval_seconds;
      if (
        typeof interval !== 'number' ||
        !Number.isInteger(interval) ||
        interval < 300 ||
        interval > 604800
      ) {
        return makeErrorResponse(
          422,
          'VALIDATION_FAILED',
          'payload.update_interval_seconds must be in 300..604800',
          false,
          {
            reason: 'schema_invalid',
            fields: [
              {
                field: '/payload/update_interval_seconds',
                reason: 'schema_invalid',
              },
            ],
          },
        );
      }
    }

    const def = state.policyDefinitions.items.find(
      (d) =>
        (body.definition_id && d.definition_id === body.definition_id) ||
        (body.code && d.type === body.type && d.code === body.code) ||
        d.type === body.type,
    );

    const baseRev = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.PolicyRevision);
    // Control numbers a new revision after the newest one, so two revisions
    // created before either is activated get different numbers.
    const nextRevNum = def
      ? String(
          def.revisions.reduce(
            (max, r) => (BigInt(r.revision) > max ? BigInt(r.revision) : max),
            BigInt(def.generation),
          ) + 1n,
        )
      : '4';
    const newRevId = `8d3b9d9a-d489-4583-a054-${nextRevNum.padStart(12, '0')}`;
    const createdRev: PolicyRevision = {
      ...baseRev,
      type: body.type,
      revision_id: newRevId,
      definition_id: def?.definition_id ?? baseRev.definition_id,
      revision: nextRevNum,
      schema_version: body.schema_version,
      payload: body.payload,
      reason: body.reason,
      created_at: '2026-10-28T15:05:00Z',
    } as PolicyRevision;

    if (def) {
      def.latest_revision = createdRev;
      def.revisions.unshift({
        revision_id: createdRev.revision_id,
        revision: createdRev.revision,
        schema_version: createdRev.schema_version,
        payload_sha256: createdRev.payload_sha256,
        reason: createdRev.reason,
        created_by: createdRev.created_by,
        created_at: createdRev.created_at,
      });
    }

    return HttpResponse.json(createdRev, { status: 201 });
  }),

  http.post(
    '/api/v1/admin/policies/:definitionId/activate',
    async ({ request, params }) => {
      const guard = checkSessionGuard(request, true);
      if (guard) return guard;

      const definitionId = String(params.definitionId);
      const def = state.policyDefinitions.items.find(
        (d) => d.definition_id === definitionId,
      );
      if (!def) {
        return makeErrorResponse(
          404,
          'NOT_FOUND',
          `Policy definition ${definitionId} not found.`,
        );
      }

      const ifMatch = request.headers.get('If-Match');
      if (!ifMatch) {
        return makeErrorResponse(
          428,
          'PRECONDITION_REQUIRED',
          'If-Match header is required when activating a policy revision.',
        );
      }
      if (ifMatch !== `"${def.resource_version}"`) {
        return makeErrorResponse(
          412,
          'RESOURCE_VERSION_CONFLICT',
          'Policy definition version conflict.',
          false,
          { current_resource_version: def.resource_version },
        );
      }

      const body = (await request.json()) as PolicyActivateRequest;
      const nextGen = String(BigInt(def.generation) + 1n);
      const nextVer = String(BigInt(def.resource_version) + 1n);
      def.active_revision_id = body.revision_id;
      if (def.latest_revision && def.latest_revision.revision_id === body.revision_id) {
        def.active_revision = structuredClone(def.latest_revision);
      } else if (def.active_revision) {
        const summary = def.revisions.find((r) => r.revision_id === body.revision_id);
        if (summary) {
          def.active_revision.revision_id = summary.revision_id;
          def.active_revision.revision = summary.revision;
        }
      }
      def.generation = nextGen;
      def.resource_version = nextVer;

      const steps: OperationResource['steps'] =
        def.type === 'domain_rule_set' || def.type === 'dns_profile'
          ? [
              {
                name: 'resolver_1_smoke_apply',
                status: 'succeeded',
                required: true,
                observed_at: '2026-10-28T15:05:01Z',
                error_code: null,
                message: null,
              },
              {
                name: 'resolver_2_smoke_apply',
                status: 'running',
                required: true,
                observed_at: null,
                error_code: null,
                message: null,
              },
            ]
          : [
              {
                name: 'policy_outbox_sync',
                status: 'running',
                required: true,
                observed_at: null,
                error_code: null,
                message: null,
              },
            ];

      const op = createTrackedOperation(
        'policy.activate',
        'policy_definition',
        definitionId,
        steps,
        nextGen,
        String(BigInt(nextGen) - 1n),
        nextVer,
      );
      return HttpResponse.json(op, {
        status: 202,
        headers: { ETag: `"${nextVer}"` },
      });
    },
  ),

  // --- Admin Operations & Audit ---
  http.get('/api/v1/admin/operations/:operationId', ({ request, params }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const opId = String(params.operationId);
    const op = advanceAndGetOperation(opId);
    if (!op) {
      return makeErrorResponse(404, 'NOT_FOUND', `Operation ${opId} not found.`);
    }
    return HttpResponse.json(op);
  }),

  http.get('/api/v1/member/operations/:operationId', ({ request, params }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;

    const opId = String(params.operationId);
    const op = advanceAndGetOperation(opId);
    if (!op) {
      return makeErrorResponse(404, 'NOT_FOUND', `Operation ${opId} not found.`);
    }
    return HttpResponse.json(op);
  }),

  http.get('/api/v1/admin/audit-events', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const url = new URL(request.url);
    const resourceType = url.searchParams.get('resource_type');
    const resourceId = url.searchParams.get('resource_id');
    let items = state.auditEvents;
    if (resourceType) {
      items = items.filter((e) => e.resource.type === resourceType);
    }
    if (resourceId) {
      items = items.filter((e) => e.resource.id === resourceId);
    }
    // Control matches a whole request ID or actor ID and an occurred_from
    // (inclusive) to occurred_to (exclusive) period.
    const requestId = url.searchParams.get('request_id');
    const actorId = url.searchParams.get('actor_id');
    const occurredFrom = url.searchParams.get('occurred_from');
    const occurredTo = url.searchParams.get('occurred_to');
    if (
      occurredFrom &&
      occurredTo &&
      Date.parse(occurredFrom) >= Date.parse(occurredTo)
    ) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Time range must be increasing.',
      );
    }
    if (requestId) {
      items = items.filter((e) => e.request_id === requestId);
    }
    if (actorId) {
      items = items.filter((e) => e.actor.id === actorId);
    }
    if (occurredFrom) {
      items = items.filter((e) => Date.parse(e.occurred_at) >= Date.parse(occurredFrom));
    }
    if (occurredTo) {
      items = items.filter((e) => Date.parse(e.occurred_at) < Date.parse(occurredTo));
    }
    return HttpResponse.json({
      items,
      next_cursor: null,
    });
  }),

  // --- Admin Fleet Configuration (D-065, §16.3) ---
  http.get('/api/v1/admin/fleet-config', ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    return HttpResponse.json(structuredClone(state.fleetConfig), {
      headers: {
        ETag: `"${state.fleetConfig.resource_version}"`,
      },
    });
  }),

  http.put('/api/v1/admin/fleet-config', async ({ request }) => {
    const guard = checkSessionGuard(request, true);
    if (guard) return guard;

    const ifMatch = request.headers.get('If-Match');
    if (!ifMatch) {
      return makeErrorResponse(
        428,
        'PRECONDITION_REQUIRED',
        'If-Match header is required.',
        false,
        { header: 'If-Match' },
      );
    }

    const idemKey = request.headers.get('Idempotency-Key');
    if (!idemKey) {
      return makeErrorResponse(
        400,
        'MALFORMED_REQUEST',
        'Idempotency-Key header is required.',
        false,
        { header: 'Idempotency-Key' },
      );
    }

    const body = (await request.json()) as FleetConfigUpdate;
    const reasonText = typeof body.reason === 'string' ? body.reason.trim() : '';
    if (reasonText.length < 1 || reasonText.length > 500) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'reason must be 1..500 characters',
        false,
        { field: 'reason' },
      );
    }
    if (
      typeof body.max_offline_lease_seconds !== 'number' ||
      !Number.isInteger(body.max_offline_lease_seconds) ||
      body.max_offline_lease_seconds < 60 ||
      body.max_offline_lease_seconds > 86400
    ) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'max_offline_lease_seconds must be between 60 and 86400',
        false,
        { field: 'max_offline_lease_seconds', min: 60, max: 86400 },
      );
    }

    const idemRecordKey = `fleet_config:${idemKey}`;
    const existingIdem = state.idempotencyRecords[idemRecordKey] as
      | {
          status: number;
          body: {
            payloadKey: string;
            config: typeof state.fleetConfig;
          };
        }
      | undefined;
    const payloadKey = `${body.max_offline_lease_seconds}:${reasonText}`;
    if (existingIdem) {
      if (existingIdem.body.payloadKey !== payloadKey) {
        return makeErrorResponse(
          409,
          'IDEMPOTENCY_CONFLICT',
          'Idempotency-Key was already used with a different request payload.',
          false,
        );
      }
      return HttpResponse.json(structuredClone(existingIdem.body.config), {
        status: 200,
        headers: {
          ETag: `"${existingIdem.body.config.resource_version}"`,
        },
      });
    }

    if (ifMatch !== `"${state.fleetConfig.resource_version}"`) {
      return makeErrorResponse(
        412,
        'RESOURCE_VERSION_CONFLICT',
        'Fleet configuration was modified by another request.',
        false,
        { current_resource_version: state.fleetConfig.resource_version },
      );
    }

    const previousSeconds = state.fleetConfig.max_offline_lease_seconds;
    const nextVersion = String(BigInt(state.fleetConfig.resource_version) + 1n);
    const updatedAt = '2026-10-30T16:05:00Z';
    state.fleetConfig = {
      max_offline_lease_seconds: body.max_offline_lease_seconds,
      default_max_offline_lease_seconds: 86400,
      resource_version: nextVersion,
      updated_at: updatedAt,
    };

    state.auditEvents.unshift({
      audit_event_id: `audit-fleet-config-${nextVersion}`,
      occurred_at: updatedAt,
      actor: {
        type: 'admin',
        id: '6a7d5389-5347-41a4-9cd7-768e07072254',
      },
      action: 'fleet_config.update',
      resource: {
        type: 'fleet_config',
        id: '00000000-0000-0000-0000-000000000001',
      },
      request_id: `req-fleet-config-${nextVersion}`,
      operation_id: null,
      result: 'succeeded',
      changes: {
        before: {
          max_offline_lease_seconds: previousSeconds,
        },
        after: {
          max_offline_lease_seconds: body.max_offline_lease_seconds,
          resource_version: nextVersion,
          updated_at: updatedAt,
          reason: reasonText,
        },
      },
    });

    state.idempotencyRecords[idemRecordKey] = {
      status: 200,
      body: {
        payloadKey,
        config: structuredClone(state.fleetConfig),
      },
    };

    return HttpResponse.json(structuredClone(state.fleetConfig), {
      status: 200,
      headers: {
        ETag: `"${nextVersion}"`,
      },
    });
  }),

  // --- Member Endpoints (§14.3, §18.4) ---
  http.get('/api/v1/member/me', ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;
    return HttpResponse.json(buildMemberSelfForPersona(state.persona));
  }),

  http.get('/api/v1/member/exits', ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;
    return HttpResponse.json(state.memberExits);
  }),

  http.get('/api/v1/member/devices', ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;

    // Control pages the member's devices; the mock's cursor is the last
    // device ID of the page before.
    const url = new URL(request.url);
    const cursorParam = url.searchParams.get('cursor');
    const limitParam = Number(url.searchParams.get('limit') ?? '50');
    const limit = Number.isFinite(limitParam) && limitParam > 0 ? limitParam : 50;
    const items = state.memberDevices.items;
    let startIdx = 0;
    if (cursorParam) {
      const idx = items.findIndex((d) => d.device_id === cursorParam);
      if (idx >= 0) {
        startIdx = idx + 1;
      }
    }
    const pageItems = items.slice(startIdx, startIdx + limit);
    const hasMore = startIdx + limit < items.length;
    return HttpResponse.json({
      ...state.memberDevices,
      items: pageItems,
      next_cursor:
        hasMore && pageItems.length > 0
          ? (pageItems[pageItems.length - 1]?.device_id ?? null)
          : null,
    });
  }),

  http.delete('/api/v1/member/devices/:deviceId', ({ request, params }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;

    const deviceId = String(params.deviceId);
    const dev = state.memberDevices.items.find((d) => d.device_id === deviceId);
    if (!dev) {
      return makeErrorResponse(404, 'NOT_FOUND', `Device ${deviceId} not found.`);
    }
    // Control replays a revoke of a device that is already revoked.
    if (dev.status !== 'revoked') {
      dev.status = 'revoked';
      dev.revoked_at = new Date().toISOString().replace(/\.\d{3}Z$/, 'Z');
    }
    state.memberDevices.authorized_count = state.memberDevices.items.filter(
      (d) => d.status === 'authorized',
    ).length;

    const op = createTrackedOperation('member.device_revoke', 'member_device', deviceId, [
      {
        name: 'cert_and_peer_revoke',
        status: 'running',
        required: true,
        observed_at: null,
        error_code: null,
        message: null,
      },
    ]);
    return HttpResponse.json(op, { status: 202 });
  }),

  http.get('/api/v1/member/usage', ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;
    return HttpResponse.json(buildMemberUsageForPersona(state.persona));
  }),

  http.post('/api/v1/member/checkout-sessions', async ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;
    // Like the API, take only a listed plan and an exact listed return URL.
    const offer = buildMemberSelfForPersona(state.persona).checkout;
    const body = (await request.json()) as Partial<CheckoutSessionRequest>;
    const planListed = offer?.plans.some((plan) => plan.plan_id === body.plan_id);
    const returnListed = offer?.return_urls.includes(body.return_url ?? '');
    if (!planListed || !returnListed) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Invalid member or billing request.',
        false,
        { field: planListed ? 'return_url' : 'plan_id' },
      );
    }
    return HttpResponse.json(
      structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.CheckoutSession),
      { status: 201 },
    );
  }),

  http.post('/api/v1/member/billing-portal-sessions', async ({ request }) => {
    const guard = checkSessionGuard(request, false);
    if (guard) return guard;
    const offer = buildMemberSelfForPersona(state.persona).checkout;
    const body = (await request.json()) as Partial<BillingPortalSessionRequest>;
    if (!offer?.return_urls.includes(body.return_url ?? '')) {
      return makeErrorResponse(
        422,
        'VALIDATION_FAILED',
        'Invalid member or billing request.',
        false,
        { field: 'return_url' },
      );
    }
    return HttpResponse.json(
      structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.BillingPortalSession),
      { status: 201 },
    );
  }),
];
