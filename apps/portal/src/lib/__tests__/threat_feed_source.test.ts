import { describe, expect, it } from 'vitest';
import type { PolicyDefinition } from '../../api';
import { buildInitialPolicyDefinitions } from '../../mocks/data';
import { feedApproval, feedSourceOf, licenseHref } from '../threatFeedSource';

// A threat feed is approved from valid_from up to, not including,
// valid_until, the window in which control downloads it and serves a DNS
// profile that uses it. The page shows the details of the revision control
// uses, and says when a newer one waits or none is active.

const WINDOW = {
  valid_from: '2026-10-28T00:00:00Z',
  valid_until: '2026-11-28T00:00:00Z',
};
const FROM = Date.parse(WINDOW.valid_from);
const UNTIL = Date.parse(WINDOW.valid_until);

function seededFeed(): PolicyDefinition {
  const feed = buildInitialPolicyDefinitions().items.find(
    (d) => d.type === 'threat_feed',
  );
  if (!feed?.active_revision) throw new Error('no seeded threat feed');
  return feed;
}

describe('threat feed source', () => {
  it('TestDNS01_FeedApprovalStartsAtValidFromAndEndsAtValidUntil', () => {
    expect(feedApproval(WINDOW, FROM - 1)).toBe('not_started');
    expect(feedApproval(WINDOW, FROM)).toBe('approved');
    expect(feedApproval(WINDOW, UNTIL - 1)).toBe('approved');
    expect(feedApproval(WINDOW, UNTIL)).toBe('ended');
    expect(feedApproval(WINDOW, UNTIL + 86_400_000)).toBe('ended');
  });

  it('TestDNS01_FeedSourceIsTheActiveRevision', () => {
    const feed = seededFeed();
    const source = feedSourceOf(feed);
    expect(source?.active).toBe(true);
    expect(source?.waitingRevision).toBeNull();
    expect(source?.payload).toEqual(feed.active_revision?.payload);
  });

  it('TestDNS01_FeedSourceNamesANewerRevisionThatWaits', () => {
    const feed = seededFeed();
    const active = feed.active_revision;
    if (!active || active.type !== 'threat_feed') throw new Error('no active feed');
    const waiting = {
      ...active,
      revision_id: '0b7c4f5e-8d1a-4f3c-9a2b-6e5d4c3b2a10',
      revision: '5',
      payload: { ...active.payload, provider: 'Newer provider' },
    };
    const source = feedSourceOf({ ...feed, latest_revision: waiting });
    // The page shows what control uses, and names the revision that waits.
    expect(source?.active).toBe(true);
    expect(source?.payload.provider).toBe(active.payload.provider);
    expect(source?.waitingRevision).toBe('5');
  });

  it('TestDNS01_FeedWithNoActiveRevisionIsNotInUse', () => {
    const feed = seededFeed();
    const latest = feed.latest_revision;
    const source = feedSourceOf({
      ...feed,
      active_revision_id: null,
      active_revision: undefined,
    });
    expect(source?.active).toBe(false);
    expect(source?.waitingRevision).toBeNull();
    expect(source?.payload).toEqual(latest?.payload);
    expect(
      feedSourceOf({
        ...feed,
        active_revision_id: null,
        active_revision: undefined,
        latest_revision: undefined,
      }),
    ).toBeNull();
  });

  it('TestDNS01_FeedLicenseLinksOnlyToAnHttpsAddress', () => {
    expect(licenseHref('https://feeds.example.com/license')).toBe(
      'https://feeds.example.com/license',
    );
    expect(licenseHref('http://feeds.example.com/license')).toBeNull();
    expect(licenseHref('javascript:alert(1)')).toBeNull();
    expect(licenseHref('https://feeds.example.com/a b')).toBeNull();
    expect(licenseHref('')).toBeNull();
  });
});
