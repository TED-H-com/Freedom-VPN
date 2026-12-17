import type { FairUseStatus } from '../api';
import type { Locale, TranslationKey } from '../i18n';

/**
 * What a member's speed line says, taken from control's fair-use status alone.
 * The operator's tier name comes first. Without one, the words follow the
 * reported state, so an adjusted speed is never called normal.
 */
export type SpeedName = { name: string } | { key: TranslationKey };

export function speedName(fairUse: FairUseStatus, locale: Locale): SpeedName {
  const names = fairUse.tier_name;
  const name = (names?.[locale] ?? names?.['zh-TW'] ?? '').trim();
  if (name) return { name };
  return {
    key:
      fairUse.state === 'adjusted'
        ? 'member.service.fupAdjustedLabel'
        : 'member.service.normalSpeed',
  };
}

/**
 * The note beside an adjusted speed that says who adjusted it. It is left out
 * when the speed line already says the same words.
 */
export function speedReasonKey(
  fairUse: FairUseStatus,
  shown: SpeedName,
): TranslationKey | null {
  if (fairUse.state !== 'adjusted' || fairUse.reason === 'fair_use_tier') return null;
  const key: TranslationKey =
    fairUse.reason === 'admin_override'
      ? 'member.service.fupOverrideLabel'
      : 'member.service.fupAdjustedLabel';
  return 'key' in shown && shown.key === key ? null : key;
}
