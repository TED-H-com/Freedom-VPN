import type { NodeSummary } from '../api';

type NodeItem = NodeSummary;

/** The steps that give members their first exit (§18.2), in order. */
export const FIRST_EXIT_STEPS = ['enroll', 'join', 'publish'] as const;
export type FirstExitStep = (typeof FIRST_EXIT_STEPS)[number];

// A revoked or retired node will not serve again, so it neither counts as a
// node on its way to serving nor as one the operator means to serve.
function isLive(node: NodeItem): boolean {
  return node.lifecycle_state !== 'revoked' && node.lifecycle_state !== 'retired';
}

/**
 * The overview's guide to the first exit: shown while no live node is
 * published, so members have no exit to choose, and empty (null) once one is.
 * Each step is done when some live node has got that far:
 * - enroll: a node exists (an enrollment creates its node record);
 * - join: a node has enrolled and finished its local setup;
 * - publish: never done while the guide shows, since a published node ends it.
 *
 * A node list cut short could hide a published node on a later page, so the
 * guide stays away rather than say no exit is published.
 */
export function firstExitSteps(
  nodes: readonly NodeItem[],
  cutShort: boolean,
): Readonly<Record<FirstExitStep, boolean>> | null {
  if (cutShort) {
    return null;
  }
  const live = nodes.filter(isLive);
  if (live.some((n) => n.publication_intent === 'published')) {
    return null;
  }
  return {
    enroll: live.length > 0,
    join: live.some(
      (n) => n.lifecycle_state === 'registered' && n.provisioning_state === 'ready',
    ),
    publish: false,
  };
}

export type ExitCountTone = 'serving' | 'none_serving' | 'none_published';

/**
 * How the overview colours its count of exits that serve. Green only when an
 * exit serves; red when a node is meant to serve and none does; muted when no
 * live node is published yet, so a fresh install's 0 of 0 is not shown as
 * healthy and not shown as a fault either.
 */
export function exitCountTone(
  nodes: readonly NodeItem[],
  servingCount: number,
): ExitCountTone {
  if (servingCount > 0) {
    return 'serving';
  }
  return nodes.some((n) => isLive(n) && n.publication_intent === 'published')
    ? 'none_serving'
    : 'none_published';
}

export const EXIT_COUNT_COLOUR: Readonly<Record<ExitCountTone, string>> = {
  serving: 'var(--color-success)',
  none_serving: 'var(--color-danger)',
  none_published: 'var(--color-text-muted)',
};
