import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

// The nginx lines an operator includes where the HTTPS front serves portal files.
export const FRONT_HEADERS_FILE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '..',
  'nginx',
  'portal-headers.conf',
);

const ADD_HEADER = /^add_header ([A-Za-z][A-Za-z0-9-]*) "([^"\\]*)" always;$/;

// Reads the front's header lines as [name, value] pairs, in file order. Every
// line that is not blank or a comment must be one add_header line with a
// quoted value and `always`, so error pages carry the headers too.
export function parseFrontHeaders(text) {
  const headers = [];
  const seen = new Set();
  text.split('\n').forEach((raw, index) => {
    const line = raw.trim();
    if (line === '' || line.startsWith('#')) return;
    const match = ADD_HEADER.exec(line);
    if (!match) {
      throw new Error(`line ${index + 1} is not an add_header line: ${line}`);
    }
    const name = match[1].toLowerCase();
    if (seen.has(name)) {
      throw new Error(`line ${index + 1} repeats the ${match[1]} header`);
    }
    seen.add(name);
    headers.push([match[1], match[2]]);
  });
  return headers;
}

export function readFrontHeaders(file = FRONT_HEADERS_FILE) {
  return parseFrontHeaders(fs.readFileSync(file, 'utf8'));
}

// Splits a Content-Security-Policy value into directive name -> source list.
export function cspDirectives(value) {
  const directives = new Map();
  for (const part of value.split(';')) {
    const [name, ...sources] = part.trim().split(/\s+/);
    if (!name) continue;
    if (directives.has(name)) throw new Error(`directive ${name} appears twice`);
    directives.set(name, sources);
  }
  return directives;
}
