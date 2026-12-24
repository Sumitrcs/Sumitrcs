// Built from src/missions.ts by build.mjs. Edit the .ts file, not this one.
// Small exercises with a check, shown next to the graph.
import {            ancestors } from "./repo.js";

                          
                
                
                                
 

function mainTip(repo      )                     {
  return repo.branches.get("main");
}

export const MISSIONS            = [
  {
    title: "Branch and merge",
    steps: "Make a branch called feature, commit twice on it, go back to main, commit once, then merge feature into main.",
    done: (repo) => {
      const tip = mainTip(repo);
      const feature = repo.branches.get("feature");
      if (!tip || !feature) return false;
      // A merge commit on main whose second parent brings in feature...
      const merge = [...ancestors(repo, tip)].find((id) => {
        const c = repo.commits.get(id) ;
        return c.parents.length === 2 && ancestors(repo, c.parents[1]).has(feature);
      });
      if (!merge) return false;
      // ...and feature had at least two commits of its own.
      const before = ancestors(repo, repo.commits.get(merge) .parents[0]);
      return [...ancestors(repo, feature)].filter((id) => !before.has(id)).length >= 2;
    },
  },
  {
    title: "Rebase instead",
    steps: "On a branch called topic, make two commits. Commit once on main. Then, on topic, run git rebase main. The history becomes one straight line.",
    done: (repo) => {
      const topic = repo.branches.get("topic");
      const tip = mainTip(repo);
      if (!topic || !tip || topic === tip) return false;
      const history = ancestors(repo, topic);
      const linear = [...history].every((id) => repo.commits.get(id) .parents.length < 2);
      const replayed = [...history].filter((id) => id.endsWith("'")).length >= 2;
      return linear && replayed && history.has(tip);
    },
  },
  {
    title: "Rescue a detached HEAD",
    steps: "Check out an old commit (git checkout HEAD~1 or an id), make a commit there, then keep it by creating a branch named rescue.",
    done: (repo) => {
      const rescue = repo.branches.get("rescue");
      if (!rescue) return false;
      // The rescued commit isn't on main, but sits on top of an older main commit.
      const main = mainTip(repo);
      if (!main || ancestors(repo, main).has(rescue)) return false;
      const parent = repo.commits.get(rescue) .parents[0];
      return parent !== undefined && parent !== main && ancestors(repo, main).has(parent);
    },
  },
];
