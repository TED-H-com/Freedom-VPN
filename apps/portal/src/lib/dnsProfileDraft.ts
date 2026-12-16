import type { DnsProfilePayload } from '../api';
import type { FieldErrorLike } from './fieldErrors';

export type DnsBlockResponse = DnsProfilePayload['block_response'];

export const DNS_BLOCK_RESPONSES: readonly DnsBlockResponse[] = [
  'nxdomain',
  'refused',
  'null_address',
];

/** What the form holds for the first DNS profile, before control has one. */
export interface DnsProfileDraft {
  code: string;
  nameZh: string;
  nameEn: string;
  blockResponse: DnsBlockResponse;
  blockedTtlSeconds: string;
}

/**
 * The first profile starts empty. NXDOMAIN is the recommended answer for a
 * blocked domain; how long devices keep that answer is the operator's own
 * decision, so it has no starting value.
 */
export const EMPTY_DNS_PROFILE_DRAFT: DnsProfileDraft = {
  code: '',
  nameZh: '',
  nameEn: '',
  blockResponse: 'nxdomain',
  blockedTtlSeconds: '',
};

export const MAX_BLOCKED_TTL_SECONDS = 86400;
const MAX_NAME_LENGTH = 200;
const CODE = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const WHOLE_NUMBER = /^\d+$/;

/**
 * What is missing or malformed, as field errors in the API's own shape, so the
 * page names each field the way it names the server's answer.
 */
export function dnsProfileDraftProblems(draft: DnsProfileDraft): FieldErrorLike[] {
  const problems: FieldErrorLike[] = [];
  const code = draft.code.trim();
  if (code === '') {
    problems.push({ field: '/payload/profile_code', reason: 'required' });
  } else if (!CODE.test(code)) {
    problems.push({ field: '/payload/profile_code', reason: 'format' });
  }
  const nameZh = draft.nameZh.trim();
  if (nameZh === '') {
    problems.push({ field: '/payload/display_name/zh-TW', reason: 'required' });
  } else if (nameZh.length > MAX_NAME_LENGTH) {
    problems.push({ field: '/payload/display_name/zh-TW', reason: 'too_long' });
  }
  if (draft.nameEn.trim().length > MAX_NAME_LENGTH) {
    problems.push({ field: '/payload/display_name/en', reason: 'too_long' });
  }
  const ttl = draft.blockedTtlSeconds.trim();
  if (ttl === '') {
    problems.push({ field: '/payload/blocked_ttl_seconds', reason: 'required' });
  } else if (!WHOLE_NUMBER.test(ttl)) {
    problems.push({ field: '/payload/blocked_ttl_seconds', reason: 'format' });
  } else if (Number(ttl) > MAX_BLOCKED_TTL_SECONDS) {
    problems.push({ field: '/payload/blocked_ttl_seconds', reason: 'out_of_bounds' });
  }
  return problems;
}

/** The first profile's payload, from a draft that has no problems. */
export function dnsProfilePayloadFrom(
  draft: DnsProfileDraft,
  domainRuleSetRevisionIds: string[],
  threatFeedRevisionIds: string[],
): DnsProfilePayload {
  const nameEn = draft.nameEn.trim();
  return {
    profile_code: draft.code.trim(),
    display_name: {
      'zh-TW': draft.nameZh.trim(),
      ...(nameEn === '' ? {} : { en: nameEn }),
    },
    domain_rule_set_revision_ids: domainRuleSetRevisionIds,
    threat_feed_revision_ids: threatFeedRevisionIds,
    block_response: draft.blockResponse,
    blocked_ttl_seconds: Number(draft.blockedTtlSeconds.trim()),
  };
}
