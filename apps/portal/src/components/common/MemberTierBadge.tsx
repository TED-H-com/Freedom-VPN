import React from 'react';
import { useI18n } from '../../i18n';
import { memberTierWords } from '../../lib/speedWords';

interface MemberTierBadgeProps {
  /** The member summary's usage.fair_use_tier_index. */
  index: number | null;
  testId: string;
}

/**
 * The fair-use tier control reports for a member this month, in words. A
 * member with no applied tier is not called normal, and a slowed member's
 * badge names the tier.
 */
export function MemberTierBadge({
  index,
  testId,
}: MemberTierBadgeProps): React.ReactElement {
  const { t } = useI18n();
  const words = memberTierWords(index);
  return (
    <span
      className={`badge ${words.adjusted ? 'badge-warning' : 'badge-neutral'}`}
      data-testid={testId}
      data-tier={index === null ? 'none' : String(index)}
    >
      {words.index === undefined
        ? t(words.key)
        : t(words.key, { index: String(words.index) })}
    </span>
  );
}
