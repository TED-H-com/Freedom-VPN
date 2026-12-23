import React, { useRef, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  apiClient,
  ApiError,
  deriveNodeHealthDimensions,
  deriveNodeSummaryPhrase,
  NODE_ATTENTIONS,
  nodeNeedsAttention,
  type NodeSummaryItem,
  type OperationResource,
  type PublicationIntent,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ConflictDialog } from '../../components/common/ConflictDialog';
import { ExitMemberPreview } from '../../components/common/ExitMemberPreview';
import { ModalDialog } from '../../components/common/ModalDialog';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PageNumber } from '../../components/common/PageNumber';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useI18n, type TranslationKey } from '../../i18n';
import {
  CONTROL_STATUSES,
  controlStatusLabel,
  LIFECYCLE_STATES,
  lifecycleStateLabel,
  PUBLICATION_INTENTS,
  publicationIntentLabel,
  publicationObservedLabel,
  safetyStatusLabel,
} from '../../lib/nodeStateWords';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { describeFieldError, type FieldErrorLike } from '../../lib/fieldErrors';
import { loadRetry } from '../../lib/loadRetry';
import { type NodeNameDraft, nodeNamePatch } from '../../lib/nodeSettings';
import { batchTargetsAddress, updateStateLabel } from '../../lib/updateWords';
import { useGroupName } from '../../lib/useGroupName';
import { useReleaseName } from '../../lib/useReleaseName';
import { TableRegion } from '../../components/common/TableRegion';

// What each row offers: every publication intent other than the node's own,
// then revoking the node's identity, with the node page's own words for it.
// A revoked or retired node offers none of these, as on its node page; a
// revoked one offers its reinstall code instead.
interface RowAction {
  kind: PublicationIntent | 'revoke';
  button: TranslationKey;
  title: TranslationKey;
  explain: readonly TranslationKey[];
  reason: TranslationKey;
  confirm: TranslationKey;
  cancel: TranslationKey;
}

const ROW_ACTIONS: readonly RowAction[] = [
  {
    kind: 'published',
    button: 'admin.nodeDetail.pubActions.publishBtn',
    title: 'admin.nodes.rowAction.publishTitle',
    explain: ['admin.nodes.rowAction.publishExplain'],
    reason: 'admin.nodeDetail.pubActions.reason',
    confirm: 'admin.nodeDetail.pubActions.publishBtn',
    cancel: 'admin.nodes.rowAction.cancel',
  },
  {
    kind: 'unpublished',
    button: 'admin.nodeDetail.pubActions.unpublishBtn',
    title: 'admin.nodes.rowAction.unpublishTitle',
    explain: ['admin.nodes.rowAction.unpublishExplain'],
    reason: 'admin.nodeDetail.pubActions.reason',
    confirm: 'admin.nodeDetail.pubActions.unpublishBtn',
    cancel: 'admin.nodes.rowAction.cancel',
  },
  {
    kind: 'disabled',
    button: 'admin.nodeDetail.pubActions.disableBtn',
    title: 'admin.nodes.rowAction.disableTitle',
    explain: ['admin.nodes.rowAction.disableExplain'],
    reason: 'admin.nodeDetail.pubActions.reason',
    confirm: 'admin.nodeDetail.pubActions.disableBtn',
    cancel: 'admin.nodes.rowAction.cancel',
  },
  {
    kind: 'revoke',
    button: 'admin.nodes.rowAction.revokeBtn',
    title: 'admin.nodes.rowAction.revokeTitle',
    explain: ['admin.nodeDetail.revoke.explain', 'admin.nodeDetail.revoke.afterward'],
    reason: 'admin.nodeDetail.revoke.reason',
    confirm: 'admin.nodeDetail.revoke.confirm',
    cancel: 'admin.nodeDetail.revoke.cancel',
  },
];

function rowActionsFor(node: NodeSummaryItem): readonly RowAction[] {
  if (node.lifecycle_state === 'revoked' || node.lifecycle_state === 'retired') {
    return [];
  }
  return ROW_ACTIONS.filter((action) => action.kind !== node.publication_intent);
}

// The group filter's value for nodes no member group may use. Group IDs are
// UUIDs, so it never names a group.
const NO_GROUP = 'none';

export function AdminNodesListPage(): React.ReactElement {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const nodeName = (node: NodeSummaryItem): string =>
    node.name ?? t('admin.nodes.noName');
  // A change started from a row: the node, the change and the operation
  // control accepted for it.
  const [pending, setPending] = useState<{
    node: NodeSummaryItem;
    action: RowAction;
  } | null>(null);
  const reasonRef = useRef<HTMLInputElement>(null);
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  const [sending, setSending] = useState(false);
  const [sendError, setSendError] = useState<unknown>(null);
  const [conflictError, setConflictError] = useState<ApiError | null>(null);
  const [started, setStarted] = useState<{
    node: NodeSummaryItem;
    operation: OperationResource;
  } | null>(null);

  const openRowAction = (node: NodeSummaryItem, action: RowAction) => {
    setNamed(null);
    setPending({ node, action });
    setReason('');
    setReasonMissing(false);
    setSendError(null);
  };
  const closeRowAction = () => {
    if (!sending) setPending(null);
  };

  // Naming a node and picking its member groups from its row (§18.2 step 4).
  // A new name or region alone is stored at once; a change of groups also
  // changes the node's policy, so it starts an operation the list follows.
  const [naming, setNaming] = useState<NodeSummaryItem | null>(null);
  const [nameDraft, setNameDraft] = useState<NodeNameDraft>({
    name: '',
    region: '',
    groupIds: [],
  });
  const [nameProblems, setNameProblems] = useState<FieldErrorLike[]>([]);
  const [nameUnchanged, setNameUnchanged] = useState(false);
  const [nameSaving, setNameSaving] = useState(false);
  const [nameError, setNameError] = useState<unknown>(null);
  const [named, setNamed] = useState<string | null>(null);

  const openNaming = (node: NodeSummaryItem) => {
    setPending(null);
    setNaming(node);
    setNameDraft({
      name: node.name ?? '',
      region: node.region ?? '',
      groupIds: [...node.member_group_ids],
    });
    setNameProblems([]);
    setNameUnchanged(false);
    setNameError(null);
    setNamed(null);
  };
  const closeNaming = () => {
    if (!nameSaving) setNaming(null);
  };
  const toggleNameGroup = (groupId: string, checked: boolean) => {
    setNameDraft((prev) => {
      const rest = prev.groupIds.filter((id) => id !== groupId);
      return { ...prev, groupIds: checked ? [...rest, groupId] : rest };
    });
  };

  const saveNaming = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!naming || nameSaving) return;
    const node = naming;
    const { patch, problems } = nodeNamePatch(nameDraft, node);
    setNameProblems(problems);
    const unchanged = problems.length === 0 && Object.keys(patch).length === 0;
    setNameUnchanged(unchanged);
    if (problems.length > 0 || unchanged) return;
    setNameSaving(true);
    setNameError(null);
    try {
      // Sent at the version this row was read at, so a change someone made
      // since then is a conflict to reload, never overwritten.
      const updated = await apiClient.updateNode(
        node.node_id,
        patch,
        `"${node.resource_version}"`,
        `row-name:${node.node_id}:${node.resource_version}:${JSON.stringify(patch)}`,
      );
      setNaming(null);
      if ('config_generation' in updated.data) {
        setNamed(patch.name ?? nodeName(node));
      } else {
        // A change of groups goes to the node; a new name is already stored,
        // so the progress names the node by it.
        setStarted({
          node: { ...node, name: patch.name ?? node.name },
          operation: updated.data,
        });
      }
      await queryClient.invalidateQueries({ queryKey: ['admin', 'nodes'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', node.node_id] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setNaming(null);
        setConflictError(err);
      } else {
        setNameError(err);
      }
    } finally {
      setNameSaving(false);
    }
  };

  const sendRowAction = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!pending || sending) return;
    const typed = reason.trim();
    setReasonMissing(typed === '');
    if (typed === '') return;
    const { node, action } = pending;
    // The version this row was read at: a change someone made since then is
    // a conflict to reload, never silently overwritten. The node's member
    // groups are left out, so they stay as they are.
    const ifMatch = `"${node.resource_version}"`;
    const actionId = `row-${action.kind}:${node.node_id}:${node.resource_version}:${typed}`;
    setSending(true);
    setSendError(null);
    try {
      const operation =
        action.kind === 'published'
          ? await apiClient.publishNode(node.node_id, typed, ifMatch, actionId)
          : action.kind === 'unpublished'
            ? await apiClient.unpublishNode(node.node_id, typed, ifMatch, actionId)
            : action.kind === 'disabled'
              ? await apiClient.disableNode(node.node_id, typed, ifMatch, actionId)
              : await apiClient.revokeNode(node.node_id, typed, ifMatch, actionId);
      setPending(null);
      setReason('');
      setStarted({ node, operation });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'nodes'] });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'node', node.node_id] });
    } catch (err) {
      if (err instanceof ApiError && err.status === 412) {
        setPending(null);
        setConflictError(err);
      } else {
        setSendError(err);
      }
    } finally {
      setSending(false);
    }
  };
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const updateJobLine = (state: string): string =>
    t('admin.nodes.updateJob', { state: inWords(updateStateLabel(state), state) });
  const releaseName = useReleaseName();
  const groupName = useGroupName();
  const [search, setSearch] = useState('');
  // The filters live in the address, so the overview's cards can open the
  // list already filtered to the nodes they count, and a filtered list can
  // be shared or reloaded.
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const filters = {
    publication_intent: PUBLICATION_INTENTS.find(
      (v) => v === searchParams.get('publication_intent'),
    ),
    control_status: CONTROL_STATUSES.find(
      (v) => v === searchParams.get('control_status'),
    ),
    lifecycle_state: LIFECYCLE_STATES.find(
      (v) => v === searchParams.get('lifecycle_state'),
    ),
  };
  const attention = NODE_ATTENTIONS.find((v) => v === searchParams.get('attention'));
  // Control takes a region as the contract allows it (1 to 64 characters)
  // and matches it exactly. It has no group filter, so a group, or
  // NO_GROUP for nodes no member group may use, is matched here. "all" is
  // each picker's own value for no filter.
  const regionParam = searchParams.get('region') ?? '';
  const region =
    regionParam.length >= 1 && regionParam.length <= 64 && regionParam !== 'all'
      ? regionParam
      : undefined;
  const groupParam = searchParams.get('group') ?? '';
  const group = groupParam !== '' && groupParam !== 'all' ? groupParam : undefined;
  const pubFilter = filters.publication_intent ?? 'all';
  const controlFilter = filters.control_status ?? 'all';
  const lifecycleFilter = filters.lifecycle_state ?? 'all';
  const attentionFilter = attention ?? 'all';
  const regionFilter = region ?? 'all';
  const groupFilter = group ?? 'all';
  const setFilter = (name: string, value: string) => {
    const next = new URLSearchParams(searchParams);
    if (value === 'all') {
      next.delete(name);
    } else {
      next.set(name, value);
    }
    setSearchParams(next, { replace: true });
  };
  // A page token belongs to one set of filters, so a change of address
  // starts again from the first page.
  const [paging, setPaging] = useState<{
    locationKey: string;
    cursor?: string;
    history: Array<string | undefined>;
  }>({ locationKey: location.key, history: [] });
  const cursor = paging.locationKey === location.key ? paging.cursor : undefined;
  const cursorHistory = paging.locationKey === location.key ? paging.history : [];

  const filtered = Boolean(
    filters.publication_intent ||
      filters.control_status ||
      filters.lifecycle_state ||
      region ||
      group ||
      attention,
  );
  const searchText = search.trim().toLowerCase();
  const searching = searchText !== '';
  // Control filters neither by name, by member group nor by the kinds of
  // attention the overview counts, so any of them reads every node that fits
  // the other filters.
  const readsEveryNode = searching || attention !== undefined || group !== undefined;
  const controlFilters = { ...filters, region };

  const nodesQuery = useQuery({
    queryKey: [
      'admin',
      'nodes',
      pubFilter,
      controlFilter,
      lifecycleFilter,
      regionFilter,
      cursor,
    ],
    queryFn: () => apiClient.listNodes({ ...controlFilters, cursor }),
  });

  // Control has no name search, so a search reads every node that fits the
  // filters and matches here. Searching only the shown page would miss a node
  // on a later page and still say that nothing matched.
  const everyNodeQuery = useQuery({
    queryKey: [
      'admin',
      'nodes',
      'every',
      pubFilter,
      controlFilter,
      lifecycleFilter,
      regionFilter,
    ],
    queryFn: () =>
      readAllPages((next) =>
        apiClient.listNodes({ ...controlFilters, ...pageQuery(next) }),
      ),
    enabled: readsEveryNode,
  });

  // The region picker offers the regions the nodes have, read from every
  // node with no filter (the same read as a search with no filter), so it
  // never offers a region that no node has. A region in the address that no
  // node has, or that the read cut short, stays chosen and is offered too.
  const regionsQuery = useQuery({
    queryKey: ['admin', 'nodes', 'every', 'all', 'all', 'all', 'all'],
    queryFn: () => readAllPages((next) => apiClient.listNodes(pageQuery(next))),
  });
  const regionOptions = Array.from(
    new Set([
      ...(regionsQuery.data?.items ?? []).flatMap((node) =>
        node.region ? [node.region] : [],
      ),
      ...(region ? [region] : []),
    ]),
  ).sort((a, b) => a.localeCompare(b));
  // The group picker offers the operator's member groups, from the same read
  // the group names come from, and a group in the address that the list does
  // not have.
  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((next) => apiClient.listAdminGroups(pageQuery(next))),
  });
  const groupOptions = (groupsQuery.data?.items ?? []).map((g) => g.group_id);
  if (group !== undefined && group !== NO_GROUP && !groupOptions.includes(group)) {
    groupOptions.push(group);
  }
  // The name dialog offers the same groups. A saved or ticked group missing
  // from the list still shows, so unticking it can be undone; until the list
  // arrives, every group would look unlisted.
  const listedGroupIds = new Set((groupsQuery.data?.items ?? []).map((g) => g.group_id));
  const unlistedNameGroupIds =
    naming && groupsQuery.data
      ? [...new Set([...naming.member_group_ids, ...nameDraft.groupIds])].filter(
          (id) => !listedGroupIds.has(id),
        )
      : [];

  const shownQuery = readsEveryNode ? everyNodeQuery : nodesQuery;
  const nextCursor = nodesQuery.data?.next_cursor ?? null;
  const filteredItems = (shownQuery.data?.items ?? []).filter(
    (node) =>
      (attention === undefined || nodeNeedsAttention(node, attention)) &&
      (group === undefined ||
        (group === NO_GROUP
          ? node.member_group_ids.length === 0
          : node.member_group_ids.includes(group))) &&
      (!searching ||
        (node.name ?? '').toLowerCase().includes(searchText) ||
        (node.region ?? '').toLowerCase().includes(searchText) ||
        node.node_id.toLowerCase().includes(searchText)),
  );
  const emptyKey: TranslationKey = shownQuery.isPending
    ? 'admin.nodes.loading'
    : shownQuery.isError
      ? 'admin.nodes.loadFailed'
      : searching
        ? 'admin.nodes.noMatch'
        : filtered
          ? 'admin.nodes.noneInFilters'
          : 'admin.nodes.noneYet';

  const renderDimensionBadge = (
    testId: string,
    ok: boolean,
    labelTrue: string,
    labelFalse: string,
  ) => (
    <span
      className={`badge ${ok ? 'badge-success' : 'badge-danger'}`}
      data-testid={testId}
    >
      {ok ? labelTrue : labelFalse}
    </span>
  );

  const renderSummaryPhrase = (node: NodeSummaryItem) => {
    const phraseCode = deriveNodeSummaryPhrase(node);
    const key = `node.summary.${phraseCode}` as TranslationKey;
    const isServing = phraseCode === 'online_serving';
    const isWarning =
      phraseCode === 'rolled_back_serving' || phraseCode === 'stale_unconfirmed';
    return (
      <span
        className={`badge ${
          isWarning ? 'badge-warning' : isServing ? 'badge-success' : 'badge-danger'
        }`}
        data-testid={`node-summary-${node.node_id}`}
      >
        {t(key)}
      </span>
    );
  };

  return (
    <div data-testid="admin-nodes-list-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.nodes')}</h1>
          <p className="page-subtitle">{t('admin.nodes.subtitle')}</p>
        </div>
        <div style={{ display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
          <Link to="/admin/nodes/new" className="btn btn-primary">
            + {t('admin.nodes.addBtn')}
          </Link>
          <Link to="/admin/updates" className="btn btn-secondary">
            {t('admin.nodes.fleetUpdateBtn')}
          </Link>
        </div>
      </div>

      <ApiErrorAlert
        error={shownQuery.error}
        testId="admin-nodes-error"
        onRetry={loadRetry(shownQuery.error, () => {
          void shownQuery.refetch();
          // The region picker's read failed with the list's, so it retries
          // with it.
          if (regionsQuery.isError) void regionsQuery.refetch();
        })}
      />

      <ConflictDialog
        error={conflictError}
        onReload={() => {
          setConflictError(null);
          void queryClient.invalidateQueries({ queryKey: ['admin', 'nodes'] });
        }}
      />

      {started && (
        <div data-testid="node-row-action-started">
          <p data-testid="node-row-action-started-text">
            {t('admin.nodes.rowAction.started', { node: nodeName(started.node) })}
          </p>
          <OperationBanner
            operation={started.operation}
            onDismiss={() => setStarted(null)}
            onTerminal={() => {
              void queryClient.invalidateQueries({ queryKey: ['admin', 'nodes'] });
            }}
          />
        </div>
      )}

      {named !== null && (
        <p role="status" className="alert alert-info" data-testid="node-row-name-saved">
          {t('admin.nodes.rowName.saved', { node: named })}
        </p>
      )}

      {naming && (
        <ModalDialog
          labelledBy="node-row-name-title"
          testId="node-row-name-dialog"
          onCancel={closeNaming}
        >
          <form onSubmit={(event) => void saveNaming(event)}>
            <h2 id="node-row-name-title" style={{ marginTop: 0 }}>
              {t('admin.nodes.rowName.title', { node: nodeName(naming) })}
            </h2>
            <p
              className="mono"
              style={{ fontSize: '0.8rem', color: 'var(--color-text-muted)' }}
              data-testid="node-row-name-identity"
            >
              {naming.node_id}
            </p>
            <p data-testid="node-row-name-explain">{t('admin.nodes.rowName.explain')}</p>
            <div className="form-group">
              <label htmlFor="node-row-name-name">
                {t('admin.nodeDetail.editForm.name')}
              </label>
              <input
                id="node-row-name-name"
                data-testid="node-row-name-name"
                value={nameDraft.name}
                disabled={nameSaving}
                onChange={(event) =>
                  setNameDraft((prev) => ({ ...prev, name: event.target.value }))
                }
              />
            </div>
            <div className="form-group">
              <label htmlFor="node-row-name-region">
                {t('admin.nodeDetail.editForm.region')}
              </label>
              <input
                id="node-row-name-region"
                data-testid="node-row-name-region"
                value={nameDraft.region}
                disabled={nameSaving}
                onChange={(event) =>
                  setNameDraft((prev) => ({ ...prev, region: event.target.value }))
                }
              />
            </div>
            <fieldset className="form-group" data-testid="node-row-name-groups">
              <legend>{t('admin.nodeDetail.editForm.groups')}</legend>
              <ApiErrorAlert
                error={groupsQuery.error}
                testId="node-row-name-groups-error"
                onRetry={loadRetry(groupsQuery.error, groupsQuery.refetch)}
              />
              {groupsQuery.isLoading && (
                <div role="status">{t('admin.memberDetail.groupsLoading')}</div>
              )}
              {!groupsQuery.isLoading &&
                !groupsQuery.error &&
                listedGroupIds.size === 0 &&
                unlistedNameGroupIds.length === 0 && (
                  <div data-testid="node-row-name-no-groups">
                    {t('admin.memberDetail.noGroups')}{' '}
                    <Link to="/admin/groups">{t('nav.admin.groups')}</Link>
                  </div>
                )}
              {(groupsQuery.data?.items ?? []).map((g) => (
                <div key={g.group_id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`node-row-name-group-${g.group_id}`}
                      checked={nameDraft.groupIds.includes(g.group_id)}
                      disabled={nameSaving}
                      onChange={(e) => toggleNameGroup(g.group_id, e.target.checked)}
                    />{' '}
                    {g.name} <span className="mono">{g.code}</span>
                  </label>
                </div>
              ))}
              {unlistedNameGroupIds.map((id) => (
                <div key={id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`node-row-name-group-${id}`}
                      checked={nameDraft.groupIds.includes(id)}
                      disabled={nameSaving}
                      onChange={(e) => toggleNameGroup(id, e.target.checked)}
                    />{' '}
                    <span className="mono">{id}</span> {t('admin.fup.planGroupNotListed')}
                  </label>
                </div>
              ))}
              {nameDraft.groupIds.length === 0 && (
                <p
                  className="alert alert-warning"
                  style={{ margin: '0.5rem 0 0' }}
                  data-testid="node-row-name-no-group-ticked"
                >
                  {t('admin.exitPreview.noGroupTicked')}
                </p>
              )}
            </fieldset>
            {nameProblems.length > 0 && (
              <div
                className="alert alert-danger"
                role="alert"
                data-testid="node-row-name-problems"
              >
                <ul style={{ margin: 0, paddingLeft: '1.25rem' }}>
                  {nameProblems.map((fe) => (
                    <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                  ))}
                </ul>
              </div>
            )}
            {nameUnchanged && (
              <div role="status" data-testid="node-row-name-unchanged">
                {t('admin.memberDetail.settingsUnchanged')}
              </div>
            )}
            <ApiErrorAlert error={nameError} testId="node-row-name-error" />
            <div
              style={{
                display: 'flex',
                gap: '0.75rem',
                justifyContent: 'flex-end',
                marginTop: '1rem',
              }}
            >
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="node-row-name-cancel"
                disabled={nameSaving}
                onClick={closeNaming}
              >
                {t('admin.nodes.rowAction.cancel')}
              </button>
              <button
                type="submit"
                className="btn btn-primary"
                data-testid="node-row-name-save"
                disabled={nameSaving}
              >
                {t('admin.nodes.rowName.save')}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      {pending && (
        <ModalDialog
          labelledBy="node-row-action-title"
          testId="node-row-action-dialog"
          initialFocus={reasonRef}
          onCancel={closeRowAction}
        >
          <form onSubmit={(event) => void sendRowAction(event)}>
            <h2 id="node-row-action-title" style={{ marginTop: 0 }}>
              {t(pending.action.title, { node: nodeName(pending.node) })}
            </h2>
            <p
              className="mono"
              style={{ fontSize: '0.8rem', color: 'var(--color-text-muted)' }}
              data-testid="node-row-action-identity"
            >
              {pending.node.node_id} · {pending.node.region ?? t('admin.nodes.noRegion')}
            </p>
            <div data-testid="node-row-action-explain">
              {pending.action.explain.map((key) => (
                <p key={key}>{t(key)}</p>
              ))}
            </div>
            {pending.action.kind === 'published' && (
              <ExitMemberPreview
                name={pending.node.name}
                region={pending.node.region}
                groupNames={pending.node.member_group_ids.map(groupName)}
                noGroupWarning="admin.exitPreview.noGroupOnNode"
                unnamedWarning="admin.exitPreview.unnamedOnNodePage"
                testId="node-row-action-member-view"
              />
            )}
            {pending.action.kind === 'published' &&
              (pending.node.name === null ||
                pending.node.region === null ||
                pending.node.member_group_ids.length === 0) && (
                <p>
                  <button
                    type="button"
                    className="btn btn-secondary btn-sm"
                    data-testid="node-row-action-name-first"
                    disabled={sending}
                    onClick={() => openNaming(pending.node)}
                  >
                    {t('admin.nodes.rowName.first')}
                  </button>
                </p>
              )}
            <div className="form-group">
              <label htmlFor="node-row-action-reason">{t(pending.action.reason)}</label>
              <input
                ref={reasonRef}
                id="node-row-action-reason"
                data-testid="node-row-action-reason"
                value={reason}
                maxLength={500}
                aria-required="true"
                aria-invalid={reasonMissing}
                disabled={sending}
                onChange={(event) => setReason(event.target.value)}
              />
              <ReasonRequired
                show={reasonMissing}
                testId="node-row-action-reason-required"
              />
            </div>
            <ApiErrorAlert error={sendError} testId="node-row-action-error" />
            <div
              style={{
                display: 'flex',
                gap: '0.75rem',
                justifyContent: 'flex-end',
                marginTop: '1rem',
              }}
            >
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="node-row-action-cancel"
                disabled={sending}
                onClick={closeRowAction}
              >
                {t(pending.action.cancel)}
              </button>
              <button
                type="submit"
                className={`btn ${
                  pending.action.kind === 'published' ? 'btn-primary' : 'btn-danger'
                }`}
                data-testid="node-row-action-confirm"
                disabled={sending}
              >
                {t(pending.action.confirm)}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

      <div className="card">
        <div className="form-grid" style={{ marginBottom: '1rem' }}>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-search">{t('admin.nodes.filter.search')}</label>
            <input
              id="node-search"
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t('admin.nodes.filter.searchPlaceholder')}
            />
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-region-filter">{t('admin.nodes.filter.region')}</label>
            <select
              id="node-region-filter"
              value={regionFilter}
              onChange={(e) => setFilter('region', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {regionOptions.map((v) => (
                <option key={v} value={v}>
                  {v}
                </option>
              ))}
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-group-filter">{t('admin.nodes.filter.group')}</label>
            <select
              id="node-group-filter"
              value={groupFilter}
              onChange={(e) => setFilter('group', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {groupOptions.map((gid) => (
                <option key={gid} value={gid}>
                  {groupName(gid)}
                </option>
              ))}
              <option value={NO_GROUP}>
                {t('admin.nodeDetail.attachedGroups.none')}
              </option>
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-pub-filter">{t('admin.nodes.filter.publication')}</label>
            <select
              id="node-pub-filter"
              value={pubFilter}
              onChange={(e) => setFilter('publication_intent', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {PUBLICATION_INTENTS.map((v) => (
                <option key={v} value={v}>
                  {inWords(publicationIntentLabel(v), v)}
                </option>
              ))}
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-ctrl-filter">{t('admin.nodes.filter.control')}</label>
            <select
              id="node-ctrl-filter"
              value={controlFilter}
              onChange={(e) => setFilter('control_status', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {CONTROL_STATUSES.map((v) => (
                <option key={v} value={v}>
                  {inWords(controlStatusLabel(v), v)}
                </option>
              ))}
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-lifecycle-filter">
              {t('admin.nodes.filter.lifecycle')}
            </label>
            <select
              id="node-lifecycle-filter"
              value={lifecycleFilter}
              onChange={(e) => setFilter('lifecycle_state', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              {LIFECYCLE_STATES.map((v) => (
                <option key={v} value={v}>
                  {inWords(lifecycleStateLabel(v), v)}
                </option>
              ))}
            </select>
          </div>

          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="node-attention-filter">
              {t('admin.nodes.filter.attention')}
            </label>
            <select
              id="node-attention-filter"
              value={attentionFilter}
              onChange={(e) => setFilter('attention', e.target.value)}
            >
              <option value="all">{t('admin.nodes.filter.all')}</option>
              <option value="safety">{t('admin.nodes.filter.attention.safety')}</option>
              <option value="setup">{t('admin.nodes.filter.attention.setup')}</option>
            </select>
          </div>
        </div>

        {readsEveryNode && everyNodeQuery.data && (
          <p
            className="text-muted"
            role="status"
            data-testid="nodes-search-scope"
            style={{ margin: '0 0 0.75rem' }}
          >
            {listCutShort(everyNodeQuery.data)
              ? t('admin.nodes.searchCutShort', {
                  matched: filteredItems.length,
                  read: everyNodeQuery.data.items.length,
                })
              : t('admin.nodes.searchScope', {
                  matched: filteredItems.length,
                  read: everyNodeQuery.data.items.length,
                })}
          </p>
        )}

        <TableRegion label={t('nav.admin.nodes')} testId="nodes-table">
          <thead>
            <tr>
              <th>{t('admin.nodes.col.node')}</th>
              <th>{t('admin.nodes.col.groups')}</th>
              <th>{t('admin.nodes.col.publication')}</th>
              <th>{t('admin.nodes.col.controlOnline')}</th>
              <th>{t('admin.nodes.col.dataAvailable')}</th>
              <th>{t('admin.nodes.col.policyValid')}</th>
              <th>{t('admin.nodes.col.updateComplete')}</th>
              <th>{t('admin.nodes.col.summary')}</th>
              <th>{t('admin.nodes.col.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {filteredItems.length === 0 && (
              <tr>
                <td
                  colSpan={9}
                  data-testid="nodes-empty-row"
                  data-empty={emptyKey}
                  style={{ textAlign: 'center', color: 'var(--text-muted)' }}
                >
                  {t(emptyKey)}
                </td>
              </tr>
            )}
            {filteredItems.map((node) => {
              const health = deriveNodeHealthDimensions(node);
              const controlWords = inWords(
                controlStatusLabel(node.control_status),
                node.control_status,
              );
              return (
                <tr key={node.node_id} data-testid={`node-row-${node.node_id}`}>
                  <td>
                    <div
                      style={{ fontWeight: 600 }}
                      data-testid={`node-name-${node.node_id}`}
                    >
                      {node.name ?? (
                        <span className="text-muted">{t('admin.nodes.noName')}</span>
                      )}
                    </div>
                    <div
                      style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
                      data-testid={`node-identity-${node.node_id}`}
                    >
                      <span className="mono">{node.node_id}</span> ·{' '}
                      <span data-testid={`node-region-${node.node_id}`}>
                        {node.region ?? t('admin.nodes.noRegion')}
                      </span>{' '}
                      ·{' '}
                      {inWords(
                        lifecycleStateLabel(node.lifecycle_state),
                        node.lifecycle_state,
                      )}
                    </div>
                  </td>
                  <td data-testid={`node-groups-${node.node_id}`}>
                    {node.member_group_ids.length === 0 ? (
                      <span className="text-muted">
                        {t('admin.nodeDetail.attachedGroups.none')}
                      </span>
                    ) : (
                      <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                        {node.member_group_ids.map((gid) => (
                          <span key={gid} className="badge badge-info">
                            {groupName(gid)}
                          </span>
                        ))}
                      </div>
                    )}
                  </td>
                  <td>
                    <div style={{ fontSize: '0.8rem' }}>
                      {t('admin.nodes.publicationDesired')}{' '}
                      <span
                        className="badge badge-info"
                        data-testid={`node-publication-desired-${node.node_id}`}
                      >
                        {inWords(
                          publicationIntentLabel(node.publication_intent),
                          node.publication_intent,
                        )}
                      </span>
                    </div>
                    <div style={{ fontSize: '0.8rem', marginTop: '0.2rem' }}>
                      {t('admin.nodes.publicationObserved')}{' '}
                      <span
                        className={`badge ${
                          node.publication_observed === 'active'
                            ? 'badge-success'
                            : 'badge-warning'
                        }`}
                        data-testid={`node-publication-observed-${node.node_id}`}
                      >
                        {inWords(
                          publicationObservedLabel(node.publication_observed),
                          node.publication_observed,
                        )}
                      </span>
                    </div>
                  </td>
                  <td>
                    {renderDimensionBadge(
                      `node-control-${node.node_id}`,
                      health.control_online,
                      controlWords,
                      controlWords,
                    )}
                  </td>
                  <td>
                    {renderDimensionBadge(
                      `node-data-path-${node.node_id}`,
                      health.data_path_available,
                      t('admin.nodes.dataPath.forwarding'),
                      t('admin.nodes.dataPath.stopped'),
                    )}
                  </td>
                  <td>
                    {renderDimensionBadge(
                      `node-policy-${node.node_id}`,
                      health.policy_and_isolation_valid,
                      t('admin.nodes.policy.valid'),
                      node.safety_status === 'passed'
                        ? t('admin.nodes.policy.notApplied')
                        : inWords(
                            safetyStatusLabel(node.safety_status),
                            node.safety_status,
                          ),
                    )}
                  </td>
                  <td>
                    <div>
                      {renderDimensionBadge(
                        `node-update-${node.node_id}`,
                        health.update_complete,
                        t('admin.nodes.update.current'),
                        t('admin.nodes.update.attention'),
                      )}
                    </div>
                    <div
                      style={{ fontSize: '0.75rem', marginTop: '0.2rem' }}
                      data-testid={`node-releases-${node.node_id}`}
                    >
                      <span className="mono">
                        {node.releases.current_release_id === null
                          ? t('common.notReported')
                          : releaseName(node.releases.current_release_id)}
                      </span>{' '}
                      →{' '}
                      <span className="mono">
                        {node.releases.desired_release_id === null
                          ? t('common.none')
                          : releaseName(node.releases.desired_release_id)}
                      </span>
                    </div>
                    {node.update && (
                      <div
                        style={{ fontSize: '0.75rem', marginTop: '0.2rem' }}
                        data-testid={`node-update-job-${node.node_id}`}
                      >
                        {node.update.batch_id === null ? (
                          updateJobLine(node.update.state)
                        ) : (
                          // The line opens the node's batch on the nodes in
                          // the same state, where this node's row is.
                          <Link
                            to={batchTargetsAddress(
                              node.update.batch_id,
                              node.update.state,
                            )}
                            data-testid={`node-update-job-link-${node.node_id}`}
                          >
                            {updateJobLine(node.update.state)}
                          </Link>
                        )}
                      </div>
                    )}
                  </td>
                  <td>{renderSummaryPhrase(node)}</td>
                  <td>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                      <Link
                        to={`/admin/nodes/${node.node_id}`}
                        className="btn btn-secondary"
                        data-testid={`manage-node-${node.node_id}`}
                      >
                        {t('admin.nodes.viewDetail')}
                      </Link>
                      {rowActionsFor(node).length > 0 && (
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          data-testid={`node-row-name-${node.node_id}`}
                          aria-label={t('admin.nodes.rowAction.forNode', {
                            action: t('admin.nodes.rowName.button'),
                            node: nodeName(node),
                          })}
                          onClick={() => openNaming(node)}
                        >
                          {t('admin.nodes.rowName.button')}
                        </button>
                      )}
                      {rowActionsFor(node).map((action) => (
                        <button
                          key={action.kind}
                          type="button"
                          className="btn btn-secondary btn-sm"
                          data-testid={`node-row-${action.kind}-${node.node_id}`}
                          aria-label={t('admin.nodes.rowAction.forNode', {
                            action: t(action.button),
                            node: nodeName(node),
                          })}
                          onClick={() => openRowAction(node, action)}
                        >
                          {t(action.button)}
                        </button>
                      ))}
                      {node.lifecycle_state === 'revoked' && (
                        <Link
                          to={`/admin/nodes/new?reinstall=${node.node_id}`}
                          className="btn btn-secondary btn-sm"
                          data-testid={`node-row-reinstall-${node.node_id}`}
                          aria-label={t('admin.nodes.rowAction.forNode', {
                            action: t('admin.nodeDetail.reinstall.link'),
                            node: nodeName(node),
                          })}
                        >
                          {t('admin.nodeDetail.reinstall.link')}
                        </Link>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>

        {!readsEveryNode && (cursorHistory.length > 0 || nextCursor) && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginTop: '1rem',
            }}
            data-testid="nodes-pagination"
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="nodes-prev-page-btn"
              disabled={cursorHistory.length === 0}
              onClick={() =>
                setPaging({
                  locationKey: location.key,
                  cursor: cursorHistory[cursorHistory.length - 1],
                  history: cursorHistory.slice(0, -1),
                })
              }
            >
              {t('common.pagination.prev')}
            </button>
            <PageNumber pagesBack={cursorHistory.length} testId="nodes-page-number" />
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="nodes-next-page-btn"
              disabled={!nextCursor}
              onClick={() => {
                if (nextCursor) {
                  setPaging({
                    locationKey: location.key,
                    cursor: nextCursor,
                    history: [...cursorHistory, cursor],
                  });
                }
              }}
            >
              {t('common.pagination.next')}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
