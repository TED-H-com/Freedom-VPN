import React, { useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import {
  apiClient,
  deriveNodeHealthDimensions,
  deriveNodeSummaryPhrase,
  NODE_ATTENTIONS,
  nodeNeedsAttention,
  type NodeSummaryItem,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { PageNumber } from '../../components/common/PageNumber';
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
import { loadRetry } from '../../lib/loadRetry';
import { batchTargetsAddress, updateStateLabel } from '../../lib/updateWords';
import { useGroupName } from '../../lib/useGroupName';
import { useReleaseName } from '../../lib/useReleaseName';
import { TableRegion } from '../../components/common/TableRegion';

export function AdminNodesListPage(): React.ReactElement {
  const { t } = useI18n();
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
  const pubFilter = filters.publication_intent ?? 'all';
  const controlFilter = filters.control_status ?? 'all';
  const lifecycleFilter = filters.lifecycle_state ?? 'all';
  const attentionFilter = attention ?? 'all';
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
    attention,
  );
  const searchText = search.trim().toLowerCase();
  const searching = searchText !== '';
  // Control filters neither by name nor by the kinds of attention the
  // overview counts, so either reads every node that fits the other filters.
  const readsEveryNode = searching || attention !== undefined;

  const nodesQuery = useQuery({
    queryKey: ['admin', 'nodes', pubFilter, controlFilter, lifecycleFilter, cursor],
    queryFn: () => apiClient.listNodes({ ...filters, cursor }),
  });

  // Control has no name search, so a search reads every node that fits the
  // filters and matches here. Searching only the shown page would miss a node
  // on a later page and still say that nothing matched.
  const everyNodeQuery = useQuery({
    queryKey: ['admin', 'nodes', 'every', pubFilter, controlFilter, lifecycleFilter],
    queryFn: () =>
      readAllPages((next) => apiClient.listNodes({ ...filters, ...pageQuery(next) })),
    enabled: readsEveryNode,
  });

  const shownQuery = readsEveryNode ? everyNodeQuery : nodesQuery;
  const nextCursor = nodesQuery.data?.next_cursor ?? null;
  const filteredItems = (shownQuery.data?.items ?? []).filter(
    (node) =>
      (attention === undefined || nodeNeedsAttention(node, attention)) &&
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
        onRetry={loadRetry(shownQuery.error, shownQuery.refetch)}
      />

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
                    <Link
                      to={`/admin/nodes/${node.node_id}`}
                      className="btn btn-secondary"
                      data-testid={`manage-node-${node.node_id}`}
                    >
                      {t('admin.nodes.viewDetail')}
                    </Link>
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
