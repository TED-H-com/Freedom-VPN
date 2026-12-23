import { readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const STYLES = readFileSync(join(SRC, 'styles.css'), 'utf8').replace(
  /\/\*[\s\S]*?\*\//g,
  '',
);

// Every screen and helper the portal ships, without its tests.
function sourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (name !== '__tests__') files.push(...sourceFiles(path));
    } else if (/\.tsx?$/.test(name) && !/\.test\.tsx?$/.test(name)) {
      files.push(path);
    }
  }
  return files;
}

const SOURCES = sourceFiles(SRC).map((path) => ({
  path: path.slice(SRC.length + 1),
  text: readFileSync(path, 'utf8'),
}));

// Class names written in a className attribute, including the quoted names
// inside a className expression such as a template or a condition.
function classNamesIn(source: string): string[] {
  const names: string[] = [];
  const attribute = /className=(?:"([^"]*)"|\{)/g;
  let match: RegExpExecArray | null;
  while ((match = attribute.exec(source)) !== null) {
    if (match[1] !== undefined) {
      names.push(...match[1].split(/\s+/));
      continue;
    }
    let depth = 1;
    let end = attribute.lastIndex;
    while (end < source.length && depth > 0) {
      if (source[end] === '{') depth++;
      if (source[end] === '}') depth--;
      end++;
    }
    // A value compared in a condition, such as status === 'failed', is data.
    const expression = source
      .slice(attribute.lastIndex, end - 1)
      .replace(/[!=]==?\s*(?:'[^'\n]*'|"[^"\n]*")/g, ' ')
      .replace(/(?:'[^'\n]*'|"[^"\n]*")\s*[!=]==?/g, ' ');
    for (const quoted of expression.matchAll(/'([^'\n]*)'|"([^"\n]*)"/g)) {
      names.push(...(quoted[1] ?? quoted[2] ?? '').split(/\s+/));
    }
    for (const template of expression.matchAll(/`([^`]*)`/g)) {
      names.push(...(template[1] ?? '').replace(/\$\{[^}]*\}/g, ' ').split(/\s+/));
    }
  }
  return names.filter((name) => /^[A-Za-z][\w-]*$/.test(name));
}

// Helpers that pick a badge, alert or button style return its class names as
// plain strings, such as 'badge badge-success'.
function styleNamesIn(source: string): string[] {
  const names: string[] = [];
  for (const quoted of source.matchAll(/'([^'\n]*)'|"([^"\n]*)"/g)) {
    const words = (quoted[1] ?? quoted[2] ?? '').trim().split(/\s+/);
    if (words.every((word) => /^(?:badge|alert|btn|banner)(?:-[a-z]+)?$/.test(word))) {
      names.push(...words);
    }
  }
  return names;
}

const USED_CLASSES = new Map<string, string>();
for (const { path, text } of SOURCES) {
  for (const name of [...classNamesIn(text), ...styleNamesIn(text)]) {
    if (!USED_CLASSES.has(name)) USED_CLASSES.set(name, path);
  }
}

const DEFINED_CLASSES = new Set(
  [...STYLES.replace(/\{[^{}]*\}/g, '{}').matchAll(/\.([A-Za-z][\w-]*)/g)].map(
    (m) => m[1],
  ),
);

const USED_VARIABLES = new Map<string, string>();
for (const { path, text } of [...SOURCES, { path: 'styles.css', text: STYLES }]) {
  for (const match of text.matchAll(/var\(\s*(--[\w-]+)/g)) {
    const name = match[1];
    if (name && !USED_VARIABLES.has(name)) USED_VARIABLES.set(name, path);
  }
}

const DEFINED_VARIABLES = new Set(
  [...STYLES.matchAll(/(--[\w-]+)\s*:/g)].map((m) => m[1]),
);

// The product's mark keeps its own fixed colours, the same as the tab icon.
const OWN_COLOURS = new Set(['components/layout/BrandMark.tsx']);
const LITERAL_COLOUR =
  /#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b|\b(?:rgba?|hsla?)\(/g;

describe('the stylesheet styles what the screens use', () => {
  it('Test18_TheLayoutAndCommonClassesAreFoundAndStyled', () => {
    for (const name of [
      'top-bar',
      'top-bar-brand',
      'top-bar-controls',
      'sidebar',
      'main-content',
      'btn-secondary',
      'mono',
      'form-group',
      'stat-card',
      'badge-success',
      'alert-danger',
    ]) {
      expect(USED_CLASSES.has(name), `${name} is used`).toBe(true);
      expect(DEFINED_CLASSES.has(name), `${name} is styled`).toBe(true);
    }
  });

  it('Test18_EveryClassTheScreensUseIsStyled', () => {
    const missing = [...USED_CLASSES]
      .filter(([name]) => !DEFINED_CLASSES.has(name))
      .map(([name, path]) => `${name} (${path})`);
    expect(missing).toEqual([]);
  });

  it('Test18_ScreensTakeTheirColoursFromTheStylesheet', () => {
    const literal = SOURCES.filter(({ path }) => !OWN_COLOURS.has(path)).flatMap(
      ({ path, text }) =>
        [...text.matchAll(LITERAL_COLOUR)].map((match) => `${match[0]} (${path})`),
    );
    expect(literal).toEqual([]);
    for (const path of OWN_COLOURS) {
      expect(
        SOURCES.some((source) => source.path === path),
        `${path} is found`,
      ).toBe(true);
    }
  });

  it('Test18_EveryColourAndSizeNameTheScreensUseIsDefined', () => {
    const missing = [...USED_VARIABLES]
      .filter(([name]) => !DEFINED_VARIABLES.has(name))
      .map(([name, path]) => `${name} (${path})`);
    expect(missing).toEqual([]);
  });
});
