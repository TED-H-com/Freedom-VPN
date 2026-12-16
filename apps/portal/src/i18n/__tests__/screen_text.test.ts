import { readdirSync, readFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';

// Screens take every word they show from the locale dictionaries, so a reader sees
// one language. This scan reads the screens and shared components and lists fixed
// English text: JSX text, shown attributes and string literals JSX renders.
const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../..');

// Names, platforms and protocol tokens that read the same in every language.
const NAMES = new Set([
  'Freedom',
  'VPN',
  'Windows',
  'macOS',
  'iOS',
  'Android',
  'Linux',
  'true',
  'false',
]);
const SHOWN_ATTRIBUTES = new Set(['aria-label', 'title', 'placeholder', 'alt']);

function screenFiles(dir: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name !== '__tests__') out.push(...screenFiles(path));
    } else if (entry.name.endsWith('.tsx')) {
      out.push(path);
    }
  }
  return out.sort();
}

// Identifiers (snake_case or with digits), acronyms and names need no translation.
function isTechnicalWord(word: string): boolean {
  return /[_\d]/.test(word) || /^[A-Z]{2,}s?$/.test(word) || NAMES.has(word);
}

function needsTranslation(text: string): boolean {
  const trimmed = text.replace(/\s+/g, ' ').trim();
  // A JSON example, or a slug or domain name given as an example.
  if (/^[[{]/.test(trimmed) || /^[a-z0-9]+(?:[-.][a-z0-9]+)+$/.test(trimmed)) {
    return false;
  }
  const words = trimmed.match(/[A-Za-z][A-Za-z0-9_]*/g) ?? [];
  return words.some((word) => word.length > 1 && !isTechnicalWord(word));
}

// The fixed text of a template literal, with an ellipsis where each value goes.
function templateText(node: ts.Expression): string | undefined {
  if (ts.isNoSubstitutionTemplateLiteral(node)) {
    return node.text;
  }
  if (ts.isTemplateExpression(node)) {
    return (
      node.head.text + node.templateSpans.map((span) => `…${span.literal.text}`).join('')
    );
  }
  return undefined;
}

function stringAttribute(
  element: ts.JsxOpeningElement,
  name: string,
): string | undefined {
  for (const attribute of element.attributes.properties) {
    if (
      ts.isJsxAttribute(attribute) &&
      attribute.name.getText() === name &&
      attribute.initializer &&
      ts.isStringLiteral(attribute.initializer)
    ) {
      return attribute.initializer.text;
    }
  }
  return undefined;
}

// An option whose text is its own value shows a machine value, such as a state.
function isOwnOptionValue(node: ts.JsxText, text: string): boolean {
  const parent = node.parent;
  return (
    ts.isJsxElement(parent) &&
    parent.openingElement.tagName.getText() === 'option' &&
    stringAttribute(parent.openingElement, 'value') === text
  );
}

// A badge names a state in words. Its whole text being a code such as
// lease_expired shows the reader the machine value instead.
function isCodeInBadge(node: ts.JsxText, text: string): boolean {
  const parent = node.parent;
  if (!ts.isJsxElement(parent) || !/^[a-z][a-z0-9]*(?:_[a-z0-9]+)+$/.test(text)) {
    return false;
  }
  const className = stringAttribute(parent.openingElement, 'className');
  return className !== undefined && className.split(/\s+/).includes('badge');
}

// A string literal is rendered when it is a JSX child expression, or a branch of a
// conditional, ?? or || that is.
function isRenderedLiteral(node: ts.StringLiteral): boolean {
  let child: ts.Node = node;
  let parent: ts.Node = node.parent;
  for (;;) {
    if (ts.isParenthesizedExpression(parent)) {
      // pass through
    } else if (ts.isConditionalExpression(parent) && parent.condition !== child) {
      // a branch
    } else if (
      ts.isBinaryExpression(parent) &&
      parent.right === child &&
      (parent.operatorToken.kind === ts.SyntaxKind.QuestionQuestionToken ||
        parent.operatorToken.kind === ts.SyntaxKind.BarBarToken)
    ) {
      // a fallback
    } else {
      break;
    }
    child = parent;
    parent = parent.parent;
  }
  return ts.isJsxExpression(parent) && !ts.isJsxAttribute(parent.parent);
}

function untranslatedText(fileName: string, source: string): string[] {
  const file = ts.createSourceFile(
    fileName,
    source,
    ts.ScriptTarget.Latest,
    true,
    ts.ScriptKind.TSX,
  );
  const findings: string[] = [];
  const report = (node: ts.Node, text: string) => {
    const { line } = file.getLineAndCharacterOfPosition(node.getStart());
    findings.push(`${fileName}:${line + 1}: ${text}`);
  };
  const visit = (node: ts.Node): void => {
    if (ts.isJsxText(node)) {
      const text = node.text.replace(/\s+/g, ' ').trim();
      if (
        (needsTranslation(text) && !isOwnOptionValue(node, text)) ||
        isCodeInBadge(node, text)
      ) {
        report(node, text);
      }
    } else if (
      ts.isJsxAttribute(node) &&
      SHOWN_ATTRIBUTES.has(node.name.getText()) &&
      node.initializer &&
      ts.isStringLiteral(node.initializer) &&
      needsTranslation(node.initializer.text)
    ) {
      report(node, `${node.name.getText()}=${node.initializer.text}`);
    } else if (
      ts.isJsxAttribute(node) &&
      SHOWN_ATTRIBUTES.has(node.name.getText()) &&
      node.initializer &&
      ts.isJsxExpression(node.initializer) &&
      node.initializer.expression
    ) {
      const text = templateText(node.initializer.expression);
      if (text !== undefined && needsTranslation(text)) {
        report(node, `${node.name.getText()}=${text}`);
      }
    } else if (
      ts.isStringLiteral(node) &&
      isRenderedLiteral(node) &&
      needsTranslation(node.text)
    ) {
      report(node, node.text);
    }
    ts.forEachChild(node, visit);
  };
  visit(file);
  return findings;
}

describe('TestLocaleParity_ScreensShowNoFixedEnglishText', () => {
  it('finds fixed English text and lets identifiers, names and examples through', () => {
    const sample = [
      'export function Sample({ id, ok }: { id: string; ok: boolean }) {',
      '  return (',
      '    <div title="Close panel">',
      '      <p>Loading...</p>',
      "      <p>{ok ? 'none' : 'n/a'}</p>",
      "      <p>{id ?? 'unknown'}</p>",
      '      <option value="Linux">Linux</option>',
      '      <option value="active">active</option>',
      '      <code>node_id: {id} · VPN: {id}</code>',
      '      <input placeholder="bad.example.com" aria-label="UUID" />',
      '      <input aria-label={`Tier ${id} name`} title={`${id}_x`} />',
      '      <span className="badge badge-danger">lease_expired</span>',
      '      <span className="mono">lease_expired</span>',
      '    </div>',
      '  );',
      '}',
    ].join('\n');
    expect(untranslatedText('sample.tsx', sample)).toEqual([
      'sample.tsx:3: title=Close panel',
      'sample.tsx:4: Loading...',
      'sample.tsx:5: none',
      'sample.tsx:6: unknown',
      'sample.tsx:11: aria-label=Tier … name',
      'sample.tsx:12: lease_expired',
    ]);
  });

  it('finds no fixed English text in any screen or shared component', () => {
    const files = [
      ...screenFiles(join(SRC, 'pages')),
      ...screenFiles(join(SRC, 'components')),
    ];
    expect(files.length).toBeGreaterThan(20);
    const findings = files.flatMap((path) =>
      untranslatedText(relative(SRC, path), readFileSync(path, 'utf8')),
    );
    expect(findings).toEqual([]);
  });
});
