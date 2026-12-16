import type { ThreatFeedPayload } from '../api';
import type { FieldErrorLike } from './fieldErrors';

export type ThreatFeedFormat = ThreatFeedPayload['format'];
export type ThreatFeedCategory = ThreatFeedPayload['categories'][number];

export const THREAT_FEED_FORMATS: readonly ThreatFeedFormat[] = [
  'domain_list',
  'hosts',
  'adblock',
];
export const THREAT_FEED_CATEGORIES: readonly ThreatFeedCategory[] = [
  'malware',
  'phishing',
  'ads',
  'family',
];

/** What the threat feed form holds while the operator edits it. Dates are UTC days. */
export interface ThreatFeedDraft {
  /** The new feed's code; an existing feed keeps its own. */
  code: string;
  provider: string;
  sourceUrl: string;
  format: ThreatFeedFormat;
  categories: ThreatFeedCategory[];
  contentSha256: string;
  maxSizeBytes: string;
  validFrom: string;
  validUntil: string;
  licenseName: string;
  licenseUrl: string;
  commercialUseBasis: string;
  attribution: string;
}

export const EMPTY_THREAT_FEED_DRAFT: ThreatFeedDraft = {
  code: '',
  provider: '',
  sourceUrl: '',
  format: 'domain_list',
  categories: [],
  contentSha256: '',
  maxSizeBytes: '',
  validFrom: '',
  validUntil: '',
  licenseName: '',
  licenseUrl: '',
  commercialUseBasis: '',
  attribution: '',
};

/** The form's starting values for an existing feed: its newest revision. */
export function threatFeedDraftFrom(
  payload: ThreatFeedPayload,
  code: string,
): ThreatFeedDraft {
  return {
    code,
    provider: payload.provider,
    sourceUrl: payload.source_url,
    format: payload.format,
    categories: [...payload.categories],
    contentSha256: payload.content_sha256,
    maxSizeBytes: payload.max_size_bytes,
    validFrom: payload.valid_from.slice(0, 10),
    validUntil: payload.valid_until.slice(0, 10),
    licenseName: payload.license_name,
    licenseUrl: payload.license_url,
    commercialUseBasis: payload.commercial_use_basis,
    attribution: payload.attribution ?? '',
  };
}

const CODE = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const SHA256 = /^[0-9a-f]{64}$/;
const DAY = /^\d{4}-\d{2}-\d{2}$/;
const POSITIVE = /^[1-9]\d*$/;

/**
 * What is missing or malformed, as field errors in the API's own shape, so the
 * page names each field the way it names the server's answer. Control checks
 * the rest, such as the source host and the commercial use basis.
 */
export function threatFeedDraftProblems(
  draft: ThreatFeedDraft,
  isNew: boolean,
): FieldErrorLike[] {
  const problems: FieldErrorLike[] = [];
  const required = (field: string, value: string) => {
    if (value.trim() === '') problems.push({ field, reason: 'required' });
  };
  const https = (field: string, value: string) => {
    if (value.trim() === '') {
      problems.push({ field, reason: 'required' });
    } else if (!value.trim().toLowerCase().startsWith('https://')) {
      problems.push({ field, reason: 'format' });
    }
  };

  if (isNew) {
    if (draft.code.trim() === '') {
      problems.push({ field: '/code', reason: 'required' });
    } else if (!CODE.test(draft.code.trim())) {
      problems.push({ field: '/code', reason: 'format' });
    }
  }
  required('/payload/provider', draft.provider);
  https('/payload/source_url', draft.sourceUrl);
  if (draft.categories.length === 0) {
    problems.push({ field: '/payload/categories', reason: 'required' });
  }
  const sha = draft.contentSha256.trim().toLowerCase();
  if (sha === '') {
    problems.push({ field: '/payload/content_sha256', reason: 'required' });
  } else if (!SHA256.test(sha)) {
    problems.push({ field: '/payload/content_sha256', reason: 'format' });
  }
  if (draft.maxSizeBytes.trim() === '') {
    problems.push({ field: '/payload/max_size_bytes', reason: 'required' });
  } else if (!POSITIVE.test(draft.maxSizeBytes.trim())) {
    problems.push({ field: '/payload/max_size_bytes', reason: 'format' });
  }
  for (const [field, value] of [
    ['/payload/valid_from', draft.validFrom],
    ['/payload/valid_until', draft.validUntil],
  ] as const) {
    if (value === '') {
      problems.push({ field, reason: 'required' });
    } else if (!DAY.test(value)) {
      problems.push({ field, reason: 'format' });
    }
  }
  if (
    DAY.test(draft.validFrom) &&
    DAY.test(draft.validUntil) &&
    draft.validUntil < draft.validFrom
  ) {
    problems.push({ field: '/payload/valid_until', reason: 'interval_order' });
  }
  required('/payload/license_name', draft.licenseName);
  https('/payload/license_url', draft.licenseUrl);
  required('/payload/commercial_use_basis', draft.commercialUseBasis);
  return problems;
}

/**
 * The payload the form sends. An existing feed keeps its feed code, and a date
 * the operator left alone keeps its exact time; a changed date runs from the
 * start of that UTC day or to its last second.
 */
export function threatFeedPayloadFrom(
  draft: ThreatFeedDraft,
  updateIntervalSeconds: number,
  current: ThreatFeedPayload | undefined,
): ThreatFeedPayload {
  const attribution = draft.attribution.trim();
  return {
    provider: draft.provider.trim(),
    feed_code: current?.feed_code ?? draft.code.trim(),
    license_name: draft.licenseName.trim(),
    license_url: draft.licenseUrl.trim(),
    commercial_use_basis: draft.commercialUseBasis.trim(),
    attribution: attribution === '' ? null : attribution,
    source_url: draft.sourceUrl.trim(),
    format: draft.format,
    categories: THREAT_FEED_CATEGORIES.filter((c) => draft.categories.includes(c)),
    content_sha256: draft.contentSha256.trim().toLowerCase(),
    max_size_bytes: draft.maxSizeBytes.trim(),
    valid_from:
      current && current.valid_from.slice(0, 10) === draft.validFrom
        ? current.valid_from
        : `${draft.validFrom}T00:00:00Z`,
    valid_until:
      current && current.valid_until.slice(0, 10) === draft.validUntil
        ? current.valid_until
        : `${draft.validUntil}T23:59:59Z`,
    update_interval_seconds: updateIntervalSeconds,
  };
}
