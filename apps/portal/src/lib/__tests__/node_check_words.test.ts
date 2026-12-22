import { describe, expect, it } from 'vitest';
import type { NodeCheck } from '../../api';
import { en, zhTW } from '../../i18n';
import { nodeCheckLabel } from '../nodeCheckWords';
import { updateHealthCheckLabel } from '../updateWords';

// Typed as a full record so the type check fails when the contract adds or
// drops a check name and this list is not updated with it.
const CONTRACT_CHECKS: Record<NodeCheck['name'], true> = {
  internet_only: true,
  source_binding: true,
  meter_path: true,
  qos: true,
  dns_policy: true,
  lease: true,
  policy_signature: true,
  release_supported: true,
  tunnel_probe: true,
  storage: true,
};

describe('src/lib/nodeCheckWords', () => {
  it('TestNODE02_EveryNodeCheckHasDistinctWordsInBothLanguages', () => {
    for (const dict of [en, zhTW]) {
      const words = Object.keys(CONTRACT_CHECKS).map((name) => {
        const key = nodeCheckLabel(name);
        expect(key, name).not.toBeNull();
        const text = dict[key!];
        expect(text, name).toBeTruthy();
        expect(text).not.toBe(name);
        return text;
      });
      expect(new Set(words).size).toBe(words.length);
    }
  });

  it('TestNODE02_ChecksAlsoRunAfterAnUpdateUseTheSameWords', () => {
    for (const name of ['internet_only', 'dns_policy', 'tunnel_probe']) {
      expect(nodeCheckLabel(name), name).toBe(updateHealthCheckLabel(name));
    }
  });

  it('TestNODE02_UnknownCheckNamesStayAsControlReportsThem', () => {
    expect(nodeCheckLabel('disk_smart')).toBeNull();
    expect(nodeCheckLabel('')).toBeNull();
    expect(nodeCheckLabel('toString')).toBeNull();
    expect(nodeCheckLabel('__proto__')).toBeNull();
  });
});
