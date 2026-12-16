import type { PlanPayload } from '../api';
import type { FieldErrorLike } from './fieldErrors';

/**
 * The plan revision form's fields as the operator types them. A new revision
 * starts from the plan's newest revision; a first plan starts empty, because
 * prices, device limits and exit groups are the operator's decisions.
 */
export interface PlanDraft {
  nameZh: string;
  nameEn: string;
  deviceLimit: string;
  amountMinor: string;
  currency: string;
  billingInterval: '' | 'month' | 'year';
  provider: string;
  providerPriceRef: string;
  exitGroupIds: readonly string[];
  rateLimit: PlanPayload['rate_limit'];
}

/** The revisions a new plan revision pins; null when none is published yet. */
export interface PlanRefs {
  fairUseRevisionId: string | null;
  dnsProfileRevisionId: string | null;
}

// The only payment provider the billing service talks to.
const DEFAULT_PROVIDER = 'stripe';
const MAX_SAFE_MINOR = 9007199254740991n;

/** The form's starting fields: the plan's newest revision, or empty for a first plan. */
export function planDraftFrom(payload: PlanPayload | undefined): PlanDraft {
  if (!payload) {
    return {
      nameZh: '',
      nameEn: '',
      deviceLimit: '',
      amountMinor: '',
      currency: '',
      billingInterval: '',
      provider: DEFAULT_PROVIDER,
      providerPriceRef: '',
      exitGroupIds: [],
      rateLimit: null,
    };
  }
  return {
    nameZh: payload.display_name['zh-TW'],
    nameEn: payload.display_name.en ?? '',
    deviceLimit: String(payload.device_limit),
    amountMinor: String(payload.price.amount_minor),
    currency: payload.price.currency,
    billingInterval: payload.price.billing_interval,
    provider: payload.price.provider,
    providerPriceRef: payload.price.provider_price_ref,
    exitGroupIds: [...new Set(payload.exit_group_ids)],
    rateLimit: payload.rate_limit ?? null,
  };
}

function wholeNumber(value: string): bigint | null {
  const v = value.trim();
  return /^\d+$/.test(v) ? BigInt(v) : null;
}

/**
 * What stops the draft from becoming a plan revision, as field errors the
 * page names in words. An empty list means planPayloadFrom can build it.
 */
export function planDraftProblems(
  draft: PlanDraft,
  refs: PlanRefs,
  newPlanCode?: string,
): FieldErrorLike[] {
  const problems: FieldErrorLike[] = [];
  if (newPlanCode !== undefined) {
    const code = newPlanCode.trim();
    if (code === '') {
      problems.push({ field: '/code', reason: 'required' });
    } else if (!/^[a-z0-9][a-z0-9_-]{0,63}$/.test(code)) {
      problems.push({ field: '/code', reason: 'format' });
    }
  }
  const nameZh = draft.nameZh.trim();
  if (nameZh === '') {
    problems.push({ field: '/payload/display_name/zh-TW', reason: 'required' });
  } else if (nameZh.length > 200) {
    problems.push({ field: '/payload/display_name/zh-TW', reason: 'too_long' });
  }
  if (draft.nameEn.trim().length > 200) {
    problems.push({ field: '/payload/display_name/en', reason: 'too_long' });
  }

  const limit = wholeNumber(draft.deviceLimit);
  if (draft.deviceLimit.trim() === '') {
    problems.push({ field: '/payload/device_limit', reason: 'required' });
  } else if (limit === null || limit < 1n || limit > 100n) {
    problems.push({ field: '/payload/device_limit', reason: 'out_of_range' });
  }

  if (draft.exitGroupIds.length === 0) {
    problems.push({ field: '/payload/exit_group_ids', reason: 'required' });
  } else if (draft.exitGroupIds.length > 100) {
    problems.push({ field: '/payload/exit_group_ids', reason: 'out_of_range' });
  }

  const amount = wholeNumber(draft.amountMinor);
  if (draft.amountMinor.trim() === '') {
    problems.push({ field: '/payload/price/amount_minor', reason: 'required' });
  } else if (amount === null || amount > MAX_SAFE_MINOR) {
    problems.push({ field: '/payload/price/amount_minor', reason: 'invalid' });
  }

  const currency = draft.currency.trim().toUpperCase();
  if (currency === '') {
    problems.push({ field: '/payload/price/currency', reason: 'required' });
  } else if (!/^[A-Z]{3}$/.test(currency)) {
    problems.push({ field: '/payload/price/currency', reason: 'format' });
  }

  if (draft.billingInterval === '') {
    problems.push({ field: '/payload/price/billing_interval', reason: 'required' });
  }

  const priceRef = draft.providerPriceRef.trim();
  if (priceRef === '') {
    problems.push({ field: '/payload/price/provider_price_ref', reason: 'required' });
  } else if (priceRef.length > 255) {
    problems.push({ field: '/payload/price/provider_price_ref', reason: 'too_long' });
  }

  if (refs.fairUseRevisionId === null) {
    problems.push({ field: '/payload/fair_use_revision_id', reason: 'publish_first' });
  }
  if (refs.dnsProfileRevisionId === null) {
    problems.push({
      field: '/payload/dns_profile_revision_id',
      reason: 'publish_first',
    });
  }
  return problems;
}

/**
 * The plan revision payload. Call it only when planDraftProblems finds
 * nothing; it trusts the draft's numbers and both references.
 */
export function planPayloadFrom(draft: PlanDraft, refs: PlanRefs): PlanPayload {
  const nameEn = draft.nameEn.trim();
  return {
    display_name: {
      'zh-TW': draft.nameZh.trim(),
      ...(nameEn === '' ? {} : { en: nameEn }),
    },
    device_limit: Number.parseInt(draft.deviceLimit.trim(), 10),
    exit_group_ids: [...new Set(draft.exitGroupIds)],
    price: {
      amount_minor: Number(draft.amountMinor.trim()),
      currency: draft.currency.trim().toUpperCase(),
      billing_interval: draft.billingInterval === 'year' ? 'year' : 'month',
      provider: draft.provider.trim() || DEFAULT_PROVIDER,
      provider_price_ref: draft.providerPriceRef.trim(),
    },
    rate_limit: draft.rateLimit ?? null,
    fair_use_revision_id: refs.fairUseRevisionId ?? '',
    dns_profile_revision_id: refs.dnsProfileRevisionId ?? '',
  };
}

/** Adds or removes one exit group, keeping the draft's order. */
export function toggleExitGroup(
  ids: readonly string[],
  groupId: string,
  checked: boolean,
): string[] {
  const rest = ids.filter((id) => id !== groupId);
  return checked ? [...rest, groupId] : rest;
}
