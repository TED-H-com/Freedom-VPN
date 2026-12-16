import { describe, expect, it } from 'vitest';
import type { PlanPayload } from '../../api';
import {
  planDraftFrom,
  planDraftProblems,
  planPayloadFrom,
  toggleExitGroup,
} from '../planDraft';

const GROUP_A = '63575bae-2d23-45c0-ae11-ba6bb9ace34a';
const GROUP_B = '7b1e2c3d-4f5a-4b6c-8d7e-9f0a1b2c3d4e';
const FUP_REV = '8d3b9d9a-d489-4583-a054-d07a63b90415';
const DNS_REV = '5c2e8f1a-3b4d-4e6f-9a0b-1c2d3e4f5a6b';
const REFS = { fairUseRevisionId: FUP_REV, dnsProfileRevisionId: DNS_REV };

const CURRENT: PlanPayload = {
  display_name: { 'zh-TW': '家庭方案', en: 'Family plan' },
  device_limit: 5,
  exit_group_ids: [GROUP_A],
  price: {
    amount_minor: 29900,
    currency: 'TWD',
    billing_interval: 'year',
    provider: 'stripe',
    provider_price_ref: 'price_1Example',
  },
  rate_limit: { down_bps: 200000000, up_bps: 50000000 },
  fair_use_revision_id: '1e0f9d8c-7b6a-4594-8372-6150e4d3c2b1',
  dns_profile_revision_id: '2f1e0d9c-8b7a-4695-9483-7261f5e4d3c2',
};

describe('src/lib/planDraft (§14.2, §15.2)', () => {
  it('TestMEM02_PlanDraftStartsFromTheNewestRevision', () => {
    expect(planDraftFrom(CURRENT)).toEqual({
      nameZh: '家庭方案',
      nameEn: 'Family plan',
      deviceLimit: '5',
      amountMinor: '29900',
      currency: 'TWD',
      billingInterval: 'year',
      provider: 'stripe',
      providerPriceRef: 'price_1Example',
      exitGroupIds: [GROUP_A],
      rateLimit: { down_bps: 200000000, up_bps: 50000000 },
    });
  });

  it('TestMEM02_FirstPlanStartsEmptyAndNamesEveryMissingField', () => {
    const draft = planDraftFrom(undefined);
    expect(draft.deviceLimit).toBe('');
    expect(draft.amountMinor).toBe('');
    expect(draft.providerPriceRef).toBe('');
    expect(draft.exitGroupIds).toEqual([]);
    expect(
      planDraftProblems(
        draft,
        { fairUseRevisionId: null, dnsProfileRevisionId: null },
        '',
      ),
    ).toEqual([
      { field: '/code', reason: 'required' },
      { field: '/payload/display_name/zh-TW', reason: 'required' },
      { field: '/payload/device_limit', reason: 'required' },
      { field: '/payload/exit_group_ids', reason: 'required' },
      { field: '/payload/price/amount_minor', reason: 'required' },
      { field: '/payload/price/currency', reason: 'required' },
      { field: '/payload/price/billing_interval', reason: 'required' },
      { field: '/payload/price/provider_price_ref', reason: 'required' },
      { field: '/payload/fair_use_revision_id', reason: 'publish_first' },
      { field: '/payload/dns_profile_revision_id', reason: 'publish_first' },
    ]);
  });

  it('TestMEM02_PlanDraftRefusesValuesTheServerWouldRefuse', () => {
    const draft = {
      ...planDraftFrom(CURRENT),
      deviceLimit: '101',
      amountMinor: '19.90',
      currency: 'NT$',
    };
    expect(planDraftProblems(draft, REFS, 'Family Plan')).toEqual([
      { field: '/code', reason: 'format' },
      { field: '/payload/device_limit', reason: 'out_of_range' },
      { field: '/payload/price/amount_minor', reason: 'invalid' },
      { field: '/payload/price/currency', reason: 'format' },
    ]);
    expect(planDraftProblems({ ...draft, deviceLimit: '0' }, REFS)).toContainEqual({
      field: '/payload/device_limit',
      reason: 'out_of_range',
    });
  });

  it('TestMEM02_PlanPayloadKeepsTheRateAndPinsTheGivenRevisions', () => {
    const draft = {
      ...planDraftFrom(CURRENT),
      nameEn: '  ',
      deviceLimit: ' 6 ',
      currency: 'usd',
      exitGroupIds: toggleExitGroup([GROUP_A], GROUP_B, true),
    };
    expect(planDraftProblems(draft, REFS)).toEqual([]);
    expect(planPayloadFrom(draft, REFS)).toEqual({
      display_name: { 'zh-TW': '家庭方案' },
      device_limit: 6,
      exit_group_ids: [GROUP_A, GROUP_B],
      price: {
        amount_minor: 29900,
        currency: 'USD',
        billing_interval: 'year',
        provider: 'stripe',
        provider_price_ref: 'price_1Example',
      },
      rate_limit: { down_bps: 200000000, up_bps: 50000000 },
      fair_use_revision_id: FUP_REV,
      dns_profile_revision_id: DNS_REV,
    });
  });

  it('TestMEM02_ExitGroupToggleKeepsTheOrderOfTheRest', () => {
    expect(toggleExitGroup([GROUP_A, GROUP_B], GROUP_A, false)).toEqual([GROUP_B]);
    expect(toggleExitGroup([GROUP_B], GROUP_A, true)).toEqual([GROUP_B, GROUP_A]);
    expect(toggleExitGroup([GROUP_A], GROUP_A, true)).toEqual([GROUP_A]);
  });
});
