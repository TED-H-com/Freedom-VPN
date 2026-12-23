import React, { useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  ApiError,
  apiClient,
  buildDnsPolicyViewModel,
  createUuidV4,
  type DnsProfilePayload,
  type DnsRuleSetTarget,
  type DomainRule,
  type OperationResource,
  type PolicyDefinition,
  type PolicyRevisionCreate,
  type ReleaseSupportPayload,
  type ThreatFeedPayload,
} from '../../api';
import { ApiErrorAlert } from '../../components/common/ApiErrorAlert';
import { ModalDialog } from '../../components/common/ModalDialog';
import { OperationBanner } from '../../components/common/OperationBanner';
import { PolicyActivationCard } from '../../components/common/PolicyActivationCard';
import { ReasonRequired } from '../../components/common/ReasonRequired';
import { useI18n, type TranslationKey } from '../../i18n';
import { pageQuery, readAllPages } from '../../lib/allPages';
import { normalizeAndValidateDomainInput, previewDnsDomainMatch } from '../../lib/dns';
import {
  DNS_BLOCK_RESPONSES,
  type DnsBlockResponse,
  type DnsProfileDraft,
  dnsProfileDraftProblems,
  dnsProfilePayloadFrom,
  EMPTY_DNS_PROFILE_DRAFT,
  MAX_BLOCKED_TTL_SECONDS,
} from '../../lib/dnsProfileDraft';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { formatDurationWords } from '../../lib/duration';
import { describeFieldError, type FieldErrorLike } from '../../lib/fieldErrors';
import { dnsRuleReasonLabel, POLICY_TYPE_LABELS } from '../../lib/policyWords';
import { feedErrorWords } from '../../lib/threatFeedWords';
import {
  feedApproval,
  feedSourceOf,
  licenseHref,
  type FeedApproval,
  type FeedSource,
} from '../../lib/threatFeedSource';
import {
  RELEASE_SUPPORT_CHOICES,
  type ReleaseSupportChoice,
  releaseSupportChoicesFrom,
  releaseSupportPayloadFrom,
  releaseSupportProblems,
} from '../../lib/releaseSupportDraft';
import {
  EMPTY_THREAT_FEED_DRAFT,
  THREAT_FEED_CATEGORIES,
  THREAT_FEED_FORMATS,
  type ThreatFeedCategory,
  type ThreatFeedDraft,
  type ThreatFeedFormat,
  threatFeedDraftFrom,
  threatFeedDraftProblems,
  threatFeedPayloadFrom,
} from '../../lib/threatFeedDraft';
import { PageLoadFailed } from '../../components/common/PageLoadFailed';
import { loadRetry } from '../../lib/loadRetry';
import { releaseVerificationLabel } from '../../lib/updateWords';
import { TableRegion } from '../../components/common/TableRegion';

// The threat feed form's choice for a feed that does not exist yet.
const NEW_FEED = 'new-feed';

const BLOCK_RESPONSE_LABELS: Readonly<Record<DnsBlockResponse, TranslationKey>> = {
  nxdomain: 'admin.dns.profileForm.blockResponse.nxdomain',
  refused: 'admin.dns.profileForm.blockResponse.refused',
  null_address: 'admin.dns.profileForm.blockResponse.nullAddress',
};

const FEED_FORMAT_LABELS: Readonly<Record<ThreatFeedFormat, TranslationKey>> = {
  domain_list: 'admin.dns.threatFeedForm.format.domainList',
  hosts: 'admin.dns.threatFeedForm.format.hosts',
  adblock: 'admin.dns.threatFeedForm.format.adblock',
};

const FEED_CATEGORY_LABELS: Readonly<Record<ThreatFeedCategory, TranslationKey>> = {
  malware: 'admin.dns.threatFeedForm.category.malware',
  phishing: 'admin.dns.threatFeedForm.category.phishing',
  ads: 'admin.dns.threatFeedForm.category.ads',
  family: 'admin.dns.threatFeedForm.category.family',
};

const APPROVAL_LABELS: Readonly<Record<FeedApproval, TranslationKey>> = {
  not_started: 'admin.dns.feedSource.approval.notStarted',
  approved: 'admin.dns.feedSource.approval.approved',
  ended: 'admin.dns.feedSource.approval.ended',
};

const APPROVAL_BADGES: Readonly<Record<FeedApproval, string>> = {
  not_started: 'badge-warning',
  approved: 'badge-success',
  ended: 'badge-danger',
};

const RELEASE_CHOICE_LABELS: Readonly<Record<ReleaseSupportChoice, TranslationKey>> = {
  approved: 'admin.dns.releaseSupportForm.choice.approved',
  serving: 'admin.dns.releaseSupportForm.choice.serving',
  revoked: 'admin.dns.releaseSupportForm.choice.revoked',
  unlisted: 'admin.dns.releaseSupportForm.choice.unlisted',
};

type FeedTextKey = Exclude<keyof ThreatFeedDraft, 'categories' | 'format'>;

// The text fields after the feed choice, in the order the form shows them.
const FEED_TEXT_FIELDS: ReadonlyArray<{
  key: FeedTextKey;
  slug: string;
  label: TranslationKey;
  type?: 'date';
  mono?: boolean;
  multiline?: boolean;
}> = [
  { key: 'provider', slug: 'provider', label: 'admin.dns.threatFeedForm.providerLabel' },
  {
    key: 'sourceUrl',
    slug: 'source-url',
    label: 'admin.dns.threatFeedForm.sourceUrlLabel',
    mono: true,
  },
  {
    key: 'contentSha256',
    slug: 'content-sha256',
    label: 'admin.dns.threatFeedForm.contentSha256Label',
    mono: true,
  },
  {
    key: 'maxSizeBytes',
    slug: 'max-size',
    label: 'admin.dns.threatFeedForm.maxSizeLabel',
    mono: true,
  },
  {
    key: 'validFrom',
    slug: 'valid-from',
    label: 'admin.dns.threatFeedForm.validFromLabel',
    type: 'date',
  },
  {
    key: 'validUntil',
    slug: 'valid-until',
    label: 'admin.dns.threatFeedForm.validUntilLabel',
    type: 'date',
  },
  {
    key: 'licenseName',
    slug: 'license-name',
    label: 'admin.dns.threatFeedForm.licenseNameLabel',
  },
  {
    key: 'licenseUrl',
    slug: 'license-url',
    label: 'admin.dns.threatFeedForm.licenseUrlLabel',
    mono: true,
  },
  {
    key: 'commercialUseBasis',
    slug: 'commercial-basis',
    label: 'admin.dns.threatFeedForm.commercialBasisLabel',
    multiline: true,
  },
  {
    key: 'attribution',
    slug: 'attribution',
    label: 'admin.dns.threatFeedForm.attributionLabel',
  },
];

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

// Control compiles the profile's exact pins. Older revisions may have only a
// summary in the list, in which case substituting a newer payload is unsafe.
function profileCheck(
  defs: PolicyDefinition[],
  profile: DnsProfilePayload | undefined,
  editedId: string | null,
  draft: DomainRule[] | null,
  now: number,
) {
  if (!profile) return null;
  const rules: DomainRule[] = [];
  const next: DomainRule[] = [];
  const applies = (rule: DomainRule) =>
    !rule.profile_id || rule.profile_id === profile.profile_code;
  let editable = false;
  for (const id of profile.domain_rule_set_revision_ids) {
    const def = defs.find(
      (d) =>
        d.type === 'domain_rule_set' &&
        (d.active_revision?.revision_id === id || d.latest_revision?.revision_id === id),
    );
    const rev =
      def?.active_revision?.revision_id === id
        ? def.active_revision
        : def?.latest_revision;
    if (rev?.type !== 'domain_rule_set' || !rev.payload?.rules) return null;
    const pinned = rev.payload.rules.filter(applies);
    rules.push(...pinned);
    if (def?.definition_id === editedId && def.active_revision_id === id) {
      editable = true;
      next.push(...(draft ?? pinned).filter(applies));
    } else {
      next.push(...pinned);
    }
  }
  let available = true;
  for (const id of profile.threat_feed_revision_ids) {
    const def = defs.find((d) => d.type === 'threat_feed' && d.active_revision_id === id);
    const rev = def?.active_revision;
    if (rev?.type !== 'threat_feed' || rev.revision_id !== id || !rev.payload) {
      return {
        rules,
        missingFeed: true,
        editable: false,
        next,
        available: false,
        feeds: false,
      };
    }
    if (
      feedApproval(rev.payload, now) !== 'approved' ||
      !def?.threat_feed_status?.last_good_content_sha256
    ) {
      available = false;
    }
  }
  return {
    rules,
    next,
    editable,
    missingFeed: false,
    available,
    feeds: profile.threat_feed_revision_ids.length > 0,
  };
}

const RULE_SET_CODE = /^[a-z0-9][a-z0-9_-]{0,63}$/;

// A reason code the portal knows is shown in words; any other is shown as
// control reports it.
function RuleReason({ code }: { code: string }): React.ReactElement {
  const { t } = useI18n();
  const label = dnsRuleReasonLabel(code);
  return label ? <>{t(label)}</> : <span className="mono">{code}</span>;
}

function DomainRulesTable({
  rules,
  label,
  testId,
  onRemove,
}: {
  rules: DomainRule[];
  label: string;
  testId: string;
  // Only the rules the next revision builds on can be removed from it.
  onRemove?: (rule: DomainRule) => void;
}): React.ReactElement {
  const { t } = useI18n();
  return (
    <TableRegion label={label} testId={testId} style={{ marginTop: '0.75rem' }}>
      <thead>
        <tr>
          <th>{t('admin.dns.rules.col.domain')}</th>
          <th>{t('admin.dns.rules.col.action')}</th>
          <th>{t('admin.dns.rules.col.includeSubdomains')}</th>
          <th>{t('admin.dns.rules.col.reason')}</th>
          {onRemove && <th>{t('admin.dns.rules.col.change')}</th>}
        </tr>
      </thead>
      <tbody>
        {rules.map((r) => (
          <tr key={r.rule_id}>
            <td className="mono">{r.domain}</td>
            <td>
              <span
                className={`badge ${r.action === 'block' ? 'badge-danger' : 'badge-success'}`}
              >
                {t(
                  r.action === 'block'
                    ? 'admin.dns.rules.action.block'
                    : 'admin.dns.rules.action.allow',
                )}
              </span>
            </td>
            <td>{t(r.include_subdomains ? 'common.yes' : 'common.no')}</td>
            <td>
              <RuleReason code={r.reason} />
            </td>
            {onRemove && (
              <td>
                <button
                  type="button"
                  className="btn btn-secondary"
                  data-testid="dns-remove-rule-btn"
                  aria-label={t('admin.dns.removeRuleFor', { domain: r.domain })}
                  onClick={() => onRemove(r)}
                >
                  {t('admin.dns.removeRule')}
                </button>
              </td>
            )}
          </tr>
        ))}
      </tbody>
    </TableRegion>
  );
}

export function AdminDnsPolicyPage(): React.ReactElement {
  const { t, locale } = useI18n();
  // A code the portal does not know shows as control reports it.
  const inWords = (label: TranslationKey | null, code: string): string =>
    label ? t(label) : code;
  const queryClient = useQueryClient();

  const [domainInput, setDomainInput] = useState('');
  const [action, setAction] = useState<'block' | 'allow'>('block');
  const [includeSubdomains, setIncludeSubdomains] = useState(true);
  // Reasons go into the audit log, so they start empty for the operator.
  const [reason, setReason] = useState('');
  const [reasonMissing, setReasonMissing] = useState(false);
  const reasonInputRef = useRef<HTMLInputElement>(null);
  // Removing a rule makes a new revision without it, with its own reason.
  const [removing, setRemoving] = useState<DomainRule | null>(null);
  const [removeReason, setRemoveReason] = useState('');
  const [removeReasonMissing, setRemoveReasonMissing] = useState(false);
  const [removeSending, setRemoveSending] = useState(false);
  const [removeError, setRemoveError] = useState<unknown>(null);
  // On a fresh install the first rule creates the rule set, under a code the
  // operator chooses.
  const [ruleSetCode, setRuleSetCode] = useState('');
  const [ruleSetCodeProblem, setRuleSetCodeProblem] = useState<FieldErrorLike | null>(
    null,
  );
  // Publishing or rolling back the rule set is audited with its own reason.
  const [activationReason, setActivationReason] = useState('');
  const [activationReasonMissing, setActivationReasonMissing] = useState(false);
  const [domainErrorKey, setDomainErrorKey] = useState<string | null>(null);
  const [apiError, setApiError] = useState<unknown>(null);
  const [activeOp, setActiveOp] = useState<OperationResource | null>(null);

  const [previewQuery, setPreviewQuery] = useState('');

  const [extraSchemaType, setExtraSchemaType] = useState<
    'dns_profile' | 'threat_feed' | 'release_support'
  >('dns_profile');
  const [extraReason, setExtraReason] = useState('');
  const [extraReasonMissing, setExtraReasonMissing] = useState(false);
  const [threatFeedIntervalInput, setThreatFeedIntervalInput] = useState('21600');
  const [bypassClientIntervalCheck, setBypassClientIntervalCheck] = useState(false);
  const [intervalFieldError, setIntervalFieldError] = useState<string | null>(null);
  // The feed the form edits: a definition ID, NEW_FEED, or '' for the first feed.
  const [feedTarget, setFeedTarget] = useState('');
  const [feedDraft, setFeedDraft] = useState<ThreatFeedDraft>(EMPTY_THREAT_FEED_DRAFT);
  const [feedDraftKey, setFeedDraftKey] = useState<string | null>(null);
  const [feedProblems, setFeedProblems] = useState<FieldErrorLike[]>([]);
  // The operator's choice for each release, by release ID; a release that is
  // not here yet reads as unlisted.
  const [releaseChoices, setReleaseChoices] = useState<
    Record<string, ReleaseSupportChoice>
  >({});
  const [releaseDraftKey, setReleaseDraftKey] = useState<string | null>(null);
  const [releaseProblems, setReleaseProblems] = useState<FieldErrorLike[]>([]);
  // The first DNS profile, before control has one, is what the operator types.
  const [profileDraft, setProfileDraft] = useState<DnsProfileDraft>(
    EMPTY_DNS_PROFILE_DRAFT,
  );
  const [profileProblems, setProfileProblems] = useState<FieldErrorLike[]>([]);

  const dnsQuery = useQuery({
    queryKey: ['admin', 'policies'],
    queryFn: () => readAllPages((cursor) => apiClient.listPolicies(pageQuery(cursor))),
  });

  const releasesQuery = useQuery({
    queryKey: ['admin', 'releases'],
    queryFn: () => readAllPages((cursor) => apiClient.listReleases(pageQuery(cursor))),
    enabled: extraSchemaType === 'release_support',
  });

  const profileDef = (dnsQuery.data?.items ?? []).find((d) => d.type === 'dns_profile');
  const profileRev = profileDef?.active_revision ?? profileDef?.latest_revision;
  const profileCurrent =
    profileRev?.type === 'dns_profile'
      ? (profileRev.payload as DnsProfilePayload)
      : undefined;
  const profileProblemFields = new Set(profileProblems.map((p) => p.field));

  const feedDefs = (dnsQuery.data?.items ?? []).filter((d) => d.type === 'threat_feed');
  const feedDef =
    feedTarget === NEW_FEED
      ? undefined
      : (feedDefs.find((d) => d.definition_id === feedTarget) ?? feedDefs[0]);
  const feedRev = feedDef?.latest_revision ?? feedDef?.active_revision;
  const feedCurrent =
    feedRev?.type === 'threat_feed' ? (feedRev.payload as ThreatFeedPayload) : undefined;
  // The form starts from the chosen feed's newest revision, and starts again
  // when the choice or that revision changes; edits in between stay.
  const nextFeedDraftKey = feedDef
    ? `${feedDef.definition_id}:${feedRev?.revision_id ?? ''}`
    : NEW_FEED;
  if (dnsQuery.data && feedDraftKey !== nextFeedDraftKey) {
    setFeedDraftKey(nextFeedDraftKey);
    setFeedProblems([]);
    setIntervalFieldError(null);
    if (feedDef && feedCurrent) {
      setFeedDraft(threatFeedDraftFrom(feedCurrent, feedDef.code));
      setThreatFeedIntervalInput(String(feedCurrent.update_interval_seconds));
    } else {
      setFeedDraft({ ...EMPTY_THREAT_FEED_DRAFT, code: feedDef?.code ?? '' });
      setThreatFeedIntervalInput('21600');
    }
  }

  const relDef = (dnsQuery.data?.items ?? []).find((d) => d.type === 'release_support');
  const relRev = relDef?.latest_revision ?? relDef?.active_revision;
  const relCurrent =
    relRev?.type === 'release_support'
      ? (relRev.payload as ReleaseSupportPayload)
      : undefined;
  // The form starts from the policy's newest revision and starts again when
  // that revision changes; releases registered meanwhile join as unlisted.
  const nextReleaseDraftKey = `${relDef?.definition_id ?? ''}:${relRev?.revision_id ?? ''}`;
  if (dnsQuery.data && releaseDraftKey !== nextReleaseDraftKey) {
    setReleaseDraftKey(nextReleaseDraftKey);
    setReleaseProblems([]);
    setReleaseChoices(releaseSupportChoicesFrom(relCurrent, []));
  }
  const releaseItems = releasesQuery.data?.items ?? [];
  const releaseRowIds = [
    ...new Set([
      ...releaseItems.map((r) => r.release_id),
      ...Object.keys(releaseChoices),
    ]),
  ];
  const releaseChoiceOf = (id: string): ReleaseSupportChoice =>
    releaseChoices[id] ?? 'unlisted';

  if (dnsQuery.error) {
    return (
      <div data-testid="admin-dns-policy-page">
        <PageLoadFailed
          title={t('nav.admin.dns')}
          error={dnsQuery.error}
          testId="admin-dns-error"
          onRetry={loadRetry(dnsQuery.error, dnsQuery.refetch)}
        />
      </div>
    );
  }

  const dns = dnsQuery.data ? buildDnsPolicyViewModel(dnsQuery.data) : null;
  const ruleSetDefinitionId = dns?.rule_set_definition_id ?? null;

  if (dnsQuery.isLoading || !dns || !dnsQuery.data) {
    return (
      <div className="card" role="status">
        {t('admin.dns.loading')}
      </div>
    );
  }

  // Each threat feed with the details control uses for it, read at render.
  const nowMs = Date.now();
  const feedSources: { def: PolicyDefinition; source: FeedSource }[] = (
    dnsQuery.data.items as PolicyDefinition[]
  )
    .filter((d) => d.type === 'threat_feed')
    .flatMap((def) => {
      const source = feedSourceOf(def);
      return source ? [{ def, source }] : [];
    });

  const handleAddRule = async (e: React.FormEvent) => {
    e.preventDefault();
    setDomainErrorKey(null);
    setApiError(null);

    const validation = normalizeAndValidateDomainInput(domainInput);
    if (!validation.valid) {
      setDomainErrorKey(`dns.error.${validation.errorCode}`);
    }
    const ruleReason = reason.trim();
    setReasonMissing(ruleReason === '');
    const firstRuleSetCode = ruleSetCode.trim();
    const codeProblem: FieldErrorLike | null =
      ruleSetDefinitionId !== null
        ? null
        : firstRuleSetCode === ''
          ? { field: '/code', reason: 'required' }
          : RULE_SET_CODE.test(firstRuleSetCode)
            ? null
            : { field: '/code', reason: 'format' };
    setRuleSetCodeProblem(codeProblem);
    if (!validation.valid || ruleReason === '' || codeProblem) {
      return;
    }

    try {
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
          // The first revision of a new rule set is 1.
          revision:
            dns.desired_revision === null
              ? '1'
              : String(BigInt(dns.desired_revision) + 1n),
        },
        // On top of the revision waiting to be published, if there is one, so
        // a rule added earlier is not dropped from the next revision.
        ...(dns.pending_rules ?? dns.rules),
      ];

      await apiClient.createPolicyRevision({
        ...(ruleSetDefinitionId !== null
          ? { definition_id: ruleSetDefinitionId }
          : { code: firstRuleSetCode }),
        type: 'domain_rule_set',
        schema_version: 1,
        reason: ruleReason,
        payload: {
          rules: nextRules,
        },
      });
      setDomainInput('');
      setRuleSetCode('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  // Publish makes the newest revision active; roll back makes the newest
  // revision older than the active one active. Each needs a revision from the
  // rule set's own list and the operator's reason.
  const activateRuleSetRevision = async (target: DnsRuleSetTarget | null) => {
    setApiError(null);
    const activationReasonText = activationReason.trim();
    setActivationReasonMissing(activationReasonText === '');
    if (
      !target ||
      activationReasonText === '' ||
      dns.rule_set_definition_id === null ||
      dns.rule_set_resource_version === null
    ) {
      return;
    }
    try {
      const op = await apiClient.activatePolicyRevision(
        dns.rule_set_definition_id,
        {
          revision_id: target.revision_id,
          reason: activationReasonText,
        },
        `"${dns.rule_set_resource_version}"`,
      );
      setActiveOp(op);
      setActivationReason('');
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setApiError(err);
    }
  };

  const handleCreateExtraPolicyRevision = async (e: React.FormEvent) => {
    e.preventDefault();
    setApiError(null);
    setIntervalFieldError(null);
    const revisionReason = extraReason.trim();
    setExtraReasonMissing(revisionReason === '');
    try {
      let req: PolicyRevisionCreate;
      if (extraSchemaType === 'dns_profile') {
        // The first profile is what the operator typed; control has no
        // profile code, names or blocked answer lifetime to start from.
        const problems = profileCurrent ? [] : dnsProfileDraftProblems(profileDraft);
        setProfileProblems(problems);
        if (problems.length > 0 || revisionReason === '') {
          return;
        }
        // A new revision keeps the profile's own code, names and block
        // settings, and moves its pins to the current active revisions.
        const defs = dnsQuery.data?.items ?? [];
        const ruleSetIds = pinActiveRevisions(
          defs,
          'domain_rule_set',
          profileCurrent?.domain_rule_set_revision_ids,
        );
        const feedIds = pinActiveRevisions(
          defs,
          'threat_feed',
          profileCurrent?.threat_feed_revision_ids,
        );
        req = {
          ...(profileDef
            ? { definition_id: profileDef.definition_id }
            : { code: profileDraft.code.trim() }),
          type: 'dns_profile',
          schema_version: 1,
          reason: revisionReason,
          payload: profileCurrent
            ? {
                profile_code: profileCurrent.profile_code,
                display_name: profileCurrent.display_name,
                domain_rule_set_revision_ids: ruleSetIds,
                threat_feed_revision_ids: feedIds,
                block_response: profileCurrent.block_response,
                blocked_ttl_seconds: profileCurrent.blocked_ttl_seconds,
              }
            : dnsProfilePayloadFrom(profileDraft, ruleSetIds, feedIds),
        };
      } else if (extraSchemaType === 'threat_feed') {
        const parsedInterval = Number.parseInt(threatFeedIntervalInput.trim(), 10);
        const intervalOutOfRange =
          !bypassClientIntervalCheck &&
          (Number.isNaN(parsedInterval) ||
            parsedInterval < 300 ||
            parsedInterval > 604800);
        if (intervalOutOfRange) {
          setIntervalFieldError(t('admin.dns.threatFeedForm.intervalOutOfRange'));
        }
        const problems = threatFeedDraftProblems(feedDraft, feedDef === undefined);
        setFeedProblems(problems);
        if (intervalOutOfRange || problems.length > 0 || revisionReason === '') {
          return;
        }
        // The form sends what the operator sees: the chosen feed's own values,
        // or what they typed for a new feed.
        req = {
          ...(feedDef
            ? { definition_id: feedDef.definition_id }
            : { code: feedDraft.code.trim() }),
          type: 'threat_feed',
          schema_version: 1,
          reason: revisionReason,
          payload: threatFeedPayloadFrom(
            feedDraft,
            Number.isNaN(parsedInterval) ? 0 : parsedInterval,
            feedCurrent,
          ),
        };
      } else {
        // The form sends the operator's choice for every release it shows,
        // and never a release ID that control did not report.
        const choices = Object.fromEntries(
          releaseRowIds.map((id) => [id, releaseChoiceOf(id)]),
        );
        const problems = releaseSupportProblems(choices);
        setReleaseProblems(problems);
        if (problems.length > 0 || revisionReason === '') {
          return;
        }
        req = {
          ...(relDef
            ? { definition_id: relDef.definition_id }
            : { code: 'fleet-release-support' }),
          type: 'release_support',
          schema_version: 1,
          reason: revisionReason,
          payload: releaseSupportPayloadFrom(choices, relCurrent),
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

  const check = profileCheck(
    dnsQuery.data.items,
    profileRev?.revision_id === profileDef?.active_revision_id
      ? profileCurrent
      : undefined,
    ruleSetDefinitionId,
    dns.pending_rules,
    nowMs,
  );
  const previewResult = previewDnsDomainMatch(
    previewQuery,
    check?.rules ?? [],
    check?.feeds,
  );
  const unknown = !check || check.missingFeed;
  const waitingResult =
    check?.editable && dns.pending_rules && previewResult.validQuery
      ? previewDnsDomainMatch(previewQuery, check.next, check.feeds)
      : null;
  const waitingAnswer =
    waitingResult !== null && waitingResult.outcome !== previewResult.outcome
      ? waitingResult
      : null;
  // A match in another pinned set must never remove a rule from this one.
  const nextResult = waitingResult ?? previewResult;
  const blockToRemove =
    check?.editable && nextResult.outcome === 'blocked_admin'
      ? (dns.pending_rules ?? dns.rules).find(
          (rule) => rule.rule_id === nextResult.matchedRule?.rule_id,
        )
      : undefined;

  const nextRevisionRules = dns.pending_rules ?? dns.rules;

  const openRemoveRule = (rule: DomainRule) => {
    setRemoveReason('');
    setRemoveReasonMissing(false);
    setRemoveError(null);
    setRemoving(rule);
  };
  const closeRemoveRule = () => {
    if (removeSending) return;
    setRemoving(null);
  };
  const sendRemoveRule = async (event: React.FormEvent) => {
    event.preventDefault();
    if (removing === null || ruleSetDefinitionId === null) return;
    const why = removeReason.trim();
    setRemoveReasonMissing(why === '');
    if (why === '') return;
    setRemoveSending(true);
    setRemoveError(null);
    try {
      await apiClient.createPolicyRevision({
        definition_id: ruleSetDefinitionId,
        type: 'domain_rule_set',
        schema_version: 1,
        reason: why,
        payload: {
          rules: nextRevisionRules.filter((r) => r.rule_id !== removing.rule_id),
        },
      });
      setRemoving(null);
      await queryClient.invalidateQueries({ queryKey: ['admin', 'policies'] });
    } catch (err) {
      setRemoveError(err);
    } finally {
      setRemoveSending(false);
    }
  };

  // Fixing a false block (§12.5): an allow rule outranks the threat feeds, so
  // the add-rule form takes the checked domain as an allow rule for that exact
  // name, and the operator gives the reason before anything is sent.
  const startAllowRule = (domain: string) => {
    setDomainInput(domain);
    setAction('allow');
    setIncludeSubdomains(false);
    setDomainErrorKey(null);
    reasonInputRef.current?.focus();
  };

  return (
    <div data-testid="admin-dns-policy-page">
      <div className="page-header">
        <div>
          <h1>{t('nav.admin.dns')}</h1>
          <p className="page-subtitle">{t('admin.dns.subtitle')}</p>
        </div>
        <div style={{ display: 'flex', gap: '0.5rem', flexWrap: 'wrap' }}>
          <div className="form-group" style={{ marginBottom: 0 }}>
            <label htmlFor="dns-activation-reason-input">
              {t('admin.dns.activationReasonLabel')}
            </label>
            <input
              id="dns-activation-reason-input"
              data-testid="dns-activation-reason-input"
              value={activationReason}
              aria-required="true"
              aria-invalid={activationReasonMissing}
              onChange={(e) => setActivationReason(e.target.value)}
            />
            <ReasonRequired
              show={activationReasonMissing}
              testId="dns-activation-reason-required"
            />
          </div>
          <button
            type="button"
            className="btn btn-primary"
            data-testid="dns-publish-bundle-btn"
            disabled={!dns.publish_target}
            onClick={() => void activateRuleSetRevision(dns.publish_target)}
          >
            {dns.publish_target
              ? t('admin.dns.publishBtn', { revision: dns.publish_target.revision })
              : t('admin.dns.nothingToPublish')}
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            data-testid="dns-rollback-btn"
            disabled={!dns.rollback_target}
            onClick={() => void activateRuleSetRevision(dns.rollback_target)}
          >
            {dns.rollback_target
              ? t('admin.dns.rollbackBtn', { revision: dns.rollback_target.revision })
              : t('admin.dns.nothingToRollBack')}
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
        <TableRegion
          label={t('admin.dns.threatFeedStatus.title')}
          testId="threat-feed-status-table"
          style={{ marginTop: '0.75rem' }}
        >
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
                const lastErrorText = st?.last_error_code
                  ? (feedErrorWords(st.last_error_code, t) ?? st.last_error_message)
                  : null;

                let stateLabel = t('admin.dns.threatFeedStatus.bootstrapEmpty');
                let badgeClass = 'badge-warning';
                if (!st) {
                  stateLabel = t('admin.dns.threatFeedStatus.noStatus');
                  badgeClass = 'badge-neutral';
                } else if (lastResult === 'success') {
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
                      {st ? st.approved_content_sha256 : t('common.notReported')}
                    </td>
                    <td
                      className="mono"
                      style={{ fontSize: '0.78rem', wordBreak: 'break-all' }}
                      data-testid={`threat-feed-last-good-${def.code}`}
                    >
                      {!st ? (
                        t('common.notReported')
                      ) : !st.last_good_content_sha256 ? (
                        t('admin.dns.feed.noLastGood')
                      ) : (
                        <>
                          <div>sha256: {st.last_good_content_sha256}</div>
                          <div data-testid={`threat-feed-updated-${def.code}`}>
                            {t('admin.dns.feed.updated', {
                              at: st.last_good_at
                                ? formatLocaleWithUtc(st.last_good_at, locale)
                                : t('common.unknown'),
                            })}
                          </div>
                          <div>
                            {t('admin.dns.feed.ruleCount', {
                              count: st.last_good_rule_count ?? t('common.unknown'),
                            })}{' '}
                            ·{' '}
                            {t('admin.dns.feed.age', {
                              age:
                                st.last_good_age_seconds == null
                                  ? t('common.unknown')
                                  : formatDurationWords(
                                      st.last_good_age_seconds,
                                      locale,
                                      t,
                                    ),
                            })}
                          </div>
                        </>
                      )}
                    </td>
                    <td
                      style={{ fontSize: '0.78rem' }}
                      data-testid={`threat-feed-failures-${def.code}`}
                    >
                      <div>
                        {st
                          ? t('admin.dns.feed.failures', {
                              count: st.consecutive_failures,
                            })
                          : t('common.notReported')}
                      </div>
                      {st?.last_error_code && (
                        <>
                          {lastErrorText && (
                            <div
                              className="text-danger"
                              data-testid={`threat-feed-error-${def.code}`}
                            >
                              {lastErrorText}
                            </div>
                          )}
                          <div
                            className="mono text-muted"
                            data-testid={`threat-feed-error-code-${def.code}`}
                          >
                            {t('admin.dns.feed.errorCode', { code: st.last_error_code })}
                          </div>
                        </>
                      )}
                    </td>
                    <td
                      style={{ fontSize: '0.78rem' }}
                      data-testid={`threat-feed-schedule-${def.code}`}
                    >
                      {st ? (
                        <>
                          <div>
                            {t('admin.dns.feed.lastAttempt', {
                              at: st.last_attempt_at
                                ? formatLocaleWithUtc(st.last_attempt_at, locale)
                                : t('common.never'),
                            })}
                          </div>
                          <div>
                            {t('admin.dns.feed.nextDue', {
                              at: st.next_due_at
                                ? formatLocaleWithUtc(st.next_due_at, locale)
                                : t('admin.dns.feed.notScheduled'),
                            })}
                          </div>
                        </>
                      ) : (
                        t('common.notReported')
                      )}
                    </td>
                  </tr>
                );
              })}
          </tbody>
        </TableRegion>
      </section>

      {/* Where each threat feed comes from, its license and how long its
          approval lasts (§18.1, DNS01). */}
      <section className="card" data-testid="threat-feed-sources-section">
        <h2>{t('admin.dns.feedSource.title')}</h2>
        <p className="text-muted">{t('admin.dns.feedSource.note')}</p>
        <TableRegion
          label={t('admin.dns.feedSource.title')}
          testId="threat-feed-sources-table"
          style={{ marginTop: '0.75rem' }}
        >
          <thead>
            <tr>
              <th>{t('admin.dns.feedSource.col.feed')}</th>
              <th>{t('admin.dns.feedSource.col.blocks')}</th>
              <th>{t('admin.dns.feedSource.col.source')}</th>
              <th>{t('admin.dns.feedSource.col.license')}</th>
              <th>{t('admin.dns.feedSource.col.approval')}</th>
            </tr>
          </thead>
          <tbody>
            {feedSources.length === 0 && (
              <tr>
                <td colSpan={5} data-testid="threat-feed-sources-empty">
                  {t('admin.dns.feedSource.none')}
                </td>
              </tr>
            )}
            {feedSources.map(({ def, source }) => {
              const p = source.payload;
              const approval = feedApproval(p, nowMs);
              const href = licenseHref(p.license_url);
              const secondsLeft = Math.floor((Date.parse(p.valid_until) - nowMs) / 1000);
              return (
                <tr
                  key={def.definition_id}
                  data-testid={`threat-feed-source-row-${def.code}`}
                >
                  <td>
                    <div className="mono" style={{ fontWeight: 700 }}>
                      {def.code}
                    </div>
                    <div>{p.provider}</div>
                    {!source.active && (
                      <span
                        className="badge badge-warning"
                        data-testid={`threat-feed-source-inactive-${def.code}`}
                      >
                        {t('admin.dns.feedSource.notActive')}
                      </span>
                    )}
                    {source.waitingRevision !== null && (
                      <div
                        className="text-muted"
                        data-testid={`threat-feed-source-waiting-${def.code}`}
                      >
                        {t('admin.dns.feedSource.waiting', {
                          revision: source.waitingRevision,
                        })}
                      </div>
                    )}
                  </td>
                  <td data-testid={`threat-feed-source-blocks-${def.code}`}>
                    <div>
                      {p.categories
                        .map((c) => t(FEED_CATEGORY_LABELS[c]))
                        .join(t('admin.dns.feedSource.listSeparator'))}
                    </div>
                    <div className="text-muted">{t(FEED_FORMAT_LABELS[p.format])}</div>
                  </td>
                  <td
                    className="mono"
                    style={{ fontSize: '0.78rem', wordBreak: 'break-all' }}
                    data-testid={`threat-feed-source-url-${def.code}`}
                  >
                    {p.source_url}
                  </td>
                  <td data-testid={`threat-feed-license-${def.code}`}>
                    <div>
                      {href ? (
                        <a href={href} target="_blank" rel="noopener noreferrer">
                          {p.license_name}
                        </a>
                      ) : (
                        p.license_name
                      )}
                    </div>
                    <div data-testid={`threat-feed-commercial-basis-${def.code}`}>
                      {t('admin.dns.feedSource.commercialBasis', {
                        basis: p.commercial_use_basis,
                      })}
                    </div>
                    {p.attribution && (
                      <div
                        className="text-muted"
                        data-testid={`threat-feed-attribution-${def.code}`}
                      >
                        {t('admin.dns.feedSource.attribution', { text: p.attribution })}
                      </div>
                    )}
                  </td>
                  <td data-testid={`threat-feed-approval-${def.code}`}>
                    <span
                      className={`badge ${APPROVAL_BADGES[approval]}`}
                      data-testid={`threat-feed-approval-state-${def.code}`}
                    >
                      {t(APPROVAL_LABELS[approval])}
                    </span>
                    <div data-testid={`threat-feed-approval-period-${def.code}`}>
                      {t('admin.dns.feedSource.period', {
                        from: formatLocaleWithUtc(p.valid_from, locale),
                        until: formatLocaleWithUtc(p.valid_until, locale),
                      })}
                    </div>
                    {approval === 'approved' && (
                      <div data-testid={`threat-feed-approval-left-${def.code}`}>
                        {t('admin.dns.feedSource.timeLeft', {
                          duration: formatDurationWords(secondsLeft, locale, t),
                        })}
                      </div>
                    )}
                    {approval === 'not_started' && (
                      <div
                        className="text-muted"
                        data-testid={`threat-feed-approval-note-${def.code}`}
                      >
                        {t('admin.dns.feedSource.notStartedNote')}
                      </div>
                    )}
                    {approval === 'ended' && (
                      <div
                        className="text-danger"
                        data-testid={`threat-feed-approval-note-${def.code}`}
                      >
                        {t('admin.dns.feedSource.endedNote')}
                      </div>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </TableRegion>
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
          {ruleSetDefinitionId === null && (
            <p style={{ color: 'var(--text-muted)' }} data-testid="dns-no-rule-set-note">
              {t('admin.dns.noRuleSetNote')}
            </p>
          )}
          <div className="form-grid">
            {ruleSetDefinitionId === null && (
              <div className="form-group">
                <label htmlFor="dns-rule-set-code-input">
                  {t('admin.dns.ruleSetCodeLabel')}
                </label>
                <input
                  id="dns-rule-set-code-input"
                  data-testid="dns-rule-set-code-input"
                  className="mono"
                  value={ruleSetCode}
                  aria-required="true"
                  aria-invalid={ruleSetCodeProblem !== null}
                  aria-describedby={
                    ruleSetCodeProblem ? 'dns-rule-set-code-problem' : undefined
                  }
                  onChange={(e) => setRuleSetCode(e.target.value)}
                />
                {ruleSetCodeProblem && (
                  <div
                    id="dns-rule-set-code-problem"
                    className="text-danger"
                    role="alert"
                    style={{ fontSize: '0.85rem', marginTop: '0.25rem' }}
                    data-testid="dns-rule-set-code-problem"
                  >
                    {describeFieldError(ruleSetCodeProblem, t)}
                  </div>
                )}
              </div>
            )}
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
                data-testid="dns-reason-input"
                ref={reasonInputRef}
                value={reason}
                aria-required="true"
                aria-invalid={reasonMissing}
                onChange={(e) => setReason(e.target.value)}
              />
              <ReasonRequired show={reasonMissing} testId="dns-reason-required" />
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
        <h2>
          {t('admin.dns.previewTitle')}
          {check && <span className="mono"> · {profileCurrent?.profile_code}</span>}
        </h2>
        <p>{t('admin.dns.previewScope')}</p>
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

        {previewQuery.trim() !== '' && !previewResult.validQuery && (
          <div
            className="alert alert-warning"
            role="alert"
            data-testid="dns-preview-invalid"
          >
            {t(
              `dns.error.${previewResult.errorCode ?? 'INVALID_LABEL'}` as TranslationKey,
            )}
          </div>
        )}
        {previewResult.validQuery && unknown && (
          <div className="alert alert-warning" data-testid="dns-preview-result">
            {t('admin.dns.previewUnknown')}
            {check?.missingFeed &&
              !previewResult.matchedRule &&
              !dns.threat_feeds.some((f) => f.active_revision_id) && (
                <p>{t('admin.dns.previewMissingFeed')}</p>
              )}
          </div>
        )}
        {previewResult.validQuery && !unknown && (
          <div
            className={`alert ${
              !check.available
                ? 'alert-warning'
                : previewResult.outcome === 'blocked_admin'
                  ? 'alert-danger'
                  : previewResult.outcome === 'feeds_on_resolver'
                    ? 'alert-info'
                    : 'alert-success'
            }`}
            data-testid="dns-preview-result"
          >
            {!check.available && <p>{t('admin.dns.previewUnavailable')}</p>}
            <div style={{ fontWeight: 700 }}>
              {t(`admin.dns.previewOutcome.${previewResult.outcome}` as TranslationKey)}
            </div>
            <div className="mono" style={{ fontSize: '0.8rem', marginTop: '0.25rem' }}>
              {previewResult.matchedRule
                ? t('admin.dns.previewDetail', {
                    query: previewResult.canonicalQuery,
                    source: previewResult.matchedRule.domain,
                  })
                : t('admin.dns.previewQueryOnly', {
                    query: previewResult.canonicalQuery,
                  })}
            </div>
            {previewResult.outcome === 'blocked_admin' &&
              previewResult.matchedRule &&
              waitingAnswer === null && (
                <div style={{ marginTop: '0.5rem' }} data-testid="dns-preview-block-wins">
                  <p style={{ margin: 0 }}>
                    {t('admin.dns.previewBlockWins', {
                      source: previewResult.matchedRule.domain,
                    })}
                  </p>
                  {blockToRemove && (
                    <button
                      type="button"
                      className="btn btn-secondary"
                      style={{ marginTop: '0.5rem' }}
                      data-testid="dns-preview-remove-block-btn"
                      onClick={() => openRemoveRule(blockToRemove)}
                    >
                      {t('admin.dns.previewRemoveBlockBtn')}
                    </button>
                  )}
                </div>
              )}
            {waitingAnswer && dns.publish_target && (
              <p style={{ margin: '0.5rem 0 0' }} data-testid="dns-preview-waiting">
                {waitingAnswer.matchedRule
                  ? t(
                      waitingAnswer.matchedRule.action === 'allow'
                        ? 'admin.dns.previewWaitingAllows'
                        : 'admin.dns.previewWaitingBlocks',
                      {
                        revision: dns.publish_target.revision,
                        source: waitingAnswer.matchedRule.domain,
                      },
                    )
                  : t('admin.dns.previewWaitingNoRule', {
                      revision: dns.publish_target.revision,
                    })}
              </p>
            )}
            {check.editable &&
              previewResult.outcome === 'feeds_on_resolver' &&
              waitingAnswer === null && (
                <div style={{ marginTop: '0.5rem' }} data-testid="dns-preview-fix">
                  <p style={{ margin: 0 }}>{t('admin.dns.previewFixFalseBlock')}</p>
                  <button
                    type="button"
                    className="btn btn-secondary"
                    style={{ marginTop: '0.5rem' }}
                    data-testid="dns-preview-allow-btn"
                    onClick={() => startAllowRule(previewResult.canonicalQuery)}
                  >
                    {t('admin.dns.previewAllowBtn')}
                  </button>
                </div>
              )}
          </div>
        )}

        <div className="alert alert-warning" style={{ marginBottom: 0 }}>
          {t('admin.dns.previewIsolationWarning')}
        </div>
      </section>

      {/* Rules waiting to be published */}
      {dns.publish_target && dns.pending_rules && (
        <section className="card" data-testid="dns-pending-rules">
          <h2>
            {t('admin.dns.pendingRulesTitle', {
              revision: dns.publish_target.revision,
              count: dns.pending_rules.length,
            })}
          </h2>
          <p style={{ color: 'var(--text-muted)' }}>{t('admin.dns.pendingRulesNote')}</p>
          <DomainRulesTable
            rules={dns.pending_rules}
            label={t('admin.dns.pendingRulesTitle', {
              revision: dns.publish_target.revision,
              count: dns.pending_rules.length,
            })}
            testId="dns-pending-rules-table"
            onRemove={openRemoveRule}
          />
        </section>
      )}

      {/* Rules in use */}
      <section className="card">
        <h2>{t('admin.dns.rulesTitle', { count: dns.rules.length })}</h2>
        <DomainRulesTable
          rules={dns.rules}
          label={t('admin.dns.rulesTitle', { count: dns.rules.length })}
          testId="dns-rules-table"
          onRemove={dns.pending_rules ? undefined : openRemoveRule}
        />
      </section>

      {removing && (
        <ModalDialog
          labelledBy="dns-remove-rule-title"
          testId="dns-remove-rule-dialog"
          onCancel={closeRemoveRule}
        >
          <form onSubmit={(event) => void sendRemoveRule(event)}>
            <h2 id="dns-remove-rule-title" style={{ marginTop: 0 }}>
              {t('admin.dns.removeRuleTitle', { domain: removing.domain })}
            </h2>
            <p data-testid="dns-remove-rule-identity">
              <span className="mono">{removing.domain}</span> ·{' '}
              {t(
                removing.action === 'block'
                  ? 'admin.dns.rules.action.block'
                  : 'admin.dns.rules.action.allow',
              )}
            </p>
            <p>{t('admin.dns.removeRuleExplain')}</p>
            <div className="form-group">
              <label htmlFor="dns-remove-rule-reason">
                {t('admin.dns.removeRuleReason')}
              </label>
              <input
                id="dns-remove-rule-reason"
                data-testid="dns-remove-rule-reason"
                value={removeReason}
                aria-required="true"
                aria-invalid={removeReasonMissing}
                disabled={removeSending}
                onChange={(event) => setRemoveReason(event.target.value)}
              />
              <ReasonRequired
                show={removeReasonMissing}
                testId="dns-remove-rule-reason-required"
              />
            </div>
            <ApiErrorAlert error={removeError} testId="dns-remove-rule-error" />
            <div
              style={{
                display: 'flex',
                gap: '0.75rem',
                justifyContent: 'flex-end',
                marginTop: '1rem',
              }}
            >
              <button
                type="button"
                className="btn btn-secondary"
                data-testid="dns-remove-rule-cancel"
                disabled={removeSending}
                onClick={closeRemoveRule}
              >
                {t('admin.dns.removeRuleKeep')}
              </button>
              <button
                type="submit"
                className="btn btn-danger"
                data-testid="dns-remove-rule-confirm"
                disabled={removeSending}
              >
                {t('admin.dns.removeRuleConfirm')}
              </button>
            </div>
          </form>
        </ModalDialog>
      )}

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
                {(['dns_profile', 'threat_feed', 'release_support'] as const).map(
                  (type) => (
                    <option key={type} value={type}>
                      {t(POLICY_TYPE_LABELS[type])}
                    </option>
                  ),
                )}
              </select>
            </div>
            <div className="form-group">
              <label htmlFor="extra-policy-reason-input">
                {t('admin.policies.reasonLabel')}
              </label>
              <input
                id="extra-policy-reason-input"
                data-testid="extra-policy-reason-input"
                value={extraReason}
                aria-required="true"
                aria-invalid={extraReasonMissing}
                onChange={(e) => setExtraReason(e.target.value)}
              />
              <ReasonRequired
                show={extraReasonMissing}
                testId="extra-policy-reason-required"
              />
            </div>
            {extraSchemaType === 'dns_profile' && profileCurrent && (
              <p
                data-testid="dns-profile-keeps-settings"
                style={{ gridColumn: '1 / -1', color: 'var(--text-muted)' }}
              >
                {t('admin.dns.profileForm.keepsSettings', {
                  code: profileCurrent.profile_code,
                })}
              </p>
            )}
            {extraSchemaType === 'dns_profile' && !profileCurrent && (
              <fieldset
                className="form-group"
                data-testid="dns-profile-new-fields"
                style={{ gridColumn: '1 / -1' }}
              >
                <legend>{t('admin.dns.profileForm.newTitle')}</legend>
                <div className="form-grid">
                  <div className="form-group">
                    <label htmlFor="dns-profile-code-input">
                      {t('admin.dns.profileForm.codeLabel')}
                    </label>
                    <input
                      id="dns-profile-code-input"
                      data-testid="dns-profile-code-input"
                      className="mono"
                      value={profileDraft.code}
                      aria-required="true"
                      aria-invalid={profileProblemFields.has('/payload/profile_code')}
                      onChange={(e) =>
                        setProfileDraft((d) => ({ ...d, code: e.target.value }))
                      }
                    />
                  </div>
                  <div className="form-group">
                    <label htmlFor="dns-profile-name-zh-input">
                      {t('admin.dns.profileForm.nameZhLabel')}
                    </label>
                    <input
                      id="dns-profile-name-zh-input"
                      data-testid="dns-profile-name-zh-input"
                      value={profileDraft.nameZh}
                      aria-required="true"
                      aria-invalid={profileProblemFields.has(
                        '/payload/display_name/zh-TW',
                      )}
                      onChange={(e) =>
                        setProfileDraft((d) => ({ ...d, nameZh: e.target.value }))
                      }
                    />
                  </div>
                  <div className="form-group">
                    <label htmlFor="dns-profile-name-en-input">
                      {t('admin.dns.profileForm.nameEnLabel')}
                    </label>
                    <input
                      id="dns-profile-name-en-input"
                      data-testid="dns-profile-name-en-input"
                      value={profileDraft.nameEn}
                      aria-invalid={profileProblemFields.has('/payload/display_name/en')}
                      onChange={(e) =>
                        setProfileDraft((d) => ({ ...d, nameEn: e.target.value }))
                      }
                    />
                  </div>
                  <div className="form-group">
                    <label htmlFor="dns-profile-block-response-select">
                      {t('admin.dns.profileForm.blockResponseLabel')}
                    </label>
                    <select
                      id="dns-profile-block-response-select"
                      data-testid="dns-profile-block-response-select"
                      value={profileDraft.blockResponse}
                      onChange={(e) =>
                        setProfileDraft((d) => ({
                          ...d,
                          blockResponse: e.target.value as DnsBlockResponse,
                        }))
                      }
                    >
                      {DNS_BLOCK_RESPONSES.map((r) => (
                        <option key={r} value={r}>
                          {t(BLOCK_RESPONSE_LABELS[r])}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="form-group">
                    <label htmlFor="dns-profile-blocked-ttl-input">
                      {t('admin.dns.profileForm.blockedTtlLabel', {
                        max: String(MAX_BLOCKED_TTL_SECONDS),
                      })}
                    </label>
                    <input
                      id="dns-profile-blocked-ttl-input"
                      data-testid="dns-profile-blocked-ttl-input"
                      inputMode="numeric"
                      value={profileDraft.blockedTtlSeconds}
                      aria-required="true"
                      aria-invalid={profileProblemFields.has(
                        '/payload/blocked_ttl_seconds',
                      )}
                      onChange={(e) =>
                        setProfileDraft((d) => ({
                          ...d,
                          blockedTtlSeconds: e.target.value,
                        }))
                      }
                    />
                  </div>
                </div>
              </fieldset>
            )}
            {extraSchemaType === 'threat_feed' && (
              <div className="form-group">
                <label htmlFor="threat-feed-target-select">
                  {t('admin.dns.threatFeedForm.feedLabel')}
                </label>
                <select
                  id="threat-feed-target-select"
                  data-testid="threat-feed-target-select"
                  value={feedDef?.definition_id ?? NEW_FEED}
                  onChange={(e) => setFeedTarget(e.target.value)}
                >
                  {feedDefs.map((d) => (
                    <option key={d.definition_id} value={d.definition_id}>
                      {d.code}
                    </option>
                  ))}
                  <option value={NEW_FEED}>
                    {t('admin.dns.threatFeedForm.newFeedOption')}
                  </option>
                </select>
              </div>
            )}
            {extraSchemaType === 'threat_feed' && feedDef === undefined && (
              <div className="form-group">
                <label htmlFor="threat-feed-code-input">
                  {t('admin.dns.threatFeedForm.codeLabel')}
                </label>
                <input
                  id="threat-feed-code-input"
                  data-testid="threat-feed-code-input"
                  className="mono"
                  value={feedDraft.code}
                  onChange={(e) => setFeedDraft((d) => ({ ...d, code: e.target.value }))}
                />
              </div>
            )}
            {extraSchemaType === 'threat_feed' && (
              <div className="form-group">
                <label htmlFor="threat-feed-format-select">
                  {t('admin.dns.threatFeedForm.formatLabel')}
                </label>
                <select
                  id="threat-feed-format-select"
                  data-testid="threat-feed-format-select"
                  value={feedDraft.format}
                  onChange={(e) =>
                    setFeedDraft((d) => ({
                      ...d,
                      format: e.target.value as ThreatFeedFormat,
                    }))
                  }
                >
                  {THREAT_FEED_FORMATS.map((f) => (
                    <option key={f} value={f}>
                      {t(FEED_FORMAT_LABELS[f])}
                    </option>
                  ))}
                </select>
              </div>
            )}
            {extraSchemaType === 'threat_feed' && (
              <fieldset className="form-group" data-testid="threat-feed-categories">
                <legend>{t('admin.dns.threatFeedForm.categoriesLabel')}</legend>
                {THREAT_FEED_CATEGORIES.map((c) => (
                  <label
                    key={c}
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: '0.4rem',
                      marginRight: '1rem',
                    }}
                  >
                    <input
                      type="checkbox"
                      data-testid={`threat-feed-category-${c}`}
                      checked={feedDraft.categories.includes(c)}
                      onChange={(e) =>
                        setFeedDraft((d) => ({
                          ...d,
                          categories: e.target.checked
                            ? [...d.categories, c]
                            : d.categories.filter((x) => x !== c),
                        }))
                      }
                      style={{ width: 'auto' }}
                    />
                    {t(FEED_CATEGORY_LABELS[c])}
                  </label>
                ))}
              </fieldset>
            )}
            {extraSchemaType === 'threat_feed' &&
              FEED_TEXT_FIELDS.map((field) => {
                const id = `threat-feed-${field.slug}-input`;
                const onChange = (
                  e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>,
                ) => setFeedDraft((d) => ({ ...d, [field.key]: e.target.value }));
                return (
                  <div className="form-group" key={field.key}>
                    <label htmlFor={id}>{t(field.label)}</label>
                    {field.multiline ? (
                      <textarea
                        id={id}
                        data-testid={id}
                        rows={2}
                        value={feedDraft[field.key]}
                        onChange={onChange}
                      />
                    ) : (
                      <input
                        id={id}
                        data-testid={id}
                        type={field.type ?? 'text'}
                        className={field.mono ? 'mono' : undefined}
                        value={feedDraft[field.key]}
                        onChange={onChange}
                      />
                    )}
                  </div>
                );
              })}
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
            {extraSchemaType === 'release_support' && (
              <fieldset
                className="form-group"
                data-testid="release-support-releases"
                style={{ gridColumn: '1 / -1' }}
              >
                <legend>{t('admin.dns.releaseSupportForm.releasesLabel')}</legend>
                {releasesQuery.error ? (
                  <ApiErrorAlert
                    error={releasesQuery.error}
                    testId="release-support-releases-error"
                    onRetry={loadRetry(releasesQuery.error, releasesQuery.refetch)}
                  />
                ) : releasesQuery.isLoading ? (
                  <div role="status">{t('admin.dns.releaseSupportForm.loading')}</div>
                ) : releaseRowIds.length === 0 ? (
                  <p data-testid="release-support-no-releases">
                    {t('admin.dns.releaseSupportForm.noReleases')}{' '}
                    <Link to="/admin/updates">{t('nav.admin.updates')}</Link>
                  </p>
                ) : (
                  <div className="form-grid">
                    {releaseRowIds.map((id) => {
                      const item = releaseItems.find((r) => r.release_id === id);
                      const selectId = `release-support-choice-${id}`;
                      return (
                        <div className="form-group" key={id}>
                          <label htmlFor={selectId}>
                            {item ? (
                              t('admin.dns.releaseSupportForm.release', {
                                version: item.product_version,
                                sequence: item.release_sequence,
                              })
                            ) : (
                              <span className="mono">{id}</span>
                            )}
                          </label>
                          <select
                            id={selectId}
                            data-testid={selectId}
                            value={releaseChoiceOf(id)}
                            onChange={(e) =>
                              setReleaseChoices((c) => ({
                                ...c,
                                [id]: e.target.value as ReleaseSupportChoice,
                              }))
                            }
                          >
                            {RELEASE_SUPPORT_CHOICES.map((c) => (
                              <option key={c} value={c}>
                                {t(RELEASE_CHOICE_LABELS[c])}
                              </option>
                            ))}
                          </select>
                          <div style={{ fontSize: '0.8rem', marginTop: '4px' }}>
                            {item
                              ? inWords(
                                  releaseVerificationLabel(item.verification_state),
                                  item.verification_state,
                                )
                              : t('admin.dns.releaseSupportForm.notRegistered')}
                          </div>
                        </div>
                      );
                    })}
                  </div>
                )}
              </fieldset>
            )}
          </div>
          {extraSchemaType === 'threat_feed' && feedProblems.length > 0 && (
            <div
              className="text-danger"
              role="alert"
              style={{ fontSize: '0.85rem', margin: '0.5rem 0' }}
              data-testid="threat-feed-form-problems"
            >
              {t('admin.dns.threatFeedForm.problemsTitle')}
              <ul style={{ margin: '4px 0 0', paddingLeft: '18px' }}>
                {feedProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
          {extraSchemaType === 'dns_profile' && profileProblems.length > 0 && (
            <div
              className="text-danger"
              role="alert"
              style={{ fontSize: '0.85rem', margin: '0.5rem 0' }}
              data-testid="dns-profile-form-problems"
            >
              {t('admin.dns.threatFeedForm.problemsTitle')}
              <ul style={{ margin: '4px 0 0', paddingLeft: '18px' }}>
                {profileProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
          {extraSchemaType === 'release_support' && releaseProblems.length > 0 && (
            <div
              className="text-danger"
              role="alert"
              style={{ fontSize: '0.85rem', margin: '0.5rem 0' }}
              data-testid="release-support-form-problems"
            >
              {t('admin.dns.threatFeedForm.problemsTitle')}
              <ul style={{ margin: '4px 0 0', paddingLeft: '18px' }}>
                {releaseProblems.map((fe) => (
                  <li key={`${fe.field}:${fe.reason}`}>{describeFieldError(fe, t)}</li>
                ))}
              </ul>
            </div>
          )}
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
