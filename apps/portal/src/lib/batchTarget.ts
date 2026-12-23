import type { UpdateBatchDetail, UpdateTarget } from '../api';
import { ALL_PAGES_MAX_PAGES } from './allPages';

// An update batch lists its targets one page at a time (50 a page unless the
// caller asks for up to 100), so a node whose target is not on the first page
// would look as if it had no update evidence and nothing to retry.
//
// readBatchTargetForNode follows next_cursor until it finds the node's
// target. The batch fields (release, reason, counts) come from the first
// page. It stops after maxPages pages, or when control returns a cursor it
// already returned; cutShort then says the target may still be on a later
// page, so a screen can say the evidence is unknown rather than missing.

export interface NodeBatchTarget {
  batch: UpdateBatchDetail;
  target: UpdateTarget | null;
  cutShort: boolean;
}

export async function readBatchTargetForNode(
  fetchPage: (cursor: string | undefined) => Promise<UpdateBatchDetail>,
  nodeId: string,
  maxPages: number = ALL_PAGES_MAX_PAGES,
): Promise<NodeBatchTarget> {
  const first = await fetchPage(undefined);
  const seen = new Set<string>();
  let page = first;
  let pages = 1;
  for (;;) {
    const target = page.targets.find((candidate) => candidate.node_id === nodeId);
    if (target) {
      return { batch: first, target, cutShort: false };
    }
    const next = page.next_cursor ?? null;
    if (!next) {
      return { batch: first, target: null, cutShort: false };
    }
    if (pages >= maxPages || seen.has(next)) {
      return { batch: first, target: null, cutShort: true };
    }
    seen.add(next);
    page = await fetchPage(next);
    pages += 1;
  }
}

// A batch-wide retry restarts only failed targets whose error a retry can fix,
// and control refuses it when there is none. findRetryableFailure reads the
// batch's failed targets (the caller asks control for target_state=failed)
// until it finds one control reports as retryable. cutShort says it stopped
// after maxPages pages, or at a repeated cursor, before reading every failed
// target, so a screen can still offer the retry and let control decide.

export interface RetryableFailure {
  target: UpdateTarget | null;
  cutShort: boolean;
}

export async function findRetryableFailure(
  fetchFailedPage: (cursor: string | undefined) => Promise<UpdateBatchDetail>,
  maxPages: number = ALL_PAGES_MAX_PAGES,
): Promise<RetryableFailure> {
  const seen = new Set<string>();
  let page = await fetchFailedPage(undefined);
  let pages = 1;
  for (;;) {
    const target = page.targets.find(
      (candidate) => candidate.state === 'failed' && candidate.retryable,
    );
    if (target) {
      return { target, cutShort: false };
    }
    const next = page.next_cursor ?? null;
    if (!next) {
      return { target: null, cutShort: false };
    }
    if (pages >= maxPages || seen.has(next)) {
      return { target: null, cutShort: true };
    }
    seen.add(next);
    page = await fetchFailedPage(next);
    pages += 1;
  }
}
