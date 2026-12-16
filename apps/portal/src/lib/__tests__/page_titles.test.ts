import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { documentTitle, pageTitleKey } from '../pageTitles';

const APP = resolve(dirname(fileURLToPath(import.meta.url)), '../../App.tsx');

// Every address the portal routes has a page name for the browser tab.
const ROUTED = [
  '/admin',
  '/admin/overview',
  '/admin/nodes',
  '/admin/nodes/new',
  '/admin/nodes/0b5f1c6e-6a4e-4c39-9c51-0f6f1e1b2a3c',
  '/admin/groups',
  '/admin/enrollments/7d1c2b3a-4e5f-4a6b-8c7d-9e0f1a2b3c4d',
  '/admin/updates',
  '/admin/members',
  '/admin/members/5a4b3c2d-1e0f-4a9b-8c7d-6e5f4a3b2c1d',
  '/admin/devices',
  '/admin/policies/fup',
  '/admin/policies/dns',
  '/admin/audit',
  '/admin/settings',
  '/member',
  '/member/service',
  '/member/getting-started',
  '/member/exits',
  '/member/devices',
  '/member/usage',
  '/member/billing',
  '/member/dns-protection',
];

describe('Page names (§18.1, §18.4)', () => {
  it('Test18_EveryRoutedAddressHasAPageName', () => {
    for (const path of ROUTED) {
      const key = pageTitleKey(path);
      expect(key, path).not.toBeNull();
      expect(key, path).not.toBe('notFound.title');
    }
  });

  it('Test18_EveryRouteInTheAppHasARowInThePageNames', () => {
    const paths = [...readFileSync(APP, 'utf8').matchAll(/path="([^"*]+)"/g)].map(
      (m) => `/${m[1].replace(/:[A-Za-z]+/g, 'an-id')}`,
    );
    expect(paths.length).toBeGreaterThan(20);
    for (const path of paths) {
      const key = pageTitleKey(path);
      expect(key, path).not.toBeNull();
      expect(key, path).not.toBe('notFound.title');
    }
  });

  it('Test18_AddNodeIsNotReadAsANodeId', () => {
    expect(pageTitleKey('/admin/nodes/new')).toBe('nav.admin.addNode');
    expect(pageTitleKey('/admin/nodes/0b5f1c6e-6a4e-4c39-9c51-0f6f1e1b2a3c')).toBe(
      'pageTitle.adminNode',
    );
  });

  it('Test18_AnAddressWithNoPageIsNamedNotFound', () => {
    for (const path of ['/admin/unknown', '/member/devices/extra', '/nowhere']) {
      expect(pageTitleKey(path), path).toBe('notFound.title');
    }
    expect(pageTitleKey('/')).toBeNull();
  });

  it('Test18_TheTabTextIsThePageNameThenTheProduct', () => {
    expect(documentTitle('Nodes')).toBe('Nodes | Freedom VPN');
    expect(documentTitle(null)).toBe('Freedom VPN');
  });
});
