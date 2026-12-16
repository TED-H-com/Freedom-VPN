import { describe, expect, it } from 'vitest';
import { getUserErrorMessage } from '../../api/errors';
import { en, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { nodeErrorWords } from '../nodeErrorWords';

// A node's error code reads as words in the operator's language. Unknown
// codes give no words, so the page shows only what the node sent.

const LOCALES: Array<[Locale, typeof en]> = [
  ['en', en],
  ['zh-TW', zhTW],
];

function translator(dict: typeof en) {
  return (key: TranslationKey) => dict[key];
}

describe('node error words', () => {
  for (const [locale, dict] of LOCALES) {
    it(`TestNODE02_NodeErrorCodesReadAsWords_${locale}`, () => {
      const t = translator(dict);
      expect(nodeErrorWords('NODE_NOT_SERVICEABLE', locale, t)).toBe(
        getUserErrorMessage('NODE_NOT_SERVICEABLE', locale),
      );
      expect(nodeErrorWords('METER_PATH_INVALID', locale, t)).toBe(
        getUserErrorMessage('METER_PATH_INVALID', locale),
      );
      expect(nodeErrorWords('AWAITING_MEMBER_GRANTS', locale, t)).toBe(
        dict['admin.nodeDetail.provisionalLease.waitingCopy'],
      );
      expect(nodeErrorWords('LEASE_EXPIRED', locale, t)).toBe(
        dict['admin.nodeDetail.leaseExpired.failureCopy'],
      );
    });

    it(`TestNODE02_UnknownOrMissingCodesGiveNoWords_${locale}`, () => {
      const t = translator(dict);
      expect(nodeErrorWords('SOMETHING_NEW', locale, t)).toBeNull();
      expect(nodeErrorWords('', locale, t)).toBeNull();
      expect(nodeErrorWords(null, locale, t)).toBeNull();
      expect(nodeErrorWords(undefined, locale, t)).toBeNull();
      expect(nodeErrorWords('toString', locale, t)).toBeNull();
    });
  }
});
