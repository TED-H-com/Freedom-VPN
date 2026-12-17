import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { en } from '../index';

// Every entry in the locale dictionaries is text a reader can meet. A screen,
// shared component or library names the entry whole, or reaches it through a
// template prefix such as `node.summary.${state}`. Text no screen shows is not
// kept, so a translator or reviewer only works on words a reader sees.
const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const DICTIONARIES = new Set(['i18n/en.ts', 'i18n/zh-TW.ts']);
const NOT_SHIPPED = new Set(['__tests__', 'mocks', 'test']);

function shippedSources(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (!NOT_SHIPPED.has(entry.name)) out.push(...shippedSources(path));
    } else if (
      /\.tsx?$/.test(entry.name) &&
      !/\.test\.tsx?$/.test(entry.name) &&
      !DICTIONARIES.has(relative(SRC, path).split('\\').join('/'))
    ) {
      out.push(path);
    }
  }
  return out.sort();
}

/** Says whether the source text names a dictionary key, whole or by a template prefix. */
function keyNamer(sources: readonly string[]): {
  prefixes: ReadonlySet<string>;
  names: (key: string) => boolean;
} {
  const text = sources.join('\n');
  const prefixes = new Set<string>();
  for (const [, prefix] of text.matchAll(/`([A-Za-z0-9_.]+)\.\$\{/g)) {
    if (prefix !== undefined) prefixes.add(prefix);
  }
  return {
    prefixes,
    names: (key) =>
      [`'${key}'`, `"${key}"`, `\`${key}\``].some((quoted) => text.includes(quoted)) ||
      [...prefixes].some((prefix) => key.startsWith(`${prefix}.`)),
  };
}

describe('TestLocaleParity_EveryDictionaryEntryIsShownSomewhere', () => {
  it('tells an entry a source names from one it does not', () => {
    const namer = keyNamer([
      "t('page.title');",
      'const label = t(`state.${code}`);',
      'const other = "other.label";',
    ]);
    expect([...namer.prefixes]).toEqual(['state']);
    expect(namer.names('page.title')).toBe(true);
    expect(namer.names('other.label')).toBe(true);
    expect(namer.names('state.online')).toBe(true);
    expect(namer.names('page')).toBe(false);
    expect(namer.names('page.subtitle')).toBe(false);
    expect(namer.names('stateful.online')).toBe(false);
  });

  it('finds a shipped source for every dictionary entry', () => {
    const files = shippedSources(SRC);
    expect(files.some((file) => file.endsWith('AppLayout.tsx'))).toBe(true);
    const namer = keyNamer(files.map((file) => readFileSync(file, 'utf8')));
    // The node summary words are reached through their state code.
    expect(namer.prefixes.has('node.summary')).toBe(true);
    const unused = Object.keys(en).filter((key) => !namer.names(key));
    expect(unused).toEqual([]);
  });
});
