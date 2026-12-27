import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ApiError,
  apiClient,
  createUuidV4,
  isDeviceAuthorizationUnconfirmed,
  type AdminDevice,
  type DeviceStatus,
  type MemberSummary,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { PageNumber } from '../../components/common/PageNumber';
import {
  DeviceAuthorizationReceipt,
  type DeviceAuthorizationReceiptData,
} from '../../components/common/DeviceAuthorizationReceipt';
import { useI18n, type TranslationKey } from '../../i18n';
import { listCutShort, pageQuery, readAllPages } from '../../lib/allPages';
import { auditHistoryPath } from '../../lib/auditWords';
import { formatLocaleWithUtc } from '../../lib/datetime';
import {
  DEVICE_STATUSES,
  devicePlatformLabel,
  deviceStatusFilter,
  deviceStatusLabel,
} from '../../lib/memberWords';
import { loadRetry } from '../../lib/loadRetry';
import { TableRegion } from '../../components/common/TableRegion';
import { ModalDialog } from '../../components/common/ModalDialog';

type UnconfirmedFilterValue = 'all' | 'true' | 'false';

const MEMBER_ID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

// How many matching members the filter offers to pick from at once.
const MEMBER_CHOICES_SHOWN = 10;

// What the member filter found for text that is not a member ID.
interface MemberSearch {
  matches: MemberSummary[];
  read: number;
  cutShort: boolean;
}

// An explicit empty name is a cleared owner. Only older responses that
// omit the field need a member read.
function DeviceOwner({
  memberId,
  deviceId,
  displayName,
}: {
  memberId: string;
  deviceId: string;
  displayName?: string;
}): React.ReactElement {
  const { t } = useI18n();
  const memberQuery = useQuery({
    enabled: displayName === undefined,
    queryKey: ['admin', 'member', memberId],
    queryFn: () => apiClient.getMember(memberId),
  });
  const member = memberQuery.data?.data;
  const name =
    displayName !== undefined
      ? displayName || t('admin.members.noName')
      : member === undefined
        ? null
        : (member.display_name ?? member.email ?? t('admin.members.noName'));
  return (
    <>
      <Link
        to={`/admin/members/${memberId}`}
        data-testid={`admin-device-member-link-${deviceId}`}
        className={name === null ? 'mono' : undefined}
      >
        {name ?? memberId}
      </Link>
      {name !== null && (
        <div
          className="mono text-muted"
          style={{ fontSize: '0.75rem' }}
          data-testid={`admin-device-member-id-${deviceId}`}
        >
          {memberId}
        </div>
      )}
    </>
  );
}

// When the list is filtered to one member, says whose devices it shows, read
// from the member record the member page also reads, and opens that page. A
// member ID that names no member says so, because the list is then empty with
// no other reason given. Until the read answers, or if it fails another way,
// nothing is added and the filter field still shows the ID.
function MemberScope({ memberId }: { memberId: string }): React.ReactElement | null {
  const { t } = useI18n();
  const memberQuery = useQuery({
    queryKey: ['admin', 'member', memberId],
    queryFn: () => apiClient.getMember(memberId),
  });
  const member = memberQuery.data?.data;
  if (member !== undefined) {
    const name = member.display_name ?? member.email ?? t('admin.members.noName');
    return (
      <p data-testid="admin-devices-member-scope">
        {t('admin.devices.memberScope', { name })}{' '}
        <Link
          to={`/admin/members/${encodeURIComponent(memberId)}`}
          data-testid="admin-devices-member-scope-link"
          aria-label={t('admin.devices.openMemberPageFor', { name })}
        >
          {t('admin.devices.openMemberPage')}
        </Link>
      </p>
    );
  }
  if (memberQuery.error instanceof ApiError && memberQuery.error.status === 404) {
    return (
      <p data-testid="admin-devices-member-scope" className="text-muted">
        {t('admin.devices.memberScopeUnknown')}
      </p>
    );
  }
  return null;
}

// The members whose name, email or ID holds the filter text, when there is
// more than one or the list of members was cut short, so the operator picks
// whose devices to show. With none, it says so.
function MemberChoices({
  search,
  onPick,
}: {
  search: MemberSearch;
  onPick: (memberId: string) => void;
}): React.ReactElement {
  const { t } = useI18n();
  const shown = search.matches.slice(0, MEMBER_CHOICES_SHOWN);
  const more = search.matches.length - shown.length;
  return (
    <div data-testid="admin-devices-member-matches">
      <p data-testid="admin-devices-member-matches-summary">
        {search.matches.length === 0
          ? t('admin.devices.filter.noMemberMatch')
          : t('admin.devices.filter.pickMember', { count: search.matches.length })}
      </p>
      {search.cutShort && (
        <p className="text-muted" data-testid="admin-devices-member-matches-cut-short">
          {t('admin.devices.filter.findCutShort', { read: search.read })}
        </p>
      )}
      {shown.length > 0 && (
        <ul>
          {shown.map((m) => {
            const name = m.display_name ?? m.email ?? t('admin.members.noName');
            return (
              <li
                key={m.member_id}
                data-testid={`admin-devices-member-match-${m.member_id}`}
              >
                {name}
                {m.display_name !== null && m.email !== null && (
                  <span className="text-muted"> {m.email}</span>
                )}{' '}
                <span className="mono text-muted" style={{ fontSize: '0.75rem' }}>
                  {m.member_id}
                </span>{' '}
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  data-testid={`admin-devices-pick-member-${m.member_id}`}
                  aria-label={t('admin.devices.filter.showDevicesOf', { name })}
                  onClick={() => onPick(m.member_id)}
                >
                  {t('admin.devices.filter.showDevices')}
                </button>
              </li>
            );
          })}
        </ul>
      )}
      {more > 0 && (
        <p className="text-muted">
          {t('admin.devices.filter.moreMatches', { count: more })}
        </p>
      )}
    </div>
  );
}

export function AdminDevicesListPage(): React.ReactElement {
  const { t, locale } = useI18n();
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();

  const location = useLocation();
  const connectionsOnly = searchParams.get('connections_only') === 'true';
  const trafficOnly = searchParams.get('traffic_only') === 'true';
  const raw = searchParams.get('authorization_unconfirmed');
  const unconfirmedFilter = raw === 'true' || raw === 'false' ? raw : 'all';
  const statusFilter = deviceStatusFilter(searchParams.get('status')) ?? 'all';
  const memberIdFilter = searchParams.get('member_id') ?? '';
  const [memberIdDraft, setMemberIdDraft] = useState(memberIdFilter);
  const [paging, setPaging] = useState<{
    locationKey: string;
    cursor?: string;
    history: Array<string | undefined>;
  }>({ locationKey: location.key, history: [] });
  // A cursor belongs to exactly one set of filters, including browser navigation.
  const cursor = paging.locationKey === location.key ? paging.cursor : undefined;
  const cursorHistory = paging.locationKey === location.key ? paging.history : [];
  const [confirmDevice, setConfirmDevice] = useState<AdminDevice | null>(null);
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [receipt, setReceipt] = useState<DeviceAuthorizationReceiptData | null>(null);
  const [actionError, setActionError] = useState<unknown>(null);
  const [memberSearch, setMemberSearch] = useState<MemberSearch | null>(null);
  const [findingMember, setFindingMember] = useState(false);
  const [findError, setFindError] = useState<unknown>(null);

  useEffect(() => {
    setMemberIdDraft(memberIdFilter);
  }, [memberIdFilter]);

  // The member query is shared with the member list. Discard just this
  // search's continuation when its draft or route (including filters) changes.
  const activeSearch = useRef<symbol | null>(null);
  useLayoutEffect(() => {
    setMemberSearch(null);
    setFindError(null);
    setFindingMember(false);
    return () => {
      activeSearch.current = null;
    };
  }, [memberIdDraft, location.key]);

  const syncUrlParams = (
    nextUnconfirmed: UnconfirmedFilterValue,
    nextStatus: 'all' | DeviceStatus,
    nextMember: string,
    nextTraffic = trafficOnly,
    nextConnections = connectionsOnly,
  ) => {
    const next = new URLSearchParams();
    if (nextUnconfirmed !== 'all') {
      next.set('authorization_unconfirmed', nextUnconfirmed);
    }
    if (nextStatus !== 'all') {
      next.set('status', nextStatus);
    }
    if (nextMember.trim().length > 0) {
      next.set('member_id', nextMember.trim());
    }
    if (nextConnections) next.set('connections_only', 'true');
    if (nextTraffic) next.set('traffic_only', 'true');
    setSearchParams(next, { replace: true });
  };

  // The member filter takes a member ID as it is. Other text finds the member
  // by name, email or part of the ID, the way the member list's search does:
  // control has no member search, so every member is read and matched here.
  // One match filters the list to that member; several offer a choice; none
  // says so. Nothing is sent for text that names no member.
  const applyMemberFilter = async () => {
    const search = Symbol();
    activeSearch.current = search;
    const text = memberIdDraft.trim();
    setMemberSearch(null);
    setFindError(null);
    if (text === '' || MEMBER_ID.test(text)) {
      syncUrlParams(unconfirmedFilter, statusFilter, text);
      return;
    }
    setFindingMember(true);
    try {
      const every = await queryClient.fetchQuery({
        queryKey: ['admin', 'members', 'every', 'all'],
        queryFn: () =>
          readAllPages((next) => apiClient.listMembers({ ...pageQuery(next) })),
      });
      if (search !== activeSearch.current) return;
      const needle = text.toLowerCase();
      const matches = every.items.filter(
        (m) =>
          (m.display_name ?? '').toLowerCase().includes(needle) ||
          (m.email ?? '').toLowerCase().includes(needle) ||
          m.member_id.toLowerCase().includes(needle),
      );
      const cutShort = listCutShort(every);
      const only = matches.length === 1 && !cutShort ? matches[0] : undefined;
      if (only !== undefined) {
        setMemberIdDraft(only.member_id);
        syncUrlParams(unconfirmedFilter, statusFilter, only.member_id);
      } else {
        setMemberSearch({ matches, read: every.items.length, cutShort });
      }
    } catch (err) {
      if (search === activeSearch.current) setFindError(err);
    } finally {
      if (search === activeSearch.current) setFindingMember(false);
    }
  };

  const trimmedMemberId = memberIdFilter.trim();
  const query = {
    authorization_unconfirmed:
      unconfirmedFilter === 'all' ? undefined : unconfirmedFilter === 'true',
    status: statusFilter === 'all' ? undefined : statusFilter,
    member_id: trimmedMemberId || undefined,
    connections_only: connectionsOnly || undefined,
    traffic_only: trafficOnly || undefined,
    cursor,
  };
  const devicesQuery = useQuery({
    queryKey: ['admin', 'devices', query],
    queryFn: () => apiClient.listAdminDevices(query),
  });

  const items = devicesQuery.data?.items ?? [];
  const nextCursor = devicesQuery.data?.next_cursor ?? null;

  const closeConfirmation = () => {
    setConfirmDevice(null);
  };

  const handleConfirmReauthorize = async () => {
    if (!confirmDevice || isSubmitting) {
      return;
    }
    const target = confirmDevice;
    setIsSubmitting(true);
    setActionError(null);
    // Fresh Idempotency-Key per click (D-077)
    const freshActionId = `admin-reauthorize:${target.member_id}:${target.device_id}:${createUuidV4()}`;
    try {
      const op = await apiClient.authorizeMemberDevice(
        target.member_id,
        target.device_id,
        freshActionId,
      );
      closeConfirmation();
      setReceipt({ device: target, operation: op, actionId: freshActionId });
      await queryClient.invalidateQueries({ queryKey: ['admin', 'devices'] });
      await queryClient.invalidateQueries({
        queryKey: ['admin', 'member', target.member_id],
      });
      await queryClient.invalidateQueries({ queryKey: ['member', 'devices'] });
    } catch (err) {
      closeConfirmation();
      setActionError(err);
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <div data-testid="admin-devices-list-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.devices')}</h1>
          <p className="page-subtitle">{t('admin.devices.subtitle')}</p>
        </div>
      </div>

      {receipt && (
        <DeviceAuthorizationReceipt
          receipt={receipt}
          onDismiss={() => setReceipt(null)}
        />
      )}

      <ApiErrorAlert error={actionError} testId="admin-device-authorize-error" />

      <ApiErrorAlert
        error={devicesQuery.error}
        testId="admin-devices-query-error"
        onRetry={loadRetry(devicesQuery.error, devicesQuery.refetch)}
      />

      {confirmDevice && (
        <ModalDialog
          className="modal-dialog authorization-dialog"
          onCancel={() => {
            if (!isSubmitting) closeConfirmation();
          }}
          labelledBy="reauthorize-confirm-title"
          testId="reauthorize-confirm-dialog"
        >
          <h2 id="reauthorize-confirm-title">{t('admin.devices.confirmDialog.title')}</h2>
          <p style={{ marginTop: '0.5rem' }}>
            {t('admin.devices.confirmDialog.description', {
              memberId: confirmDevice.member_id,
              deviceName: confirmDevice.name,
              deviceId: confirmDevice.device_id,
            })}
          </p>
          <div
            style={{
              display: 'flex',
              gap: '0.75rem',
              justifyContent: 'flex-end',
              marginTop: '1.25rem',
            }}
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="cancel-reauthorize-btn"
              disabled={isSubmitting}
              onClick={closeConfirmation}
            >
              {t('admin.devices.confirmDialog.cancelBtn')}
            </button>
            <button
              type="button"
              className="btn btn-primary"
              data-testid="confirm-reauthorize-btn"
              disabled={isSubmitting}
              onClick={() => void handleConfirmReauthorize()}
            >
              {t('admin.devices.confirmDialog.confirmBtn')}
            </button>
          </div>
        </ModalDialog>
      )}

      <div className="card">
        <form
          className="form-grid device-filters"
          onSubmit={(event) => {
            event.preventDefault();
            void applyMemberFilter();
          }}
        >
          <div className="form-field">
            <label htmlFor="admin-devices-unconfirmed-filter">
              {t('admin.devices.filter.authorizationUnconfirmed')}
            </label>
            <select
              id="admin-devices-unconfirmed-filter"
              data-testid="admin-devices-unconfirmed-filter"
              value={unconfirmedFilter}
              onChange={(e) => {
                const next = e.target.value as UnconfirmedFilterValue;
                syncUrlParams(next, statusFilter, memberIdFilter);
              }}
            >
              <option value="all">{t('admin.devices.filter.unconfirmedAll')}</option>
              <option value="true">{t('admin.devices.filter.unconfirmedTrue')}</option>
              <option value="false">{t('admin.devices.filter.unconfirmedFalse')}</option>
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="admin-devices-status-filter">
              {t('admin.devices.filter.status')}
            </label>
            <select
              id="admin-devices-status-filter"
              data-testid="admin-devices-status-filter"
              value={statusFilter}
              onChange={(e) => {
                const next = e.target.value as 'all' | DeviceStatus;
                syncUrlParams(unconfirmedFilter, next, memberIdFilter);
              }}
            >
              <option value="all">{t('admin.devices.filter.unconfirmedAll')}</option>
              {DEVICE_STATUSES.map(([status, label]) => (
                <option key={status} value={status}>
                  {t(label)}
                </option>
              ))}
            </select>
          </div>

          <div className="form-field">
            <label htmlFor="admin-devices-member-filter">
              {t('admin.devices.filter.member')}
            </label>
            <input
              id="admin-devices-member-filter"
              data-testid="admin-devices-member-filter"
              value={memberIdDraft}
              onChange={(e) => {
                const next = e.target.value;
                setMemberIdDraft(next);
              }}
            />
          </div>
          <div className="form-field">
            <label htmlFor="admin-devices-connections-filter">
              {t('admin.devices.filter.connections')}
            </label>
            <select
              id="admin-devices-connections-filter"
              data-testid="admin-devices-connections-filter"
              value={connectionsOnly ? 'true' : 'all'}
              onChange={(e) =>
                syncUrlParams(
                  unconfirmedFilter,
                  statusFilter,
                  memberIdFilter,
                  trafficOnly,
                  e.target.value === 'true',
                )
              }
            >
              <option value="all">{t('admin.devices.filter.unconfirmedAll')}</option>
              <option value="true">{t('admin.devices.filter.connectionsOnly')}</option>
            </select>
          </div>
          <div className="form-field">
            <label htmlFor="admin-devices-traffic-filter">
              {t('admin.devices.filter.traffic')}
            </label>
            <select
              id="admin-devices-traffic-filter"
              data-testid="admin-devices-traffic-filter"
              value={trafficOnly ? 'true' : 'all'}
              onChange={(e) =>
                syncUrlParams(
                  unconfirmedFilter,
                  statusFilter,
                  memberIdFilter,
                  e.target.value === 'true',
                )
              }
            >
              <option value="all">{t('admin.devices.filter.unconfirmedAll')}</option>
              <option value="true">{t('admin.devices.filter.trafficOnly')}</option>
            </select>
          </div>
          <div className="btn-row">
            <button
              className="btn btn-secondary"
              type="submit"
              data-testid="admin-devices-apply-member-filter"
              disabled={findingMember}
            >
              {t('admin.devices.filter.apply')}
            </button>

            {(connectionsOnly ||
              trafficOnly ||
              unconfirmedFilter !== 'all' ||
              statusFilter !== 'all' ||
              memberIdFilter.trim().length > 0) && (
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="admin-devices-clear-filters-btn"
                onClick={() => {
                  setMemberIdDraft('');
                  setMemberSearch(null);
                  setFindError(null);
                  syncUrlParams('all', 'all', '', false, false);
                }}
              >
                {t('admin.devices.filter.clearFilters')}
              </button>
            )}
          </div>
        </form>

        {findingMember && (
          <p className="text-muted" data-testid="admin-devices-member-finding">
            {t('admin.devices.filter.finding')}
          </p>
        )}
        {findError !== null && (
          <ApiErrorAlert
            error={findError}
            testId="admin-devices-member-find-error"
            onRetry={loadRetry(findError, applyMemberFilter)}
          />
        )}
        {memberSearch !== null && (
          <MemberChoices
            search={memberSearch}
            onPick={(memberId) => {
              setMemberSearch(null);
              syncUrlParams(unconfirmedFilter, statusFilter, memberId);
            }}
          />
        )}

        {trimmedMemberId.length > 0 && <MemberScope memberId={trimmedMemberId} />}

        <p className="page-subtitle">
          {t('admin.devices.connectionHint')} {t('admin.devices.trafficHint')}
        </p>

        {trafficOnly && (
          <div className="btn-row">
            <span>{t('admin.devices.verifyTraffic')}</span>
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="refresh-device-traffic"
              disabled={devicesQuery.isFetching}
              onClick={() => void devicesQuery.refetch()}
            >
              {t(
                devicesQuery.isFetching
                  ? 'admin.devices.loading'
                  : 'admin.devices.refreshTraffic',
              )}
            </button>
          </div>
        )}

        <TableRegion
          label={t('nav.admin.devices')}
          testId="admin-devices-table"
          className="data-table device-table"
        >
          <thead>
            <tr>
              <th>{t('admin.devices.col.member')}</th>
              <th>{t('admin.devices.col.device')}</th>
              <th>{t('admin.devices.col.traffic')}</th>
              <th>{t('admin.devices.col.status')}</th>
              <th>{t('admin.devices.col.unconfirmedSince')}</th>
              <th>{t('admin.devices.col.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {items.length === 0 ? (
              <tr>
                <td
                  colSpan={6}
                  data-testid="admin-devices-empty-row"
                  style={{
                    textAlign: 'center',
                    color: 'var(--text-muted)',
                  }}
                >
                  {t(
                    devicesQuery.isPending
                      ? 'admin.devices.loading'
                      : devicesQuery.isError
                        ? 'admin.devices.loadFailed'
                        : 'admin.devices.empty',
                  )}
                </td>
              </tr>
            ) : (
              items.map((dev) => {
                const unconfirmed = isDeviceAuthorizationUnconfirmed(dev);
                return (
                  <tr
                    key={dev.device_id}
                    data-testid={`admin-device-row-${dev.device_id}`}
                  >
                    <td style={{ fontSize: '0.8rem' }}>
                      <DeviceOwner
                        memberId={dev.member_id}
                        deviceId={dev.device_id}
                        displayName={dev.member_display_name}
                      />
                    </td>
                    <td>
                      <div
                        style={{ fontWeight: 600 }}
                        id={`admin-device-name-${dev.device_id}`}
                      >
                        {dev.name}
                      </div>
                      <div
                        className="mono"
                        style={{
                          fontSize: '0.75rem',
                          color: 'var(--text-muted)',
                        }}
                      >
                        {dev.device_id} ·{' '}
                        <span data-testid={`admin-device-platform-${dev.device_id}`}>
                          {inWords(
                            devicePlatformLabel(dev.platform ?? 'unknown'),
                            String(dev.platform),
                          )}
                        </span>
                      </div>
                      <div data-testid={`admin-peer-observation-${dev.device_id}`}>
                        {dev.last_peer_connected_at ? (
                          <>
                            {t('admin.devices.lastConnection')}{' '}
                            <time dateTime={dev.last_peer_connected_at}>
                              {formatLocaleWithUtc(dev.last_peer_connected_at, locale)}
                            </time>
                          </>
                        ) : (
                          t('admin.devices.noConnection')
                        )}
                      </div>
                    </td>
                    <td>
                      {dev.last_traffic ? (
                        <>
                          <div>
                            {formatLocaleWithUtc(dev.last_traffic.interval_end, locale)}
                          </div>
                          <Link
                            className="mono"
                            to={`/admin/nodes/${dev.last_traffic.node_id}`}
                          >
                            {dev.last_traffic.node_id}
                          </Link>
                        </>
                      ) : (
                        t('admin.devices.noTraffic')
                      )}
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
                          data-testid={`admin-device-status-${dev.device_id}`}
                          data-status={dev.status}
                        >
                          {inWords(deviceStatusLabel(dev.status), dev.status)}
                        </span>
                        {unconfirmed && (
                          <span
                            className="badge badge-warning"
                            data-testid={`admin-device-unconfirmed-badge-${dev.device_id}`}
                          >
                            {t('member.devices.status.authorizationUnconfirmedBadge')}
                          </span>
                        )}
                      </div>
                    </td>
                    <td
                      className="mono"
                      style={{ fontSize: '0.8rem' }}
                      data-testid={`admin-device-unconfirmed-since-${dev.device_id}`}
                    >
                      {dev.authorization_unconfirmed_since
                        ? formatLocaleWithUtc(dev.authorization_unconfirmed_since, locale)
                        : t('common.none')}
                    </td>
                    <td>
                      <div
                        style={{
                          display: 'flex',
                          flexWrap: 'wrap',
                          gap: '0.5rem',
                          alignItems: 'center',
                        }}
                      >
                        {/* Control records authorizations and revocations under
                            the device itself, not under its member. */}
                        <Link
                          to={auditHistoryPath('member_device', dev.device_id)}
                          data-testid={`admin-device-history-${dev.device_id}`}
                          aria-describedby={`admin-device-name-${dev.device_id}`}
                        >
                          {t('admin.devices.history')}
                        </Link>
                        <button
                          type="button"
                          className="btn btn-secondary"
                          disabled={isSubmitting}
                          data-testid={`admin-reauthorize-device-btn-${dev.device_id}`}
                          onClick={() => {
                            setActionError(null);
                            setConfirmDevice(dev);
                          }}
                        >
                          {t('admin.devices.reauthorizeBtn')}
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })
            )}
          </tbody>
        </TableRegion>

        {(cursorHistory.length > 0 || nextCursor) && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginTop: '1rem',
            }}
            data-testid="admin-devices-pagination"
          >
            <button
              type="button"
              className="btn btn-secondary"
              data-testid="admin-devices-prev-page-btn"
              disabled={cursorHistory.length === 0}
              onClick={() => {
                const prev = cursorHistory[cursorHistory.length - 1];
                setPaging({
                  locationKey: location.key,
                  cursor: prev,
                  history: cursorHistory.slice(0, -1),
                });
              }}
            >
              {t('common.pagination.prev')}
            </button>

            <PageNumber
              pagesBack={cursorHistory.length}
              testId="admin-devices-page-number"
            />

            <button
              type="button"
              className="btn btn-secondary"
              data-testid="admin-devices-next-page-btn"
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
