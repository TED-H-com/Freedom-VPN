import { matchPath } from 'react-router-dom';
import type { TranslationKey } from '../i18n';

// The browser tab names the page a reader is on, so a reader who switches tabs
// or uses a screen reader can tell pages apart. More specific paths come first.
const PAGE_TITLES: ReadonlyArray<readonly [string, TranslationKey]> = [
  ['/admin', 'nav.admin.overview'],
  ['/admin/overview', 'nav.admin.overview'],
  ['/admin/nodes', 'nav.admin.nodes'],
  ['/admin/nodes/new', 'nav.admin.addNode'],
  ['/admin/nodes/:nodeId', 'pageTitle.adminNode'],
  ['/admin/groups', 'nav.admin.groups'],
  ['/admin/enrollments/:enrollmentId', 'admin.enrollment.detail.title'],
  ['/admin/updates', 'nav.admin.updates'],
  ['/admin/members', 'nav.admin.members'],
  ['/admin/members/:memberId', 'pageTitle.adminMember'],
  ['/admin/devices', 'nav.admin.devices'],
  ['/admin/policies/fup', 'nav.admin.fup'],
  ['/admin/policies/dns', 'nav.admin.dns'],
  ['/admin/audit', 'nav.admin.audit'],
  ['/admin/settings', 'nav.admin.settings'],
  ['/member', 'nav.member.service'],
  ['/member/service', 'nav.member.service'],
  ['/member/getting-started', 'nav.member.gettingStarted'],
  ['/member/exits', 'nav.member.exits'],
  ['/member/devices', 'nav.member.devices'],
  ['/member/usage', 'nav.member.usage'],
  ['/member/billing', 'nav.member.billing'],
  ['/member/dns-protection', 'nav.member.dnsProtection'],
  ['/sign-in-problem', 'signInProblem.pageTitle'],
];

export const PRODUCT_NAME = 'Freedom VPN';

/**
 * The dictionary key that names the page at `pathname`: `null` for the start
 * address, which only sends the reader on, and `notFound.title` for an
 * address the portal has no page for.
 */
export function pageTitleKey(pathname: string): TranslationKey | null {
  if (pathname === '/' || pathname === '') {
    return null;
  }
  for (const [pattern, key] of PAGE_TITLES) {
    if (matchPath({ path: pattern, end: true }, pathname)) {
      return key;
    }
  }
  return 'notFound.title';
}

/** The browser tab text: the page's name, then the product's name. */
export function documentTitle(pageName: string | null): string {
  return pageName ? `${pageName} | ${PRODUCT_NAME}` : PRODUCT_NAME;
}
