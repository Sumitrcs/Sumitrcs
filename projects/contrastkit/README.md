# contrastkit

[![CI](https://github.com/Sumitrcs/contrastkit/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/contrastkit/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**A color contrast checker for accessible design.** It shows:

- the WCAG 2.2 contrast ratio, with AA/AAA results for text and UI components;
- a fix that keeps your color's hue (computed in OKLCH), when a pair fails;
- how the pair looks with three kinds of color blindness;
- a palette matrix that tests every combination at once.

The CSS color parser, contrast math, OKLab conversion and color-blindness simulation are written from scratch in TypeScript, with no dependencies. It runs in the browser, and the address bar always holds a link to the current pair.

**Try it:** [sumitrcs.github.io/contrastkit](https://sumitrcs.github.io/contrastkit/)

![contrastkit checking blue text on white: 3.67:1, failing AA, with a suggested darker blue at 4.52:1](docs/screenshot.png)

Tailwind's `blue-500` (`#3b82f6`) on white is **3.67:1**: fine for large text and icons, too faint for body text. contrastkit suggests `#2c72e5`, the closest color with the same hue that reaches 4.5:1. Some other real results:

```text
#777777 on white   4.47:1  fails AA (the classic "looks fine to me" grey)
#767676 on white   4.54:1  the lightest grey that passes AA
#595959 on white   7.00:1  the lightest grey that passes AAA
black on #777777   4.68:1  the best any color can do here: AAA (7:1) is impossible on this background
```

## Use it

Open `index.html` through any static server (`npx serve .`), or use the live page. Type any CSS color into either box: `#3b82f6`, `rgb(59 130 246 / 80%)`, `hsl(217 91% 60%)`, `oklch(0.62 0.19 260)` or `royalblue`.

As a library (Node 22.18+ runs the TypeScript directly):

```ts
import { parseColor, contrast } from "./src/color.ts";
import { checks, suggest, formatRatio } from "./src/wcag.ts";

const fg = parseColor("#3b82f6")!, bg = parseColor("white")!;
formatRatio(contrast(fg, bg));             // "3.67:1"
checks(contrast(fg, bg)).filter((c) => c.pass).map((c) => c.label);
// ["AA large text", "UI components & icons"]
suggest(fg, bg, 4.5)[0].hex;               // "#2c72e5"
```

## How it works

```text
src/color.ts   parse CSS colors; luminance, contrast; OKLab/OKLCH; color-blindness simulation
src/wcag.ts    WCAG levels, ratio display, fix suggestions, palette matrix
src/app.ts     the page
build.mjs      strips TypeScript types into dist/ for the browser (no bundler)
```

### 1. Parsing CSS colors

A color becomes four numbers: red, green and blue from 0 to 255, and alpha (opacity) from 0 to 1. The parser handles:

- **Hex:** `#rgb`, `#rgba`, `#rrggbb` and `#rrggbbaa`. In the short forms each digit is doubled, so `#abc` means `#aabbcc`.
- **`rgb()`:** both syntaxes, old `rgba(0, 0, 0, 0.5)` and modern `rgb(0 0 0 / 50%)`, with percentages, clamping and `none`.
- **`hsl()`:** a hue angle in `deg`, `turn`, `rad` or `grad`, plus saturation and lightness, converted by walking round the color wheel.
- **`hwb()`:** hue, whiteness and blackness, and **`oklch()`** (see below).
- **Names:** all 148 CSS named colors, and `transparent`.

It's checked against **Chromium's own parser** on 187 inputs, every named color and every syntax plus invalid ones: the results match exactly (`test/browser-check.mjs`).

### 2. Luminance: how bright a color really looks

You can't just average the RGB numbers, for two reasons.

**Gamma.** Screen values are *gamma-encoded*: 128 is not half the light of 255, it's about a fifth (0.216). So each channel is first **linearized**:

```text
c = value / 255
linear = c ≤ 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ^ 2.4
```

**Eyes.** We're far more sensitive to green than to blue, so the channels are weighted:

```text
luminance = 0.2126 × R + 0.7152 × G + 0.0722 × B      (0 = black, 1 = white)
```

That's why pure yellow (red + green) is bright and pure blue is dark, even though both have one channel at 0.

### 3. The contrast ratio

```text
ratio = (lighter + 0.05) / (darker + 0.05)
```

The ratio runs from 1:1 (identical colors) to 21:1 (black on white). The `+ 0.05` stands for the glare of light falling on a real screen; it also keeps the ratio from dividing by zero for black. WCAG 2.2 asks for:

| | AA | AAA |
|---|---|---|
| Normal text | 4.5:1 | 7:1 |
| Large text (24px, or 18.66px bold) | 3:1 | 4.5:1 |
| UI components, icons, focus rings (1.4.11) | 3:1 | – |

The comparison is **exact**. `#777` on white is 4.478:1, which *fails*, so contrastkit shows ratios cut to two decimals (4.47:1) rather than rounded (4.48:1, or worse, 4.5:1).

A see-through text color is first **blended** onto its background (`fg × alpha + bg × (1 − alpha)`), because the blend is what you actually see.

### 4. Fixing a failing pair without changing the hue

The obvious fix is "make it darker". Darkening in RGB or even HSL shifts the hue, though: blues go purple and yellows go muddy brown. contrastkit works in **OKLCH** instead.

- **OKLab** (Björn Ottosson, 2020) is a color space designed so that equal numeric steps look like equal changes.
- **OKLCH** is the same space in polar form: **L**ightness, **C**hroma (colorfulness) and **H**ue.

Changing only L keeps a color recognisably itself. The fix works like this:

1. Convert the text color to OKLCH.
2. Check the extremes. Can L = 0 (towards black) or L = 1 (towards white) reach the target at all? If neither can, no color will, and the page says so.
3. **Binary search** L between the original (fails) and the extreme (passes).

   Contrast may first *fall* on the way, while the color passes through the background's brightness. After that it only rises, so there's exactly one point where fail turns into pass. 40 halvings pin it down.
4. Some OKLCH colors are too vivid for a screen to show (outside the sRGB **gamut**). For those, chroma is reduced, by another binary search, until it fits, keeping L and H.

Both directions are offered when both work, closest first. A property test checks 500 random pairs: every suggestion passes, and moving 0.01 back towards the original fails, so each suggestion really is the smallest change.

### 5. Simulating color blindness

About 1 in 12 men and 1 in 200 women have a color vision deficiency. Each kind is simulated with a 3×3 matrix on linear RGB (Machado, Oliveira and Fernandes, 2009):

- **protanopia:** no red cones;
- **deuteranopia:** no green cones, the most common kind;
- **tritanopia:** no blue cones.

**Achromatopsia** (no color at all) keeps only the luminance. The red/green pairs that look distinct to most people collapse to similar browns. Contrast is mostly about brightness, so a pair that passes usually still passes.

## How it's tested

- **18 unit tests** (`npm test`, Node's built-in test runner):
  - every color syntax and the invalid forms;
  - known WCAG reference values: 21:1, `#777`, `#767676` and `#595959`, and the step that tips each over;
  - alpha blending;
  - linearization round trips for all 256 values;
  - OKLCH against published values for red, and round trips across the RGB cube;
  - gamut trimming;
  - the exact-threshold rule and ratio display;
  - color-blindness sanity (greys unchanged, red and green converge);
  - the palette matrix.
- **Property test:** suggestions on 500 random color pairs at 3:1, 4.5:1 and 7:1 always pass and are minimal.
- **Browser cross-check:** `test/browser-check.mjs` compares the parser with Chromium on 187 inputs; all match.
- **Playwright check** at 1280px and 390px:
  - no console errors and no horizontal scroll;
  - the Use button, swap, invalid input, the "impossible" message, palette cell clicks and shared links all work.
- CI runs the tests and checks that `dist/` matches `src/`.

## What you'll learn

- How screens represent color, and why gamma means 128 isn't half as bright as 255
- Relative luminance and the WCAG contrast formula, and what the AA/AAA levels mean
- Writing a parser for a real format (CSS colors), and testing it against a browser
- Perceptual color spaces (OKLab, OKLCH) and why designers are switching to them
- Using binary search on a continuous problem, and reasoning about when it's safe
- Color vision deficiency, and designing so that color is never the only signal

## Try it yourself

1. **APCA.** WCAG 3 drafts use a different model, APCA, which treats dark-on-light and light-on-dark differently. Add it alongside the WCAG 2 ratio and compare the results on dark themes.
2. **Fix the background instead.** Add a toggle so that suggestions adjust the background and keep the text color.
3. **Palette fixer.** For every failing cell in the matrix, suggest the smallest change to the palette as a whole.
4. **Export.** Add a button that copies the passing pairs as CSS custom properties.
5. **Image check.** Let the user drop a screenshot, pick the text and background colors from it with a canvas, and check them.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)).
