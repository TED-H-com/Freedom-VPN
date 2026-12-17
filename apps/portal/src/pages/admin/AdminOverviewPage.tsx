import React from 'react';
import { Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { apiClient, buildAdminOverviewViewModel } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n, type TranslationKey } from '../../i18n';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { useCurrentBatchId } from '../../lib/currentBatch';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  EXIT_COUNT_COLOUR,
  exitCountTone,
  FIRST_EXIT_STEPS,
  type FirstExitStep,
  firstExitSteps,
} from '../../lib/firstExit';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { batchTargetsAddress } from '../../lib/updateWords';

// The update card counts the latest batch's failed, rolled-back and waiting
// nodes; each state with a count opens the batch's targets in that state.
const UPDATE_ATTENTION_LINKS: ReadonlyArray<
  readonly ['failed' | 'rolled_back' | 'waiting_online', TranslationKey]
> = [
  ['failed', 'admin.overview.link.goFailedUpdates'],
  ['rolled_back', 'admin.overview.link.goRolledBackUpdates'],
  ['waiting_online', 'admin.overview.link.goWaitingUpdates'],
];

// Each first-exit step's words, and where its link goes with the link's words.
const FIRST_EXIT_STEP_WORDS: Readonly<
  Record<FirstExitStep, { text: TranslationKey; to: string; link: TranslationKey }>
> = {
  enroll: {
    text: 'admin.overview.firstExit.step.enroll',
    to: '/admin/nodes/new',
    link: 'admin.nodes.addBtn',
  },
  join: {
    text: 'admin.overview.firstExit.step.join',
    to: '/admin/nodes?attention=setup',
    link: 'admin.overview.link.goSetupNodes',
  },
  publish: {
    text: 'admin.overview.firstExit.step.publish',
    to: '/admin/nodes',
    link: 'admin.overview.link.goNodes',
  },
};

// While no node is published, the overview says how members get their first
// exit (§18.2) and marks the steps some node has already got through. Only
// the next step carries a link, so the guide points one way.
function FirstExitGuide({
  steps,
}: {
  steps: Readonly<Record<FirstExitStep, boolean>>;
}): React.ReactElement {
  const { t } = useI18n();
  const next = FIRST_EXIT_STEPS.find((step) => !steps[step]);
  return (
    <section
      className="card"
      aria-labelledby="admin-overview-first-exit-title"
      data-testid="admin-overview-first-exit"
    >
      <h2 id="admin-overview-first-exit-title" className="card-title">
        {t('admin.overview.firstExit.title')}
      </h2>
      <p className="text-muted">{t('admin.overview.firstExit.intro')}</p>
      <ol className="step-list" aria-label={t('admin.overview.firstExit.stepsLabel')}>
        {FIRST_EXIT_STEPS.map((step) => {
          const words = FIRST_EXIT_STEP_WORDS[step];
          const done = steps[step];
          return (
            <li
              key={step}
              className="step-item"
              data-testid={`first-exit-step-${step}`}
              data-step-done={done ? 'true' : 'false'}
            >
              <span className={done ? 'badge badge-success' : 'badge badge-neutral'}>
                {t(
                  done
                    ? 'admin.overview.firstExit.done'
                    : 'admin.overview.firstExit.notYet',
                )}
              </span>
              <span>{t(words.text)}</span>
              {step === next ? <Link to={words.to}>{t(words.link)} →</Link> : null}
            </li>
          );
        })}
      </ol>
    </section>
  );
}

export function AdminOverviewPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const nodesQuery = useQuery({
    queryKey: ['admin', 'nodes', 'all', 'all'],
    queryFn: () => readAllPages((cursor) => apiClient.listNodes(pageQuery(cursor))),
  });
  const membersQuery = useQuery({
    queryKey: ['admin', 'members', 'all'],
    queryFn: () => readAllPages((cursor) => apiClient.listMembers(pageQuery(cursor))),
  });
  // The update card counts the current update: the batch the nodes an update
  // reaches name, never an older one a revoked or retired node still names.
  const currentBatch = useCurrentBatchId(nodesQuery.data?.items);
  const activeBatchId = currentBatch.batchId ?? null;
  const batchQuery = useQuery({
    queryKey: ['admin', 'update-batch', activeBatchId],
    queryFn: () => apiClient.getUpdateBatch(activeBatchId!),
    enabled: Boolean(activeBatchId),
  });

  if (nodesQuery.error || membersQuery.error) {
    return (
      <div data-testid="admin-overview-page">
        <PageLoadFailed
          title={t('nav.admin.overview')}
          error={nodesQuery.error ?? membersQuery.error}
          testId="admin-overview-error"
          onRetry={loadRetry(nodesQuery.error ?? membersQuery.error, () => {
            if (nodesQuery.error) void nodesQuery.refetch();
            if (membersQuery.error) void membersQuery.refetch();
          })}
        />
      </div>
    );
  }

  if (
    nodesQuery.isLoading ||
    membersQuery.isLoading ||
    currentBatch.isLoading ||
    !nodesQuery.data ||
    !membersQuery.data
  ) {
    return (
      <div className="card" role="status">
        {t('admin.overview.loading')}
      </div>
    );
  }

  const d = buildAdminOverviewViewModel(
    nodesQuery.data,
    membersQuery.data,
    batchQuery.data ?? null,
  );
  // A batch read that failed leaves the update count unknown: the count of
  // nodes off their desired release would read as a real answer. So does a
  // failed read of the batches the nodes name, when they name several.
  const batchUnreadable =
    Boolean(currentBatch.error) || (Boolean(batchQuery.error) && !batchQuery.data);
  const batchError = currentBatch.error ?? batchQuery.error;
  const firstExit = firstExitSteps(nodesQuery.data.items, listCutShort(nodesQuery.data));
  const exitTone = exitCountTone(nodesQuery.data.items, d.available_exits_count);

  return (
    <div data-testid="admin-overview-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.overview')}</h1>
          <p className="page-subtitle">{t('admin.overview.subtitle')}</p>
        </div>
        <span className="badge badge-neutral" data-testid="admin-overview-as-of">
          {d.as_of
            ? t('admin.overview.asOf', { asOf: formatLocaleWithUtc(d.as_of, locale) })
            : t('admin.overview.asOfNone')}
        </span>
      </div>

      {listCutShort(nodesQuery.data) ? (
        <div
          className="alert alert-info"
          role="note"
          data-testid="admin-overview-nodes-cut-short"
        >
          {t('admin.overview.nodesCutShort', { count: nodesQuery.data.items.length })}
        </div>
      ) : null}
      {listCutShort(membersQuery.data) ? (
        <div
          className="alert alert-info"
          role="note"
          data-testid="admin-overview-members-cut-short"
        >
          {t('admin.overview.membersCutShort', { count: membersQuery.data.items.length })}
        </div>
      ) : null}

      {batchUnreadable ? (
        <div data-testid="admin-overview-batch-unreadable">
          <p className="text-muted" style={{ fontSize: '0.85rem' }}>
            {t('admin.overview.batchUnreadable')}
          </p>
          <ApiErrorAlert
            error={batchError}
            testId="admin-overview-batch-error"
            onRetry={loadRetry(
              batchError,
              currentBatch.error ? currentBatch.refetch : batchQuery.refetch,
            )}
          />
        </div>
      ) : null}

      {firstExit ? <FirstExitGuide steps={firstExit} /> : null}

      <div className="stat-grid">
        <div
          className="stat-card"
          data-testid="card-available-exits"
          data-exit-tone={exitTone}
        >
          <span className="stat-label">{t('admin.overview.card.availableExits')}</span>
          <span className="stat-value" style={{ color: EXIT_COUNT_COLOUR[exitTone] }}>
            {d.available_exits_count} / {d.total_nodes_count}
          </span>
          <span className="stat-subtext">
            {t('admin.overview.card.availableExitsDesc')}
          </span>
          <Link to="/admin/nodes" style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}>
            {t('admin.overview.link.goNodes')} →
          </Link>
        </div>

        <div className="stat-card" data-testid="card-control-status">
          <span className="stat-label">{t('admin.overview.card.controlStatus')}</span>
          <span className="stat-value">{d.control_online_count}</span>
          <span className="stat-subtext">
            {t('admin.overview.card.controlBreakdown', {
              online: d.control_online_count,
              stale: d.control_stale_count,
              offline: d.control_offline_count,
            })}
          </span>
          <Link
            to="/admin/nodes?control_status=offline"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goOffline')} →
          </Link>
          <Link
            to="/admin/nodes?control_status=stale"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goLate')} →
          </Link>
        </div>

        <div className="stat-card" data-testid="card-safety-failed">
          <span className="stat-label">{t('admin.overview.card.safetyFailed')}</span>
          <span
            className="stat-value"
            style={{
              color:
                d.safety_failed_nodes > 0
                  ? 'var(--color-danger)'
                  : 'var(--color-success)',
            }}
          >
            {d.safety_failed_nodes}
          </span>
          <span className="stat-subtext" data-testid="card-safety-failed-desc">
            {t('admin.overview.card.safetyFailedDesc')}
          </span>
          <Link
            to="/admin/nodes?attention=safety"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goSafetyNodes')} →
          </Link>
        </div>

        <div className="stat-card" data-testid="card-enrollments-pending">
          <span className="stat-label">
            {t('admin.overview.card.enrollmentsPending')}
          </span>
          <span className="stat-value">{d.enrollments_pending_or_failed}</span>
          <span className="stat-subtext">
            {t('admin.overview.card.enrollmentsPendingDesc')}
          </span>
          <Link
            to="/admin/nodes?attention=setup"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goSetupNodes')} →
          </Link>
        </div>

        <div className="stat-card" data-testid="card-update-attention">
          <span className="stat-label">{t('admin.overview.card.updateAttention')}</span>
          <span
            className="stat-value"
            style={{
              color: batchUnreadable
                ? 'var(--color-text-muted)'
                : d.update_attention_nodes > 0
                  ? 'var(--color-warning)'
                  : 'var(--color-success)',
            }}
          >
            {batchUnreadable ? t('common.unknown') : d.update_attention_nodes}
          </span>
          <span className="stat-subtext">
            {t('admin.overview.card.updateAttentionDesc')}
          </span>
          {activeBatchId &&
            batchQuery.data &&
            UPDATE_ATTENTION_LINKS.filter(
              ([state]) => (batchQuery.data?.counts[state] ?? 0) > 0,
            ).map(([state, key]) => (
              <Link
                key={state}
                to={batchTargetsAddress(activeBatchId, state)}
                style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
              >
                {t(key)} →
              </Link>
            ))}
          <Link to="/admin/updates" style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}>
            {t('admin.overview.link.goUpdates')} →
          </Link>
        </div>

        <div className="stat-card" data-testid="card-members">
          <span className="stat-label">{t('admin.overview.card.members')}</span>
          <span className="stat-value">{d.active_members_count}</span>
          <span className="stat-subtext">
            {t('admin.overview.card.membersBreakdown', {
              active: d.active_members_count,
              throttled: d.throttled_members_count,
              inactive: d.suspended_or_expired_members_count,
            })}
          </span>
          <Link to="/admin/members" style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}>
            {t('admin.overview.link.goMembers')} →
          </Link>
          <Link
            to="/admin/members?entitlement_state=suspended"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goSuspended')} →
          </Link>
          <Link
            to="/admin/members?entitlement_state=expired"
            style={{ fontSize: '0.8rem', marginTop: '0.4rem' }}
          >
            {t('admin.overview.link.goExpired')} →
          </Link>
        </div>
      </div>
    </div>
  );
}
