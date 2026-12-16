import type { EnrollmentState } from '../api';
import type { TranslationKey } from '../i18n';

// Record makes a contract state added later fail typecheck until it has words.
const ENROLLMENT_STATE_LABELS: Readonly<Record<EnrollmentState, TranslationKey>> = {
  pending: 'admin.enrollment.state.pending',
  consumed: 'admin.enrollment.state.consumed',
  expired: 'admin.enrollment.state.expired',
  revoked: 'admin.enrollment.state.revoked',
};

/** The words for an enrollment state, or null for a state this build does not know. */
export function enrollmentStateLabel(code: string): TranslationKey | null {
  return Object.hasOwn(ENROLLMENT_STATE_LABELS, code)
    ? (ENROLLMENT_STATE_LABELS[code as EnrollmentState] ?? null)
    : null;
}

/**
 * Badge colour for an enrollment state: blue while the token can still be
 * used, green once a node used it, grey once it can no longer be used.
 */
export function enrollmentBadgeClass(code: string): string {
  if (code === 'pending') return 'badge-info';
  if (code === 'consumed') return 'badge-success';
  return 'badge-neutral';
}
