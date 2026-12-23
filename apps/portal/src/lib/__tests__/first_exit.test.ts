import { describe, expect, it } from 'vitest';
import type { NodeSummary } from '../../api';
import { EXIT_COUNT_COLOUR, exitCountTone, firstExitSteps } from '../firstExit';

// §18.1, §18.2: the overview shows exit availability without a single green
// dot for "all fine", and a fresh install's administrator needs the steps that
// give members their first exit: add an enrollment, let the node join and set
// itself up, then name, group and publish it.

function node(
  lifecycle: NodeSummary['lifecycle_state'],
  provisioning: NodeSummary['provisioning_state'],
  publication: NodeSummary['publication_intent'],
): NodeSummary {
  return {
    lifecycle_state: lifecycle,
    provisioning_state: provisioning,
    publication_intent: publication,
  } as unknown as NodeSummary;
}

describe('the overview guide to the first exit (§18.2)', () => {
  it('Test18_2_AFreshInstallHasEveryStepToDo', () => {
    expect(firstExitSteps([], false)).toEqual({
      enroll: false,
      join: false,
      publish: false,
    });
  });

  it('Test18_2_AnEnrollingNodeHasDoneTheFirstStepOnly', () => {
    expect(firstExitSteps([node('enrolling', 'pending', 'unpublished')], false)).toEqual({
      enroll: true,
      join: false,
      publish: false,
    });
    expect(
      firstExitSteps([node('registered', 'applying', 'unpublished')], false),
    ).toEqual({ enroll: true, join: false, publish: false });
  });

  it('Test18_2_ANodeSetUpButNotPublishedLeavesPublishing', () => {
    expect(
      firstExitSteps(
        [
          node('enrolling', 'pending', 'unpublished'),
          node('registered', 'ready', 'unpublished'),
        ],
        false,
      ),
    ).toEqual({ enroll: true, join: true, publish: false });
  });

  it('Test18_2_APublishedLiveNodeEndsTheGuide', () => {
    expect(
      firstExitSteps(
        [
          node('enrolling', 'pending', 'unpublished'),
          node('registered', 'ready', 'published'),
        ],
        false,
      ),
    ).toBeNull();
    // Published but not yet serving still ends it: the node page and the node
    // list say why a published node does not serve.
    expect(firstExitSteps([node('registered', 'failed', 'published')], false)).toBeNull();
  });

  it('Test18_2_RevokedAndRetiredNodesNeitherCountNorEndTheGuide', () => {
    expect(
      firstExitSteps(
        [node('revoked', 'ready', 'published'), node('retired', 'ready', 'published')],
        false,
      ),
    ).toEqual({ enroll: false, join: false, publish: false });
  });

  it('Test18_2_ADisabledOrUnpublishedFleetShowsTheGuideWithItsDoneSteps', () => {
    expect(
      firstExitSteps(
        [
          node('registered', 'ready', 'disabled'),
          node('registered', 'ready', 'unpublished'),
        ],
        false,
      ),
    ).toEqual({ enroll: true, join: true, publish: false });
  });

  it('Test18_2_ANodeListCutShortShowsNoGuide', () => {
    expect(firstExitSteps([], true)).toBeNull();
    expect(
      firstExitSteps([node('enrolling', 'pending', 'unpublished')], true),
    ).toBeNull();
  });
});

describe('the overview exit count colour (§18.1)', () => {
  it('Test18_1_TheExitCountIsGreenOnlyWhenAnExitServes', () => {
    expect(exitCountTone([node('registered', 'ready', 'published')], 1)).toBe('serving');
    expect(EXIT_COUNT_COLOUR.serving).toBe('var(--color-success)');
  });

  it('Test18_1_NoExitServingWhileOneIsPublishedIsRed', () => {
    expect(exitCountTone([node('registered', 'failed', 'published')], 0)).toBe(
      'none_serving',
    );
    expect(EXIT_COUNT_COLOUR.none_serving).toBe('var(--color-danger)');
  });

  it('Test18_1_NoExitPublishedIsMutedNotGreenOrRed', () => {
    expect(exitCountTone([], 0)).toBe('none_published');
    expect(exitCountTone([node('enrolling', 'pending', 'unpublished')], 0)).toBe(
      'none_published',
    );
    // A revoked node still marked published does not make an empty fleet red.
    expect(exitCountTone([node('revoked', 'ready', 'published')], 0)).toBe(
      'none_published',
    );
    expect(EXIT_COUNT_COLOUR.none_published).toBe('var(--color-text-muted)');
  });
});
