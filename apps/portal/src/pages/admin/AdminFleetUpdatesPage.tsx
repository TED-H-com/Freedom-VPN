import React, { useEffect, useRef, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  answerEndsAction,
  apiClient,
  ApiError,
  createUuidV4,
  extractTargetRollbackHealth,
  type OperationResource,
  type ReleaseRegisterRequest,
  type UpdateBatchCreateRequest,
  type UpdateHealth,
  type UpdateTargetWithResult,
} from '../../api';
import { getUserErrorMessage, isKnownErrorCode } from '../../api/errors';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PageNumber } from '../../components/common/PageNumber';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import {
  type CursorPage,
  listCutShort,
  pageQuery,
  readAllPages,
} from '../../lib/allPages';
import { computeVerifiedSuccessCount, sumBatchBuckets } from '../../lib/batch';
import { findRetryableFailure } from '../../lib/batchTarget';
import { useCurrentBatchId } from '../../lib/currentBatch';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { MOCK_TOOLS_ENABLED } from '../../lib/mockTools';
import { architectureLabel } from '../../lib/nodeStateWords';
import { releaseName, releaseNames } from '../../lib/policyWords';
import {
  releaseSupportLabel,
  releaseVerificationLabel,
  updateBatchStateLabel,
  updateHealthCheckLabel,
  updateHealthResultLabel,
  updateJobStateFilter,
  updateStateLabel,
  UPDATE_JOB_STATES,
} from '../../lib/updateWords';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';

const MOCK_FALLBACK_RELEASE_ID = MOCK_TOOLS_ENABLED
  ? '6d2797d0-b9a5-4724-96af-9b3039d351b1'
  : '';

const UPDATE_HEALTH_CHECK_KEYS: ReadonlyArray<keyof UpdateHealth> = [
  'processes',
  'identity_and_state',
  'internet_only',
  'dns_policy',
  'tunnel_probe',
];

// Shared with enrollment in the lazy admin routes. Remember the cursors
// consumed by the bounded read so even a loop across its boundary can be
// retried from the start without appending duplicate rows.
export function useContinuableList<R extends CursorPage>(
  key: readonly string[],
  fetchPage: (cursor: string | undefined) => Promise<R>,
) {
  const client = useQueryClient();
  const queryKey = [...key, 'continuation'];
  const query = useQuery({
    queryKey,
    queryFn: async () => {
      const cursors: string[] = [];
      const page = await readAllPages((cursor) => {
        if (cursor) cursors.push(cursor);
        return fetchPage(cursor);
      });
      return { ...page, cursors };
    },
  });
  const [loading, setLoading] = useState(false);
  const [failure, setFailure] = useState<{ source: R; error: unknown } | null>(null);
  const { data } = query;
  const next = data?.next_cursor;
  const restart = Boolean(next && data?.cursors.includes(next));
  const loadMore = async () => {
    if (!next || !data || loading || query.isFetching) return;
    setFailure(null);
    if (restart) {
      await query.refetch();
      return;
    }
    setLoading(true);
    try {
      const page = await fetchPage(next);
      // A refresh while this page was in flight supersedes its cursor.
      client.setQueryData(queryKey, (current: typeof data | undefined) =>
        current === data
          ? {
              ...data,
              items: [...data.items, ...page.items],
              next_cursor: page.next_cursor,
              cursors: [...data.cursors, next],
            }
          : current,
      );
    } catch (error) {
      setFailure({ source: data, error });
    } finally {
      setLoading(false);
    }
  };
  const moreError = failure?.source === data ? failure?.error : null;
  return {
    data,
    incomplete: listCutShort(data),
    restart,
    loadMore,
    isLoading: query.isLoading,
    isFetching: query.isFetching || loading,
    error: query.error ?? moreError,
    refetch: moreError ? loadMore : query.refetch,
  };
}

function verificationPending(operation: OperationResource | null): boolean {
  return operation?.status === 'pending' || operation?.status === 'running';
}

export function AdminFleetUpdatesPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const { session } = useSession();
  // Each state, check and result in words; a code the portal does not know
  // shows as control reports it.
  const inWords = (label: ReturnType<typeof updateStateLabel>, code: string): string =>
    label ? t(label) : code;
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  // The targets table shows one state when the address names one
  // (?target_state=failed), so a link can open the nodes it is about; a value
  // that is not an update state shows every node.
  const targetState = updateJobStateFilter(searchParams.get('target_state'));
  const setTargetStateFilter = (value: string): void => {
    const next = new URLSearchParams(searchParams);
    const state = updateJobStateFilter(value);
    if (state) {
      next.set('target_state', state);
    } else {
      next.delete('target_state');
    }
    setSearchParams(next, { replace: true });
  };

  const initialBatchId = searchParams.get('batch_id') ?? '';
  const [activeBatchId, setActiveBatchId] = useState<string>(initialBatchId);
  const [batchLookupInput, setBatchLookupInput] = useState<string>(initialBatchId);
  const [selectedTargetNodeId, setSelectedTargetNodeId] = useState<string>('');
  // Target pages belong to one batch, one state filter and one address: a
  // change of any of them starts again from the first page.
  const targetsPagingKey = `${location.key} ${activeBatchId}`;
  const [targetsPaging, setTargetsPaging] = useState<{
    key: string;
    cursor?: string;
    history: Array<string | undefined>;
  }>({ key: '', history: [] });
  const onThesePages = targetsPaging.key === targetsPagingKey;
  const targetsCursor = onThesePages ? targetsPaging.cursor : undefined;
  const targetsCursorHistory = onThesePages ? targetsPaging.history : [];
  const firstTargetsPage = (): void => setTargetsPaging({ key: '', history: [] });

  const [selectedReleaseId, setSelectedReleaseId] = useState('');
  const [acceptedNotice, setAcceptedNotice] = useState(false);
  // Starting and retrying an update are audited with the operator's own reason.
  const [runReason, setRunReason] = useState('');
  const [runReasonMissing, setRunReasonMissing] = useState(false);
  const [submittingBatch, setSubmittingBatch] = useState(false);
  const pendingBatches = useRef(
    new Map<string, { body: UpdateBatchCreateRequest; actionId: string }>(),
  );
  const [retryReason, setRetryReason] = useState('');
  const [retryReasonMissing, setRetryReasonMissing] = useState(false);
  const [retryOperation, setRetryOperation] = useState<OperationResource | null>(null);
  const [error, setError] = useState<unknown>(null);

  // The operator types the address of their own signed manifest.
  const [manifestUrl, setManifestUrl] = useState('');
  const [manifestEnvelopeJson, setManifestEnvelopeJson] = useState('');
  const [manifestJsonInvalid, setManifestJsonInvalid] = useState(false);
  const [registerSuccess, setRegisterSuccess] = useState<string | null>(null);
  const [registerOperation, setRegisterOperation] = useState<OperationResource | null>(
    null,
  );
  const [registering, setRegistering] = useState(false);
  const verifying = verificationPending(registerOperation);

  const releasesQuery = useContinuableList(['admin', 'releases'], (cursor) =>
    apiClient.listReleases(pageQuery(cursor)),
  );

  // One list serves both the count and discovery. A missing page can
  // contain a live node or a newer batch than all the ones read so far.
  const nodesQuery = useContinuableList(
    ['admin', 'nodes', 'all', 'update-reach'],
    (cursor) => apiClient.listNodes(pageQuery(cursor)),
  );
  const allNodes =
    nodesQuery.incomplete || nodesQuery.error ? undefined : nodesQuery.data?.items;
  const currentBatch = useCurrentBatchId(allNodes, !activeBatchId);

  const batchQuery = useQuery({
    queryKey: [
      'admin',
      'update-batch',
      activeBatchId,
      targetState ?? 'all',
      targetsCursor,
    ],
    queryFn: () =>
      apiClient.getUpdateBatch(activeBatchId, {
        cursor: targetsCursor,
        target_state: targetState,
      }),
    enabled: Boolean(activeBatchId),
    // Another page or state of the same batch keeps the batch on screen while
    // it loads, so the filter and the page buttons do not vanish under the
    // operator; another batch starts empty.
    placeholderData: (previous, previousQuery) =>
      previousQuery?.queryKey[2] === activeBatchId ? previous : undefined,
  });

  // A batch-wide retry restarts only failed nodes whose error a retry can fix,
  // and control refuses it when there is none. The page asks control for the
  // batch's failed nodes and offers the retry only when one can be retried.
  const failedInBatch = batchQuery.data?.counts.failed ?? 0;
  const retryableFailureQuery = useQuery({
    queryKey: ['admin', 'update-batch', activeBatchId, 'retryable-failure'],
    queryFn: () =>
      findRetryableFailure((cursor) =>
        apiClient.getUpdateBatch(activeBatchId, {
          ...pageQuery(cursor),
          target_state: 'failed',
        }),
      ),
    enabled: Boolean(activeBatchId) && failedInBatch > 0,
  });

  useEffect(() => {
    const discovered = currentBatch.batchId;
    if (!activeBatchId && discovered) {
      setActiveBatchId(discovered);
      setBatchLookupInput(discovered);
    }
  }, [activeBatchId, currentBatch.batchId]);

  useEffect(() => {
    const items = releasesQuery.data?.items ?? [];
    if (!selectedReleaseId) {
      // Only an approved release can be rolled out.
      const approved =
        items.find(
          (r) =>
            r.release_id === MOCK_FALLBACK_RELEASE_ID && r.support_state === 'approved',
        ) ?? items.find((r) => r.support_state === 'approved');
      if (approved) {
        setSelectedReleaseId(approved.release_id);
      }
    }
  }, [releasesQuery.data, selectedReleaseId]);

  if (releasesQuery.error) {
    return (
      <div data-testid="admin-fleet-updates-page">
        <PageLoadFailed
          title={t('nav.admin.updates')}
          error={releasesQuery.error}
          testId="admin-updates-error"
          onRetry={loadRetry(releasesQuery.error, releasesQuery.refetch)}
        />
      </div>
    );
  }

  if (
    releasesQuery.isLoading ||
    !releasesQuery.data ||
    // A batch just found among the nodes opens on the next render.
    (!activeBatchId &&
      (nodesQuery.isLoading ||
        currentBatch.isLoading ||
        Boolean(currentBatch.batchId))) ||
    (Boolean(activeBatchId) && batchQuery.isLoading)
  ) {
    return (
      <div className="card" role="status">
        {t('admin.updates.loading')}
      </div>
    );
  }

  const releases = releasesQuery.data.items;
  const fleet = releasesQuery.data.fleet;
  // Each architecture in words; one the portal does not know keeps its code.
  const architectureWords = (codes: readonly string[]): string =>
    codes.map((code) => inWords(architectureLabel(code), code)).join(', ');
  const batch = batchQuery.data ?? null;
  const selectedTarget =
    batch?.targets.find((target) => target.node_id === selectedTargetNodeId) ??
    batch?.targets[0] ??
    null;

  const approvedReleases = releases.filter((r) => r.support_state === 'approved');
  // A refresh starts at the first page. Never silently retarget a retry
  // when the operator's release is on a later page or lost approval.
  const selectedRelease = selectedReleaseId
    ? approvedReleases.find((r) => r.release_id === selectedReleaseId)
    : approvedReleases[0];
  // What control reports for the fleet, named by version where the release
  // list has the release.
  const fleetDefaultName =
    fleet.fleet_default_release_id === null
      ? t('common.none')
      : releaseName(fleet.fleet_default_release_id, releases);
  const servingNames =
    fleet.serving_release_ids.length > 0
      ? releaseNames(fleet.serving_release_ids, releases).join(', ')
      : t('common.none');
  // The nodes an update reaches now: every node that is not revoked or retired,
  // whatever its connection or publication (§13.1).
  const reachedNodeCount = allNodes?.filter(
    (n) => n.lifecycle_state !== 'revoked' && n.lifecycle_state !== 'retired',
  ).length;

  // With no batch named, a failed node read means the page cannot tell whether
  // an update is already running, and so does a failed read of the batches the
  // nodes name when they name several.
  const nodeReadFailed = Boolean(nodesQuery.error);
  const discoveryUnreadable =
    !activeBatchId && (nodeReadFailed || Boolean(currentBatch.error));
  const discoveryError = nodeReadFailed ? nodesQuery.error : currentBatch.error;
  const discoveryRefetch = nodeReadFailed ? nodesQuery.refetch : currentBatch.refetch;
  // With no batch named and no node an update reaches naming one, no update is
  // running: the page says so rather than leaving the space under the lookup
  // empty.
  const noBatchRunning = !activeBatchId && currentBatch.batchId === null;

  // Offer the retry when control reports a failed node it would retry. When
  // the check could not finish (it failed, or stopped before reading every
  // failed node), still offer it and let control decide.
  const retryableFailure = retryableFailureQuery.data;
  const retryOffer: 'offer' | 'noneFailed' | 'notAllowed' | 'checking' =
    failedInBatch === 0
      ? 'noneFailed'
      : retryableFailure
        ? retryableFailure.target || retryableFailure.cutShort
          ? 'offer'
          : 'notAllowed'
        : retryableFailureQuery.error
          ? 'offer'
          : 'checking';

  const bucketSum = batch ? sumBatchBuckets(batch.counts) : 0;
  const verifiedSuccess = batch ? computeVerifiedSuccessCount(batch.counts) : 0;

  const handleRunAllUpdate = async () => {
    setError(null);
    const runReasonText = runReason.trim();
    setRunReasonMissing(runReasonText === '');
    if (submittingBatch || !selectedRelease || runReasonText === '') {
      return;
    }
    // A refresh can already reflect a batch whose answer was lost. Replay
    // the original generation until control answers this command (§14.5).
    const command = JSON.stringify([selectedRelease.release_id, runReasonText]);
    const { body, actionId } = pendingBatches.current.get(command) ?? {
      actionId: `update-batch:${createUuidV4()}`,
      body: {
        release_id: selectedRelease.release_id,
        scope: 'all_nodes' as const,
        expected_generation: fleet.generation,
        set_fleet_default: true as const,
        reason: runReasonText,
      },
    };
    pendingBatches.current.set(command, { body, actionId });
    const finishCommand = () => {
      pendingBatches.current.delete(command);
      apiClient.idempotencyStore.clear(actionId);
    };
    setSubmittingBatch(true);
    setAcceptedNotice(false);
    try {
      const created = await apiClient.createUpdateBatch(body, actionId);
      if (!created?.batch_id) throw new Error('Missing batch receipt');
      finishCommand();
      setAcceptedNotice(true);
      setRunReason('');
      setActiveBatchId(created.batch_id);
      setBatchLookupInput(created.batch_id);
      firstTargetsPage();
      await queryClient.invalidateQueries({ queryKey: ['admin', 'releases'] });
      await queryClient.invalidateQueries({
        queryKey: ['admin', 'update-batch'],
      });
    } catch (err) {
      if (err instanceof ApiError && answerEndsAction(err.status)) finishCommand();
      setError(err);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'releases'] });
    } finally {
      setSubmittingBatch(false);
    }
  };

  const handleRetryFailed = async () => {
    if (!batch) return;
    setError(null);
    const retryReasonText = retryReason.trim();
    setRetryReasonMissing(retryReasonText === '');
    if (retryReasonText === '') {
      return;
    }
    try {
      const op = await apiClient.retryUpdateBatch(batch.batch_id, {
        reason: retryReasonText,
      });
      setRetryOperation(op);
      setRetryReason('');
      await queryClient.invalidateQueries({
        queryKey: ['admin', 'update-batch', batch.batch_id],
      });
    } catch (err) {
      setError(err);
    }
  };

  const handleRegisterRelease = async (e: React.FormEvent) => {
    e.preventDefault();
    if (registering || verifying) return;
    setError(null);
    setRegisterSuccess(null);
    setRegisterOperation(null);
    setManifestJsonInvalid(false);
    let parsedManifest: ReleaseRegisterRequest['manifest'];
    try {
      parsedManifest = JSON.parse(
        manifestEnvelopeJson,
      ) as ReleaseRegisterRequest['manifest'];
    } catch {
      // Say what is wrong in words, not the parser's own message.
      setManifestJsonInvalid(true);
      return;
    }
    setRegistering(true);
    try {
      const registered = await apiClient.registerRelease({
        manifest_url: manifestUrl.trim(),
        manifest: parsedManifest,
      });
      setManifestEnvelopeJson('');
      if ('release_id' in registered) {
        setRegisterSuccess(registered.product_version || registered.release_id);
      } else {
        setRegisterOperation(registered);
        // Polling refreshes the list on completion. A replay can already be terminal.
        if (verificationPending(registered)) return;
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'releases'] });
    } catch (err) {
      setError(err);
    } finally {
      setRegistering(false);
    }
  };

  return (
    <div data-testid="admin-fleet-updates-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.updates')}</h1>
          <p className="page-subtitle">{t('admin.updates.subtitle')}</p>
        </div>
        <div style={{ display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
          <span className="badge badge-info mono" data-testid="fleet-default-release">
            {t('admin.updates.currentFleetDefault', { release: fleetDefaultName })}
          </span>
          <span className="badge badge-neutral mono" data-testid="min-serving-version">
            {t('admin.updates.servingReleases', { versions: servingNames })}
          </span>
        </div>
      </div>

      <ApiErrorAlert
        error={error ?? batchQuery.error}
        testId="admin-updates-action-error"
        onRetry={
          error == null ? loadRetry(batchQuery.error, batchQuery.refetch) : undefined
        }
      />

      {discoveryUnreadable && (
        <div data-testid="admin-updates-discovery-failed">
          <p className="text-muted" style={{ fontSize: '0.85rem' }}>
            {t('admin.updates.discoveryFailed')}
          </p>
          <ApiErrorAlert
            error={discoveryError}
            testId="admin-updates-discovery-error"
            onRetry={loadRetry(discoveryError, discoveryRefetch)}
          />
        </div>
      )}

      <OperationBanner
        operation={retryOperation}
        onDismiss={() => setRetryOperation(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'update-batch'] });
        }}
      />

      {acceptedNotice && (
        <div
          className="alert alert-info"
          role="status"
          data-testid="update-batch-accepted-banner"
        >
          {t('admin.updates.acceptedBanner')}
        </div>
      )}

      {/* One-action Update all nodes control (§13.12, UPD01) */}
      <section className="card">
        <div data-testid="update-reach">
          <p data-testid="update-reach-count">
            {reachedNodeCount !== undefined
              ? t('admin.updates.reachCount', { count: reachedNodeCount })
              : nodesQuery.incomplete
                ? t('admin.updates.reachIncomplete')
                : nodesQuery.error
                  ? t('admin.updates.reachUnknown')
                  : t('admin.updates.reachCounting')}
          </p>
          {nodesQuery.incomplete && (
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="update-nodes-more"
              disabled={nodesQuery.isFetching}
              onClick={() => void nodesQuery.loadMore()}
            >
              {t(
                nodesQuery.restart || nodesQuery.error
                  ? 'common.retry'
                  : 'admin.updates.moreNodes',
              )}
            </button>
          )}
          <p>{t('admin.updates.reachScope')}</p>
          <p data-testid="update-keeps">{t('admin.updates.keeps')}</p>
        </div>
        <div className="form-grid" style={{ alignItems: 'end' }}>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="target-release-select">
              {t('admin.updates.selectReleaseLabel')}
            </label>
            <select
              id="target-release-select"
              data-testid="target-release-select"
              value={selectedRelease?.release_id ?? ''}
              disabled={approvedReleases.length === 0}
              onChange={(e) => setSelectedReleaseId(e.target.value)}
            >
              {!selectedRelease && approvedReleases.length > 0 && (
                <option value="" disabled>
                  {t('admin.updates.selectReleaseLabel')}
                </option>
              )}
              {approvedReleases.map((rel) => (
                <option key={rel.release_id} value={rel.release_id}>
                  {t('admin.updates.releaseOption', {
                    version: String(rel.product_version),
                    sequence: String(rel.release_sequence),
                    arch: architectureWords(rel.architectures),
                  })}
                </option>
              ))}
            </select>
            {releasesQuery.incomplete && (
              <div>
                <p>{t('admin.updates.releasesIncomplete')}</p>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="update-releases-more"
                  disabled={releasesQuery.isFetching}
                  onClick={() => void releasesQuery.loadMore()}
                >
                  {t(
                    releasesQuery.restart ? 'common.retry' : 'admin.updates.moreReleases',
                  )}
                </button>
              </div>
            )}
            {approvedReleases.length === 0 && !releasesQuery.incomplete && (
              <p
                data-testid="no-approved-release-note"
                style={{ color: 'var(--text-muted)' }}
              >
                {t('admin.updates.noApprovedRelease')}
              </p>
            )}
          </div>

          <div>
            {selectedRelease?.compatibility.requires_service_restart ? (
              <span className="badge badge-warning">
                {t('admin.updates.restartRequiredYes')}
              </span>
            ) : (
              <span className="badge badge-success">
                {t('admin.updates.restartRequiredNo')}
              </span>
            )}
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="run-update-reason-input">
              {t('admin.updates.runReasonLabel')}
            </label>
            <input
              id="run-update-reason-input"
              data-testid="run-update-reason-input"
              value={runReason}
              aria-required="true"
              aria-invalid={runReasonMissing}
              onChange={(e) => setRunReason(e.target.value)}
            />
            <ReasonRequired show={runReasonMissing} testId="run-update-reason-required" />
          </div>

          <div>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="run-all-nodes-update-btn"
              disabled={submittingBatch || !selectedRelease}
              onClick={() => void handleRunAllUpdate()}
            >
              {t('admin.updates.runAllBtn')}
            </button>
          </div>
        </div>

        <div
          className="form-grid"
          style={{
            alignItems: 'end',
            marginTop: '1rem',
            paddingTop: '0.75rem',
            borderTop: '1px solid var(--color-border)',
          }}
        >
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="batch-id-lookup-input">
              {t('admin.updates.batchLookupLabel')}
            </label>
            <input
              id="batch-id-lookup-input"
              data-testid="batch-id-lookup-input"
              className="mono"
              value={batchLookupInput}
              placeholder={t('admin.updates.batchLookupPlaceholder')}
              onChange={(e) => setBatchLookupInput(e.target.value)}
            />
          </div>
          <div>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="load-batch-btn"
              onClick={() => {
                const next = batchLookupInput.trim();
                setActiveBatchId(next);
                firstTargetsPage();
                if (next) {
                  setSearchParams({ batch_id: next });
                } else {
                  setSearchParams({});
                }
              }}
            >
              {t('admin.updates.loadBatchBtn')}
            </button>
          </div>
        </div>
      </section>

      {noBatchRunning && (
        <section className="card" data-testid="admin-updates-no-batch">
          <p className="text-muted" style={{ margin: 0 }}>
            {t('admin.updates.noBatchSelected')}
          </p>
        </section>
      )}

      {/* Batch Progress & 12 Mutually Exclusive Buckets (§13.12) */}
      {batch && (
        <section className="card" data-testid="update-batch-progress-card">
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: '0.75rem',
              marginBottom: '1rem',
            }}
          >
            <div>
              <h2>{t('admin.updates.batchTitle')}</h2>
              <div style={{ fontSize: '0.85rem', color: 'var(--color-text-muted)' }}>
                <span data-testid="batch-release">
                  {t('admin.updates.batchRelease', {
                    release: releaseName(batch.release_id, releases),
                  })}
                </span>{' '}
                ·{' '}
                {t('admin.updates.batchStateLabel', {
                  state: inWords(updateBatchStateLabel(batch.state), batch.state),
                })}{' '}
                · {t('admin.updates.targetCountLabel', { count: batch.target_count })} ·{' '}
                <span className="mono" data-testid="bucket-sum-check">
                  {t('admin.updates.bucketSumCheck', {
                    sum: bucketSum,
                    targetCount: batch.target_count,
                  })}
                </span>
              </div>
              <div
                style={{
                  fontSize: '0.85rem',
                  color: 'var(--color-text-muted)',
                  marginTop: '0.35rem',
                }}
                data-testid="batch-details"
              >
                <div data-testid="batch-started">
                  {batch.created_by === session?.admin_id
                    ? t('admin.updates.batchStartedByYou', {
                        time: formatLocaleWithUtc(batch.created_at, locale),
                      })
                    : t('admin.updates.batchStartedBy', {
                        time: formatLocaleWithUtc(batch.created_at, locale),
                        admin: batch.created_by,
                      })}
                </div>
                <div data-testid="batch-reason">
                  {batch.reason.trim()
                    ? t('admin.updates.batchReason', { reason: batch.reason })
                    : t('admin.updates.batchNoReason')}
                </div>
                <div data-testid="batch-restart">
                  {t(
                    batch.requires_service_restart
                      ? 'admin.updates.restartRequiredYes'
                      : 'admin.updates.restartRequiredNo',
                  )}
                </div>
                <div data-testid="batch-updated-at">
                  {t('admin.updates.batchUpdatedAt', {
                    time: formatLocaleWithUtc(batch.updated_at, locale),
                  })}
                </div>
                <div className="mono" data-testid="batch-id">
                  {t('admin.updates.batchId', { id: batch.batch_id })}
                </div>
              </div>
            </div>

            {retryOffer === 'offer' ? (
              <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'end' }}>
                <div className="form-group" style={{ marginBottom: 0 }}>
                  <label htmlFor="retry-update-reason-input">
                    {t('admin.updates.retryReasonLabel')}
                  </label>
                  <input
                    id="retry-update-reason-input"
                    data-testid="retry-update-reason-input"
                    value={retryReason}
                    aria-required="true"
                    aria-invalid={retryReasonMissing}
                    onChange={(e) => setRetryReason(e.target.value)}
                  />
                  <ReasonRequired
                    show={retryReasonMissing}
                    testId="retry-update-reason-required"
                  />
                </div>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="retry-failed-targets-btn"
                  onClick={() => void handleRetryFailed()}
                >
                  {t('admin.updates.retryFailedBtn')}
                </button>
              </div>
            ) : (
              <p
                className="text-muted"
                data-testid="retry-failed-unavailable"
                role={retryOffer === 'checking' ? 'status' : undefined}
                style={{ margin: 0, maxWidth: '24rem', fontSize: '0.85rem' }}
              >
                {t(
                  retryOffer === 'noneFailed'
                    ? 'admin.updates.retryNoneFailed'
                    : retryOffer === 'notAllowed'
                      ? 'admin.updates.retryNotAllowed'
                      : 'admin.updates.retryChecking',
                )}
              </p>
            )}
          </div>

          <div
            className="alert alert-success"
            data-testid="verified-success-summary"
            style={{ marginBottom: '1rem' }}
          >
            {t('admin.updates.verifiedSuccessLabel', { count: verifiedSuccess })}
          </div>

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))',
              gap: '0.5rem',
              marginBottom: '1.25rem',
            }}
            data-testid="batch-bucket-grid"
          >
            {Object.entries(batch.counts).map(([bucketName, count]) => (
              <div
                key={bucketName}
                style={{
                  padding: '0.5rem 0.75rem',
                  border: '1px solid var(--color-border)',
                  borderRadius: 'var(--radius-sm)',
                  background: count > 0 ? 'var(--bg-page)' : 'var(--bg-surface)',
                }}
                data-testid={`bucket-${bucketName}`}
              >
                <div style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}>
                  {inWords(updateStateLabel(bucketName), bucketName)}
                </div>
                <div style={{ fontSize: '1.15rem', fontWeight: 700 }}>{count}</div>
              </div>
            ))}
          </div>

          <div className="form-group" style={{ maxWidth: '22rem' }}>
            <label htmlFor="batch-target-state-filter">
              {t('admin.updates.filter.targetState')}
            </label>
            <select
              id="batch-target-state-filter"
              data-testid="batch-target-state-filter"
              value={targetState ?? 'all'}
              onChange={(e) => setTargetStateFilter(e.target.value)}
            >
              <option value="all">{t('admin.updates.filter.allTargets')}</option>
              {UPDATE_JOB_STATES.map((state) => (
                <option key={state} value={state}>
                  {inWords(updateStateLabel(state), state)}
                </option>
              ))}
            </select>
          </div>

          {targetState && (
            <p className="text-muted" data-testid="batch-targets-filter-note">
              {t('admin.updates.filter.note', {
                state: inWords(updateStateLabel(targetState), targetState),
              })}
            </p>
          )}

          {targetState &&
          batch.targets.length === 0 &&
          targetsCursorHistory.length === 0 ? (
            <p className="text-muted" data-testid="batch-targets-none-in-state">
              {t('admin.updates.filter.noneInState', {
                state: inWords(updateStateLabel(targetState), targetState),
              })}
            </p>
          ) : (
            <TableRegion
              label={
                targetState
                  ? t('admin.updates.filter.tableLabel', {
                      state: inWords(updateStateLabel(targetState), targetState),
                    })
                  : t('admin.updates.targetCountLabel', { count: batch.target_count })
              }
              testId="batch-targets-table"
            >
              <thead>
                <tr>
                  <th>{t('admin.updates.col.node')}</th>
                  <th>{t('admin.updates.col.onlineAtStart')}</th>
                  <th>{t('admin.updates.col.versions')}</th>
                  <th>{t('admin.updates.col.bucket')}</th>
                  <th>{t('admin.updates.col.policyEvidence')}</th>
                  <th>{t('admin.updates.col.error')}</th>
                  <th>{t('admin.updates.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {batch.targets.map((target) => (
                  <tr key={target.node_id} data-testid={`batch-target-${target.node_id}`}>
                    <td>
                      <div
                        style={{ fontWeight: 600 }}
                        data-testid={`target-node-name-${target.node_id}`}
                      >
                        {target.node_name ?? (
                          <span className="text-muted">{t('admin.nodes.noName')}</span>
                        )}
                      </div>
                      <div
                        className="mono"
                        style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                      >
                        {target.node_id}
                      </div>
                    </td>
                    <td>
                      <span
                        className={`badge ${
                          target.online_at_snapshot ? 'badge-info' : 'badge-warning'
                        }`}
                        data-testid={`target-online-at-start-${target.node_id}`}
                      >
                        {target.online_at_snapshot
                          ? t('admin.updates.onlineAtStart')
                          : t('admin.updates.offlineAtStart')}
                      </span>
                    </td>
                    <td
                      className="mono"
                      style={{ fontSize: '0.8rem' }}
                      data-testid={`target-versions-${target.node_id}`}
                    >
                      {target.current_release_id === null
                        ? t('common.notReported')
                        : releaseName(target.current_release_id, releases)}{' '}
                      → {releaseName(batch.release_id, releases)}
                    </td>
                    <td>
                      <div style={{ display: 'flex', gap: '0.35rem', flexWrap: 'wrap' }}>
                        <span
                          className={`badge ${
                            target.state === 'succeeded' ||
                            target.state === 'already_current'
                              ? 'badge-success'
                              : target.state === 'rolled_back' ||
                                  target.state === 'failed'
                                ? 'badge-danger'
                                : 'badge-warning'
                          }`}
                          data-testid={`target-bucket-${target.node_id}`}
                        >
                          {inWords(updateStateLabel(target.state), target.state)}
                        </span>
                        {target.needs_attention && (
                          <span
                            className="badge badge-danger"
                            data-testid={`target-needs-attention-${target.node_id}`}
                          >
                            {t('admin.updates.needsAttentionBadge')}
                          </span>
                        )}
                        {target.unconfirmed && (
                          <span
                            className="badge badge-warning"
                            data-testid={`target-unconfirmed-${target.node_id}`}
                          >
                            {t('admin.updates.unconfirmedBadge')}
                          </span>
                        )}
                      </div>
                    </td>
                    <td
                      className="mono"
                      style={{ fontSize: '0.75rem' }}
                      data-testid={`target-policy-evidence-${target.node_id}`}
                    >
                      <div
                        style={{
                          display: 'flex',
                          flexDirection: 'column',
                          gap: '0.25rem',
                        }}
                      >
                        <div data-testid={`target-policy-gen-${target.node_id}`}>
                          <span style={{ color: 'var(--color-text-muted)' }}>
                            {t('admin.updates.rowPolicyGen')}{' '}
                          </span>
                          {target.policy_generation != null ? (
                            <span className="badge badge-info">
                              {target.policy_generation}
                            </span>
                          ) : (
                            <span className="badge badge-warning">
                              {t('admin.updates.evidenceNotReported')}
                            </span>
                          )}
                        </div>
                        <div data-testid={`target-policy-refs-${target.node_id}`}>
                          <span style={{ color: 'var(--color-text-muted)' }}>
                            {t('admin.updates.rowPolicyRefs')}{' '}
                          </span>
                          {target.policy_refs != null ? (
                            <span className="badge badge-info">
                              {target.policy_refs.length > 0
                                ? target.policy_refs.join(', ')
                                : t('admin.updates.policyRefsNone')}
                            </span>
                          ) : (
                            <span className="badge badge-warning">
                              {t('admin.updates.evidenceNotReported')}
                            </span>
                          )}
                        </div>
                      </div>
                    </td>
                    <td
                      style={{ fontSize: '0.75rem' }}
                      data-testid={`target-error-${target.node_id}`}
                    >
                      <span className="mono">
                        {target.current_job?.error_code ?? t('common.none')}
                      </span>{' '}
                      (
                      {(target.last_result_at ?? target.last_observed_at)
                        ? formatLocaleWithUtc(
                            target.last_result_at ?? target.last_observed_at,
                            locale,
                          )
                        : t('admin.updates.resultPending')}
                      )
                    </td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-secondary"
                        style={{ fontSize: '0.75rem', padding: '0.25rem 0.5rem' }}
                        data-testid={`inspect-target-${target.node_id}`}
                        onClick={() => setSelectedTargetNodeId(target.node_id)}
                      >
                        {t('admin.updates.inspectTargetBtn')}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </TableRegion>
          )}

          {selectedTarget && (
            <div
              className="card"
              style={{
                marginTop: '1rem',
                background: 'var(--bg-page)',
                border: '1px solid var(--color-border)',
              }}
              data-testid="batch-target-detail-panel"
            >
              <div
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  flexWrap: 'wrap',
                  gap: '0.5rem',
                  marginBottom: '0.75rem',
                }}
              >
                <div>
                  <h3 style={{ margin: 0 }}>
                    {t('admin.updates.targetDetailTitle', {
                      hostname: selectedTarget.node_name ?? t('admin.nodes.noName'),
                    })}
                  </h3>
                  <div
                    className="mono"
                    style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                    data-testid="target-detail-node-id"
                  >
                    {t('admin.updates.targetSummary', {
                      node: String(selectedTarget.node_id),
                      generation: String(selectedTarget.generation),
                    })}{' '}
                    <span data-testid="target-detail-state">
                      {inWords(
                        updateStateLabel(selectedTarget.state),
                        selectedTarget.state,
                      )}
                    </span>
                  </div>
                </div>
                <Link
                  to={`/admin/nodes/${selectedTarget.node_id}`}
                  className="btn btn-secondary"
                  style={{ fontSize: '0.8rem' }}
                  data-testid="target-detail-node-link"
                >
                  {selectedTarget.node_name ?? t('admin.updates.openNodePage')} →
                </Link>
              </div>

              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
                  gap: '0.75rem',
                }}
              >
                <div
                  style={{
                    padding: '0.6rem 0.75rem',
                    background: 'var(--bg-surface)',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--color-border)',
                  }}
                  data-testid="target-detail-policy-gen"
                >
                  <div
                    style={{
                      fontSize: '0.75rem',
                      color: 'var(--color-text-muted)',
                      marginBottom: '0.25rem',
                    }}
                  >
                    {t('admin.updates.targetDetailPolicyGenLabel')}
                  </div>
                  <div className="mono">
                    {selectedTarget.policy_generation != null ? (
                      <span className="badge badge-info">
                        {selectedTarget.policy_generation}
                      </span>
                    ) : (
                      <span className="badge badge-warning">
                        {t('admin.updates.evidenceNotReported')}
                      </span>
                    )}
                  </div>
                </div>

                <div
                  style={{
                    padding: '0.6rem 0.75rem',
                    background: 'var(--bg-surface)',
                    borderRadius: 'var(--radius-sm)',
                    border: '1px solid var(--color-border)',
                  }}
                  data-testid="target-detail-policy-refs"
                >
                  <div
                    style={{
                      fontSize: '0.75rem',
                      color: 'var(--color-text-muted)',
                      marginBottom: '0.25rem',
                    }}
                  >
                    {t('admin.updates.targetDetailPolicyRefsLabel')}
                  </div>
                  <div className="mono" style={{ wordBreak: 'break-all' }}>
                    {selectedTarget.policy_refs != null ? (
                      <span className="badge badge-info">
                        {selectedTarget.policy_refs.length > 0
                          ? selectedTarget.policy_refs.join(', ')
                          : t('admin.updates.policyRefsNone')}
                      </span>
                    ) : (
                      <span className="badge badge-warning">
                        {t('admin.updates.evidenceNotReported')}
                      </span>
                    )}
                  </div>
                </div>
              </div>

              {(() => {
                const rollbackHealth = extractTargetRollbackHealth(
                  selectedTarget as UpdateTargetWithResult,
                );
                if (selectedTarget.state === 'rolled_back') {
                  return (
                    <div
                      style={{ marginTop: '0.85rem' }}
                      data-testid="target-detail-rollback-health-section"
                    >
                      <h4 style={{ margin: '0 0 0.5rem 0', fontSize: '0.9rem' }}>
                        {t('admin.updates.rollbackHealth.sectionTitle')}
                      </h4>
                      <div
                        style={{
                          display: 'grid',
                          gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
                          gap: '0.75rem',
                        }}
                      >
                        <div
                          style={{
                            padding: '0.6rem 0.75rem',
                            background: 'var(--bg-surface)',
                            borderRadius: 'var(--radius-sm)',
                            border: '1px solid var(--color-border)',
                          }}
                          data-testid="target-detail-restored-health"
                        >
                          <div
                            style={{
                              fontWeight: 600,
                              fontSize: '0.8rem',
                              marginBottom: '0.25rem',
                            }}
                          >
                            {t('admin.updates.rollbackHealth.restoredTitle')}
                          </div>
                          <div
                            style={{
                              fontSize: '0.75rem',
                              color: 'var(--color-text-muted)',
                              marginBottom: '0.5rem',
                            }}
                          >
                            {t('admin.updates.rollbackHealth.restoredReleaseLabel')}{' '}
                            <span
                              className="mono"
                              data-testid="target-detail-restored-release-id"
                            >
                              {rollbackHealth.restoredReleaseId === null
                                ? t('admin.updates.evidenceNotReported')
                                : releaseName(rollbackHealth.restoredReleaseId, releases)}
                            </span>
                          </div>
                          {rollbackHealth.health == null ? (
                            <div data-testid="target-detail-restored-health-null">
                              <span className="badge badge-warning">
                                {t('admin.updates.rollbackHealth.restoredNullNotice')}
                              </span>
                            </div>
                          ) : (
                            <div
                              style={{
                                display: 'flex',
                                flexDirection: 'column',
                                gap: '0.25rem',
                                fontSize: '0.78rem',
                              }}
                            >
                              {UPDATE_HEALTH_CHECK_KEYS.map((checkKey) => {
                                const checkVal = rollbackHealth.health![checkKey];
                                return (
                                  <div
                                    key={checkKey}
                                    style={{
                                      display: 'flex',
                                      justifyContent: 'space-between',
                                      alignItems: 'center',
                                    }}
                                    data-testid={`restored-health-check-${checkKey}`}
                                  >
                                    <span>
                                      {inWords(
                                        updateHealthCheckLabel(checkKey),
                                        checkKey,
                                      )}
                                    </span>
                                    <span
                                      className={`badge ${
                                        checkVal === 'passed'
                                          ? 'badge-success'
                                          : checkVal === 'failed'
                                            ? 'badge-danger'
                                            : 'badge-warning'
                                      }`}
                                    >
                                      {inWords(
                                        updateHealthResultLabel(checkVal),
                                        checkVal,
                                      )}
                                    </span>
                                  </div>
                                );
                              })}
                            </div>
                          )}
                        </div>

                        <div
                          style={{
                            padding: '0.6rem 0.75rem',
                            background: 'var(--bg-surface)',
                            borderRadius: 'var(--radius-sm)',
                            border: '1px solid var(--color-border)',
                          }}
                          data-testid="target-detail-candidate-health"
                        >
                          <div
                            style={{
                              fontWeight: 600,
                              fontSize: '0.8rem',
                              marginBottom: '0.25rem',
                            }}
                          >
                            {t('admin.updates.rollbackHealth.candidateTitle')}
                          </div>
                          <div
                            style={{
                              fontSize: '0.75rem',
                              color: 'var(--color-text-muted)',
                              marginBottom: '0.5rem',
                            }}
                          >
                            {t('admin.updates.rollbackHealth.candidateReleaseLabel')}{' '}
                            <span
                              className="mono"
                              data-testid="target-detail-previous-release-id"
                            >
                              {rollbackHealth.previousReleaseId === null
                                ? t('admin.updates.evidenceNotReported')
                                : releaseName(rollbackHealth.previousReleaseId, releases)}
                            </span>
                          </div>
                          {rollbackHealth.candidateHealth == null ? (
                            <div data-testid="target-detail-candidate-health-null">
                              <span className="badge badge-warning">
                                {t('admin.updates.rollbackHealth.candidateNullNotice')}
                              </span>
                            </div>
                          ) : (
                            <div
                              style={{
                                display: 'flex',
                                flexDirection: 'column',
                                gap: '0.25rem',
                                fontSize: '0.78rem',
                              }}
                            >
                              {UPDATE_HEALTH_CHECK_KEYS.map((checkKey) => {
                                const checkVal =
                                  rollbackHealth.candidateHealth![checkKey];
                                return (
                                  <div
                                    key={checkKey}
                                    style={{
                                      display: 'flex',
                                      justifyContent: 'space-between',
                                      alignItems: 'center',
                                    }}
                                    data-testid={`candidate-health-check-${checkKey}`}
                                  >
                                    <span>
                                      {inWords(
                                        updateHealthCheckLabel(checkKey),
                                        checkKey,
                                      )}
                                    </span>
                                    <span
                                      className={`badge ${
                                        checkVal === 'passed'
                                          ? 'badge-success'
                                          : checkVal === 'failed'
                                            ? 'badge-danger'
                                            : 'badge-warning'
                                      }`}
                                    >
                                      {inWords(
                                        updateHealthResultLabel(checkVal),
                                        checkVal,
                                      )}
                                    </span>
                                  </div>
                                );
                              })}
                            </div>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                }

                if (!rollbackHealth.hasReceiptEvidence) {
                  return (
                    <div
                      style={{
                        marginTop: '0.85rem',
                        padding: '0.6rem 0.75rem',
                        background: 'var(--bg-surface)',
                        borderRadius: 'var(--radius-sm)',
                        border: '1px solid var(--color-border)',
                      }}
                      data-testid="target-detail-no-receipt-evidence"
                    >
                      <div
                        style={{
                          fontWeight: 600,
                          fontSize: '0.8rem',
                          marginBottom: '0.35rem',
                        }}
                      >
                        {t('admin.updates.rollbackHealth.noReceiptEvidenceTitle')}
                      </div>
                      <div style={{ marginBottom: '0.5rem' }}>
                        <span className="badge badge-warning">
                          {t('admin.updates.rollbackHealth.noReceiptEvidenceNotice')}
                        </span>
                      </div>
                      <div
                        style={{
                          display: 'grid',
                          gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))',
                          gap: '0.5rem',
                          fontSize: '0.75rem',
                        }}
                      >
                        <div>
                          <span style={{ color: 'var(--color-text-muted)' }}>
                            {t('admin.updates.previousReleaseLabel')}{' '}
                          </span>
                          <span
                            className="badge badge-warning mono"
                            data-testid="target-detail-previous-release-id"
                          >
                            {t('admin.updates.evidenceNotReported')}
                          </span>
                        </div>
                        <div data-testid="target-detail-restored-health-null">
                          <span style={{ color: 'var(--color-text-muted)' }}>
                            {t('admin.updates.healthLabel')}{' '}
                          </span>
                          <span className="badge badge-warning mono">
                            {t('admin.updates.evidenceNotReported')}
                          </span>
                        </div>
                        <div data-testid="target-detail-candidate-health-null">
                          <span style={{ color: 'var(--color-text-muted)' }}>
                            {t('admin.updates.candidateHealthLabel')}{' '}
                          </span>
                          <span className="badge badge-warning mono">
                            {t('admin.updates.evidenceNotReported')}
                          </span>
                        </div>
                      </div>
                    </div>
                  );
                }

                return null;
              })()}
            </div>
          )}

          {(targetsCursorHistory.length > 0 || batch.next_cursor) && (
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                marginTop: '1rem',
              }}
              data-testid="batch-targets-pagination"
            >
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="batch-targets-prev-btn"
                disabled={targetsCursorHistory.length === 0}
                onClick={() =>
                  setTargetsPaging({
                    key: targetsPagingKey,
                    cursor: targetsCursorHistory[targetsCursorHistory.length - 1],
                    history: targetsCursorHistory.slice(0, -1),
                  })
                }
              >
                {t('common.pagination.prev')}
              </button>
              <PageNumber
                pagesBack={targetsCursorHistory.length}
                testId="batch-targets-page-number"
              />
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="batch-targets-next-btn"
                disabled={!batch.next_cursor}
                onClick={() => {
                  if (batch.next_cursor) {
                    setTargetsPaging({
                      key: targetsPagingKey,
                      cursor: batch.next_cursor,
                      history: [...targetsCursorHistory, targetsCursor],
                    });
                  }
                }}
              >
                {t('common.pagination.next')}
              </button>
            </div>
          )}
        </section>
      )}

      {/* Every registered release with its architectures, signature check,
          approval, serving and compatibility (§18.1, UPD02). */}
      <section className="card" data-testid="registered-releases-card">
        <h2>{t('admin.updates.releases.title')}</h2>
        {releasesQuery.incomplete && <p>{t('admin.updates.releasesIncomplete')}</p>}
        {releases.length === 0 && !releasesQuery.incomplete ? (
          <p className="text-muted" data-testid="registered-releases-none">
            {t('admin.updates.releases.none')}
          </p>
        ) : (
          <TableRegion
            label={t('admin.updates.releases.title')}
            testId="registered-releases-table"
          >
            <thead>
              <tr>
                <th>{t('admin.updates.releases.col.release')}</th>
                <th>{t('admin.updates.releases.col.architectures')}</th>
                <th>{t('admin.updates.releases.col.signature')}</th>
                <th>{t('admin.updates.releases.col.support')}</th>
                <th>{t('admin.updates.releases.col.serving')}</th>
                <th>{t('admin.updates.releases.col.compatibility')}</th>
                <th>{t('admin.updates.releases.col.registered')}</th>
              </tr>
            </thead>
            <tbody>
              {releases.map((rel) => {
                const id = rel.release_id;
                const compat = rel.compatibility;
                const verificationError = rel.verification_error;
                return (
                  <tr key={id} data-testid={`release-row-${id}`}>
                    <td data-testid={`release-name-${id}`}>
                      <strong>{rel.product_version}</strong>
                      <div className="text-muted" style={{ fontSize: '0.75rem' }}>
                        {t('admin.updates.releases.sequence', {
                          sequence: rel.release_sequence,
                        })}
                      </div>
                      {rel.is_fleet_default && (
                        <span
                          className="badge badge-info"
                          data-testid={`release-fleet-default-${id}`}
                        >
                          {t('admin.updates.releases.fleetDefault')}
                        </span>
                      )}
                    </td>
                    <td data-testid={`release-architectures-${id}`}>
                      {architectureWords(rel.architectures)}
                    </td>
                    <td data-testid={`release-signature-${id}`}>
                      <span
                        className={`badge ${
                          rel.verification_state === 'verified'
                            ? 'badge-success'
                            : rel.verification_state === 'rejected'
                              ? 'badge-danger'
                              : 'badge-neutral'
                        }`}
                      >
                        {inWords(
                          releaseVerificationLabel(rel.verification_state),
                          rel.verification_state,
                        )}
                      </span>
                      {verificationError && (
                        <div
                          className="text-danger"
                          style={{ fontSize: '0.75rem', marginTop: '0.2rem' }}
                          data-testid={`release-signature-error-${id}`}
                        >
                          {isKnownErrorCode(verificationError)
                            ? getUserErrorMessage(verificationError, locale)
                            : verificationError}
                        </div>
                      )}
                    </td>
                    <td data-testid={`release-support-${id}`}>
                      {inWords(releaseSupportLabel(rel.support_state), rel.support_state)}
                    </td>
                    <td data-testid={`release-serving-${id}`}>
                      {t(rel.serving_allowed ? 'common.yes' : 'common.no')}
                    </td>
                    <td
                      data-testid={`release-compatibility-${id}`}
                      style={{ fontSize: '0.8rem' }}
                    >
                      <div>
                        {t('admin.updates.releases.controlApi', {
                          major: compat.control_api_major,
                        })}
                      </div>
                      <div>
                        {t('admin.updates.releases.minimumUpdater', {
                          version: compat.minimum_updater_version,
                        })}
                      </div>
                      <div>
                        {t('admin.updates.releases.stateSchema', {
                          from: compat.state_schema_from.join(', '),
                          to: compat.state_schema_to,
                        })}
                      </div>
                      <div>
                        {t(
                          compat.requires_service_restart
                            ? 'admin.updates.restartRequiredYes'
                            : 'admin.updates.restartRequiredNo',
                        )}
                      </div>
                    </td>
                    <td data-testid={`release-registered-${id}`}>
                      {formatLocaleWithUtc(rel.registered_at, locale)}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </TableRegion>
        )}
      </section>

      {/* Register Signed Release Manifest (§13.2, §13.3) */}
      <section className="card" data-testid="register-release-card">
        <h2>{t('admin.updates.registerReleaseTitle')}</h2>
        <OperationBanner
          operation={registerOperation}
          onDismiss={verifying ? undefined : () => setRegisterOperation(null)}
          onTerminal={(operation) => {
            setRegisterOperation(operation);
            void queryClient.invalidateQueries({ queryKey: ['admin', 'releases'] });
          }}
        />
        {registerSuccess && (
          <div className="alert alert-success" data-testid="register-release-success">
            {t('admin.updates.registeredRelease')}{' '}
            <span className="mono">{registerSuccess}</span>
          </div>
        )}
        <form
          onSubmit={(e) => void handleRegisterRelease(e)}
          style={{ marginTop: '0.75rem' }}
        >
          <div className="form-group">
            <label htmlFor="register-manifest-url">
              {t('admin.updates.manifestUrlLabel')}
            </label>
            <input
              id="register-manifest-url"
              data-testid="register-manifest-url-input"
              className="mono"
              value={manifestUrl}
              onChange={(e) => setManifestUrl(e.target.value)}
            />
          </div>
          <div className="form-group">
            <label htmlFor="register-manifest-json">
              {t('admin.updates.manifestJsonLabel')}
            </label>
            <textarea
              id="register-manifest-json"
              data-testid="register-manifest-json-input"
              className="mono"
              rows={4}
              value={manifestEnvelopeJson}
              placeholder='{"signed": {...}, "signatures": [...]}'
              aria-invalid={manifestJsonInvalid || undefined}
              aria-describedby={
                manifestJsonInvalid ? 'register-manifest-json-error' : undefined
              }
              onChange={(e) => {
                setManifestEnvelopeJson(e.target.value);
                setManifestJsonInvalid(false);
              }}
            />
            {manifestJsonInvalid && (
              <div
                id="register-manifest-json-error"
                className="text-danger"
                role="alert"
                style={{ fontSize: '0.82rem', marginTop: '4px' }}
                data-testid="register-manifest-json-error"
              >
                {t('admin.updates.manifestJsonInvalid')}
              </div>
            )}
          </div>
          <button
            type="submit"
            className="btn btn-secondary"
            data-testid="register-release-submit-btn"
            disabled={
              registering ||
              verifying ||
              !manifestUrl.trim() ||
              !manifestEnvelopeJson.trim()
            }
          >
            {t('admin.updates.registerReleaseBtn')}
          </button>
        </form>
      </section>
    </div>
  );
}
