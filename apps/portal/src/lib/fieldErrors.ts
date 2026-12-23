import type { TranslateFn, TranslationKey } from '../i18n';

/** A field error as the API reports it: a field path and a short reason token. */
export interface FieldErrorLike {
  field: string;
  reason: string;
}

// Field names the API reports, keyed by the last segment of the field path.
const FIELD_LABELS: Readonly<Record<string, TranslationKey>> = {
  code: 'fieldError.field.code',
  name: 'fieldError.field.name',
  display_name: 'fieldError.field.name',
  reason: 'fieldError.field.reason',
  accept_waiting_reason: 'fieldError.field.reason',
  actor: 'fieldError.field.actor',
  member_id: 'fieldError.field.memberId',
  group_ids: 'fieldError.field.memberGroups',
  member_group_ids: 'fieldError.field.memberGroups',
  notes: 'fieldError.field.notes',
  max_offline_lease_seconds: 'fieldError.field.offlineLimit',
  update_interval_seconds: 'fieldError.field.updateInterval',
  region: 'fieldError.field.region',
  publication_intent: 'fieldError.field.publication',
  capacity: 'fieldError.field.capacity',
  clear_capacity: 'fieldError.field.capacity',
  effective_at: 'fieldError.field.effectiveAt',
  minimum_rate_bps: 'fieldError.field.minimumRate',
  tiers: 'fieldError.field.tiers',
  threshold_bytes: 'fieldError.field.threshold',
  rates: 'fieldError.field.rates',
  down_bps: 'fieldError.field.downRate',
  up_bps: 'fieldError.field.upRate',
  priority: 'fieldError.field.priority',
  valid_until: 'fieldError.field.validUntil',
  period: 'fieldError.field.period',
  granularity: 'fieldError.field.granularity',
  affected_since: 'fieldError.field.startTime',
  interval_end: 'fieldError.field.endTime',
  revision: 'fieldError.field.revision',
  mode: 'fieldError.field.mode',
  device_limit: 'fieldError.field.deviceLimit',
  exit_group_ids: 'fieldError.field.exitGroups',
  source_url: 'fieldError.field.sourceUrl',
  feed_code: 'fieldError.field.code',
  provider: 'fieldError.field.provider',
  license_name: 'fieldError.field.licenseName',
  license_url: 'fieldError.field.licenseUrl',
  commercial_use_basis: 'fieldError.field.commercialUseBasis',
  attribution: 'fieldError.field.attribution',
  format: 'fieldError.field.fileFormat',
  categories: 'fieldError.field.categories',
  content_sha256: 'fieldError.field.contentSha256',
  max_size_bytes: 'fieldError.field.maxSize',
  valid_from: 'fieldError.field.validFrom',
  serving_release_ids: 'fieldError.field.servingReleases',
  approved_release_ids: 'fieldError.field.approvedReleases',
  revoked_release_ids: 'fieldError.field.revokedReleases',
  amount_minor: 'fieldError.field.price',
  price: 'fieldError.field.price',
  currency: 'fieldError.field.currency',
  'zh-TW': 'fieldError.field.nameZh',
  en: 'fieldError.field.nameEn',
  billing_interval: 'fieldError.field.billingInterval',
  provider_price_ref: 'fieldError.field.stripePrice',
  rate_limit: 'fieldError.field.rates',
  fair_use_revision_id: 'fieldError.field.fairUsePolicy',
  dns_profile_revision_id: 'fieldError.field.dnsProfile',
  profile_code: 'fieldError.field.profileCode',
  block_response: 'fieldError.field.blockResponse',
  blocked_ttl_seconds: 'fieldError.field.blockedTtl',
};

// Reason tokens the API reports. Anything else reads as "not valid".
const REASON_TEXT: Readonly<Record<string, TranslationKey>> = {
  required: 'fieldError.reason.required',
  invalid: 'fieldError.reason.invalid',
  schema_invalid: 'fieldError.reason.invalid',
  positive_uint64: 'fieldError.reason.invalid',
  format: 'fieldError.reason.format',
  pattern: 'fieldError.reason.format',
  enum: 'fieldError.reason.enum',
  out_of_bounds: 'fieldError.reason.outOfRange',
  out_of_range: 'fieldError.reason.outOfRange',
  range: 'fieldError.reason.outOfRange',
  range_too_large: 'fieldError.reason.outOfRange',
  min: 'fieldError.reason.outOfRange',
  max: 'fieldError.reason.outOfRange',
  too_long: 'fieldError.reason.tooLong',
  duplicate: 'fieldError.reason.duplicate',
  not_found: 'fieldError.reason.notFound',
  unknown_group: 'fieldError.reason.notFound',
  'unknown group': 'fieldError.reason.notFound',
  conflict: 'fieldError.reason.conflict',
  conflicts_with_capacity: 'fieldError.reason.conflict',
  interval_order: 'fieldError.reason.order',
  range_order: 'fieldError.reason.order',
  threat_feed_invalid_url: 'fieldError.reason.httpsAddress',
  threat_feed_unconfirmed_commercial_basis: 'fieldError.reason.commercialBasis',
  threat_feed_invalid_validity_window: 'fieldError.reason.order',
  threat_feed_invalid_digest: 'fieldError.reason.format',
  threat_feed_invalid_max_size: 'fieldError.reason.outOfRange',
  release_serving_empty: 'fieldError.reason.servingEmpty',
  release_unknown_id: 'fieldError.reason.notFound',
  release_duplicate_id: 'fieldError.reason.duplicate',
  release_invalid_id: 'fieldError.reason.invalid',
  release_approved_not_subset_of_serving: 'fieldError.reason.conflict',
  release_revoked_overlaps_active_set: 'fieldError.reason.conflict',
  publish_first: 'fieldError.reason.publishFirst',
  plan_display_name_empty: 'fieldError.reason.required',
  plan_device_limit_invalid: 'fieldError.reason.outOfRange',
  plan_exit_groups_empty: 'fieldError.reason.required',
  plan_exit_group_duplicate: 'fieldError.reason.duplicate',
  plan_unknown_exit_group: 'fieldError.reason.notFound',
  plan_price_invalid: 'fieldError.reason.invalid',
  plan_rate_limit_invalid: 'fieldError.reason.outOfRange',
  plan_missing_fair_use_revision: 'fieldError.reason.publishFirst',
  plan_missing_dns_profile_revision: 'fieldError.reason.publishFirst',
  fair_use_expired_override: 'fieldError.reason.future',
};

/**
 * Returns the last named segment of a field path, so `/payload/update_interval_seconds`,
 * `tiers[1].threshold_bytes` and `/replay_unavailable/0/start_seq` give
 * `update_interval_seconds`, `threshold_bytes` and `start_seq`.
 */
export function fieldNameOf(path: string): string {
  const segments = path
    .replace(/\[\d+\]/g, '')
    .split(/[/.]/)
    .filter((s) => s !== '' && !/^\d+$/.test(s));
  return segments.at(-1) ?? '';
}

/** Returns the zero-based tier index a FUP field path points at, if any. */
export function tierIndexOf(path: string): number | null {
  const m = /(?:^|[/.])tiers(?:\[(\d+)\]|\/(\d+))/.exec(path);
  if (!m) {
    return null;
  }
  const digits = m[1] ?? m[2];
  return digits === undefined ? null : Number.parseInt(digits, 10);
}

/** The field's name in everyday words, or "another field" when the name is not known. */
export function fieldLabel(path: string, t: TranslateFn): string {
  const key = FIELD_LABELS[fieldNameOf(path)];
  return t(key ?? 'fieldError.field.other');
}

/** What is wrong with the field, in everyday words. */
export function reasonText(reason: string, t: TranslateFn): string {
  const key = REASON_TEXT[reason.trim().toLowerCase()];
  return t(key ?? 'fieldError.reason.invalid');
}

/** One line naming the field and what is wrong with it, in the chosen language. */
export function describeFieldError(fe: FieldErrorLike, t: TranslateFn): string {
  const tier = tierIndexOf(fe.field);
  const name = fieldNameOf(fe.field);
  const field =
    tier !== null && name !== 'tiers'
      ? t('fieldError.tierField', { index: tier, field: fieldLabel(fe.field, t) })
      : fieldLabel(fe.field, t);
  return t('fieldError.line', { field, reason: reasonText(fe.reason, t) });
}

/** Where a FUP draft problem sits: a tier, or the field's own name. */
export function fupLocation(path: string, t: TranslateFn): string {
  const tier = tierIndexOf(path);
  if (tier !== null) {
    return t('fieldError.tier', { index: tier });
  }
  return fieldLabel(path, t);
}
