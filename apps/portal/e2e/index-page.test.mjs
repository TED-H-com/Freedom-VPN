import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

const PORTAL_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

function indexHtml() {
  return fs.readFileSync(path.join(PORTAL_DIR, 'index.html'), 'utf8');
}

// The portal is built by its script. A browser with scripts turned off would
// otherwise show an empty page, so the page says what is needed in both of
// the portal's languages, each marked with its language for screen readers.
test('TestPortalFront_PageWithoutScriptsSaysWhatIsNeeded', () => {
  const html = indexHtml();
  const blocks = [...html.matchAll(/<noscript>([\s\S]*?)<\/noscript>/g)];
  assert.equal(blocks.length, 1, 'index.html has one noscript block');
  const body = blocks[0][1];
  assert.ok(
    html.indexOf('<noscript>') < html.indexOf('<div id="root">'),
    'the message comes before the portal root, so it reads first',
  );
  const paragraphs = [...body.matchAll(/<p lang="([^"]+)">([^<]+)<\/p>/g)].map(
    ([, lang, text]) => ({
      lang,
      text: text.trim(),
    }),
  );
  assert.deepEqual(
    paragraphs.map((p) => p.lang),
    ['zh-TW', 'en'],
    'one paragraph in each portal language, the page language first',
  );
  for (const { lang, text } of paragraphs) {
    assert.match(text, /JavaScript/, `${lang} message names JavaScript`);
  }
  assert.match(
    paragraphs[1].text,
    /reload/,
    'the English message says to reload the page',
  );
  assert.match(
    paragraphs[0].text,
    /重新整理/,
    'the Chinese message says to reload the page',
  );
  assert.doesNotMatch(body, /<(?!\/?p\b)[a-z]/i, 'the block holds only plain paragraphs');
});
