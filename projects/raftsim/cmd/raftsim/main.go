// Command raftsim runs a Raft cluster over a simulated network and prints
// what happens: elections, commits, partitions and crashes.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/Sumitrcs/raftsim/raft"
)

const usage = `usage: raftsim [flags] [scenario]

Scenarios:
  basic       elect a leader and replicate a few commands (default)
  partition   cut the leader off with a minority, then heal the network
  crash       crash a follower, keep writing, then bring it back
  chaos       lost, slow and duplicated messages plus random partitions and
              crashes; checks Raft's safety rules after every tick

Flags:
`

func main() {
	nodes := flag.Int("nodes", 5, "cluster size")
	seed := flag.Int64("seed", 1, "random seed: the same seed replays the same run")
	ticks := flag.Int("ticks", 3000, "length of the chaos scenario")
	quiet := flag.Bool("q", false, "print only the summary")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage); flag.PrintDefaults() }
	flag.Parse()
	scenario := "basic"
	if flag.NArg() > 0 {
		scenario = flag.Arg(0)
	}
	if *nodes < 1 || *nodes > 9 {
		fmt.Fprintln(os.Stderr, "raftsim: -nodes must be between 1 and 9")
		os.Exit(2)
	}

	net := raft.Reliable
	if scenario == "chaos" {
		net = raft.Network{MinDelay: 1, MaxDelay: 6, Drop: 0.15, Duplicate: 0.05}
	}
	c := raft.NewCluster(*nodes, raft.DefaultConfig, net, *seed)
	if !*quiet {
		c.Log = func(s string) { fmt.Println(s) }
	}
	leaders := map[int]int{}
	step := func(n int) {
		for i := 0; i < n; i++ {
			c.Step()
			if err := c.CheckSafety(leaders); err != nil {
				fmt.Fprintln(os.Stderr, "SAFETY VIOLATION:", err)
				os.Exit(1)
			}
		}
	}
	propose := func(cmds ...string) {
		for _, cmd := range cmds {
			if !c.Propose(cmd) {
				c.Note(fmt.Sprintf("no leader to take %q", cmd))
			}
		}
	}

	switch scenario {
	case "basic":
		step(40)
		propose("set x 1", "set y 2", "incr x")
		step(20)
	case "partition":
		step(40)
		propose("set x 1")
		step(10)
		old := c.Leader().ID
		minority := []int{old, (old + 1) % *nodes}
		var majority []int
		for id := 0; id < *nodes; id++ {
			if id != minority[0] && id != minority[1] {
				majority = append(majority, id)
			}
		}
		c.Partition(minority, majority)
		c.Nodes[old].Propose("set x 99") // the old leader can't commit this
		c.Note(fmt.Sprintf("client sends \"set x 99\" to old leader n%d (cut off)", old))
		step(60)
		propose("set x 2")
		step(10)
		c.Heal()
		step(40)
	case "crash":
		step(40)
		victim := (c.Leader().ID + 1) % *nodes
		c.Crash(victim)
		propose("set a 1", "set b 2", "set c 3")
		step(20)
		c.Recover(victim)
		step(40)
	case "chaos":
		for i := 0; i < *ticks; i++ {
			chaos(c, *nodes, *seed, i)
			step(1)
		}
		c.Heal()
		for id := 0; id < *nodes; id++ {
			if c.IsDown(id) {
				c.Recover(id)
			}
		}
		c.Net = raft.Reliable
		step(200)
	default:
		fmt.Fprintf(os.Stderr, "raftsim: unknown scenario %q\n", scenario)
		flag.Usage()
		os.Exit(2)
	}
	summary(c, scenario)
}

// chaos makes random trouble. It uses its own generator (seeded from the
// run's seed) so the cluster's randomness stays the same with or without it.
var rnd uint64

func chaos(c *raft.Cluster, size int, seed int64, tick int) {
	if tick == 0 {
		rnd = uint64(seed)*0x9E3779B97F4A7C15 + 1
	}
	next := func(n int) int {
		rnd ^= rnd << 13
		rnd ^= rnd >> 7
		rnd ^= rnd << 17
		return int(rnd % uint64(n))
	}
	switch r := next(1000); {
	case r < 3:
		var a, b []int
		for id := 0; id < size; id++ {
			if next(2) == 0 {
				a = append(a, id)
			} else {
				b = append(b, id)
			}
		}
		c.Partition(a, b)
	case r < 6:
		c.Heal()
	case r < 8:
		if id := next(size); !c.IsDown(id) {
			c.Crash(id)
		}
	case r < 11:
		for id := 0; id < size; id++ {
			if c.IsDown(id) {
				c.Recover(id)
				break
			}
		}
	case r < 60:
		c.Propose(fmt.Sprintf("cmd-%d", tick))
	}
}

func summary(c *raft.Cluster, scenario string) {
	fmt.Printf("\n%s: %d ticks, %d messages sent, %d lost\n", scenario, c.Now, c.Sent, c.Dropped)
	fmt.Println("node  role       term  log  commit  applied commands")
	for _, n := range c.Nodes {
		var cmds []string
		for _, e := range n.Applied {
			if e.Command != "" {
				cmds = append(cmds, e.Command)
			}
		}
		shown := strings.Join(cmds, ", ")
		if len(cmds) > 4 {
			shown = fmt.Sprintf("%d commands, last %q", len(cmds), cmds[len(cmds)-1])
		}
		role := n.Role.String()
		if c.IsDown(n.ID) {
			role = "down"
		}
		fmt.Printf("n%-4d %-10s %4d %4d %7d  %s\n", n.ID, role, n.Term, len(n.Log)-1, n.CommitIndex, shown)
	}
	fmt.Println("safety checks passed on every tick")
}
