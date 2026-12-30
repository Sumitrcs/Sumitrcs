// Built from src/wcag.ts by build.mjs. Edit the .ts file, not this one.
// WCAG 2.2 contrast rules, and finding a fix when a pair fails.

import { contrast, fromOklch, rgbToOklch, toHex } from "./color.js";
                                       

                                                                              

// Success criteria 1.4.3 (AA), 1.4.6 (AAA) and 1.4.11 (non-text contrast).
// "Large" text is at least 24px, or at least 18.66px (14pt) and bold.
export const LEVELS = [
  { id: "aa", label: "AA normal text", min: 4.5 },
  { id: "aa-large", label: "AA large text", min: 3 },
  { id: "aaa", label: "AAA normal text", min: 7 },
  { id: "aaa-large", label: "AAA large text", min: 4.5 },
  { id: "ui", label: "UI components & icons", min: 3 },
];

export function checks(ratio        )          {
  // WCAG compares the exact ratio: 4.499 fails AA even though it rounds to 4.5.
  return LEVELS.map((l) => ({ ...l, pass: ratio >= l.min }));
}

/** The ratio for display, cut (not rounded) to 2 decimals, so a failing
 * 4.499 shows as 4.49 rather than a misleading 4.50. */
export function formatRatio(ratio        )         {
  return (Math.floor(ratio * 100) / 100).toFixed(2) + ":1";
}

                                                                                                                      

/** Colors close to `fg` that reach `target` contrast on `bg`: one darker,
 * one lighter where possible, closest first. Only OKLCH lightness changes
 * (chroma is trimmed if a color can't be shown), so the hue stays the same:
 * a brand blue stays blue. */
export function suggest(fg      , bg      , target        )               {
  const start = rgbToOklch(fg);
  const out               = [];
  if (contrast(fg, bg) >= target) return out; // nothing to fix
  for (const direction of ["darker", "lighter"]         ) {
    const end = direction === "darker" ? 0 : 1;
    const at = (l        ) => fromOklch(l, start.c, start.h);
    if (contrast(at(end), bg) < target) continue; // even black / white isn't enough this way
    // Binary search between the original (fails) and black or white
    // (passes). On the way, contrast may first fall (while we approach the
    // background's brightness) but after that it only rises, so there is
    // exactly one point where fail turns into pass, and halving finds it.
    let near = start.l, far = end;
    for (let i = 0; i < 40; i++) {
      const mid = (near + far) / 2;
      if (contrast(at(mid), bg) >= target) far = mid;
      else near = mid;
    }
    let color = at(far);
    // Rounding to whole 0..255 values can land a hair under the target;
    // nudge one step further if so.
    for (let i = 0; i < 100 && contrast(color, bg) < target; i++) {
      far += direction === "darker" ? -0.002 : 0.002;
      color = at(Math.min(1, Math.max(0, far)));
    }
    out.push({ color, hex: toHex(color), ratio: contrast(color, bg), deltaL: Math.abs(far - start.l), direction });
  }
  return out.sort((a, b) => a.deltaL - b.deltaL);
}

/** The best contrast any color can reach on this background (against black
 * or white). If it's below the target, no text color will pass. */
export function maxContrast(bg      )         {
  return Math.max(contrast({ r: 0, g: 0, b: 0, a: 1 }, bg), contrast({ r: 255, g: 255, b: 255, a: 1 }, bg));
}

                                                                           

/** Every ordered pair from a palette, with the best level each one meets. */
export function matrix(colors        )         {
  const cells         = [];
  colors.forEach((bg, j) =>
    colors.forEach((fg, i) => {
      if (i === j) return;
      const ratio = contrast(fg, bg);
      const best = ratio >= 7 ? "AAA" : ratio >= 4.5 ? "AA" : ratio >= 3 ? "AA large" : "fail";
      cells.push({ fg: i, bg: j, ratio, best });
    }),
  );
  return cells;
}
