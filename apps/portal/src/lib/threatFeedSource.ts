import type { PolicyDefinition, ThreatFeedPayload } from '../api';

/** Where a threat feed's approval period stands. */
export type FeedApproval = 'not_started' | 'approved' | 'ended';

/**
 * Where a threat feed's approval stands at `nowMs`. Control downloads a feed,
 * and serves a DNS profile that uses it, only from `valid_from` up to but not
 * including `valid_until`.
 */
export function feedApproval(
  payload: Pick<ThreatFeedPayload, 'valid_from' | 'valid_until'>,
  nowMs: number,
): FeedApproval {
  if (nowMs < Date.parse(payload.valid_from)) {
    return 'not_started';
  }
  if (nowMs >= Date.parse(payload.valid_until)) {
    return 'ended';
  }
  return 'approved';
}

/** The feed details a threat feed definition stands for, and which revision gives them. */
export interface FeedSource {
  payload: ThreatFeedPayload;
  /** True when the details come from the active revision, the one control uses. */
  active: boolean;
  /** A newer revision that waits to be activated, if there is one. */
  waitingRevision: string | null;
}

/**
 * The details of a threat feed definition: its active revision, which control
 * uses, else its newest revision, which control does not use until it is
 * activated. A definition with neither gives null.
 */
export function feedSourceOf(def: PolicyDefinition): FeedSource | null {
  const active = def.active_revision;
  const latest = def.latest_revision;
  if (active && active.type === 'threat_feed') {
    const waiting =
      latest && latest.type === 'threat_feed' && latest.revision_id !== active.revision_id
        ? latest.revision
        : null;
    return { payload: active.payload, active: true, waitingRevision: waiting };
  }
  if (latest && latest.type === 'threat_feed') {
    return { payload: latest.payload, active: false, waitingRevision: null };
  }
  return null;
}

/** The address of a license page, when it is an https address; anything else gives null. */
export function licenseHref(url: string): string | null {
  return /^https:\/\/[^\s]+$/i.test(url) ? url : null;
}
