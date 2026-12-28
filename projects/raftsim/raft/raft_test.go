package raft

import (
	"fmt"
	"slices"
	"testing"
)

// run steps the cluster, checking safety after every tick.
func run(t *testing.T, c *Cluster, ticks int, leaders map[int]int) {
	t.Helper()
	for i := 0; i < ticks; i++ {
		c.Step()
		if err := c.CheckSafety(leaders); err != nil {
			t.Fatal(err)
		}
	}
}

func commands(entries []Entry) []string {
	var out []string
	for _, e := range entries {
		if e.Command != "" {
			out = append(out, e.Command)
		}
	}
	return out
}

func TestElectsExactlyOneLeader(t *testing.T) {
	for _, size := range []int{1, 3, 5, 7} {
		c := NewCluster(size, DefaultConfig, Reliable, int64(size))
		leaders := map[int]int{}
		run(t, c, 100, leaders)
		l := c.Leader()
		if l == nil {
			t.Fatalf("%d nodes: no leader after 100 ticks", size)
		}
		count := 0
		for _, n := range c.Nodes {
			if n.Role == Leader {
				count++
			}
			if n.Term != l.Term || (n.ID != l.ID && n.Leader != l.ID) {
				t.Errorf("%d nodes: n%d is in term %d following n%d; leader n%d term %d", size, n.ID, n.Term, n.Leader, l.ID, l.Term)
			}
		}
		if count != 1 {
			t.Errorf("%d nodes: %d leaders", size, count)
		}
		// With a healthy leader, nobody starts another election.
		term := l.Term
		run(t, c, 500, leaders)
		if c.Leader() != l || l.Term != term {
			t.Errorf("%d nodes: leadership changed on a healthy network", size)
		}
	}
}

func TestReplicatesCommandsInOrder(t *testing.T) {
	c := NewCluster(5, DefaultConfig, Reliable, 1)
	leaders := map[int]int{}
	run(t, c, 60, leaders)
	var want []string
	for i := 0; i < 200; i++ {
		cmd := fmt.Sprintf("set x %d", i)
		if !c.Propose(cmd) {
			t.Fatal("no leader to propose to")
		}
		want = append(want, cmd)
		if i%7 == 0 {
			run(t, c, 1, leaders)
		}
	}
	run(t, c, 50, leaders)
	for _, n := range c.Nodes {
		if got := commands(n.Applied); !slices.Equal(got, want) {
			t.Fatalf("n%d applied %d commands, want %d", n.ID, len(got), len(want))
		}
	}
}

func TestFollowerRejectsBadAppendAndLeaderBacksUp(t *testing.T) {
	// A follower whose log diverged must have its extra entries replaced.
	f := NewNode(1, []int{0}, DefaultConfig, 1)
	f.Term = 1
	f.Log = []Entry{{}, {1, "a"}, {1, "stale-1"}, {1, "stale-2"}}
	reply := f.Step(Message{Type: AppendEntries, From: 0, To: 1, Term: 2, PrevLogIndex: 3, PrevLogTerm: 2})[0]
	if reply.Success || reply.Hint != 1 {
		t.Fatalf("expected a rejection hinting at index 1 (start of the conflicting term), got %+v", reply)
	}
	reply = f.Step(Message{Type: AppendEntries, From: 0, To: 1, Term: 2, PrevLogIndex: 1, PrevLogTerm: 1,
		Entries: []Entry{{2, "b"}}, LeaderCommit: 2})[0]
	if !reply.Success || reply.MatchIndex != 2 {
		t.Fatalf("got %+v", reply)
	}
	if got := commands(f.Log); !slices.Equal(got, []string{"a", "b"}) || f.CommitIndex != 2 {
		t.Fatalf("log %v, commit %d", got, f.CommitIndex)
	}
	// A delayed, older AppendEntries must not truncate newer entries.
	f.Step(Message{Type: AppendEntries, From: 0, To: 1, Term: 2, PrevLogIndex: 0, PrevLogTerm: 0, Entries: []Entry{{1, "a"}}})
	if got := commands(f.Log); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("an old message truncated the log: %v", got)
	}
	// A message from an old term is refused, and tells the sender the new term.
	reply = f.Step(Message{Type: AppendEntries, From: 0, To: 1, Term: 1, PrevLogIndex: 0})[0]
	if reply.Success || reply.Term != 2 {
		t.Fatalf("got %+v", reply)
	}
	// Missing entries: the hint is just past our last entry.
	reply = f.Step(Message{Type: AppendEntries, From: 0, To: 1, Term: 2, PrevLogIndex: 9, PrevLogTerm: 2})[0]
	if reply.Success || reply.Hint != 3 {
		t.Fatalf("got %+v", reply)
	}
}

func TestVotingRules(t *testing.T) {
	n := NewNode(1, []int{0, 2}, DefaultConfig, 1)
	n.Term = 3
	n.Log = []Entry{{}, {1, "a"}, {3, "b"}}
	vote := func(from, term, lastIndex, lastTerm int) bool {
		return n.Step(Message{Type: RequestVote, From: from, To: 1, Term: term, LastLogIndex: lastIndex, LastLogTerm: lastTerm})[0].VoteGranted
	}
	if vote(0, 4, 5, 2) {
		t.Error("granted a vote to a candidate with an older last term, though its log is longer")
	}
	if vote(0, 4, 1, 3) {
		t.Error("granted a vote to a candidate with the same last term but a shorter log")
	}
	if !vote(0, 4, 2, 3) {
		t.Error("refused an up-to-date candidate")
	}
	if vote(2, 4, 9, 9) {
		t.Error("voted twice in one term")
	}
	if !vote(0, 4, 2, 3) {
		t.Error("a repeated request from the same candidate should be granted again")
	}
	if !vote(2, 5, 9, 9) {
		t.Error("a new term allows a new vote")
	}
	if vote(0, 2, 9, 9) {
		t.Error("voted in an old term")
	}
}

func TestMinorityCannotCommitAndOldLeaderStepsDown(t *testing.T) {
	c := NewCluster(5, DefaultConfig, Reliable, 3)
	leaders := map[int]int{}
	run(t, c, 60, leaders)
	old := c.Leader()
	c.Propose("before")
	run(t, c, 20, leaders)

	// Cut the leader off with one follower: a minority.
	minority := []int{old.ID, (old.ID + 1) % 5}
	var majority []int
	for id := 0; id < 5; id++ {
		if !slices.Contains(minority, id) {
			majority = append(majority, id)
		}
	}
	c.Partition(minority, majority)
	old.Propose("lost")
	run(t, c, 100, leaders)
	if slices.Contains(commands(old.Applied), "lost") {
		t.Fatal("a leader without a majority committed an entry")
	}
	newLeader := c.Leader()
	if newLeader == nil || newLeader == old || !slices.Contains(majority, newLeader.ID) {
		t.Fatalf("the majority side didn't elect a new leader")
	}
	newLeader.Propose("after")
	run(t, c, 30, leaders)

	c.Heal()
	run(t, c, 100, leaders)
	if old.Role == Leader {
		t.Fatal("the old leader didn't step down after the partition healed")
	}
	for _, n := range c.Nodes {
		got := commands(n.Applied)
		if !slices.Equal(got, []string{"before", "after"}) {
			t.Fatalf("n%d applied %v; the uncommitted entry should be gone", n.ID, got)
		}
	}
}

func TestCrashedNodeCatchesUp(t *testing.T) {
	c := NewCluster(3, DefaultConfig, Reliable, 5)
	leaders := map[int]int{}
	run(t, c, 60, leaders)
	follower := (c.Leader().ID + 1) % 3
	c.Crash(follower)
	for i := 0; i < 300; i++ { // more than one batch behind
		c.Propose(fmt.Sprint(i))
	}
	run(t, c, 30, leaders)
	if len(commands(c.Leader().Applied)) != 300 {
		t.Fatal("two of three nodes should still commit")
	}
	c.Recover(follower)
	run(t, c, 100, leaders)
	if got := len(commands(c.Nodes[follower].Applied)); got != 300 {
		t.Fatalf("the recovered node applied %d of 300 commands", got)
	}
}

func TestNoProgressWithoutMajority(t *testing.T) {
	c := NewCluster(3, DefaultConfig, Reliable, 9)
	leaders := map[int]int{}
	run(t, c, 60, leaders)
	l := c.Leader()
	c.Partition([]int{0}, []int{1}, []int{2})
	l.Propose("x")
	run(t, c, 300, leaders)
	for _, n := range c.Nodes {
		if slices.Contains(commands(n.Applied), "x") {
			t.Fatal("committed with no majority")
		}
		if n.Role == Leader && n != l {
			t.Fatal("an isolated node became leader")
		}
	}
	// Isolated nodes keep starting elections, so terms rise: once healed,
	// the cluster must still recover and elect a leader.
	c.Heal()
	run(t, c, 200, leaders)
	if c.Leader() == nil {
		t.Fatal("no leader after healing")
	}
}

// The main test: random chaos (lost, delayed, duplicated and reordered
// messages; partitions; crashes) over many seeds, checking safety after
// every tick, then liveness once the network is healed.
func TestRandomChaos(t *testing.T) {
	seeds := 300
	if testing.Short() {
		seeds = 30
	}
	net := Network{MinDelay: 1, MaxDelay: 6, Drop: 0.15, Duplicate: 0.05}
	for seed := int64(1); seed <= int64(seeds); seed++ {
		size := []int{3, 5, 7}[seed%3]
		c := NewCluster(size, DefaultConfig, net, seed)
		leaders := map[int]int{}
		proposed := 0
		for tick := 0; tick < 1500; tick++ {
			switch r := c.rng.Intn(1000); {
			case r < 4:
				var a, b []int
				for id := 0; id < size; id++ {
					if c.rng.Intn(2) == 0 {
						a = append(a, id)
					} else {
						b = append(b, id)
					}
				}
				c.Partition(a, b)
			case r < 8:
				c.Heal()
			case r < 10:
				if id := c.rng.Intn(size); !c.IsDown(id) {
					c.Crash(id)
				}
			case r < 14:
				for id := 0; id < size; id++ {
					if c.IsDown(id) {
						c.Recover(id)
						break
					}
				}
			case r < 150:
				if c.Propose(fmt.Sprintf("cmd-%d", proposed)) {
					proposed++
				}
			}
			c.Step()
			if err := c.CheckSafety(leaders); err != nil {
				t.Fatalf("seed %d (%d nodes): %v", seed, size, err)
			}
		}
		// Liveness: with everyone back and a reliable network, the cluster
		// elects a leader, commits new work, and every node catches up.
		c.Heal()
		for id := 0; id < size; id++ {
			if c.IsDown(id) {
				c.Recover(id)
			}
		}
		c.Net = Reliable
		run(t, c, 200, leaders)
		if !c.Propose("final") {
			t.Fatalf("seed %d: no leader after healing", seed)
		}
		run(t, c, 100, leaders)
		for _, n := range c.Nodes {
			got := commands(n.Applied)
			if len(got) == 0 || got[len(got)-1] != "final" {
				t.Fatalf("seed %d: n%d hasn't applied the final command", seed, n.ID)
			}
		}
	}
}

func TestDeterministicReplay(t *testing.T) {
	trace := func() []string {
		var lines []string
		c := NewCluster(5, DefaultConfig, Network{MinDelay: 1, MaxDelay: 4, Drop: 0.2}, 42)
		c.Log = func(s string) { lines = append(lines, s) }
		for i := 0; i < 300; i++ {
			if i%20 == 0 {
				c.Propose(fmt.Sprint(i))
			}
			c.Step()
		}
		return lines
	}
	a, b := trace(), trace()
	if len(a) == 0 || !slices.Equal(a, b) {
		t.Fatal("the same seed should give exactly the same history")
	}
}

// Figure 8 of the Raft paper: an entry from an earlier term that is stored
// on a majority can still be overwritten by a later leader, so a leader
// must not commit it by counting replicas. It commits it only indirectly,
// once an entry of its own term (here the no-op) reaches a majority.
func TestOldTermEntriesCommitOnlyIndirectly(t *testing.T) {
	n := NewNode(0, []int{1, 2, 3, 4}, DefaultConfig, 1)
	n.Term = 4
	n.Log = []Entry{{}, {1, "a"}, {2, "x"}} // "x" came from a leader of term 2
	n.becomeLeader()
	if n.lastIndex() != 3 || n.Log[3].Term != 4 {
		t.Fatalf("a new leader should append a no-op of its own term, log is %v", n.Log)
	}
	for _, peer := range []int{1, 2} { // with the leader, "x" is now on 3 of 5
		n.Step(Message{Type: AppendEntriesReply, From: peer, To: 0, Term: 4, Success: true, MatchIndex: 2})
	}
	if n.CommitIndex != 0 {
		t.Fatalf("committed up to %d by counting replicas of an old-term entry", n.CommitIndex)
	}
	for _, peer := range []int{1, 2} {
		n.Step(Message{Type: AppendEntriesReply, From: peer, To: 0, Term: 4, Success: true, MatchIndex: 3})
	}
	if n.CommitIndex != 3 || !slices.Equal(commands(n.Applied), []string{"a", "x"}) {
		t.Fatalf("commit %d, applied %v", n.CommitIndex, commands(n.Applied))
	}
}
