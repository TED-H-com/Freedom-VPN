import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  apiClient,
  isDeviceAuthorizationUnconfirmed,
  type DeviceStatus,
  type OperationResource,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { OperationBanner } from '../../components/common/OperationBanner';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { devicePlatformLabel } from '../../lib/memberWords';

const DEVICE_STATUS_LABEL: Record<DeviceStatus, TranslationKey> = {
  pending: 'member.devices.state.pending',
  authorized: 'member.devices.state.authorized',
  rejected_over_limit: 'member.devices.state.rejected_over_limit',
  revoked: 'member.devices.state.revoked',
};

export function MemberDevicesPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const queryClient = useQueryClient();

  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);
  const [error, setError] = useState<unknown>(null);

  const devicesQuery = useQuery({
    queryKey: ['member', 'devices'],
    queryFn: () => apiClient.listMemberDevices(),
  });

  if (devicesQuery.error) {
    return (
      <div data-testid="member-devices-page">
        <ApiErrorAlert error={devicesQuery.error} testId="member-devices-error" />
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

  const { items, device_limit, authorized_count } = devicesQuery.data;
  const platformName = (platform: string | null | undefined): string => {
    const key = devicePlatformLabel(platform ?? 'unknown');
    return key ? t(key) : String(platform);
  };

  const handleRevoke = async (deviceId: string) => {
    setError(null);
    try {
      const op = await apiClient.revokeMemberDevice(
        deviceId,
        `member-revoke:${deviceId}`,
      );
      setActiveOp(op);
      await queryClient.invalidateQueries({ queryKey: ['member', 'devices'] });
      await queryClient.invalidateQueries({ queryKey: ['member', 'me'] });
    } catch (err) {
      setError(err);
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
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['member', 'devices'] });
          void queryClient.invalidateQueries({ queryKey: ['member', 'me'] });
        }}
      />

      <ApiErrorAlert error={error} testId="member-device-action-error" />

      <div className="card">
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
                        data-testid={`device-auth-unconfirmed-note-${dev.device_id}`}
                        style={{
                          marginTop: '0.35rem',
                          fontSize: '0.8rem',
                          color: 'var(--text-muted)',
                        }}
                      >
                        {t('member.devices.status.authorizationUnconfirmedNote')}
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
                    <div>
                      {t('member.devices.lastSeenAt', {
                        time: formatLocaleWithUtc(dev.last_seen_at, locale),
                      })}
                    </div>
                    <div>
                      {t('member.devices.authorizedAt', {
                        time: formatLocaleWithUtc(dev.authorized_at, locale),
                      })}
                    </div>
                  </td>
                  <td>
                    {dev.status === 'authorized' && (
                      <button
                        type="button"
                        className="btn btn-danger"
                        data-testid={`revoke-own-device-${dev.device_id}`}
                        onClick={() => void handleRevoke(dev.device_id)}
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
      </div>
    </div>
  );
}
