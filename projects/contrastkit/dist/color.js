// Built from src/color.ts by build.mjs. Edit the .ts file, not this one.
// Colors: parsing CSS color strings, and the math behind contrast.
//
// A color here is red, green and blue from 0 to 255 plus an alpha from 0
// (transparent) to 1 (opaque): the sRGB space every screen and CSS uses.

                                                                  

// The 148 CSS named colors, as "name hex" pairs.
const NAMED = `aliceblue f0f8ff antiquewhite faebd7 aqua 00ffff aquamarine 7fffd4 azure f0ffff
beige f5f5dc bisque ffe4c4 black 000000 blanchedalmond ffebcd blue 0000ff blueviolet 8a2be2
brown a52a2a burlywood deb887 cadetblue 5f9ea0 chartreuse 7fff00 chocolate d2691e coral ff7f50
cornflowerblue 6495ed cornsilk fff8dc crimson dc143c cyan 00ffff darkblue 00008b darkcyan 008b8b
darkgoldenrod b8860b darkgray a9a9a9 darkgreen 006400 darkgrey a9a9a9 darkkhaki bdb76b
darkmagenta 8b008b darkolivegreen 556b2f darkorange ff8c00 darkorchid 9932cc darkred 8b0000
darksalmon e9967a darkseagreen 8fbc8f darkslateblue 483d8b darkslategray 2f4f4f darkslategrey 2f4f4f
darkturquoise 00ced1 darkviolet 9400d3 deeppink ff1493 deepskyblue 00bfff dimgray 696969
dimgrey 696969 dodgerblue 1e90ff firebrick b22222 floralwhite fffaf0 forestgreen 228b22
fuchsia ff00ff gainsboro dcdcdc ghostwhite f8f8ff gold ffd700 goldenrod daa520 gray 808080
green 008000 greenyellow adff2f grey 808080 honeydew f0fff0 hotpink ff69b4 indianred cd5c5c
indigo 4b0082 ivory fffff0 khaki f0e68c lavender e6e6fa lavenderblush fff0f5 lawngreen 7cfc00
lemonchiffon fffacd lightblue add8e6 lightcoral f08080 lightcyan e0ffff lightgoldenrodyellow fafad2
lightgray d3d3d3 lightgreen 90ee90 lightgrey d3d3d3 lightpink ffb6c1 lightsalmon ffa07a
lightseagreen 20b2aa lightskyblue 87cefa lightslategray 778899 lightslategrey 778899
lightsteelblue b0c4de lightyellow ffffe0 lime 00ff00 limegreen 32cd32 linen faf0e6 magenta ff00ff
maroon 800000 mediumaquamarine 66cdaa mediumblue 0000cd mediumorchid ba55d3 mediumpurple 9370db
mediumseagreen 3cb371 mediumslateblue 7b68ee mediumspringgreen 00fa9a mediumturquoise 48d1cc
mediumvioletred c71585 midnightblue 191970 mintcream f5fffa mistyrose ffe4e1 moccasin ffe4b5
navajowhite ffdead navy 000080 oldlace fdf5e6 olive 808000 olivedrab 6b8e23 orange ffa500
orangered ff4500 orchid da70d6 palegoldenrod eee8aa palegreen 98fb98 paleturquoise afeeee
palevioletred db7093 papayawhip ffefd5 peachpuff ffdab9 peru cd853f pink ffc0cb plum dda0dd
powderblue b0e0e6 purple 800080 rebeccapurple 663399 red ff0000 rosybrown bc8f8f royalblue 4169e1
saddlebrown 8b4513 salmon fa8072 sandybrown f4a460 seagreen 2e8b57 seashell fff5ee sienna a0522d
silver c0c0c0 skyblue 87ceeb slateblue 6a5acd slategray 708090 slategrey 708090 snow fffafa
springgreen 00ff7f steelblue 4682b4 tan d2b48c teal 008080 thistle d8bfd8 tomato ff6347
turquoise 40e0d0 violet ee82ee wheat f5deb3 white ffffff whitesmoke f5f5f5 yellow ffff00
yellowgreen 9acd32`;

export const NAMED_COLORS                      = new Map();
{
  const parts = NAMED.split(/\s+/);
  for (let i = 0; i < parts.length; i += 2) NAMED_COLORS.set(parts[i], parts[i + 1]);
}

const clamp = (x        , lo        , hi        )         => Math.min(hi, Math.max(lo, x));

function parseHex(hex        )              {
  if (!/^[0-9a-f]+$/i.test(hex) || ![3, 4, 6, 8].includes(hex.length)) return null;
  // #abc is shorthand for #aabbcc: each digit is doubled.
  const full = hex.length <= 4 ? [...hex].map((c) => c + c).join("") : hex;
  const n = (i        ) => parseInt(full.slice(i, i + 2), 16);
  return { r: n(0), g: n(2), b: n(4), a: full.length === 8 ? n(6) / 255 : 1 };
}

// One number inside rgb() or hsl(): "50%", "128", "0.5", "120deg", "none".
function num(token        , percentOf        )                {
  if (token === "none") return 0;
  const m = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)(%)?$/i.exec(token);
  if (!m) return null;
  const v = parseFloat(m[1]);
  return m[2] ? (v / 100) * percentOf : v;
}

function hue(token        )                {
  const m = /^([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)(deg|grad|rad|turn)?$/i.exec(token);
  if (token === "none") return 0;
  if (!m) return null;
  const v = parseFloat(m[1]);
  const unit = (m[2] || "deg").toLowerCase();
  const deg = unit === "turn" ? v * 360 : unit === "rad" ? (v * 180) / Math.PI : unit === "grad" ? v * 0.9 : v;
  return ((deg % 360) + 360) % 360;
}

// Splits "rgb(10 20 30 / 50%)" or "rgba(10, 20, 30, 0.5)" into channels and alpha.
function args(body        )                                                   {
  const slash = body.split("/");
  if (slash.length > 2) return null;
  const main = slash[0].trim();
  let parts          ;
  let alpha                = slash.length === 2 ? slash[1].trim() : null;
  if (main.includes(",")) {
    if (alpha !== null) return null; // the comma form has no slash
    parts = main.split(",").map((s) => s.trim());
    if (parts.length === 4) alpha = parts.pop()          ;
  } else {
    parts = main.split(/\s+/).filter(Boolean);
  }
  if (parts.length !== 3 || parts.includes("") || alpha === "") return null;
  return { parts, alpha };
}

function parseAlpha(token               )                {
  if (token === null) return 1;
  const a = num(token, 1);
  return a === null ? null : clamp(a, 0, 1);
}

// HSL to RGB: walk round the color wheel to the hue, then mix in white or
// black for lightness and grey for (lack of) saturation.
export function hslToRgb(h        , s        , l        )                           {
  const k = (n        ) => (n + h / 30) % 12;
  const a = s * Math.min(l, 1 - l);
  const f = (n        ) => l - a * Math.max(-1, Math.min(k(n) - 3, 9 - k(n), 1));
  return [f(0) * 255, f(8) * 255, f(4) * 255];
}

/** Parses a CSS color: names, #rgb/#rgba/#rrggbb/#rrggbbaa, rgb()/rgba(),
 * hsl()/hsla(), hwb(), oklch() and "transparent". Returns null if invalid. */
export function parseColor(input        )              {
  const s = input.trim().toLowerCase();
  if (s === "transparent") return { r: 0, g: 0, b: 0, a: 0 };
  if (NAMED_COLORS.has(s)) return parseHex(NAMED_COLORS.get(s)          );
  if (s.startsWith("#")) return parseHex(s.slice(1));
  if (/^[0-9a-f]{6}$/.test(s) || /^[0-9a-f]{3}$/.test(s)) return parseHex(s); // forgiving: hex without #

  const m = /^([a-z]+)\((.*)\)$/.exec(s);
  if (!m) return null;
  const a = args(m[2]);
  if (!a) return null;
  const alpha = parseAlpha(a.alpha);
  if (alpha === null) return null;
  const [p0, p1, p2] = a.parts;

  if (m[1] === "rgb" || m[1] === "rgba") {
    const ch = [p0, p1, p2].map((t) => num(t, 255));
    if (ch.some((v) => v === null)) return null;
    const [r, g, b] = (ch            ).map((v) => clamp(v, 0, 255));
    return { r, g, b, a: alpha };
  }
  if (m[1] === "hsl" || m[1] === "hsla" || m[1] === "hwb") {
    const h = hue(p0);
    const x = num(p1.endsWith("%") || p1 === "none" ? p1 : p1 + "%", 1);
    const y = num(p2.endsWith("%") || p2 === "none" ? p2 : p2 + "%", 1);
    if (h === null || x === null || y === null) return null;
    let rgb                          ;
    if (m[1] === "hwb") {
      // Whiteness and blackness: start from the pure hue, add white and black.
      let w = clamp(x, 0, 1), bl = clamp(y, 0, 1);
      if (w + bl >= 1) {
        const grey = (w / (w + bl)) * 255;
        rgb = [grey, grey, grey];
      } else {
        rgb = hslToRgb(h, 1, 0.5).map((c) => c * (1 - w - bl) + w * 255)                            ;
      }
    } else {
      rgb = hslToRgb(h, clamp(x, 0, 1), clamp(y, 0, 1));
    }
    return { r: rgb[0], g: rgb[1], b: rgb[2], a: alpha };
  }
  if (m[1] === "oklch") {
    const L = num(p0, 1), C = num(p1, 0.4), H = hue(p2);
    if (L === null || C === null || H === null) return null;
    const [r, g, b] = oklchToRgb(clamp(L, 0, 1), Math.max(0, C), H).map((c) => clamp(c, 0, 255));
    return { r, g, b, a: alpha };
  }
  return null;
}

const hex2 = (v        ) => Math.round(clamp(v, 0, 255)).toString(16).padStart(2, "0");

/** #rrggbb, or #rrggbbaa when the color isn't opaque. */
export function toHex(c      )         {
  const base = "#" + hex2(c.r) + hex2(c.g) + hex2(c.b);
  return c.a >= 1 ? base : base + hex2(c.a * 255);
}

/** A see-through color drawn over an opaque background: what you actually see. */
export function composite(fg      , bg      )       {
  const mix = (f        , b        ) => f * fg.a + b * (1 - fg.a);
  return { r: mix(fg.r, bg.r), g: mix(fg.g, bg.g), b: mix(fg.b, bg.b), a: 1 };
}

// --- Luminance and contrast (WCAG 2.x) -----------------------------------

// sRGB values are "gamma encoded": 128 is not half as bright as 255, it's
// about a fifth. Linearizing undoes that so brightness can be added up.
export function toLinear(channel255        )         {
  const c = channel255 / 255;
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
}

export function fromLinear(v        )         {
  const c = v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055;
  return c * 255;
}

/** Relative luminance, 0 for black to 1 for white. Eyes are most sensitive
 * to green and least to blue, hence the weights. */
export function luminance(c      )         {
  return 0.2126 * toLinear(c.r) + 0.7152 * toLinear(c.g) + 0.0722 * toLinear(c.b);
}

/** The WCAG contrast ratio, from 1 (same color) to 21 (black on white).
 * A see-through foreground is first blended onto the background. */
export function contrast(fg      , bg      )         {
  const solidBg = bg.a < 1 ? composite(bg, { r: 255, g: 255, b: 255, a: 1 }) : bg;
  const solidFg = fg.a < 1 ? composite(fg, solidBg) : fg;
  const l1 = luminance(solidFg), l2 = luminance(solidBg);
  return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
}

// --- OKLab / OKLCH ---------------------------------------------------------
// OKLab (Björn Ottosson, 2020) is a color space where equal steps look like
// equal changes to the eye. OKLCH is the same space in polar form:
// L = lightness 0..1, C = chroma (colorfulness), H = hue angle. Changing
// only L makes a color lighter or darker without shifting its hue, which is
// exactly what you want when fixing contrast.

                                                        

export function rgbToOklch(c      )        {
  const r = toLinear(c.r), g = toLinear(c.g), b = toLinear(c.b);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  const C = Math.hypot(A, B);
  const H = C < 1e-7 ? 0 : ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360;
  return { l: L, c: C, h: H };
}

/** OKLCH to sRGB, 0..255 per channel. Values can fall outside 0..255 when
 * the color is too vivid for a screen to show; see inGamut. */
export function oklchToRgb(L        , C        , H        )                           {
  const hr = (H * Math.PI) / 180;
  const A = C * Math.cos(hr), B = C * Math.sin(hr);
  const l = (L + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m = (L - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s = (L - 0.0894841775 * A - 1.291485548 * B) ** 3;
  const r = 4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s;
  const g = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s;
  const b = -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s;
  return [fromLinear(r), fromLinear(g), fromLinear(b)];
}

const inGamut = (rgb          ) => rgb.every((v) => v >= -0.5 && v <= 255.5);

/** An OKLCH color as displayable sRGB: if it's too vivid, chroma is reduced
 * (keeping lightness and hue) until the screen can show it. */
export function fromOklch(L        , C        , H        )       {
  let rgb = oklchToRgb(L, C, H);
  if (!inGamut(rgb)) {
    let lo = 0, hi = C;
    for (let i = 0; i < 24; i++) {
      const mid = (lo + hi) / 2;
      if (inGamut(oklchToRgb(L, mid, H))) lo = mid;
      else hi = mid;
    }
    rgb = oklchToRgb(L, lo, H);
  }
  const [r, g, b] = rgb.map((v) => Math.round(clamp(v, 0, 255)));
  return { r, g, b, a: 1 };
}

// --- Color vision deficiency ----------------------------------------------
// About 1 in 12 men and 1 in 200 women see color differently. These
// matrices (Machado, Oliveira and Fernandes, 2009, full severity) simulate
// the three main kinds, applied to linear RGB.

                                                                                    

const CVD                                                     = {
  protanopia: [0.152286, 1.052583, -0.204868, 0.114503, 0.786281, 0.099216, -0.003882, -0.048116, 1.051998],
  deuteranopia: [0.367322, 0.860646, -0.227968, 0.280085, 0.672501, 0.047413, -0.01182, 0.04294, 0.968881],
  tritanopia: [1.255528, -0.076749, -0.178779, -0.078411, 0.930809, 0.147602, 0.004733, 0.691367, 0.3039],
};

export function simulate(c      , vision        )       {
  const lin = [toLinear(c.r), toLinear(c.g), toLinear(c.b)];
  let out          ;
  if (vision === "achromatopsia") {
    const y = 0.2126 * lin[0] + 0.7152 * lin[1] + 0.0722 * lin[2]; // no color at all: luminance only
    out = [y, y, y];
  } else {
    const m = CVD[vision];
    out = [0, 1, 2].map((row) => m[row * 3] * lin[0] + m[row * 3 + 1] * lin[1] + m[row * 3 + 2] * lin[2]);
  }
  const [r, g, b] = out.map((v) => Math.round(clamp(fromLinear(clamp(v, 0, 1)), 0, 255)));
  return { r, g, b, a: c.a };
}
