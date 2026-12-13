// The pairing animation, drawn on the 64x32 grid like everything else on the
// dashboard's matrices.
//
// While the dashboard waits for the matrix, the panel churns through hex
// digits. The dashboard can't watch the TLS handshake (that is between the
// matrix and the server), so nothing here pretends to: the churn only stops
// when lock() is called, which the page does once the server reports the
// matrix's first request with its token. The digits then settle, column by
// column, into the SHA-256 fingerprint of the certificate the matrix pinned,
// and give way to a padlock.
//
// The device token is never drawn.

import { W, H, scene } from './led.js';

const HEX = '0123456789ABCDEF';
// 3x5 digits: 16 columns of 4 dots and 4 rows of 7 hold all 64 hex digits of a SHA-256.
const COLS = 16, ROWS = 4, CELL_W = 4, CELL_H = 7, TOP = 3;

const AMBER = [255, 176, 32], MINT = [61, 220, 151], WHITE = [232, 232, 234];

// Timings after lock(), in ms.
const SETTLE = 1500;  // the last column settles
const HOLD = 2500;    // the fingerprint stays up, green
const DISSOLVE = 700; // then dissolves into the padlock
export const LOCK_MS = HOLD + DISSOLVE;

const css = (rgb, k) => '#' + rgb.map((v) => Math.round(v * k).toString(16).padStart(2, '0')).join('');
const rand = (n) => Math.floor(Math.random() * n);

// The closed padlock the animation ends on. Also what is shown, still, when
// the browser asks for reduced motion.
export const pairedScene = () => scene([
  { arc: [14, 13, 5, 2], c: css(MINT, 1) }, { rect: [9, 13, 2, 3], c: css(MINT, 1) }, { rect: [18, 13, 2, 3], c: css(MINT, 1) },
  { rect: [7, 16, 15, 10], c: css(MINT, 1) }, { rect: [13, 19, 3, 3], c: '#1D1D21' },
  { t: 'PAIRED', x: 26, y: 14, c: css(WHITE, 1) },
]);

export class PairingAnimation {
  // fingerprint: the certificate's SHA-256 as the server gives it ("AB:CD:…").
  constructor(fingerprint = '') {
    const digits = fingerprint.toUpperCase().replace(/[^0-9A-F]/g, '');
    this.target = Array.from({ length: COLS * ROWS }, (_, i) => digits[i] ?? HEX[rand(16)]);
    this.cells = Array.from({ length: COLS * ROWS }, () => HEX[rand(16)]);
    this.heat = new Float32Array(COLS * ROWS); // how recently each digit changed, 1 to 0
    this.lockedAt = null;
    this.lastAt = null;
    // A fixed random order for the dissolve, one value per dot.
    this.noise = Float32Array.from({ length: W * H }, () => Math.random());
    this.end = pairedScene();
  }

  // The matrix has connected: start settling. Calling it again changes nothing.
  lock(now) {
    if (this.lockedAt === null) this.lockedAt = now;
  }

  done(now) {
    return this.lockedAt !== null && now - this.lockedAt >= LOCK_MS;
  }

  // The frame for time `now` (ms, from performance.now()), as 64x32 RGBA.
  frame(now) {
    const dt = this.lastAt === null ? 66 : Math.min(250, now - this.lastAt);
    this.lastAt = now;
    const since = this.lockedAt === null ? -1 : now - this.lockedAt;
    if (since >= LOCK_MS) return this.end;

    const churn = 1 - Math.pow(1 - 0.16, dt / 66);  // chance a digit changes this frame
    const cool = Math.pow(0.80, dt / 66);
    const sweep = (now / 2600 % 1) * (COLS + 6) - 3; // a brighter band crossing left to right
    const items = [];
    for (let row = 0; row < ROWS; row++) {
      for (let col = 0; col < COLS; col++) {
        const i = row * COLS + col;
        // Columns settle left to right, each row a beat after the one above.
        const settleAt = (col / (COLS - 1)) * (SETTLE - 240) + row * 60;
        let colour;
        if (since >= settleAt) {
          this.cells[i] = this.target[i];
          const age = since - settleAt;
          colour = age < 140 ? css(WHITE, 1) : css(MINT, age < 400 ? 1 : 0.82);
        } else {
          // Digits about to settle spin faster.
          const near = since >= 0 && settleAt - since < 320;
          if (Math.random() < (near ? 0.75 : since >= 0 ? churn * 2 : churn)) {
            this.cells[i] = HEX[rand(16)];
            this.heat[i] = 1;
          } else {
            this.heat[i] *= cool;
          }
          const band = Math.max(0, 1 - Math.abs(col - sweep) / 2.5);
          colour = css(AMBER, Math.min(1, 0.22 + 0.55 * this.heat[i] + 0.35 * band + (near ? 0.3 : 0)));
        }
        items.push({ t: this.cells[i], f: '3', x: col * CELL_W, y: TOP + row * CELL_H, c: colour });
      }
    }
    const buf = scene(items);
    if (since < HOLD) return buf;

    // Dissolve dot by dot into the padlock.
    const t = (since - HOLD) / DISSOLVE;
    for (let p = 0; p < W * H; p++) {
      if (this.noise[p] < t) {
        const j = p * 4;
        buf[j] = this.end[j]; buf[j + 1] = this.end[j + 1]; buf[j + 2] = this.end[j + 2]; buf[j + 3] = this.end[j + 3];
      }
    }
    return buf;
  }
}
