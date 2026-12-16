import { describe, expect, it } from 'vitest';
import {
  MEMBER_BILLING_PATH,
  currencyDigits,
  formatOfferedPrice,
  pickReturnUrl,
} from '../checkout';

describe('src/lib/checkout', () => {
  it('TestMEM01_CurrencyDigitsMatchTheServer', () => {
    // Same table as the server's billing.CurrencyDigits.
    expect(currencyDigits('JPY')).toBe(0);
    expect(currencyDigits('KRW')).toBe(0);
    expect(currencyDigits('TWD')).toBe(2);
    expect(currencyDigits('USD')).toBe(2);
    expect(currencyDigits('KWD')).toBe(3);
    expect(currencyDigits('XYZ')).toBeNull();
    expect(currencyDigits('twd')).toBeNull();
  });

  it('TestMEM01_PriceKeepsEveryMinorDigit', () => {
    const month = {
      amount_minor: 15000,
      currency: 'TWD',
      billing_interval: 'month',
    } as const;
    expect(formatOfferedPrice(month, 'en')).toBe('NT$150.00');
    expect(formatOfferedPrice(month, 'zh-TW')).toBe('$150.00');
    expect(
      formatOfferedPrice(
        { amount_minor: 150000, currency: 'TWD', billing_interval: 'year' },
        'en',
      ),
    ).toBe('NT$1,500.00');
    expect(
      formatOfferedPrice(
        { amount_minor: 199, currency: 'USD', billing_interval: 'month' },
        'en',
      ),
    ).toBe('$1.99');
    expect(
      formatOfferedPrice(
        { amount_minor: 5, currency: 'USD', billing_interval: 'month' },
        'en',
      ),
    ).toBe('$0.05');
    expect(
      formatOfferedPrice(
        { amount_minor: 1500, currency: 'JPY', billing_interval: 'month' },
        'en',
      ),
    ).toBe('¥1,500');
    expect(
      formatOfferedPrice(
        { amount_minor: 12345, currency: 'KWD', billing_interval: 'month' },
        'en',
      ),
    ).toMatch(/12\.345$/);
    // The largest amount the contract allows still shows its exact cents.
    expect(
      formatOfferedPrice(
        { amount_minor: 9007199254740991, currency: 'USD', billing_interval: 'year' },
        'en',
      ),
    ).toBe('$90,071,992,547,409.91');
  });

  it('TestMEM01_PriceWithoutKnownDigitsShowsTheRawAmount', () => {
    expect(
      formatOfferedPrice(
        { amount_minor: 123, currency: 'XYZ', billing_interval: 'month' },
        'en',
      ),
    ).toBe('XYZ 123');
    expect(
      formatOfferedPrice(
        { amount_minor: -1, currency: 'USD', billing_interval: 'month' },
        'en',
      ),
    ).toBe('USD -1');
  });

  it('TestMEM01_ReturnUrlPrefersThisPortalsBillingPage', () => {
    const origin = 'https://portal.example.com';
    expect(MEMBER_BILLING_PATH).toBe('/member/billing');
    expect(
      pickReturnUrl(
        [
          'https://other.example.com/member/billing',
          'https://portal.example.com/elsewhere',
          'https://portal.example.com/member/billing',
        ],
        origin,
      ),
    ).toBe('https://portal.example.com/member/billing');
    // Another page on this origin beats a different origin.
    expect(
      pickReturnUrl(
        [
          'https://other.example.com/member/billing',
          'https://portal.example.com/elsewhere',
        ],
        origin,
      ),
    ).toBe('https://portal.example.com/elsewhere');
    // No URL on this origin: the first allowed URL, exactly as listed.
    expect(
      pickReturnUrl(
        ['https://other.example.com/member/billing?x=1', 'https://third.example.com/'],
        origin,
      ),
    ).toBe('https://other.example.com/member/billing?x=1');
    // A URL that does not parse is never treated as this origin.
    expect(pickReturnUrl(['not a url', 'https://portal.example.com/a'], origin)).toBe(
      'https://portal.example.com/a',
    );
    expect(pickReturnUrl([], origin)).toBeNull();
    expect(pickReturnUrl(undefined, origin)).toBeNull();
  });
});
