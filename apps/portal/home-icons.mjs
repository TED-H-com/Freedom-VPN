// Draws the home-screen icons from the product mark (public/favicon.svg) as
// PNG files at build time, so the repository keeps the one drawing and no
// image files made from it. vite.config.ts adds them to every build and the
// dev server, and e2e/home-screen.test.mjs reads them back.
//
// The reader takes only what the mark uses: a viewBox at 0 0, rect, circle,
// and paths of straight lines along the axes (M, H, V and their relative
// forms) stroked with square corners and flat ends. Anything else stops the
// build, so a new drawing is never turned into a wrong icon.
import zlib from 'node:zlib';

// shape: 'rounded' draws the mark as the tab shows it, with clear corners.
// 'square' fills the square to its edges, since a phone rounds the icon
// itself and an iPhone draws clear pixels black. 'maskable' also fills the
// square and draws the mark at 0.9 of its size, so it stays inside the
// circle (0.4 of the width from the centre) a phone may cut out.
export const HOME_ICONS = [
  { fileName: 'icon-192.png', size: 192, shape: 'rounded', purpose: 'any' },
  { fileName: 'icon-512.png', size: 512, shape: 'rounded', purpose: 'any' },
  {
    fileName: 'icon-maskable-512.png',
    size: 512,
    shape: 'maskable',
    purpose: 'maskable',
  },
  { fileName: 'apple-touch-icon.png', size: 180, shape: 'square', purpose: 'apple' },
];

const MASKABLE_SCALE = 0.9;
const SAMPLES = 4;

function attributes(text) {
  const out = {};
  for (const [, name, value] of text.matchAll(/([\w-]+)="([^"]*)"/g)) out[name] = value;
  return out;
}

function only(attrs, allowed, element) {
  for (const name of Object.keys(attrs)) {
    if (!allowed.includes(name)) throw new Error(`mark: ${element} ${name} is not drawn`);
  }
}

function number(value, what) {
  const n = Number(value);
  if (value === undefined || value === '' || !Number.isFinite(n)) {
    throw new Error(`mark: ${what} is not a number`);
  }
  return n;
}

function colour(value) {
  const short = /^#([0-9a-f])([0-9a-f])([0-9a-f])$/i.exec(value ?? '');
  const long = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(value ?? '');
  if (short) return short.slice(1).map((h) => parseInt(h + h, 16));
  if (long) return long.slice(1).map((h) => parseInt(h, 16));
  throw new Error(`mark: colour ${value} is not #rgb or #rrggbb`);
}

// A path of straight lines along the axes, stroked with flat ends and square
// corners, is a set of rectangles: each line widened by half the stroke on
// both sides, and lengthened by the same at an end that meets another line.
function strokeRects(d, width) {
  const tokens = d.match(/[MmHhVv]|-?\d*\.?\d+(?:e-?\d+)?/g) ?? [];
  if (tokens.join('') !== d.replace(/[\s,]+/g, '')) {
    throw new Error(`mark: path ${d} uses more than M, H and V`);
  }
  const lines = [];
  let points = [];
  let x = 0;
  let y = 0;
  for (let i = 0; i < tokens.length; ) {
    const command = tokens[i++];
    if (!/^[MmHhVv]$/.test(command)) throw new Error(`mark: path ${d} is not M, H or V`);
    if (command === 'M' || command === 'm') {
      const nx = number(tokens[i++], 'path x');
      const ny = number(tokens[i++], 'path y');
      x = command === 'M' ? nx : x + nx;
      y = command === 'M' ? ny : y + ny;
      points = [[x, y]];
      lines.push(points);
      continue;
    }
    if (points.length === 0) throw new Error(`mark: path ${d} draws before M`);
    const n = number(tokens[i++], 'path length');
    if (command === 'H') x = n;
    if (command === 'h') x += n;
    if (command === 'V') y = n;
    if (command === 'v') y += n;
    points.push([x, y]);
  }
  const half = width / 2;
  const rects = [];
  for (const line of lines) {
    for (let i = 1; i < line.length; i++) {
      const [x0, y0] = line[i - 1];
      const [x1, y1] = line[i];
      const before = i > 1 ? half : 0;
      const after = i < line.length - 1 ? half : 0;
      const dx = Math.sign(x1 - x0);
      const dy = Math.sign(y1 - y0);
      if (dx === 0 && dy === 0) throw new Error(`mark: path ${d} has an empty line`);
      if (i < line.length - 1) {
        const [x2, y2] = line[i + 1];
        if (Math.sign(x2 - x1) === -dx && Math.sign(y2 - y1) === -dy) {
          throw new Error(`mark: path ${d} turns back on itself`);
        }
      }
      const ax = x0 - dx * before;
      const ay = y0 - dy * before;
      const bx = x1 + dx * after;
      const by = y1 + dy * after;
      rects.push({
        x0: Math.min(ax, bx) - (dx === 0 ? half : 0),
        x1: Math.max(ax, bx) + (dx === 0 ? half : 0),
        y0: Math.min(ay, by) - (dy === 0 ? half : 0),
        y1: Math.max(ay, by) + (dy === 0 ? half : 0),
      });
    }
  }
  return rects;
}

// Reads the mark into its size and its shapes, in the order they are drawn.
export function readMark(svg) {
  const root = /^\s*<svg\b([^>]*)>([\s\S]*)<\/svg>\s*$/.exec(svg);
  if (!root) throw new Error('mark: not one svg element');
  const rootAttrs = attributes(root[1]);
  only(rootAttrs, ['xmlns', 'viewBox', 'fill'], 'svg');
  const box = (rootAttrs.viewBox ?? '').trim().split(/\s+/).map(Number);
  if (
    box.length !== 4 ||
    box[0] !== 0 ||
    box[1] !== 0 ||
    !(box[2] > 0) ||
    !(box[3] > 0)
  ) {
    throw new Error('mark: viewBox is not 0 0 width height');
  }
  if (rootAttrs.fill !== undefined && rootAttrs.fill !== 'none') {
    throw new Error('mark: svg fill is drawn');
  }
  const [, , width, height] = box;
  const shapes = [];
  const body = root[2].replace(/<(\w+)\b([^>]*)\/>/g, (_, element, text) => {
    const attrs = attributes(text);
    if (element === 'rect') {
      only(attrs, ['x', 'y', 'width', 'height', 'rx', 'fill'], 'rect');
      shapes.push({
        kind: 'rect',
        x: number(attrs.x ?? '0', 'rect x'),
        y: number(attrs.y ?? '0', 'rect y'),
        width: number(attrs.width, 'rect width'),
        height: number(attrs.height, 'rect height'),
        rx: number(attrs.rx ?? '0', 'rect rx'),
        colour: colour(attrs.fill),
      });
    } else if (element === 'circle') {
      only(attrs, ['cx', 'cy', 'r', 'fill'], 'circle');
      shapes.push({
        kind: 'circle',
        cx: number(attrs.cx, 'circle cx'),
        cy: number(attrs.cy, 'circle cy'),
        r: number(attrs.r, 'circle r'),
        colour: colour(attrs.fill),
      });
    } else if (element === 'path') {
      only(attrs, ['d', 'stroke', 'stroke-width'], 'path');
      shapes.push({
        kind: 'rects',
        rects: strokeRects(
          attrs.d ?? '',
          number(attrs['stroke-width'] ?? '1', 'stroke-width'),
        ),
        colour: colour(attrs.stroke),
      });
    } else {
      throw new Error(`mark: ${element} is not drawn`);
    }
    return '';
  });
  if (body.trim() !== '') throw new Error('mark: has content that is not drawn');
  if (shapes.length === 0) throw new Error('mark: draws nothing');
  return { width, height, shapes };
}

function inside(shape, x, y) {
  if (shape.kind === 'circle') {
    return (x - shape.cx) ** 2 + (y - shape.cy) ** 2 <= shape.r ** 2;
  }
  if (shape.kind === 'rects') {
    return shape.rects.some((r) => x >= r.x0 && x <= r.x1 && y >= r.y0 && y <= r.y1);
  }
  const { x: left, y: top, width, height } = shape;
  if (x < left || x > left + width || y < top || y > top + height) return false;
  const rx = Math.min(shape.rx, width / 2, height / 2);
  const cx = Math.min(Math.max(x, left + rx), left + width - rx);
  const cy = Math.min(Math.max(y, top + rx), top + height - rx);
  return (x - cx) ** 2 + (y - cy) ** 2 <= rx ** 2;
}

// Draws one icon as RGBA rows, each sample taking the colour of the last
// shape that covers it.
function pixels(mark, size, shape) {
  const [background, ...marks] = mark.shapes;
  const full = shape !== 'rounded';
  if (full) {
    const covers =
      background.kind === 'rect' &&
      background.x === 0 &&
      background.y === 0 &&
      background.width === mark.width &&
      background.height === mark.height;
    if (!covers) throw new Error('mark: first shape is not the whole square to fill');
  }
  const scale = shape === 'maskable' ? MASKABLE_SCALE : 1;
  const cx = mark.width / 2;
  const cy = mark.height / 2;
  const rows = Buffer.alloc(size * (size * 4 + 1));
  let offset = 0;
  for (let py = 0; py < size; py++) {
    rows[offset++] = 0;
    for (let px = 0; px < size; px++) {
      let covered = 0;
      const sum = [0, 0, 0];
      for (let sy = 0; sy < SAMPLES; sy++) {
        for (let sx = 0; sx < SAMPLES; sx++) {
          const x = ((px + (sx + 0.5) / SAMPLES) * mark.width) / size;
          const y = ((py + (sy + 0.5) / SAMPLES) * mark.height) / size;
          const mx = cx + (x - cx) / scale;
          const my = cy + (y - cy) / scale;
          let paint = null;
          for (let i = marks.length - 1; i >= 0 && !paint; i--) {
            if (inside(marks[i], mx, my)) paint = marks[i].colour;
          }
          if (!paint && (full || inside(background, x, y))) paint = background.colour;
          if (!paint) continue;
          covered++;
          for (let c = 0; c < 3; c++) sum[c] += paint[c];
        }
      }
      for (let c = 0; c < 3; c++)
        rows[offset++] = covered ? Math.round(sum[c] / covered) : 0;
      rows[offset++] = Math.round((255 * covered) / (SAMPLES * SAMPLES));
    }
  }
  return rows;
}

function chunk(kind, data) {
  const head = Buffer.alloc(4);
  head.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(kind, 'latin1'), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(zlib.crc32(body));
  return Buffer.concat([head, body, crc]);
}

// Draws one entry of HOME_ICONS from the mark's SVG text as PNG bytes.
export function drawHomeIcon(svg, { size, shape }) {
  if (!['rounded', 'square', 'maskable'].includes(shape)) {
    throw new Error(`home icon: shape ${shape} is not drawn`);
  }
  if (!Number.isInteger(size) || size < 16 || size > 1024) {
    throw new Error(`home icon: size ${size} is not drawn`);
  }
  const mark = readMark(svg);
  const header = Buffer.alloc(13);
  header.writeUInt32BE(size, 0);
  header.writeUInt32BE(size, 4);
  header[8] = 8;
  header[9] = 6;
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    chunk('IHDR', header),
    chunk('IDAT', zlib.deflateSync(pixels(mark, size, shape), { level: 9 })),
    chunk('IEND', Buffer.alloc(0)),
  ]);
}
