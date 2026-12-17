import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import zlib from 'node:zlib';
import { HOME_ICONS, drawHomeIcon, readMark } from '../home-icons.mjs';
import { cspDirectives, readFrontHeaders } from './front-headers.mjs';

// A member can add the portal to a phone's home screen and open it like an
// app: the page names its manifest, the manifest names the portal and its
// icons, and each icon is the product mark from public/favicon.svg, drawn by
// home-icons.mjs in every build.

const PORTAL_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const PUBLIC_DIR = path.join(PORTAL_DIR, 'public');
const BLUE = [0x1d, 0x4e, 0xd8];
const WHITE = [0xff, 0xff, 0xff];

function read(name) {
  return fs.readFileSync(path.join(PORTAL_DIR, name), 'utf8');
}

function manifest() {
  return JSON.parse(
    fs.readFileSync(path.join(PUBLIC_DIR, 'manifest.webmanifest'), 'utf8'),
  );
}

function headOf(html) {
  return html.slice(0, html.indexOf('</head>'));
}

function drawn(fileName) {
  const icon = HOME_ICONS.find((i) => i.fileName === fileName);
  assert.ok(icon, `${fileName} is a drawn home-screen icon`);
  return {
    icon,
    png: decodePng(drawHomeIcon(read('public/favicon.svg'), icon), fileName),
  };
}

// Reads an 8-bit RGBA PNG into rows of [r, g, b, a] pixels.
function decodePng(buf, file) {
  assert.deepEqual([...buf.subarray(0, 8)], [137, 80, 78, 71, 13, 10, 26, 10], file);
  let offset = 8;
  let header;
  const data = [];
  while (offset < buf.length) {
    const length = buf.readUInt32BE(offset);
    const kind = buf.toString('latin1', offset + 4, offset + 8);
    const body = buf.subarray(offset + 8, offset + 8 + length);
    if (kind === 'IHDR') {
      header = {
        width: body.readUInt32BE(0),
        height: body.readUInt32BE(4),
        depth: body[8],
        colour: body[9],
        interlace: body[12],
      };
    } else if (kind === 'IDAT') {
      data.push(body);
    }
    offset += 12 + length;
  }
  assert.ok(header, `${file} has a header`);
  assert.equal(header.depth, 8, `${file} uses 8 bits a channel`);
  assert.equal(header.colour, 6, `${file} is RGBA`);
  assert.equal(header.interlace, 0, `${file} is not interlaced`);
  const raw = zlib.inflateSync(Buffer.concat(data));
  const stride = header.width * 4;
  const pixels = [];
  let previous = Buffer.alloc(stride);
  for (let y = 0; y < header.height; y++) {
    const start = y * (stride + 1);
    const filter = raw[start];
    const line = Buffer.from(raw.subarray(start + 1, start + 1 + stride));
    for (let i = 0; i < stride; i++) {
      const left = i >= 4 ? line[i - 4] : 0;
      const up = previous[i];
      const upLeft = i >= 4 ? previous[i - 4] : 0;
      let add = 0;
      if (filter === 1) add = left;
      else if (filter === 2) add = up;
      else if (filter === 3) add = (left + up) >> 1;
      else if (filter === 4) {
        const p = left + up - upLeft;
        const pa = Math.abs(p - left);
        const pb = Math.abs(p - up);
        const pc = Math.abs(p - upLeft);
        add = pa <= pb && pa <= pc ? left : pb <= pc ? up : upLeft;
      } else assert.equal(filter, 0, `${file} row ${y} filter`);
      line[i] = (line[i] + add) & 0xff;
    }
    const row = [];
    for (let x = 0; x < header.width; x++) row.push([...line.subarray(x * 4, x * 4 + 4)]);
    pixels.push(row);
    previous = line;
  }
  return { ...header, pixels };
}

// The pixel under a point of the mark's 32-unit drawing. A maskable icon
// draws the mark at 0.9 of its size about the centre.
function at(icon, x, y, scale = 1) {
  const px = Math.floor(((16 + (x - 16) * scale) * icon.width) / 32);
  const py = Math.floor(((16 + (y - 16) * scale) * icon.height) / 32);
  return icon.pixels[py][px];
}

const SAMPLES = {
  // Inside the mark's strokes and dots.
  white: [
    [9, 20],
    [16, 9],
    [14, 16],
    [24, 9],
    [20, 16],
  ],
  // The square around them.
  blue: [
    [16, 24],
    [14, 12.5],
    [26, 20],
    [4, 16],
  ],
};

test('TestPortalFront_PageNamesItsHomeScreenManifestAndColour', () => {
  const head = headOf(read('index.html'));
  const links = [...head.matchAll(/<link rel="manifest" href="([^"]+)" \/>/g)];
  assert.equal(links.length, 1, 'the head names one manifest');
  assert.equal(links[0][1], '/manifest.webmanifest');
  const touch = [...head.matchAll(/<link rel="apple-touch-icon" href="([^"]+)" \/>/g)];
  assert.deepEqual(
    touch.map((m) => m[1]),
    ['/apple-touch-icon.png'],
    'the head names one icon for an iPhone home screen',
  );
  const colours = [...head.matchAll(/<meta name="theme-color" content="([^"]+)" \/>/g)];
  assert.equal(colours.length, 1, 'the head names one browser bar colour');
  assert.equal(colours[0][1], manifest().theme_color);
  // The front's content policy lets the page read its own manifest and
  // icons, and nothing from elsewhere.
  const policy = readFrontHeaders().find(([name]) => name === 'Content-Security-Policy');
  const directives = cspDirectives(policy[1]);
  for (const kind of ['manifest-src', 'img-src']) {
    assert.deepEqual(
      directives.get(kind) ?? directives.get('default-src'),
      ["'self'"],
      kind,
    );
  }
});

test('TestPortalFront_ManifestOpensThePortalLikeAnApp', () => {
  const m = manifest();
  const title = /<title>([^<]+)<\/title>/.exec(read('index.html'));
  assert.equal(m.name, title?.[1], 'the app is named like the page');
  assert.ok(m.short_name.length <= 12, 'the name under the icon fits');
  assert.ok(m.name.startsWith(m.short_name));
  assert.equal(m.id, '/');
  assert.equal(m.start_url, '/', 'the app opens where the portal sends each person');
  assert.equal(m.scope, '/');
  assert.equal(m.display, 'standalone');
  // The browser bar matches the portal's own top bar, and the screen shown
  // while the app opens matches the page behind it.
  const styles = read('src/styles.css');
  const topBar = /\.top-bar \{[^}]*background: (#[0-9a-f]{6});/.exec(styles);
  assert.equal(m.theme_color, topBar?.[1]);
  const page = /^:root \{[^}]*--bg-page: (#[0-9a-f]{6});/m.exec(styles);
  assert.equal(m.background_color, page?.[1]);
});

test('TestPortalFront_EveryBuildDrawsTheManifestIcons', () => {
  const icons = manifest().icons;
  for (const icon of icons) {
    assert.ok(icon.src.startsWith('/') && !icon.src.startsWith('//'), icon.src);
    if (icon.type === 'image/svg+xml') {
      assert.equal(icon.src, '/favicon.svg', 'the drawn icon is the tab icon');
      assert.equal(icon.sizes, 'any');
      continue;
    }
    assert.equal(icon.type, 'image/png', icon.src);
    const { icon: entry, png } = drawn(icon.src.slice(1));
    assert.equal(icon.purpose, entry.purpose, icon.src);
    assert.equal(icon.sizes, `${png.width}x${png.height}`, icon.src);
  }
  const sizes = (purpose) =>
    icons
      .filter((i) => i.purpose === purpose && i.type === 'image/png')
      .map((i) => i.sizes);
  // Phones ask for these two sizes; a maskable icon fills the shape the
  // phone cuts out instead of sitting on a white disc.
  assert.deepEqual(sizes('any').sort(), ['192x192', '512x512']);
  assert.deepEqual(sizes('maskable'), ['512x512']);
  // An iPhone takes its icon from the page's own link instead.
  const touch = drawn('apple-touch-icon.png');
  assert.equal(touch.icon.shape, 'square');
  // Every build and the dev server draw them, and the repository holds no
  // copy that could drift from the mark.
  const viteConfig = read('vite.config.ts');
  assert.ok(
    viteConfig.includes("from './home-icons.mjs';"),
    'vite.config.ts reads the drawing',
  );
  assert.match(viteConfig, /plugins: \[[^\]]*homeScreenIcons\(\)[^\]]*\]/);
  for (const { fileName } of HOME_ICONS) {
    assert.equal(
      fs.existsSync(path.join(PUBLIC_DIR, fileName)),
      false,
      `public/${fileName}`,
    );
  }
});

test('TestPortalFront_HomeScreenIconsAreTheProductMark', () => {
  const favicon = read('public/favicon.svg');
  assert.ok(favicon.includes('fill="#1d4ed8"'), 'the mark is drawn on the same blue');
  for (const { fileName } of HOME_ICONS) {
    const { icon: entry, png: icon } = drawn(fileName);
    assert.equal(icon.width, entry.size, `${fileName} width`);
    assert.equal(icon.height, entry.size, `${fileName} height`);
    const scale = entry.shape === 'maskable' ? 0.9 : 1;
    for (const [x, y] of SAMPLES.white) {
      assert.deepEqual(
        at(icon, x, y, scale),
        [...WHITE, 255],
        `${fileName} at ${x},${y}`,
      );
    }
    for (const [x, y] of SAMPLES.blue) {
      assert.deepEqual(at(icon, x, y, scale), [...BLUE, 255], `${fileName} at ${x},${y}`);
    }
    if (entry.shape === 'rounded') {
      // Rounded like the tab icon, with clear corners.
      assert.equal(icon.pixels[0][0][3], 0, `${fileName} has a clear corner`);
    } else {
      // The phone rounds these itself, and an iPhone draws clear pixels
      // black, so they fill the square to its edges.
      for (const row of icon.pixels) {
        for (const pixel of row)
          assert.equal(pixel[3], 255, `${fileName} has no clear pixel`);
      }
    }
    if (entry.shape === 'maskable') {
      // Every white pixel lies inside the circle a phone always keeps.
      const centre = icon.width / 2;
      const safe = icon.width * 0.4;
      icon.pixels.forEach((row, y) =>
        row.forEach((pixel, x) => {
          if (pixel[0] !== BLUE[0] || pixel[1] !== BLUE[1] || pixel[2] !== BLUE[2]) {
            const r = Math.hypot(x + 0.5 - centre, y + 0.5 - centre);
            assert.ok(
              r <= safe,
              `${fileName} draws at ${x},${y} outside the safe circle`,
            );
          }
        }),
      );
    }
  }
});

test('TestPortalFront_HomeIconsStopOnADrawingTheyCannotRead', () => {
  // A new mark that uses more than the reader draws stops the build instead
  // of becoming a wrong icon.
  const wrap = (
    body,
  ) => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" fill="none">
  <rect width="32" height="32" rx="6" fill="#1d4ed8" />
  ${body}
</svg>`;
  assert.equal(readMark(read('public/favicon.svg')).shapes.length, 4);
  assert.equal(
    readMark(wrap('<path d="m9 24v-15h15" stroke="#fff" stroke-width="3" />')).shapes
      .length,
    2,
  );
  for (const [body, why] of [
    ['<ellipse cx="9" cy="9" rx="2" ry="1" fill="#fff" />', /ellipse is not drawn/],
    [
      '<path d="M9 24C9 9 24 9 24 9" stroke="#fff" stroke-width="3" />',
      /more than M, H and V/,
    ],
    ['<path d="M9 24L24 9" stroke="#fff" stroke-width="3" />', /more than M, H and V/],
    ['<path d="M9 9h10h-5" stroke="#fff" stroke-width="3" />', /turns back/],
    [
      '<path d="M9 24V9" stroke="#fff" stroke-width="3" stroke-linecap="round" />',
      /stroke-linecap is not drawn/,
    ],
    ['<circle cx="24" cy="9" r="2.5" fill="white" />', /not #rgb or #rrggbb/],
    ['<g><circle cx="24" cy="9" r="2.5" fill="#fff" /></g>', /not drawn/],
    ['<!-- note --><circle cx="24" cy="9" r="2.5" fill="#fff" />', /not drawn/],
  ]) {
    assert.throws(() => readMark(wrap(body)), why, body);
  }
  const notFull = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" fill="none">
  <circle cx="16" cy="16" r="16" fill="#1d4ed8" />
</svg>`;
  assert.throws(
    () => drawHomeIcon(notFull, { size: 180, shape: 'square' }),
    /whole square/,
  );
  assert.doesNotThrow(() => drawHomeIcon(notFull, { size: 32, shape: 'rounded' }));
});
