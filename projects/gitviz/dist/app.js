// Built from src/app.ts by build.mjs. Edit the .ts file, not this one.
import { GitError,            clone, newRepo, run } from "./repo.js";
import {              inHistory, layout } from "./layout.js";
import { MISSIONS } from "./missions.js";

const $ =                        (id        ) => document.getElementById(id)     ;
const graph = $                ("graph");
const output = $                ("output");
const input = $                  ("command");
const missionsList = $                  ("missions");

const COL = 64;
const ROW = 76;
const PAD_X = 40;
const PAD_TOP = 56;
const COLORS = ["#2f6fdf", "#d9480f", "#2b8a3e", "#ae3ec9", "#e8590c", "#0c8599", "#c2255c"];

let repo       = newRepo();
let undoStack         = [];
let commands           = []; // what was typed, for sharing and undo
let historyIndex = -1;

// ---- drawing ------------------------------------------------------------

const SVG = "http://www.w3.org/2000/svg";

function el(tag        , attrs                                 , text         )             {
  const e = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  if (text !== undefined) e.textContent = text;
  return e;
}

function draw()       {
  const lay         = layout(repo);
  const reachable = inHistory(repo);
  const pos = new Map(lay.nodes.map((n) => [n.id, { x: PAD_X + n.col * COL, y: PAD_TOP + n.row * ROW, row: n.row }]));
  const width = PAD_X * 2 + (lay.cols - 1) * COL + 90;
  const height = PAD_TOP + (lay.rows - 1) * ROW + 44;
  const svg = el("svg", { width, height, viewBox: `0 0 ${width} ${height}`, role: "img", "aria-label": "Commit graph" });

  for (const e of lay.edges) {
    const a = pos.get(e.from) ;
    const b = pos.get(e.to) ;
    const mid = (a.x + b.x) / 2;
    const d = a.y === b.y ? `M${a.x},${a.y} L${b.x},${b.y}` : `M${a.x},${a.y} C${mid},${a.y} ${mid},${b.y} ${b.x},${b.y}`;
    const lost = lay.nodes.find((n) => n.id === e.from) .unreachable;
    svg.append(el("path", { d, class: lost ? "edge lost" : "edge", stroke: COLORS[a.row % COLORS.length] }));
  }
  for (const n of lay.nodes) {
    const p = pos.get(n.id) ;
    const g = el("g", { class: `node${n.unreachable ? " lost" : ""}${reachable.has(n.id) ? " history" : ""}${n.head ? " head" : ""}`, "data-id": n.id });
    g.append(el("title", {}, `${n.id}: ${n.message}${n.unreachable ? " (unreachable: no branch points here)" : ""}`));
    g.append(el("circle", { cx: p.x, cy: p.y, r: 17, fill: COLORS[n.row % COLORS.length] }));
    g.append(el("text", { x: p.x, y: p.y + 4, class: "id" }, n.id));
    n.labels.forEach((label, i) => {
      const y = p.y - 26 - i * 19;
      const w = label.length * 7 + 12;
      const cls = label.startsWith("tag:") ? "label tag" : label.includes("HEAD") ? "label head" : "label";
      g.append(el("rect", { x: p.x - w / 2, y: y - 12, width: w, height: 17, rx: 8, class: cls }));
      g.append(el("text", { x: p.x, y: y + 1, class: "label-text" }, label));
    });
    svg.append(g);
  }
  graph.replaceChildren(svg);
  graph.scrollLeft = graph.scrollWidth; // keep the newest commits in view

  missionsList.replaceChildren(
    ...MISSIONS.map((m) => {
      const li = document.createElement("li");
      li.className = m.done(repo) ? "done" : "";
      li.innerHTML = `<strong></strong><span></span>`;
      li.querySelector("strong") .textContent = (m.done(repo) ? "✓ " : "") + m.title;
      li.querySelector("span") .textContent = m.steps;
      return li;
    }),
  );
}

// ---- the terminal ------------------------------------------------------------

function print(text        , cls = "")       {
  const line = document.createElement("div");
  line.className = cls;
  line.textContent = text;
  output.append(line);
  output.scrollTop = output.scrollHeight;
}

function execute(line        , quiet = false)          {
  const trimmed = line.trim();
  if (!trimmed) return true;
  if (!quiet) print(`$ ${trimmed}`, "cmd");
  if (trimmed === "clear") {
    output.replaceChildren();
    return true;
  }
  const before = clone(repo);
  try {
    const result = run(repo, trimmed);
    if (!quiet && result) print(result);
    undoStack.push(before);
    commands.push(trimmed);
    return true;
  } catch (e) {
    repo = before;
    if (!(e instanceof GitError)) throw e;
    if (!quiet) print(e.message, "error");
    return false;
  }
}

function saveToUrl()       {
  try {
    history.replaceState(null, "", commands.length ? `#${encodeURIComponent(JSON.stringify(commands))}` : location.pathname);
  } catch {
    // some embedded viewers forbid changing the URL; sharing just won't work there
  }
}

input.addEventListener("keydown", (ev) => {
  if (ev.key === "Enter") {
    const line = input.value;
    input.value = "";
    historyIndex = -1;
    execute(line);
    saveToUrl();
    draw();
  } else if (ev.key === "ArrowUp" || ev.key === "ArrowDown") {
    if (!commands.length) return;
    ev.preventDefault();
    historyIndex = ev.key === "ArrowUp" ? Math.min(historyIndex + 1, commands.length - 1) : Math.max(historyIndex - 1, -1);
    input.value = historyIndex < 0 ? "" : commands[commands.length - 1 - historyIndex];
  }
});

$("undo").addEventListener("click", () => {
  const previous = undoStack.pop();
  if (!previous) return;
  repo = previous;
  print(`(undid: ${commands.pop()})`, "note");
  saveToUrl();
  draw();
  input.focus();
});

$("reset").addEventListener("click", () => {
  repo = newRepo();
  undoStack = [];
  commands = [];
  output.replaceChildren();
  print("Started over with a fresh repository.", "note");
  saveToUrl();
  draw();
  input.focus();
});

$("share").addEventListener("click", async (ev) => {
  const btn = ev.currentTarget                     ;
  try {
    await navigator.clipboard.writeText(location.href);
    btn.textContent = "Link copied";
  } catch {
    btn.textContent = "Copy the address bar";
  }
  setTimeout(() => (btn.textContent = "Share"), 1500);
});

for (const b of document.querySelectorAll                   ("[data-try]")) {
  b.addEventListener("click", () => {
    for (const line of b.dataset.try .split(";")) execute(line);
    saveToUrl();
    draw();
    input.focus();
  });
}

graph.addEventListener("click", (ev) => {
  const g = (ev.target           ).closest("[data-id]");
  if (g) {
    input.value += (input.value.endsWith(" ") || !input.value ? "" : " ") + g.getAttribute("data-id");
    input.focus();
  }
});

// Replay a shared link.
try {
  const saved = location.hash ? (JSON.parse(decodeURIComponent(location.hash.slice(1)))           ) : null;
  if (Array.isArray(saved)) for (const line of saved) if (typeof line === "string") execute(line, true);
} catch {
  // a damaged link: start fresh
}
print(commands.length ? `Replayed ${commands.length} commands from the link.` : "A fresh repository with one commit on main. Try: git commit", "note");
draw();
