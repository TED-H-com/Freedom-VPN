import React from 'react';
import { useQuery } from '@tanstack/react-query';
import { apiClient, deriveUsageQualitySummary } from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { MemberFairUseNotice } from '../../components/common/MemberFairUseNotice';
import { useSession } from '../../context/SessionContext';
import { useI18n, type TranslationKey } from '../../i18n';
import { formatLocaleWithUtc, formatUtcCalendarMonth } from '../../lib/datetime';
import { formatBpsMbps, formatBytesDual, groupDigits } from '../../lib/decimal';
import { loadRetry } from '../../lib/loadRetry';
import { speedName, speedReasonKey } from '../../lib/speedWords';
import { TableRegion } from '../../components/common/TableRegion';
import type { UsageDay } from '../../api/types';
import { usageChart, type UsageBar } from '../../lib/usageChart';

const QUALITY_LABEL: Record<'ok' | 'gap' | 'estimated' | 'reconciling', TranslationKey> =
  {
    ok: 'member.usage.quality.ok',
    gap: 'member.usage.quality.gap',
    estimated: 'member.usage.quality.estimated',
    reconciling: 'member.usage.quality.reconciling',
  };

// A bar's height in percent with one decimal place. A day with any recorded
// bytes keeps at least 1% so it stays visible; a day with none draws no bar.
function barPercent(share: number): number {
  return share > 0 ? Math.max(Math.round(share * 1000) / 10, 1) : 0;
}

// The daily chart draws one bar for each listed day, scaled to the busiest day,
// so a member sees how the month went at a glance. A day whose data is not
// final has a dashed outline and shows only what was recorded so far. The
// table below holds the same figures for screen readers and exact values.
function DailyUsageChart({ days }: { days: UsageDay[] }): React.ReactElement | null {
  const { t } = useI18n();
  const chart = usageChart(days);
  const first = chart.bars[0];
  const last = chart.bars[chart.bars.length - 1];
  if (!first || !last) return null;
  return (
    <figure className="usage-chart" data-testid="usage-daily-chart">
      <div className="usage-chart-bars" aria-hidden="true">
        {chart.bars.map((bar: UsageBar) => (
          <span
            key={bar.date}
            className={
              bar.final ? 'usage-chart-bar' : 'usage-chart-bar usage-chart-bar-partial'
            }
            style={{ height: `${barPercent(bar.share)}%` }}
            title={`${bar.date}: ${formatBytesDual(bar.totalBytes)}`}
            data-testid={`usage-chart-bar-${bar.date}`}
          />
        ))}
      </div>
      <div className="usage-chart-axis" aria-hidden="true">
        <span className="mono">{first.date}</span>
        {last !== first && <span className="mono">{last.date}</span>}
      </div>
      <figcaption className="usage-chart-caption">
        <span>{t('member.usage.chart.about')}</span>{' '}
        <span data-testid="usage-chart-busiest">
          {chart.busiest
            ? t('member.usage.chart.busiest', {
                date: chart.busiest.date,
                amount: formatBytesDual(chart.busiest.totalBytes),
              })
            : t('member.usage.chart.nothingYet')}
        </span>
        {chart.anyNotFinal && (
          <>
            {' '}
            <span data-testid="usage-chart-not-final">
              {t('member.usage.chart.notFinal')}
            </span>
          </>
        )}
      </figcaption>
    </figure>
  );
}

export function MemberUsagePage(): React.ReactElement {
  const { t, locale } = useI18n();
  const { persona } = useSession();

  const usageQuery = useQuery({
    queryKey: ['member', 'usage', persona],
    queryFn: () => apiClient.getMemberUsage(),
  });

  if (usageQuery.error) {
    return (
      <div data-testid="member-usage-page">
        <div className="page-header">
          <div>
            <h1>{t('nav.member.usage')}</h1>
          </div>
        </div>
        <div
          className="alert alert-info"
          role="note"
          data-testid="honest-metering-banner"
        >
          {t('member.usage.honestyBanner')}
        </div>
        <ApiErrorAlert
          error={usageQuery.error}
          testId="member-usage-error"
          onRetry={loadRetry(usageQuery.error, usageQuery.refetch)}
        />
      </div>
    );
  }

  if (usageQuery.isLoading || !usageQuery.data) {
    return (
      <div className="card" role="status">
        {t('member.usage.loading')}
      </div>
    );
  }

  const u = usageQuery.data;
  const calendarMonth = formatUtcCalendarMonth(u.period_start, u.period_end, locale);
  const qualitySummary = deriveUsageQualitySummary(u, locale);
  const speed = speedName(u.fair_use, locale);
  const tierLabel = 'name' in speed ? speed.name : t(speed.key);
  const reasonKey = speedReasonKey(u.fair_use, speed);
  const rate = u.fair_use.rate;

  return (
    <div data-testid="member-usage-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.member.usage')}</h1>
          <p className="page-subtitle" data-testid="usage-period">
            {calendarMonth
              ? t('member.usage.periodLabel', { period: calendarMonth })
              : t('member.usage.periodRangeLabel', {
                  start: formatLocaleWithUtc(u.period_start, locale),
                  end: formatLocaleWithUtc(u.period_end, locale),
                })}
          </p>
        </div>
        <span className="badge badge-neutral mono" data-testid="usage-as-of-badge">
          {t('member.usage.asOfLabel', {
            asOf: u.aggregate_as_of
              ? formatLocaleWithUtc(u.aggregate_as_of, locale)
              : t('member.usage.notUpdatedYet'),
          })}
        </span>
      </div>

      {/* Honest metering disclosure (§10.1, §18.4) */}
      <div className="alert alert-info" role="note" data-testid="honest-metering-banner">
        {t('member.usage.honestyBanner')}
      </div>

      {/* Gap / Estimated warning when quality !== ok (§10.7, §18.4) */}
      {qualitySummary.badge !== 'ok' && (
        <div
          className="alert alert-warning"
          role="status"
          data-testid="usage-gap-warning-banner"
        >
          <div style={{ fontWeight: 700 }}>
            {t('member.usage.gapWarningTitle', {
              quality: t(QUALITY_LABEL[qualitySummary.badge]),
            })}
          </div>
          <div style={{ marginTop: '0.25rem' }}>
            {t('member.usage.gapWarningBody', {
              note: qualitySummary.note ?? '',
            })}
          </div>
        </div>
      )}

      <MemberFairUseNotice fairUse={u.fair_use} testId="usage-fup-throttled-banner" />

      <div className="stat-grid">
        <div className="stat-card" data-testid="usage-total-card">
          <span className="stat-label">{t('member.usage.totalLabel')}</span>
          <span className="stat-value mono" style={{ fontSize: '1.35rem' }}>
            {formatBytesDual(u.totals.total_bytes)}
          </span>
          <span className="stat-subtext mono">
            {t('member.usage.exactBytes', {
              bytes: groupDigits(String(u.totals.total_bytes)),
            })}
          </span>
        </div>

        <div className="stat-card">
          <span className="stat-label">{t('member.usage.uploadLabel')}</span>
          <span className="stat-value mono" style={{ fontSize: '1.25rem' }}>
            {formatBytesDual(u.totals.upload_bytes)}
          </span>
          <span className="stat-subtext mono">
            {t('member.usage.exactBytes', {
              bytes: groupDigits(String(u.totals.upload_bytes)),
            })}
          </span>
        </div>

        <div className="stat-card">
          <span className="stat-label">{t('member.usage.downloadLabel')}</span>
          <span className="stat-value mono" style={{ fontSize: '1.25rem' }}>
            {formatBytesDual(u.totals.download_bytes)}
          </span>
          <span className="stat-subtext mono">
            {t('member.usage.exactBytes', {
              bytes: groupDigits(String(u.totals.download_bytes)),
            })}
          </span>
        </div>

        <div className="stat-card" data-testid="usage-speed-status-card">
          <span className="stat-label">{t('member.usage.speedStatusLabel')}</span>
          <span
            className="stat-value"
            style={{
              fontSize: '1.25rem',
              color:
                u.fair_use.state !== 'normal'
                  ? 'var(--color-warning)'
                  : 'var(--color-success)',
            }}
          >
            {tierLabel}
          </span>
          {reasonKey && (
            <>
              {' '}
              <span className="badge badge-warning">{t(reasonKey)}</span>{' '}
            </>
          )}
          {/* No rate means no fair-use cap applies now, not a speed of none. */}
          <span className={rate ? 'stat-subtext mono' : 'stat-subtext'}>
            {rate
              ? t('member.usage.rateCapsLabel', {
                  down: formatBpsMbps(String(rate.down_bps)),
                  up: formatBpsMbps(String(rate.up_bps)),
                })
              : t('member.usage.noRateCap')}
          </span>
          <span className="stat-subtext mono">
            {t('member.usage.nextResetLabel', {
              resetAt: u.fair_use.resets_at
                ? formatLocaleWithUtc(u.fair_use.resets_at, locale)
                : t('common.none'),
            })}
          </span>
        </div>
      </div>

      <section className="card">
        <h2>{t('member.usage.daily.title', { count: u.days.length })}</h2>
        <DailyUsageChart days={u.days} />
        <TableRegion
          label={t('member.usage.daily.title', { count: u.days.length })}
          testId="usage-daily-table"
          style={{ marginTop: '0.75rem' }}
        >
          <thead>
            <tr>
              <th>{t('member.usage.daily.date')}</th>
              <th>{t('member.usage.daily.upload')}</th>
              <th>{t('member.usage.daily.download')}</th>
              <th>{t('member.usage.daily.total')}</th>
              <th>{t('member.usage.daily.quality')}</th>
            </tr>
          </thead>
          <tbody>
            {u.days.map((d) => {
              const dayQual = d.quality.gap
                ? 'gap'
                : d.quality.reconciliation_in_progress
                  ? 'reconciling'
                  : d.quality.estimated
                    ? 'estimated'
                    : 'ok';
              return (
                <tr key={d.date}>
                  <td className="mono">{d.date}</td>
                  <td className="mono">{formatBytesDual(d.upload_bytes)}</td>
                  <td className="mono">{formatBytesDual(d.download_bytes)}</td>
                  <td className="mono">{formatBytesDual(d.total_bytes)}</td>
                  <td>
                    <span
                      className={`badge ${
                        dayQual === 'ok' ? 'badge-success' : 'badge-warning'
                      }`}
                    >
                      {t(QUALITY_LABEL[dayQual])}
                    </span>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>
      </section>
    </div>
  );
}
