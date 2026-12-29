# Git basics

Git stores snapshots of your project, not differences. Each commit points to a tree of files and to its parent commit, so the history forms a chain you can walk back through.

A branch is just a name that points at a commit. Creating a branch is cheap, which is why Git encourages a new branch for every feature or bug fix. Merging joins two lines of history back together.

Before you commit, git add moves changes into the staging area. This lets you commit only part of your work and keep each commit focused on one change.
