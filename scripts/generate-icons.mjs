import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';

const ASSETS_DIR = path.resolve(process.cwd(), 'assets');
fs.mkdirSync(ASSETS_DIR, { recursive: true });

// Minimal CRC32 implementation for PNG chunks
const CRC_TABLE = new Uint32Array(256);
for (let n = 0; n < 256; n++) {
  let c = n;
  for (let k = 0; k < 8; k++) {
    c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  }
  CRC_TABLE[n] = c >>> 0;
}

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const typeBuf = Buffer.from(type, 'ascii');
  const lenBuf = Buffer.alloc(4);
  lenBuf.writeUInt32BE(data.length, 0);
  const crcBuf = Buffer.alloc(4);
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
  return Buffer.concat([lenBuf, typeBuf, data, crcBuf]);
}

function encodePng(width, height, rgba) {
  const signature = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;

  const stride = width * 4;
  const raw = Buffer.alloc((stride + 1) * height);
  for (let y = 0; y < height; y++) {
    raw[y * (stride + 1)] = 0;
    rgba.copy(raw, y * (stride + 1) + 1, y * stride, (y + 1) * stride);
  }
  const idat = zlib.deflateSync(raw, { level: 9 });
  return Buffer.concat([signature, chunk('IHDR', ihdr), chunk('IDAT', idat), chunk('IEND', Buffer.alloc(0))]);
}

function createCanvas(size) {
  const buf = Buffer.alloc(size * size * 4, 0);

  function blendPixel(x, y, r, g, b, a) {
    if (x < 0 || y < 0 || x >= size || y >= size || a <= 0) return;
    const i = (y * size + x) * 4;
    const sa = Math.min(1, a);
    const da = buf[i + 3] / 255;
    const oa = sa + da * (1 - sa);
    if (oa <= 0) return;
    buf[i] = Math.round((r * sa + buf[i] * da * (1 - sa)) / oa);
    buf[i + 1] = Math.round((g * sa + buf[i + 1] * da * (1 - sa)) / oa);
    buf[i + 2] = Math.round((b * sa + buf[i + 2] * da * (1 - sa)) / oa);
    buf[i + 3] = Math.round(oa * 255);
  }

  function roundedRectSDF(px, py, cx, cy, hw, hh, radius) {
    const qx = Math.abs(px - cx) - hw + radius;
    const qy = Math.abs(py - cy) - hh + radius;
    const ox = Math.max(qx, 0);
    const oy = Math.max(qy, 0);
    return Math.hypot(ox, oy) + Math.min(Math.max(qx, qy), 0) - radius;
  }

  function drawRoundedRect(x, y, w, h, r, color) {
    const [cr, cg, cb, ca = 1] = color;
    const cx = x + w / 2;
    const cy = y + h / 2;
    const x0 = Math.max(0, Math.floor(x - 2));
    const x1 = Math.min(size - 1, Math.ceil(x + w + 2));
    const y0 = Math.max(0, Math.floor(y - 2));
    const y1 = Math.min(size - 1, Math.ceil(y + h + 2));
    for (let py = y0; py <= y1; py++) {
      for (let px = x0; px <= x1; px++) {
        const d = roundedRectSDF(px + 0.5, py + 0.5, cx, cy, w / 2, h / 2, r);
        const alpha = Math.max(0, Math.min(1, 0.5 - d)) * ca;
        if (alpha > 0) blendPixel(px, py, cr, cg, cb, alpha);
      }
    }
  }

  function drawCircle(cx, cy, r, color) {
    const [cr, cg, cb, ca = 1] = color;
    const x0 = Math.max(0, Math.floor(cx - r - 2));
    const x1 = Math.min(size - 1, Math.ceil(cx + r + 2));
    const y0 = Math.max(0, Math.floor(cy - r - 2));
    const y1 = Math.min(size - 1, Math.ceil(cy + r + 2));
    for (let py = y0; py <= y1; py++) {
      for (let px = x0; px <= x1; px++) {
        const d = Math.hypot(px + 0.5 - cx, py + 0.5 - cy) - r;
        const alpha = Math.max(0, Math.min(1, 0.5 - d)) * ca;
        if (alpha > 0) blendPixel(px, py, cr, cg, cb, alpha);
      }
    }
  }

  function drawRing(cx, cy, r, thickness, color) {
    const [cr, cg, cb, ca = 1] = color;
    const x0 = Math.max(0, Math.floor(cx - r - thickness - 2));
    const x1 = Math.min(size - 1, Math.ceil(cx + r + thickness + 2));
    const y0 = Math.max(0, Math.floor(cy - r - thickness - 2));
    const y1 = Math.min(size - 1, Math.ceil(cy + r + thickness + 2));
    for (let py = y0; py <= y1; py++) {
      for (let px = x0; px <= x1; px++) {
        const dist = Math.abs(Math.hypot(px + 0.5 - cx, py + 0.5 - cy) - r) - thickness / 2;
        const alpha = Math.max(0, Math.min(1, 0.5 - dist)) * ca;
        if (alpha > 0) blendPixel(px, py, cr, cg, cb, alpha);
      }
    }
  }

  function drawSegment(x1, y1, x2, y2, thickness, color) {
    const [cr, cg, cb, ca = 1] = color;
    const minX = Math.max(0, Math.floor(Math.min(x1, x2) - thickness - 2));
    const maxX = Math.min(size - 1, Math.ceil(Math.max(x1, x2) + thickness + 2));
    const minY = Math.max(0, Math.floor(Math.min(y1, y2) - thickness - 2));
    const maxY = Math.min(size - 1, Math.ceil(Math.max(y1, y2) + thickness + 2));
    const dx = x2 - x1;
    const dy = y2 - y1;
    const lenSq = dx * dx + dy * dy || 1;
    for (let py = minY; py <= maxY; py++) {
      for (let px = minX; px <= maxX; px++) {
        const t = Math.max(0, Math.min(1, ((px + 0.5 - x1) * dx + (py + 0.5 - y1) * dy) / lenSq));
        const projX = x1 + t * dx;
        const projY = y1 + t * dy;
        const d = Math.hypot(px + 0.5 - projX, py + 0.5 - projY) - thickness / 2;
        const alpha = Math.max(0, Math.min(1, 0.5 - d)) * ca;
        if (alpha > 0) blendPixel(px, py, cr, cg, cb, alpha);
      }
    }
  }

  return { buf, drawRoundedRect, drawCircle, drawRing, drawSegment };
}

function writeIcoFromPng(pngBuf, outPath) {
  // Standard Windows ICO container wrapping a single 256x256 PNG (width/height byte 0 = 256)
  const header = Buffer.alloc(6);
  header.writeUInt16LE(0, 0); // reserved
  header.writeUInt16LE(1, 2); // type: 1 = icon
  header.writeUInt16LE(1, 4); // count: 1 image

  const entry = Buffer.alloc(16);
  entry[0] = 0; // width = 256
  entry[1] = 0; // height = 256
  entry[2] = 0; // color count
  entry[3] = 0; // reserved
  entry.writeUInt16LE(1, 4); // color planes
  entry.writeUInt16LE(32, 6); // bits per pixel
  entry.writeUInt32LE(pngBuf.length, 8); // image size
  entry.writeUInt32LE(6 + 16, 12); // offset to image data

  fs.writeFileSync(outPath, Buffer.concat([header, entry, pngBuf]));
}

// 1. App icon (256x256): minimal charcoal rounded squircle with crisp white 3-bar/clock mark
function buildAppIcon() {
  const size = 256;
  const c = createCanvas(size);
  c.drawRoundedRect(16, 16, 224, 224, 52, [24, 24, 27, 1]);
  // Subtle inner rim
  c.drawRoundedRect(20, 20, 216, 216, 48, [39, 39, 42, 0.35]);
  // Three crisp vertical bars representing daily time log progress + emerald completion dot
  c.drawRoundedRect(64, 122, 28, 72, 10, [244, 244, 245, 0.85]);
  c.drawRoundedRect(114, 72, 28, 122, 10, [255, 255, 255, 1]);
  c.drawRoundedRect(164, 102, 28, 92, 10, [244, 244, 245, 0.9]);
  // Subtle green indicator dot above the 3rd bar
  c.drawCircle(178, 76, 13, [22, 163, 74, 1]);
  const pngBuf = encodePng(size, size, c.buf);
  fs.writeFileSync(path.join(ASSETS_DIR, 'icon.png'), pngBuf);
  writeIcoFromPng(pngBuf, path.join(ASSETS_DIR, 'icon.ico'));
}

// 2. Tray normal icon (32x32): calm dark rounded square with clock glyph + amber dot
function buildTrayNormal() {
  const size = 32;
  const c = createCanvas(size);
  c.drawRoundedRect(2, 2, 28, 28, 7, [24, 24, 27, 1]);
  c.drawRing(15.5, 16, 8, 2.2, [244, 244, 245, 1]);
  c.drawSegment(15.5, 16, 15.5, 11.2, 2, [244, 244, 245, 1]);
  c.drawSegment(15.5, 16, 19.2, 17.5, 2, [244, 244, 245, 1]);
  // Amber pending dot on top-right
  c.drawCircle(25.5, 6.5, 5.2, [24, 24, 27, 1]);
  c.drawCircle(25.5, 6.5, 3.8, [217, 119, 6, 1]);
  fs.writeFileSync(path.join(ASSETS_DIR, 'tray-normal.png'), encodePng(size, size, c.buf));
}

// 3. Tray done icon (32x32): calm dark rounded square with emerald check ring
function buildTrayDone() {
  const size = 32;
  const c = createCanvas(size);
  c.drawRoundedRect(2, 2, 28, 28, 7, [24, 24, 27, 1]);
  c.drawCircle(16, 16, 9.5, [22, 163, 74, 1]);
  c.drawSegment(11.6, 16.3, 14.7, 19.5, 2.3, [255, 255, 255, 1]);
  c.drawSegment(14.7, 19.5, 20.6, 13, 2.3, [255, 255, 255, 1]);
  fs.writeFileSync(path.join(ASSETS_DIR, 'tray-done.png'), encodePng(size, size, c.buf));
}

buildAppIcon();
buildTrayNormal();
buildTrayDone();
console.log('Generated icons in', ASSETS_DIR);
