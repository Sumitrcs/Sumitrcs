# raftsim

[![CI](https://github.com/Sumitrcs/raftsim/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/raftsim/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**The Raft consensus algorithm in Go, with a deterministic network simulator that tries hard to break it.** Raft keeps a cluster of servers agreeing on one log even when machines crash and messages get lost; etcd, Consul and CockroachDB all use it. This version has leader election and log replication in about 400 readable lines with no dependencies. The simulator drops, delays, duplicates and reorders messages, partitions the network and crashes nodes, and checks Raft's safety rules after every tick. The same seed always replays exactly the same run.

```text
$ raftsim partition
t=11    n3 starts an election for term 1
t=12    n2 starts an election for term 1
t=13    n3 becomes leader for term 1
t=14    n2 steps down to follower (term 1)
t=40    client sends "set x 1" to leader n3
t=44    n3 commits "set x 1" at index 2
t=50    network partitioned: [[3 4] [0 1 2]]
t=50    client sends "set x 99" to old leader n3 (cut off)
t=63    n2 starts an election for term 2
t=65    n2 becomes leader for term 2
t=110   client sends "set x 2" to leader n2
t=114   n2 commits "set x 2" at index 4
t=120   network healed
t=123   n3 steps down to follower (term 2)

partition: 160 ticks, 481 messages sent, 112 lost
node  role       term  log  commit  applied commands
n0    follower      2    4       4  set x 1, set x 2
n1    follower      2    4       4  set x 1, set x 2
n2    leader        2    4       4  set x 1, set x 2
n3    follower      2    4       4  set x 1, set x 2
n4    follower      2    4       4  set x 1, set x 2
safety checks passed on every tick
```

In this run the old leader n3 was cut off with only one follower. It accepted `set x 99` but could never commit it, because it couldn't reach a majority. The other three elected n2, which carried on. When the network healed, n3 saw the higher term, stepped down, and its uncommitted entry was replaced. No node ever applied `set x 99`.

```text
$ raftsim -q chaos
chaos: 3200 ticks, 8108 messages sent, 2552 lost
node  role       term  log  commit  applied commands
n0    follower    114  109     109  96 commands, last "cmd-2941"
n1    follower    114  109     109  96 commands, last "cmd-2941"
n2    follower    114  109     109  96 commands, last "cmd-2941"
n3    leader      114  109     109  96 commands, last "cmd-2941"
n4    follower    114  109     109  96 commands, last "cmd-2941"
safety checks passed on every tick
```

## Run it

```bash
go run ./cmd/raftsim                  # basic: elect a leader, replicate 3 commands
go run ./cmd/raftsim partition        # the run above
go run ./cmd/raftsim crash            # a follower crashes, then catches up
go run ./cmd/raftsim chaos            # 3000 ticks of everything going wrong
go run ./cmd/raftsim -nodes 7 -seed 42 chaos
go test -race ./...
```

## How it works

```text
raft/raft.go       one Raft server: a state machine with no goroutines or clocks
raft/sim.go        the simulated network, partitions, crashes and safety checks
cmd/raftsim/       the command-line scenarios
```

### The problem

You want a key-value store that keeps working when a server dies, so you run five copies. Now they have to agree on the order of writes: if one server applies `set x 1` then `set x 2` and another applies them the other way round, they disagree forever. Raft's answer is to keep a **replicated log**: one **leader** decides the order, copies each command to the others, and a command counts as done (**committed**) once a **majority** has stored it. Any two majorities of five servers share at least one server, and that overlap is what makes it safe.

### A node is just a state machine

`raft.Node` has no threads, timers or sockets. It has two methods:

- `Tick()` says one unit of time has passed;
- `Step(msg)` delivers a message.

Both return the messages the node wants to send. Because nothing happens unless the simulator calls them, a whole cluster runs in one goroutine, in a fixed order, from one random seed. When a test fails you get the seed and can replay the exact history. etcd's Raft library uses the same design for the same reason.

### 1. Leader election

Time is divided into numbered **terms**, and each term has at most one leader.

- A follower that hears nothing from a leader for its **election timeout** becomes a **candidate**. It starts a new term, votes for itself and sends `RequestVote` to everyone.
- Each node votes for at most one candidate per term. A candidate with votes from a majority becomes leader and starts sending heartbeats (empty `AppendEntries`).
- The timeout is random (10–19 ticks). Otherwise every follower would time out at the same moment, they would all vote for themselves, and nobody would ever win.
- Any message with a higher term makes the receiver update its term and step down. That's how a leader that was cut off learns it has been replaced (t=123 in the run above).

### 2. Log replication

The leader appends each client command to its log and sends it in `AppendEntries`, together with the index and term of the entry just before it. A follower accepts only if it has that same entry. Because of this check, two logs that agree at some index agree on everything before it. That's the **Log Matching** property.

If the follower doesn't match, it says no and gives a hint about where to retry. The leader backs up and resends from there. A follower with conflicting entries from an old leader has them overwritten, but only from the first real conflict. A delayed, older message must not erase newer entries.

### 3. The two rules that make it safe

**Vote only for an up-to-date candidate.** A node refuses its vote if its own log is more up to date than the candidate's: the log with the later last term wins, and with equal terms the longer log wins. A committed entry is on a majority, and a winning candidate needs a majority of votes. Those two majorities overlap, so the candidate must have every committed entry.

**Commit only entries from your own term.** This is the subtle one, Figure 8 in the paper. An entry from an *older* term can be on a majority and still be overwritten by a later leader. So a leader counts replicas only for entries of its *current* term; when one of those commits, every entry before it commits too. To avoid waiting for the next client command, a new leader appends an empty **no-op** entry straight away, which you can see as the extra index in the logs above.

### 4. The simulator tries to break it

`Cluster` holds every node and a queue of messages in flight. Each message:

- is lost with probability `Drop`;
- may be delivered twice (`Duplicate`);
- takes a random `MinDelay`–`MaxDelay` ticks, so messages arrive out of order.

`Partition` splits the nodes into groups that can't talk to each other. `Crash` stops a node, and `Recover` restarts it with only its persistent state: term, vote and log. Its commit index and applied commands are lost.

After every tick, `CheckSafety` checks the guarantees from the Raft paper:

- **Election safety:** never two leaders in the same term.
- **Log matching:** if two logs have the same entry at an index, they're identical up to it.
- **State machine safety:** every node applied the same commands in the same order.

## How it's tested

- **Unit tests** for each rule:
  - voting: up-to-date logs, one vote per term, and refusing old terms;
  - follower log repair, including the fast backup hint, ignoring stale messages, and not truncating on a delayed message;
  - the Figure 8 rule and the no-op.
- **Scenario tests:**
  - exactly one leader in 1-, 3-, 5- and 7-node clusters, and no re-election on a healthy network;
  - 200 commands replicated in order;
  - a minority can't commit, and the old leader steps down after healing;
  - a crashed node catches up on 300 missed entries (more than one batch);
  - no commits and no new leader while every node is isolated, then recovery after healing.
- **Chaos test:** 300 seeds × 1,500 ticks of drops, delays, duplicates, partitions and crashes on 3, 5 and 7 nodes. Safety is checked after every tick. Then the network is healed and every node must apply a final command (liveness).
- **Replay test:** the same seed gives the same event log.
- **Mutation-checked:** the tests fail if you break any of these:
  - the up-to-date vote check;
  - the one-vote-per-term rule;
  - conflict truncation;
  - the current-term commit rule;
  - the no-op.
- Runs under `go test -race`, with `go vet` and `gofmt` in CI.

## What you'll learn

- What consensus is, and why majorities (quorums) make it work
- Raft's leader election, terms, and randomized timeouts
- Log replication, the consistency check, and repairing a follower's log
- The two safety rules, including the subtle Figure 8 case
- Designing a protocol as a pure state machine so it can be tested deterministically
- Simulation testing: injecting failures and checking invariants on every step, the way real distributed databases are tested

## Try it yourself

1. **Add a key-value store.** Apply `set k v` commands to a `map` on each node, and check that all the maps are equal at the end.
2. **Snapshots.** Logs grow forever. When the log passes 1,000 entries, save the state machine and drop the log prefix. Followers that fall too far behind then need an `InstallSnapshot` message.
3. **Pre-vote.** A node that was isolated keeps raising its term, then disrupts the cluster when it rejoins (run `raftsim partition` and watch the terms). Raft's PreVote extension fixes this; add it and compare.
4. **Break it on purpose.** Remove the `upToDate` check in `handleRequestVote` and run `go test ./...`. Which test catches it, and what does the failure say?
5. **Membership changes.** Add a way to grow a 3-node cluster to 5 without ever having two majorities at once.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)). Based on the Raft paper by Diego Ongaro and John Ousterhout (2014).
