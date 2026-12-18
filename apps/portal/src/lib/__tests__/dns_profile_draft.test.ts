import { describe, expect, it } from 'vitest';
import {
  type DnsProfileDraft,
  dnsProfileDraftProblems,
  dnsProfilePayloadFrom,
  EMPTY_DNS_PROFILE_DRAFT,
} from '../dnsProfileDraft';

// §12.5: the blocked answer lifetime is the operator's own decision, so the
// first profile starts without one and is never sent with an invented value.

const FILLED: DnsProfileDraft = {
  code: 'family',
  nameZh: '家庭設定檔',
  nameEn: 'Family profile',
  blockResponse: 'nxdomain',
  blockedTtlSeconds: '300',
};

describe('DNS profile draft (§12.5)', () => {
  it('TestDNS_NewProfileStartsEmptyWithTheRecommendedAnswer', () => {
    expect(EMPTY_DNS_PROFILE_DRAFT).toEqual({
      code: '',
      nameZh: '',
      nameEn: '',
      blockResponse: 'nxdomain',
      blockedTtlSeconds: '',
    });
    expect(dnsProfileDraftProblems(EMPTY_DNS_PROFILE_DRAFT)).toEqual([
      { field: '/payload/profile_code', reason: 'required' },
      { field: '/payload/display_name/zh-TW', reason: 'required' },
      { field: '/payload/blocked_ttl_seconds', reason: 'required' },
    ]);
  });

  it('TestDNS_NewProfileNamesMalformedFields', () => {
    expect(
      dnsProfileDraftProblems({
        ...FILLED,
        code: 'Family Profile',
        nameEn: 'x'.repeat(201),
        blockedTtlSeconds: '5m',
      }),
    ).toEqual([
      { field: '/payload/profile_code', reason: 'format' },
      { field: '/payload/display_name/en', reason: 'too_long' },
      { field: '/payload/blocked_ttl_seconds', reason: 'format' },
    ]);
    expect(dnsProfileDraftProblems({ ...FILLED, blockedTtlSeconds: '86401' })).toEqual([
      { field: '/payload/blocked_ttl_seconds', reason: 'out_of_bounds' },
    ]);
    expect(dnsProfileDraftProblems({ ...FILLED, blockedTtlSeconds: '0' })).toEqual([]);
    expect(dnsProfileDraftProblems(FILLED)).toEqual([]);
  });

  it('TestDNS_NewProfilePayloadIsWhatTheOperatorTyped', () => {
    expect(
      dnsProfilePayloadFrom(
        { ...FILLED, code: ' family ', blockResponse: 'refused' },
        ['rule-set-revision'],
        ['feed-revision'],
      ),
    ).toEqual({
      profile_code: 'family',
      display_name: { 'zh-TW': '家庭設定檔', en: 'Family profile' },
      domain_rule_set_revision_ids: ['rule-set-revision'],
      threat_feed_revision_ids: ['feed-revision'],
      block_response: 'refused',
      blocked_ttl_seconds: 300,
    });
    // An empty English name is left out rather than sent empty.
    expect(
      dnsProfilePayloadFrom({ ...FILLED, nameEn: '  ' }, [], []).display_name,
    ).toEqual({ 'zh-TW': '家庭設定檔' });
  });
});
