import type {
  DeviceStatus,
  DnsPolicyEvidence,
  EntitlementGrant,
  EntitlementState,
  GrantSource,
  MemberDevice,
  PlanRef,
  SubscriptionSummary,
  UsageQualityFlags,
} from '../api';
import type { Locale, TranslationKey } from '../i18n';

// Record makes a contract state added later fail typecheck until it has words.
const ENTITLEMENT_LABELS: Readonly<Record<EntitlementState, TranslationKey>> = {
  pending_payment: 'member.service.state.pending_payment',
  active: 'member.service.state.active',
  cancel_at_period_end: 'member.service.state.cancel_at_period_end',
  past_due: 'member.service.state.past_due',
  grace: 'member.service.state.grace',
  expired: 'member.service.state.expired',
  suspended: 'member.service.state.suspended',
  closed: 'member.service.state.closed',
};

/**
 * Every access state control reports for a member, in contract order, with
 * the words members already see for it. The admin state filter offers
 * exactly these, so it never sends a state control would refuse.
 */
export const ENTITLEMENT_STATES = Object.entries(ENTITLEMENT_LABELS) as ReadonlyArray<
  readonly [EntitlementState, TranslationKey]
>;

// Service still runs in these states; the member keeps access.
const ENTITLEMENT_SERVING: ReadonlySet<string> = new Set([
  'active',
  'cancel_at_period_end',
]);
// Service needs a payment or ends soon.
const ENTITLEMENT_ATTENTION: ReadonlySet<string> = new Set([
  'pending_payment',
  'past_due',
  'grace',
]);

const DEVICE_STATUS_LABELS: Readonly<Record<DeviceStatus, TranslationKey>> = {
  pending: 'member.devices.state.pending',
  authorized: 'member.devices.state.authorized',
  rejected_over_limit: 'member.devices.state.rejected_over_limit',
  revoked: 'member.devices.state.revoked',
};

/**
 * Every device status control reports, in contract order, with the words
 * members already see for it. The admin device filter offers exactly these.
 */
export const DEVICE_STATUSES = Object.entries(DEVICE_STATUS_LABELS) as ReadonlyArray<
  readonly [DeviceStatus, TranslationKey]
>;

const DEVICE_PLATFORM_LABELS: Readonly<Record<MemberDevice['platform'], TranslationKey>> =
  {
    windows: 'member.devices.platform.windows',
    macos: 'member.devices.platform.macos',
    ios: 'member.devices.platform.ios',
    android: 'member.devices.platform.android',
    linux: 'member.devices.platform.linux',
    unknown: 'member.devices.platform.unknown',
  };

const GRANT_SOURCE_LABELS: Readonly<Record<GrantSource, TranslationKey>> = {
  admin_grant: 'admin.memberDetail.grants.source.adminGrant',
  trial: 'admin.memberDetail.grants.source.trial',
  compensation: 'admin.memberDetail.grants.source.compensation',
  migration: 'admin.memberDetail.grants.source.migration',
};

const DNS_APPLY_LABELS: Readonly<Record<DnsPolicyEvidence['outcome'], TranslationKey>> = {
  applied: 'admin.nodeDetail.dnsEvidence.result.applied',
  partial: 'admin.nodeDetail.dnsEvidence.result.partial',
  failed: 'admin.nodeDetail.dnsEvidence.result.failed',
  not_run: 'admin.nodeDetail.dnsEvidence.result.notRun',
};

function lookup<K extends string>(
  table: Readonly<Record<K, TranslationKey>>,
  code: string,
): TranslationKey | null {
  return Object.hasOwn(table, code) ? (table[code as K] ?? null) : null;
}

/** The words for an access state, or null for a state this build does not know. */
export function entitlementStateLabel(code: string): TranslationKey | null {
  return lookup(ENTITLEMENT_LABELS, code);
}

/** The state to filter by, or null when the value is not a contract state. */
export function entitlementStateFilter(value: string | null): EntitlementState | null {
  if (value === null || !Object.hasOwn(ENTITLEMENT_LABELS, value)) return null;
  return value as EntitlementState;
}

/**
 * Badge colour for an access state: green while service runs, amber while
 * it waits on a payment, red once service has stopped. An unknown state is
 * never shown as running.
 */
export function entitlementBadgeClass(code: string): string {
  if (ENTITLEMENT_SERVING.has(code)) return 'badge-success';
  if (ENTITLEMENT_ATTENTION.has(code)) return 'badge-warning';
  return 'badge-danger';
}

/** The words for the node's DNS apply result, or null for an unknown result. */
export function dnsApplyResultLabel(code: string): TranslationKey | null {
  return lookup(DNS_APPLY_LABELS, code);
}

/** The words for a device status, or null for a status this build does not know. */
export function deviceStatusLabel(code: string): TranslationKey | null {
  return lookup(DEVICE_STATUS_LABELS, code);
}

/** The status to filter by, or null when the value is not a contract status. */
export function deviceStatusFilter(value: string | null): DeviceStatus | null {
  if (value === null || !Object.hasOwn(DEVICE_STATUS_LABELS, value)) return null;
  return value as DeviceStatus;
}

/**
 * The name of a device's operating system as people write it, or null for a
 * value this build does not know.
 */
export function devicePlatformLabel(code: string): TranslationKey | null {
  return lookup(DEVICE_PLATFORM_LABELS, code);
}

/** The words for where a manual access grant came from, or null when unknown. */
export function grantSourceLabel(code: string): TranslationKey | null {
  return lookup(GRANT_SOURCE_LABELS, code);
}

/** Where a manual access grant stands, as control decides it. */
export type GrantStanding = 'withdrawn' | 'ended' | 'upcoming' | 'active';

const GRANT_STANDING_LABELS: Readonly<Record<GrantStanding, TranslationKey>> = {
  withdrawn: 'admin.memberDetail.grants.standing.withdrawn',
  ended: 'admin.memberDetail.grants.standing.ended',
  upcoming: 'admin.memberDetail.grants.standing.upcoming',
  active: 'admin.memberDetail.grants.standing.active',
};

const GRANT_STANDING_BADGES: Readonly<Record<GrantStanding, string>> = {
  withdrawn: 'badge-neutral',
  ended: 'badge-neutral',
  upcoming: 'badge-info',
  active: 'badge-success',
};

type GrantTimes = Pick<EntitlementGrant, 'valid_from' | 'valid_until' | 'revoked_at'>;

/**
 * A withdrawn grant stays withdrawn after its end. A grant ends at
 * `valid_until`, the moment control stops counting it.
 */
export function grantStanding(grant: GrantTimes, nowMs: number): GrantStanding {
  if (grant.revoked_at !== null) return 'withdrawn';
  if (Date.parse(grant.valid_until) <= nowMs) return 'ended';
  if (Date.parse(grant.valid_from) > nowMs) return 'upcoming';
  return 'active';
}

export function grantStandingLabel(standing: GrantStanding): TranslationKey {
  return GRANT_STANDING_LABELS[standing];
}

export function grantStandingBadgeClass(standing: GrantStanding): string {
  return GRANT_STANDING_BADGES[standing];
}

/**
 * Control refuses to withdraw a grant that is already withdrawn or has ended
 * (409), so only a current or a later grant offers the action.
 */
export function grantCanBeWithdrawn(grant: GrantTimes, nowMs: number): boolean {
  const standing = grantStanding(grant, nowMs);
  return standing === 'active' || standing === 'upcoming';
}

/**
 * The member's plan as the reader names it: its name in the reader's
 * language, else its Traditional Chinese name, else its code. Null when the
 * member has no plan.
 */
export function planName(plan: PlanRef | null, locale: Locale): string | null {
  if (plan === null) return null;
  const name = plan.display_name[locale] ?? plan.display_name['zh-TW'];
  return name?.trim() || plan.code;
}

/**
 * The usage quality notes that apply to a month's total, most important
 * first, in the words members see for them. An empty list means the total is
 * complete.
 */
export function usageQualityLabels(quality: UsageQualityFlags): TranslationKey[] {
  const labels: TranslationKey[] = [];
  if (quality.gap) labels.push('member.usage.quality.gap');
  if (quality.reconciliation_in_progress) labels.push('member.usage.quality.reconciling');
  if (quality.estimated) labels.push('member.usage.quality.estimated');
  return labels;
}

// The subscription statuses the billing worker accepts from Stripe.
const PROVIDER_STATUS_LABELS: Readonly<Record<string, TranslationKey>> = {
  incomplete: 'admin.memberDetail.providerStatus.incomplete',
  incomplete_expired: 'admin.memberDetail.providerStatus.incompleteExpired',
  trialing: 'admin.memberDetail.providerStatus.trialing',
  active: 'admin.memberDetail.providerStatus.active',
  past_due: 'admin.memberDetail.providerStatus.pastDue',
  canceled: 'admin.memberDetail.providerStatus.canceled',
  unpaid: 'admin.memberDetail.providerStatus.unpaid',
  paused: 'admin.memberDetail.providerStatus.paused',
};

const PROVIDER_LABELS: Readonly<Record<string, TranslationKey>> = {
  stripe: 'admin.memberDetail.provider.stripe',
};

const RECONCILIATION_LABELS: Readonly<
  Record<SubscriptionSummary['reconciliation_status'], TranslationKey>
> = {
  ok: 'admin.memberDetail.reconciliation.ok',
  pending: 'admin.memberDetail.reconciliation.pending',
  anomaly: 'admin.memberDetail.reconciliation.anomaly',
};

const RECONCILIATION_BADGES: Readonly<
  Record<SubscriptionSummary['reconciliation_status'], string>
> = {
  ok: 'badge-success',
  pending: 'badge-neutral',
  anomaly: 'badge-danger',
};

/**
 * The words for the payment provider's subscription status, or null for a
 * status this build does not know; the page then shows the provider's value.
 */
export function providerStatusLabel(code: string): TranslationKey | null {
  return lookup(PROVIDER_STATUS_LABELS, code);
}

/** The payment provider's name, or null for a provider this build does not know. */
export function providerLabel(code: string): TranslationKey | null {
  return lookup(PROVIDER_LABELS, code);
}

/** The words for how the last check against the payment provider went. */
export function reconciliationLabel(code: string): TranslationKey | null {
  return lookup(RECONCILIATION_LABELS, code);
}

/** A check that found a mismatch is red; one not yet made is grey. */
export function reconciliationBadgeClass(code: string): string {
  return Object.hasOwn(RECONCILIATION_BADGES, code)
    ? RECONCILIATION_BADGES[code as SubscriptionSummary['reconciliation_status']]
    : 'badge-danger';
}

// What each subscription status the billing worker accepts means for the
// member's own payments, in the words of the member's billing page.
const MEMBER_PAYMENT_STATUS_LABELS: Readonly<Record<string, TranslationKey>> = {
  incomplete: 'member.billing.paymentStatus.incomplete',
  incomplete_expired: 'member.billing.paymentStatus.incompleteExpired',
  trialing: 'member.billing.paymentStatus.trialing',
  active: 'member.billing.paymentStatus.active',
  past_due: 'member.billing.paymentStatus.pastDue',
  canceled: 'member.billing.paymentStatus.canceled',
  unpaid: 'member.billing.paymentStatus.unpaid',
  paused: 'member.billing.paymentStatus.paused',
};

/**
 * The member's payment status from the provider's subscription status: no
 * subscription yet, a status in words, or a plain note for a status this
 * build does not know. Members never see the provider's raw value.
 */
export function memberPaymentStatusLabel(
  subscription: SubscriptionSummary | null,
): TranslationKey {
  if (subscription === null) return 'member.billing.paymentStatus.none';
  return (
    lookup(MEMBER_PAYMENT_STATUS_LABELS, subscription.provider_status) ??
    'member.billing.paymentStatus.unknown'
  );
}

/**
 * Whether the subscription ends or renews when the paid period ends: a
 * scheduled cancellation for any subscription that has not ended, and
 * automatic renewal only while payments are up to date or in a trial. Null
 * when neither can be said.
 */
export function memberRenewalLabel(
  subscription: SubscriptionSummary | null,
): TranslationKey | null {
  if (subscription === null) return null;
  const status = subscription.provider_status;
  if (status === 'canceled' || status === 'incomplete_expired') return null;
  if (subscription.cancel_at_period_end) return 'member.billing.renewal.ends';
  if (status === 'active' || status === 'trialing')
    return 'member.billing.renewal.renews';
  return null;
}
