import type { FieldErrorLike } from './fieldErrors';

// Limits from FairUseOverride in the contract.
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const WHOLE_NUMBER = /^(0|[1-9][0-9]*)$/;
const MAX_RATE_BPS = 9007199254740991n;
const UTC_TIME =
  /^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?Z$/;

/** What the operator typed for a new per-member fair-use override. */
export interface FupOverrideDraft {
  memberId: string;
  downBps: string;
  upBps: string;
  validUntil: string;
}

function rateProblem(field: string, value: string): FieldErrorLike | null {
  const v = value.trim();
  if (v === '') {
    return { field, reason: 'required' };
  }
  if (!WHOLE_NUMBER.test(v) || BigInt(v) > MAX_RATE_BPS) {
    return { field, reason: 'invalid' };
  }
  return null;
}

/**
 * Names each field of a new override that is missing or malformed. The
 * speeds are the operator's choice for this member, so an empty speed is
 * refused rather than replaced with a guess.
 */
export function fupOverrideProblems(draft: FupOverrideDraft): FieldErrorLike[] {
  const problems: FieldErrorLike[] = [];
  const memberId = draft.memberId.trim();
  if (memberId === '') {
    problems.push({ field: '/member_id', reason: 'required' });
  } else if (!UUID.test(memberId)) {
    problems.push({ field: '/member_id', reason: 'format' });
  }
  for (const p of [
    rateProblem('/down_bps', draft.downBps),
    rateProblem('/up_bps', draft.upBps),
  ]) {
    if (p) {
      problems.push(p);
    }
  }
  const validUntil = draft.validUntil.trim();
  if (validUntil === '') {
    problems.push({ field: '/valid_until', reason: 'required' });
  } else if (!UTC_TIME.test(validUntil)) {
    problems.push({ field: '/valid_until', reason: 'format' });
  }
  return problems;
}
