import React from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import admin from 'virtual:portal-admin';
import shared from 'virtual:portal-shared';
import { en, I18nProvider, LOCALE_STORAGE_KEY, useI18n, zhTW } from '../index';
import { MemberFairUseNotice } from '../../components/common/MemberFairUseNotice';
import { formatLocaleWithUtc } from '../../lib/datetime';
import { buildMemberUsageForPersona } from '../../mocks/data';
import { getUserErrorMessage, KNOWN_API_ERROR_CODES } from '../../api/errors';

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

// Member screens show plain words (§18): no spec or requirement references,
// no API field names, no HTTP status codes and no internal terms.
const MEMBER_TEXT_INTERNAL = new RegExp(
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
    '\\bCSRF\\b',
    '\\bETag\\b',
    'Content-Type',
    '\\b[Pp]ayload\\b',
    '\\b[Rr]esource\\b',
  ].join('|'),
);

describe('src/i18n (§18 Locale Parity & Spec Phrases)', () => {
  it('TestLocaleParity_RouteChunksContainEachTranslationExactlyOnce', () => {
    for (const locale of ['en', 'zh-TW'] as const) {
      const all = locale === 'en' ? en : zhTW;
      expect({ ...shared[locale], ...admin[locale] }).toEqual(all);
      expect(Object.keys(admin[locale]).filter((key) => key in shared[locale])).toEqual(
        [],
      );
      expect(Object.keys(admin[locale]).some((key) => key.startsWith('member.'))).toBe(
        false,
      );
      expect(admin[locale]['admin.devices.connectionHint']).toBe(
        all['admin.devices.connectionHint'],
      );
      expect(shared[locale]['admin.loading']).toBe(all['admin.loading']);
      expect(shared[locale]['admin.enrollment.detail.title']).toBe(
        all['admin.enrollment.detail.title'],
      );
    }
  });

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
    const memberFacing = [
      'member.',
      'nav.member.',
      'app.footer.',
      'auth.anonymous.',
      'auth.sessionExpired.',
      'auth.forbidden.',
      'auth.loadingSession',
      'auth.sessionCheckFailed.',
      'app.logoutFailed',
      'api.error.',
      'common.retry',
      'op.member.',
      'op.stepStatus.',
      'op.dismiss',
    ];
    let checked = 0;
    for (const dict of [zhTW, en]) {
      for (const [key, text] of Object.entries(dict)) {
        if (!memberFacing.some((prefix) => key.startsWith(prefix))) continue;
        checked += 1;
        expect(text, key).not.toMatch(MEMBER_TEXT_INTERNAL);
      }
    }
    expect(checked).toBeGreaterThan(200);
    // A Chinese gloss in the English text means the English was never finished.
    for (const [key, text] of Object.entries(en)) {
      if (!memberFacing.some((prefix) => key.startsWith(prefix))) continue;
      expect(text, key).not.toMatch(/[\u4e00-\u9fff]/);
    }
  });

  it('TestLocaleParity_NoScreenTextShowsSpecReferences', () => {
    // Admin screens keep their technical terms, but no screen shows spec section
    // numbers, requirement or acceptance IDs, or decision numbers.
    const specReference =
      /§\s*\d|\bD-\d{3}\b|\b[A-Z]{2,6}\d{2}\b|AGENTS\.md|PROJECT_SPEC/;
    let checked = 0;
    for (const dict of [zhTW, en]) {
      for (const [key, text] of Object.entries(dict)) {
        checked += 1;
        expect(text, key).not.toMatch(specReference);
      }
    }
    expect(checked).toBe(Object.keys(zhTW).length * 2);
  });

  it('TestLocaleParity_ChineseTextAddressesTheReaderOneWay', () => {
    // The Traditional Chinese screens address the reader with the polite 您.
    // A screen that switches to 你 reads as if another product wrote it.
    const texts: [string, string][] = Object.entries(zhTW);
    for (const code of KNOWN_API_ERROR_CODES) {
      texts.push([code, getUserErrorMessage(code, 'zh-TW')]);
    }
    let polite = 0;
    for (const [key, text] of texts) {
      expect(text, key).not.toContain('你');
      if (text.includes('您')) polite += 1;
    }
    expect(polite).toBeGreaterThan(40);
  });

  it('TestMEM01_ErrorsAMemberCanMeetUsePlainWords', () => {
    // Codes a member's own requests can return; node, release and admin codes are
    // only shown to admins.
    const memberCodes = [
      'MALFORMED_REQUEST',
      'UNAUTHENTICATED',
      'FORBIDDEN',
      'CSRF_TOKEN_INVALID',
      'RESOURCE_NOT_FOUND',
      'NOT_FOUND',
      'METHOD_NOT_ALLOWED',
      'IDEMPOTENCY_CONFLICT',
      'STATE_CONFLICT',
      'RESOURCE_VERSION_CONFLICT',
      'PAYLOAD_TOO_LARGE',
      'UNSUPPORTED_MEDIA_TYPE',
      'VALIDATION_FAILED',
      'PRECONDITION_REQUIRED',
      'RATE_LIMITED',
      'INTERNAL_ERROR',
      'NOT_IMPLEMENTED',
      'DEPENDENCY_UNAVAILABLE',
      'DEVICE_LIMIT_REACHED',
      'A_CODE_THIS_PORTAL_DOES_NOT_KNOW',
    ];
    expect(KNOWN_API_ERROR_CODES).toEqual(
      expect.arrayContaining(memberCodes.slice(0, -1)),
    );
    for (const code of memberCodes) {
      for (const locale of ['zh-TW', 'en'] as const) {
        const text = getUserErrorMessage(code, locale);
        expect(text, `${code} ${locale}`).not.toMatch(MEMBER_TEXT_INTERNAL);
        expect(text, `${code} ${locale}`).not.toMatch(/\b\d{3}\b/);
        if (locale === 'en') {
          expect(text, code).not.toMatch(/[\u4e00-\u9fff]/);
        }
      }
    }
    expect(getUserErrorMessage('DEVICE_LIMIT_REACHED', 'en')).toBe(
      "You've reached your plan's device limit. Revoke a device you no longer use, then try again.",
    );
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
