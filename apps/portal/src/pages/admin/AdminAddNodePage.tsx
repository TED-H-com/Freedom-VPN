import { useQuery } from '@tanstack/react-query';
import React, { useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { apiClient, type EnrollmentCreateResponse, type NodeSummary } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n } from '../../i18n';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { useCopyText } from '../../lib/copyText';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { loadRetry } from '../../lib/loadRetry';
import { useContinuableList } from './AdminFleetUpdatesPage';

// The contract's limits on expires_in_seconds: one minute to 30 days.
const MIN_EXPIRY_SECONDS = 60;
const MAX_EXPIRY_SECONDS = 2592000;

// expirySeconds reads the validity field in hours. An empty field means the
// server's default for the delivery; a number outside the contract's limits is
// refused rather than quietly changed.
function expirySeconds(text: string): number | undefined | 'invalid' {
  const trimmed = text.trim();
  if (trimmed === '') return undefined;
  const hours = Number(trimmed);
  if (!Number.isFinite(hours)) return 'invalid';
  const seconds = Math.round(hours * 3600);
  if (seconds < MIN_EXPIRY_SECONDS || seconds > MAX_EXPIRY_SECONDS) return 'invalid';
  return seconds;
}

function defaultExpiryHours(delivery: 'preinstalled' | 'installer'): string {
  return delivery === 'installer' ? '0.25' : '168';
}

export function AdminAddNodePage(): React.ReactElement {
  const { t, locale } = useI18n();
  const [searchParams] = useSearchParams();
  // A link from a revoked node's page (?reinstall=<node id>) opens the form
  // set to reinstall that node.
  const requestedNodeId = searchParams.get('reinstall') ?? '';
  const [delivery, setDelivery] = useState<'preinstalled' | 'installer'>('preinstalled');
  // '' is a new node; otherwise the ID of the revoked node to reinstall.
  const [target, setTarget] = useState(requestedNodeId);
  // Every field starts empty: the node's name, region and groups are the
  // operator's to choose, and an enrollment needs none of them.
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [groupIds, setGroupIds] = useState<readonly string[]>([]);
  const [expiresHours, setExpiresHours] = useState(defaultExpiryHours('preinstalled'));
  const [notes, setNotes] = useState('');

  const groupsQuery = useContinuableList(['admin', 'groups'], (cursor) =>
    apiClient.listAdminGroups(pageQuery(cursor)),
  );
  const groups = groupsQuery.data?.items ?? [];

  // Control accepts a reinstall only for a node whose installs are all
  // revoked, so the picker offers the revoked nodes, by name.
  const revokedQuery = useQuery({
    queryKey: ['admin', 'nodes', 'revoked'],
    queryFn: () =>
      readAllPages((cursor) =>
        apiClient.listNodes({ lifecycle_state: 'revoked', ...pageQuery(cursor) }),
      ),
  });
  const listedNodes = revokedQuery.data?.items ?? [];
  const listedTarget = listedNodes.find((node) => node.node_id === target);
  // The linked node can be older than the bounded list of revoked nodes.
  // Keep the link selected on a failed lookup until the operator chooses otherwise.
  const lookupTarget = target !== '' && !listedTarget && listCutShort(revokedQuery.data);
  const linkedQuery = useQuery({
    queryKey: ['admin', 'node', target],
    queryFn: () => apiClient.getNode(target),
    enabled: lookupTarget,
  });
  const linked =
    lookupTarget && linkedQuery.isSuccess && !linkedQuery.isFetching
      ? linkedQuery.data.data
      : undefined;
  const linkedTarget = linked?.node_id === target ? linked : undefined;
  const reinstallNode =
    listedTarget ??
    (linkedTarget?.lifecycle_state === 'revoked' ? linkedTarget : undefined);
  const revokedNodes =
    reinstallNode && !listedTarget ? [...listedNodes, reinstallNode] : listedNodes;
  const targetUnread =
    target !== '' && (!revokedQuery.data || (lookupTarget && !linkedTarget));
  const requestedUnavailable =
    requestedNodeId !== '' &&
    target === requestedNodeId &&
    !targetUnread &&
    !reinstallNode;
  const reinstalling = reinstallNode !== undefined || targetUnread;
  const nodeLabel = (node: NodeSummary): string => {
    const name = node.name ?? t('admin.nodes.noName');
    const region = node.region ?? t('admin.nodes.noRegion');
    const label = t('admin.enrollment.form.targetNode', { name, region });
    const sameLabel = revokedNodes.filter(
      (other) => other.name === node.name && other.region === node.region,
    );
    // Two nodes with the same name and region are told apart by their ID.
    return sameLabel.length > 1 ? `${label} (${node.node_id.slice(0, 8)})` : label;
  };

  const expiry = expirySeconds(expiresHours);
  const expiryInvalid = expiry === 'invalid';

  // Held strictly in volatile component memory only (§18.2); never persisted to storage or URL.
  const [createdEnrollment, setCreatedEnrollment] =
    useState<EnrollmentCreateResponse | null>(null);
  // Whether that code reinstalls an existing node, which may still hold its
  // earlier installation and then uses the installer's reenroll command.
  const [createdForReinstall, setCreatedForReinstall] = useState(false);
  const token =
    createdEnrollment?.secret_available && createdEnrollment.token?.trim()
      ? createdEnrollment.token
      : null;
  const [issuing, setIssuing] = useState(false);
  const bannerHeadingRef = useRef<HTMLHeadingElement>(null);
  const [error, setError] = useState<unknown>(null);

  // A new code appears above the form; move focus to it so a keyboard or
  // screen reader user hears that it exists and that it is shown only once.
  useEffect(() => {
    if (createdEnrollment) {
      bannerHeadingRef.current?.focus();
    }
  }, [createdEnrollment]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (issuing || expiry === 'invalid' || targetUnread) {
      return;
    }
    setError(null);
    setIssuing(true);
    setCreatedEnrollment(null);
    try {
      // A reinstall keeps the node's own name, region and groups; control
      // changes none of them, so the form sends only the node.
      const response = await apiClient.createEnrollment(
        reinstallNode
          ? {
              node_id: reinstallNode.node_id,
              delivery,
              expires_in_seconds: expiry,
              notes: notes.trim() || undefined,
            }
          : {
              delivery,
              expires_in_seconds: expiry,
              name: name.trim() || undefined,
              region: region.trim() || undefined,
              member_group_ids: [...groupIds],
              notes: notes.trim() || undefined,
            },
      );
      setCreatedEnrollment(response);
      setCreatedForReinstall(reinstallNode !== undefined);
    } catch (err) {
      setError(err);
    } finally {
      setIssuing(false);
    }
  };

  return (
    <div data-testid="admin-add-node-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.addNode')}</h1>
          <p className="page-subtitle">{t('admin.enrollment.subtitle')}</p>
        </div>
      </div>

      <ApiErrorAlert error={error} testId="create-enrollment-error" />

      {createdEnrollment && !token && (
        <section className="card" data-testid="enrollment-replay">
          <h2 tabIndex={-1} ref={bannerHeadingRef}>
            {t('admin.enrollment.oneTime.replayTitle')}
          </h2>
          <p>{t('admin.enrollment.oneTime.replayHelp')}</p>
          <Link
            to={`/admin/enrollments/${createdEnrollment.enrollment.enrollment_id}`}
            data-testid="navigate-enrollment-status-link"
            onClick={() => setCreatedEnrollment(null)}
          >
            {t('admin.enrollment.oneTime.replayStatus')}{' '}
            {createdEnrollment.enrollment.enrollment_id}
          </Link>
        </section>
      )}

      {createdEnrollment && token && (
        <section
          className="card"
          style={{ borderColor: 'var(--color-warning)', borderWidth: '2px' }}
          data-testid="one-time-enrollment-banner"
        >
          <h2
            ref={bannerHeadingRef}
            tabIndex={-1}
            style={{ color: 'var(--color-warning)' }}
            data-testid="one-time-enrollment-title"
          >
            {t('admin.enrollment.oneTime.bannerTitle')}
          </h2>
          <p style={{ fontSize: '0.875rem', marginTop: '0.4rem' }}>
            {t('admin.enrollment.oneTime.securityNote')}
          </p>

          <div
            className="code-box secret-value"
            style={{
              marginTop: '0.75rem',
              marginBottom: '0.75rem',
              wordBreak: 'break-all',
            }}
            data-testid="one-time-token-value"
          >
            {token}
          </div>

          <EnrollmentCodeActions
            key={createdEnrollment.enrollment.enrollment_id}
            enrollmentId={createdEnrollment.enrollment.enrollment_id}
            token={token}
            onHide={() => setCreatedEnrollment(null)}
          />

          {/* How the code reaches the node: never on a command line (§18.2). */}
          <div style={{ marginTop: '1rem' }} data-testid="one-time-enrollment-use">
            <h3>{t('admin.enrollment.oneTime.useTitle')}</h3>
            <p data-testid="one-time-enrollment-valid-until">
              {t('admin.enrollment.oneTime.useOnce', {
                time: formatLocaleWithUtc(
                  createdEnrollment.enrollment.expires_at,
                  locale,
                ),
              })}
            </p>
            {createdEnrollment.enrollment.delivery === 'installer' ? (
              <>
                <p data-testid="one-time-enrollment-use-installer">
                  {t('admin.enrollment.oneTime.useInstaller')}
                </p>
                {createdForReinstall && (
                  <p data-testid="one-time-enrollment-use-reenroll">
                    {t('admin.enrollment.oneTime.useReenroll')}
                  </p>
                )}
              </>
            ) : (
              <p data-testid="one-time-enrollment-use-preinstalled">
                {t('admin.enrollment.oneTime.usePreinstalled')}
              </p>
            )}
          </div>
        </section>
      )}

      <section className="card">
        <form noValidate onSubmit={(e) => void handleSubmit(e)}>
          <div className="form-group">
            <label htmlFor="enr-target">{t('admin.enrollment.form.target')}</label>
            <select
              id="enr-target"
              data-testid="enr-target-select"
              value={reinstalling ? target : ''}
              aria-describedby="enr-target-hint"
              onChange={(e) => setTarget(e.target.value)}
            >
              <option value="">{t('admin.enrollment.form.targetNew')}</option>
              {targetUnread && (
                <option value={target}>
                  {t('admin.enrollment.form.targetFromLink')}
                </option>
              )}
              {revokedNodes.length > 0 && (
                <optgroup label={t('admin.enrollment.form.targetRevoked')}>
                  {revokedNodes.map((n) => (
                    <option key={n.node_id} value={n.node_id}>
                      {nodeLabel(n)}
                    </option>
                  ))}
                </optgroup>
              )}
            </select>
            <div
              id="enr-target-hint"
              style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
            >
              {t('admin.enrollment.form.targetHint')}
            </div>
            {(revokedQuery.isLoading || (lookupTarget && linkedQuery.isFetching)) && (
              <div role="status">{t('admin.enrollment.form.targetLoading')}</div>
            )}
            <ApiErrorAlert
              error={lookupTarget ? linkedQuery.error : revokedQuery.error}
              testId="enr-target-error"
              onRetry={
                lookupTarget
                  ? loadRetry(linkedQuery.error, linkedQuery.refetch)
                  : loadRetry(revokedQuery.error, revokedQuery.refetch)
              }
            />
            {requestedUnavailable && (
              <div
                className="alert alert-warning"
                role="alert"
                data-testid="enr-reinstall-unavailable"
              >
                {t('admin.enrollment.form.targetUnavailable')}
              </div>
            )}
            {reinstallNode && (
              <p data-testid="enr-reinstall-keeps" style={{ marginTop: '0.5rem' }}>
                {t('admin.enrollment.form.reinstallKeeps')}{' '}
                <Link
                  to={`/admin/nodes/${reinstallNode.node_id}`}
                  data-testid="enr-reinstall-node-link"
                >
                  {t('admin.enrollment.form.reinstallOpenNode')}
                </Link>
              </p>
            )}
          </div>

          <div className="form-grid">
            <div className="form-group">
              <label htmlFor="enr-delivery">{t('admin.enrollment.form.delivery')}</label>
              <select
                id="enr-delivery"
                data-testid="enr-delivery-select"
                value={delivery}
                onChange={(e) => {
                  const next = e.target.value as 'preinstalled' | 'installer';
                  setDelivery(next);
                  setExpiresHours(defaultExpiryHours(next));
                }}
              >
                <option value="preinstalled">
                  {t('admin.enrollment.form.deliveryPreinstalled')}
                </option>
                <option value="installer">
                  {t('admin.enrollment.form.deliveryInstaller')}
                </option>
              </select>
            </div>

            {!reinstalling && (
              <>
                <div className="form-group">
                  <label htmlFor="enr-name">{t('admin.enrollment.form.name')}</label>
                  <input
                    id="enr-name"
                    value={name}
                    onChange={(e) => setName(e.target.value)}
                  />
                </div>

                <div className="form-group">
                  <label htmlFor="enr-region">{t('admin.enrollment.form.region')}</label>
                  <input
                    id="enr-region"
                    value={region}
                    onChange={(e) => setRegion(e.target.value)}
                  />
                </div>
              </>
            )}

            <div className="form-group">
              <label htmlFor="enr-expires">
                {t('admin.enrollment.form.expiresHours')}
              </label>
              <input
                id="enr-expires"
                type="number"
                inputMode="decimal"
                step="any"
                min={0}
                max={720}
                value={expiresHours}
                aria-invalid={expiryInvalid}
                aria-describedby={
                  expiryInvalid
                    ? 'enr-expires-hint enr-expires-problem'
                    : 'enr-expires-hint'
                }
                onChange={(e) => setExpiresHours(e.target.value)}
              />
              <div
                id="enr-expires-hint"
                style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
              >
                {t('admin.enrollment.form.expiresHint')}
              </div>
              {expiryInvalid && (
                <div
                  id="enr-expires-problem"
                  className="text-danger"
                  style={{ fontSize: '0.85rem' }}
                  data-testid="enr-expires-problem"
                >
                  {t('admin.enrollment.form.expiresInvalid')}
                </div>
              )}
            </div>
          </div>

          {!reinstalling && (
            <fieldset className="form-group" data-testid="enr-groups">
              <legend>{t('admin.enrollment.form.groups')}</legend>
              <div
                id="enr-groups-hint"
                style={{ fontSize: '0.75rem', color: 'var(--color-text-muted)' }}
              >
                {t('admin.enrollment.form.groupsHint')}
              </div>
              <ApiErrorAlert
                error={groupsQuery.error}
                testId="enr-groups-error"
                onRetry={loadRetry(groupsQuery.error, groupsQuery.refetch)}
              />
              {groupsQuery.isLoading && (
                <div role="status">{t('admin.enrollment.form.groupsLoading')}</div>
              )}
              {groupsQuery.incomplete && (
                <div>
                  <p>{t('admin.enrollment.form.groupsIncomplete')}</p>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    data-testid="enr-groups-more"
                    disabled={groupsQuery.isFetching}
                    onClick={() => void groupsQuery.loadMore()}
                  >
                    {t(
                      groupsQuery.restart
                        ? 'common.retry'
                        : 'admin.enrollment.form.moreGroups',
                    )}
                  </button>
                </div>
              )}
              {groupsQuery.data && !groupsQuery.incomplete && groups.length === 0 && (
                <div data-testid="enr-no-groups">
                  {t('admin.enrollment.form.noGroups')}{' '}
                  <Link to="/admin/groups">{t('nav.admin.groups')}</Link>
                </div>
              )}
              {groups.map((g) => (
                <div key={g.group_id}>
                  <label>
                    <input
                      type="checkbox"
                      data-testid={`enr-group-${g.group_id}`}
                      aria-describedby="enr-groups-hint"
                      checked={groupIds.includes(g.group_id)}
                      onChange={(e) => {
                        const checked = e.target.checked;
                        setGroupIds((prev) => {
                          const rest = prev.filter((id) => id !== g.group_id);
                          return checked ? [...rest, g.group_id] : rest;
                        });
                      }}
                    />{' '}
                    {g.name} <span className="mono">{g.code}</span>
                  </label>
                </div>
              ))}
            </fieldset>
          )}

          <div className="form-group">
            <label htmlFor="enr-notes">{t('admin.enrollment.form.notes')}</label>
            <input
              id="enr-notes"
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
            />
          </div>

          <button
            type="submit"
            className="btn btn-primary"
            data-testid="create-enrollment-submit-btn"
            disabled={issuing || targetUnread}
          >
            {t('admin.enrollment.form.submitBtn')}
          </button>
        </form>
      </section>
    </div>
  );
}

// The copy result belongs to this enrollment. Unmounting it also detaches
// any clipboard write still waiting for the browser.
function EnrollmentCodeActions({
  token,
  enrollmentId,
  onHide,
}: {
  token: string;
  enrollmentId: string;
  onHide: () => void;
}) {
  const { t } = useI18n();
  const tokenCopy = useCopyText();
  return (
    <>
      <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
        <button
          type="button"
          className="btn btn-primary"
          data-testid="copy-enrollment-token-btn"
          onClick={() => void tokenCopy.copy(token)}
        >
          {tokenCopy.state === 'copied'
            ? t('common.copied')
            : t('admin.enrollment.oneTime.copyBtn')}
        </button>

        <Link
          to={`/admin/enrollments/${enrollmentId}`}
          className="btn btn-secondary"
          data-testid="navigate-enrollment-status-link"
          onClick={onHide}
        >
          {t('admin.enrollment.oneTime.viewStatusBtn')}
        </Link>
      </div>
      {tokenCopy.state === 'failed' && (
        <div
          className="alert alert-warning"
          role="alert"
          style={{ marginTop: '0.75rem' }}
          data-testid="copy-enrollment-token-failed"
        >
          {t('admin.enrollment.oneTime.copyFailed')}
        </div>
      )}
    </>
  );
}
