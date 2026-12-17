import { describe, expect, it } from 'vitest';
import { apiClient, ApiError, type UpdateJobState } from '../../api';
import { PRIMARY_BATCH_ID, SAFETY_FAILED_NODE_ID } from '../data';
import { setMockPersona, setMockUpdateTargetFailed } from '../handlers';

// The batch read takes the contract's target_state filter, as control does:
// only the targets in exactly that state come back, and the counts still
// describe the whole batch. An unknown state is refused.

describe('the mock filters update batch targets by state, as control does', () => {
  it('TestUPD02_MockBatchFiltersTargetsByState', async () => {
    setMockPersona('admin');
    const all = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID);

    const rolledBack = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID, {
      target_state: 'rolled_back',
    });
    expect(rolledBack.targets.map((t) => t.node_id)).toEqual([SAFETY_FAILED_NODE_ID]);
    expect(rolledBack.counts).toEqual(all.counts);
    expect(rolledBack.target_count).toBe(all.target_count);
    expect(rolledBack.next_cursor).toBeNull();

    const noneFailed = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID, {
      target_state: 'failed',
    });
    expect(noneFailed.targets).toEqual([]);
    expect(noneFailed.counts).toEqual(all.counts);

    setMockUpdateTargetFailed(SAFETY_FAILED_NODE_ID, { retryable: true });
    const failed = await apiClient.getUpdateBatch(PRIMARY_BATCH_ID, {
      target_state: 'failed',
    });
    expect(failed.targets.map((t) => [t.node_id, t.retryable])).toEqual([
      [SAFETY_FAILED_NODE_ID, true],
    ]);
    expect(failed.counts.failed).toBe(1);
  });

  it('TestUPD02_MockRefusesAnUnknownTargetState', async () => {
    setMockPersona('admin');
    let refusal: unknown = null;
    try {
      await apiClient.getUpdateBatch(PRIMARY_BATCH_ID, {
        target_state: 'TEST ONLY unknown' as UpdateJobState,
      });
    } catch (err) {
      refusal = err;
    }
    expect(refusal).toBeInstanceOf(ApiError);
    expect((refusal as ApiError).status).toBe(422);
    expect((refusal as ApiError).code).toBe('VALIDATION_FAILED');
  });
});
