import { describe, expect, it } from 'vitest';
import { en, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { feedErrorWords } from '../threatFeedWords';

// A threat feed's last refresh error reads as words in the operator's
// language. A Go test beside control's feed error mapping checks that the
// helper names every code control sends; this one checks the words.

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

const FEED_CODES: Array<[string, TranslationKey]> = [
  ['DEPENDENCY_UNAVAILABLE', 'admin.dns.feed.error.dependencyUnavailable'],
  ['HASH_MISMATCH', 'admin.dns.feed.error.hashMismatch'],
  ['PAYLOAD_TOO_LARGE', 'admin.dns.feed.error.payloadTooLarge'],
  ['VALIDATION_FAILED', 'admin.dns.feed.error.validationFailed'],
  ['INTERNAL_ERROR', 'admin.dns.feed.error.internalError'],
];

describe('threat feed words', () => {
  for (const [locale, dict] of LOCALES) {
    const t = (key: TranslationKey) => dict[key];

    it(`TestDNS01_FeedErrorCodesReadAsWords_${locale}`, () => {
      const seen = new Set<string>();
      for (const [code, key] of FEED_CODES) {
        const words = feedErrorWords(code, t);
        expect(words).toBe(dict[key]);
        expect(words).not.toContain(code);
        seen.add(words ?? '');
      }
      // Each code says something different.
      expect(seen.size).toBe(FEED_CODES.length);
    });

    it(`TestDNS01_FeedErrorWithoutWordsGivesNull_${locale}`, () => {
      for (const code of [
        null,
        undefined,
        '',
        'NOT_IMPLEMENTED',
        'toString',
        '__proto__',
      ]) {
        expect(feedErrorWords(code, t)).toBeNull();
      }
    });
  }
});
