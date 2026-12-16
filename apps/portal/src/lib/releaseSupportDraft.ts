import type { ReleaseSupportPayload } from '../api';
import type { FieldErrorLike } from './fieldErrors';

/**
 * Where one release stands in the fleet's release support policy: approved
 * for updates (and so allowed to keep running), only allowed to keep running,
 * revoked, or not named at all.
 */
export type ReleaseSupportChoice = 'approved' | 'serving' | 'revoked' | 'unlisted';

export const RELEASE_SUPPORT_CHOICES: readonly ReleaseSupportChoice[] = [
  'approved',
  'serving',
  'revoked',
  'unlisted',
];

/** Each release's choice, by release ID. */
export type ReleaseSupportChoices = Readonly<Record<string, ReleaseSupportChoice>>;

/** Every release the policy names, in the order it names them, once each. */
export function releaseIdsIn(payload: ReleaseSupportPayload | undefined): string[] {
  if (!payload) {
    return [];
  }
  return [
    ...new Set([
      ...payload.minimum_serving_version.serving_release_ids,
      ...payload.approved_release_ids,
      ...payload.revoked_release_ids,
    ]),
  ];
}

/**
 * The form's starting choices: each release the policy names where the policy
 * puts it, and every other listed release unlisted.
 */
export function releaseSupportChoicesFrom(
  payload: ReleaseSupportPayload | undefined,
  releaseIds: readonly string[],
): Record<string, ReleaseSupportChoice> {
  const approved = new Set(payload?.approved_release_ids ?? []);
  const serving = new Set(payload?.minimum_serving_version.serving_release_ids ?? []);
  const revoked = new Set(payload?.revoked_release_ids ?? []);
  const choices: Record<string, ReleaseSupportChoice> = {};
  for (const id of [...releaseIdsIn(payload), ...releaseIds]) {
    choices[id] = approved.has(id)
      ? 'approved'
      : serving.has(id)
        ? 'serving'
        : revoked.has(id)
          ? 'revoked'
          : 'unlisted';
  }
  return choices;
}

/**
 * The payload for the operator's choices. A release that stays where it was
 * keeps its place in the current payload's lists, so unchanged choices send
 * the same lists; a release that moves joins the end of its new list.
 */
export function releaseSupportPayloadFrom(
  choices: ReleaseSupportChoices,
  current: ReleaseSupportPayload | undefined,
): ReleaseSupportPayload {
  const pick = (
    wanted: readonly ReleaseSupportChoice[],
    before: readonly string[] | undefined,
  ): string[] => {
    const isWanted = (id: string): boolean => {
      const choice = choices[id];
      return choice !== undefined && wanted.includes(choice);
    };
    const ids = [...new Set(before ?? [])].filter(isWanted);
    for (const id of Object.keys(choices)) {
      if (isWanted(id) && !ids.includes(id)) {
        ids.push(id);
      }
    }
    return ids;
  };
  return {
    approved_release_ids: pick(['approved'], current?.approved_release_ids),
    revoked_release_ids: pick(['revoked'], current?.revoked_release_ids),
    minimum_serving_version: {
      serving_release_ids: pick(
        ['approved', 'serving'],
        current?.minimum_serving_version.serving_release_ids,
      ),
    },
  };
}

/** What control would refuse before the form sends it: a fleet with no release to run. */
export function releaseSupportProblems(choices: ReleaseSupportChoices): FieldErrorLike[] {
  const anyServing = Object.values(choices).some(
    (c) => c === 'approved' || c === 'serving',
  );
  return anyServing
    ? []
    : [
        {
          field: '/payload/minimum_serving_version/serving_release_ids',
          reason: 'release_serving_empty',
        },
      ];
}
