import React from 'react';
import type { UsageQualityFlags } from '../../api';
import { useI18n } from '../../i18n';
import { usageQualityLabels } from '../../lib/memberWords';

/**
 * What is known to be missing, estimated or still being checked in a month's
 * usage total, one badge each, in the words members see. Nothing is shown
 * when the total is complete, unless `showComplete` asks for a badge saying so.
 */
export function UsageQualityBadges({
  quality,
  testId,
  showComplete = false,
}: {
  quality: UsageQualityFlags;
  testId: string;
  showComplete?: boolean;
}): React.ReactElement | null {
  const { t } = useI18n();
  const labels = usageQualityLabels(quality);
  if (labels.length === 0 && !showComplete) return null;
  return (
    <span
      data-testid={testId}
      data-quality={labels.length === 0 ? 'complete' : 'noted'}
      style={{ display: 'inline-flex', flexWrap: 'wrap', gap: '0.25rem' }}
    >
      {labels.length === 0 ? (
        <span className="badge badge-success">{t('member.usage.quality.ok')}</span>
      ) : (
        labels.map((label) => (
          <span key={label} className="badge badge-warning">
            {t(label)}
          </span>
        ))
      )}
    </span>
  );
}
