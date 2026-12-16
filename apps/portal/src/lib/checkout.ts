/**
 * Member checkout helpers (§16.2, §18.4).
 *
 * The server lists the plans a checkout accepts and the exact return URLs it
 * allows on `MemberSelf.checkout`; these helpers format a plan's price and pick
 * the return URL that brings the member back to this portal.
 */

import type { OfferedPrice } from '../api';

/** The billing page path a checkout or the provider's billing page returns to. */
export const MEMBER_BILLING_PATH = '/member/billing';

// Same minor-unit digits as the server's billing.CurrencyDigits; the server
// leaves out any plan whose currency is not in this table.
const ZERO_DIGIT = new Set(['JPY', 'KRW', 'VND', 'CLP', 'XOF', 'XAF']);
const THREE_DIGIT = new Set(['BHD', 'JOD', 'KWD', 'OMR', 'TND']);
const TWO_DIGIT = new Set([
  'USD',
  'TWD',
  'EUR',
  'GBP',
  'CAD',
  'AUD',
  'NZD',
  'CHF',
  'HKD',
  'SGD',
  'CNY',
  'SEK',
  'NOK',
  'DKK',
  'INR',
  'BRL',
  'MXN',
  'THB',
  'MYR',
  'IDR',
  'PHP',
  'PLN',
  'CZK',
  'ILS',
  'ZAR',
]);

/** Minor-unit digits of a currency, or null when the server would not price it. */
export function currencyDigits(currency: string): number | null {
  if (ZERO_DIGIT.has(currency)) return 0;
  if (THREE_DIGIT.has(currency)) return 3;
  if (TWO_DIGIT.has(currency)) return 2;
  return null;
}

/**
 * Formats an offered price in the reader's locale, for example "NT$150.00".
 * The amount is split into whole and minor units with exact integer
 * arithmetic, so no float rounding can change the digits shown.
 */
export function formatOfferedPrice(price: OfferedPrice, locale: string): string {
  const digits = currencyDigits(price.currency);
  if (
    digits === null ||
    !Number.isSafeInteger(price.amount_minor) ||
    price.amount_minor < 0
  ) {
    return `${price.currency} ${String(price.amount_minor)}`;
  }
  const scale = 10 ** digits;
  const minor = price.amount_minor % scale;
  const whole = (price.amount_minor - minor) / scale;
  const format = new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: price.currency,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
  if (digits === 0) return format.format(whole);
  // Format the whole units with zero minor digits, then put the exact minor
  // digits in their place.
  const fraction = String(minor).padStart(digits, '0');
  return format
    .formatToParts(whole)
    .map((part) => (part.type === 'fraction' ? fraction : part.value))
    .join('');
}

/**
 * Picks the return URL for a checkout or the provider's billing page from the
 * server's exact allowlist: the billing page on this portal's own origin first,
 * then any page on this origin, then the first allowed URL. Null when the
 * server allows none.
 */
export function pickReturnUrl(
  allowed: readonly string[] | undefined,
  origin: string,
): string | null {
  if (!allowed || allowed.length === 0) return null;
  const sameOrigin = allowed.filter((url) => originOf(url) === origin);
  return (
    sameOrigin.find((url) => pathOf(url) === MEMBER_BILLING_PATH) ??
    sameOrigin[0] ??
    allowed[0] ??
    null
  );
}

function originOf(url: string): string | null {
  try {
    return new URL(url).origin;
  } catch {
    return null;
  }
}

function pathOf(url: string): string | null {
  try {
    return new URL(url).pathname;
  } catch {
    return null;
  }
}
