import React, { useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { apiClient } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useI18n } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { enrollmentBadgeClass, enrollmentStateLabel } from '../../lib/enrollmentWords';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { useGroupName } from '../../lib/useGroupName';

export function AdminEnrollmentDetailPage(): React.ReactElement {
  const { enrollmentId = '' } = useParams<{ enrollmentId: string }>();
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const groupName = useGroupName();
  const [actionError, setActionError] = useState<unknown>(null);
  const [revokeOpen, setRevokeOpen] = useState(false);
  const [revokeReason, setRevokeReason] = useState('');
  const [revokeReasonMissing, setRevokeReasonMissing] = useState(false);

  const enrollmentQuery = useQuery({
    queryKey: ['admin', 'enrollment', enrollmentId],
    queryFn: () => apiClient.getEnrollment(enrollmentId),
    enabled: Boolean(enrollmentId),
  });

  if (enrollmentQuery.error) {
    return (
      <div data-testid="admin-enrollment-detail-page">
        <PageLoadFailed
          title={t('admin.enrollment.detail.title')}
          error={enrollmentQuery.error}
          testId="enrollment-detail-error"
          onRetry={loadRetry(enrollmentQuery.error, enrollmentQuery.refetch)}
        />
      </div>
    );
  }

  if (enrollmentQuery.isLoading || !enrollmentQuery.data) {
    return (
      <div className="card" role="status">
        {t('admin.enrollment.detail.loading')}
      </div>
    );
  }

  const record = enrollmentQuery.data;
  const stateKey = enrollmentStateLabel(record.state);

  const openRevoke = () => {
    setRevokeOpen(true);
    setRevokeReason('');
    setRevokeReasonMissing(false);
    setActionError(null);
  };

  // Control keeps the operator's reason in the audit log, so nothing is sent
  // until one is typed. A refusal keeps the panel and the typed reason.
  const handleRevoke = async (e: React.FormEvent) => {
    e.preventDefault();
    const reason = revokeReason.trim();
    setRevokeReasonMissing(reason === '');
    if (reason === '') {
      return;
    }
    setActionError(null);
    try {
      await apiClient.revokeEnrollment(record.enrollment_id, reason);
      setRevokeOpen(false);
      setRevokeReason('');
      await queryClient.invalidateQueries({
        queryKey: ['admin', 'enrollment', enrollmentId],
      });
    } catch (err) {
      setActionError(err);
    }
  };

  return (
    <div data-testid="admin-enrollment-detail-page">
      <div style={{ marginBottom: '0.75rem' }}>
        <Link to="/admin/nodes">{t('admin.nodeDetail.back')}</Link>
      </div>

      <div className="page-header">
        <div>
          <h1>{t('admin.enrollment.detail.title')}</h1>
          <p className="page-subtitle mono">ID: {record.enrollment_id}</p>
        </div>
        <span
          className={`badge ${enrollmentBadgeClass(record.state)}`}
          data-testid="enrollment-state-badge"
          data-state={record.state}
        >
          {t('admin.enrollment.detail.stateLabel', {
            state: stateKey ? t(stateKey) : record.state,
          })}
        </span>
      </div>

      <div
        className="alert alert-warning"
        role="status"
        data-testid="enrollment-secret-gone-notice"
      >
        <p style={{ margin: 0 }}>{t('admin.enrollment.detail.secretGone')}</p>
        {record.state === 'pending' && (
          <p style={{ margin: '0.5rem 0 0' }} data-testid="enrollment-secret-lost">
            {t('admin.enrollment.detail.secretLost')}
          </p>
        )}
      </div>

      {record.state === 'pending' && record.delivery === 'preinstalled' && (
        <div className="alert alert-info" data-testid="enrollment-preinstalled-network">
          {t('admin.enrollment.detail.preinstalledNetwork')}
        </div>
      )}

      <ApiErrorAlert error={actionError} testId="enrollment-revoke-error" />

      <div className="card">
        <dl className="form-grid">
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.enrollment.detail.plannedName')}
            </dt>
            <dd data-testid="enrollment-planned-name">
              {record.name ?? t('common.none')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.enrollment.detail.plannedRegion')}
            </dt>
            <dd data-testid="enrollment-planned-region">
              {record.region ?? t('common.none')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.enrollment.form.delivery')}</dt>
            <dd data-testid="enrollment-delivery" data-value={record.delivery}>
              {t(
                record.delivery === 'installer'
                  ? 'admin.enrollment.detail.deliveryInstaller'
                  : 'admin.enrollment.detail.deliveryPreinstalled',
              )}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.enrollment.detail.plannedGroups')}
            </dt>
            <dd data-testid="enrollment-planned-groups">
              {record.member_group_ids.length === 0 ? (
                <span className="text-muted">
                  {t('admin.nodeDetail.attachedGroups.none')}
                </span>
              ) : (
                <span style={{ display: 'flex', flexWrap: 'wrap', gap: '0.35rem' }}>
                  {record.member_group_ids.map((gid) => (
                    <span key={gid} className="badge badge-info">
                      {groupName(gid)}
                    </span>
                  ))}
                </span>
              )}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.enrollment.detail.notes')}</dt>
            <dd data-testid="enrollment-notes" style={{ whiteSpace: 'pre-wrap' }}>
              {record.notes ?? t('common.none')}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.enrollment.detail.createdAt')}</dt>
            <dd data-testid="enrollment-created-at">
              {formatLocaleWithUtc(record.created_at, locale)}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>{t('admin.enrollment.detail.expiresAt')}</dt>
            <dd data-testid="enrollment-expires-at">
              {formatLocaleWithUtc(record.expires_at, locale)}
            </dd>
          </div>
          <div>
            <dt style={{ fontWeight: 600 }}>
              {t('admin.enrollment.detail.secretAvailable')}
            </dt>
            <dd data-testid="secret-available-flag" data-value="false">
              {t('common.no')}
            </dd>
          </div>
          {record.consumed_at !== null && (
            <div>
              <dt style={{ fontWeight: 600 }}>
                {t('admin.enrollment.detail.consumedAt')}
              </dt>
              <dd data-testid="enrollment-consumed-at">
                {formatLocaleWithUtc(record.consumed_at, locale)}
              </dd>
            </div>
          )}
          {record.revoked_at !== null && (
            <div>
              <dt style={{ fontWeight: 600 }}>
                {t('admin.enrollment.detail.revokedAt')}
              </dt>
              <dd data-testid="enrollment-revoked-at">
                {formatLocaleWithUtc(record.revoked_at, locale)}
              </dd>
            </div>
          )}
        </dl>

        <p>
          <Link to={`/admin/nodes/${record.node_id}`} data-testid="enrollment-node-link">
            {t('admin.updates.openNodePage')}
          </Link>
        </p>

        {record.state === 'pending' && (
          <button
            type="button"
            className="btn btn-danger"
            data-testid="revoke-enrollment-btn"
            aria-expanded={revokeOpen}
            aria-controls="enrollment-revoke-panel"
            onClick={openRevoke}
          >
            {t('admin.enrollment.detail.revokeBtn')}
          </button>
        )}
        {record.state === 'pending' && revokeOpen && (
          <form
            id="enrollment-revoke-panel"
            onSubmit={(e) => void handleRevoke(e)}
            style={{ marginTop: '1rem' }}
            aria-labelledby="enrollment-revoke-title"
            data-testid="enrollment-revoke-panel"
          >
            <h2 id="enrollment-revoke-title" style={{ fontSize: '1.05rem' }}>
              {t('admin.enrollment.revoke.title')}
            </h2>
            <p data-testid="enrollment-revoke-explain">
              {t('admin.enrollment.revoke.explain')}
            </p>
            <div className="form-group">
              <label htmlFor="enrollment-revoke-reason">
                {t('admin.enrollment.revoke.reason')}
              </label>
              <input
                id="enrollment-revoke-reason"
                data-testid="enrollment-revoke-reason"
                value={revokeReason}
                maxLength={500}
                aria-required="true"
                aria-invalid={revokeReasonMissing}
                onChange={(e) => setRevokeReason(e.target.value)}
              />
              <ReasonRequired
                show={revokeReasonMissing}
                testId="enrollment-revoke-reason-required"
              />
            </div>
            <div style={{ display: 'flex', gap: '0.75rem' }}>
              <button
                type="submit"
                className="btn btn-danger"
                data-testid="enrollment-revoke-confirm"
              >
                {t('admin.enrollment.revoke.confirm')}
              </button>
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="enrollment-revoke-cancel"
                onClick={() => setRevokeOpen(false)}
              >
                {t('admin.enrollment.revoke.cancel')}
              </button>
            </div>
          </form>
        )}
      </div>
    </div>
  );
}
