/**
 * Portal-only UI view models and pure projection functions.
 *
 * IMPORTANT:
 * - None of the types in this module are HTTP API wire types.
 * - All HTTP API wire types come from `@contracts/schema` via `./types`.
 * - These projections transform generated contract responses into UI-friendly
 *   view models without mutating or duplicating contract types.
 */

import type {
  DomainRule,
  EntitlementState,
  DomainRuleSetPayload,
  DnsProfilePayload,
  FairUsePayload,
  ForwardingBlockReason,
  LocalizedText,
  MemberListResponse,
  MemberSelf,
  MemberUsageResponse,
  NextAction,
  NodeCheck,
  NodeDetail,
  NodeListResponse,
  NodeSummaryItem,
  NodeUsageOutbox,
  OperationStep,
  PolicyDefinition,
  PolicyDefinitionListResponse,
  PolicyMode,
  PolicyRevisionCreate,
  ReleaseSupportPayload,
  SubscriptionSummary,
  ThreatFeedPayload,
  UpdateBatchDetail,
  UpdateHealth,
  UpdateResult,
  UpdateTarget,
} from './types';
import { en } from '../i18n/en';
import { zhTW, type TranslationKey } from '../i18n/zh-TW';
import { formatLocaleWithUtc } from '../lib/datetime';

export function buildOperationStepViewModel(step: OperationStep): OperationStep & {
  diagnostic: string;
} {
  return {
    ...step,
    // A free-text diagnostic never changes the observed step status (D-074).
    diagnostic: [step.error_code, step.message].filter(Boolean).join(': '),
  };
}

export type NodeDetailWithForwardingReasons = NodeDetail & {
  forwarding_block_reasons?: ForwardingBlockReason[] | null;
};

export function isProvisionalLeaseWaitingCheck(
  check: Pick<NodeCheck, 'name' | 'status' | 'error_code'>,
  forwardingBlockReasons?: readonly ForwardingBlockReason[] | null,
): boolean {
  if (check.error_code === 'AWAITING_MEMBER_GRANTS') {
    return true;
  }
  if (
    forwardingBlockReasons?.includes('awaiting_member_grants') &&
    (check.name === 'lease' || check.name === 'qos' || check.name === 'source_binding') &&
    check.status === 'failed' &&
    check.error_code == null
  ) {
    return true;
  }
  return false;
}

export function isNodeAwaitingMemberGrants(
  node: NodeDetailWithForwardingReasons,
): boolean {
  if (node.forwarding_block_reasons?.includes('awaiting_member_grants')) {
    return true;
  }
  if (
    node.checks?.some((c) =>
      isProvisionalLeaseWaitingCheck(c, node.forwarding_block_reasons),
    )
  ) {
    return true;
  }
  if (node.recent_errors?.some((e) => e.code === 'AWAITING_MEMBER_GRANTS')) {
    return true;
  }
  return false;
}

export function isNodeLeaseExpired(node: NodeDetailWithForwardingReasons): boolean {
  if (node.forwarding_block_reasons?.includes('lease_expired')) {
    return true;
  }
  if (node.checks?.some((c) => c.error_code === 'LEASE_EXPIRED')) {
    return true;
  }
  if (node.recent_errors?.some((e) => e.code === 'LEASE_EXPIRED')) {
    return true;
  }
  return false;
}

export interface WithEtag<T> {
  data: T;
  etag: string | null;
}

export type NodeSummaryPhraseKey =
  | 'revoked_not_serving'
  | 'enrolling_not_serving'
  | 'offline_route_withdrawn_unconfirmed'
  | 'offline_unconfirmed'
  | 'stale_unconfirmed'
  | 'online_safety_failed_not_serving'
  | 'online_safety_expired_not_serviceable'
  | 'online_disabled_not_serving'
  | 'ready_unpublished_not_serving'
  | 'online_unpublished_not_ready_not_serving'
  | 'rolled_back_serving'
  | 'online_serving'
  | 'online_published_not_serviceable';

export interface NodeHealthDimensionsViewModel {
  control_online: boolean;
  data_path_available: boolean;
  policy_and_isolation_valid: boolean;
  update_complete: boolean;
}

export function isNodeServiceable(node: NodeSummaryItem | NodeDetail): boolean {
  return (
    node.lifecycle_state === 'registered' &&
    node.provisioning_state === 'ready' &&
    node.publication_intent === 'published' &&
    node.publication_observed === 'active' &&
    node.control_status === 'online' &&
    node.data_health === 'healthy' &&
    node.safety_status === 'passed' &&
    node.member_forwarding_observed === true
  );
}

export function deriveNodeHealthDimensions(
  node: NodeSummaryItem | NodeDetail,
): NodeHealthDimensionsViewModel {
  const updateComplete =
    !node.releases.desired_release_id ||
    node.releases.current_release_id === node.releases.desired_release_id;
  return {
    control_online: node.control_status === 'online',
    data_path_available:
      node.data_health === 'healthy' &&
      node.publication_observed === 'active' &&
      node.member_forwarding_observed === true,
    policy_and_isolation_valid:
      node.safety_status === 'passed' &&
      node.config_generation.applied === node.config_generation.desired,
    update_complete: updateComplete,
  };
}

export function deriveNodeSummaryPhrase(
  node: NodeSummaryItem | NodeDetail,
): NodeSummaryPhraseKey {
  if (node.lifecycle_state === 'revoked' || node.lifecycle_state === 'retired') {
    return 'revoked_not_serving';
  }
  if (node.lifecycle_state === 'enrolling') {
    return 'enrolling_not_serving';
  }
  if (node.control_status === 'offline' && node.publication_observed === 'withdrawn') {
    return 'offline_route_withdrawn_unconfirmed';
  }
  if (node.control_status === 'offline') {
    return 'offline_unconfirmed';
  }
  if (node.control_status === 'stale') {
    return 'stale_unconfirmed';
  }
  if (node.safety_status === 'failed') {
    return 'online_safety_failed_not_serving';
  }
  if (node.safety_status === 'expired') {
    return 'online_safety_expired_not_serviceable';
  }
  if (node.publication_intent === 'disabled') {
    return 'online_disabled_not_serving';
  }
  if (node.publication_intent === 'unpublished' && node.provisioning_state === 'ready') {
    return 'ready_unpublished_not_serving';
  }
  if (node.publication_intent === 'unpublished') {
    return 'online_unpublished_not_ready_not_serving';
  }
  const serviceable = isNodeServiceable(node);
  if (serviceable && node.update?.state === 'rolled_back') {
    return 'rolled_back_serving';
  }
  if (serviceable) {
    return 'online_serving';
  }
  return 'online_published_not_serviceable';
}

export interface AdminOverviewViewModel {
  as_of: string | null;
  available_exits_count: number;
  total_nodes_count: number;
  control_online_count: number;
  control_stale_count: number;
  control_offline_count: number;
  safety_failed_nodes: number;
  enrollments_pending_or_failed: number;
  update_attention_nodes: number;
  active_members_count: number;
  throttled_members_count: number;
  suspended_or_expired_members_count: number;
}

export function buildAdminOverviewViewModel(
  nodes: NodeListResponse,
  members: MemberListResponse,
  latestBatch?: UpdateBatchDetail | null,
): AdminOverviewViewModel {
  const nodeItems = nodes.items;
  const memberItems = members.items;

  let latestSeen: string | null = null;
  let latestSeenMs: number | null = null;
  for (const n of nodeItems) {
    if (!n.last_seen_at) {
      continue;
    }
    const ms = Date.parse(n.last_seen_at);
    if (!Number.isNaN(ms) && (latestSeenMs === null || ms > latestSeenMs)) {
      latestSeen = n.last_seen_at;
      latestSeenMs = ms;
    }
  }

  const batchAttention = latestBatch
    ? latestBatch.counts.failed +
      latestBatch.counts.rolled_back +
      latestBatch.counts.waiting_online
    : nodeItems.filter(
        (n) =>
          Boolean(n.releases.desired_release_id) &&
          n.releases.current_release_id !== n.releases.desired_release_id,
      ).length;

  return {
    as_of: latestSeen,
    available_exits_count: nodeItems.filter((n) => isNodeServiceable(n)).length,
    total_nodes_count: nodeItems.length,
    control_online_count: nodeItems.filter((n) => n.control_status === 'online').length,
    control_stale_count: nodeItems.filter((n) => n.control_status === 'stale').length,
    control_offline_count: nodeItems.filter((n) => n.control_status === 'offline').length,
    safety_failed_nodes: nodeItems.filter(
      (n) => n.safety_status === 'failed' || n.safety_status === 'expired',
    ).length,
    enrollments_pending_or_failed: nodeItems.filter(
      (n) =>
        n.lifecycle_state === 'enrolling' ||
        n.provisioning_state === 'pending' ||
        n.provisioning_state === 'applying' ||
        n.provisioning_state === 'failed',
    ).length,
    update_attention_nodes: batchAttention,
    active_members_count: memberItems.filter(
      (m) =>
        m.entitlement.state === 'active' ||
        m.entitlement.state === 'cancel_at_period_end' ||
        m.entitlement.state === 'past_due',
    ).length,
    throttled_members_count: memberItems.filter(
      (m) => (m.usage.fair_use_tier_index ?? 0) > 0,
    ).length,
    suspended_or_expired_members_count: memberItems.filter(
      (m) => m.entitlement.state === 'suspended' || m.entitlement.state === 'expired',
    ).length,
  };
}

export interface FupTierDraftViewModel {
  tier_index: number;
  name_zh: string;
  name_en: string;
  threshold_bytes: string;
  down_bps: string;
  up_bps: string;
  priority: number;
}

export interface FupPolicyViewModel {
  definition_id: string;
  code: string;
  active_revision_id: string | null;
  revision: string;
  generation: string;
  resource_version: string;
  mode: PolicyMode;
  effective_at: string;
  minimum_rate_bps: string;
  tiers: FupTierDraftViewModel[];
  test_only_notice: boolean;
}

export type FairUseTierDraft = FupTierDraftViewModel;

export interface FairUsePolicyDraft {
  mode: PolicyMode;
  effective_at: string;
  minimum_rate_bps: string;
  tiers: FupTierDraftViewModel[];
}

export function buildFupPolicyViewModel(
  policies: PolicyDefinitionListResponse,
): FupPolicyViewModel | null {
  const def = policies.items.find((d) => d.type === 'fair_use');
  if (!def) {
    return null;
  }
  const rev = def.active_revision ?? def.latest_revision;
  if (!rev || rev.type !== 'fair_use') {
    return null;
  }
  const payload: FairUsePayload = rev.payload;
  return {
    definition_id: def.definition_id,
    code: def.code,
    active_revision_id: def.active_revision_id ?? null,
    revision: rev.revision,
    generation: def.generation,
    resource_version: def.resource_version,
    mode: payload.mode,
    effective_at: payload.effective_at,
    minimum_rate_bps: String(payload.minimum_rate.down_bps),
    tiers: payload.tiers.map((tier, idx) => ({
      tier_index: idx,
      name_zh: tier.display_name['zh-TW'],
      name_en: tier.display_name.en ?? tier.display_name['zh-TW'],
      threshold_bytes: tier.threshold_bytes,
      down_bps: String(tier.down_bps),
      up_bps: String(tier.up_bps),
      priority: tier.priority,
    })),
    test_only_notice: true,
  };
}

export function buildFairUseRevisionCreate(
  def: PolicyDefinition,
  input: {
    mode: PolicyMode;
    effective_at: string;
    minimum_rate_bps: string;
    tiers: FupTierDraftViewModel[];
    reason: string;
  },
): PolicyRevisionCreate {
  const baseRev = def.active_revision ?? def.latest_revision;
  const basePayload =
    baseRev && baseRev.type === 'fair_use' ? baseRev.payload : undefined;
  const minRateNumber = Number.parseInt(input.minimum_rate_bps, 10);

  return {
    definition_id: def.definition_id,
    type: 'fair_use',
    schema_version: 1,
    reason: input.reason,
    payload: {
      mode: input.mode,
      effective_at: input.effective_at,
      effective_period: basePayload?.effective_period ?? 'next_full_period',
      accounting_basis: basePayload?.accounting_basis ?? {
        period_type: 'utc_calendar_month',
        metering_version: 'forward_admission_v1',
        measure: 'total_bytes',
      },
      tiers: input.tiers.map((t) => ({
        threshold_bytes: t.threshold_bytes,
        down_bps: Number.parseInt(t.down_bps, 10),
        up_bps: Number.parseInt(t.up_bps, 10),
        priority: Math.min(7, Math.max(0, t.priority)),
        display_name: {
          'zh-TW': t.name_zh,
          en: t.name_en,
        } satisfies LocalizedText,
      })),
      minimum_rate: {
        down_bps: minRateNumber,
        up_bps: minRateNumber,
      },
      overrides: basePayload?.overrides ?? [],
    },
  };
}

export interface DnsThreatFeedViewModel {
  feed_id: string;
  name: string;
  category: string;
  license_summary: string;
  enabled: boolean;
  last_updated_at: string;
}

/** One revision of the rule set that the page can make active. */
export interface DnsRuleSetTarget {
  revision_id: string;
  revision: string;
}

export interface DnsPolicyViewModel {
  // The domain rule set, or null on a fresh install: the first rule the
  // operator adds creates it.
  rule_set_definition_id: string | null;
  rule_set_resource_version: string | null;
  active_revision_id: string | null;
  // The newest revision when it is not the active one, or null.
  publish_target: DnsRuleSetTarget | null;
  // The newest revision older than the active one, or null.
  rollback_target: DnsRuleSetTarget | null;
  // The number of the rule set's newest revision, or null when it has none.
  desired_revision: string | null;
  // The rules of the active revision: what the resolvers use now.
  rules: DomainRule[];
  // The rules of the newest revision when it is waiting to be published, or
  // null. A new rule goes on top of these, so rules added one after another
  // all stay in the next revision.
  pending_rules: DomainRule[] | null;
  threat_feeds: DnsThreatFeedViewModel[];
  // The DNS profile the page's rules target: the profile's own code, or null
  // when there is no profile yet, so a new rule applies to every profile.
  profile_code: string | null;
}

/**
 * The revisions the DNS page can activate: the newest revision when it is
 * not the active one (publish), and the newest revision older than the active
 * one (roll back). Either is null when there is no such revision, so the page
 * never sends a revision that is not in the definition's list.
 */
export function dnsRuleSetTargets(def: PolicyDefinition): {
  publish: DnsRuleSetTarget | null;
  rollback: DnsRuleSetTarget | null;
} {
  const activeId = def.active_revision_id ?? null;
  const latest = def.latest_revision;
  const publish =
    latest && latest.revision_id !== activeId
      ? { revision_id: latest.revision_id, revision: latest.revision }
      : null;
  const activeSummary = activeId
    ? def.revisions.find((r) => r.revision_id === activeId)
    : undefined;
  const activeNumber = activeSummary
    ? BigInt(activeSummary.revision)
    : def.active_revision && def.active_revision.revision_id === activeId
      ? BigInt(def.active_revision.revision)
      : null;
  let rollback: DnsRuleSetTarget | null = null;
  if (activeNumber !== null) {
    for (const r of def.revisions) {
      const n = BigInt(r.revision);
      if (n < activeNumber && (rollback === null || n > BigInt(rollback.revision))) {
        rollback = { revision_id: r.revision_id, revision: r.revision };
      }
    }
  }
  return { publish, rollback };
}

export function buildDnsPolicyViewModel(
  policies: PolicyDefinitionListResponse,
): DnsPolicyViewModel {
  const ruleSetDef = policies.items.find((d) => d.type === 'domain_rule_set');
  const activeRuleRev = ruleSetDef?.active_revision ?? ruleSetDef?.latest_revision;
  const rules: DomainRule[] =
    activeRuleRev && activeRuleRev.type === 'domain_rule_set'
      ? (activeRuleRev.payload as DomainRuleSetPayload).rules
      : [];

  const feedDefs = policies.items.filter((d) => d.type === 'threat_feed');
  const threatFeeds: DnsThreatFeedViewModel[] = feedDefs.flatMap((fd) => {
    const rev = fd.active_revision ?? fd.latest_revision;
    if (!rev || rev.type !== 'threat_feed') return [];
    const payload = rev.payload as ThreatFeedPayload;
    return [
      {
        feed_id: fd.definition_id,
        name: `${payload.provider} (${payload.feed_code})`,
        category: payload.categories.join(', '),
        license_summary: `${payload.license_name} — ${payload.commercial_use_basis}`,
        enabled: Boolean(fd.active_revision_id),
        last_updated_at: fd.updated_at,
      },
    ];
  });

  const dnsProfileDef = policies.items.find((d) => d.type === 'dns_profile');
  const dnsProfileRev = dnsProfileDef?.active_revision ?? dnsProfileDef?.latest_revision;
  const { publish, rollback } = ruleSetDef
    ? dnsRuleSetTargets(ruleSetDef)
    : { publish: null, rollback: null };
  const pendingRev = ruleSetDef?.latest_revision;
  const pendingRules: DomainRule[] | null =
    publish && pendingRev && pendingRev.type === 'domain_rule_set'
      ? (pendingRev.payload as DomainRuleSetPayload).rules
      : null;

  const profileCode =
    dnsProfileRev && dnsProfileRev.type === 'dns_profile'
      ? (dnsProfileRev.payload as DnsProfilePayload).profile_code
      : null;

  return {
    rule_set_definition_id: ruleSetDef?.definition_id ?? null,
    rule_set_resource_version: ruleSetDef?.resource_version ?? null,
    active_revision_id: ruleSetDef?.active_revision_id ?? null,
    publish_target: publish,
    rollback_target: rollback,
    desired_revision:
      ruleSetDef?.latest_revision?.revision ?? activeRuleRev?.revision ?? null,
    rules,
    pending_rules: pendingRules,
    threat_feeds: threatFeeds,
    profile_code: profileCode,
  };
}

export function extractMinimumServingVersionLabel(
  policies: PolicyDefinitionListResponse | undefined,
  fleetServingIds: string[] = [],
): string {
  const relSup = policies?.items.find((d) => d.type === 'release_support');
  const rev = relSup?.active_revision ?? relSup?.latest_revision;
  if (rev && rev.type === 'release_support') {
    const payload = rev.payload as ReleaseSupportPayload | undefined;
    const ids = payload?.minimum_serving_version?.serving_release_ids ?? fleetServingIds;
    return `${ids.length} release(s)`;
  }
  return `${fleetServingIds.length} release(s)`;
}

interface MemberServiceStateView {
  label: TranslationKey;
  reason: TranslationKey;
  datedReason?: {
    key: TranslationKey;
    fields: Array<'effective_service_end' | 'grace_until'>;
  };
  usable: boolean;
  fallbackAction: NextAction;
}

// §9.2, §18.4: the API state is authoritative, including its deadline check.
// Record makes contract additions fail typecheck; the runtime guard fails closed.
const memberServiceStates: Record<EntitlementState, MemberServiceStateView> = {
  pending_payment: {
    label: 'member.service.state.pending_payment',
    reason: 'member.service.reason.pending_payment',
    usable: false,
    fallbackAction: 'complete_payment',
  },
  active: {
    label: 'member.service.state.active',
    reason: 'member.service.reason.active',
    usable: true,
    fallbackAction: 'install_app',
  },
  cancel_at_period_end: {
    label: 'member.service.state.cancel_at_period_end',
    reason: 'member.service.reason.cancel_at_period_endWithoutDates',
    datedReason: {
      key: 'member.service.reason.cancel_at_period_end',
      fields: ['effective_service_end'],
    },
    usable: true,
    fallbackAction: 'install_app',
  },
  grace: {
    label: 'member.service.state.grace',
    reason: 'member.service.reason.graceWithoutDates',
    datedReason: {
      key: 'member.service.reason.grace',
      fields: ['effective_service_end', 'grace_until'],
    },
    usable: true,
    fallbackAction: 'install_app',
  },
  past_due: {
    label: 'member.service.state.past_due',
    reason: 'member.service.reason.past_due',
    usable: false,
    fallbackAction: 'renew_subscription',
  },
  expired: {
    label: 'member.service.state.expired',
    reason: 'member.service.reason.expiredWithoutDates',
    datedReason: {
      key: 'member.service.reason.expired',
      fields: ['effective_service_end'],
    },
    usable: false,
    fallbackAction: 'renew_subscription',
  },
  suspended: {
    label: 'member.service.state.suspended',
    reason: 'member.service.reason.suspended',
    usable: false,
    fallbackAction: 'contact_support',
  },
  closed: {
    label: 'member.service.state.closed',
    reason: 'member.service.reason.closed',
    usable: false,
    fallbackAction: 'contact_support',
  },
};

export function deriveMemberServiceState(self: MemberSelf): MemberServiceStateView {
  const state = self.entitlement.state;
  if (!Object.prototype.hasOwnProperty.call(memberServiceStates, state)) {
    return {
      label: 'member.service.state.unknown',
      reason: 'member.service.reason.unknown',
      usable: false,
      fallbackAction: 'contact_support',
    };
  }
  const view = memberServiceStates[state];
  if (
    state === 'pending_payment' &&
    self.next_actions.includes('wait_for_payment_confirmation')
  ) {
    return { ...view, label: 'member.service.state.confirming' };
  }
  return view;
}

/**
 * Provider statuses after which a subscription no longer counts as open. The
 * billing worker marks every other status open (`is_active`), and keeps an
 * ended one open while it still has a future service period. The API refuses a
 * new checkout while the member's primary subscription is open, so an overdue
 * or unpaid subscription is settled with the payment provider instead.
 */
const endedSubscriptionStatuses: ReadonlySet<string> = new Set([
  'canceled',
  'incomplete_expired',
]);

/**
 * True while the member's subscription is still open with the payment provider,
 * so paying again would be refused and the provider's billing page is the way to
 * settle it.
 */
export function subscriptionIsOpen(subscription: SubscriptionSummary | null): boolean {
  return (
    subscription !== null && !endedSubscriptionStatuses.has(subscription.provider_status)
  );
}

export function deriveMemberServiceReason(
  self: MemberSelf,
  locale: 'zh-TW' | 'en',
): string {
  const dict = locale === 'zh-TW' ? zhTW : en;
  const view = deriveMemberServiceState(self);
  // §9.2: billing facts can survive a full refund with no effective service end.
  // Every date named by a sentence must be supplied; never borrow another field.
  const reason = view.datedReason?.fields.every((field) =>
    Boolean(self.entitlement[field]),
  )
    ? view.datedReason.key
    : view.reason;
  return dict[reason]
    .replaceAll(
      '{end}',
      formatLocaleWithUtc(self.entitlement.effective_service_end, locale),
    )
    .replaceAll(
      '{graceUntil}',
      formatLocaleWithUtc(self.entitlement.grace_until, locale),
    );
}

export function deriveUsageQualitySummary(
  usage: MemberUsageResponse,
  locale: 'zh-TW' | 'en',
): { badge: 'ok' | 'gap' | 'estimated' | 'reconciling'; note: string | null } {
  if (usage.quality.gap) {
    return {
      badge: 'gap',
      note:
        locale === 'zh-TW'
          ? '部分時段曾有出口伺服器重新啟動或漏報用量，這段期間不以估算數字填補。'
          : 'An exit server restarted or missed a usage report during part of this period; that time is not filled with estimates.',
    };
  }
  if (usage.quality.reconciliation_in_progress) {
    return {
      badge: 'reconciling',
      note:
        locale === 'zh-TW'
          ? '各出口伺服器的用量仍在核對，總數可能在下次更新時略有調整。'
          : 'Usage from the exit servers is still being checked; the totals may change slightly at the next update.',
    };
  }
  if (usage.quality.estimated) {
    return {
      badge: 'estimated',
      note:
        locale === 'zh-TW'
          ? '跨越 UTC 午夜的連線用量，依時間比例分到前後兩天。'
          : 'Usage from connections that crossed midnight UTC is split between the two days by time.',
    };
  }
  return { badge: 'ok', note: null };
}

export type UpdateTargetWithResult = UpdateTarget & {
  health?: UpdateHealth | null;
  candidate_health?: UpdateHealth | null;
  previous_release_id?: string | null;
  last_result?: Partial<UpdateResult> | null;
};

export interface UpdateTargetRollbackHealthViewModel {
  restoredReleaseId: string | null;
  previousReleaseId: string | null;
  health: UpdateHealth | null;
  candidateHealth: UpdateHealth | null;
  hasReceiptEvidence: boolean;
}

export function extractTargetRollbackHealth(
  target: UpdateTargetWithResult,
): UpdateTargetRollbackHealthViewModel {
  const health = target.health ?? target.last_result?.health ?? null;
  const candidateHealth =
    target.candidate_health !== undefined
      ? target.candidate_health
      : (target.last_result?.candidate_health ?? null);
  const previousReleaseId =
    target.previous_release_id ?? target.last_result?.previous_release_id ?? null;
  const restoredReleaseId =
    target.current_release_id ?? target.last_result?.current_release_id ?? null;
  const hasReceiptEvidence =
    target.last_result_at != null ||
    previousReleaseId != null ||
    health != null ||
    candidateHealth != null;
  return {
    restoredReleaseId,
    previousReleaseId,
    health,
    candidateHealth,
    hasReceiptEvidence,
  };
}

/**
 * Normalizes `MemberDevice.authorization_unconfirmed` so that an omitted/absent
 * field on an older server renders identically to `false` (D-076, Revision 12).
 */
export function isDeviceAuthorizationUnconfirmed(device: {
  authorization_unconfirmed?: boolean | null;
}): boolean {
  return device.authorization_unconfirmed === true;
}

export type NodeUsageOutboxViewState =
  | { state: 'absent' }
  | { state: 'null' }
  | { state: 'object'; usageOutbox: NodeUsageOutbox };

/**
 * Classifies `NodeDetail.usage_outbox` into its three Revision 12 states (D-077, SECOPS-19):
 * 1. `absent` — field omitted by a server that does not project it yet.
 * 2. `null` — server projects the field, but no observation report with a usage block has been recorded yet.
 * 3. `object` — non-null `NodeUsageOutbox` projection.
 */
export function getNodeUsageOutboxState(node: NodeDetail): NodeUsageOutboxViewState {
  if (!('usage_outbox' in node) || node.usage_outbox === undefined) {
    return { state: 'absent' };
  }
  if (node.usage_outbox === null) {
    return { state: 'null' };
  }
  return { state: 'object', usageOutbox: node.usage_outbox };
}

/**
 * Computes a relative age string for `oldest_unacked_at` measured against `observed_at`
 * (D-077, SECOPS-19). Returns `'—'` when `oldest_unacked_at` is null/absent or timestamps are invalid.
 */
export function formatRelativeAgeFromObservedAt(
  oldestUnackedAt: string | null | undefined,
  observedAt: string | null | undefined,
  locale: 'zh-TW' | 'en',
): string {
  if (!oldestUnackedAt || !observedAt) {
    return '—';
  }
  const oldestMs = Date.parse(oldestUnackedAt);
  const observedMs = Date.parse(observedAt);
  if (Number.isNaN(oldestMs) || Number.isNaN(observedMs)) {
    return '—';
  }
  const totalSeconds = Math.max(0, Math.floor((observedMs - oldestMs) / 1000));
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (locale === 'zh-TW') {
    if (hours > 0) {
      return `${hours} 小時 ${minutes} 分 ${seconds} 秒`;
    }
    if (minutes > 0) {
      return `${minutes} 分 ${seconds} 秒`;
    }
    return `${seconds} 秒`;
  }
  if (hours > 0) {
    return `${hours}h ${minutes}m ${seconds}s`;
  }
  if (minutes > 0) {
    return `${minutes}m ${seconds}s`;
  }
  return `${seconds}s`;
}
