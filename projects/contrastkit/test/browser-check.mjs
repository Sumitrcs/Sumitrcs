// Compares parseColor with the browser's own CSS parser, in Chromium.
// Not part of `npm test` (it needs Playwright); run it by hand:
//   npx playwright install chromium && node test/browser-check.mjs
import { chromium } from "playwright";
import { NAMED_COLORS, parseColor } from "../dist/color.js";

const inputs = [
  ...NAMED_COLORS.keys(),
  "#abc", "#abcd", "#a1b2c3", "#a1b2c380", "#ABCDEF", "transparent",
  "rgb(255 0 0)", "rgb(255, 128, 0)", "rgba(0,0,0,.5)", "rgb(100% 50% 0%)", "rgb(10 20 30 / 25%)",
  "rgb(300 -20 40)", "rgb(12.6 99.4 200.5)", "rgba(10, 20, 30, 1.5)", "rgb(none 50 60)",
  "hsl(120 100% 25%)", "hsl(120deg, 100%, 25%)", "hsla(240, 50%, 50%, 0.3)", "hsl(0.5turn 50% 50%)",
  "hsl(3.14159rad 80% 40%)", "hsl(200grad 60% 60%)", "hsl(-60 100% 50%)", "hsl(480 100% 50%)", "hsl(30 150% 50%)",
  "hwb(0 20% 30%)", "hwb(200 10% 10%)", "hwb(90 60% 60%)", "hwb(300 0% 0% / 0.5)",
  "oklch(0.7 0.1 200)", "oklch(50% 0.12 30)", "oklch(0.9 0.05 100 / 40%)", "oklch(0.4 0.2 270)",
  "rgb(1 2)", "rgb(1, 2 3)", "rgb(1 2 3 / 4 / 5)", "#abcde", "#ggg", "hsl(10 20% 30% 40%)", "notacolor",
];

const browser = await chromium.launch();
const page = await browser.newPage();
const results = await page.evaluate((list) => {
  const out = {};
  const probe = document.createElement("div");
  document.body.append(probe);
  for (const s of list) {
    probe.style.color = "";
    probe.style.color = s;
    if (!probe.style.color) { out[s] = null; continue; }
    // Draw it to read back plain sRGB bytes, whatever syntax was used.
    const c = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
    c.clearRect(0, 0, 1, 1);
    c.fillStyle = s;
    c.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = c.getImageData(0, 0, 1, 1).data;
    out[s] = { r, g, b, a: a / 255 };
  }
  return out;
}, inputs);
await browser.close();

let bad = 0;
for (const s of inputs) {
  const mine = parseColor(s), theirs = results[s];
  if ((mine === null) !== (theirs === null)) {
    // Hex without "#" is accepted here on purpose (handy in a text box).
    console.log(`${mine ? "accepted" : "rejected"} but the browser ${theirs ? "accepts" : "rejects"}: ${s}`);
    bad++;
    continue;
  }
  if (!mine) continue;
  if (theirs.a === 0 && mine.a === 0) continue; // fully transparent: color doesn't matter
  // Canvas stores premultiplied 8-bit values, so allow rounding slack when see-through.
  const tol = theirs.a < 1 ? 3 : 1;
  const off = ["r", "g", "b"].some((k) => Math.abs(mine[k] - theirs[k]) > tol) || Math.abs(mine.a - theirs.a) > 0.01;
  if (off) { console.log(`differs: ${s} mine ${JSON.stringify(mine)} browser ${JSON.stringify(theirs)}`); bad++; }
}
console.log(`${inputs.length} colors checked against Chromium, ${bad} differ`);
process.exit(bad ? 1 : 0);
