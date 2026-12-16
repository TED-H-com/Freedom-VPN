import { getUserErrorMessage, isKnownErrorCode } from '../api/errors';
import type { Locale, TranslateFn } from '../i18n';

/**
 * What an error code a node reported means, in the operator's language.
 * Waiting for member grants and an expired serving lease keep the words the
 * node page already uses for them; any other code the contract lists uses
 * the portal's shared message for that code. A code the portal does not know,
 * or no code at all, gives null, and the page then shows only what the node
 * sent.
 */
export function nodeErrorWords(
  code: string | null | undefined,
  locale: Locale,
  t: TranslateFn,
): string | null {
  if (!code) {
    return null;
  }
  if (code === 'AWAITING_MEMBER_GRANTS') {
    return t('admin.nodeDetail.provisionalLease.waitingCopy');
  }
  if (code === 'LEASE_EXPIRED') {
    return t('admin.nodeDetail.leaseExpired.failureCopy');
  }
  return isKnownErrorCode(code) ? getUserErrorMessage(code, locale) : null;
}
