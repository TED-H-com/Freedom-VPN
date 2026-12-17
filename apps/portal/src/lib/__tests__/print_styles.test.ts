import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const STYLES = readFileSync(join(SRC, 'styles.css'), 'utf8').replace(
  /\/\*[\s\S]*?\*\//g,
  '',
);

// The rules inside the block for printing, by selector.
const PRINT_BLOCK = /@media\s+print\s*\{((?:[^{}]*\{[^{}]*\})*)\s*\}/.exec(STYLES);
const PRINT_RULES = new Map<string, string>();
for (const rule of (PRINT_BLOCK?.[1] ?? '').matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  for (const selector of (rule[1] ?? '').split(',')) {
    PRINT_RULES.set(selector.trim(), rule[2] ?? '');
  }
}

function declared(body: string, property: string): string | undefined {
  return new RegExp(`(?:^|;)\\s*${property}\\s*:\\s*([^;]+);`).exec(body)?.[1]?.trim();
}

// The light colours are the stylesheet's first :root rule.
const LIGHT = new Map<string, string>();
for (const match of (/^:root\s*\{([^{}]*)\}/m.exec(STYLES)?.[1] ?? '').matchAll(
  /(--[\w-]+)\s*:\s*([^;]+);/g,
)) {
  if (match[1] && match[2]) LIGHT.set(match[1], match[2].trim());
}

function lightColour(reference: string | undefined): string {
  const name = /^var\((--[\w-]+)\)$/.exec(reference ?? '')?.[1];
  const value = name ? LIGHT.get(name) : undefined;
  if (value === undefined || !/^#[0-9a-fA-F]{6}$/.test(value)) {
    throw new Error(`${String(reference)} is not a light colour`);
  }
  return value;
}

// Relative luminance and contrast ratio as WCAG 2 defines them.
function luminance(hex: string): number {
  const [r = 0, g = 0, b = 0] = [1, 3, 5]
    .map((start: number) => parseInt(hex.slice(start, start + 2), 16) / 255)
    .map((c: number) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function onPaper(hex: string): number {
  return (1 + 0.05) / (luminance(hex) + 0.05);
}

function source(path: string): string {
  return readFileSync(join(SRC, path), 'utf8');
}

// The class names on the element that carries a test id.
function classesOf(text: string, testId: string): string[] {
  const at = text.indexOf(`data-testid="${testId}"`);
  const start = text.lastIndexOf('<', at);
  const element = text.slice(start, at);
  return (/className="([^"]*)"/.exec(element)?.[1] ?? '').split(/\s+/);
}

describe('portal pages print readably', () => {
  it('Test18_APrintedPageKeepsTheLightColours', () => {
    expect(PRINT_BLOCK, 'a block for printing').not.toBeNull();
    expect(declared(PRINT_RULES.get(':root') ?? '', 'color-scheme')).toBe('light');
    // The dark colours are for the screen only, so paper never takes them.
    expect(STYLES).toMatch(/@media\s+screen\s+and\s*\(prefers-color-scheme:\s*dark\)/);
    expect(STYLES).not.toMatch(/@media\s*\(prefers-color-scheme/);
    const colourLists = [...STYLES.matchAll(/:root\s*\{([^{}]*)\}/g)].filter(
      (rule: RegExpMatchArray) => /--[\w-]+\s*:\s*#/.test(rule[1] ?? ''),
    );
    expect(colourLists).toHaveLength(2);
  });

  it('Test18_PrintLeavesOutTheMenuControlsAndButtons', () => {
    for (const selector of [
      '.skip-link',
      '.top-bar-controls',
      '.sidebar',
      '.nav-toggle',
      'button',
      '.btn',
    ]) {
      expect(declared(PRINT_RULES.get(selector) ?? '', 'display'), selector).toBe(
        'none !important',
      );
    }
    expect(declared(PRINT_RULES.get('.app-body') ?? '', 'display')).toBe('block');
  });

  it('Test18_TextOnADarkBackgroundPrintsDarkOnPaper', () => {
    for (const selector of ['.top-bar', '.code-box']) {
      const body = PRINT_RULES.get(selector) ?? '';
      expect(declared(body, 'background'), selector).toBe('none');
      expect(onPaper(lightColour(declared(body, 'color'))), selector).toBeGreaterThan(
        4.5,
      );
    }
    for (const selector of ['.top-bar-brand', '.top-bar-label']) {
      const body = PRINT_RULES.get(selector) ?? '';
      expect(onPaper(lightColour(declared(body, 'color'))), selector).toBeGreaterThan(
        4.5,
      );
    }
    // A long command wraps instead of being cut at the paper's edge, and a
    // wide table prints whole.
    expect(declared(PRINT_RULES.get('.code-box') ?? '', 'white-space')).toBe('pre-wrap');
    expect(declared(PRINT_RULES.get('.table-wrapper') ?? '', 'overflow')).toBe('visible');
  });

  it('Test18_UsageBarsPrintInColour', () => {
    expect(source('pages/member/MemberUsagePage.tsx')).toContain('usage-chart-bar');
    const body = PRINT_RULES.get('.usage-chart-bar') ?? '';
    expect(declared(body, 'print-color-adjust')).toBe('exact');
    expect(declared(body, '-webkit-print-color-adjust')).toBe('exact');
  });

  it('Test18_ALinkThatOpensAnotherSitePrintsItsAddress', () => {
    const body = PRINT_RULES.get(".main-content a[target='_blank'][href^='http']::after");
    expect(declared(body ?? '', 'content')).toBe("' (' attr(href) ')'");
    // The link to NetBird's install page is one of them.
    const gettingStarted = source('pages/member/MemberGettingStartedPage.tsx');
    const link = gettingStarted.slice(
      gettingStarted.lastIndexOf(
        '<a',
        gettingStarted.indexOf('netbird-install-page-link'),
      ),
      gettingStarted.indexOf('netbird-install-page-link'),
    );
    expect(link).toContain('target="_blank"');
  });

  it('Test18_TheOneTimeEnrollmentCodeIsNotPrinted', () => {
    expect(declared(PRINT_RULES.get('.secret-value') ?? '', 'display')).toBe(
      'none !important',
    );
    expect(
      classesOf(source('pages/admin/AdminAddNodePage.tsx'), 'one-time-token-value'),
    ).toContain('secret-value');
  });
});
