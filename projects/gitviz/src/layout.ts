// Placing commits on a grid for drawing: time goes left to right (each
// commit gets its own column, in the order it was made) and each branch
// gets its own row.
import { type Repo, ancestors, headCommit, labelsFor, unreachable } from "./repo.ts";

export interface NodePos {
  id: string;
  col: number;
  row: number;
  labels: string[];
  message: string;
  head: boolean;        // HEAD points here
  unreachable: boolean; // no branch, tag or HEAD leads here any more
}

export interface EdgePos {
  from: string; // child
  to: string;   // parent
}

export interface Layout {
  nodes: NodePos[];
  edges: EdgePos[];
  rows: number;
  cols: number;
}

export function layout(repo: Repo): Layout {
  const lost = unreachable(repo);
  const row = new Map<string, number>();
  let rows = 0;
  // A branch claims the commits along its first-parent line that no
  // earlier branch claimed. main goes first, so it is always the top row.
  const starts = [
    ...[...repo.branches.entries()]
      .sort(([a], [b]) => (a === "main" ? -1 : b === "main" ? 1 : a.localeCompare(b)))
      .map(([, tip]) => tip),
    headCommit(repo),
    ...repo.tags.values(),
    ...[...lost].reverse(), // newest lost commits first
  ];
  for (const tip of starts) {
    let claimed = false;
    for (let id: string | undefined = tip; id && !row.has(id); id = repo.commits.get(id)!.parents[0]) {
      row.set(id, rows);
      claimed = true;
    }
    if (claimed) rows++;
  }
  const head = headCommit(repo);
  const nodes = repo.order.map((id, col) => ({
    id,
    col,
    row: row.get(id) ?? 0,
    labels: labelsFor(repo, id),
    message: repo.commits.get(id)!.message,
    head: id === head,
    unreachable: lost.has(id),
  }));
  const edges = repo.order.flatMap((id) => repo.commits.get(id)!.parents.map((p) => ({ from: id, to: p })));
  return { nodes, edges, rows: Math.max(rows, 1), cols: repo.order.length };
}

/** Commits reachable from HEAD, for highlighting "what you'd see in git log". */
export function inHistory(repo: Repo): Set<string> {
  return ancestors(repo, headCommit(repo));
}
