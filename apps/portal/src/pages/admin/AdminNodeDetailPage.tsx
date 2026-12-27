import React, { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  apiClient,
  ApiError,
  deriveNodeSummaryPhrase,
  getNodeUsageOutboxState,
  isNodeAwaitingMemberGrants,
  isNodeLeaseExpired,
  isProvisionalLeaseWaitingCheck,
  type NodeDetailWithForwardingReasons,
  type NodeError,
  type OperationResource,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ConflictDialog } from '../../components/common/ConflictDialog';
import { ExitMemberPreview } from '../../components/common/ExitMemberPreview';
import { OperationBanner } from '../../components/common/OperationBanner';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useI18n, type TranslationKey } from '../../i18n';
import { pageQuery, readAllPages } from '../../lib/allPages';
import { appExitName } from '../../lib/appExitName';
import { readBatchTargetForNode } from '../../lib/batchTarget';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatDurationWords, secondsBetween } from '../../lib/duration';
import { formatBpsMbps, formatBytesDual, groupDigits } from '../../lib/decimal';
import { describeFieldError, type FieldErrorLike } from '../../lib/fieldErrors';
import { dnsApplyResultLabel } from '../../lib/memberWords';
import { MOCK_TOOLS_ENABLED } from '../../lib/mockTools';
import { nodeCheckLabel } from '../../lib/nodeCheckWords';
import { errorsNewestFirst, nodeErrorWords } from '../../lib/nodeErrorWords';
import {
  architectureLabel,
  controlStatusLabel,
  dataHealthLabel,
  driftFieldLabel,
  driftValueLabel,
  platformOsLabel,
  provisioningStateLabel,
  publicationIntentLabel,
  publicationObservedLabel,
  safetyStatusLabel,
} from '../../lib/nodeStateWords';
import {
  batchTargetsAddress,
  updateHealthResultLabel,
  updateStateLabel,
} from '../../lib/updateWords';
import {
  nodeSettingsDraftFrom,
  nodeSettingsPatch,
  type NodeSettingsDraft,
} from '../../lib/nodeSettings';
import { NodeInstallsSection } from './NodeInstallsSection';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { auditHistoryPath } from '../../lib/auditWords';
import { useReleaseName } from '../../lib/useReleaseName';
import { TableRegion } from '../../components/common/TableRegion';

export function AdminNodeDetailPage(): React.ReactElement {
  const { nodeId = '' } = useParams<{ nodeId: string }>();
  const { t, locale } = useI18n();
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const releaseName = useReleaseName();
  const queryClient = useQueryClient();

  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const [actionError, setActionError] = useState<unknown>(null);
  // Revoking and retiring cannot be undone, so each opens a panel first; a
  // revoke also asks for the operator's own reason for the audit log.
  const [endAction, setEndAction] = useState<'revoke' | 'retire' | null>(null);
  // Publishing, unpublishing and stopping forwarding each send the operator's
  // own reason; control keeps it in the audit log.
  const [publicationReason, setPublicationReason] = useState('');
  const [publicationReasonMissing, setPublicationReasonMissing] = useState(false);
  const [revokeReason, setRevokeReason] = useState('');
  const [revokeReasonMissing, setRevokeReasonMissing] = useState(false);
  // Retrying this node's failed update also asks for the operator's reason.
  const [retryReason, setRetryReason] = useState('');
  const [retryReasonMissing, setRetryReasonMissing] = useState(false);
  const [retryError, setRetryError] = useState<unknown>(null);
  // A name, region or notes change is stored at once and gives the node
  // nothing to apply; a group or capacity change is followed in the progress
  // panel until the node confirms it.
  const [savingSettings, setSavingSettings] = useState(false);
  const [savedDataOnly, setSavedDataOnly] = useState(false);

  const [settings, setSettings] = useState<NodeSettingsDraft>({
    name: '',
    region: '',
    groupIds: [],
    upBps: '',
    downBps: '',
    clearCapacity: false,
    notes: '',
  });
  const [settingsProblems, setSettingsProblems] = useState<FieldErrorLike[]>([]);
  const [settingsUnchanged, setSettingsUnchanged] = useState(false);
  const [selectedGroupIds, setSelectedGroupIds] = useState<string[]>([]);

  const nodeQuery = useQuery({
    queryKey: ['admin', 'node', nodeId],
    queryFn: () => apiClient.getNode(nodeId),
    enabled: Boolean(nodeId),
  });

  const adminGroupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((cursor) => apiClient.listAdminGroups(pageQuery(cursor))),
  });
  const availableGroups = adminGroupsQuery.data?.items ?? [];

  const node = nodeQuery.data?.data;
  const etag = nodeQuery.data?.etag ?? null;
  const nodeBatchId = node?.update?.batch_id ?? null;

  // The batch lists its targets a page at a time, so the page reads on until
  // it finds this node's target, which can be on any page.
  const nodeBatchQuery = useQuery({
    queryKey: ['admin', 'update-batch', nodeBatchId, 'node', nodeId],
    queryFn: () =>
      readBatchTargetForNode(
        (cursor) => apiClient.getUpdateBatch(nodeBatchId!, pageQuery(cursor)),
        nodeId,
      ),
    enabled: Boolean(nodeBatchId),
  });
  const nodeBatch = nodeBatchQuery.data?.batch ?? null;
  const nodeUpdateTarget = nodeBatchQuery.data?.target ?? null;
  // A batch read that failed leaves the evidence unknown, not missing.
  const nodeBatchUnreadable = Boolean(nodeBatchQuery.error) && !nodeBatchQuery.data;
  // So does a search that stopped before the last page without finding it.
  const nodeTargetUnknown = nodeBatchUnreadable || Boolean(nodeBatchQuery.data?.cutShort);
  const updateStateCode: string | null =
    nodeUpdateTarget?.state ?? node?.update?.state ?? null;

  const [syncedNodeKey, setSyncedNodeKey] = useState<string>('');
  const currentNodeKey = node
    ? `${node.node_id}:${node.resource_version}:${(node.group_ids ?? node.member_group_ids).join(',')}`
    : '';
  if (node && syncedNodeKey !== currentNodeKey) {
    setSyncedNodeKey(currentNodeKey);
    setSettings(nodeSettingsDraftFrom(node));
    setSettingsProblems([]);
    // Both fields contain UUIDs. A different group may use that UUID as its code.
    setSelectedGroupIds(node.group_ids ?? node.member_group_ids);
  }

  if (nodeQuery.error) {
    return (
      <div data-testid="admin-node-detail-page">
        <PageLoadFailed
          title={t('pageTitle.adminNode')}
          error={nodeQuery.error}
          testId="node-detail-error"
          onRetry={loadRetry(nodeQuery.error, nodeQuery.refetch)}
        />
      </div>
    );
  }

  if (nodeQuery.isLoading || !node) {
    return (
      <div className="card" role="status">
        {t('admin.nodeDetail.loading')}
      </div>
    );
  }

  const resolveGroupLabel = (id: string): string => {
    const group = availableGroups.find((g) => g.group_id === id);
    return group ? `${group.code} (${group.name})` : id;
  };

  const attachedGroupIds = node.group_ids ?? node.member_group_ids ?? [];

  const listedGroupIds = new Set(availableGroups.map((g) => g.group_id));
  // A saved or chosen group missing from the list still shows, so unticking
  // it can be undone. Until the list arrives, every group would look unlisted.
  const unlistedSettingsGroupIds = adminGroupsQuery.data
    ? [...new Set([...node.member_group_ids, ...settings.groupIds])].filter(
        (id) => !listedGroupIds.has(id),
      )
    : [];
  const toggleSettingsGroup = (groupId: string, checked: boolean) => {
    setSettings((prev) => {
      const rest = prev.groupIds.filter((id) => id !== groupId);
      return { ...prev, groupIds: checked ? [...rest, groupId] : rest };
    });
  };

  const toggleGroupSelection = (groupId: string) => {
    setSelectedGroupIds((prev) =>
      prev.includes(groupId) ? prev.filter((id) => id !== groupId) : [...prev, groupId],
    );
  };

  // The typed reason, trimmed, or null after showing that one is needed.
  const takePublicationReason = (): string | null => {
    const reason = publicationReason.trim();
    setPublicationReasonMissing(reason === '');
    return reason === '' ? null : reason;
  };

  const handlePublish = async (overrideEtag?: string) => {
    const reason = takePublicationReason();
    if (reason === null) {
      return;
    }
    setActionError(null);
    try {
      const effectiveEtag = overrideEtag ?? etag ?? undefined;
      const op = await apiClient.publishNode(
        node.node_id,
        reason,
        effectiveEtag,
        `publish:${node.node_id}:${effectiveEtag ?? node.resource_version}:${selectedGroupIds.join(',')}:${reason}`,
        selectedGroupIds,
      );
      setActiveOp(op);
      setPublicationReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    }
  };

  const handleUnpublish = async (overrideEtag?: string) => {
    const reason = takePublicationReason();
    if (reason === null) {
      return;
    }
    setActionError(null);
    try {
      const effectiveEtag = overrideEtag ?? etag ?? undefined;
      const op = await apiClient.unpublishNode(
        node.node_id,
        reason,
        effectiveEtag,
        `unpublish:${node.node_id}:${effectiveEtag ?? node.resource_version}:${selectedGroupIds.join(',')}:${reason}`,
        selectedGroupIds,
      );
      setActiveOp(op);
      setPublicationReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    }
  };

  const handleDisable = async (overrideEtag?: string) => {
    const reason = takePublicationReason();
    if (reason === null) {
      return;
    }
    setActionError(null);
    try {
      const effectiveEtag = overrideEtag ?? etag ?? undefined;
      const op = await apiClient.disableNode(
        node.node_id,
        reason,
        effectiveEtag,
        `disable:${node.node_id}:${effectiveEtag ?? node.resource_version}:${selectedGroupIds.join(',')}:${reason}`,
        selectedGroupIds,
      );
      setActiveOp(op);
      setPublicationReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'groups'] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    }
  };

  const startEndAction = (action: 'revoke' | 'retire') => {
    setEndAction(action);
    setRevokeReason('');
    setRevokeReasonMissing(false);
  };

  const handleRevoke = async (e: React.FormEvent) => {
    e.preventDefault();
    const reason = revokeReason.trim();
    setRevokeReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    setActionError(null);
    try {
      const op = await apiClient.revokeNode(
        node.node_id,
        reason,
        etag ?? undefined,
        // The reason is part of the key, as for publish, unpublish and stop
        // forwarding: a retry after no answer with the same reason replays
        // the same request, and a new reason is a new request.
        `revoke:${node.node_id}:${node.resource_version}:${reason}`,
      );
      setActiveOp(op);
      setEndAction(null);
      setRevokeReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    }
  };

  const handleRetire = async () => {
    setActionError(null);
    try {
      const op = await apiClient.retireNode(
        node.node_id,
        etag ?? undefined,
        `retire:${node.node_id}:${node.resource_version}`,
      );
      setActiveOp(op);
      setEndAction(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    }
  };

  // Retries only this node's failed update, never the rest of its batch.
  // Control refuses a target that is no longer retryable, so the form shows
  // only while the batch reports this target as one control would retry.
  const handleRetryNodeUpdate = async (e: React.FormEvent) => {
    e.preventDefault();
    const batchId = node.update?.batch_id;
    const target = nodeUpdateTarget;
    if (!batchId || !target) {
      return;
    }
    const reason = retryReason.trim();
    setRetryReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    setRetryError(null);
    try {
      const op = await apiClient.retryUpdateBatch(
        batchId,
        { target_ids: [target.target_id], reason },
        // A retry after no answer with the same reason replays the same
        // request; a later failed attempt or a new reason is a new request.
        `retry:${batchId}:${target.target_id}:${target.attempts}:${reason}`,
      );
      setActiveOp(op);
      setRetryReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'update-batch'] });
    } catch (err) {
      setRetryError(err);
      // A refusal can mean the target moved on; read it again so the page
      // shows what control now reports.
      if (err instanceof ApiError && err.status === 409) {
        await queryClient.invalidateQueries({ queryKey: ['admin', 'update-batch'] });
      }
    }
  };

  // Sends only what the operator changed: control recomputes the node's
  // policy whenever the groups or the capacity are sent, so a new name or
  // note alone must not send them.
  const handleSavePatch = async (overrideEtag?: string) => {
    if (savingSettings) return;
    setActionError(null);
    setSavedDataOnly(false);
    const { patch, problems } = nodeSettingsPatch(settings, node);
    setSettingsProblems(problems);
    const unchanged = problems.length === 0 && Object.keys(patch).length === 0;
    setSettingsUnchanged(unchanged);
    if (problems.length > 0 || unchanged) {
      return;
    }
    setSavingSettings(true);
    try {
      const updated = await apiClient.updateNode(
        node.node_id,
        patch,
        overrideEtag ?? etag ?? undefined,
        // The key follows the version and what is sent, so a retry after no
        // answer replays the same request and a different change is a new one.
        `patch:${node.node_id}:${overrideEtag ?? etag ?? node.resource_version}:${JSON.stringify(patch)}`,
      );
      if ('config_generation' in updated.data) {
        queryClient.setQueryData(['admin', 'node', nodeId], {
          data: updated.data,
          etag: updated.etag,
        });
      }
      // A 202 carries an operation version. Wait for the refreshed node
      // and its own ETag before allowing another publication change.
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
      if ('config_generation' in updated.data) {
        setSavedDataOnly(true);
      } else {
        // Control answers a group or capacity change with the operation that
        // ends when the node reports the new settings applied.
        setActiveOp(updated.data);
      }
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setConflictError(err);
      } else {
        setActionError(err);
      }
    } finally {
      setSavingSettings(false);
    }
  };

  const handleReloadConflict = async () => {
    await queryClient.refetchQueries({ queryKey: ['admin', 'node', nodeId] });
    setConflictError(null);
    setSavedDataOnly(false);
  };

  const phraseCode = deriveNodeSummaryPhrase(node);
  const summaryKey = `node.summary.${phraseCode}` as TranslationKey;
  const isRevokedOrRetired =
    node.lifecycle_state === 'revoked' || node.lifecycle_state === 'retired';
  // This is the latest observation, not a prediction of the worker's
  // post-publication checks. An unpublished exit can lack probe evidence.
  const publicationAdvice: TranslationKey[] = [];
  if (node.lifecycle_state !== 'registered' || node.provisioning_state !== 'ready')
    publicationAdvice.push('admin.beforePublish.setup');
  if (node.control_status !== 'online')
    publicationAdvice.push('admin.beforePublish.connection');
  if (node.safety_status !== 'passed')
    publicationAdvice.push('admin.beforePublish.isolation');
  if (node.data_health !== 'healthy') publicationAdvice.push('admin.beforePublish.probe');
  if (node.config_generation.applied !== node.config_generation.desired)
    publicationAdvice.push('admin.beforePublish.config');
  if (
    node.dns_policy_evidence?.outcome !== 'applied' ||
    node.checks.some((check) => check.name === 'dns_policy' && check.status !== 'passed')
  )
    publicationAdvice.push('admin.beforePublish.dns');
  if (node.identity_conflict?.mapping_frozen)
    publicationAdvice.push('admin.beforePublish.identity');

  // Every error the node page has for the node, newest first: control can add
  // its own, such as the node not being serviceable, after the node's.
  const recentErrors = errorsNewestFirst<NodeError>(node.recent_errors);
  const latestError = recentErrors[0];
  const earlierErrors = recentErrors.slice(1);
  const errorBadge = (error: NodeError, testId: string) => (
    <span
      className={`badge ${
        error.code === 'AWAITING_MEMBER_GRANTS' ? 'badge-warning' : 'badge-danger'
      }`}
      style={{ marginRight: '0.5rem' }}
      data-testid={testId}
    >
      {error.code === 'AWAITING_MEMBER_GRANTS'
        ? t('admin.nodeDetail.provisionalLease.waitingStatus')
        : t('admin.nodeDetail.errors.badge')}
    </span>
  );
  const errorText = (error: NodeError): string => {
    const words = nodeErrorWords(error.code, locale, t);
    return words
      ? `${words}${error.message ? ` (${error.message})` : ''}`
      : error.message;
  };
  // The code and the step the node was at are what an operator searches its
  // logs for; a node that names no step leaves the step out.
  const errorReference = (error: NodeError): string =>
    error.stage.trim()
      ? t('admin.nodeDetail.errors.referenceAtStep', {
          code: error.code,
          stage: error.stage.trim(),
          time: formatLocaleWithUtc(error.observed_at, locale),
        })
      : t('admin.nodeDetail.errors.reference', {
          code: error.code,
          time: formatLocaleWithUtc(error.observed_at, locale),
        });
  const nodeWithReasons = node as NodeDetailWithForwardingReasons;
  const awaitingMemberGrants = isNodeAwaitingMemberGrants(nodeWithReasons);
  const leaseExpired = isNodeLeaseExpired(nodeWithReasons);

  const usageOutboxState = getNodeUsageOutboxState(node);

  return (
    <div data-testid="admin-node-detail-page">
      <div
        style={{
          marginBottom: '0.75rem',
          display: 'flex',
          justifyContent: 'space-between',
          flexWrap: 'wrap',
          gap: '0.5rem',
        }}
      >
        <Link to="/admin/nodes">{t('admin.nodeDetail.back')}</Link>
        <Link
          to={auditHistoryPath('node', node.node_id)}
          data-testid="node-detail-history-link"
        >
          {t('admin.nodeDetail.history')} →
        </Link>
      </div>

      <div className="page-header">
        <div>
          <h1>
            {t('admin.nodeDetail.title', { name: node.name ?? t('admin.nodes.noName') })}
          </h1>
          <p className="page-subtitle mono" data-testid="node-detail-meta">
            {t('admin.nodeDetail.meta', {
              nodeId: node.node_id,
              incarnationId: node.current_incarnation_id ?? t('common.noneYet'),
              etag: etag ?? `"${node.resource_version}"`,
            })}
          </p>
          {node.identity_conflict == null ? null : !node.identity_conflict
              .mapping_frozen && node.identity_conflict.conflict_count === 0 ? (
            <div
              style={{ marginTop: '0.25rem' }}
              data-testid="node-identity-conflict-section"
            >
              <span
                className="text-muted"
                style={{ fontSize: '0.82rem' }}
                data-testid="node-identity-conflict-none"
              >
                {t('admin.nodeDetail.identityConflict.none')}
              </span>
            </div>
          ) : (
            <div
              className="alert alert-danger"
              style={{ marginTop: '0.5rem', marginBottom: 0, padding: '0.6rem 0.75rem' }}
              data-testid="node-identity-conflict-section"
            >
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  flexWrap: 'wrap',
                  gap: '0.5rem',
                }}
                data-testid="node-identity-conflict-frozen"
              >
                <span
                  className="badge badge-danger"
                  data-testid="node-identity-conflict-frozen-badge"
                >
                  {t('admin.nodeDetail.identityConflict.frozenBadge')}
                </span>
                <span
                  className="mono"
                  style={{ fontSize: '0.82rem' }}
                  data-testid="node-identity-conflict-count"
                >
                  {t('admin.nodeDetail.identityConflict.countLabel', {
                    count: String(node.identity_conflict.conflict_count),
                  })}
                </span>
                <span
                  className="mono"
                  style={{ fontSize: '0.82rem' }}
                  data-testid="node-identity-conflict-last-at"
                >
                  {t('admin.nodeDetail.identityConflict.lastAtLabel', {
                    time: formatLocaleWithUtc(
                      node.identity_conflict.last_conflict_at,
                      locale,
                    ),
                  })}
                </span>
              </div>
              <div
                style={{ marginTop: '0.35rem', fontSize: '0.85rem' }}
                data-testid="node-identity-conflict-resolution"
              >
                <a
                  href="#revoke-node-identity-btn"
                  data-testid="node-identity-conflict-revoke-link"
                  onClick={(e) => {
                    const el = document.getElementById('revoke-node-identity-btn');
                    if (el && typeof el.scrollIntoView === 'function') {
                      e.preventDefault();
                      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
                      el.focus();
                    }
                  }}
                  style={{
                    fontWeight: 600,
                    color: 'var(--color-danger)',
                    textDecoration: 'underline',
                  }}
                >
                  {t('admin.nodeDetail.identityConflict.resolutionText')}
                </a>
              </div>
            </div>
          )}
        </div>
        <span className="badge badge-info" data-testid="node-detail-summary-badge">
          {t(summaryKey)}
        </span>
      </div>

      <ConflictDialog error={conflictError} onReload={handleReloadConflict} />

      <OperationBanner
        operation={activeOp}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'node', nodeId] });
          void queryClient.invalidateQueries({ queryKey: ['admin', 'update-batch'] });
        }}
      />

      {savedDataOnly && (
        <div
          className="alert alert-success"
          role="status"
          data-testid="node-saved-banner"
        >
          {t('admin.nodeDetail.savedDataOnly')}
        </div>
      )}

      <ApiErrorAlert error={actionError} testId="node-action-error" />

      {/* What the node reports about itself, each state in words (§5, §18.1) */}
      <section className="card" data-testid="node-status-section">
        <h2>{t('admin.nodeDetail.status.title')}</h2>
        <dl className="form-grid">
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.control')}</dt>
            <dd data-testid="node-status-control">
              {inWords(controlStatusLabel(node.control_status), node.control_status)}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.dataHealth')}</dt>
            <dd data-testid="node-status-data-health">
              {inWords(dataHealthLabel(node.data_health), node.data_health)}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.nodeDetail.status.provisioning')}
            </dt>
            <dd data-testid="node-status-provisioning">
              {inWords(
                provisioningStateLabel(node.provisioning_state),
                node.provisioning_state,
              )}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.platform')}</dt>
            <dd data-testid="node-status-platform">
              {node.platform
                ? t('admin.nodeDetail.status.platformValue', {
                    os: inWords(platformOsLabel(node.platform.os), node.platform.os),
                    version: node.platform.os_version,
                    arch: inWords(
                      architectureLabel(node.platform.arch),
                      node.platform.arch,
                    ),
                  })
                : t('common.notReported')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.exitIpv4')}</dt>
            <dd className="mono" data-testid="node-status-exit-ipv4">
              {node.observed_exit_ipv4 ?? t('common.notReported')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.exitIpv6')}</dt>
            <dd className="mono" data-testid="node-status-exit-ipv6">
              {node.observed_exit_ipv6 ?? t('common.notReported')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.nodeDetail.status.appExitName')}
            </dt>
            {/* The name members pick this exit by in the NetBird app. */}
            <dd className="mono" data-testid="node-status-app-exit-name">
              {node.exit_id ? appExitName(node.exit_id) : t('common.notReported')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.nodeDetail.status.addedAt')}</dt>
            <dd data-testid="node-status-added-at">
              {formatLocaleWithUtc(node.created_at, locale)}
            </dd>
          </div>
          {node.retired_at && (
            <div>
              <dt style={{ fontWeight: 600 }}>
                {t('admin.nodeDetail.status.retiredAt')}
              </dt>
              <dd data-testid="node-status-retired-at">
                {formatLocaleWithUtc(node.retired_at, locale)}
              </dd>
            </div>
          )}
        </dl>
      </section>

      {/* Desired vs Observed comparison (§18.1, §18.3) */}
      <section className="card" data-testid="desired-vs-observed-section">
        <h2>{t('admin.nodeDetail.desiredVsObserved.title')}</h2>
        <p className="page-subtitle" data-testid="node-last-seen-at">
          {t('admin.nodeDetail.lastAckAt', {
            time: node.last_seen_at
              ? formatLocaleWithUtc(node.last_seen_at, locale)
              : t('common.never'),
          })}
        </p>

        {awaitingMemberGrants && (
          <div
            className="banner banner-info"
            role="status"
            style={{ marginTop: '0.75rem' }}
            data-testid="node-provisional-lease-waiting-banner"
          >
            <span
              className="badge badge-warning"
              style={{ marginRight: '0.5rem' }}
              data-testid="node-provisional-lease-waiting-badge"
            >
              {t('admin.nodeDetail.provisionalLease.waitingStatus')}
            </span>
            <span data-testid="node-provisional-lease-waiting-copy">
              {t('admin.nodeDetail.provisionalLease.waitingCopy')}
            </span>
          </div>
        )}

        {leaseExpired && (
          <div
            className="alert alert-danger"
            role="alert"
            style={{ marginTop: '0.75rem' }}
            data-testid="node-lease-expired-failure-banner"
          >
            <span
              className="badge badge-danger"
              style={{ marginRight: '0.5rem' }}
              data-testid="node-lease-expired-failure-badge"
            >
              {t('admin.nodeDetail.leaseExpired.status')}
            </span>
            <span data-testid="node-lease-expired-failure-copy">
              {t('admin.nodeDetail.leaseExpired.failureCopy')}
            </span>
          </div>
        )}

        <TableRegion
          label={t('admin.nodeDetail.desiredVsObserved.title')}
          style={{ marginTop: '0.75rem' }}
        >
          <thead>
            <tr>
              <th>{t('admin.nodeDetail.field.setting')}</th>
              <th>{t('admin.nodeDetail.field.desired')}</th>
              <th>{t('admin.nodeDetail.field.observed')}</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>{t('admin.nodeDetail.field.publication')}</td>
              <td>
                <span className="badge badge-info" data-testid="desired-publication">
                  {inWords(
                    publicationIntentLabel(node.publication_intent),
                    node.publication_intent,
                  )}
                </span>
              </td>
              <td>
                <span
                  className={`badge ${
                    node.publication_observed === 'active'
                      ? 'badge-success'
                      : 'badge-warning'
                  }`}
                  data-testid="observed-publication"
                >
                  {inWords(
                    publicationObservedLabel(node.publication_observed),
                    node.publication_observed,
                  )}{' '}
                  (
                  {t('admin.nodeDetail.peerRef', {
                    peer: String(node.netbird_peer_id ?? t('common.unknown')),
                  })}
                  )
                </span>
              </td>
            </tr>
            <tr>
              <td>{t('admin.nodeDetail.field.configGen')}</td>
              <td className="mono" data-testid="desired-config-gen">
                {node.config_generation.desired}
              </td>
              <td className="mono" data-testid="observed-config-gen">
                {node.config_generation.applied ?? t('common.noneYet')}
              </td>
            </tr>
            <tr>
              <td>{t('admin.nodeDetail.field.release')}</td>
              <td className="mono" data-testid="node-desired-release">
                {node.releases.desired_release_id === null
                  ? t('admin.nodeDetail.noReleaseTargeted')
                  : releaseName(node.releases.desired_release_id)}
              </td>
              <td className="mono" data-testid="node-observed-release">
                {t('admin.nodeDetail.releaseObserved', {
                  current:
                    node.releases.current_release_id === null
                      ? t('admin.nodeDetail.releaseNotReported')
                      : releaseName(node.releases.current_release_id),
                  lastGood:
                    node.releases.last_good_release_id === null
                      ? t('admin.nodeDetail.releaseNotReported')
                      : releaseName(node.releases.last_good_release_id),
                })}
              </td>
            </tr>
            <tr>
              <td>{t('admin.nodeDetail.field.memberGroups')}</td>
              <td data-testid="node-attached-groups">
                {attachedGroupIds.length === 0 ? (
                  <span className="text-muted">
                    {t('admin.nodeDetail.attachedGroups.none')}
                  </span>
                ) : (
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                    {attachedGroupIds.map((gid) => (
                      <span
                        key={gid}
                        className="badge badge-info mono"
                        data-testid={`node-attached-group-badge-${gid}`}
                      >
                        {resolveGroupLabel(gid)}
                      </span>
                    ))}
                  </div>
                )}
              </td>
              <td className="mono" data-testid="observed-member-forwarding">
                <div>
                  {t('admin.nodeDetail.forwardingObserved', {
                    value:
                      node.member_forwarding_observed == null
                        ? t('common.notReported')
                        : node.member_forwarding_observed
                          ? t('common.yes')
                          : t('common.no'),
                  })}
                </div>
                {nodeWithReasons.forwarding_block_reasons &&
                  nodeWithReasons.forwarding_block_reasons.length > 0 && (
                    <div
                      style={{
                        display: 'flex',
                        flexWrap: 'wrap',
                        gap: '0.35rem',
                        marginTop: '0.35rem',
                      }}
                      data-testid="node-forwarding-block-reasons"
                    >
                      {nodeWithReasons.forwarding_block_reasons.map((reason) =>
                        reason === 'awaiting_member_grants' ? (
                          <span
                            key={reason}
                            className="badge badge-warning"
                            data-testid="forwarding-block-reason-awaiting_member_grants"
                          >
                            {reason}: {t('admin.nodeDetail.provisionalLease.waitingCopy')}
                          </span>
                        ) : reason === 'lease_expired' ? (
                          <span
                            key={reason}
                            className="badge badge-danger"
                            data-testid="forwarding-block-reason-lease_expired"
                          >
                            {reason}: {t('admin.nodeDetail.leaseExpired.failureCopy')}
                          </span>
                        ) : (
                          <span
                            key={reason}
                            className="badge badge-danger mono"
                            data-testid={`forwarding-block-reason-${reason}`}
                          >
                            {reason}
                          </span>
                        ),
                      )}
                    </div>
                  )}
              </td>
            </tr>
            <tr>
              <td>{t('admin.nodeDetail.field.capacity')}</td>
              <td className="mono" data-testid="node-capacity">
                {node.capacity
                  ? t('admin.nodeDetail.capacityValue', {
                      up: formatBpsMbps(String(node.capacity.up_bps)),
                      down: formatBpsMbps(String(node.capacity.down_bps)),
                    })
                  : t('admin.nodeDetail.capacityNotSet')}
              </td>
              <td data-testid="node-safety-check">
                {t('admin.nodeDetail.safetyCheck', {
                  safety: inWords(
                    safetyStatusLabel(node.safety_status),
                    node.safety_status,
                  ),
                })}
              </td>
            </tr>
          </tbody>
        </TableRegion>
      </section>

      {/* Fields where what the node or its route reports differs from the
          target, as control records them (§17.4, §18.3) */}
      <section className="card" data-testid="node-drift-section">
        <h2>{t('admin.nodeDetail.drift.title')}</h2>
        {node.drift.length === 0 ? (
          <p className="text-muted" data-testid="node-drift-none">
            {t('admin.nodeDetail.drift.none')}
          </p>
        ) : (
          <TableRegion label={t('admin.nodeDetail.drift.title')}>
            <thead>
              <tr>
                <th>{t('admin.nodeDetail.field.setting')}</th>
                <th>{t('admin.nodeDetail.field.desired')}</th>
                <th>{t('admin.nodeDetail.field.observed')}</th>
              </tr>
            </thead>
            <tbody>
              {node.drift.map((d, i) => (
                <tr key={`${d.field}-${i}`} data-testid={`node-drift-row-${i}`}>
                  <td>{inWords(driftFieldLabel(d.field), d.field)}</td>
                  <td className="mono">
                    {d.desired == null
                      ? t('common.none')
                      : inWords(driftValueLabel(d.field, d.desired), d.desired)}
                  </td>
                  <td className="mono">
                    {d.observed == null
                      ? t('common.notReported')
                      : inWords(driftValueLabel(d.field, d.observed), d.observed)}
                  </td>
                </tr>
              ))}
            </tbody>
          </TableRegion>
        )}
      </section>

      {/* Node Update Batch Target & Policy Evidence (§13.12, D-048) */}
      {(node.update || nodeUpdateTarget) && (
        <section className="card" data-testid="node-update-target-evidence-section">
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              flexWrap: 'wrap',
              gap: '0.5rem',
            }}
          >
            <div>
              <h2>{t('admin.nodeDetail.updateEvidenceTitle')}</h2>
              <p
                className="page-subtitle mono"
                style={{ fontSize: '0.8rem' }}
                data-testid="node-update-summary"
              >
                {t(
                  // Once the batch is read the line names the release it
                  // installs; the batch ID stays only while it cannot be read.
                  nodeBatch
                    ? 'admin.nodeDetail.updateSummaryRelease'
                    : node.update?.batch_id
                      ? 'admin.nodeDetail.updateSummary'
                      : 'admin.nodeDetail.updateSummaryNoBatch',
                  {
                    release: nodeBatch ? releaseName(nodeBatch.release_id) : '',
                    batch: String(node.update?.batch_id ?? ''),
                    generation:
                      nodeUpdateTarget?.generation ??
                      node.update?.generation ??
                      t('common.unknown'),
                    state: updateStateCode
                      ? inWords(updateStateLabel(updateStateCode), updateStateCode)
                      : t('common.unknown'),
                  },
                )}
              </p>
            </div>
            {node.update?.batch_id && (
              <Link
                // Once the batch read finds this node, the batch opens on the
                // nodes in its state; until then it opens whole.
                to={batchTargetsAddress(node.update.batch_id, nodeUpdateTarget?.state)}
                className="btn btn-secondary"
                style={{ fontSize: '0.8rem' }}
                data-testid="node-detail-batch-link"
              >
                {t('admin.nodeDetail.openBatch')} →
              </Link>
            )}
          </div>

          {nodeBatchUnreadable && (
            <div style={{ marginTop: '0.75rem' }}>
              <p className="text-muted" style={{ fontSize: '0.85rem' }}>
                {t('admin.nodeDetail.updateBatchUnreadable')}
              </p>
              <ApiErrorAlert
                error={nodeBatchQuery.error}
                testId="node-update-batch-error"
                onRetry={loadRetry(nodeBatchQuery.error, nodeBatchQuery.refetch)}
              />
            </div>
          )}

          <div
            style={{
              display: 'grid',
              gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))',
              gap: '0.75rem',
              marginTop: '0.75rem',
            }}
          >
            <div
              style={{
                padding: '0.6rem 0.75rem',
                background: 'var(--bg-page)',
                borderRadius: 'var(--radius-sm)',
                border: '1px solid var(--color-border)',
              }}
              data-testid="node-detail-target-policy-gen"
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
                {nodeUpdateTarget?.policy_generation != null ? (
                  <span className="badge badge-info">
                    {nodeUpdateTarget.policy_generation}
                  </span>
                ) : nodeTargetUnknown ? (
                  <span className="badge badge-neutral">
                    {t('admin.updates.evidenceUnavailable')}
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
                background: 'var(--bg-page)',
                borderRadius: 'var(--radius-sm)',
                border: '1px solid var(--color-border)',
              }}
              data-testid="node-detail-target-policy-refs"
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
                {nodeUpdateTarget?.policy_refs != null ? (
                  <span className="badge badge-info">
                    {nodeUpdateTarget.policy_refs.length > 0
                      ? nodeUpdateTarget.policy_refs.join(', ')
                      : t('admin.updates.policyRefsNone')}
                  </span>
                ) : nodeTargetUnknown ? (
                  <span className="badge badge-neutral">
                    {t('admin.updates.evidenceUnavailable')}
                  </span>
                ) : (
                  <span className="badge badge-warning">
                    {t('admin.updates.evidenceNotReported')}
                  </span>
                )}
              </div>
            </div>
          </div>

          {/* Retry this node's failed update (§18.1 node detail) */}
          {/* Control retries no update on a revoked or retired node. */}
          {nodeUpdateTarget?.retryable &&
            node.update?.batch_id &&
            !isRevokedOrRetired && (
              <form
                onSubmit={(e) => void handleRetryNodeUpdate(e)}
                noValidate
                style={{ marginTop: '0.75rem' }}
                aria-labelledby="node-update-retry-title"
                data-testid="node-update-retry"
              >
                <h3 id="node-update-retry-title" style={{ fontSize: '0.95rem' }}>
                  {t('admin.nodeDetail.updateRetry.title')}
                </h3>
                <p
                  style={{ fontSize: '0.85rem' }}
                  data-testid="node-update-retry-explain"
                >
                  {t('admin.nodeDetail.updateRetry.explain')}
                </p>
                <div className="form-group">
                  <label htmlFor="node-update-retry-reason">
                    {t('admin.updates.retryReasonLabel')}
                  </label>
                  <input
                    id="node-update-retry-reason"
                    data-testid="node-update-retry-reason"
                    value={retryReason}
                    maxLength={500}
                    aria-required="true"
                    aria-invalid={retryReasonMissing}
                    onChange={(e) => setRetryReason(e.target.value)}
                  />
                  <ReasonRequired
                    show={retryReasonMissing}
                    testId="node-update-retry-reason-required"
                  />
                </div>
                <button
                  type="submit"
                  className="btn btn-secondary"
                  data-testid="node-update-retry-btn"
                >
                  {t('admin.nodeDetail.updateRetry.button')}
                </button>
              </form>
            )}
          {nodeUpdateTarget?.state === 'failed' &&
            !nodeUpdateTarget.retryable &&
            !isRevokedOrRetired && (
              <p
                className="text-muted"
                style={{ fontSize: '0.85rem', marginTop: '0.75rem' }}
                data-testid="node-update-retry-not-allowed"
              >
                {t('admin.nodeDetail.updateRetry.notAllowed')}
              </p>
            )}
          <ApiErrorAlert error={retryError} testId="node-update-retry-error" />
        </section>
      )}

      {/* Publication vs Revoke Machine Identity actions (§5.2, §18.3, D-057) */}
      <section className="card">
        <h2>{t('admin.nodeDetail.pubActions.title')}</h2>

        {!isRevokedOrRetired && (
          <div data-testid="publication-preflight">
            <h3>{t('admin.beforePublish.title')}</h3>
            <div role="status">
              {publicationAdvice.length > 0 && (
                <ul>
                  {publicationAdvice.map((key) => (
                    <li key={key}>{t(key)}</li>
                  ))}
                </ul>
              )}
              <p>{t('admin.beforePublish.verify')}</p>
            </div>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="refresh-publication-checks"
              disabled={nodeQuery.isFetching || savingSettings}
              onClick={() => void nodeQuery.refetch()}
            >
              {t(
                nodeQuery.isFetching
                  ? 'admin.beforePublish.loading'
                  : 'admin.beforePublish.refresh',
              )}
            </button>
          </div>
        )}

        <div
          style={{
            marginTop: '0.75rem',
            padding: '0.75rem',
            background: 'var(--bg-page)',
            borderRadius: 'var(--radius-sm)',
            border: '1px solid var(--color-border)',
          }}
          data-testid="node-publication-groups-editor"
        >
          <div style={{ fontWeight: 600, fontSize: '0.9rem', marginBottom: '0.35rem' }}>
            {t('admin.nodeDetail.attachedGroups.title')}
          </div>
          <div
            style={{
              fontSize: '0.82rem',
              color: 'var(--color-text-muted)',
              marginBottom: '0.5rem',
            }}
          >
            {t('admin.nodeDetail.attachedGroups.selectLabel')}
          </div>
          {availableGroups.length === 0 ? (
            <div className="text-muted" style={{ fontSize: '0.85rem' }}>
              {t('admin.nodeDetail.attachedGroups.none')}
            </div>
          ) : (
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.75rem' }}>
              {availableGroups.map((g) => (
                <label
                  key={g.group_id}
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '0.4rem',
                    fontSize: '0.85rem',
                    cursor: 'pointer',
                  }}
                >
                  <input
                    type="checkbox"
                    data-testid={`pub-group-checkbox-${g.code}`}
                    checked={selectedGroupIds.includes(g.group_id)}
                    onChange={() => toggleGroupSelection(g.group_id)}
                    disabled={isRevokedOrRetired || savingSettings}
                  />
                  <span className="mono" style={{ fontWeight: 600 }}>
                    {g.code}
                  </span>
                  <span>({g.name})</span>
                </label>
              ))}
            </div>
          )}
        </div>

        {!isRevokedOrRetired && (
          <ExitMemberPreview
            name={node.name}
            region={node.region}
            groupNames={selectedGroupIds.map(resolveGroupLabel)}
            noGroupWarning="admin.exitPreview.noGroupTicked"
            unnamedWarning="admin.exitPreview.unnamedHere"
            testId="node-publication-member-view"
          />
        )}

        <div className="form-group" style={{ marginTop: '0.75rem' }}>
          <label htmlFor="node-publication-reason">
            {t('admin.nodeDetail.pubActions.reason')}
          </label>
          <input
            id="node-publication-reason"
            data-testid="node-publication-reason"
            value={publicationReason}
            maxLength={500}
            aria-required="true"
            aria-invalid={publicationReasonMissing}
            disabled={isRevokedOrRetired || savingSettings}
            onChange={(e) => setPublicationReason(e.target.value)}
          />
          <ReasonRequired
            show={publicationReasonMissing}
            testId="node-publication-reason-required"
          />
        </div>

        <div
          style={{
            display: 'flex',
            gap: '0.75rem',
            flexWrap: 'wrap',
            marginTop: '0.75rem',
            marginBottom: '1.25rem',
          }}
        >
          <button
            type="button"
            className="btn btn-primary"
            data-testid="publish-node-btn"
            onClick={() => void handlePublish()}
            disabled={isRevokedOrRetired || savingSettings}
          >
            {t('admin.nodeDetail.pubActions.publishBtn')}
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="unpublish-node-btn"
            onClick={() => void handleUnpublish()}
            disabled={isRevokedOrRetired || savingSettings}
          >
            {t('admin.nodeDetail.pubActions.unpublishBtn')}
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="disable-node-btn"
            onClick={() => void handleDisable()}
            disabled={isRevokedOrRetired || savingSettings}
          >
            {t('admin.nodeDetail.pubActions.disableBtn')}
          </button>
          {MOCK_TOOLS_ENABLED && (
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="simulate-pub-conflict-btn"
              onClick={() => void handlePublish('"0"')}
              disabled={isRevokedOrRetired || savingSettings}
            >
              {t('admin.nodeDetail.attachedGroups.simulateConflictBtn')}
            </button>
          )}
        </div>

        <div
          style={{
            borderTop: '1px solid var(--color-border)',
            paddingTop: '1rem',
          }}
        >
          <h3 style={{ color: 'var(--color-danger)' }}>
            {t('admin.nodeDetail.pubActions.revokeSectionTitle')}
          </h3>
          <p
            style={{
              fontSize: '0.85rem',
              color: 'var(--color-text-muted)',
              marginTop: '0.35rem',
              marginBottom: '0.75rem',
            }}
            data-testid="node-revoke-distinct-note"
          >
            {t('admin.nodeDetail.pubActions.revokeDistinctNote')}
          </p>
          <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
            <button
              id="revoke-node-identity-btn"
              type="button"
              className="btn btn-danger"
              data-testid="revoke-node-identity-btn"
              aria-expanded={endAction === 'revoke'}
              onClick={() => startEndAction('revoke')}
              disabled={isRevokedOrRetired}
            >
              {t('admin.nodeDetail.pubActions.revokeBtn')}
            </button>
            <button
              type="button"
              className="btn btn-danger"
              data-testid="retire-node-btn"
              aria-expanded={endAction === 'retire'}
              onClick={() => startEndAction('retire')}
              disabled={node.lifecycle_state === 'retired'}
            >
              {t('admin.nodeDetail.pubActions.retireBtn')}
            </button>
          </div>
          {node.lifecycle_state === 'revoked' && (
            <p data-testid="node-reinstall" style={{ marginTop: '0.75rem' }}>
              {t('admin.nodeDetail.reinstall.note')}{' '}
              <Link
                to={`/admin/nodes/new?reinstall=${node.node_id}`}
                data-testid="node-reinstall-link"
              >
                {t('admin.nodeDetail.reinstall.link')}
              </Link>
            </p>
          )}
          {endAction === 'revoke' && !isRevokedOrRetired && (
            <form
              onSubmit={(e) => void handleRevoke(e)}
              style={{ marginTop: '1rem' }}
              aria-labelledby="node-revoke-title"
              data-testid="node-revoke-panel"
            >
              <h4 id="node-revoke-title">{t('admin.nodeDetail.revoke.title')}</h4>
              <p data-testid="node-revoke-explain">
                {t('admin.nodeDetail.revoke.explain')}
              </p>
              <p data-testid="node-revoke-afterward">
                {t('admin.nodeDetail.revoke.afterward')}
              </p>
              <div className="form-group">
                <label htmlFor="node-revoke-reason">
                  {t('admin.nodeDetail.revoke.reason')}
                </label>
                <input
                  id="node-revoke-reason"
                  data-testid="node-revoke-reason"
                  value={revokeReason}
                  maxLength={500}
                  aria-required="true"
                  aria-invalid={revokeReasonMissing}
                  onChange={(e) => setRevokeReason(e.target.value)}
                />
                <ReasonRequired
                  show={revokeReasonMissing}
                  testId="node-revoke-reason-required"
                />
              </div>
              <div style={{ display: 'flex', gap: '0.75rem' }}>
                <button
                  type="submit"
                  className="btn btn-danger"
                  data-testid="node-revoke-confirm"
                >
                  {t('admin.nodeDetail.revoke.confirm')}
                </button>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="node-revoke-cancel"
                  onClick={() => setEndAction(null)}
                >
                  {t('admin.nodeDetail.revoke.cancel')}
                </button>
              </div>
            </form>
          )}
          {endAction === 'retire' && node.lifecycle_state !== 'retired' && (
            <div
              role="group"
              style={{ marginTop: '1rem' }}
              aria-labelledby="node-retire-title"
              data-testid="node-retire-panel"
            >
              <h4 id="node-retire-title">{t('admin.nodeDetail.retire.title')}</h4>
              <p data-testid="node-retire-explain">
                {t('admin.nodeDetail.retire.explain')}
              </p>
              <div style={{ display: 'flex', gap: '0.75rem' }}>
                <button
                  type="button"
                  className="btn btn-danger"
                  data-testid="node-retire-confirm"
                  onClick={() => void handleRetire()}
                >
                  {t('admin.nodeDetail.retire.confirm')}
                </button>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="node-retire-cancel"
                  onClick={() => setEndAction(null)}
                >
                  {t('admin.nodeDetail.retire.cancel')}
                </button>
              </div>
            </div>
          )}
        </div>
      </section>

      {/* Edit Node Form with If-Match ETag */}
      <section className="card">
        <h2>{t('admin.nodeDetail.editForm.title')}</h2>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void handleSavePatch();
          }}
          style={{ marginTop: '0.75rem' }}
        >
          <div className="form-grid">
            <div className="form-group">
              <label htmlFor="edit-node-name">
                {t('admin.nodeDetail.editForm.name')}
              </label>
              <input
                id="edit-node-name"
                data-testid="edit-node-name"
                value={settings.name}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, name: e.target.value }))
                }
              />
            </div>
            <div className="form-group">
              <label htmlFor="edit-node-region">
                {t('admin.nodeDetail.editForm.region')}
              </label>
              <input
                id="edit-node-region"
                data-testid="edit-node-region"
                value={settings.region}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, region: e.target.value }))
                }
              />
            </div>
            <div className="form-group">
              <label htmlFor="edit-node-up">{t('admin.nodeDetail.editForm.upBps')}</label>
              <input
                id="edit-node-up"
                data-testid="edit-node-up"
                className="mono"
                inputMode="numeric"
                aria-describedby="edit-node-capacity-hint"
                value={settings.upBps}
                disabled={settings.clearCapacity}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, upBps: e.target.value }))
                }
              />
            </div>
            <div className="form-group">
              <label htmlFor="edit-node-down">
                {t('admin.nodeDetail.editForm.downBps')}
              </label>
              <input
                id="edit-node-down"
                data-testid="edit-node-down"
                className="mono"
                inputMode="numeric"
                aria-describedby="edit-node-capacity-hint"
                value={settings.downBps}
                disabled={settings.clearCapacity}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, downBps: e.target.value }))
                }
              />
            </div>
            <div
              id="edit-node-capacity-hint"
              data-testid="edit-node-capacity-hint"
              style={{
                gridColumn: '1 / -1',
                fontSize: '0.75rem',
                color: 'var(--color-text-muted)',
              }}
            >
              {node.capacity
                ? t('admin.nodeDetail.editForm.capacityHint')
                : t('admin.nodeDetail.editForm.noCapacityHint')}
            </div>
            <div className="form-group">
              <label htmlFor="edit-node-notes">
                {t('admin.nodeDetail.editForm.notes')}
              </label>
              <input
                id="edit-node-notes"
                data-testid="edit-node-notes"
                aria-describedby="edit-node-notes-hint"
                value={settings.notes}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, notes: e.target.value }))
                }
              />
              <div
                id="edit-node-notes-hint"
                style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
              >
                {t('admin.memberDetail.notesHint')}
              </div>
            </div>
            <fieldset
              className="form-group"
              style={{ gridColumn: '1 / -1' }}
              data-testid="edit-node-groups"
            >
              <legend>{t('admin.nodeDetail.editForm.groups')}</legend>
              <ApiErrorAlert
                error={adminGroupsQuery.error}
                testId="edit-node-groups-error"
                onRetry={loadRetry(adminGroupsQuery.error, adminGroupsQuery.refetch)}
              />
              {adminGroupsQuery.isLoading && (
                <div role="status">{t('admin.memberDetail.groupsLoading')}</div>
              )}
              {!adminGroupsQuery.isLoading &&
                !adminGroupsQuery.error &&
                availableGroups.length === 0 &&
                unlistedSettingsGroupIds.length === 0 && (
                  <div data-testid="edit-node-no-groups">
                    {t('admin.memberDetail.noGroups')}{' '}
                    <Link to="/admin/groups">{t('nav.admin.groups')}</Link>
                  </div>
                )}
              {availableGroups.map((g) => (
                <div key={g.group_id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`edit-node-group-${g.group_id}`}
                      checked={settings.groupIds.includes(g.group_id)}
                      onChange={(e) => toggleSettingsGroup(g.group_id, e.target.checked)}
                    />{' '}
                    {g.name} <span className="mono">{g.code}</span>
                  </label>
                </div>
              ))}
              {unlistedSettingsGroupIds.map((id) => (
                <div key={id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`edit-node-group-${id}`}
                      checked={settings.groupIds.includes(id)}
                      onChange={(e) => toggleSettingsGroup(id, e.target.checked)}
                    />{' '}
                    <span className="mono">{id}</span> {t('admin.fup.planGroupNotListed')}
                  </label>
                </div>
              ))}
            </fieldset>
          </div>

          <div className="form-group" style={{ marginBottom: '0.75rem' }}>
            <label
              style={{ display: 'inline-flex', alignItems: 'center', gap: '0.5rem' }}
            >
              <input
                type="checkbox"
                data-testid="clear-capacity-checkbox"
                checked={settings.clearCapacity}
                disabled={!node.capacity}
                onChange={(e) =>
                  setSettings((prev) => ({ ...prev, clearCapacity: e.target.checked }))
                }
              />
              {t('admin.nodeDetail.editForm.clearCapacity')}
            </label>
          </div>

          {settingsProblems.length > 0 && (
            <div
              className="alert alert-danger"
              role="alert"
              data-testid="node-settings-problems"
            >
              <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
                {settingsProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
          {settingsUnchanged && (
            <div role="status" data-testid="node-settings-unchanged">
              {t('admin.memberDetail.settingsUnchanged')}
            </div>
          )}

          <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
            <button
              type="submit"
              className="btn btn-primary"
              data-testid="save-node-patch-btn"
              disabled={savingSettings}
            >
              {t('admin.nodeDetail.editForm.saveBtn')}
            </button>
            {MOCK_TOOLS_ENABLED && (
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="simulate-conflict-btn"
                onClick={() => void handleSavePatch('"0"')}
              >
                {t('admin.nodeDetail.editForm.simulateConflictBtn')}
              </button>
            )}
          </div>
        </form>
      </section>

      {/* Node Checks Detail Table (D-058) */}
      <section className="card" data-testid="node-checks-section">
        <h2>{t('admin.nodeDetail.checks.title')}</h2>
        <TableRegion
          label={t('admin.nodeDetail.checks.title')}
          testId="node-checks-table"
          style={{ marginTop: '0.75rem' }}
        >
          <thead>
            <tr>
              <th>{t('admin.nodeDetail.checks.col.name')}</th>
              <th>{t('admin.nodeDetail.checks.col.status')}</th>
              <th>{t('admin.nodeDetail.checks.col.errorCode')}</th>
              <th>{t('admin.nodeDetail.checks.col.detail')}</th>
              <th>{t('admin.nodeDetail.checks.col.observedAt')}</th>
            </tr>
          </thead>
          <tbody>
            {node.checks.length === 0 ? (
              <tr>
                <td colSpan={5} className="text-muted">
                  {t('admin.nodeDetail.checks.empty')}
                </td>
              </tr>
            ) : (
              node.checks.map((c) => {
                const isWaitingGrants = isProvisionalLeaseWaitingCheck(
                  c,
                  nodeWithReasons.forwarding_block_reasons,
                );
                const codeWords = isWaitingGrants
                  ? t('admin.nodeDetail.provisionalLease.waitingCopy')
                  : nodeErrorWords(c.error_code, locale, t);
                return (
                  <tr key={c.name} data-testid={`node-check-row-${c.name}`}>
                    <td
                      style={{ fontWeight: 600 }}
                      data-testid={`node-check-name-${c.name}`}
                    >
                      {inWords(nodeCheckLabel(c.name), c.name)}
                    </td>
                    <td>
                      <span
                        className={`badge ${
                          isWaitingGrants
                            ? 'badge-warning'
                            : c.status === 'passed'
                              ? 'badge-success'
                              : c.status === 'failed'
                                ? 'badge-danger'
                                : 'badge-warning'
                        }`}
                        data-testid={`node-check-status-${c.name}`}
                        data-status={c.status}
                      >
                        {isWaitingGrants
                          ? t('admin.nodeDetail.provisionalLease.waitingStatus')
                          : inWords(updateHealthResultLabel(c.status), c.status)}
                      </span>
                    </td>
                    <td className="mono" data-testid={`node-check-error-code-${c.name}`}>
                      {c.error_code ?? t('common.none')}
                    </td>
                    <td
                      className="mono"
                      style={{ fontSize: '0.82rem', wordBreak: 'break-word' }}
                      data-testid={`node-check-detail-${c.name}`}
                    >
                      {codeWords
                        ? `${codeWords}${c.detail ? ` — ${c.detail}` : ''}`
                        : (c.detail ?? t('common.none'))}
                    </td>
                    <td
                      style={{ fontSize: '0.8rem' }}
                      data-testid={`node-check-observed-at-${c.name}`}
                    >
                      {formatLocaleWithUtc(c.observed_at, locale)}
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </TableRegion>
      </section>

      <section
        className="card"
        aria-labelledby="node-serving-read-title"
        data-testid="node-serving-read-section"
      >
        <h2 id="node-serving-read-title">{t('admin.nodeDetail.servingRead.title')}</h2>
        <p className="page-subtitle">{t('admin.nodeDetail.servingRead.note')}</p>
        {node.serving_read === undefined ? (
          <p data-testid="node-serving-read-absent">
            {t('admin.nodeDetail.servingRead.absent')}
          </p>
        ) : node.serving_read === null ? (
          <p data-testid="node-serving-read-null">
            {t('admin.nodeDetail.servingRead.null')}
          </p>
        ) : (
          <dl className="usage-outbox-values" data-testid="node-serving-read-values">
            <div>
              <dt>{t('admin.nodeDetail.servingRead.readAt')}</dt>
              <dd data-testid="node-serving-read-time">
                {formatLocaleWithUtc(node.serving_read.read_at, locale)}
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.servingRead.source')}</dt>
              <dd data-testid="node-serving-read-source">
                {t(`admin.nodeDetail.servingRead.${node.serving_read.source}`)}
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.servingRead.generation')}</dt>
              <dd className="mono" data-testid="node-serving-read-generation">
                {node.serving_read.candidate_generation}
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.servingRead.result')}</dt>
              <dd data-testid="node-serving-read-result">
                {t(
                  node.serving_read.verified
                    ? 'admin.nodeDetail.servingRead.verified'
                    : 'admin.nodeDetail.servingRead.rejected',
                )}
              </dd>
            </div>
            <div style={{ gridColumn: '1 / -1' }}>
              <dt>{t('admin.nodeDetail.servingRead.diagnostic')}</dt>
              <dd
                className="mono"
                style={{ whiteSpace: 'pre-wrap' }}
                data-testid="node-serving-read-diagnostic"
              >
                {node.serving_read.diagnostic}
              </dd>
            </div>
          </dl>
        )}
      </section>

      {/* Typed DNS Policy Evidence reported by the node (D-056) */}
      <section className="card" data-testid="node-dns-policy-evidence-section">
        <h2>{t('admin.nodeDetail.dnsEvidence.title')}</h2>
        <div
          className="banner banner-info"
          style={{ marginTop: '0.5rem', marginBottom: '0.75rem', fontSize: '0.85rem' }}
          data-testid="node-dns-evidence-disclaimer"
        >
          {t('admin.nodeDetail.dnsEvidence.disclaimer')}
        </div>
        {node.dns_policy_evidence == null ? (
          <div
            style={{ marginTop: '0.5rem' }}
            data-testid="node-dns-evidence-not-reported"
          >
            <span className="badge badge-warning">
              {t('admin.nodeDetail.dnsEvidence.notReported')}
            </span>
          </div>
        ) : (
          <div>
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))',
                gap: '0.75rem',
                fontSize: '0.85rem',
              }}
            >
              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.documentId')}
                </div>
                <div
                  className="mono"
                  style={{ wordBreak: 'break-all' }}
                  data-testid="node-dns-evidence-document-id"
                >
                  {node.dns_policy_evidence.document_id}
                </div>
              </div>

              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.contentSha256')}
                </div>
                <div
                  className="mono"
                  style={{ wordBreak: 'break-all' }}
                  data-testid="node-dns-evidence-content-sha256"
                >
                  {node.dns_policy_evidence.content_sha256}
                </div>
              </div>

              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.generation')}
                </div>
                <div className="mono" data-testid="node-dns-evidence-generation">
                  {node.dns_policy_evidence.generation}
                </div>
              </div>

              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.outcome')}
                </div>
                <div>
                  <span
                    className={`badge ${
                      node.dns_policy_evidence.outcome === 'applied'
                        ? 'badge-success'
                        : node.dns_policy_evidence.outcome === 'failed'
                          ? 'badge-danger'
                          : 'badge-warning'
                    }`}
                    data-testid="node-dns-evidence-outcome"
                    data-outcome={node.dns_policy_evidence.outcome}
                  >
                    {inWords(
                      dnsApplyResultLabel(node.dns_policy_evidence.outcome),
                      node.dns_policy_evidence.outcome,
                    )}
                  </span>
                </div>
              </div>

              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.appliedAt')}
                </div>
                <div data-testid="node-dns-evidence-applied-at">
                  {formatLocaleWithUtc(node.dns_policy_evidence.applied_at, locale)}
                </div>
              </div>

              <div
                style={{
                  padding: '0.6rem 0.75rem',
                  background: 'var(--bg-page)',
                  borderRadius: 'var(--radius-sm)',
                  border: '1px solid var(--color-border)',
                }}
              >
                <div
                  style={{
                    fontSize: '0.75rem',
                    color: 'var(--color-text-muted)',
                    marginBottom: '0.25rem',
                  }}
                >
                  {t('admin.nodeDetail.dnsEvidence.errorCode')}
                </div>
                <div className="mono" data-testid="node-dns-evidence-error-code">
                  {node.dns_policy_evidence.error_code ?? t('common.none')}
                </div>
              </div>
            </div>

            <div style={{ marginTop: '0.75rem' }} data-testid="node-dns-evidence-feeds">
              <div
                style={{
                  fontSize: '0.82rem',
                  fontWeight: 600,
                  marginBottom: '0.35rem',
                }}
              >
                {t('admin.nodeDetail.dnsEvidence.feedsTitle')}
              </div>
              {node.dns_policy_evidence.feeds.length === 0 ? (
                <div className="text-muted" style={{ fontSize: '0.82rem' }}>
                  {t('admin.nodeDetail.dnsEvidence.feedsEmpty')}
                </div>
              ) : (
                <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.5rem' }}>
                  {node.dns_policy_evidence.feeds.map((f) => (
                    <span
                      key={f.feed_code}
                      className="badge badge-neutral mono"
                      data-testid={`node-dns-evidence-feed-${f.feed_code}`}
                    >
                      {t('admin.nodeDetail.feedEvidence', {
                        feed: String(f.feed_code),
                        rules: String(f.rule_count),
                        sha: f.content_sha256.slice(0, 12),
                      })}
                    </span>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </section>

      {/* Usage outbox is informational; the report does not determine safety. */}
      <section className="card" data-testid="node-usage-outbox-section">
        <h2>{t('admin.nodeDetail.usageOutbox.title')}</h2>
        <p className="page-subtitle" data-testid="node-usage-outbox-note">
          {t('admin.nodeDetail.usageOutbox.informationalNote')}
        </p>
        {usageOutboxState.state === 'absent' ? (
          <p data-testid="node-usage-outbox-absent">
            {t('admin.nodeDetail.usageOutbox.absent')}
          </p>
        ) : usageOutboxState.state === 'null' ? (
          <p data-testid="node-usage-outbox-null">
            {t('admin.nodeDetail.usageOutbox.null')}
          </p>
        ) : (
          <dl className="usage-outbox-values" data-testid="node-usage-outbox-values">
            <div>
              <dt>{t('admin.nodeDetail.usageOutbox.unackedLabel')}</dt>
              <dd data-testid="node-usage-outbox-unacked">
                {groupDigits(String(usageOutboxState.usageOutbox.unacked_event_count))} /{' '}
                {groupDigits(usageOutboxState.usageOutbox.unacked_payload_bytes)} B (
                {formatBytesDual(usageOutboxState.usageOutbox.unacked_payload_bytes)})
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.usageOutbox.ackedThroughLabel')}</dt>
              <dd data-testid="node-usage-outbox-acked-through">
                {usageOutboxState.usageOutbox.central_acked_through} /{' '}
                {usageOutboxState.usageOutbox.last_durable_event_seq}
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.usageOutbox.oldestUnackedAgeLabel')}</dt>
              <dd data-testid="node-usage-outbox-oldest-age">
                {usageOutboxState.usageOutbox.oldest_unacked_at
                  ? `${formatDurationWords(
                      secondsBetween(
                        usageOutboxState.usageOutbox.oldest_unacked_at,
                        usageOutboxState.usageOutbox.observed_at,
                      ),
                      locale,
                      t,
                    )} (${usageOutboxState.usageOutbox.oldest_unacked_at})`
                  : t('common.none')}
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.usageOutbox.archiveBytesLabel')}</dt>
              <dd data-testid="node-usage-outbox-archive-bytes">
                {groupDigits(usageOutboxState.usageOutbox.acked_archive_bytes)} B (
                {formatBytesDual(usageOutboxState.usageOutbox.acked_archive_bytes)})
              </dd>
            </div>
            <div>
              <dt>{t('admin.nodeDetail.usageOutbox.observedAtLabel')}</dt>
              <dd data-testid="node-usage-outbox-observed-at">
                {formatLocaleWithUtc(usageOutboxState.usageOutbox.observed_at, locale)}
              </dd>
            </div>
          </dl>
        )}
      </section>

      <NodeInstallsSection nodeId={node.node_id} />

      {/* Recent Errors & Diagnostics */}
      <section className="card" data-testid="node-recent-errors-section">
        <h2>{t('admin.nodeDetail.errors.title')}</h2>
        {!latestError ? (
          <p style={{ color: 'var(--color-text-muted)', marginTop: '0.5rem' }}>
            {t('admin.nodeDetail.errors.empty')}
          </p>
        ) : (
          <div style={{ marginTop: '0.5rem' }}>
            {earlierErrors.length > 0 ? (
              <p className="text-muted" data-testid="node-errors-count">
                {t('admin.nodeDetail.errors.count', { count: recentErrors.length })}
              </p>
            ) : null}
            <details style={{ marginBottom: '0.5rem' }}>
              <summary
                style={{ cursor: 'pointer', fontWeight: 600 }}
                data-testid="node-latest-error-summary"
              >
                {errorBadge(latestError, 'node-latest-error-badge')}
                {errorText(latestError)}
              </summary>
              <div
                style={{ fontSize: '0.8rem', marginTop: '0.35rem' }}
                data-testid="node-latest-error-reference"
              >
                {errorReference(latestError)}
              </div>
              <div
                style={{
                  fontSize: '0.8rem',
                  padding: '0.5rem',
                  background: 'var(--bg-page)',
                  marginTop: '0.35rem',
                }}
                data-testid="node-latest-error-checks"
              >
                {t('admin.nodeDetail.checksLabel')}{' '}
                {node.checks
                  .map((c) =>
                    t('admin.nodeDetail.checkResult', {
                      check: inWords(nodeCheckLabel(c.name), c.name),
                      result: isProvisionalLeaseWaitingCheck(
                        c,
                        nodeWithReasons.forwarding_block_reasons,
                      )
                        ? t('admin.nodeDetail.provisionalLease.waitingStatus')
                        : inWords(updateHealthResultLabel(c.status), c.status),
                    }),
                  )
                  .join(t('admin.nodeDetail.checkResultSeparator')) || t('common.none')}
              </div>
            </details>
            {earlierErrors.length > 0 ? (
              <ul
                data-testid="node-earlier-errors"
                style={{ listStyle: 'none', padding: 0, margin: 0 }}
              >
                {earlierErrors.map((error, index) => (
                  <li
                    key={`${index}-${error.code}`}
                    data-testid={`node-error-${index + 1}`}
                    style={{ marginBottom: '0.5rem' }}
                  >
                    <div
                      style={{ fontWeight: 600 }}
                      data-testid={`node-error-summary-${index + 1}`}
                    >
                      {errorBadge(error, `node-error-badge-${index + 1}`)}
                      {errorText(error)}
                    </div>
                    <div
                      style={{ fontSize: '0.8rem', marginTop: '0.35rem' }}
                      data-testid={`node-error-reference-${index + 1}`}
                    >
                      {errorReference(error)}
                    </div>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        )}
      </section>
    </div>
  );
}
