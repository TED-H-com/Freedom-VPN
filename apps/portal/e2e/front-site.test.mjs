import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { HOME_ICONS } from '../home-icons.mjs';
import { readFrontHeaders } from './front-headers.mjs';
import {
  FRONT_HEADERS_INCLUDE,
  directiveArgs,
  locationHeaders,
  parseFrontSite,
  readFrontSite,
  resolveFront,
  selectLocation,
} from './front-site.mjs';

const PORTAL_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const KEEP = 'public, max-age=31536000, immutable';

// A built portal as Vite writes it: hashed files under /assets/, the public
// folder's files at the top, and index.html.
const BUILT_FILES = new Set([
  '/index.html',
  '/favicon.svg',
  '/assets/index-3f9a1c2b.js',
  '/assets/index-7d41e0aa.css',
]);
const BUILT_DIRS = new Set(['/', '/assets/']);
const builtExists = (uri) => ({ file: BUILT_FILES.has(uri), dir: BUILT_DIRS.has(uri) });

function serve(uri) {
  return resolveFront(readFrontSite(), uri, builtExists);
}

function headerValue(answer, name) {
  return answer.headers.find(([n]) => n.toLowerCase() === name.toLowerCase())?.[1];
}

test('TestSEC01_FrontSiteProxiesControlRoutesUntouched', () => {
  const site = readFrontSite();
  const proxies = site.locations.filter((l) => directiveArgs(l.directives, 'proxy_pass'));
  assert.equal(proxies.length, 1);
  const [proxy] = proxies;
  assert.equal(proxy.modifier, '~');
  assert.equal(proxy.pattern, '^/(api/|auth/|readyz$|healthz$)');
  assert.deepEqual(directiveArgs(proxy.directives, 'proxy_pass'), [
    'https://127.0.0.1:8443',
  ]);
  assert.deepEqual(directiveArgs(proxy.directives, 'proxy_ssl_verify'), ['on']);
  // Control sends its own headers, including no-store, on its routes.
  for (const name of ['include', 'add_header', 'try_files']) {
    assert.equal(
      proxy.directives.some((d) => d.name === name),
      false,
      `the proxy location has no ${name}`,
    );
  }
  for (const uri of ['/api/v1/members/me', '/auth/login', '/readyz', '/healthz']) {
    assert.equal(selectLocation(site.locations, uri), proxy, uri);
    assert.equal(serve(uri).proxied, true, uri);
  }
  for (const uri of ['/healthz/extra', '/apiary', '/authors', '/member/api/']) {
    assert.notEqual(selectLocation(site.locations, uri), proxy, uri);
  }
});

test('TestSEC01_EveryFrontLocationThatServesFilesSendsTheProtections', () => {
  const site = readFrontSite();
  const fileLocations = site.locations.filter(
    (l) => !directiveArgs(l.directives, 'proxy_pass'),
  );
  assert.deepEqual(
    fileLocations.map((l) => `${l.modifier} ${l.pattern}`.trim()),
    ['= /index.html', '/assets/', '/'],
  );
  const expected = readFrontHeaders();
  for (const location of fileLocations) {
    const includes = location.directives.filter((d) => d.name === 'include');
    assert.deepEqual(
      includes.map((d) => d.args),
      [[FRONT_HEADERS_INCLUDE]],
      `${location.pattern} includes the front headers once`,
    );
    const sent = locationHeaders(location);
    for (const [name, value] of expected) {
      assert.ok(
        sent.some((h) => h.name === name && h.value === value && h.always),
        `${location.pattern} sends ${name} on every status`,
      );
    }
  }
  // Every answer for a portal path, a 404 included, carries the protections.
  for (const uri of [
    '/',
    '/member/billing',
    '/assets/index-3f9a1c2b.js',
    '/assets/gone.js',
  ]) {
    const answer = serve(uri);
    for (const [name, value] of expected) {
      assert.equal(headerValue(answer, name), value, `${uri} ${name}`);
    }
  }
});

test('TestPortalFront_PagesAreAskedForAgainAndBuiltFilesAreKept', () => {
  for (const uri of [
    '/',
    '/index.html',
    '/member/billing',
    '/admin/nodes/abc',
    '/favicon.svg',
  ]) {
    const answer = serve(uri);
    assert.equal(answer.status, 200, uri);
    assert.equal(headerValue(answer, 'Cache-Control'), 'no-cache', uri);
  }
  assert.equal(serve('/').file, '/index.html');
  assert.equal(serve('/member/billing').file, '/index.html');
  assert.equal(serve('/member/billing').location.modifier, '=');
  assert.equal(serve('/favicon.svg').file, '/favicon.svg');

  for (const uri of ['/assets/index-3f9a1c2b.js', '/assets/index-7d41e0aa.css']) {
    const answer = serve(uri);
    assert.equal(answer.status, 200, uri);
    assert.equal(answer.file, uri);
    assert.equal(headerValue(answer, 'Cache-Control'), KEEP, uri);
  }
});

test('TestPortalFront_PublicFilesAreServedAsThemselves', () => {
  // The public folder's files and the home-screen icons the build draws
  // (home-icons.mjs) keep their names, so the front serves each one as
  // itself, asked for again like the page, never as index.html. The build
  // leaves the mock service worker out.
  const names = [
    ...fs
      .readdirSync(path.join(PORTAL_DIR, 'public'))
      .filter((name) => name !== 'mockServiceWorker.js'),
    ...HOME_ICONS.map((icon) => icon.fileName),
  ];
  assert.ok(names.includes('favicon.svg'));
  assert.ok(names.includes('manifest.webmanifest'));
  assert.ok(names.includes('apple-touch-icon.png'));
  const site = readFrontSite();
  for (const name of names) {
    const uri = `/${name}`;
    const exists = (u) => ({
      file: u === uri || BUILT_FILES.has(u),
      dir: BUILT_DIRS.has(u),
    });
    const answer = resolveFront(site, uri, exists);
    assert.equal(answer.status, 200, uri);
    assert.equal(answer.file, uri, uri);
    assert.equal(answer.proxied, undefined, uri);
    assert.equal(headerValue(answer, 'Cache-Control'), 'no-cache', uri);
  }
});

test('TestPortalFront_MissingBuiltFileIsNotFoundAndNotKept', () => {
  // A page left open from an older release asks for a file the new release
  // does not have. It gets an error, never index.html, and the error is not
  // kept for a year.
  for (const uri of ['/assets/index-0ld0ld00.js', '/assets/', '/assets/nested/x.css']) {
    const answer = serve(uri);
    assert.equal(answer.status, 404, uri);
    assert.equal(answer.file, undefined, uri);
    assert.equal(headerValue(answer, 'Cache-Control'), undefined, uri);
  }
  const keepLine = readFrontSite()
    .locations.find((l) => l.pattern === '/assets/')
    .directives.find((d) => d.name === 'add_header' && d.args[0] === 'Cache-Control');
  assert.deepEqual(keepLine.args, ['Cache-Control', KEEP]);
});

test('TestPortalFront_BuiltFileNamesChangeWithEveryRelease', () => {
  // The year-long cache is safe only while Vite names each file under
  // /assets/ after its content. Vite does that unless the build output names
  // are set, and the public folder copies its files unrenamed, so neither may
  // put a file under /assets/.
  const viteConfig = fs.readFileSync(path.join(PORTAL_DIR, 'vite.config.ts'), 'utf8');
  for (const setting of [
    'assetsDir',
    'entryFileNames',
    'chunkFileNames',
    'assetFileNames',
    'outDir',
  ]) {
    assert.equal(viteConfig.includes(setting), false, `vite.config.ts sets ${setting}`);
  }
  assert.equal(fs.existsSync(path.join(PORTAL_DIR, 'public', 'assets')), false);
  const indexHtml = fs.readFileSync(path.join(PORTAL_DIR, 'index.html'), 'utf8');
  assert.equal(
    indexHtml.includes('/assets/'),
    false,
    'index.html names no file under /assets/',
  );
});

test('TestSEC02_FrontLogsNoAddressesPathsOrQueries', () => {
  const site = readFrontSite();
  const formats = site.top.filter((d) => d.name === 'log_format');
  assert.equal(formats.length, 1);
  const [name, ...parts] = formats[0].args;
  assert.equal(name, 'fvpn_safe');
  const format = parts.join(' ');
  assert.deepEqual(directiveArgs(site.server, 'error_log'), ['/dev/null']);
  for (const { directives } of site.locations) {
    for (const name of ['error_log', 'access_log']) {
      assert.equal(directiveArgs(directives, name), undefined);
    }
  }
  assert.equal(format, '$server_name $request_method $status $upstream_status');
  // Model a failed callback using only the variables allowed in this format.
  const callback = '/auth/callback?code=example&state=example';
  assert.equal(serve(callback).proxied, true);
  const variables = {
    server_name: 'vpn.example.com',
    request_method: 'GET',
    status: '502',
    upstream_status: '502',
    request: `GET ${callback} HTTP/1.1`,
    request_uri: callback,
    remote_addr: '192.0.2.1',
  };
  assert.equal(
    format.replace(/\$(\w+)/g, (_, key) => variables[key]),
    'vpn.example.com GET 502 502',
  );
  assert.deepEqual(directiveArgs(site.server, 'access_log'), [
    '/var/log/nginx/fvpn-portal.log',
    'fvpn_safe',
  ]);
  assert.deepEqual(directiveArgs(site.server, 'root'), ['/srv/fvpn-portal']);
  assert.deepEqual(directiveArgs(site.server, 'index'), ['index.html']);
  assert.deepEqual(directiveArgs(site.server, 'listen'), ['443', 'ssl']);
  assert.deepEqual(directiveArgs(site.server, 'client_max_body_size'), ['4m']);
  assert.equal(
    site.server.some((d) => d.name === 'add_header' || d.name === 'include'),
    false,
    'no header is set for the whole server, so control routes keep their own',
  );
});

test('TestPortalFront_SiteParserRefusesWhatItCannotRead', () => {
  assert.throws(
    () => parseFrontSite('server { location / { try_files $uri =404;'),
    /never/,
  );
  assert.throws(() => parseFrontSite('server { }\nserver { }'), /one server block/);
  assert.throws(
    () => parseFrontSite('server { location / { location /x { } } }'),
    /holds another/,
  );
  assert.throws(() => parseFrontSite('server { location = / /x { } }'), /3 arguments/);
  assert.throws(() => parseFrontSite('}'), /not open/);
  assert.throws(() => parseFrontSite('server { add_header X "a }'), /never closes/);
  const site = parseFrontSite(
    'server { # a comment with { and ;\n location / { include /etc/other.conf; } }',
  );
  assert.equal(site.locations.length, 1);
  assert.throws(() => locationHeaders(site.locations[0]), /includes \/etc\/other.conf/);
  const twice = parseFrontSite(
    `server { location / { include ${FRONT_HEADERS_INCLUDE}; add_header x-frame-options "DENY" always; } }`,
  );
  assert.throws(() => locationHeaders(twice.locations[0]), /x-frame-options twice/);
  const loop = parseFrontSite('server { location / { try_files $uri /loop; } }');
  assert.throws(
    () => resolveFront(loop, '/x', () => ({ file: false, dir: false })),
    /more than ten/,
  );
});
