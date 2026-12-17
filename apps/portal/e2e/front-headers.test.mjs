import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import {
  FRONT_HEADERS_FILE,
  cspDirectives,
  parseFrontHeaders,
  readFrontHeaders,
} from './front-headers.mjs';

const PORTAL_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

function header(name) {
  const found = readFrontHeaders().find(([n]) => n.toLowerCase() === name.toLowerCase());
  assert.ok(found, `${path.relative(PORTAL_DIR, FRONT_HEADERS_FILE)} sets ${name}`);
  return found[1];
}

test('TestSEC01_FrontHeaderFileHasOnlyAlwaysAddHeaderLines', () => {
  const names = readFrontHeaders()
    .map(([name]) => name)
    .sort();
  assert.deepEqual(names, [
    'Content-Security-Policy',
    'Referrer-Policy',
    'Strict-Transport-Security',
    'X-Content-Type-Options',
    'X-Frame-Options',
  ]);
  assert.throws(() => parseFrontHeaders('add_header X-Frame-Options "DENY";'), /line 1/);
  assert.throws(
    () => parseFrontHeaders('add_header X-Frame-Options DENY always;'),
    /line 1/,
  );
  assert.throws(
    () =>
      parseFrontHeaders(
        '# one\nadd_header X-Frame-Options "DENY" always;\nadd_header x-frame-options "DENY" always;',
      ),
    /line 3 repeats/,
  );
  assert.throws(() => parseFrontHeaders('server_tokens off;'), /not an add_header line/);
});

test('TestSEC01_FrontPolicyLoadsOnlyThePortalsOwnFiles', () => {
  const directives = cspDirectives(header('Content-Security-Policy'));
  assert.deepEqual(Object.fromEntries(directives), {
    'default-src': ["'self'"],
    'script-src': ["'self'"],
    'style-src': ["'self'"],
    'img-src': ["'self'"],
    'font-src': ["'self'"],
    'connect-src': ["'self'"],
    'object-src': ["'none'"],
    'base-uri': ["'none'"],
    'form-action': ["'self'"],
    'frame-ancestors': ["'none'"],
  });
  const loose = new Set([
    "'unsafe-inline'",
    "'unsafe-eval'",
    "'unsafe-hashes'",
    "'strict-dynamic'",
    '*',
    'data:',
    'blob:',
    'http:',
    'https:',
  ]);
  for (const [name, sources] of directives) {
    for (const source of sources) {
      assert.ok(!loose.has(source), `${name} does not allow ${source}`);
    }
  }
  assert.throws(() => cspDirectives("img-src 'self'; img-src data:"), /appears twice/);
});

test('TestSEC01_FrontSendsTheProtectionsControlSends', () => {
  // The same values control's API middleware sets on /api/v1/* and /auth/*.
  assert.equal(header('X-Content-Type-Options'), 'nosniff');
  assert.equal(header('X-Frame-Options'), 'DENY');
  assert.equal(header('Referrer-Policy'), 'no-referrer');
  assert.equal(header('Strict-Transport-Security'), 'max-age=31536000');
});

function sourceFiles(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      // Tests and the mock server never load in the production build.
      if (['__tests__', 'mocks', 'test'].includes(entry.name)) continue;
      out.push(...sourceFiles(full));
    } else if (/\.(ts|tsx|css)$/.test(entry.name) && !/\.test\.tsx?$/.test(entry.name)) {
      out.push(full);
    }
  }
  return out;
}

test('TestSEC01_PortalPageNeedsNothingThePolicyRefuses', () => {
  const html = fs.readFileSync(path.join(PORTAL_DIR, 'index.html'), 'utf8');
  const scripts = [...html.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)];
  assert.ok(scripts.length > 0, 'index.html loads the portal script');
  for (const [, attrs, body] of scripts) {
    assert.match(
      attrs,
      /\bsrc="\/[^/"]/,
      'every script is a file from the portal itself',
    );
    assert.equal(body.trim(), '', 'no script is written inline');
  }
  assert.doesNotMatch(
    html,
    /<style\b|\sstyle=|\son[a-z]+=/i,
    'no inline style or handler',
  );
  for (const [, href] of html.matchAll(/\bhref="([^"]*)"/g)) {
    assert.match(href, /^\/[^/]/, `${href} is a file from the portal itself`);
  }

  // Each of these would need 'unsafe-inline', 'unsafe-eval' or another origin.
  const refused = [
    /dangerouslySetInnerHTML/,
    /\b(inner|outer)HTML\b/,
    /insertAdjacentHTML/,
    /document\.write/,
    /\beval\(/,
    /new Function\(/,
    /setAttribute\(\s*['"]style['"]/,
    /\bcssText\b/,
    /javascript:/,
    /<style\b/,
    /<iframe\b/,
    /@import\b/,
    /url\(/,
    // Vite turns a small imported image or font into a data: address.
    /from\s+['"][^'"]+\.(svg|png|jpe?g|gif|webp|woff2?)['"]/,
  ];
  const files = sourceFiles(path.join(PORTAL_DIR, 'src'));
  assert.ok(files.length > 50, 'the portal sources were found');
  for (const file of files) {
    const text = fs.readFileSync(file, 'utf8');
    for (const pattern of refused) {
      assert.doesNotMatch(
        text,
        pattern,
        `${path.relative(PORTAL_DIR, file)} uses ${pattern}`,
      );
    }
  }
});
