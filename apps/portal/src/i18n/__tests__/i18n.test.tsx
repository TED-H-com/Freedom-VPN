import React from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { en, I18nProvider, LOCALE_STORAGE_KEY, useI18n, zhTW } from '../index';
import { MemberFairUseNotice } from '../../components/common/MemberFairUseNotice';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { buildMemberUsageForPersona } from '../../mocks/data';

function TestConsumer(): React.ReactElement {
  const { locale, setLocale, t } = useI18n();
  return (
    <div>
      <span data-testid="current-locale">{locale}</span>
      <span data-testid="saved-phrase">{t('op.savedPendingApply')}</span>
      <button type="button" onClick={() => setLocale('en')}>
        Switch to EN
      </button>
    </div>
  );
}

describe('src/i18n (§18 Locale Parity & Spec Phrases)', () => {
  it('TestLocaleParity_ZhTWAndEnHaveIdenticalKeysAndSpecPhrases', () => {
    const zhKeys = Object.keys(zhTW).sort();
    const enKeys = Object.keys(en).sort();

    expect(zhKeys).toEqual(enKeys);

    for (const key of zhKeys) {
      const k = key as keyof typeof zhTW;
      expect(zhTW[k].trim().length).toBeGreaterThan(0);
      expect(en[k].trim().length).toBeGreaterThan(0);
    }

    // Verify exact required spec phrases in zh-TW
    expect(zhTW['op.savedPendingApply']).toBe('已儲存，等待套用');
    expect(zhTW['op.routeWithdrawnDeviceUnconfirmed']).toBe(
      '中央已撤銷路由；設備撤權尚未確認／受租約限制',
    );
    expect(zhTW['member.service.fupThrottledBanner']).toContain(
      '本期大量使用，速度已依公平使用政策調整；下次重置為',
    );
    const fairUse = buildMemberUsageForPersona('member_throttled').fair_use;
    render(
      <I18nProvider initialLocale="zh-TW">
        <MemberFairUseNotice fairUse={fairUse} testId="fair-use-notice" />
      </I18nProvider>,
    );
    expect(screen.getByTestId('fair-use-notice').textContent).toBe(
      `本期大量使用，速度已依公平使用政策調整；下次重置為 ${formatLocaleWithUtc(fairUse.resets_at, 'zh-TW')}`,
    );
    expect(zhTW['node.summary.online_safety_failed_not_serving']).toBe(
      '在線，隔離檢查失敗，未提供服務',
    );
    expect(zhTW['member.billing.returnPendingBadge']).toBe('確認中');
  });

  it('TestMEM01_MemberTextShowsNoSpecReferencesOrInternalNames', () => {
    // Member screens show plain words (§18): no spec or requirement references,
    // no API field names, no HTTP status codes and no internal terms.
    const memberFacing = [
      'member.',
      'nav.member.',
      'app.footer.',
      'auth.anonymous.',
      'auth.sessionExpired.',
      'auth.forbidden.',
      'auth.loadingSession',
      'api.error.',
      'common.retry',
    ];
    const internal = new RegExp(
      [
        '§\\s*\\d',
        '\\b(?:AT|MTR|BILL|EXIT|ENT|MEM|DNS|FUP|SEC|API|UPD|APP|NFR|DATA)\\d{2}\\b',
        '\\bD-\\d{3}\\b',
        'AGENTS\\.md',
        '\\b[a-z][a-z0-9]*_[a-z0-9_]+\\b',
        '/api/',
        '\\(\\d{3}\\)',
        'HTTP \\d{3}',
        '\\b[1-5]\\d\\d (?:Accepted|Conflict)\\b',
        '[Ee]ntitlement',
        '[Ii]dempoten',
        '[Ww]ebhook',
        '\\brollup\\b',
        '[Cc]ontrol plane',
        '\\bOIDC\\b',
      ].join('|'),
    );
    let checked = 0;
    for (const dict of [zhTW, en]) {
      for (const [key, text] of Object.entries(dict)) {
        if (!memberFacing.some((prefix) => key.startsWith(prefix))) continue;
        checked += 1;
        expect(text, key).not.toMatch(internal);
      }
    }
    expect(checked).toBeGreaterThan(200);
    // A Chinese gloss in the English text means the English was never finished.
    for (const [key, text] of Object.entries(en)) {
      if (!memberFacing.some((prefix) => key.startsWith(prefix))) continue;
      expect(text, key).not.toMatch(/[\u4e00-\u9fff]/);
    }
  });

  it('TestLocaleSwitch_DefaultsToZhTWAndPersistsLanguageSwitch', async () => {
    const user = userEvent.setup();
    render(
      <I18nProvider>
        <TestConsumer />
      </I18nProvider>,
    );

    expect(screen.getByTestId('current-locale')).toHaveTextContent('zh-TW');
    expect(screen.getByTestId('saved-phrase')).toHaveTextContent('已儲存，等待套用');
    expect(document.documentElement.lang).toBe('zh-TW');

    await user.click(screen.getByRole('button', { name: 'Switch to EN' }));

    expect(screen.getByTestId('current-locale')).toHaveTextContent('en');
    expect(screen.getByTestId('saved-phrase')).toHaveTextContent(
      'Saved, waiting to apply',
    );
    expect(window.localStorage.getItem(LOCALE_STORAGE_KEY)).toBe('en');
    expect(document.documentElement.lang).toBe('en');
  });
});
