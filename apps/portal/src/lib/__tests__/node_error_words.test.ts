import { describe, expect, it } from 'vitest';
import { getUserErrorMessage } from '../../api/errors';
import { en, type Locale, type TranslationKey, zhTW } from '../../i18n';
import { errorsNewestFirst, nodeErrorWords } from '../nodeErrorWords';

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

  it('TestNODE02_RecentErrorsReadNewestFirst', () => {
    const error = (code: string, observed_at: string) => ({
      code,
      stage: 'enforce',
      message: code,
      observed_at,
    });
    const older = error('ISOLATION_POLICY_INVALID', '2026-10-28T14:00:00Z');
    const newest = error('METER_PATH_INVALID', '2026-10-28T14:06:30.5Z');
    const sameTimeFirst = error('DNS_POLICY_INVALID', '2026-10-28T14:06:30Z');
    const sameTimeSecond = error('NODE_NOT_SERVICEABLE', '2026-10-28T14:06:30Z');
    const unreadable = error('INTERNAL_ERROR', 'not a time');
    const listed = [older, unreadable, sameTimeFirst, newest, sameTimeSecond];
    expect(errorsNewestFirst(listed)).toEqual([
      newest,
      sameTimeFirst,
      sameTimeSecond,
      older,
      unreadable,
    ]);
    // The list the page was given stays as it was.
    expect(listed[0]).toBe(older);
    expect(errorsNewestFirst([])).toEqual([]);
  });
});
