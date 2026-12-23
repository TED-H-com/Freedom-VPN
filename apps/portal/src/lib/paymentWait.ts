import type { MemberSelf } from '../api';

/**
 * How the billing page waits for the payment provider to confirm a payment
 * (§18.4, BILL03).
 *
 * The page never treats its own return from the provider as payment: it shows
 * "確認中" until `GET /member/me` reports a usable state, and rereads the
 * member while it waits. The server reports a checkout as waiting for a day,
 * also when the member left the provider's page without paying, so the page
 * rereads quickly at first, then more slowly, and then stops and says so.
 */

/** The page rereads every second for this long after it starts waiting. */
export const PAYMENT_WAIT_FAST_MS = 60_000;
/** After that it rereads this often. */
export const PAYMENT_WAIT_SLOW_INTERVAL_MS = 10_000;
/** It stops rereading by itself this long after it started waiting. */
export const PAYMENT_WAIT_LIMIT_MS = 10 * 60_000;

/**
 * Milliseconds until the next reread, or false once the page has waited
 * PAYMENT_WAIT_LIMIT_MS. A clock that moved backwards reads as a fresh wait.
 */
export function paymentWaitInterval(elapsedMs: number): number | false {
  if (!(elapsedMs < PAYMENT_WAIT_LIMIT_MS)) return false;
  return elapsedMs < PAYMENT_WAIT_FAST_MS ? 1000 : PAYMENT_WAIT_SLOW_INTERVAL_MS;
}

/**
 * Whether the page waits for a payment to be confirmed: the member came back
 * from the provider, or the server says a checkout is waiting, and the
 * member's service is not usable yet.
 */
export function waitsForPaymentConfirmation(
  me: MemberSelf | undefined,
  returnedFromCheckout: boolean,
): boolean {
  if (me === undefined) return false;
  const state = me.entitlement.state;
  if (state === 'active' || state === 'cancel_at_period_end') return false;
  return (
    returnedFromCheckout || me.next_actions.includes('wait_for_payment_confirmation')
  );
}
