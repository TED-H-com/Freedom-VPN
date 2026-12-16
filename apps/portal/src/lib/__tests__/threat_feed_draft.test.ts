import { describe, expect, it } from 'vitest';
import type { ThreatFeedPayload } from '../../api';
import {
  EMPTY_THREAT_FEED_DRAFT,
  type ThreatFeedDraft,
  threatFeedDraftFrom,
  threatFeedDraftProblems,
  threatFeedPayloadFrom,
} from '../threatFeedDraft';

const CURRENT: ThreatFeedPayload = {
  provider: 'Feed Provider',
  feed_code: 'malware-domains',
  license_name: 'Commercial Feed License',
  license_url: 'https://feeds.example.com/license',
  commercial_use_basis: 'Commercial redistribution licensed under contract 42.',
  attribution: null,
  source_url: 'https://feeds.example.com/malware-domains.txt',
  format: 'domain_list',
  categories: ['malware', 'phishing'],
  content_sha256: '7777777777777777777777777777777777777777777777777777777777777777',
  max_size_bytes: '52428800',
  valid_from: '2026-10-28T06:30:00Z',
  valid_until: '2026-11-28T06:30:00Z',
  update_interval_seconds: 3600,
};

describe('src/lib/threatFeedDraft (§12.3)', () => {
  it('TestDNS_ThreatFeedDraftRoundTripsAnUnchangedRevision', () => {
    const draft = threatFeedDraftFrom(CURRENT, 'malware-domains');
    expect(threatFeedDraftProblems(draft, false)).toEqual([]);
    expect(threatFeedPayloadFrom(draft, 3600, CURRENT)).toEqual(CURRENT);
  });

  it('TestDNS_ThreatFeedDraftChangedDatesCoverWholeUtcDays', () => {
    const draft: ThreatFeedDraft = {
      ...threatFeedDraftFrom(CURRENT, 'malware-domains'),
      validFrom: '2027-01-01',
      validUntil: '2027-03-31',
      contentSha256: 'ABCDEF'.padEnd(64, '0'),
      categories: ['phishing', 'malware'],
      attribution: '  ',
    };
    const payload = threatFeedPayloadFrom(draft, 21600, CURRENT);
    expect(payload.valid_from).toBe('2027-01-01T00:00:00Z');
    expect(payload.valid_until).toBe('2027-03-31T23:59:59Z');
    expect(payload.content_sha256).toBe('abcdef'.padEnd(64, '0'));
    expect(payload.categories).toEqual(['malware', 'phishing']);
    expect(payload.attribution).toBeNull();
    expect(payload.feed_code).toBe('malware-domains');
    expect(payload.update_interval_seconds).toBe(21600);
  });

  it('TestDNS_ThreatFeedDraftNewFeedUsesItsOwnCode', () => {
    const draft: ThreatFeedDraft = {
      ...threatFeedDraftFrom(CURRENT, ''),
      code: 'phishing-extra',
    };
    expect(threatFeedPayloadFrom(draft, 3600, undefined).feed_code).toBe(
      'phishing-extra',
    );
  });

  it('TestDNS_ThreatFeedDraftNamesEveryMissingField', () => {
    const fields = threatFeedDraftProblems(EMPTY_THREAT_FEED_DRAFT, true).map(
      (p) => `${p.field} ${p.reason}`,
    );
    expect(fields).toEqual([
      '/code required',
      '/payload/provider required',
      '/payload/source_url required',
      '/payload/categories required',
      '/payload/content_sha256 required',
      '/payload/max_size_bytes required',
      '/payload/valid_from required',
      '/payload/valid_until required',
      '/payload/license_name required',
      '/payload/license_url required',
      '/payload/commercial_use_basis required',
    ]);
  });

  it('TestDNS_ThreatFeedDraftRejectsMalformedValues', () => {
    const draft: ThreatFeedDraft = {
      ...threatFeedDraftFrom(CURRENT, 'malware-domains'),
      code: 'Bad Code',
      sourceUrl: 'http://feeds.example.com/list.txt',
      contentSha256: 'not-a-digest',
      maxSizeBytes: '0',
      validFrom: '2027-02-01',
      validUntil: '2027-01-01',
      licenseUrl: 'feeds.example.com/license',
    };
    expect(
      threatFeedDraftProblems(draft, true).map((p) => `${p.field} ${p.reason}`),
    ).toEqual([
      '/code format',
      '/payload/source_url format',
      '/payload/content_sha256 format',
      '/payload/max_size_bytes format',
      '/payload/valid_until interval_order',
      '/payload/license_url format',
    ]);
    // An existing feed keeps its own code, so the code is not checked.
    expect(threatFeedDraftProblems(draft, false).map((p) => p.field)).not.toContain(
      '/code',
    );
  });
});
