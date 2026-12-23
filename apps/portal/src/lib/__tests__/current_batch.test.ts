import { describe, expect, it } from 'vitest';
import type { NodeSummary } from '../../api';
import { batchesNamedByLiveNodes, newestBatchId } from '../currentBatch';

// §13.1, §13.12: an update reaches every node that is not revoked or retired,
// and each such node names the batch of its current update job. A revoked or
// retired node keeps naming the batch it last ran, which is not the current
// update. When the nodes name several batches, the one created last is.

const OLD = '00000000-0000-4000-8000-0000000000b1';
const NEW = '00000000-0000-4000-8000-0000000000b2';

function node(
  lifecycle: NodeSummary['lifecycle_state'],
  batchId: string | null,
): NodeSummary {
  return {
    lifecycle_state: lifecycle,
    update: batchId === null ? null : { batch_id: batchId },
  } as unknown as NodeSummary;
}

describe('the batches the nodes an update reaches name (§13.12)', () => {
  it('TestUPD01_ARevokedOrRetiredNodesBatchIsLeftOut', () => {
    expect(
      batchesNamedByLiveNodes([
        node('revoked', OLD),
        node('retired', OLD),
        node('registered', NEW),
      ]),
    ).toEqual([NEW]);
  });

  it('TestUPD01_EachBatchIsNamedOnceInNodeOrder', () => {
    expect(
      batchesNamedByLiveNodes([
        node('registered', OLD),
        node('enrolling', null),
        node('registered', NEW),
        node('registered', OLD),
      ]),
    ).toEqual([OLD, NEW]);
  });

  it('TestUPD01_NoLiveNodeNamingABatchNamesNone', () => {
    expect(
      batchesNamedByLiveNodes([node('revoked', OLD), node('registered', null)]),
    ).toEqual([]);
    expect(batchesNamedByLiveNodes([])).toEqual([]);
  });
});

describe('the newest of several batches (§13.12)', () => {
  it('TestUPD01_TheBatchCreatedLastIsTheCurrentUpdate', () => {
    const older = { batch_id: OLD, created_at: '2026-10-28T14:05:00Z' };
    const newer = { batch_id: NEW, created_at: '2026-11-02T09:00:00Z' };
    expect(newestBatchId([older, newer])).toBe(NEW);
    expect(newestBatchId([newer, older])).toBe(NEW);
  });

  it('TestUPD01_NoBatchesIsNone', () => {
    expect(newestBatchId([])).toBeNull();
  });
});
