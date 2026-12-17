import { useQuery } from '@tanstack/react-query';
import React, { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { apiClient, type EnrollmentCreateResponse } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { useI18n } from '../../i18n';
import { pageQuery, readAllPages } from '../../lib/allPages';
import { useCopyText } from '../../lib/copyText';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { loadRetry } from '../../lib/loadRetry';

export function AdminAddNodePage(): React.ReactElement {
  const { t, locale } = useI18n();
  const [delivery, setDelivery] = useState<'preinstalled' | 'installer'>('preinstalled');
  const [reinstallNodeId, setReinstallNodeId] = useState('');
  // Every field starts empty: the node's name, region and groups are the
  // operator's to choose, and an enrollment needs none of them.
  const [name, setName] = useState('');
  const [region, setRegion] = useState('');
  const [groupIds, setGroupIds] = useState<readonly string[]>([]);
  const [expiresHours, setExpiresHours] = useState(168);
  const [notes, setNotes] = useState('');

  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((cursor) => apiClient.listAdminGroups(pageQuery(cursor))),
  });
  const groups = groupsQuery.data?.items ?? [];

  // Held strictly in volatile component memory only (§18.2); never persisted to storage or URL.
  const [createdEnrollment, setCreatedEnrollment] =
    useState<EnrollmentCreateResponse | null>(null);
  // Whether that code reinstalls an existing node, which may still hold its
  // earlier installation and then uses the installer's reenroll command.
  const [createdForReinstall, setCreatedForReinstall] = useState(false);
  const tokenCopy = useCopyText();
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
    setError(null);
    tokenCopy.reset();
    try {
      const hours = Number(expiresHours) || (delivery === 'installer' ? 0.25 : 168);
      const clampedSeconds = Math.min(604800, Math.max(60, Math.round(hours * 3600)));
      const response = await apiClient.createEnrollment({
        node_id: reinstallNodeId.trim() || undefined,
        delivery,
        expires_in_seconds: clampedSeconds,
        name: name.trim() || undefined,
        region: region.trim() || undefined,
        member_group_ids: [...groupIds],
        notes: notes.trim() || undefined,
      });
      setCreatedEnrollment(response);
      setCreatedForReinstall(reinstallNodeId.trim() !== '');
    } catch (err) {
      setError(err);
    }
  };

  const handleCopy = async () => {
    if (!createdEnrollment?.token) return;
    await tokenCopy.copy(createdEnrollment.token);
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

      {createdEnrollment && (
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
            className="code-box"
            style={{
              marginTop: '0.75rem',
              marginBottom: '0.75rem',
              wordBreak: 'break-all',
            }}
            data-testid="one-time-token-value"
          >
            {createdEnrollment.token}
          </div>

          <div style={{ display: 'flex', gap: '0.75rem', flexWrap: 'wrap' }}>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="copy-enrollment-token-btn"
              onClick={() => void handleCopy()}
            >
              {tokenCopy.state === 'copied'
                ? t('common.copied')
                : t('admin.enrollment.oneTime.copyBtn')}
            </button>

            <Link
              to={`/admin/enrollments/${createdEnrollment.enrollment.enrollment_id}`}
              className="btn btn-secondary"
              data-testid="navigate-enrollment-status-link"
              onClick={() => setCreatedEnrollment(null)}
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
        <form onSubmit={(e) => void handleSubmit(e)}>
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
                  setExpiresHours(next === 'installer' ? 0.25 : 168);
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

            <div className="form-group">
              <label htmlFor="enr-reinstall-node-id">
                {t('admin.enrollment.form.reinstallNodeId')}
              </label>
              <input
                id="enr-reinstall-node-id"
                data-testid="enr-reinstall-node-id-input"
                className="mono"
                value={reinstallNodeId}
                placeholder={t('admin.enrollment.form.reinstallNodeIdPlaceholder')}
                onChange={(e) => setReinstallNodeId(e.target.value)}
              />
            </div>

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

            <div className="form-group">
              <label htmlFor="enr-expires">
                {t('admin.enrollment.form.expiresHours')}
              </label>
              <input
                id="enr-expires"
                type="number"
                step="0.25"
                min={0.25}
                max={168}
                value={expiresHours}
                onChange={(e) => setExpiresHours(Number(e.target.value))}
              />
            </div>
          </div>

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
            {groupsQuery.data && groups.length === 0 && (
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
          >
            {t('admin.enrollment.form.submitBtn')}
          </button>
        </form>
      </section>
    </div>
  );
}
