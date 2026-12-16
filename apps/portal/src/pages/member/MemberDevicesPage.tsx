import React, { useEffect, useRef, useState } from 'react';
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  apiClient,
  isDeviceAuthorizationUnconfirmed,
  type DeviceStatus,
  type OperationResource,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import {
  MemberSupportContact,
  useMemberSupportEmail,
} from '../../components/common/MemberSupportContact';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PageNumber } from '../../components/common/PageNumber';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { devicePlatformLabel } from '../../lib/memberWords';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';

const DEVICE_STATUS_LABEL: Record<DeviceStatus, TranslationKey> = {
  pending: 'member.devices.state.pending',
  authorized: 'member.devices.state.authorized',
  rejected_over_limit: 'member.devices.state.rejected_over_limit',
  revoked: 'member.devices.state.revoked',
};

export function MemberDevicesPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();
  const supportEmail = useMemberSupportEmail();

  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [error, setError] = useState<unknown>(null);
  // The device the member asked to revoke; nothing is sent until they confirm.
  const [confirmDevice, setConfirmDevice] = useState<{ id: string; name: string } | null>(
    null,
  );
  const [isRevoking, setIsRevoking] = useState(false);
  const confirmButtonRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (confirmDevice !== null) {
      confirmButtonRef.current?.focus();
    }
  }, [confirmDevice]);
  // Control returns the devices a page at a time; the cursor is an opaque
  // token, and the earlier cursors take the member back a page.
  const [cursor, setCursor] = useState<string | undefined>(undefined);
  const [cursorHistory, setCursorHistory] = useState<string[]>([]);

  const devicesQuery = useQuery({
    queryKey: ['member', 'devices', cursor ?? ''],
    queryFn: () => apiClient.listMemberDevices(cursor ? { cursor } : undefined),
    placeholderData: keepPreviousData,
  });

  if (devicesQuery.error) {
    // A later page that fails to load keeps the way back to the pages before.
    return (
      <div data-testid="member-devices-page">
        <PageLoadFailed
          title={t('member.devices.title')}
          error={devicesQuery.error}
          testId="member-devices-error"
          onRetry={loadRetry(devicesQuery.error, devicesQuery.refetch)}
        />
        {cursorHistory.length > 0 && (
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="member-devices-prev-page-btn"
            onClick={() => {
              const prev = cursorHistory[cursorHistory.length - 1];
              setCursorHistory((h) => h.slice(0, -1));
              setCursor(prev || undefined);
            }}
          >
            {t('common.pagination.prev')}
          </button>
        )}
      </div>
    );
  }

  if (devicesQuery.isLoading || !devicesQuery.data) {
    return (
      <div className="card" role="status">
        {t('member.devices.loading')}
      </div>
    );
  }

  const { items, device_limit, authorized_count, next_cursor } = devicesQuery.data;
  const platformName = (platform: string | null | undefined): string => {
    const key = devicePlatformLabel(platform ?? 'unknown');
    return key ? t(key) : String(platform);
  };

  // The key lasts until control answers, so a retry after no answer replays
  // the same revoke and a later revoke of the same device is a new command.
  const handleRevoke = async () => {
    if (confirmDevice === null || isRevoking) {
      return;
    }
    setError(null);
    setIsRevoking(true);
    try {
      const op = await apiClient.revokeMemberDevice(confirmDevice.id);
      setActiveOp(op);
      setConfirmDevice(null);
      await queryClient.invalidateQueries({ queryKey: ['member', 'devices'] });
      await queryClient.invalidateQueries({ queryKey: ['member', 'me'] });
    } catch (err) {
      setError(err);
    } finally {
      setIsRevoking(false);
    }
  };

  return (
    <div data-testid="member-devices-page">
      <div className="page-header">
        <div>
          <h1>{t('member.devices.title')}</h1>
          <p className="page-subtitle">{t('member.devices.quotaHelp')}</p>
        </div>
        <span className="badge badge-info mono" data-testid="device-quota-badge">
          {device_limit === null
            ? t('member.devices.authorizedCount', { used: authorized_count })
            : t('member.devices.quotaSummary', {
                used: authorized_count,
                limit: device_limit,
              })}
        </span>
      </div>

      <div
        className="alert alert-info"
        role="note"
        data-testid="member-devices-add-guide"
      >
        {t('member.devices.addGuide')}
      </div>

      {device_limit !== null && authorized_count >= device_limit && (
        <div
          className="alert alert-warning"
          role="status"
          data-testid="device-limit-warning"
        >
          {t('member.devices.quotaSummary', {
            used: authorized_count,
            limit: device_limit,
          })}
        </div>
      )}

      <OperationBanner
        operation={activeOp}
        scope="member"
        supportEmail={supportEmail}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['member', 'devices'] });
          void queryClient.invalidateQueries({ queryKey: ['member', 'me'] });
        }}
      />

      <ApiErrorAlert error={error} testId="member-device-action-error" />

      {confirmDevice !== null && (
        <div
          className="card"
          role="group"
          id="member-device-revoke-panel"
          aria-labelledby="member-device-revoke-title"
          data-testid="member-device-revoke-panel"
        >
          <h2 id="member-device-revoke-title" style={{ fontSize: '1.05rem' }}>
            {t('member.devices.revoke.title', { name: confirmDevice.name })}
          </h2>
          <p data-testid="member-device-revoke-explain">
            {t('member.devices.revoke.explain')}
          </p>
          <div style={{ display: 'flex', gap: '0.75rem' }}>
            <button
              ref={confirmButtonRef}
              type="button"
              className="btn btn-danger"
              data-testid="member-device-revoke-confirm"
              disabled={isRevoking}
              onClick={() => void handleRevoke()}
            >
              {t('member.devices.revoke.confirm')}
            </button>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="member-device-revoke-cancel"
              disabled={isRevoking}
              onClick={() => {
                setConfirmDevice(null);
                setError(null);
              }}
            >
              {t('member.devices.revoke.cancel')}
            </button>
          </div>
        </div>
      )}

      <div className="card" aria-busy={devicesQuery.isPlaceholderData}>
        <div className="table-wrapper">
          <table className="data-table" data-testid="member-devices-table">
            <thead>
              <tr>
                <th>{t('member.devices.col.name')}</th>
                <th>{t('member.devices.col.overlayIp')}</th>
                <th>{t('member.devices.col.status')}</th>
                <th>{t('member.devices.col.lastSeen')}</th>
                <th>{t('member.devices.col.action')}</th>
              </tr>
            </thead>
            <tbody>
              {items.length === 0 && cursorHistory.length === 0 && (
                <tr>
                  <td colSpan={5} data-testid="member-devices-empty">
                    {t('member.devices.empty')}
                  </td>
                </tr>
              )}
              {items.map((dev) => (
                <tr
                  key={dev.device_id}
                  data-testid={`member-device-row-${dev.device_id}`}
                >
                  <td>
                    <div style={{ fontWeight: 600 }}>{dev.name}</div>
                    <div
                      style={{ fontSize: '0.75rem', color: 'var(--text-muted)' }}
                      data-testid={`member-device-platform-${dev.device_id}`}
                    >
                      {platformName(dev.platform)}
                    </div>
                  </td>
                  <td className="mono" style={{ fontSize: '0.8rem' }}>
                    <div>{dev.device_id}</div>
                  </td>
                  <td>
                    <div
                      style={{
                        display: 'flex',
                        flexWrap: 'wrap',
                        gap: '0.35rem',
                        alignItems: 'center',
                      }}
                    >
                      <span
                        className={`badge ${
                          dev.status === 'authorized'
                            ? 'badge-success'
                            : dev.status === 'pending'
                              ? 'badge-warning'
                              : 'badge-danger'
                        }`}
                        data-testid={`device-status-${dev.device_id}`}
                        data-status={dev.status}
                      >
                        {t(DEVICE_STATUS_LABEL[dev.status])}
                      </span>
                      {isDeviceAuthorizationUnconfirmed(dev) && (
                        <span
                          className="badge badge-warning"
                          data-testid={`device-auth-unconfirmed-badge-${dev.device_id}`}
                        >
                          {t('member.devices.status.authorizationUnconfirmedBadge')}
                        </span>
                      )}
                    </div>
                    {isDeviceAuthorizationUnconfirmed(dev) ? (
                      <div
                        style={{
                          marginTop: '0.35rem',
                          fontSize: '0.8rem',
                          color: 'var(--text-muted)',
                        }}
                      >
                        <div
                          data-testid={`device-auth-unconfirmed-note-${dev.device_id}`}
                        >
                          {t('member.devices.status.authorizationUnconfirmedNote')}
                        </div>
                        <div
                          data-testid={`device-auth-unconfirmed-support-${dev.device_id}`}
                        >
                          <MemberSupportContact email={supportEmail} />
                        </div>
                      </div>
                    ) : dev.status === 'pending' ? (
                      <div
                        data-testid={`device-pending-waiting-${dev.device_id}`}
                        style={{
                          marginTop: '0.35rem',
                          fontSize: '0.8rem',
                          color: 'var(--text-muted)',
                        }}
                      >
                        {t('member.devices.status.pendingWaiting')}
                      </div>
                    ) : null}
                  </td>
                  <td className="mono" style={{ fontSize: '0.75rem' }}>
                    <div data-testid={`member-device-last-seen-${dev.device_id}`}>
                      {t('member.devices.lastSeenAt', {
                        time: dev.last_seen_at
                          ? formatLocaleWithUtc(dev.last_seen_at, locale)
                          : t('common.never'),
                      })}
                    </div>
                    {/* A pending or over-limit device may keep an earlier
                        authorization time; it is shown only while that
                        authorization stands or ended in a revoke. */}
                    {dev.authorized_at &&
                      (dev.status === 'authorized' || dev.status === 'revoked') && (
                        <div data-testid={`member-device-authorized-at-${dev.device_id}`}>
                          {t('member.devices.authorizedAt', {
                            time: formatLocaleWithUtc(dev.authorized_at, locale),
                          })}
                        </div>
                      )}
                    {dev.revoked_at && (
                      <div data-testid={`member-device-revoked-at-${dev.device_id}`}>
                        {t('member.devices.revokedAt', {
                          time: formatLocaleWithUtc(dev.revoked_at, locale),
                        })}
                      </div>
                    )}
                  </td>
                  <td>
                    {dev.status === 'authorized' && (
                      <button
                        type="button"
                        className="btn btn-danger"
                        data-testid={`revoke-own-device-${dev.device_id}`}
                        aria-expanded={confirmDevice?.id === dev.device_id}
                        aria-controls="member-device-revoke-panel"
                        onClick={() => {
                          setError(null);
                          setConfirmDevice({ id: dev.device_id, name: dev.name });
                        }}
                      >
                        {t('member.devices.revokeBtn')}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        {(cursorHistory.length > 0 || next_cursor) && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'flex-end',
              alignItems: 'center',
              gap: '0.5rem',
              marginTop: '1rem',
            }}
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="member-devices-prev-page-btn"
              disabled={cursorHistory.length === 0}
              onClick={() => {
                const prev = cursorHistory[cursorHistory.length - 1];
                setCursorHistory((h) => h.slice(0, -1));
                setCursor(prev || undefined);
              }}
            >
              {t('common.pagination.prev')}
            </button>
            <PageNumber
              pagesBack={cursorHistory.length}
              testId="member-devices-page-number"
            />
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="member-devices-next-page-btn"
              disabled={!next_cursor || devicesQuery.isPlaceholderData}
              onClick={() => {
                if (next_cursor) {
                  setCursorHistory((h) => [...h, cursor ?? '']);
                  setCursor(next_cursor);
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
