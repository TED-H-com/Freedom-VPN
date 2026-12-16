import type { MemberDetail, MemberPatchRequest } from '../api';
import type { FieldErrorLike } from './fieldErrors';

// Limits from the member patch in the contract.
const DISPLAY_NAME_MAX = 100;
const NOTES_MAX = 2000;

/** What the member settings form shows and the operator edits. */
export interface MemberSettingsDraft {
  displayName: string;
  groupIds: readonly string[];
  notes: string;
}

/** The form starts from what control reports for the member. */
export function memberSettingsDraftFrom(
  member: Pick<MemberDetail, 'display_name' | 'member_group_ids' | 'notes'>,
): MemberSettingsDraft {
  return {
    displayName: member.display_name ?? '',
    groupIds: [...member.member_group_ids],
    notes: member.notes ?? '',
  };
}

function sameGroups(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) {
    return false;
  }
  const saved = new Set(b);
  return a.every((id) => saved.has(id));
}

/**
 * Builds the patch for what the operator changed, and nothing else. A
 * change to the groups recomputes the member's entitlement on the server,
 * so a change to the notes alone must not send the groups. An empty notes
 * field clears the notes; the name cannot be cleared.
 */
export function memberSettingsPatch(
  draft: MemberSettingsDraft,
  member: Pick<MemberDetail, 'display_name' | 'member_group_ids' | 'notes'>,
): { patch: MemberPatchRequest; problems: FieldErrorLike[] } {
  const problems: FieldErrorLike[] = [];
  const patch: MemberPatchRequest = {};

  // Saved values are compared trimmed, so untouched spacing sends nothing.
  const name = draft.displayName.trim();
  const savedName = (member.display_name ?? '').trim();
  if (name === '' && savedName !== '') {
    problems.push({ field: '/display_name', reason: 'required' });
  } else if ([...name].length > DISPLAY_NAME_MAX) {
    problems.push({ field: '/display_name', reason: 'too_long' });
  } else if (name !== '' && name !== savedName) {
    patch.display_name = name;
  }

  const notes = draft.notes.trim();
  if ([...notes].length > NOTES_MAX) {
    problems.push({ field: '/notes', reason: 'too_long' });
  } else if (notes !== (member.notes ?? '').trim()) {
    patch.notes = notes;
  }

  if (!sameGroups(draft.groupIds, member.member_group_ids)) {
    patch.member_group_ids = [...draft.groupIds];
  }

  return { patch, problems };
}
