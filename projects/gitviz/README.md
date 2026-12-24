# gitviz

[![CI](https://github.com/Sumitrcs/gitviz/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/gitviz/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**Learn git branching by doing it.** Type real git commands (`commit`, `branch`, `checkout`, `merge`, `rebase`, `reset`, `cherry-pick`) and watch the commit graph redraw after each one. It runs in your browser, needs no install, and never touches a real repository. **[Try it live](https://sumitrcs.github.io/gitviz/)**

![gitviz after a branch and a merge](docs/screenshot.png)

Most people who find git confusing are missing one picture: **commits form a graph, and branches are just labels pointing into it.** Once you can see that, `merge`, `rebase` and `reset` stop being spells. This tool draws that picture for every command you type.

Behind the page is a small model of git's history (about 350 lines of TypeScript) with no dependencies, written to be read.

```text
$ git checkout -b topic
Switched to a new branch 'topic'
$ git commit -m "step 1"
[topic C1] step 1
$ git commit -m "step 2"
[topic C2] step 2
$ git checkout main
Switched to branch 'main'
$ git commit -m "hotfix"
[main C3] hotfix
$ git checkout topic
Switched to branch 'topic'
$ git rebase main
Successfully rebased and updated topic: replayed C1, C2 onto main.
```

After the rebase the graph shows `C1'` and `C2'` sitting on top of `C3`, and the original `C1` and `C2` fade out, because nothing points to them any more.

## Features

- Commands: `commit [-m]`, `branch [-d|-D|-f]`, `checkout [-b]`, `switch [-c|--detach]`, `merge [--no-ff]`, `rebase`, `cherry-pick`, `reset [--hard]`, `tag`, `log`, `status`
- References: `main`, `v1.0`, `C3`, `HEAD`, `HEAD~2`, `main^`, `HEAD^2` (the second parent of a merge)
- Git's own messages and errors, such as "not fully merged", "detached HEAD" and "Already up to date."
- **Unreachable commits** are drawn faded, so you can see what `reset` and `rebase` leave behind
- Three **missions** that check themselves: branch and merge, rebase instead, rescue a detached HEAD
- Undo, start over, ↑/↓ command history, click a commit to insert its id
- **Share**: every command is saved in the URL, so a link replays your exact history
- Works on phones; follows dark mode

## Run it locally

```bash
npm test             # 19 tests of the git model (Node 22.18+, no packages to install)
node build.mjs       # src/*.ts → dist/*.js for the browser
npx serve .          # then open http://localhost:3000
```

## How it works

```text
src/repo.ts      the git model: commits, branches, HEAD, and every command
src/layout.ts    which row and column each commit is drawn at
src/missions.ts  the exercises and their checks
src/app.ts       the page: the terminal, drawing the SVG, undo, sharing
```

### 1. A repository is commits plus pointers

```ts
interface Commit { id: string; parents: string[]; message: string }
interface Repo {
  commits: Map<string, Commit>;
  branches: Map<string, string>;  // branch name → commit id
  tags: Map<string, string>;
  head: { branch: string } | { detached: string };
}
```

That's all there is. A **commit** records its parent: none for the first commit, one normally, two for a merge. A **branch** is only a name holding a commit id, which is why making one is instant in real git. **HEAD** says where you are. Usually it's *on a branch*, so new commits move that branch forward. Sometimes it's *detached*, pointing straight at a commit.

(This model leaves out files, which a real commit also snapshots. That's a deliberate choice: the shape of history is what makes branching hard to learn.)

### 2. Every command creates commits and moves pointers

- **`commit`**: make a new commit whose parent is HEAD's commit, then move the current branch to it.
- **`branch x`**: add a name pointing at HEAD's commit. Nothing else changes.
- **`checkout x`**: change what HEAD points to.
- **`reset --hard HEAD~2`**: move the current branch back two commits. The two commits still exist; nothing points to them any more.

### 3. Merge: fast-forward or a merge commit

To merge `feature` into `main`, ask: *is main's commit already in feature's history?* (Walk back from feature through the parents and see whether you reach it.)

- **Yes**: main is simply behind. Moving the `main` label forward to feature's commit is a **fast-forward**, and no new commit is needed.
- **No**: the two lines have diverged. Make a **merge commit** with two parents, ours first.

If feature's commit is already in main's history, the answer is "Already up to date."

### 4. Rebase: replaying commits

`git rebase main` on `topic` finds the commits on topic that main doesn't have, then makes a **copy** of each, in order, on top of main. A copy has a new parent, so it is a new commit with a new id; real git makes a new hash, and here it gets a `'`, as in `C1'`. The `topic` label moves to the last copy.

The originals aren't changed. Git commits never change. They just become unreachable. That's why rebasing commits you've already shared causes trouble: other people still have the originals.

### 5. Reachability

Many commands come down to one question: *which commits can I reach by walking parents from here?* `ancestors()` answers it with a depth-first search, which:

- decides fast-forward versus merge;
- finds what rebase must replay;
- stops `branch -d` from deleting unmerged work;
- finds the **unreachable** commits, which are drawn faded. Real git deletes those eventually, in `git gc`.

### 6. Drawing the graph

Each commit gets its own column, in the order it was made, so time runs left to right. For rows, `main` claims every commit along its first-parent line first, so it's always the top row. Then each other branch claims the commits along its line that are still unclaimed. Edges are SVG paths: straight within a row, an S-curve between rows.

### 7. Undo and share links

Before each command, the app saves a copy of the repository, which is cheap because commits are shared between copies. Undo just puts the copy back. The commands typed so far are also written into the URL after `#`. Opening a shared link starts a fresh repository and replays them, which works because every command is deterministic.

## How it's tested

There are 19 tests in `test/repo.test.ts`, run by Node's built-in test runner. They check:

- every command's effect on commits and pointers, and git's messages;
- references like `HEAD~2` and `HEAD^2`;
- fast-forward, `--no-ff` and diverged merges;
- rebase: what's replayed, new ids, a second rebase, already up to date;
- cherry-pick, reset and unreachable commits;
- detached HEAD and rescuing it;
- branch deletion safety and invalid names;
- the layout rows, and each mission's check, positive and negative.

There's also a **fuzz test**. It runs 200 random sequences of 30 commands, including invalid ones. After every step it checks that:

- every branch, tag and HEAD points at a real commit;
- every parent is older than its child;
- HEAD's branch exists.

The page itself was checked with Playwright on desktop and at 390px wide: commands, examples, undo, share-link replay, no console errors and no horizontal scroll.

## What you'll learn

- Git's actual data model: a graph of commits, with branches and HEAD as movable pointers
- Precisely what merge, fast-forward, rebase, cherry-pick and reset do to that graph
- Graph reachability with depth-first search, and how one function answers many questions
- Writing a command interpreter: tokenizing, parsing options, git-style error messages
- Drawing a graph as SVG, and laying it out in rows
- Undo with immutable snapshots, and state shared through the URL
- Testing with invariants and fuzzing, not just examples

## Try it yourself

1. **Interactive rebase.** Add `rebase -i`-style squashing: `squash C2 C3` replaces two commits with one.
2. **Remotes.** Add an `origin` with `fetch`, `push` and `pull`, drawn as `origin/main` labels, and show why a push is rejected after someone else pushed.
3. **Merge conflicts.** Give each commit a tiny file map ({ "a.txt": "hello" }) and detect when both sides changed the same file.
4. **A reflog.** Record every position HEAD has been at, and add `git reflog` so unreachable commits can be found by name.
5. **More missions.** Write a mission for `cherry-pick` and one for undoing a bad merge with `reset`.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
