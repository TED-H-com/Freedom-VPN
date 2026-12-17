import { describe, expect, it } from 'vitest';
import { en, zhTW } from '../index';

// The portal reads as one product when its text keeps one style. English is
// written in sentence case: a heading, label, button or sentence capitalises its
// first word and names, nothing else. Menu page names are names, so a sentence may
// name a page as the menu shows it. A quoted button or field name reads exactly as
// that button or field does. Traditional Chinese uses full-width parentheses and
// slashes, as the rest of the Chinese text does.

// Product, platform and unit names keep their capitals wherever they stand.
const NAMES = new Set([
  'Freedom',
  'VPN',
  'NetBird',
  'Stripe',
  'Windows',
  'macOS',
  'iOS',
  'Android',
  'Linux',
  'Mac',
  'Ubuntu',
  'Debian',
  'Wi-Fi',
  'Gbps',
  'Mbps',
  'Chinese',
  'English',
  'Traditional',
  'Google',
  'Play',
  'App',
  'Store',
]);

// Entries whose words are not this product's to style: the menu's page names,
// setup steps that quote the NetBird app's own buttons, an example group name, and
// text shown only by the test-mode persona switcher.
const OWN_WORDING =
  /^(?:nav\.|app\.mockSwitcher\.|admin\.groups\.namePlaceholder$|member\.gettingStarted\.(?:windows|macos|linux|ios|android)\.)|\.simulateConflictBtn$/;

// Android's own setting names, quoted in the Android setup note.
const ANDROID_LABELS = new Set([
  'Private DNS',
  'Settings → Network & internet → Private DNS',
  'Off',
]);

// Each heading, sentence or part of a two-part label starts after one of these.
const PART_BREAK = / \/ |: |\. |\? |! |\| |· |— |\n/;
const QUOTED = /"([^"]*)"|“([^”]*)”/g;

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

const PAGE_NAMES = Object.entries(en)
  .filter(([key, text]) => key.startsWith('nav.') && text.includes(' '))
  .map(([, text]) => new RegExp(`(?<![A-Za-z])${escapeRegExp(text)}(?![A-Za-z])`, 'g'));
const LABELS = Object.values(en);

// A quoted name is a button or field: the whole of an entry, or an entry up to its
// note in parentheses. A quoted value alone, such as a version tag, is not a name.
function namesALabel(name: string): boolean {
  return (
    /^\{\w+\}$/.test(name) ||
    ANDROID_LABELS.has(name) ||
    LABELS.some((label) => label === name || label.startsWith(`${name} (`))
  );
}

function capitalised(piece: string): boolean {
  return /^[A-Z](?=.*[a-z])[a-z'’]+$/.test(piece) && !NAMES.has(piece);
}

function styleProblems(key: string, text: string): string[] {
  if (OWN_WORDING.test(key)) return [];
  const problems: string[] = [];
  for (const [, straight, curly] of text.matchAll(QUOTED)) {
    const name = straight ?? curly ?? '';
    if (!namesALabel(name)) problems.push(`${key}: "${name}" names no button or field`);
  }
  let rest = text.replace(QUOTED, ' ');
  for (const page of PAGE_NAMES) rest = rest.replace(page, ' ');
  rest = rest.replace(/\{[^}]*\}/g, ' ');
  for (const part of rest.split(PART_BREAK)) {
    const words = part.match(/[A-Za-z][A-Za-z0-9'’-]*/g) ?? [];
    words.forEach((word, index) => {
      if (NAMES.has(word)) return;
      const pieces = word.split('-');
      if (pieces.some((piece, at) => (index > 0 || at > 0) && capitalised(piece))) {
        problems.push(`${key}: "${word}" in "${text}"`);
      }
    });
  }
  return problems;
}

const HAN = '[\\u3400-\\u9fff]';
const HALF_WIDTH_SLASH = new RegExp(`${HAN} ?/(?!/)|(?<![:/])/ ?${HAN}`);

function chineseProblems(key: string, text: string): string[] {
  if (!new RegExp(HAN).test(text)) return [];
  const problems: string[] = [];
  if (/[()]/.test(text)) problems.push(`${key}: half-width parenthesis in "${text}"`);
  if (HALF_WIDTH_SLASH.test(text)) problems.push(`${key}: half-width slash in "${text}"`);
  if (/ （|） /.test(text))
    problems.push(`${key}: space around a parenthesis in "${text}"`);
  return problems;
}

describe('TestLocaleParity_EnglishTextUsesSentenceCase', () => {
  it('finds title case and quoted names that match no button', () => {
    expect(styleProblems('x', 'Save Node Settings')).toHaveLength(2);
    expect(styleProblems('x', 'Save node settings')).toEqual([]);
    expect(styleProblems('x', 'Next Fair-Use reset')).toHaveLength(1);
    expect(styleProblems('x', 'Error code / Last reported')).toEqual([]);
    expect(styleProblems('x', 'Open Getting Started on Windows: Copy it')).toEqual([]);
    expect(styleProblems('x', 'Press "Save Everything" now')).toHaveLength(1);
    expect(styleProblems('x', 'Press "Update all nodes" now')).toEqual([]);
    expect(styleProblems('nav.admin.nodes', 'Fleet Settings')).toEqual([]);
  });

  it('holds for every English entry', () => {
    const problems = Object.entries(en).flatMap(([key, text]) =>
      styleProblems(key, text),
    );
    expect(problems).toEqual([]);
  });
});

describe('TestLocaleParity_ChineseTextUsesFullWidthPunctuation', () => {
  it('finds half-width parentheses and slashes beside Chinese text', () => {
    expect(chineseProblems('x', '節點總頻寬上限 (上 / 下行)')).toHaveLength(2);
    expect(chineseProblems('x', '生效修訂 / 世代')).toHaveLength(1);
    expect(chineseProblems('x', '節點總頻寬上限（上／下行）')).toEqual([]);
    expect(chineseProblems('x', '請只輸入網域名稱，不要包含 https://、埠號')).toEqual([]);
    expect(chineseProblems('x', '已授權裝置：{count} / {limit}')).toEqual([]);
    expect(chineseProblems('x', 'English (en)')).toEqual([]);
  });

  it('holds for every Traditional Chinese entry', () => {
    const problems = Object.entries(zhTW).flatMap(([key, text]) =>
      chineseProblems(key, text),
    );
    expect(problems).toEqual([]);
  });
});
