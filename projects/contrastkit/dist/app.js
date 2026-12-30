// Built from src/app.ts by build.mjs. Edit the .ts file, not this one.
// The page: wires inputs to the color math and redraws on every change.

import { contrast, parseColor, simulate, toHex } from "./color.js";
                                               
import { checks, formatRatio, matrix, maxContrast, suggest } from "./wcag.js";

const $ =                        (id        ) => document.getElementById(id)     ;

function el(tag        , attrs                         = {}, ...children                   )              {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === "style") node.style.cssText = v;
    else node.setAttribute(k, v);
  }
  node.append(...children); // strings become text nodes, never HTML
  return node;
}

const fgText = $                  ("fg");
const bgText = $                  ("bg");
const fgPick = $                  ("fg-pick");
const bgPick = $                  ("bg-pick");
const target = $                   ("target");
const palette = $                     ("palette");

let fg       = { r: 0, g: 0, b: 0, a: 1 };
let bg       = { r: 255, g: 255, b: 255, a: 1 };

function readPair()          {
  const f = parseColor(fgText.value), b = parseColor(bgText.value);
  fgText.setAttribute("aria-invalid", String(!f));
  bgText.setAttribute("aria-invalid", String(!b));
  if (f) fg = f;
  if (b) bg = b.a < 1 ? { ...b, a: 1 } : b; // a background is treated as opaque
  return !!(f && b);
}

function render()       {
  readPair();
  fgPick.value = toHex({ ...fg, a: 1 });
  bgPick.value = toHex(bg);
  const fgCss = toHex(fg), bgCss = toHex(bg);

  const preview = $("preview");
  preview.style.color = fgCss;
  preview.style.background = bgCss;
  preview.style.setProperty("--fg", fgCss);

  const ratio = contrast(fg, bg);
  $("ratio").textContent = formatRatio(ratio);
  const list = $("checks");
  list.replaceChildren(
    ...checks(ratio).map((c) =>
      el("li", { class: c.pass ? "pass" : "fail" }, el("span", { class: "mark" }, c.pass ? "✓ Pass" : "✗ Fail"), ` ${c.label}`, el("small", {}, ` needs ${c.min}:1`)),
    ),
  );

  renderSuggestions(ratio);
  renderVision();
  history.replaceState(null, "", "#" + new URLSearchParams({ fg: fgText.value.trim(), bg: bgText.value.trim() }).toString());
}

function renderSuggestions(ratio        )       {
  const want = parseFloat(target.value);
  const box = $("suggestions");
  if (ratio >= want) {
    box.replaceChildren(el("p", { class: "ok" }, `This pair already reaches ${want}:1.`));
    return;
  }
  const options = suggest(fg, bg, want);
  if (options.length === 0) {
    box.replaceChildren(
      el("p", { class: "warn" }, `No text color reaches ${want}:1 on this background: the best possible is ${formatRatio(maxContrast(bg))} (black or white). Change the background instead.`),
    );
    return;
  }
  box.replaceChildren(
    ...options.map((s) => {
      const use = el("button", { type: "button" }, "Use");
      use.addEventListener("click", () => {
        fgText.value = s.hex;
        render();
      });
      return el(
        "div",
        { class: "suggestion" },
        el("span", { class: "chip", style: `background:${toHex(bg)};color:${s.hex}` }, "Aa"),
        el("code", {}, s.hex),
        el("span", {}, `${formatRatio(s.ratio)} · ${s.direction}, same hue`),
        use,
      );
    }),
  );
}

const VISIONS                     = [
  ["protanopia", "Protanopia (no red cones)"],
  ["deuteranopia", "Deuteranopia (no green cones)"],
  ["tritanopia", "Tritanopia (no blue cones)"],
  ["achromatopsia", "Achromatopsia (no color)"],
];

function renderVision()       {
  $("vision").replaceChildren(
    ...VISIONS.map(([v, label]) => {
      const f = simulate(fg, v), b = simulate(bg, v);
      return el(
        "figure",
        {},
        el("div", { class: "sim", style: `background:${toHex(b)};color:${toHex(f)}` }, "Sample text"),
        el("figcaption", {}, `${label}: ${formatRatio(contrast(f, b))}`),
      );
    }),
  );
}

function renderMatrix()       {
  const colors = palette.value
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .map((s) => ({ s, c: parseColor(s) }))
    .filter((x)                              => x.c !== null && x.c.a === 1)
    .slice(0, 12);
  const table = $("matrix");
  if (colors.length < 2) {
    table.replaceChildren(el("caption", {}, "Enter at least two opaque colors."));
    return;
  }
  const cells = matrix(colors.map((x) => x.c));
  const head = el("tr", {}, el("th", { scope: "col" }, "text ↓ / bg →"), ...colors.map((x) => el("th", { scope: "col" }, x.s)));
  const rows = colors.map((x, i) =>
    el(
      "tr",
      {},
      el("th", { scope: "row" }, x.s),
      ...colors.map((y, j) => {
        if (i === j) return el("td", { class: "same" }, "—");
        const cell = cells.find((c) => c.fg === i && c.bg === j)                                   ;
        const td = el(
          "td",
          { style: `background:${toHex(y.c)};color:${toHex(x.c)}`, class: cell.best === "fail" ? "bad" : "ok" },
          el("b", {}, formatRatio(cell.ratio).replace(":1", "")),
          el("small", {}, cell.best),
        );
        td.title = `${x.s} on ${y.s}: ${formatRatio(cell.ratio)}`;
        td.addEventListener("click", () => {
          fgText.value = x.s;
          bgText.value = y.s;
          render();
          $("pair").scrollIntoView({ behavior: "smooth" });
        });
        return td;
      }),
    ),
  );
  table.replaceChildren(el("thead", {}, head), el("tbody", {}, ...rows));
}

fgText.addEventListener("input", render);
bgText.addEventListener("input", render);
target.addEventListener("change", render);
fgPick.addEventListener("input", () => { fgText.value = fgPick.value; render(); });
bgPick.addEventListener("input", () => { bgText.value = bgPick.value; render(); });
$("swap").addEventListener("click", () => {
  [fgText.value, bgText.value] = [bgText.value, fgText.value];
  render();
});
palette.addEventListener("input", renderMatrix);

// A link like #fg=%23333&bg=%23fff opens with that pair (render() keeps the
// address bar up to date, so the current URL is always shareable).
function loadFromHash()       {
  const params = new URLSearchParams(location.hash.slice(1));
  for (const [key, input] of [["fg", fgText], ["bg", bgText]]         ) {
    const value = params.get(key);
    if (value && parseColor(value)) input.value = value;
  }
  render();
}
window.addEventListener("hashchange", loadFromHash);
loadFromHash();
renderMatrix();
