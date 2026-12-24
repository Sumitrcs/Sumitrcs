// Built from src/repo.ts by build.mjs. Edit the .ts file, not this one.
// A tiny model of a git repository: just commits, branches, tags and HEAD,
// which is all you need to understand branching, merging and rebasing.
//
// A commit points to its parent(s). A branch is only a name pointing at a
// commit. HEAD says where you are: usually on a branch, sometimes
// "detached" on a bare commit. Every git command below just creates
// commits and moves these pointers.

                         
             
                                                                         
                  
 

                                                             

                       
                               
                                                  
                                
                            
             
                  
 

export class GitError extends Error {}

export function newRepo()       {
  const root         = { id: "C0", parents: [], message: "Initial commit" };
  return {
    commits: new Map([["C0", root]]),
    order: ["C0"],
    branches: new Map([["main", "C0"]]),
    tags: new Map(),
    head: { branch: "main" },
    counter: 1,
  };
}

export function clone(repo      )       {
  return {
    commits: new Map(repo.commits),
    order: [...repo.order],
    branches: new Map(repo.branches),
    tags: new Map(repo.tags),
    head: { ...repo.head },
    counter: repo.counter,
  };
}

/** The commit HEAD points to. */
export function headCommit(repo      )         {
  return "branch" in repo.head ? repo.branches.get(repo.head.branch)  : repo.head.detached;
}

/** Turns a name (branch, tag, commit id, HEAD, HEAD~2, main^) into a commit id. */
export function resolve(repo      , ref        )         {
  const m = /^(.+?)((?:[~^]\d*)*)$/.exec(ref);
  if (!m) throw new GitError(`fatal: not a valid object name '${ref}'`);
  const [, base, suffix] = m;
  let id = base === "HEAD" ? headCommit(repo) : repo.branches.get(base) ?? repo.tags.get(base) ?? (repo.commits.has(base) ? base : undefined);
  if (!id) throw new GitError(`fatal: not a valid object name '${ref}'`);
  for (const step of suffix.match(/[~^]\d*/g) ?? []) {
    const n = step.length > 1 ? Number(step.slice(1)) : 1;
    if (step[0] === "~") {
      for (let i = 0; i < n; i++) id = firstParent(repo, id, ref);
    } else {
      const parent = repo.commits.get(id) .parents[n - 1];
      if (!parent) throw new GitError(`fatal: '${ref}': that commit has no parent ${n}`);
      id = parent;
    }
  }
  return id;
}

function firstParent(repo      , id        , ref        )         {
  const p = repo.commits.get(id) .parents[0];
  if (!p) throw new GitError(`fatal: '${ref}' goes back past the first commit`);
  return p;
}

/** Every commit reachable from id, following all parents. */
export function ancestors(repo      , id        )              {
  const seen = new Set        ();
  const stack = [id];
  while (stack.length) {
    const c = stack.pop() ;
    if (seen.has(c)) continue;
    seen.add(c);
    stack.push(...repo.commits.get(c) .parents);
  }
  return seen;
}

function isAncestor(repo      , maybe        , of        )          {
  return ancestors(repo, of).has(maybe);
}

function addCommit(repo      , parents          , message        , id = `C${repo.counter++}`)         {
  repo.commits.set(id, { id, parents, message });
  repo.order.push(id);
  return id;
}

/** Moves HEAD forward: the current branch follows, a detached HEAD just moves. */
function advanceHead(repo      , id        )       {
  if ("branch" in repo.head) repo.branches.set(repo.head.branch, id);
  else repo.head = { detached: id };
}

function checkName(name                    , what        )         {
  if (!name) throw new GitError(`fatal: ${what} name required`);
  if (!/^[A-Za-z0-9][\w./-]*$/.test(name) || name === "HEAD" || /^C\d+'*$/.test(name)) {
    throw new GitError(`fatal: '${name}' is not a valid ${what} name`);
  }
  return name;
}

/** How git names where you are in "[main C4] message" lines. */
function where(repo      )         {
  return "branch" in repo.head ? repo.head.branch : "detached HEAD";
}

/**
 * Runs one command line such as `git commit -m "fix"` on the repo (in
 * place) and returns what git would print.
 */
export function run(repo      , line        )         {
  const args = tokenize(line);
  if (args[0] === "git") args.shift();
  const [cmd, ...rest] = args;
  switch (cmd) {
    case "commit": return commit(repo, rest);
    case "branch": return branch(repo, rest);
    case "checkout": return checkout(repo, rest);
    case "switch": return switchCmd(repo, rest);
    case "merge": return merge(repo, rest);
    case "rebase": return rebase(repo, rest);
    case "reset": return reset(repo, rest);
    case "cherry-pick": return cherryPick(repo, rest);
    case "tag": return tag(repo, rest);
    case "log": return log(repo, rest);
    case "status": return `On ${"branch" in repo.head ? `branch ${repo.head.branch}` : `HEAD detached at ${repo.head.detached}`}\nnothing to commit, working tree clean`;
    case undefined: throw new GitError("type a git command, for example: git commit");
    default:
      throw new GitError(`'${cmd}' isn't supported here. Try: commit, branch, checkout, switch, merge, rebase, reset, cherry-pick, tag, log`);
  }
}

/** Splits a command line into words, keeping "quoted strings" together. */
export function tokenize(line        )           {
  const out           = [];
  const re = /"([^"]*)"|'([^']*)'|(\S+)/g;
  for (let m; (m = re.exec(line.trim())); ) out.push(m[1] ?? m[2] ?? m[3]);
  return out;
}

function commit(repo      , args          )         {
  let message = "";
  for (let i = 0; i < args.length; i++) {
    if (args[i] === "-m") message = args[++i] ?? "";
    else if (args[i] !== "-a" && args[i] !== "--allow-empty") throw new GitError(`error: unknown option '${args[i]}'`);
  }
  const id = addCommit(repo, [headCommit(repo)], message || `Commit ${repo.counter}`);
  advanceHead(repo, id);
  return `[${where(repo)} ${id}] ${repo.commits.get(id) .message}`;
}

function branch(repo      , args          )         {
  if (args.length === 0) {
    const current = "branch" in repo.head ? repo.head.branch : null;
    const lines = [...repo.branches.keys()].sort().map((b) => (b === current ? `* ${b}` : `  ${b}`));
    if (!current) lines.unshift(`* (HEAD detached at ${headCommit(repo)})`);
    return lines.join("\n");
  }
  if (args[0] === "-d" || args[0] === "-D") {
    const name = args[1];
    if (!name || !repo.branches.has(name)) throw new GitError(`error: branch '${name ?? ""}' not found`);
    if ("branch" in repo.head && repo.head.branch === name) throw new GitError(`error: cannot delete branch '${name}' while you are on it`);
    const tip = repo.branches.get(name) ;
    if (args[0] === "-d" && !isAncestor(repo, tip, headCommit(repo))) {
      throw new GitError(`error: the branch '${name}' is not fully merged.\nIf you are sure you want to delete it, run 'git branch -D ${name}'`);
    }
    repo.branches.delete(name);
    return `Deleted branch ${name} (was ${tip}).`;
  }
  if (args[0] === "-f") {
    const name = checkName(args[1], "branch");
    if ("branch" in repo.head && repo.head.branch === name) throw new GitError(`fatal: cannot force update the current branch`);
    repo.branches.set(name, resolve(repo, args[2] ?? "HEAD"));
    return "";
  }
  const name = checkName(args[0], "branch");
  if (repo.branches.has(name)) throw new GitError(`fatal: a branch named '${name}' already exists`);
  repo.branches.set(name, resolve(repo, args[1] ?? "HEAD"));
  return "";
}

function checkout(repo      , args          )         {
  if (args[0] === "-b") {
    const name = checkName(args[1], "branch");
    if (repo.branches.has(name)) throw new GitError(`fatal: a branch named '${name}' already exists`);
    repo.branches.set(name, resolve(repo, args[2] ?? "HEAD"));
    repo.head = { branch: name };
    return `Switched to a new branch '${name}'`;
  }
  const target = args[0];
  if (!target) throw new GitError("error: say which branch or commit to check out");
  if (repo.branches.has(target)) {
    repo.head = { branch: target };
    return `Switched to branch '${target}'`;
  }
  const id = resolve(repo, target);
  repo.head = { detached: id };
  return `Note: switching to '${target}'.\n\nYou are in 'detached HEAD' state. New commits won't belong to any branch;\ncreate one with 'git switch -c <name>' to keep them.\nHEAD is now at ${id}`;
}

function switchCmd(repo      , args          )         {
  if (args[0] === "-c" || args[0] === "--create") return checkout(repo, ["-b", ...args.slice(1)]);
  if (args[0] === "--detach") return checkout(repo, args.slice(1).length ? args.slice(1) : ["HEAD"]);
  if (args[0] && !repo.branches.has(args[0])) {
    throw new GitError(`fatal: invalid reference: ${args[0]}\n(switch only moves to branches; use 'git switch --detach ${args[0]}' for a commit)`);
  }
  return checkout(repo, args);
}

function merge(repo      , args          )         {
  const noFf = args.includes("--no-ff");
  const refs = args.filter((a) => !a.startsWith("-"));
  if (refs.length !== 1) throw new GitError("fatal: name one branch or commit to merge");
  const theirs = resolve(repo, refs[0]);
  const ours = headCommit(repo);
  if (isAncestor(repo, theirs, ours)) return "Already up to date.";
  if (isAncestor(repo, ours, theirs) && !noFf) {
    // Our commit is in their history: nothing to combine, just move forward.
    advanceHead(repo, theirs);
    return `Updating ${ours}..${theirs}\nFast-forward`;
  }
  const id = addCommit(repo, [ours, theirs], `Merge ${refs[0]} into ${"branch" in repo.head ? repo.head.branch : "HEAD"}`);
  advanceHead(repo, id);
  return `Merge made by the 'ort' strategy.\n[${where(repo)} ${id}] ${repo.commits.get(id) .message}`;
}

/** The commits on HEAD's side that `onto` doesn't have, oldest first. */
function commitsToReplay(repo      , from        , onto        )           {
  const theirs = ancestors(repo, onto);
  const mine = ancestors(repo, from);
  return repo.order.filter((id) => mine.has(id) && !theirs.has(id) && repo.commits.get(id) .parents.length < 2);
}

function rebase(repo      , args          )         {
  if (args.length !== 1) throw new GitError("fatal: name the branch to rebase onto, e.g. git rebase main");
  const onto = resolve(repo, args[0]);
  const head = headCommit(repo);
  if (isAncestor(repo, head, onto)) {
    advanceHead(repo, onto); // nothing of ours to replay: just catch up
    return `Fast-forwarded ${where(repo)} to ${args[0]}.`;
  }
  if (isAncestor(repo, onto, head)) return "Current branch is up to date."; // already on top
  const todo = commitsToReplay(repo, head, onto);
  if (todo.length === 0) return "Current branch is up to date.";
  // Replay each commit on top of `onto`. The copies are new commits with
  // new ids (shown with a ' here); the originals stay, now unreachable.
  let base = onto;
  for (const id of todo) {
    const original = repo.commits.get(id) ;
    base = addCommit(repo, [base], original.message, primed(repo, id));
  }
  advanceHead(repo, base);
  return `Successfully rebased and updated ${where(repo)}: replayed ${todo.join(", ")} onto ${args[0]}.`;
}

function primed(repo      , id        )         {
  let next = `${id}'`;
  while (repo.commits.has(next)) next += "'";
  return next;
}

function cherryPick(repo      , args          )         {
  if (args.length === 0) throw new GitError("fatal: name the commit(s) to cherry-pick");
  const out           = [];
  for (const ref of args) {
    const id = resolve(repo, ref);
    const original = repo.commits.get(id) ;
    if (original.parents.length > 1) throw new GitError(`error: commit ${id} is a merge; cherry-picking merges isn't supported here`);
    if (isAncestor(repo, id, headCommit(repo))) throw new GitError(`error: ${id} is already in this branch's history`);
    const copy = addCommit(repo, [headCommit(repo)], original.message, primed(repo, id));
    advanceHead(repo, copy);
    out.push(`[${where(repo)} ${copy}] ${original.message}`);
  }
  return out.join("\n");
}

function reset(repo      , args          )         {
  const refs = args.filter((a) => !a.startsWith("--"));
  const id = resolve(repo, refs[0] ?? "HEAD");
  advanceHead(repo, id);
  return `HEAD is now at ${id} ${repo.commits.get(id) .message}`;
}

function tag(repo      , args          )         {
  if (args.length === 0) return [...repo.tags.keys()].sort().join("\n");
  const name = checkName(args[0], "tag");
  if (repo.tags.has(name)) throw new GitError(`fatal: tag '${name}' already exists`);
  repo.tags.set(name, resolve(repo, args[1] ?? "HEAD"));
  return "";
}

/** Like `git log --oneline`: first-parent history from HEAD (or a ref). */
function log(repo      , args          )         {
  const refs = args.filter((a) => !a.startsWith("-"));
  const lines           = [];
  const shown = new Set        ();
  // Newest first by creation order among everything reachable, as git log does.
  const reachable = ancestors(repo, resolve(repo, refs[0] ?? "HEAD"));
  for (const id of [...repo.order].reverse()) {
    if (!reachable.has(id) || shown.has(id)) continue;
    shown.add(id);
    const labels = labelsFor(repo, id);
    lines.push(`${id}${labels.length ? ` (${labels.join(", ")})` : ""} ${repo.commits.get(id) .message}`);
  }
  return lines.join("\n");
}

/** Names pointing at a commit, as git log decorates them: HEAD -> main, tag: v1. */
export function labelsFor(repo      , id        )           {
  const out           = [];
  const headBranch = "branch" in repo.head ? repo.head.branch : null;
  if (!headBranch && repo.head.detached === id) out.push("HEAD");
  for (const [name, target] of repo.branches) {
    if (target === id) out.push(name === headBranch ? `HEAD -> ${name}` : name);
  }
  for (const [name, target] of repo.tags) if (target === id) out.push(`tag: ${name}`);
  return out;
}

/** Commits no branch, tag or HEAD can reach: what `git gc` would eventually delete. */
export function unreachable(repo      )              {
  const live = new Set        ();
  for (const id of [headCommit(repo), ...repo.branches.values(), ...repo.tags.values()]) {
    for (const c of ancestors(repo, id)) live.add(c);
  }
  return new Set(repo.order.filter((id) => !live.has(id)));
}
