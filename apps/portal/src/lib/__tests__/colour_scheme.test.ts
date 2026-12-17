import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const STYLES = readFileSync(join(SRC, 'styles.css'), 'utf8').replace(
  /\/\*[\s\S]*?\*\//g,
  '',
);

// The light colours are the stylesheet's first :root rule; the dark ones are
// the :root rule inside the block for the system's dark setting on a screen.
const LIGHT_RULE = /^:root\s*\{([^{}]*)\}/m.exec(STYLES);
const DARK_RULE =
  /@media\s+screen\s+and\s*\(prefers-color-scheme:\s*dark\)\s*\{\s*:root\s*\{([^{}]*)\}\s*\}/.exec(
    STYLES,
  );

function declarations(body: string): Map<string, string> {
  const values = new Map<string, string>();
  for (const match of body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) {
    if (match[1] && match[2]) values.set(match[1], match[2].trim());
  }
  return values;
}

const LIGHT = declarations(LIGHT_RULE?.[1] ?? '');
const DARK_OWN = declarations(DARK_RULE?.[1] ?? '');
const THEMES: ReadonlyArray<readonly [string, Map<string, string>]> = [
  ['light', LIGHT],
  ['dark', new Map([...LIGHT, ...DARK_OWN])],
];

const LITERAL_COLOUR = /^(?:#[0-9a-fA-F]{3,8}|rgba?\([^)]*\))$/;

// A colour name's value in one scheme, following names that point at another.
function colour(theme: Map<string, string>, name: string): string {
  let value = theme.get(name);
  for (let hops = 0; hops < 5 && value !== undefined; hops++) {
    const pointer = /^var\((--[\w-]+)\)$/.exec(value);
    if (!pointer?.[1]) break;
    value = theme.get(pointer[1]);
  }
  if (value === undefined || !/^#[0-9a-fA-F]{6}$/.test(value)) {
    throw new Error(`${name} is not a six-digit colour: ${String(value)}`);
  }
  return value;
}

// Relative luminance and contrast ratio as WCAG 2 defines them.
function luminance(hex: string): number {
  const [r = 0, g = 0, b = 0] = [1, 3, 5]
    .map((start) => parseInt(hex.slice(start, start + 2), 16) / 255)
    .map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [lighter = 0, darker = 0] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (lighter + 0.05) / (darker + 0.05);
}

const TEXT = ['--text-primary', '--text-secondary', '--text-muted'];
const BACKGROUNDS = [
  '--bg-page',
  '--bg-surface',
  '--bg-subtle',
  '--input-bg',
  '--danger-bg',
  '--warning-bg',
  '--success-bg',
  '--info-bg',
];

// Text and what it sits on: page text on every background, links and the
// chosen menu entry, buttons, badges and alerts, figures coloured by state
// on a card, and command boxes.
const TEXT_PAIRS: ReadonlyArray<readonly [string, string]> = [
  ...TEXT.flatMap((text: string) =>
    BACKGROUNDS.map((background: string) => [text, background] as const),
  ),
  ['--primary', '--bg-page'],
  ['--primary', '--bg-surface'],
  ['--primary', '--bg-subtle'],
  ['--primary', '--info-bg'],
  ['--primary-hover', '--bg-page'],
  ['--primary-hover', '--bg-surface'],
  ['--primary-text', '--primary'],
  ['--primary-text', '--primary-hover'],
  ['--danger-solid-text', '--danger-solid'],
  ['--danger-solid-text', '--danger-solid-hover'],
  ['--danger', '--danger-bg'],
  ['--warning', '--warning-bg'],
  ['--success', '--success-bg'],
  ['--info', '--info-bg'],
  ['--danger', '--bg-surface'],
  ['--warning', '--bg-surface'],
  ['--success', '--bg-surface'],
  ['--code-text', '--code-bg'],
];

// Outlines that say where focus is or where a field is.
const OUTLINE_PAIRS: ReadonlyArray<readonly [string, string]> = [
  ['--focus-ring', '--bg-page'],
  ['--focus-ring', '--bg-surface'],
  ['--focus-ring', '--bg-subtle'],
  ['--control-border', '--bg-surface'],
  ['--control-border', '--bg-subtle'],
  ['--control-border', '--input-bg'],
];

function tooFaint(
  pairs: ReadonlyArray<readonly [string, string]>,
  least: number,
): string[] {
  return THEMES.flatMap(([scheme, theme]) =>
    pairs
      .map(([front, back]) => ({
        front,
        back,
        ratio: contrast(colour(theme, front), colour(theme, back)),
      }))
      .filter(({ ratio }) => ratio < least)
      .map(
        ({ front, back, ratio }) =>
          `${scheme}: ${front} on ${back} is ${ratio.toFixed(2)}`,
      ),
  );
}

// Rules outside the two colour lists that still name a colour of their own.
function rulesWithOwnColours(): string[] {
  const rest = STYLES.replace(LIGHT_RULE?.[0] ?? '', '').replace(
    DARK_RULE?.[0] ?? '',
    '',
  );
  const selectors: string[] = [];
  for (const rule of rest.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    if (/#[0-9a-fA-F]{3,8}\b|\brgba?\(/.test(rule[2] ?? '')) {
      selectors.push(
        ...(rule[1] ?? '').split(',').map((selector: string) => selector.trim()),
      );
    }
  }
  return selectors;
}

// The rules inside the block for a forced-colours mode, by selector.
const FORCED_BLOCK =
  /@media\s*\(forced-colors:\s*active\)\s*\{((?:[^{}]*\{[^{}]*\})*)\s*\}/.exec(STYLES);
const FORCED_RULES = new Map<string, string>();
for (const rule of (FORCED_BLOCK?.[1] ?? '').matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  for (const selector of (rule[1] ?? '').split(',')) {
    FORCED_RULES.set(selector.trim(), rule[2] ?? '');
  }
}

// Shapes the screens draw only with a background, on an empty element: the
// usage page's day bars and the menu button's icon.
const BACKGROUND_ONLY: ReadonlyArray<readonly [string, string]> = [
  ['usage-chart-bar', 'pages/member/MemberUsagePage.tsx'],
  ['nav-toggle-icon', 'components/layout/AppLayout.tsx'],
];
const SYSTEM_COLOUR = /^(?:Canvas|CanvasText|ButtonText|ButtonFace|Highlight|LinkText)$/;

function declared(body: string, property: string): string | undefined {
  return new RegExp(`(?:^|;)\\s*${property}\\s*:\\s*([^;]+);`).exec(body)?.[1]?.trim();
}

describe('the portal follows the system colour setting', () => {
  it('Test18_ThePageFollowsTheSystemLightOrDarkSetting', () => {
    expect(LIGHT_RULE?.[1]).toMatch(/color-scheme:\s*light dark;/);
    expect(DARK_RULE, 'a :root block for the dark setting').not.toBeNull();
  });

  it('Test18_TheDarkSettingChoosesEveryColour', () => {
    const colours = [...LIGHT].filter(([, value]) => LITERAL_COLOUR.test(value));
    expect(colours.length).toBeGreaterThan(20);
    const unchosen = colours.map(([name]) => name).filter((name) => !DARK_OWN.has(name));
    expect(unchosen).toEqual([]);
    const notColours = [...DARK_OWN]
      .filter(([, value]) => !LITERAL_COLOUR.test(value))
      .map(([name, value]) => `${name}: ${value}`);
    expect(notColours).toEqual([]);
  });

  it('Test18_TextIsReadableInBothColourSchemes', () => {
    expect(tooFaint(TEXT_PAIRS, 4.5)).toEqual([]);
  });

  it('Test18_FocusAndFieldOutlinesStandOutInBothColourSchemes', () => {
    expect(tooFaint(OUTLINE_PAIRS, 3)).toEqual([]);
  });

  it('Test18_ShapesDrawnOnlyByTheirBackgroundStayVisibleInForcedColours', () => {
    expect(FORCED_BLOCK, 'a block for a forced-colours mode').not.toBeNull();
    for (const [name, screen] of BACKGROUND_ONLY) {
      expect(
        readFileSync(join(SRC, screen), 'utf8'),
        `${screen} draws ${name}`,
      ).toContain(name);
      const body = FORCED_RULES.get(`.${name}`) ?? '';
      expect(declared(body, 'forced-color-adjust'), name).toBe('none');
      expect(declared(body, 'background'), name).toMatch(SYSTEM_COLOUR);
    }
    // The dashed outline of a day that is not final keeps a theme colour too,
    // since the bar no longer takes the theme's colours by itself.
    const partial = FORCED_RULES.get('.usage-chart-bar-partial') ?? '';
    expect(declared(partial, 'border-color')).toMatch(SYSTEM_COLOUR);
    expect(declared(partial, 'background')).toMatch(SYSTEM_COLOUR);
    const icon = FORCED_RULES.get('.nav-toggle-icon') ?? '';
    expect(declared(icon, 'box-shadow')?.match(/ButtonText/g)).toHaveLength(2);
  });

  it('Test18_OnlyTheTopBarAndDialogShadowKeepFixedColours', () => {
    const fixed = rulesWithOwnColours().filter(
      (selector) =>
        !selector.startsWith('.top-bar') && !selector.startsWith('.modal-dialog'),
    );
    expect(fixed).toEqual([]);
    expect(rulesWithOwnColours()).toContain('.top-bar');
  });
});
