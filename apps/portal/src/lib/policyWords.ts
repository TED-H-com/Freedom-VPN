import type { MemberGroup, PolicyType, Release } from '../api';
import type { TranslationKey } from '../i18n';

/** Each policy type in words, for the screens that list or create policies. */
export const POLICY_TYPE_LABELS: Readonly<Record<PolicyType, TranslationKey>> = {
  plan: 'admin.policies.type.plan',
  fair_use: 'admin.policies.type.fairUse',
  dns_profile: 'admin.policies.type.dnsProfile',
  domain_rule_set: 'admin.policies.type.domainRuleSet',
  threat_feed: 'admin.policies.type.threatFeed',
  release_support: 'admin.policies.type.releaseSupport',
};

const DNS_RULE_REASON_LABELS: Readonly<Record<string, TranslationKey>> = {
  admin_rule: 'admin.dns.rules.reason.adminRule',
  false_positive: 'admin.dns.rules.reason.falsePositive',
};

/**
 * The words for a DNS rule's reason code, or null for a code the portal does
 * not know, which the page then shows as control reports it.
 */
export function dnsRuleReasonLabel(code: string): TranslationKey | null {
  return Object.hasOwn(DNS_RULE_REASON_LABELS, code)
    ? (DNS_RULE_REASON_LABELS[code] ?? null)
    : null;
}

/**
 * A release by its version from the release list. A release the list does not
 * have, or one listed with an empty version, keeps its ID, so the screen never
 * names a version it cannot see.
 */
export function releaseName(id: string, releases: readonly Release[]): string {
  const version = releases.find((r) => r.release_id === id)?.product_version;
  return version ? version : id;
}

/** Each release by its version, as releaseName names one. */
export function releaseNames(
  ids: readonly string[],
  releases: readonly Release[],
): string[] {
  return ids.map((id) => releaseName(id, releases));
}

/**
 * A member group as "code (name)" from the group list, matched by its ID; a
 * value that is a listed group's code matches that group too, as the node
 * page has always allowed. A group the list does not have keeps what control
 * sent, so the screen never names a group it cannot see.
 */
export function groupName(idOrCode: string, groups: readonly MemberGroup[]): string {
  const group =
    groups.find((g) => g.group_id === idOrCode) ??
    groups.find((g) => g.code === idOrCode);
  return group ? `${group.code} (${group.name})` : idOrCode;
}
