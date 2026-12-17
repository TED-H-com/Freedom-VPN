import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { FRONT_HEADERS_FILE, parseFrontHeaders } from './front-headers.mjs';

// The nginx server block an operator installs as the portal's HTTPS front.
export const FRONT_SITE_FILE = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '..',
  'nginx',
  'portal-site.conf',
);

// Where portal-site.conf expects the operator to copy portal-headers.conf.
export const FRONT_HEADERS_INCLUDE = '/etc/nginx/snippets/fvpn-portal-headers.conf';

// The statuses nginx adds a header to when the add_header line has no `always`.
const PLAIN_ADD_HEADER_STATUSES = new Set([
  200, 201, 204, 206, 301, 302, 303, 304, 307, 308,
]);

// Splits nginx configuration text into words, quoted strings and the
// punctuation `{`, `}` and `;`. A `#` outside quotes starts a comment.
function tokenize(text) {
  const tokens = [];
  let i = 0;
  let line = 1;
  while (i < text.length) {
    const ch = text[i];
    if (ch === '\n') {
      line += 1;
      i += 1;
    } else if (/\s/.test(ch)) {
      i += 1;
    } else if (ch === '#') {
      while (i < text.length && text[i] !== '\n') i += 1;
    } else if (ch === '{' || ch === '}' || ch === ';') {
      tokens.push({ text: ch, punct: true, line });
      i += 1;
    } else if (ch === '"' || ch === "'") {
      const end = text.indexOf(ch, i + 1);
      if (end < 0) throw new Error(`line ${line} opens a quote that never closes`);
      const value = text.slice(i + 1, end);
      if (value.includes('\n')) throw new Error(`line ${line} has a quote across lines`);
      tokens.push({ text: value, punct: false, line });
      i = end + 1;
    } else {
      let end = i;
      while (end < text.length && !/[\s{};#"']/.test(text[end])) end += 1;
      tokens.push({ text: text.slice(i, end), punct: false, line });
      i = end;
    }
  }
  return tokens;
}

// Reads nginx configuration text as a list of directives. Each directive has a
// name, its arguments, the line it starts on and, for a block, its children.
export function parseNginx(text) {
  const tokens = tokenize(text);
  let at = 0;
  function readBlock(depth) {
    const directives = [];
    while (at < tokens.length) {
      const token = tokens[at];
      if (token.punct && token.text === '}') {
        if (depth === 0)
          throw new Error(`line ${token.line} closes a block that is not open`);
        at += 1;
        return directives;
      }
      if (token.punct) throw new Error(`line ${token.line} has a stray ${token.text}`);
      const directive = { name: token.text, args: [], line: token.line };
      at += 1;
      for (;;) {
        const next = tokens[at];
        if (!next)
          throw new Error(`the ${directive.name} on line ${directive.line} never ends`);
        at += 1;
        if (!next.punct) {
          directive.args.push(next.text);
        } else if (next.text === ';') {
          break;
        } else if (next.text === '{') {
          directive.children = readBlock(depth + 1);
          break;
        } else {
          throw new Error(`line ${next.line} closes a block inside ${directive.name}`);
        }
      }
      directives.push(directive);
    }
    if (depth > 0) throw new Error('a block is never closed');
    return directives;
  }
  return readBlock(0);
}

// Reads the front's server block and its locations. A location's modifier is
// '' for a plain prefix, or one of =, ^~, ~ and ~*.
export function parseFrontSite(text) {
  const top = parseNginx(text);
  const servers = top.filter((d) => d.name === 'server');
  if (servers.length !== 1)
    throw new Error(`expected one server block, found ${servers.length}`);
  const server = servers[0].children;
  const locations = server
    .filter((d) => d.name === 'location')
    .map((d) => {
      const [first, second] = d.args;
      const hasModifier = d.args.length === 2;
      if (d.args.length < 1 || d.args.length > 2) {
        throw new Error(`the location on line ${d.line} has ${d.args.length} arguments`);
      }
      const modifier = hasModifier ? first : '';
      if (!['', '=', '^~', '~', '~*'].includes(modifier)) {
        throw new Error(`the location on line ${d.line} has modifier ${modifier}`);
      }
      if ((d.children ?? []).some((c) => c.name === 'location')) {
        throw new Error(`the location on line ${d.line} holds another location`);
      }
      return {
        modifier,
        pattern: hasModifier ? second : first,
        line: d.line,
        directives: d.children ?? [],
      };
    });
  return { top, server, locations };
}

export function readFrontSite(file = FRONT_SITE_FILE) {
  return parseFrontSite(fs.readFileSync(file, 'utf8'));
}

// Returns the arguments of a directive that appears once, or undefined.
export function directiveArgs(directives, name) {
  const found = directives.filter((d) => d.name === name);
  if (found.length > 1) throw new Error(`${name} appears ${found.length} times`);
  return found[0]?.args;
}

// Picks the location nginx uses for a URI: an exact (=) match, else the
// longest prefix if it is ^~, else the first regular expression that
// matches, else the longest prefix.
export function selectLocation(locations, uri) {
  const exact = locations.find((l) => l.modifier === '=' && l.pattern === uri);
  if (exact) return exact;
  let longest;
  for (const l of locations) {
    if ((l.modifier === '' || l.modifier === '^~') && uri.startsWith(l.pattern)) {
      if (!longest || l.pattern.length > longest.pattern.length) longest = l;
    }
  }
  if (longest?.modifier === '^~') return longest;
  for (const l of locations) {
    if (l.modifier === '~' && new RegExp(l.pattern).test(uri)) return l;
    if (l.modifier === '~*' && new RegExp(l.pattern, 'i').test(uri)) return l;
  }
  return longest;
}

// The headers a location adds, in order, with whether each is sent on every
// status. The front headers file is the only include a location may hold.
export function locationHeaders(
  location,
  headersText = fs.readFileSync(FRONT_HEADERS_FILE, 'utf8'),
) {
  const headers = [];
  for (const d of location.directives) {
    if (d.name === 'include') {
      if (d.args.length !== 1 || d.args[0] !== FRONT_HEADERS_INCLUDE) {
        throw new Error(`line ${d.line} includes ${d.args.join(' ')}`);
      }
      for (const [name, value] of parseFrontHeaders(headersText)) {
        headers.push({ name, value, always: true });
      }
    } else if (d.name === 'add_header') {
      const [name, value, flag, ...rest] = d.args;
      if (
        !name ||
        value === undefined ||
        rest.length > 0 ||
        (flag !== undefined && flag !== 'always')
      ) {
        throw new Error(`line ${d.line} is not an add_header with a name and a value`);
      }
      headers.push({ name, value, always: flag === 'always' });
    }
  }
  const names = headers.map((h) => h.name.toLowerCase());
  const repeated = names.find((n, i) => names.indexOf(n) !== i);
  if (repeated)
    throw new Error(`the location on line ${location.line} sets ${repeated} twice`);
  return headers;
}

// Works out what the front answers for a URI the way nginx does for these
// locations: try_files checks each candidate in turn, a directory candidate
// serves its index.html, a last `=NNN` is that status, and any other last
// candidate is an internal redirect that picks its location again. `exists`
// answers { file, dir } for a URI under the front's root.
export function resolveFront(site, uri, exists, headersText) {
  let current = uri;
  for (let hops = 0; hops < 10; hops += 1) {
    const location = selectLocation(site.locations, current);
    if (!location) return { status: 404, headers: [], location: undefined };
    if (directiveArgs(location.directives, 'proxy_pass')) {
      return { proxied: true, location };
    }
    const tryFiles = directiveArgs(location.directives, 'try_files');
    if (!tryFiles || tryFiles.length < 2) {
      throw new Error(
        `the location on line ${location.line} serves files without try_files`,
      );
    }
    const added = locationHeaders(location, headersText);
    const respond = (status, file) => ({
      status,
      file,
      location,
      headers: added
        .filter((h) => h.always || PLAIN_ADD_HEADER_STATUSES.has(status))
        .map((h) => [h.name, h.value]),
    });
    let next;
    for (const candidate of tryFiles.slice(0, -1)) {
      const expanded = candidate.replaceAll('$uri', current);
      if (expanded.endsWith('/')) {
        if (exists(expanded).dir) {
          next = path.posix.join(expanded, 'index.html');
          break;
        }
      } else if (exists(expanded).file) {
        return respond(200, expanded);
      }
    }
    if (next === undefined) {
      const last = tryFiles[tryFiles.length - 1];
      const code = /^=(\d{3})$/.exec(last);
      if (code) return respond(Number(code[1]));
      next = last.replaceAll('$uri', current);
    }
    current = next;
  }
  throw new Error(`${uri} redirects inside the front more than ten times`);
}
