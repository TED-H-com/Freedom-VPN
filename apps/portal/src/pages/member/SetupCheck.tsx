import React, { useState } from 'react';
import { useIsFetching, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import {
  apiClient,
  deriveMemberServiceState,
  deriveUsageQualitySummary,
  type MemberSelf,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { AppExitName } from '../../components/common/AppExitName';
import { useSession } from '../../context/SessionContext';
import { useI18n } from '../../i18n';
import { listCutShort } from '../../lib/allPages';
import { appExitName } from '../../lib/appExitName';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { groupDigits } from '../../lib/decimal';
import { given, useMemberExits } from '../../lib/memberExits';

// This lookup never changes a route. Only the NetBird app can select an exit.
function ExitLookup(): React.ReactElement {
  const { t } = useI18n();
  const { exitsQuery, items } = useMemberExits();
  const [chosen, setChosen] = useState('');
  const available = items
    .filter((exit) => exit.availability === 'available')
    .map((exit) => ({ exit, name: appExitName(exit.exit_id) }));
  const selection = available.find(({ name }) => name === chosen)?.exit;

  if (exitsQuery.error) {
    return <ApiErrorAlert error={exitsQuery.error} testId="setup-exits-error" />;
  }
  if (!exitsQuery.data) return <p>{t('member.exits.loading')}</p>;
  const partial = listCutShort(exitsQuery.data);
  return (
    <div data-testid="exit-names">
      {partial && <p role="note">{t('member.exits.incomplete')}</p>}
      {available.length > 0 ? (
        <>
          <div className="form-group">
            <label htmlFor="setup-exit">{t('member.setup.lookup')}</label>
            <select
              id="setup-exit"
              data-testid="setup-exit"
              value={selection ? chosen : ''}
              onChange={(e) => setChosen(e.target.value)}
            >
              <option value="">{t('member.setup.choose')}</option>
              {available.map(({ exit, name }) => (
                <option key={name} value={name}>
                  {given(exit.region) ?? t('member.exits.noRegion')} ·{' '}
                  {given(exit.display_name) ?? t('member.exits.noName')} · {name}
                </option>
              ))}
            </select>
          </div>
          {selection && (
            <div>
              <AppExitName
                key={chosen}
                testSuffix="setup"
                exitId={selection.exit_id}
                displayName={given(selection.display_name)}
              />
            </div>
          )}
          <p data-testid="exit-names-note">{t('member.gettingStarted.exitNames')}</p>
        </>
      ) : (
        !partial && <p>{t('member.exits.empty')}</p>
      )}
      {chosen && !selection && <p role="status">{t('member.setup.changed')}</p>}
      <Link to="/member/exits" data-testid="exit-names-link">
        {t('nav.member.exits')}
      </Link>
    </div>
  );
}

function UsageCheck(): React.ReactElement {
  const { t, locale } = useI18n();
  const { persona } = useSession();
  const { data, error } = useQuery({
    queryKey: ['member', 'usage', persona],
    queryFn: () => apiClient.getMemberUsage(),
  });
  if (error) return <ApiErrorAlert error={error} testId="setup-usage-error" />;
  if (!data) return <p>{t('member.usage.loading')}</p>;
  const { note } = deriveUsageQualitySummary(data, locale);
  return (
    <div data-testid="setup-usage">
      <strong>
        {t('member.setup.usage', { total: groupDigits(data.totals.total_bytes) })}
      </strong>
      {data.last_observed_at && (
        <p>
          {t('member.setup.observed', {
            time: formatLocaleWithUtc(data.last_observed_at, locale),
          })}
        </p>
      )}
      {note && <p>{note}</p>}
      <p>{t('member.setup.scope')}</p>
      <Link to="/member/usage">{t('nav.member.usage')}</Link>
    </div>
  );
}

export function SetupCheck({ me }: { me: MemberSelf }): React.ReactElement {
  const { t } = useI18n();
  const client = useQueryClient();
  const checking = useIsFetching({ queryKey: ['member'] }) > 0;
  const service = deriveMemberServiceState(me);
  const { authorized_device_count: used, device_limit: limit } = me.limits;

  return (
    <section className="card" data-testid="setup-check">
      <div className="setup-header">
        <h2>{t('member.setup.title')}</h2>
        <button
          type="button"
          className="btn btn-secondary"
          data-testid="setup-refresh"
          disabled={checking}
          onClick={() =>
            void client.refetchQueries({ queryKey: ['member'], type: 'active' })
          }
        >
          {t(checking ? 'member.setup.checking' : 'member.setup.refresh')}
        </button>
      </div>
      <div aria-live="polite" aria-busy={checking}>
        <p>
          <Link to="/member/service">{t('nav.member.service')}</Link> ·{' '}
          <strong>{t(service.label)}</strong>
        </p>
        {service.usable ? (
          <>
            <p>
              <Link to="/member/devices">
                {limit === null
                  ? t('member.devices.authorizedCount', { used })
                  : t('member.devices.quotaSummary', { used, limit })}
              </Link>{' '}
              ·{' '}
              {limit !== null && used >= limit
                ? t('member.service.next.free_device_slot')
                : t('member.service.next.register_device')}
            </p>
            <div className="grid-2 setup-checks">
              <ExitLookup />
              <UsageCheck />
            </div>
          </>
        ) : (
          <p>{t('member.service.unusable')}</p>
        )}
      </div>
    </section>
  );
}
