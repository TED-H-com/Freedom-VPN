import { describe, expect, it } from 'vitest';
import type { UpdateBatchDetail, UpdateTarget } from '../../api';
import { ALL_PAGES_MAX_PAGES } from '../allPages';
import { findRetryableFailure, readBatchTargetForNode } from '../batchTarget';

// The node page looks for its own update target in the node's batch, which
// control lists one page of targets at a time. The target can be on any page.

const NODE = 'b4fe029a-ecbf-4b1a-9ee7-de399791ae6e';
const OTHER = 'caba5aec-4b2b-432c-9512-211a7b3e96db';

function target(nodeId: string, targetId: string): UpdateTarget {
  return { node_id: nodeId, target_id: targetId } as unknown as UpdateTarget;
}

function page(
  targets: UpdateTarget[],
  nextCursor: string | null,
  releaseId = 'release-of-page',
): UpdateBatchDetail {
  return {
    release_id: releaseId,
    targets,
    next_cursor: nextCursor,
  } as unknown as UpdateBatchDetail;
}

function servePages(pages: Record<string, UpdateBatchDetail>) {
  const asked: Array<string | undefined> = [];
  const fetchPage = (cursor: string | undefined): Promise<UpdateBatchDetail> => {
    asked.push(cursor);
    const found = pages[cursor ?? ''];
    if (!found) {
      throw new Error(`no page for ${String(cursor)}`);
    }
    return Promise.resolve(found);
  };
  return { asked, fetchPage };
}

describe('readBatchTargetForNode', () => {
  it('TestUPD02_TargetOnTheFirstPageReadsNoMorePages', async () => {
    const { asked, fetchPage } = servePages({
      '': page([target(OTHER, 't1'), target(NODE, 't2')], 'c1'),
    });
    const read = await readBatchTargetForNode(fetchPage, NODE);
    expect(read.target?.target_id).toBe('t2');
    expect(read.cutShort).toBe(false);
    expect(asked).toEqual([undefined]);
  });

  it('TestUPD02_TargetOnALaterPageIsFoundAndBatchFieldsComeFromTheFirst', async () => {
    const { asked, fetchPage } = servePages({
      '': page([target(OTHER, 't1')], 'c1', 'first-release'),
      c1: page([target(OTHER, 't3')], 'c2', 'second-release'),
      c2: page([target(NODE, 't9')], null, 'third-release'),
    });
    const read = await readBatchTargetForNode(fetchPage, NODE);
    expect(read.target?.target_id).toBe('t9');
    expect(read.batch.release_id).toBe('first-release');
    expect(read.cutShort).toBe(false);
    expect(asked).toEqual([undefined, 'c1', 'c2']);
  });

  it('TestUPD02_BatchWithoutTheNodeEndsWithNoTargetAndIsNotCutShort', async () => {
    const { fetchPage } = servePages({
      '': page([target(OTHER, 't1')], 'c1'),
      c1: page([], null),
    });
    const read = await readBatchTargetForNode(fetchPage, NODE);
    expect(read.target).toBeNull();
    expect(read.cutShort).toBe(false);
  });

  it('TestUPD02_SearchStopsAtThePageLimitAndSaysItWasCutShort', async () => {
    const pages: Record<string, UpdateBatchDetail> = {
      '': page([target(OTHER, 't0')], 'c1'),
    };
    for (let i = 1; i <= ALL_PAGES_MAX_PAGES + 5; i += 1) {
      pages[`c${i}`] = page([target(OTHER, `t${i}`)], `c${i + 1}`);
    }
    const { asked, fetchPage } = servePages(pages);
    const read = await readBatchTargetForNode(fetchPage, NODE);
    expect(read.target).toBeNull();
    expect(read.cutShort).toBe(true);
    expect(asked).toHaveLength(ALL_PAGES_MAX_PAGES);
  });

  it('TestUPD02_SearchStopsWhenControlRepeatsACursor', async () => {
    const { asked, fetchPage } = servePages({
      '': page([target(OTHER, 't1')], 'c1'),
      c1: page([target(OTHER, 't2')], 'c1'),
    });
    const read = await readBatchTargetForNode(fetchPage, NODE);
    expect(read.target).toBeNull();
    expect(read.cutShort).toBe(true);
    expect(asked).toEqual([undefined, 'c1']);
  });
});

// The fleet page offers a batch-wide retry only when control would retry at
// least one failed target. It reads the batch's failed targets (target_state
// failed) one page at a time until it finds one control reports as retryable.

function failedTarget(nodeId: string, retryable: boolean): UpdateTarget {
  return {
    node_id: nodeId,
    target_id: `target-of-${nodeId}`,
    state: 'failed',
    retryable,
  } as unknown as UpdateTarget;
}

describe('findRetryableFailure', () => {
  it('TestUPD02_RetryableFailureOnTheFirstPageReadsNoMorePages', async () => {
    const { asked, fetchPage } = servePages({
      '': page([failedTarget(OTHER, false), failedTarget(NODE, true)], 'c1'),
    });
    const found = await findRetryableFailure(fetchPage);
    expect(found.target?.node_id).toBe(NODE);
    expect(found.cutShort).toBe(false);
    expect(asked).toEqual([undefined]);
  });

  it('TestUPD02_RetryableFailureOnALaterPageIsFound', async () => {
    const { asked, fetchPage } = servePages({
      '': page([failedTarget(OTHER, false)], 'c1'),
      c1: page([failedTarget(NODE, true)], null),
    });
    const found = await findRetryableFailure(fetchPage);
    expect(found.target?.node_id).toBe(NODE);
    expect(asked).toEqual([undefined, 'c1']);
  });

  it('TestUPD02_FailuresNoRetryCanFixEndWithNoTarget', async () => {
    const { fetchPage } = servePages({
      '': page([failedTarget(OTHER, false)], 'c1'),
      c1: page([failedTarget(NODE, false)], null),
    });
    const found = await findRetryableFailure(fetchPage);
    expect(found.target).toBeNull();
    expect(found.cutShort).toBe(false);
  });

  it('TestUPD02_OnlyAFailedTargetCountsAsRetryable', async () => {
    const rolledBack = {
      ...failedTarget(NODE, true),
      state: 'rolled_back',
    } as unknown as UpdateTarget;
    const { fetchPage } = servePages({ '': page([rolledBack], null) });
    expect((await findRetryableFailure(fetchPage)).target).toBeNull();
  });

  it('TestUPD02_RetryableSearchStopsAtThePageLimitAndSaysItWasCutShort', async () => {
    const pages: Record<string, UpdateBatchDetail> = {};
    for (let i = 0; i <= ALL_PAGES_MAX_PAGES; i += 1) {
      pages[i === 0 ? '' : `c${i}`] = page([failedTarget(OTHER, false)], `c${i + 1}`);
    }
    const { asked, fetchPage } = servePages(pages);
    const found = await findRetryableFailure(fetchPage);
    expect(found.target).toBeNull();
    expect(found.cutShort).toBe(true);
    expect(asked).toHaveLength(ALL_PAGES_MAX_PAGES);
  });

  it('TestUPD02_RetryableSearchStopsWhenControlRepeatsACursor', async () => {
    const { asked, fetchPage } = servePages({
      '': page([failedTarget(OTHER, false)], 'c1'),
      c1: page([failedTarget(OTHER, false)], 'c1'),
    });
    const found = await findRetryableFailure(fetchPage);
    expect(found.target).toBeNull();
    expect(found.cutShort).toBe(true);
    expect(asked).toEqual([undefined, 'c1']);
  });
});
