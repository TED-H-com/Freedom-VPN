import { describe, expect, it } from 'vitest';
import type { UpdateBatchDetail, UpdateTarget } from '../../api';
import { ALL_PAGES_MAX_PAGES } from '../allPages';
import { readBatchTargetForNode } from '../batchTarget';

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
