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

/**
 * A node's recent errors, newest first. Errors seen at the same moment keep
 * the order they were listed in, so an error control adds after the node's
 * own, such as the node not being serviceable, still follows them. A time
 * that does not read as one sorts last.
 */
export function errorsNewestFirst<E extends { observed_at: string }>(
  errors: readonly E[],
): E[] {
  return errors
    .map((error, index) => {
      const at = Date.parse(error.observed_at);
      return { error, index, at: Number.isNaN(at) ? -Infinity : at };
    })
    .sort((a, b) => (a.at === b.at ? a.index - b.index : b.at - a.at))
    .map(({ error }) => error);
}
