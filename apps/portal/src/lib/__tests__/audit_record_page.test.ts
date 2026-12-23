import { describe, expect, it } from 'vitest';
import { en, zhTW } from '../../i18n';
import { AUDIT_RESOURCE_TYPES, auditActorPage, auditRecordPage } from '../auditWords';

// An audit row opens the page of the record it names when the portal has one:
// a node, an enrollment, a member or an update batch. A row that a node
// recorded about something else also opens the acting node's page. Records
// with no page of their own, and IDs that are not whole, open nothing.

const ID = '93bc18d9-26c2-4ec4-bf5b-0c70df89b0cb';
const WITH_PAGE = new Set(['node', 'enrollment', 'member', 'update_batch']);

describe('audit record pages', () => {
  it('TestSEC01_ANodeEnrollmentMemberAndUpdateBatchOpenTheirOwnPage', () => {
    expect(auditRecordPage('node', ID)).toEqual({
      path: `/admin/nodes/${ID}`,
      label: 'admin.updates.openNodePage',
    });
    expect(auditRecordPage('enrollment', ID)).toEqual({
      path: `/admin/enrollments/${ID}`,
      label: 'admin.audit.openEnrollmentPage',
    });
    expect(auditRecordPage('member', ID)).toEqual({
      path: `/admin/members/${ID}`,
      label: 'admin.audit.openMemberPage',
    });
    expect(auditRecordPage('update_batch', ID)).toEqual({
      path: `/admin/updates?batch_id=${ID}`,
      label: 'admin.nodeDetail.openBatch',
    });
  });

  it('TestSEC01_ARecordWithNoPageOfItsOwnOpensNothing', () => {
    const without = AUDIT_RESOURCE_TYPES.map(([type]) => type).filter(
      (type) => !WITH_PAGE.has(type),
    );
    expect(without.length).toBe(AUDIT_RESOURCE_TYPES.length - WITH_PAGE.size);
    for (const type of without) {
      expect(auditRecordPage(type, ID)).toBeNull();
    }
    expect(auditRecordPage('something_new', ID)).toBeNull();
  });

  it('TestSEC01_AnIdThatIsNotWholeOpensNothing', () => {
    for (const type of WITH_PAGE) {
      expect(auditRecordPage(type, null)).toBeNull();
      expect(auditRecordPage(type, '')).toBeNull();
      expect(auditRecordPage(type, ID.slice(0, 18))).toBeNull();
      expect(auditRecordPage(type, `${ID}/../../members`)).toBeNull();
      expect(auditRecordPage(type, `../${ID}`)).toBeNull();
    }
  });

  it('TestSEC01_OnlyANodeActorOpensItsPage', () => {
    expect(auditActorPage({ type: 'node', id: ID })).toEqual({
      path: `/admin/nodes/${ID}`,
      label: 'admin.audit.openActingNodePage',
    });
    expect(auditActorPage({ type: 'node', id: null })).toBeNull();
    expect(auditActorPage({ type: 'node', id: 'not-an-id' })).toBeNull();
    for (const type of ['admin', 'member', 'system'] as const) {
      expect(auditActorPage({ type, id: ID })).toBeNull();
    }
  });

  it('TestSEC01_RecordLinkWordsAreInBothLanguages', () => {
    for (const key of [
      'admin.audit.openEnrollmentPage',
      'admin.audit.openMemberPage',
      'admin.audit.openActingNodePage',
    ] as const) {
      expect(en[key].length).toBeGreaterThan(0);
      expect(zhTW[key].length).toBeGreaterThan(0);
      expect(zhTW[key]).not.toBe(en[key]);
    }
  });
});
