import type { NodeDetail, NodePatchRequest } from '../api';
import type { FieldErrorLike } from './fieldErrors';

// Limits from the node patch and node capacity in the contract.
const NAME_MAX = 100;
const REGION_MAX = 64;
const NOTES_MAX = 2000;
const BPS_MAX = 9007199254740991;
const WHOLE_NUMBER = /^\d+$/;

type SavedNode = Pick<
  NodeDetail,
  'name' | 'region' | 'member_group_ids' | 'capacity' | 'notes'
>;

/** What the node settings form shows and the operator edits. */
export interface NodeSettingsDraft {
  name: string;
  region: string;
  groupIds: readonly string[];
  upBps: string;
  downBps: string;
  clearCapacity: boolean;
  notes: string;
}

/**
 * The form starts from what control reports for the node. A node with no
 * capacity starts with empty capacity fields, never an assumed speed.
 */
export function nodeSettingsDraftFrom(node: SavedNode): NodeSettingsDraft {
  return {
    name: node.name ?? '',
    region: node.region ?? '',
    groupIds: [...node.member_group_ids],
    upBps: node.capacity ? String(node.capacity.up_bps) : '',
    downBps: node.capacity ? String(node.capacity.down_bps) : '',
    clearCapacity: false,
    notes: node.notes ?? '',
  };
}

function sameGroups(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) {
    return false;
  }
  const saved = new Set(b);
  return a.every((id) => saved.has(id));
}

// A text field the node cannot be left without once it has a value.
function textChange(
  value: string,
  saved: string | null | undefined,
  field: string,
  max: number,
  problems: FieldErrorLike[],
): string | undefined {
  const next = value.trim();
  const before = (saved ?? '').trim();
  if (next === '') {
    if (before !== '') {
      problems.push({ field, reason: 'required' });
    }
    return undefined;
  }
  if ([...next].length > max) {
    problems.push({ field, reason: 'too_long' });
    return undefined;
  }
  return next === before ? undefined : next;
}

function parseBps(
  value: string,
  field: string,
  problems: FieldErrorLike[],
): number | undefined {
  const text = value.trim();
  if (text === '') {
    problems.push({ field, reason: 'required' });
    return undefined;
  }
  if (!WHOLE_NUMBER.test(text)) {
    problems.push({ field, reason: 'format' });
    return undefined;
  }
  const bps = Number(text);
  if (bps > BPS_MAX) {
    problems.push({ field, reason: 'out_of_range' });
    return undefined;
  }
  return bps;
}

/**
 * Builds the patch for what the operator changed, and nothing else. Control
 * recomputes the node's policy whenever the groups or the capacity are sent,
 * so a change to the name or the notes alone must not send them. A node with
 * no capacity keeps none until the operator enters both speeds; the
 * per-member caps control reports are kept as they are.
 */
export function nodeSettingsPatch(
  draft: NodeSettingsDraft,
  node: SavedNode,
): { patch: NodePatchRequest; problems: FieldErrorLike[] } {
  const problems: FieldErrorLike[] = [];
  const patch: NodePatchRequest = {};

  const name = textChange(draft.name, node.name, '/name', NAME_MAX, problems);
  if (name !== undefined) {
    patch.name = name;
  }
  const region = textChange(draft.region, node.region, '/region', REGION_MAX, problems);
  if (region !== undefined) {
    patch.region = region;
  }

  if (!sameGroups(draft.groupIds, node.member_group_ids)) {
    patch.member_group_ids = [...draft.groupIds];
  }

  const saved = node.capacity ?? null;
  if (draft.clearCapacity) {
    if (saved !== null) {
      patch.clear_capacity = true;
    }
  } else if (saved !== null || draft.upBps.trim() !== '' || draft.downBps.trim() !== '') {
    const up = parseBps(draft.upBps, '/capacity/up_bps', problems);
    const down = parseBps(draft.downBps, '/capacity/down_bps', problems);
    if (
      up !== undefined &&
      down !== undefined &&
      (saved === null || up !== saved.up_bps || down !== saved.down_bps)
    ) {
      patch.capacity = {
        up_bps: up,
        down_bps: down,
        member_up_bps_cap: saved?.member_up_bps_cap ?? null,
        member_down_bps_cap: saved?.member_down_bps_cap ?? null,
      };
    }
  }

  const notes = draft.notes.trim();
  if ([...notes].length > NOTES_MAX) {
    problems.push({ field: '/notes', reason: 'too_long' });
  } else if (notes !== (node.notes ?? '').trim()) {
    patch.notes = notes;
  }

  return { patch, problems };
}

/** What the node list's name, region and groups dialog edits. */
export interface NodeNameDraft {
  name: string;
  region: string;
  groupIds: readonly string[];
}

/**
 * Builds the patch for the node list's name, region and groups dialog. It
 * sends only what changed and never the capacity. A new name or region alone
 * is stored at once; a change of groups also makes control recompute the
 * node's policy. A name or region the node has cannot be cleared, as on the
 * node page; the groups may be left empty, as there.
 */
export function nodeNamePatch(
  draft: NodeNameDraft,
  node: Pick<NodeDetail, 'name' | 'region' | 'member_group_ids'>,
): { patch: NodePatchRequest; problems: FieldErrorLike[] } {
  const problems: FieldErrorLike[] = [];
  const patch: NodePatchRequest = {};
  const name = textChange(draft.name, node.name, '/name', NAME_MAX, problems);
  if (name !== undefined) {
    patch.name = name;
  }
  const region = textChange(draft.region, node.region, '/region', REGION_MAX, problems);
  if (region !== undefined) {
    patch.region = region;
  }
  if (!sameGroups(draft.groupIds, node.member_group_ids)) {
    patch.member_group_ids = [...draft.groupIds];
  }
  return { patch, problems };
}
