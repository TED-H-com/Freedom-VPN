import { describe, expect, it } from 'vitest';
import { en, zhTW, type TranslateFn } from '../../i18n';
import {
  describeFieldError,
  fieldNameOf,
  fupLocation,
  tierIndexOf,
} from '../fieldErrors';

function translator(dict: Readonly<Record<string, string>>): TranslateFn {
  return (key, params) => {
    let text = dict[key] ?? key;
    for (const [k, v] of Object.entries(params ?? {})) {
      text = text.replaceAll(`{${k}}`, String(v));
    }
    return text;
  };
}

const tZh = translator(zhTW);
const tEn = translator(en);

describe('src/lib/fieldErrors', () => {
  it('TestFieldErrors_FieldNameIsTheLastNamedSegment', () => {
    expect(fieldNameOf('/payload/update_interval_seconds')).toBe(
      'update_interval_seconds',
    );
    expect(fieldNameOf('tiers[1].threshold_bytes')).toBe('threshold_bytes');
    expect(fieldNameOf('/payload/tiers/2/threshold_bytes')).toBe('threshold_bytes');
    expect(fieldNameOf('/replay_unavailable/0/start_seq')).toBe('start_seq');
    expect(fieldNameOf('/code')).toBe('code');
    expect(fieldNameOf('')).toBe('');

    expect(tierIndexOf('tiers[3].rates')).toBe(3);
    expect(tierIndexOf('/payload/tiers/2/threshold_bytes')).toBe(2);
    expect(tierIndexOf('/payload/minimum_rate')).toBeNull();
    expect(tierIndexOf('tiers')).toBeNull();
  });

  it('TestFieldErrors_DescribeNamesTheFieldInTheChosenLanguage', () => {
    expect(describeFieldError({ field: '/code', reason: 'invalid' }, tZh)).toBe(
      '代碼：內容不符合規則',
    );
    expect(describeFieldError({ field: '/code', reason: 'invalid' }, tEn)).toBe(
      'Code: Not valid',
    );
    expect(
      describeFieldError(
        { field: '/payload/tiers/2/threshold_bytes', reason: 'schema_invalid' },
        tZh,
      ),
    ).toBe('級距 2 的門檻：內容不符合規則');
    expect(
      describeFieldError(
        { field: '/payload/tiers/2/threshold_bytes', reason: 'schema_invalid' },
        tEn,
      ),
    ).toBe('Threshold (tier 2): Not valid');
    expect(
      describeFieldError({ field: '/group_ids', reason: 'unknown group' }, tZh),
    ).toBe('會員群組：找不到指定的項目');
    expect(describeFieldError({ field: '/reason', reason: 'required' }, tEn)).toBe(
      'Reason: Required',
    );
  });

  it('TestFieldErrors_UnknownFieldsAndReasonsStillReadAsWords', () => {
    // Field paths and reasons the server reports; none may reach the screen as is.
    const reported = [
      { field: '/payload/content_sha256', reason: 'schema_invalid' },
      { field: '/replay_unavailable/0/end_seq', reason: 'range_too_large' },
      { field: '/dns_policy_evidence/feeds', reason: 'feed_code values must be unique' },
      {
        field: '/payload/minimum_rate/down_bps',
        reason: 'fair_use_rate_below_minimum_rate',
      },
      { field: '/clear_capacity', reason: 'conflicts_with_capacity' },
      { field: '/interval_end', reason: 'interval_order' },
      { field: '/publication_intent', reason: 'enum' },
    ];
    for (const fe of reported) {
      for (const t of [tZh, tEn]) {
        const text = describeFieldError(fe, t);
        expect(text, fe.field).not.toMatch(/[/_]|\bfieldError\./);
      }
    }
    const unknown = { field: '/replay_unavailable/0/end_seq', reason: 'schema_invalid' };
    expect(describeFieldError(unknown, tZh)).toBe('其中一個欄位：內容不符合規則');
    expect(describeFieldError(unknown, tEn)).toBe('One of the fields: Not valid');
  });

  it('TestDNS_ThreatFeedProblemsNameTheFieldAndWhatIsWrong', () => {
    // The reasons the server gives a threat feed revision it refuses.
    expect(
      describeFieldError(
        { field: '/payload/source_url', reason: 'threat_feed_invalid_url' },
        tEn,
      ),
    ).toBe('Source address: Must be a plain https address');
    expect(
      describeFieldError(
        {
          field: '/payload/commercial_use_basis',
          reason: 'threat_feed_unconfirmed_commercial_basis',
        },
        tZh,
      ),
    ).toBe('商業使用依據：必須說明允許商業使用的依據');
    expect(
      describeFieldError(
        { field: '/payload/valid_until', reason: 'threat_feed_invalid_validity_window' },
        tEn,
      ),
    ).toBe('Valid until: In the wrong order');
    expect(
      describeFieldError(
        { field: '/payload/content_sha256', reason: 'threat_feed_invalid_digest' },
        tEn,
      ),
    ).toBe('File SHA-256: Not in the expected format');
    expect(
      describeFieldError(
        { field: '/payload/max_size_bytes', reason: 'threat_feed_invalid_max_size' },
        tZh,
      ),
    ).toBe('最大下載大小：超出允許範圍');
    expect(
      describeFieldError(
        { field: '/payload/categories/1', reason: 'schema_invalid' },
        tEn,
      ),
    ).toBe('Categories: Not valid');
    const fields = [
      'feed_code',
      'provider',
      'license_name',
      'license_url',
      'commercial_use_basis',
      'attribution',
      'format',
      'categories',
      'content_sha256',
      'max_size_bytes',
      'valid_from',
      'valid_until',
      'source_url',
    ];
    for (const name of fields) {
      for (const t of [tZh, tEn]) {
        const text = describeFieldError(
          { field: `/payload/${name}`, reason: 'required' },
          t,
        );
        expect(text, name).not.toMatch(
          /[/_]|\bfieldError\.|其中一個欄位|One of the fields/,
        );
      }
    }
  });

  it('TestUPD_ReleaseSupportProblemsNameTheListAndWhatIsWrong', () => {
    expect(
      describeFieldError(
        {
          field: '/payload/minimum_serving_version/serving_release_ids',
          reason: 'release_serving_empty',
        },
        tEn,
      ),
    ).toBe('Releases nodes may run: At least one release is needed');
    expect(
      describeFieldError(
        {
          field: '/payload/minimum_serving_version/serving_release_ids',
          reason: 'release_serving_empty',
        },
        tZh,
      ),
    ).toBe('節點可執行的版本：至少需要一個版本');
    expect(
      describeFieldError(
        { field: '/payload/approved_release_ids/0', reason: 'release_unknown_id' },
        tEn,
      ),
    ).toBe('Releases approved for updates: Not found');
    expect(
      describeFieldError(
        {
          field: '/payload/revoked_release_ids/1',
          reason: 'release_revoked_overlaps_active_set',
        },
        tZh,
      ),
    ).toBe('已撤銷的版本：與其他欄位的設定衝突');
    expect(
      describeFieldError(
        {
          field: '/payload/approved_release_ids/2',
          reason: 'release_approved_not_subset_of_serving',
        },
        tEn,
      ),
    ).toBe('Releases approved for updates: Conflicts with another setting');
    expect(
      describeFieldError(
        {
          field: '/payload/minimum_serving_version/serving_release_ids/3',
          reason: 'release_duplicate_id',
        },
        tEn,
      ),
    ).toBe('Releases nodes may run: Already in use');
  });

  it('TestMEM02_PlanProblemsNameTheFieldInWords', () => {
    const cases: [string, string, typeof tEn, string][] = [
      ['/payload/display_name/zh-TW', 'required', tEn, 'Chinese name: Required'],
      ['/payload/display_name/en', 'too_long', tZh, '英文名稱：太長'],
      ['/payload/price/provider_price_ref', 'required', tZh, 'Stripe 價格 ID：必須填寫'],
      ['/payload/price/amount_minor', 'plan_price_invalid', tEn, 'Price: Not valid'],
      ['/payload/price/billing_interval', 'required', tZh, '收費週期：必須填寫'],
      [
        '/payload/exit_group_ids/1',
        'plan_exit_group_duplicate',
        tEn,
        'Exit groups: Already in use',
      ],
      [
        '/payload/exit_group_ids/0',
        'plan_unknown_exit_group',
        tZh,
        '出口群組：找不到指定的項目',
      ],
      [
        '/payload/device_limit',
        'plan_device_limit_invalid',
        tEn,
        'Device limit: Outside the allowed range',
      ],
      [
        '/payload/fair_use_revision_id',
        'publish_first',
        tEn,
        'Fair-use policy: Publish one first',
      ],
      [
        '/payload/dns_profile_revision_id',
        'plan_missing_dns_profile_revision',
        tZh,
        'DNS 設定檔：請先發布一份',
      ],
    ];
    for (const [field, reason, t, want] of cases) {
      expect(describeFieldError({ field, reason }, t), `${field} ${reason}`).toBe(want);
    }
  });

  it('TestFieldErrors_FupProblemsNameTheTier', () => {
    expect(fupLocation('tiers[0].threshold_bytes', tZh)).toBe('級距 0');
    expect(fupLocation('tiers[1].rates', tEn)).toBe('Tier 1');
    expect(fupLocation('effective_at', tZh)).toBe('生效時間');
    expect(fupLocation('minimum_rate_bps', tEn)).toBe('Minimum guaranteed rate');
    expect(fupLocation('tiers', tZh)).toBe('級距');
  });
});
