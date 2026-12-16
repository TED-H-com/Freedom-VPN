import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ApiError,
  apiClient,
  buildDnsPolicyViewModel,
  createUuidV4,
  type DnsProfilePayload,
  type OperationResource,
  type PolicyDefinition,
  type PolicyRevisionCreate,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PolicyActivationCard } from '../../components/common/PolicyActivationCard';
import { useI18n, type TranslationKey } from '../../i18n';
import { normalizeAndValidateDomainInput, previewDnsDomainMatch } from '../../lib/dns';

// The active revision of each pinned definition, so a new profile revision
// pins the same rule sets and feeds at their current revisions. Without a
// profile yet, every active definition of the type is pinned.
function pinActiveRevisions(
  defs: PolicyDefinition[],
  type: 'domain_rule_set' | 'threat_feed',
  pinned: string[] | undefined,
): string[] {
  const ofType = defs.filter((d) => d.type === type);
  if (pinned === undefined) {
    return ofType.flatMap((d) => (d.active_revision_id ? [d.active_revision_id] : []));
  }
  const ids = pinned.map((id) => {
    const def =
      ofType.find((d) => d.active_revision_id === id) ??
      ofType.find((d) => d.revisions.some((r) => r.revision_id === id));
    return def?.active_revision_id ?? id;
  });
  return [...new Set(ids)];
}

export function AdminDnsPolicyPage(): React.ReactElement {
  const { t } = useI18n();
  const queryClient = useQueryClient();

  const [domainInput, setDomainInput] = useState('');
  const [action, setAction] = useState<'block' | 'allow'>('block');
  const [includeSubdomains, setIncludeSubdomains] = useState(true);
  const [reason, setReason] = useState('Reported phishing domain');
  const [domainErrorKey, setDomainErrorKey] = useState<string | null>(null);
  const [apiError, setApiError] = useState<unknown>(null);
  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);

  const [previewQuery, setPreviewQuery] = useState('sub.example.com');

  const [extraSchemaType, setExtraSchemaType] = useState<
    'dns_profile' | 'threat_feed' | 'release_support'
  >('dns_profile');
  const [extraReason, setExtraReason] = useState(
    'Operator created policy revision from portal',
  );
  const [threatFeedIntervalInput, setThreatFeedIntervalInput] = useState('21600');
  const [bypassClientIntervalCheck, setBypassClientIntervalCheck] = useState(false);
  const [intervalFieldError, setIntervalFieldError] = useState<string | null>(null);

  const dnsQuery = useQuery({
    queryKey: ['admin', 'policies'],
    queryFn: () => apiClient.listPolicies(),
  });

  if (dnsQuery.error) {
    return (
      <div data-testid="admin-dns-policy-page">
        <ApiErrorAlert error={dnsQuery.error} testId="admin-dns-error" />
      </div>
    );
  }

  const dns = dnsQuery.data ? buildDnsPolicyViewModel(dnsQuery.data) : null;

  if (dnsQuery.isLoading || !dns || !dnsQuery.data) {
    return (
      <div className="card" role="status">
        {t('admin.dns.loading')}
      </div>
    );
  }

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    setDomainErrorKey(null);
    setApiError(null);

    const validation = normalizeAndValidateDomainInput(domainInput);
    if (!validation.valid) {
      setDomainErrorKey(`dns.error.${validation.errorCode}`);
      return;
    }

    try {
      const ruleSetDef = dnsQuery.data.items.find((d) => d.type === 'domain_rule_set');
      const nextRules = [
        {
          // A fresh random ID: control refuses a rule ID that another rule
          // already uses, in this rule set or in any other the profile pins.
          rule_id: createUuidV4(),
          profile_id: dns.profile_code,
          domain: validation.canonicalDomain,
          include_subdomains: includeSubdomains,
          action,
          reason:
            action === 'allow' ? ('false_positive' as const) : ('admin_rule' as const),
          revision: String(BigInt(dns.desired_revision) + 1n),
        },
        ...dns.rules,
      ];

      await apiClient.createPolicyRevision({
        ...(ruleSetDef
          ? { definition_id: ruleSetDef.definition_id }
          : { code: 'standard-domain-rules' }),
        type: 'domain_rule_set',
        schema_version: 1,
        reason,
        payload: {
          rules: nextRules,
        },
      });
      setDomainInput('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  const handlePublishBundle = async () => {
    setApiError(null);
    try {
      const ruleSetDef = dnsQuery.data?.items.find(
        (d) => d.definition_id === dns.rule_set_definition_id,
      );
      const targetRevId =
        ruleSetDef?.latest_revision?.revision_id ??
        dns.active_revision_id ??
        dns.rule_set_definition_id;
      const op = await apiClient.activatePolicyRevision(
        dns.rule_set_definition_id,
        {
          revision_id: targetRevId,
          reason: 'Activate compiled DNS rule bundle',
        },
        `"${dns.rule_set_resource_version}"`,
      );
      setActiveOp(op);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  const handleRollback = async () => {
    setApiError(null);
    try {
      const rollbackRevId =
        dns.previous_revision_id ?? dns.active_revision_id ?? dns.rule_set_definition_id;
      const op = await apiClient.activatePolicyRevision(
        dns.rule_set_definition_id,
        {
          revision_id: rollbackRevId,
          reason: 'Rollback to last_good DNS revision',
        },
        `"${dns.rule_set_resource_version}"`,
      );
      setActiveOp(op);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  const handleCreateExtraPolicyRevision = async (e: React.FormEvent) => {
    e.preventDefault();
    setApiError(null);
    setIntervalFieldError(null);
    try {
      const existingDef = dnsQuery.data?.items.find((d) => d.type === extraSchemaType);
      let req: PolicyRevisionCreate;
      if (extraSchemaType === 'dns_profile') {
        // A new revision keeps the profile's own code, names and block
        // settings, and moves its pins to the current active revisions.
        const defs = dnsQuery.data?.items ?? [];
        const currentRev = existingDef?.active_revision ?? existingDef?.latest_revision;
        const current =
          currentRev?.type === 'dns_profile'
            ? (currentRev.payload as DnsProfilePayload)
            : undefined;
        req = {
          ...(existingDef
            ? { definition_id: existingDef.definition_id }
            : { code: 'standard' }),
          type: 'dns_profile',
          schema_version: 1,
          reason: extraReason,
          payload: {
            profile_code: current?.profile_code ?? 'standard',
            display_name: current?.display_name ?? {
              'zh-TW': '標準 DNS 防護設定檔',
              en: 'Standard DNS Protection Profile',
            },
            domain_rule_set_revision_ids: pinActiveRevisions(
              defs,
              'domain_rule_set',
              current?.domain_rule_set_revision_ids,
            ),
            threat_feed_revision_ids: pinActiveRevisions(
              defs,
              'threat_feed',
              current?.threat_feed_revision_ids,
            ),
            block_response: current?.block_response ?? 'nxdomain',
            blocked_ttl_seconds: current?.blocked_ttl_seconds ?? 60,
          },
        };
      } else if (extraSchemaType === 'threat_feed') {
        const parsedInterval = Number.parseInt(threatFeedIntervalInput.trim(), 10);
        if (
          !bypassClientIntervalCheck &&
          (Number.isNaN(parsedInterval) ||
            parsedInterval < 300 ||
            parsedInterval > 604800)
        ) {
          setIntervalFieldError(t('admin.dns.threatFeedForm.intervalOutOfRange'));
          return;
        }
        req = {
          ...(existingDef
            ? { definition_id: existingDef.definition_id }
            : { code: 'urlhaus-malware' }),
          type: 'threat_feed',
          schema_version: 1,
          reason: extraReason,
          payload: {
            provider: 'abuse-ch-mirror',
            feed_code: 'urlhaus-malware',
            license_name: 'CC0-1.0',
            license_url: 'https://creativecommons.org/publicdomain/zero/1.0/',
            commercial_use_basis: 'Public domain dedication (CC0 1.0)',
            attribution: 'URLhaus / abuse.ch',
            source_url: 'https://feeds.example.com/threat/urlhaus-domains.txt',
            format: 'domain_list',
            categories: ['malware', 'phishing'],
            content_sha256:
              'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
            max_size_bytes: '10485760',
            valid_from: '2026-10-01T00:00:00Z',
            valid_until: '2026-12-31T23:59:59Z',
            update_interval_seconds: Number.isNaN(parsedInterval) ? 0 : parsedInterval,
          },
        };
      } else {
        const currentPayload =
          existingDef?.active_revision?.type === 'release_support'
            ? existingDef.active_revision.payload
            : {
                approved_release_ids: ['0195f100-0000-7000-8000-000000000010'],
                revoked_release_ids: [],
                minimum_serving_version: {
                  serving_release_ids: ['0195f100-0000-7000-8000-000000000010'],
                },
              };
        req = {
          ...(existingDef
            ? { definition_id: existingDef.definition_id }
            : { code: 'fleet-release-support' }),
          type: 'release_support',
          schema_version: 1,
          reason: extraReason,
          payload: currentPayload,
        };
      }
      await apiClient.createPolicyRevision(req);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
      if (
        err instanceof ApiError &&
        (err.status === 422 || err.code === 'VALIDATION_FAILED')
      ) {
        const parsedInterval = Number.parseInt(threatFeedIntervalInput.trim(), 10);
        const fe =
          err.fieldErrors.find((f) => f.field.includes('update_interval_seconds')) ??
          (extraSchemaType === 'threat_feed' &&
          (Number.isNaN(parsedInterval) ||
            parsedInterval < 300 ||
            parsedInterval > 604800)
            ? { field: '/payload/update_interval_seconds', reason: 'out_of_bounds' }
            : undefined);
        if (fe) {
          setIntervalFieldError(t('admin.dns.threatFeedForm.intervalOutOfRange'));
        }
      }
    }
  };

  const previewResult = previewDnsDomainMatch(
    previewQuery,
    dns.rules,
    dns.threat_feeds.some((f) => f.enabled),
  );

  return (
    <div data-testid="admin-dns-policy-page">
      <div className="page-header">
        <div>
          <h1>{t('admin.dns.title')}</h1>
          <p className="page-subtitle">{t('admin.dns.subtitle')}</p>
        </div>
        <div style={{ display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
          <button
            type="button"
            className="btn btn-primary"
            data-testid="dns-publish-bundle-btn"
            onClick={() => void handlePublishBundle()}
          >
            {t('admin.dns.publishBtn')}
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="dns-rollback-btn"
            onClick={() => void handleRollback()}
          >
            {t('admin.dns.rollbackBtn')} ({dns.last_good_revision})
          </button>
        </div>
      </div>

      <OperationBanner
        operation={activeOp}
        onDismiss={() => setActiveOp(null)}
        onTerminal={() => {
          void queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
        }}
      />

      <ApiErrorAlert error={apiError} testId="dns-api-error" />

      {/* Each node reports the resolver document it applied on its own page;
          control keeps no separate resolver health list to show here. */}
      <section className="card" data-testid="dns-resolver-evidence-note">
        <h2>{t('admin.dns.resolversTitle')}</h2>
        <p>{t('admin.dns.resolversNote')}</p>
        <Link to="/admin/nodes">{t('admin.dns.resolversLink')}</Link>
      </section>

      {/* Threat Feed Refresh & Last-Good Status (§12.5, D-058) */}
      <section className="card" data-testid="threat-feed-status-section">
        <h2>{t('admin.dns.threatFeedStatus.title')}</h2>
        <div className="table-wrapper" style={{ marginTop: '0.75rem' }}>
          <table className="data-table" data-testid="threat-feed-status-table">
            <thead>
              <tr>
                <th>{t('admin.dns.threatFeedStatus.col.feedCode')}</th>
                <th>{t('admin.dns.threatFeedStatus.col.state')}</th>
                <th>{t('admin.dns.threatFeedStatus.col.approvedSha256')}</th>
                <th>{t('admin.dns.threatFeedStatus.col.lastGoodSha256')}</th>
                <th>{t('admin.dns.threatFeedStatus.col.failures')}</th>
                <th>{t('admin.dns.threatFeedStatus.col.schedule')}</th>
              </tr>
            </thead>
            <tbody>
              {dnsQuery.data.items
                .filter((d) => d.type === 'threat_feed')
                .map((def) => {
                  const st = def.threat_feed_status ?? null;
                  const lastResult = st?.last_result ?? 'never';
                  const hasLastGood = Boolean(st?.last_good_content_sha256);

                  let stateLabel = t('admin.dns.threatFeedStatus.bootstrapEmpty');
                  let badgeClass = 'badge-warning';
                  if (lastResult === 'success') {
                    stateLabel = t('admin.dns.threatFeedStatus.lastGood');
                    badgeClass = 'badge-success';
                  } else if (lastResult === 'failed') {
                    stateLabel = hasLastGood
                      ? t('admin.dns.threatFeedStatus.failingRetainingLastGood')
                      : t('admin.dns.threatFeedStatus.failingNoLastGood');
                    badgeClass = 'badge-danger';
                  }

                  return (
                    <tr
                      key={def.definition_id}
                      data-testid={`threat-feed-status-row-${def.code}`}
                    >
                      <td>
                        <div className="mono" style={{ fontWeight: 700 }}>
                          {def.code}
                        </div>
                        <div
                          style={{
                            fontSize: '0.82rem',
                            color: 'var(--color-text-muted)',
                          }}
                        >
                          {def.active_revision?.type === 'threat_feed'
                            ? `${def.active_revision.payload.provider} (${def.active_revision.payload.feed_code})`
                            : def.code}
                        </div>
                      </td>
                      <td>
                        <span
                          className={`badge ${badgeClass}`}
                          data-testid={`threat-feed-state-${def.code}`}
                        >
                          {stateLabel}
                        </span>
                      </td>
                      <td
                        className="mono"
                        style={{ fontSize: '0.78rem', wordBreak: 'break-all' }}
                        data-testid={`threat-feed-approved-sha-${def.code}`}
                      >
                        {st?.approved_content_sha256 ?? '—'}
                      </td>
                      <td
                        className="mono"
                        style={{ fontSize: '0.78rem', wordBreak: 'break-all' }}
                        data-testid={`threat-feed-last-good-${def.code}`}
                      >
                        <div>sha256: {st?.last_good_content_sha256 ?? '—'}</div>
                        <div>
                          {t('admin.dns.feed.ruleCount', {
                            count: String(st?.last_good_rule_count ?? '—'),
                          })}{' '}
                          ·{' '}
                          {t('admin.dns.feed.age', {
                            age:
                              st?.last_good_age_seconds != null
                                ? `${st.last_good_age_seconds}s`
                                : '—',
                          })}
                        </div>
                      </td>
                      <td
                        className="mono"
                        style={{ fontSize: '0.78rem' }}
                        data-testid={`threat-feed-failures-${def.code}`}
                      >
                        <div>
                          {t('admin.dns.feed.failures', {
                            count: String(st?.consecutive_failures ?? 0),
                          })}
                        </div>
                        {st?.last_error_code && (
                          <div className="text-danger">
                            {st.last_error_code}
                            {st.last_error_message ? `: ${st.last_error_message}` : ''}
                          </div>
                        )}
                      </td>
                      <td
                        className="mono"
                        style={{ fontSize: '0.78rem' }}
                        data-testid={`threat-feed-schedule-${def.code}`}
                      >
                        <div>
                          {t('admin.dns.feed.lastAttempt', {
                            at: String(st?.last_attempt_at ?? '—'),
                          })}
                        </div>
                        <div>
                          {t('admin.dns.feed.nextDue', {
                            at: String(st?.next_due_at ?? '—'),
                          })}
                        </div>
                      </td>
                    </tr>
                  );
                })}
            </tbody>
          </table>
        </div>
      </section>

      {/* Add Domain Rule Form */}
      <section className="card">
        <h2>{t('admin.dns.addRuleTitle')}</h2>
        {domainErrorKey && (
          <div
            className="alert alert-danger"
            role="alert"
            data-testid="dns-domain-validation-error"
            style={{ marginTop: '0.5rem' }}
          >
            {t(domainErrorKey as TranslationKey)}
          </div>
        )}

        <form onSubmit={(e) => void handleAddRule(e)} style={{ marginTop: '0.75rem' }}>
          <div className="form-grid">
            <div className="form-group">
              <label htmlFor="dns-domain-input">{t('admin.dns.domainInput')}</label>
              <input
                id="dns-domain-input"
                data-testid="dns-domain-input"
                className="mono"
                value={domainInput}
                onChange={(e) => setDomainInput(e.target.value)}
                placeholder="bad-tracker.example.com"
              />
            </div>

            <div className="form-group">
              <label htmlFor="dns-action-select">{t('admin.dns.actionInput')}</label>
              <select
                id="dns-action-select"
                value={action}
                onChange={(e) => setAction(e.target.value as 'block' | 'allow')}
              >
                <option value="block">{t('admin.dns.action.block')}</option>
                <option value="allow">{t('admin.dns.action.allow')}</option>
              </select>
            </div>

            <div className="form-group">
              <label htmlFor="dns-reason-input">{t('admin.dns.reasonInput')}</label>
              <input
                id="dns-reason-input"
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </div>
          </div>

          <div className="form-group">
            <label style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
              <input
                type="checkbox"
                checked={includeSubdomains}
                onChange={(e) => setIncludeSubdomains(e.target.checked)}
                style={{ width: 'auto' }}
              />
              {t('admin.dns.includeSubdomains')}
            </label>
          </div>

          <button
            type="submit"
            className="btn btn-primary"
            data-testid="dns-add-rule-btn"
          >
            {t('admin.dns.addRuleSubmit')}
          </button>
        </form>
      </section>

      {/* Match Preview Tool (§12.4) */}
      <section className="card" data-testid="dns-preview-section">
        <h2>{t('admin.dns.previewTitle')}</h2>
        <div className="form-group" style={{ marginTop: '0.75rem' }}>
          <label htmlFor="dns-preview-input">{t('admin.dns.previewInput')}</label>
          <input
            id="dns-preview-input"
            data-testid="dns-preview-input"
            className="mono"
            value={previewQuery}
            onChange={(e) => setPreviewQuery(e.target.value)}
          />
        </div>

        {previewResult && (
          <div
            className={`alert ${
              previewResult.outcome.startsWith('blocked')
                ? 'alert-danger'
                : 'alert-success'
            }`}
            data-testid="dns-preview-result"
          >
            <div style={{ fontWeight: 700 }}>
              {t(`admin.dns.previewOutcome.${previewResult.outcome}` as TranslationKey)}
            </div>
            <div className="mono" style={{ fontSize: '0.8rem', marginTop: '0.25rem' }}>
              {t('admin.dns.previewDetail', {
                query: String(previewResult.canonicalQuery),
                source: String(
                  previewResult.matchedRule?.domain ?? previewResult.outcome,
                ),
              })}
            </div>
          </div>
        )}

        <div className="alert alert-warning" style={{ marginBottom: 0 }}>
          {t('admin.dns.previewIsolationWarning')}
        </div>
      </section>

      {/* Current Rules List */}
      <section className="card">
        <h2>{t('admin.dns.rulesTitle', { count: dns.rules.length })}</h2>
        <div className="table-wrapper" style={{ marginTop: '0.75rem' }}>
          <table className="data-table" data-testid="dns-rules-table">
            <thead>
              <tr>
                <th>{t('admin.dns.rules.col.domain')}</th>
                <th>{t('admin.dns.rules.col.action')}</th>
                <th>{t('admin.dns.rules.col.includeSubdomains')}</th>
                <th>{t('admin.dns.rules.col.reason')}</th>
              </tr>
            </thead>
            <tbody>
              {dns.rules.map((r) => (
                <tr key={r.rule_id}>
                  <td className="mono">{r.domain}</td>
                  <td>
                    <span
                      className={`badge ${
                        r.action === 'block' ? 'badge-danger' : 'badge-success'
                      }`}
                    >
                      {r.action}
                    </span>
                  </td>
                  <td className="mono">{String(r.include_subdomains)}</td>
                  <td>{r.reason}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      {/* Create Revision for dns_profile / threat_feed / release_support */}
      <section className="card" data-testid="extra-policy-creator-card">
        <h2>{t('admin.dns.otherSchemasTitle')}</h2>
        <form
          onSubmit={(e) => void handleCreateExtraPolicyRevision(e)}
          noValidate
          style={{ marginTop: '0.75rem' }}
        >
          <div className="form-grid">
            <div className="form-group">
              <label htmlFor="extra-policy-schema-select">
                {t('admin.policies.schemaSelectLabel')}
              </label>
              <select
                id="extra-policy-schema-select"
                data-testid="extra-policy-schema-select"
                value={extraSchemaType}
                onChange={(e) =>
                  setExtraSchemaType(
                    e.target.value as 'dns_profile' | 'threat_feed' | 'release_support',
                  )
                }
              >
                <option value="dns_profile">dns_profile</option>
                <option value="threat_feed">threat_feed</option>
                <option value="release_support">release_support</option>
              </select>
            </div>
            <div className="form-group">
              <label htmlFor="extra-policy-reason-input">
                {t('admin.policies.reasonLabel')}
              </label>
              <input
                id="extra-policy-reason-input"
                value={extraReason}
                onChange={(e) => setExtraReason(e.target.value)}
              />
            </div>
            {extraSchemaType === 'threat_feed' && (
              <div className="form-group">
                <label htmlFor="threat-feed-update-interval-input">
                  {t('admin.dns.threatFeedForm.updateIntervalLabel')}
                </label>
                <input
                  id="threat-feed-update-interval-input"
                  data-testid="threat-feed-update-interval-input"
                  type="number"
                  className="mono"
                  value={threatFeedIntervalInput}
                  onChange={(e) => {
                    setThreatFeedIntervalInput(e.target.value);
                    setIntervalFieldError(null);
                  }}
                />
                {intervalFieldError && (
                  <div
                    className="text-danger"
                    style={{ fontSize: '0.82rem', marginTop: '4px' }}
                    data-testid="threat-feed-interval-field-error"
                  >
                    {intervalFieldError}
                  </div>
                )}
                <label
                  style={{
                    display: 'inline-flex',
                    alignItems: 'center',
                    gap: '0.4rem',
                    fontSize: '0.8rem',
                    marginTop: '0.35rem',
                  }}
                >
                  <input
                    type="checkbox"
                    data-testid="threat-feed-bypass-client-check"
                    checked={bypassClientIntervalCheck}
                    onChange={(e) => setBypassClientIntervalCheck(e.target.checked)}
                    style={{ width: 'auto' }}
                  />
                  {t('admin.dns.threatFeedForm.bypassClientCheckLabel')}
                </label>
              </div>
            )}
          </div>
          <button
            type="submit"
            className="btn btn-secondary"
            data-testid="create-extra-policy-revision-btn"
          >
            {t('admin.policies.createRevisionTitle')}
          </button>
        </form>
      </section>

      <PolicyActivationCard
        definitions={dnsQuery.data.items}
        allowedTypes={[
          'domain_rule_set',
          'dns_profile',
          'threat_feed',
          'release_support',
        ]}
      />
    </div>
  );
}
