import { test } from "node:test";
import assert from "node:assert/strict";
import { GitError, type Repo, ancestors, headCommit, newRepo, resolve, run, tokenize, unreachable } from "../src/repo.ts";
import { layout } from "../src/layout.ts";
import { MISSIONS } from "../src/missions.ts";

function repoAfter(...lines: string[]): Repo {
  const repo = newRepo();
  for (const line of lines) run(repo, line);
  return repo;
}

const parents = (repo: Repo, id: string) => repo.commits.get(id)!.parents;

test("tokenize keeps quoted messages together", () => {
  assert.deepEqual(tokenize(`git commit -m "fix the bug"`), ["git", "commit", "-m", "fix the bug"]);
  assert.deepEqual(tokenize(`  commit -m 'one'  `), ["commit", "-m", "one"]);
  assert.deepEqual(tokenize(""), []);
});

test("commit adds a child of HEAD and moves the current branch", () => {
  const repo = newRepo();
  assert.equal(run(repo, `git commit -m "first"`), "[main C1] first");
  run(repo, "commit");
  assert.equal(headCommit(repo), "C2");
  assert.deepEqual(parents(repo, "C2"), ["C1"]);
  assert.equal(repo.branches.get("main"), "C2");
  assert.equal(repo.commits.get("C2")!.message, "Commit 2");
});

test("branch creates a pointer without moving HEAD; checkout moves HEAD", () => {
  const repo = repoAfter("commit", "branch feature");
  assert.equal(repo.branches.get("feature"), "C1");
  assert.deepEqual(repo.head, { branch: "main" });
  run(repo, "commit");
  assert.equal(repo.branches.get("feature"), "C1", "feature stays put");
  assert.equal(run(repo, "checkout feature"), "Switched to branch 'feature'");
  run(repo, "commit");
  assert.deepEqual(parents(repo, "C3"), ["C1"]);
  assert.equal(repo.branches.get("main"), "C2");
  assert.equal(run(repo, "branch"), "* feature\n  main");
});

test("checkout -b and switch -c create and move", () => {
  const repo = repoAfter("checkout -b a", "commit", "switch -c b", "commit");
  assert.deepEqual(repo.head, { branch: "b" });
  assert.equal(repo.branches.get("a"), "C1");
  assert.equal(repo.branches.get("b"), "C2");
  assert.throws(() => run(repo, "switch C1"), /switch only moves to branches/);
});

test("resolve understands ids, branches, tags, HEAD~n and ^n", () => {
  const repo = repoAfter("commit", "commit", "commit", "tag v1 C1");
  assert.equal(resolve(repo, "HEAD"), "C3");
  assert.equal(resolve(repo, "HEAD~2"), "C1");
  assert.equal(resolve(repo, "main^"), "C2");
  assert.equal(resolve(repo, "main^^"), "C1");
  assert.equal(resolve(repo, "v1"), "C1");
  assert.equal(resolve(repo, "C0"), "C0");
  assert.throws(() => resolve(repo, "HEAD~9"), /past the first commit/);
  assert.throws(() => resolve(repo, "nope"), /not a valid object name/);
  run(repo, "checkout -b side C1");
  run(repo, "commit");
  run(repo, "checkout main");
  run(repo, "merge side");
  assert.equal(resolve(repo, "HEAD^2"), "C4", "^2 is the merged-in parent");
  assert.equal(resolve(repo, "HEAD^1"), "C3");
});

test("merge fast-forwards when possible", () => {
  const repo = repoAfter("checkout -b feature", "commit", "commit", "checkout main");
  const before = repo.commits.size;
  assert.match(run(repo, "merge feature"), /Fast-forward/);
  assert.equal(repo.branches.get("main"), "C2");
  assert.equal(repo.commits.size, before, "no new commit");
  assert.equal(run(repo, "merge feature"), "Already up to date.");
});

test("merge --no-ff and diverged merges make a commit with two parents", () => {
  let repo = repoAfter("checkout -b feature", "commit", "checkout main", "merge --no-ff feature");
  assert.deepEqual(parents(repo, "C2"), ["C0", "C1"]);

  repo = repoAfter("checkout -b feature", "commit", "commit", "checkout main", "commit");
  const out = run(repo, "merge feature");
  assert.match(out, /Merge made by the 'ort' strategy/);
  const merge = repo.branches.get("main")!;
  assert.deepEqual(parents(repo, merge), ["C3", "C2"], "first parent is ours");
  assert.equal(repo.commits.get(merge)!.message, "Merge feature into main");
  assert.equal(run(repo, "merge feature"), "Already up to date.");
});

test("rebase replays only our commits, as new commits, onto the target", () => {
  const repo = repoAfter("checkout -b topic", "commit -m a", "commit -m b", "checkout main", "commit -m hotfix", "checkout topic");
  const out = run(repo, "rebase main");
  assert.match(out, /replayed C1, C2 onto main/);
  const tip = repo.branches.get("topic")!;
  assert.equal(tip, "C2'");
  assert.deepEqual(parents(repo, "C2'"), ["C1'"]);
  assert.deepEqual(parents(repo, "C1'"), ["C3"], "now on top of main's hotfix");
  assert.equal(repo.commits.get("C1'")!.message, "a");
  // The originals still exist but nothing points to them any more.
  assert.deepEqual([...unreachable(repo)].sort(), ["C1", "C2"]);
  assert.equal(run(repo, "rebase main"), "Current branch is up to date.");
  // main can now fast-forward to topic: a straight line.
  run(repo, "checkout main");
  assert.match(run(repo, "merge topic"), /Fast-forward/);
});

test("rebasing twice gives fresh ids, and rebase onto a descendant fast-forwards", () => {
  const repo = repoAfter("checkout -b t", "commit", "checkout main", "commit", "checkout t", "rebase main", "checkout main", "commit", "checkout t", "rebase main");
  assert.equal(repo.branches.get("t"), "C1''");
  const behind = repoAfter("branch old", "commit", "commit", "checkout old");
  assert.match(run(behind, "rebase main"), /Fast-forwarded old/);
  assert.equal(behind.branches.get("old"), "C2");
});

test("cherry-pick copies one commit onto HEAD", () => {
  const repo = repoAfter("checkout -b feature", "commit -m useful", "commit -m wip", "checkout main");
  assert.equal(run(repo, "cherry-pick C1"), "[main C1'] useful");
  assert.deepEqual(parents(repo, "C1'"), ["C0"]);
  assert.throws(() => run(repo, "cherry-pick C1'"), /already in this branch's history/);
  assert.throws(() => run(repo, "cherry-pick"), /name the commit/);
});

test("reset moves the branch back, leaving commits unreachable", () => {
  const repo = repoAfter("commit", "commit", "commit");
  assert.equal(run(repo, "reset --hard HEAD~2"), "HEAD is now at C1 Commit 1");
  assert.equal(repo.branches.get("main"), "C1");
  assert.deepEqual([...unreachable(repo)].sort(), ["C2", "C3"]);
  run(repo, "reset C3"); // ids still work: like finding them in the reflog
  assert.equal(unreachable(repo).size, 0);
});

test("detached HEAD: commits move HEAD only, and a branch rescues them", () => {
  const repo = repoAfter("commit", "commit");
  assert.match(run(repo, "checkout HEAD~1"), /detached HEAD/);
  assert.deepEqual(repo.head, { detached: "C1" });
  assert.equal(run(repo, "commit -m experiment"), "[detached HEAD C3] experiment");
  assert.deepEqual(repo.head, { detached: "C3" });
  assert.equal(repo.branches.get("main"), "C2", "main didn't move");
  assert.match(run(repo, "branch"), /^\* \(HEAD detached at C3\)/);
  run(repo, "checkout main");
  assert.ok(unreachable(repo).has("C3"), "leaving it loses it");
  run(repo, "branch rescue C3");
  assert.equal(unreachable(repo).size, 0);
});

test("branch -d refuses unmerged work; -D forces; checks names", () => {
  const repo = repoAfter("checkout -b feature", "commit", "checkout main");
  assert.throws(() => run(repo, "branch -d feature"), /not fully merged/);
  assert.match(run(repo, "branch -D feature"), /Deleted branch feature \(was C1\)/);
  assert.throws(() => run(repo, "branch -d main"), /while you are on it/);
  assert.throws(() => run(repo, "branch main"), /already exists/);
  assert.throws(() => run(repo, "branch HEAD"), /not a valid branch name/);
  assert.throws(() => run(repo, "branch C5"), /not a valid branch name/);
  assert.throws(() => run(repo, "branch -bad"), /not a valid/);
  run(repo, "branch merged");
  assert.match(run(repo, "branch -d merged"), /Deleted/);
  run(repo, "commit");
  run(repo, "branch -f old C0");
  assert.equal(repo.branches.get("old"), "C0");
});

test("tags, log and status", () => {
  const repo = repoAfter(`commit -m "add parser"`, "tag v1.0", "checkout -b feature", `commit -m "add printer"`);
  assert.throws(() => run(repo, "tag v1.0"), /already exists/);
  assert.equal(run(repo, "tag"), "v1.0");
  assert.equal(run(repo, "log"), ["C2 (HEAD -> feature) add printer", "C1 (main, tag: v1.0) add parser", "C0 Initial commit"].join("\n"));
  assert.equal(run(repo, "log main"), "C1 (main, tag: v1.0) add parser\nC0 Initial commit");
  assert.match(run(repo, "status"), /On branch feature/);
});

test("unknown commands and failed commands are errors", () => {
  const repo = newRepo();
  assert.throws(() => run(repo, "git push"), (e: unknown) => e instanceof GitError && /isn't supported/.test(e.message));
  assert.throws(() => run(repo, ""), GitError);
  assert.throws(() => run(repo, "commit --amend"), /unknown option/);
  assert.throws(() => run(repo, "merge"), /name one branch/);
  assert.throws(() => run(repo, "checkout"), /say which branch/);
});

test("random command sequences keep the repository consistent", () => {
  // A small fuzz test: whatever is typed, every pointer must point at a
  // real commit, parents must be older than children, and HEAD valid.
  let seed = 7;
  const rand = (n: number) => ((seed = (seed * 1103515245 + 12345) % 2 ** 31), seed % n);
  for (let round = 0; round < 200; round++) {
    const repo = newRepo();
    for (let step = 0; step < 30; step++) {
      const names = [...repo.branches.keys()];
      const pick = () => (rand(3) === 0 ? repo.order[rand(repo.order.length)] : names[rand(names.length)]);
      const cmds = [
        "commit", "commit", `branch b${rand(4)}`, `checkout ${pick()}`, `merge ${pick()}`, `rebase ${pick()}`,
        `cherry-pick ${pick()}`, `reset --hard HEAD~${rand(3)}`, `branch -d ${pick()}`, `checkout -b n${rand(9)}`,
      ];
      try {
        run(repo, cmds[rand(cmds.length)]);
      } catch (e) {
        if (!(e instanceof GitError)) throw e;
      }
      const position = new Map(repo.order.map((id, i) => [id, i]));
      for (const [id, c] of repo.commits) {
        for (const p of c.parents) assert.ok(position.get(p)! < position.get(id)!, `${p} must be older than ${id}`);
      }
      for (const target of [...repo.branches.values(), ...repo.tags.values(), headCommit(repo)]) {
        assert.ok(repo.commits.has(target));
      }
      if ("branch" in repo.head) assert.ok(repo.branches.has(repo.head.branch));
      assert.equal(repo.order.length, repo.commits.size);
    }
  }
});

test("layout: one column per commit, main on top, branches on their own rows", () => {
  const repo = repoAfter("checkout -b feature", "commit", "checkout main", "commit", "merge feature");
  const lay = layout(repo);
  const row = (id: string) => lay.nodes.find((n) => n.id === id)!.row;
  assert.equal(lay.cols, 4);
  assert.deepEqual(lay.nodes.map((n) => n.col), [0, 1, 2, 3]);
  assert.equal(row("C0"), 0);
  assert.equal(row("C2"), 0);
  assert.equal(row("C3"), 0, "the merge is on main");
  assert.equal(row("C1"), 1, "feature's own commit is below");
  assert.equal(lay.edges.length, 4);
  assert.deepEqual(lay.nodes.find((n) => n.id === "C3")!.labels, ["HEAD -> main"]);
  assert.ok(lay.nodes.find((n) => n.id === "C3")!.head);

  run(repo, "reset --hard C2");
  const after = layout(repo);
  assert.ok(after.nodes.find((n) => n.id === "C3")!.unreachable);
  assert.ok(!after.nodes.find((n) => n.id === "C1")!.unreachable, "feature still points at C1");
});

test("missions are detected", () => {
  const [merge, rebase, rescue] = MISSIONS;
  assert.ok(!merge.done(newRepo()));
  assert.ok(merge.done(repoAfter("checkout -b feature", "commit", "commit", "checkout main", "commit", "merge feature")));
  assert.ok(!merge.done(repoAfter("checkout -b feature", "commit", "checkout main", "commit", "merge feature")), "needs two feature commits");
  assert.ok(!merge.done(repoAfter("checkout -b feature", "commit", "commit", "checkout main", "merge feature")), "fast-forward isn't a merge commit");

  assert.ok(rebase.done(repoAfter("checkout -b topic", "commit", "commit", "checkout main", "commit", "checkout topic", "rebase main")));
  assert.ok(!rebase.done(repoAfter("checkout -b topic", "commit", "commit", "checkout main", "commit", "checkout topic", "merge main")));

  assert.ok(rescue.done(repoAfter("commit", "commit", "checkout HEAD~1", "commit", "branch rescue")));
  assert.ok(!rescue.done(repoAfter("commit", "branch rescue")));
  assert.ok(!rescue.done(repoAfter("commit", "checkout -b rescue", "commit")), "made on a branch from the tip");
});

test("ancestors follows both parents of a merge", () => {
  const repo = repoAfter("checkout -b f", "commit", "checkout main", "commit", "merge f");
  assert.deepEqual([...ancestors(repo, "C3")].sort(), ["C0", "C1", "C2", "C3"]);
});
