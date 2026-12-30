import { test } from "node:test";
import assert from "node:assert/strict";
import { contrast, fromOklch, parseColor, rgbToOklch } from "../src/color.ts";
import type { RGBA } from "../src/color.ts";
import { checks, formatRatio, matrix, maxContrast, suggest } from "../src/wcag.ts";

const p = (s: string) => parseColor(s) as RGBA;

test("thresholds are compared exactly, never rounded up", () => {
  const at = (ratio: number) => Object.fromEntries(checks(ratio).map((c) => [c.id, c.pass]));
  assert.deepEqual(at(4.499), { aa: false, "aa-large": true, aaa: false, "aaa-large": false, ui: true });
  assert.deepEqual(at(4.5), { aa: true, "aa-large": true, aaa: false, "aaa-large": true, ui: true });
  assert.deepEqual(at(7), { aa: true, "aa-large": true, aaa: true, "aaa-large": true, ui: true });
  assert.deepEqual(at(2.99), { aa: false, "aa-large": false, aaa: false, "aaa-large": false, ui: false });
});

test("formatRatio cuts instead of rounding", () => {
  assert.equal(formatRatio(4.4999), "4.49:1");
  assert.equal(formatRatio(4.478), "4.47:1");
  assert.equal(formatRatio(21), "21.00:1");
  assert.equal(formatRatio(1), "1.00:1");
});

test("suggestions pass, keep the hue and stay close", () => {
  const blue = p("#3b82f6");
  const [s] = suggest(blue, p("white"), 4.5);
  assert.equal(s.direction, "darker");
  assert.ok(s.ratio >= 4.5 && s.ratio < 4.7, `ratio ${s.ratio}`);
  assert.ok(Math.abs(rgbToOklch(s.color).h - rgbToOklch(blue).h) < 2);
  assert.equal(suggest(p("black"), p("white"), 4.5).length, 0); // already passes
});

test("no suggestion when nothing can reach the target", () => {
  assert.ok(maxContrast(p("#777")) < 7);
  assert.deepEqual(suggest(p("#000"), p("#777"), 7), []);
  assert.equal(maxContrast(p("white")), 21);
});

test("on a mid background both directions may work, closest first", () => {
  const opts = suggest(p("#808080"), p("#808080"), 3);
  assert.equal(opts.length, 2);
  assert.deepEqual(new Set(opts.map((o) => o.direction)), new Set(["darker", "lighter"]));
  assert.ok(opts[0].deltaL <= opts[1].deltaL);
});

test("random pairs: every suggestion passes and is the smallest change", () => {
  let seed = 42;
  const rnd = () => ((seed = (seed * 1103515245 + 12345) % 2 ** 31) / 2 ** 31);
  const color = (): RGBA => ({ r: Math.floor(rnd() * 256), g: Math.floor(rnd() * 256), b: Math.floor(rnd() * 256), a: 1 });
  let tried = 0;
  for (let i = 0; i < 500; i++) {
    const fg = color(), bg = color();
    for (const target of [3, 4.5, 7]) {
      if (contrast(fg, bg) >= target) continue;
      tried++;
      for (const s of suggest(fg, bg, target)) {
        assert.ok(s.ratio >= target, `${JSON.stringify(fg)} on ${JSON.stringify(bg)} -> ${s.hex} ${s.ratio} < ${target}`);
        // Minimal: going back towards the original by 0.01 lightness fails.
        const start = rgbToOklch(fg);
        const back = start.l + (s.direction === "darker" ? -1 : 1) * Math.max(0, s.deltaL - 0.01);
        if (s.deltaL > 0.01) assert.ok(contrast(fromOklch(back, start.c, start.h), bg) < target, `${s.hex} is not the closest`);
      }
    }
  }
  assert.ok(tried > 300);
});

test("palette matrix covers every ordered pair", () => {
  const cells = matrix([p("black"), p("white"), p("#777")]);
  assert.equal(cells.length, 6);
  const bw = cells.find((c) => c.fg === 0 && c.bg === 1)!;
  assert.equal(bw.best, "AAA");
  const greyOnWhite = cells.find((c) => c.fg === 2 && c.bg === 1)!;
  assert.equal(greyOnWhite.best, "AA large");
});
