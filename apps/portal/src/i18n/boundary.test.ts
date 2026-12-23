import { expect, it } from 'vitest';
import { en } from './en';
import { zhTW } from './zh-TW';

it('TestISO01_bothLocalesDistinguishLabEvidenceFromFieldTesting', () => {
  for (const words of [zhTW, en]) {
    expect(words['member.gettingStarted.appLabelsNote']).toMatch(
      /實體電腦|physical computers/,
    );
    expect(words['member.gettingStarted.killSwitchWarningBody']).toMatch(
      /封鎖.*IPv6|blocks member IPv6/,
    );
    expect(words['admin.nodeDetail.status.exitIpv6']).toMatch(/封鎖|blocked/);
    expect(words['node.architecture.arm64']).toMatch(/尚待實機|hardware testing pending/);
    expect(words['auth.anonymous.description']).toMatch(/模擬|simulated/);
    expect(words['member.billing.noCardNotice']).toMatch(/模擬付款|simulated payments/);
    expect(words['admin.fup.planPriceRefHint']).toContain('live_mode');
    expect(words['admin.dns.feedSource.note']).toMatch(/範例名單|sample lists/);
  }
});
