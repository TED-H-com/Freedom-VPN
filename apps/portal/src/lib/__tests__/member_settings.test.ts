import { describe, expect, it } from 'vitest';
import { memberSettingsDraftFrom, memberSettingsPatch } from '../memberSettings';

const GROUP_A = '63575bae-2d23-45c0-ae11-ba6bb9ace34a';
const GROUP_B = '73575bae-2d23-45c0-ae11-ba6bb9ace34b';

const SAVED = {
  display_name: 'Member A',
  member_group_ids: [GROUP_A],
  notes: 'Prefers email',
};

describe('src/lib/memberSettings', () => {
  it('TestD057_MemberSettingsUnchangedDraftSendsNothing', () => {
    const draft = memberSettingsDraftFrom(SAVED);
    expect(memberSettingsPatch(draft, SAVED)).toEqual({ patch: {}, problems: [] });
  });

  it('TestD057_MemberSettingsNotesAloneLeaveTheGroupsOut', () => {
    const draft = { ...memberSettingsDraftFrom(SAVED), notes: '  Called on Monday  ' };
    expect(memberSettingsPatch(draft, SAVED)).toEqual({
      patch: { notes: 'Called on Monday' },
      problems: [],
    });
  });

  it('TestD057_MemberSettingsEmptyNotesClearTheNotes', () => {
    const draft = { ...memberSettingsDraftFrom(SAVED), notes: '   ' };
    expect(memberSettingsPatch(draft, SAVED).patch).toEqual({ notes: '' });
  });

  it('TestD057_MemberSettingsNoSavedNotesAndEmptyFieldSendsNothing', () => {
    const saved = { ...SAVED, notes: null };
    const draft = memberSettingsDraftFrom(saved);
    expect(draft.notes).toBe('');
    expect(memberSettingsPatch(draft, saved).patch).toEqual({});
  });

  it('TestD057_MemberSettingsGroupOrderAloneIsNoChange', () => {
    const saved = { ...SAVED, member_group_ids: [GROUP_A, GROUP_B] };
    const draft = { ...memberSettingsDraftFrom(saved), groupIds: [GROUP_B, GROUP_A] };
    expect(memberSettingsPatch(draft, saved).patch).toEqual({});
  });

  it('TestD057_MemberSettingsChangedGroupsAreSentWhole', () => {
    const draft = { ...memberSettingsDraftFrom(SAVED), groupIds: [GROUP_A, GROUP_B] };
    expect(memberSettingsPatch(draft, SAVED).patch).toEqual({
      member_group_ids: [GROUP_A, GROUP_B],
    });
    const none = { ...memberSettingsDraftFrom(SAVED), groupIds: [] };
    expect(memberSettingsPatch(none, SAVED).patch).toEqual({ member_group_ids: [] });
  });

  it('TestD057_MemberSettingsNameIsTrimmedAndCannotBeCleared', () => {
    const renamed = { ...memberSettingsDraftFrom(SAVED), displayName: ' Member B ' };
    expect(memberSettingsPatch(renamed, SAVED).patch).toEqual({
      display_name: 'Member B',
    });

    const cleared = { ...memberSettingsDraftFrom(SAVED), displayName: '  ' };
    expect(memberSettingsPatch(cleared, SAVED)).toEqual({
      patch: {},
      problems: [{ field: '/display_name', reason: 'required' }],
    });
  });

  it('TestD057_MemberSettingsLimitsFollowTheContract', () => {
    const draft = {
      ...memberSettingsDraftFrom(SAVED),
      displayName: 'n'.repeat(101),
      notes: 'x'.repeat(2001),
    };
    expect(memberSettingsPatch(draft, SAVED)).toEqual({
      patch: {},
      problems: [
        { field: '/display_name', reason: 'too_long' },
        { field: '/notes', reason: 'too_long' },
      ],
    });

    // The limits count characters, so a long name in Chinese still fits.
    const wide = {
      ...memberSettingsDraftFrom(SAVED),
      displayName: '會'.repeat(100),
      notes: '備'.repeat(2000),
    };
    expect(memberSettingsPatch(wide, SAVED).problems).toEqual([]);
  });
});
