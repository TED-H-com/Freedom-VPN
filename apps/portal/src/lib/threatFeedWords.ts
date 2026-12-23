import type { TranslateFn, TranslationKey } from '../i18n';

/**
 * Words for each error code control reports for a threat feed's last
 * refresh. Control turns every reason a refresh can fail into one of these
 * codes before it leaves the server; a Go test beside that mapping checks
 * that this list names every code it can send, and no other.
 */
const FEED_ERROR_WORDS = {
  DEPENDENCY_UNAVAILABLE: 'admin.dns.feed.error.dependencyUnavailable',
  HASH_MISMATCH: 'admin.dns.feed.error.hashMismatch',
  PAYLOAD_TOO_LARGE: 'admin.dns.feed.error.payloadTooLarge',
  VALIDATION_FAILED: 'admin.dns.feed.error.validationFailed',
  INTERNAL_ERROR: 'admin.dns.feed.error.internalError',
} as const satisfies Record<string, TranslationKey>;

/**
 * What a threat feed's last refresh error means, in the operator's language.
 * A code control does not send for feeds, or no code, gives null; the page
 * then shows the message control sent with it.
 */
export function feedErrorWords(
  code: string | null | undefined,
  t: TranslateFn,
): string | null {
  if (!code || !Object.hasOwn(FEED_ERROR_WORDS, code)) {
    return null;
  }
  return t(FEED_ERROR_WORDS[code as keyof typeof FEED_ERROR_WORDS]);
}
