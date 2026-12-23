import { useQuery } from '@tanstack/react-query';
import { apiClient, type NodeSummary, type UpdateBatchDetail } from '../api';

/**
 * The update batches that the nodes an update reaches name (§13.1, §13.12).
 * An update reaches every node that is not revoked or retired, and each such
 * node names the batch of its current update job. A revoked or retired node
 * keeps the batch it last ran, which no later update reached, so it never
 * names the current update. Each batch is listed once, in node order.
 */
export function batchesNamedByLiveNodes(nodes: readonly NodeSummary[]): string[] {
  const ids: string[] = [];
  for (const node of nodes) {
    if (node.lifecycle_state === 'revoked' || node.lifecycle_state === 'retired') {
      continue;
    }
    const id = node.update?.batch_id;
    if (id && !ids.includes(id)) {
      ids.push(id);
    }
  }
  return ids;
}

/** The batch created last; null for none. */
export function newestBatchId(
  batches: ReadonlyArray<Pick<UpdateBatchDetail, 'batch_id' | 'created_at'>>,
): string | null {
  let newest: string | null = null;
  let newestMs = Number.NEGATIVE_INFINITY;
  for (const batch of batches) {
    const ms = Date.parse(batch.created_at);
    if (newest === null || ms > newestMs) {
      newest = batch.batch_id;
      newestMs = ms;
    }
  }
  return newest;
}

export interface CurrentBatch {
  /**
   * The current update batch: undefined until it is known, null when no node
   * that an update reaches names one.
   */
  batchId: string | null | undefined;
  isLoading: boolean;
  /** Set when the nodes name several batches and one of them could not be read. */
  error: unknown;
  refetch: () => Promise<unknown>;
}

/**
 * Finds the current update batch from the node list. Nodes normally name one
 * batch; when they name several (a node can still name an older one), each is
 * read and the one created last is the current update.
 */
export function useCurrentBatchId(
  nodes: readonly NodeSummary[] | undefined,
  enabled = true,
): CurrentBatch {
  const named = nodes ? batchesNamedByLiveNodes(nodes) : undefined;
  const several = named !== undefined && named.length > 1;
  const newestQuery = useQuery({
    queryKey: ['admin', 'update-batch', 'newest', ...(named ?? [])],
    queryFn: async () =>
      newestBatchId(
        await Promise.all(
          (named ?? []).map((id) => apiClient.getUpdateBatch(id, { limit: 1 })),
        ),
      ),
    enabled: enabled && several,
  });
  let batchId: string | null | undefined;
  if (named === undefined) {
    batchId = undefined;
  } else if (!several) {
    batchId = named[0] ?? null;
  } else {
    batchId = newestQuery.data;
  }
  return {
    batchId,
    isLoading: several && newestQuery.isLoading,
    error: several ? newestQuery.error : null,
    refetch: newestQuery.refetch,
  };
}
