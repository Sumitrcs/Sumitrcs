import { test } from "node:test";
import assert from "node:assert/strict";
import {
  NAMED_COLORS, composite, contrast, fromLinear, fromOklch, luminance, oklchToRgb,
  parseColor, rgbToOklch, simulate, toHex, toLinear,
} from "../src/color.ts";
import type { RGBA } from "../src/color.ts";

const p = (s: string): RGBA => {
  const c = parseColor(s);
  assert.ok(c, `could not parse ${s}`);
  return c;
};
const near = (a: number, b: number, eps = 1e-6) => assert.ok(Math.abs(a - b) <= eps, `${a} != ${b}`);

test("hex in all four lengths, with or without #", () => {
  assert.deepEqual(p("#abc"), { r: 0xaa, g: 0xbb, b: 0xcc, a: 1 });
  assert.deepEqual(p("#ABCD"), { r: 0xaa, g: 0xbb, b: 0xcc, a: 0xdd / 255 });
  assert.deepEqual(p("#102030"), { r: 16, g: 32, b: 48, a: 1 });
  assert.equal(parseColor("10203080"), null); // without "#", only 3 or 6 digits are accepted
  assert.deepEqual(p("ff8800"), { r: 255, g: 136, b: 0, a: 1 });
  for (const bad of ["#abcde", "#ggg", "#", "#1234567"]) assert.equal(parseColor(bad), null, bad);
});

test("there are 148 named colors and they parse", () => {
  assert.equal(NAMED_COLORS.size, 148);
  assert.equal(toHex(p("RebeccaPurple")), "#663399");
  assert.equal(toHex(p(" tomato ")), "#ff6347");
  assert.deepEqual(p("transparent"), { r: 0, g: 0, b: 0, a: 0 });
});

test("rgb() in both syntaxes", () => {
  assert.deepEqual(p("rgb(255, 128, 0)"), { r: 255, g: 128, b: 0, a: 1 });
  assert.deepEqual(p("rgb(255 128 0 / 50%)"), { r: 255, g: 128, b: 0, a: 0.5 });
  assert.deepEqual(p("rgba(0,0,0,.25)"), { r: 0, g: 0, b: 0, a: 0.25 });
  assert.deepEqual(p("rgb(100% 50% 0%)"), { r: 255, g: 127.5, b: 0, a: 1 });
  assert.deepEqual(p("rgb(300 -20 40)"), { r: 255, g: 0, b: 40, a: 1 }); // clamped, like browsers
  assert.equal(p("rgba(1,2,3,1.5)").a, 1);
  for (const bad of ["rgb(1 2)", "rgb(1, 2 3)", "rgb(1 2 3 / 4 / 5)", "rgb(1, 2, 3 / 1)", "rgb(a b c)", "rgb()", "rgb(1,,2,3)"]) {
    assert.equal(parseColor(bad), null, bad);
  }
});

test("hsl(), hwb() and oklch()", () => {
  assert.equal(toHex(p("hsl(120 100% 25%)")), "#008000");
  assert.equal(toHex(p("hsl(0.5turn, 50%, 50%)")), "#40bfbf");
  assert.equal(toHex(p("hsl(-120 100% 50%)")), toHex(p("hsl(240 100% 50%)")));
  assert.equal(toHex(p("hsl(200grad 100% 50%)")), "#00ffff");
  assert.equal(toHex(p("hwb(0 20% 30%)")), "#b33333");
  assert.equal(toHex(p("hwb(90 60% 60%)")), "#808080"); // w + b >= 100%: grey
  assert.equal(toHex(p("oklch(0.627955 0.257683 29.2339)")), "#ff0000");
  assert.equal(parseColor("hsl(10 20% 30% 40%)"), null);
});

test("toHex adds alpha only when needed", () => {
  assert.equal(toHex({ r: 255, g: 0, b: 0, a: 1 }), "#ff0000");
  assert.equal(toHex({ r: 255, g: 0, b: 0, a: 0.5 }), "#ff000080");
  assert.equal(toHex({ r: 254.6, g: -3, b: 300, a: 1 }), "#ff00ff");
});

test("sRGB linearization round-trips", () => {
  for (let v = 0; v <= 255; v++) near(fromLinear(toLinear(v)), v, 1e-9);
  near(toLinear(128), 0.21586, 1e-5); // half the value is about a fifth of the light
});

test("luminance and contrast match WCAG reference values", () => {
  near(luminance(p("white")), 1);
  near(luminance(p("black")), 0);
  near(contrast(p("black"), p("white")), 21);
  near(contrast(p("white"), p("black")), 21); // order doesn't matter
  near(contrast(p("#777"), p("#fff")), 4.4781, 1e-4); // the classic "just fails" grey
  near(contrast(p("#767676"), p("#fff")), 4.5422, 1e-4); // the lightest grey that passes AA
  near(contrast(p("#595959"), p("#fff")), 7.0047, 1e-4); // the lightest grey that passes AAA
  assert.ok(contrast(p("#777777"), p("#fff")) < 4.5 && contrast(p("#5a5a5a"), p("#fff")) < 7); // one step lighter fails
  near(contrast(p("red"), p("white")), 3.9985, 1e-4);
  near(contrast(p("#abc"), p("#abc")), 1);
});

test("see-through colors are blended before measuring", () => {
  const half = p("rgb(0 0 0 / 50%)");
  assert.deepEqual(composite(half, p("white")), { r: 127.5, g: 127.5, b: 127.5, a: 1 });
  near(contrast(half, p("white")), contrast({ r: 127.5, g: 127.5, b: 127.5, a: 1 }, p("white")));
  near(contrast(p("transparent"), p("#123456")), 1);
});

test("OKLCH matches published values and round-trips", () => {
  const red = rgbToOklch(p("red"));
  near(red.l, 0.627955, 1e-5); near(red.c, 0.257683, 1e-5); near(red.h, 29.2339, 1e-3);
  const white = rgbToOklch(p("white"));
  near(white.l, 1, 1e-6); assert.ok(white.c < 1e-6);
  // Every 17th step of the RGB cube survives sRGB -> OKLCH -> sRGB.
  for (let r = 0; r <= 255; r += 17) for (let g = 0; g <= 255; g += 17) for (let b = 0; b <= 255; b += 17) {
    const o = rgbToOklch({ r, g, b, a: 1 });
    const back = oklchToRgb(o.l, o.c, o.h);
    near(back[0], r, 1e-3); near(back[1], g, 1e-3); near(back[2], b, 1e-3); // well under 1/255
  }
});

test("fromOklch trims chroma to stay displayable, keeping lightness and hue", () => {
  const c = fromOklch(0.9, 0.4, 260); // far too vivid for sRGB
  const o = rgbToOklch(c);
  near(o.l, 0.9, 0.01);
  assert.ok(Math.abs(o.h - 260) < 3);
  assert.ok(o.c < 0.4);
});

test("color-blindness simulation", () => {
  // Greys look the same to everyone.
  for (const g of ["#000000", "#808080", "#ffffff"]) {
    for (const vision of ["protanopia", "deuteranopia", "tritanopia", "achromatopsia"] as const) {
      assert.equal(toHex(simulate(p(g), vision)), g, `${g} ${vision}`);
    }
  }
  // Red and green, distinct to most people, become close for deuteranopes.
  const red = simulate(p("#d03030"), "deuteranopia"), green = simulate(p("#30a030"), "deuteranopia");
  const dist = (a: RGBA, b: RGBA) => Math.hypot(a.r - b.r, a.g - b.g, a.b - b.b);
  assert.ok(dist(red, green) < dist(p("#d03030"), p("#30a030")) / 2);
  // Achromatopsia keeps luminance, so contrast with white is unchanged.
  near(contrast(simulate(p("#3b82f6"), "achromatopsia"), p("white")), contrast(p("#3b82f6"), p("white")), 0.05);
  assert.equal(simulate(p("rgb(255 0 0 / 30%)"), "protanopia").a, 0.3);
});
