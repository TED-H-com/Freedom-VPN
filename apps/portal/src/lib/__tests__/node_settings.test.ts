import { describe, expect, it } from 'vitest';
import { nodeNamePatch, nodeSettingsDraftFrom, nodeSettingsPatch } from '../nodeSettings';

const GROUP_A = '63575bae-2d23-45c0-ae11-ba6bb9ace34a';
const GROUP_B = '73575bae-2d23-45c0-ae11-ba6bb9ace34b';

const CAPACITY = {
  up_bps: 500000000,
  down_bps: 800000000,
  member_up_bps_cap: 20000000,
  member_down_bps_cap: null,
};

const SAVED = {
  name: 'Exit A',
  region: 'TW',
  member_group_ids: [GROUP_A],
  capacity: CAPACITY,
  notes: 'Rack 3',
};

const NO_CAPACITY = { ...SAVED, capacity: null };

describe('src/lib/nodeSettings', () => {
  it('TestNODE03_NodeSettingsUnchangedDraftSendsNothing', () => {
    expect(nodeSettingsPatch(nodeSettingsDraftFrom(SAVED), SAVED)).toEqual({
      patch: {},
      problems: [],
    });
    expect(nodeSettingsPatch(nodeSettingsDraftFrom(NO_CAPACITY), NO_CAPACITY)).toEqual({
      patch: {},
      problems: [],
    });
  });

  it('TestFUP04_NodeWithoutCapacityStartsEmptyAndKeepsNone', () => {
    const draft = nodeSettingsDraftFrom(NO_CAPACITY);
    expect(draft.upBps).toBe('');
    expect(draft.downBps).toBe('');

    const renamed = { ...draft, name: 'Exit B' };
    expect(nodeSettingsPatch(renamed, NO_CAPACITY)).toEqual({
      patch: { name: 'Exit B' },
      problems: [],
    });
  });

  it('TestNODE03_NameOrNotesAloneLeaveGroupsAndCapacityOut', () => {
    const draft = {
      ...nodeSettingsDraftFrom(SAVED),
      name: '  Exit B ',
      notes: ' Moved to rack 4 ',
    };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: { name: 'Exit B', notes: 'Moved to rack 4' },
      problems: [],
    });
  });

  it('TestNODE03_EmptyNotesClearTheNotes', () => {
    const draft = { ...nodeSettingsDraftFrom(SAVED), notes: '   ' };
    expect(nodeSettingsPatch(draft, SAVED).patch).toEqual({ notes: '' });
  });

  it('TestNODE03_NameAndRegionCannotBeCleared', () => {
    const draft = { ...nodeSettingsDraftFrom(SAVED), name: ' ', region: '' };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: {},
      problems: [
        { field: '/name', reason: 'required' },
        { field: '/region', reason: 'required' },
      ],
    });

    const unnamed = { ...SAVED, name: null, region: null };
    expect(nodeSettingsPatch(nodeSettingsDraftFrom(unnamed), unnamed).patch).toEqual({});
  });

  it('TestNODE03_GroupOrderAloneIsNoChange', () => {
    const saved = { ...SAVED, member_group_ids: [GROUP_A, GROUP_B] };
    const draft = { ...nodeSettingsDraftFrom(saved), groupIds: [GROUP_B, GROUP_A] };
    expect(nodeSettingsPatch(draft, saved).patch).toEqual({});
  });

  it('TestNODE03_ChangedGroupsAreSentWhole', () => {
    const draft = { ...nodeSettingsDraftFrom(SAVED), groupIds: [GROUP_A, GROUP_B] };
    expect(nodeSettingsPatch(draft, SAVED).patch).toEqual({
      member_group_ids: [GROUP_A, GROUP_B],
    });
    const none = { ...nodeSettingsDraftFrom(SAVED), groupIds: [] };
    expect(nodeSettingsPatch(none, SAVED).patch).toEqual({ member_group_ids: [] });
  });

  it('TestFUP04_ChangedCapacityKeepsTheMemberCaps', () => {
    const draft = { ...nodeSettingsDraftFrom(SAVED), downBps: ' 1000000000 ' };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: {
        capacity: {
          up_bps: 500000000,
          down_bps: 1000000000,
          member_up_bps_cap: 20000000,
          member_down_bps_cap: null,
        },
      },
      problems: [],
    });
  });

  it('TestFUP04_FirstCapacityNeedsBothSpeeds', () => {
    const upOnly = { ...nodeSettingsDraftFrom(NO_CAPACITY), upBps: '300000000' };
    expect(nodeSettingsPatch(upOnly, NO_CAPACITY)).toEqual({
      patch: {},
      problems: [{ field: '/capacity/down_bps', reason: 'required' }],
    });

    const both = { ...upOnly, downBps: '600000000' };
    expect(nodeSettingsPatch(both, NO_CAPACITY).patch).toEqual({
      capacity: {
        up_bps: 300000000,
        down_bps: 600000000,
        member_up_bps_cap: null,
        member_down_bps_cap: null,
      },
    });
  });

  it('TestFUP04_CapacityMustBeAWholeNumberInRange', () => {
    const draft = {
      ...nodeSettingsDraftFrom(SAVED),
      upBps: '1.5e9',
      downBps: '9007199254740992',
    };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: {},
      problems: [
        { field: '/capacity/up_bps', reason: 'format' },
        { field: '/capacity/down_bps', reason: 'out_of_range' },
      ],
    });

    const blank = { ...nodeSettingsDraftFrom(SAVED), upBps: '', downBps: '' };
    expect(nodeSettingsPatch(blank, SAVED).problems).toEqual([
      { field: '/capacity/up_bps', reason: 'required' },
      { field: '/capacity/down_bps', reason: 'required' },
    ]);
  });

  it('TestFUP04_ClearingCapacitySendsOnlyTheClear', () => {
    const draft = { ...nodeSettingsDraftFrom(SAVED), clearCapacity: true, upBps: 'x' };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: { clear_capacity: true },
      problems: [],
    });

    const nothingToClear = { ...nodeSettingsDraftFrom(NO_CAPACITY), clearCapacity: true };
    expect(nodeSettingsPatch(nothingToClear, NO_CAPACITY).patch).toEqual({});
  });

  it('TestNODE03_LimitsFollowTheContract', () => {
    const draft = {
      ...nodeSettingsDraftFrom(SAVED),
      name: 'n'.repeat(101),
      region: 'r'.repeat(65),
      notes: 'x'.repeat(2001),
    };
    expect(nodeSettingsPatch(draft, SAVED)).toEqual({
      patch: {},
      problems: [
        { field: '/name', reason: 'too_long' },
        { field: '/region', reason: 'too_long' },
        { field: '/notes', reason: 'too_long' },
      ],
    });
  });

  it('TestNODE01_NameDialogSendsOnlyANewNameOrRegion', () => {
    const groups = [GROUP_A];
    expect(
      nodeNamePatch({ name: 'Exit A', region: 'TW', groupIds: groups }, SAVED),
    ).toEqual({ patch: {}, problems: [] });
    expect(
      nodeNamePatch({ name: '  Exit B ', region: 'TW', groupIds: groups }, SAVED),
    ).toEqual({ patch: { name: 'Exit B' }, problems: [] });
    expect(
      nodeNamePatch({ name: 'Exit A', region: 'JP', groupIds: groups }, SAVED),
    ).toEqual({ patch: { region: 'JP' }, problems: [] });
  });

  it('TestNODE01_NameDialogNamesAnUnnamedNode', () => {
    const unnamed = { name: null, region: null, member_group_ids: [] };
    expect(nodeNamePatch({ name: '', region: '', groupIds: [] }, unnamed)).toEqual({
      patch: {},
      problems: [],
    });
    expect(
      nodeNamePatch(
        { name: 'Osaka 1', region: 'jp-osaka', groupIds: [GROUP_A] },
        unnamed,
      ),
    ).toEqual({
      patch: { name: 'Osaka 1', region: 'jp-osaka', member_group_ids: [GROUP_A] },
      problems: [],
    });
  });

  it('TestNODE01_NameDialogSendsTheGroupsOnlyWhenTheyChange', () => {
    const two = { ...SAVED, member_group_ids: [GROUP_A, 'group-b'] };
    // The same groups in another order are no change.
    expect(
      nodeNamePatch(
        { name: 'Exit A', region: 'TW', groupIds: ['group-b', GROUP_A] },
        two,
      ),
    ).toEqual({ patch: {}, problems: [] });
    expect(
      nodeNamePatch({ name: 'Exit A', region: 'TW', groupIds: [GROUP_A] }, two),
    ).toEqual({ patch: { member_group_ids: [GROUP_A] }, problems: [] });
    // Unticking every group is sent as an empty list, never left out.
    expect(nodeNamePatch({ name: 'Exit A', region: 'TW', groupIds: [] }, SAVED)).toEqual({
      patch: { member_group_ids: [] },
      problems: [],
    });
  });

  it('TestNODE01_NameDialogCannotClearOrOverfillANameOrRegion', () => {
    const groups = [GROUP_A];
    expect(nodeNamePatch({ name: ' ', region: '', groupIds: groups }, SAVED)).toEqual({
      patch: {},
      problems: [
        { field: '/name', reason: 'required' },
        { field: '/region', reason: 'required' },
      ],
    });
    expect(
      nodeNamePatch(
        { name: 'n'.repeat(101), region: 'r'.repeat(65), groupIds: groups },
        SAVED,
      ),
    ).toEqual({
      patch: {},
      problems: [
        { field: '/name', reason: 'too_long' },
        { field: '/region', reason: 'too_long' },
      ],
    });
    expect(
      nodeNamePatch(
        { name: 'n'.repeat(100), region: 'r'.repeat(64), groupIds: groups },
        SAVED,
      ).problems,
    ).toEqual([]);
  });
});
