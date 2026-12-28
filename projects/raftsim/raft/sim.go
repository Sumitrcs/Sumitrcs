package raft

import (
	"fmt"
	"math/rand"
	"slices"
	"sort"
)

// Network describes how unreliable the simulated network is.
type Network struct {
	MinDelay, MaxDelay int     // ticks a message takes, chosen at random
	Drop               float64 // chance a message is lost
	Duplicate          float64 // chance a message is delivered twice
}

var Reliable = Network{MinDelay: 1, MaxDelay: 1}

type inflight struct {
	at  int // tick it arrives
	seq int // send order, to keep delivery deterministic
	msg Message
}

// Cluster runs several nodes over a simulated network. Everything random
// comes from one seeded generator, so a run can be replayed exactly.
type Cluster struct {
	Nodes   []*Node
	Net     Network
	Now     int
	rng     *rand.Rand
	queue   []inflight
	seq     int
	group   []int  // nodes can only talk within the same group (a partition)
	down    []bool // crashed nodes neither send nor receive
	Sent    int
	Dropped int

	// Log, if set, receives a line for each notable event.
	Log func(string)
}

func NewCluster(size int, cfg Config, net Network, seed int64) *Cluster {
	c := &Cluster{Net: net, rng: rand.New(rand.NewSource(seed)), group: make([]int, size), down: make([]bool, size)}
	for id := 0; id < size; id++ {
		var peers []int
		for p := 0; p < size; p++ {
			if p != id {
				peers = append(peers, p)
			}
		}
		node := NewNode(id, peers, cfg, c.rng.Int63())
		node.Events = func(format string, args ...any) { c.logf(format, args...) }
		c.Nodes = append(c.Nodes, node)
	}
	return c
}

func (c *Cluster) logf(format string, args ...any) {
	if c.Log != nil {
		c.Log(fmt.Sprintf("t=%-5d ", c.Now) + fmt.Sprintf(format, args...))
	}
}

func (c *Cluster) canTalk(a, b int) bool {
	return !c.down[a] && !c.down[b] && c.group[a] == c.group[b]
}

func (c *Cluster) send(msgs []Message) {
	for _, m := range msgs {
		c.Sent++
		if !c.canTalk(m.From, m.To) || c.rng.Float64() < c.Net.Drop {
			c.Dropped++
			continue
		}
		copies := 1
		if c.rng.Float64() < c.Net.Duplicate {
			copies = 2
		}
		for i := 0; i < copies; i++ {
			delay := c.Net.MinDelay + c.rng.Intn(c.Net.MaxDelay-c.Net.MinDelay+1)
			c.seq++
			c.queue = append(c.queue, inflight{at: c.Now + delay, seq: c.seq, msg: m})
		}
	}
}

// Step advances the whole cluster by one tick: every running node ticks,
// then every message due now is delivered (replies go back on the network).
func (c *Cluster) Step() {
	c.Now++
	for _, n := range c.Nodes {
		if !c.down[n.ID] {
			c.send(n.Tick())
		}
	}
	sort.Slice(c.queue, func(i, j int) bool {
		if c.queue[i].at != c.queue[j].at {
			return c.queue[i].at < c.queue[j].at
		}
		return c.queue[i].seq < c.queue[j].seq
	})
	for len(c.queue) > 0 && c.queue[0].at <= c.Now {
		in := c.queue[0]
		c.queue = c.queue[1:]
		// The partition may have changed while the message was in flight.
		if !c.canTalk(in.msg.From, in.msg.To) {
			c.Dropped++
			continue
		}
		c.send(c.Nodes[in.msg.To].Step(in.msg))
	}
}

func (c *Cluster) Run(ticks int) {
	for i := 0; i < ticks; i++ {
		c.Step()
	}
}

// Leader returns the running node that is leader in the highest term, or nil.
func (c *Cluster) Leader() *Node {
	var best *Node
	for _, n := range c.Nodes {
		if !c.down[n.ID] && n.Role == Leader && (best == nil || n.Term > best.Term) {
			best = n
		}
	}
	return best
}

// Propose hands a command to the current leader, if there is one.
func (c *Cluster) Propose(cmd string) bool {
	if l := c.Leader(); l != nil {
		_, ok := l.Propose(cmd)
		if ok {
			c.logf("client sends %q to leader n%d", cmd, l.ID)
		}
		return ok
	}
	return false
}

// Partition splits the cluster: each argument is one side's node IDs.
// Nodes not listed are each isolated alone.
func (c *Cluster) Partition(sides ...[]int) {
	for i := range c.group {
		c.group[i] = -1 - i
	}
	for g, side := range sides {
		for _, id := range side {
			c.group[id] = g
		}
	}
	c.logf("network partitioned: %v", sides)
}

func (c *Cluster) Heal() {
	for i := range c.group {
		c.group[i] = 0
	}
	c.logf("network healed")
}

func (c *Cluster) Crash(id int) {
	c.down[id] = true
	c.logf("n%d crashes", id)
}

func (c *Cluster) Recover(id int) {
	c.down[id] = false
	c.Nodes[id].Restart()
	c.logf("n%d restarts (log kept, memory lost)", id)
}

func (c *Cluster) IsDown(id int) bool { return c.down[id] }

// CheckSafety verifies Raft's guarantees across the whole cluster and
// returns the first violation found, or nil:
//
//   - Election safety: at most one leader per term.
//   - Log matching: if two logs have an entry with the same index and
//     term, the logs are identical up to that index.
//   - State machine safety: every node applied the same commands in the
//     same order (each applied list is a prefix of the longest one).
func (c *Cluster) CheckSafety(leaders map[int]int) error {
	for _, n := range c.Nodes {
		if n.Role != Leader {
			continue
		}
		if other, ok := leaders[n.Term]; ok && other != n.ID {
			return fmt.Errorf("t=%d: two leaders in term %d: n%d and n%d", c.Now, n.Term, other, n.ID)
		}
		leaders[n.Term] = n.ID
	}
	for i, a := range c.Nodes {
		for _, b := range c.Nodes[i+1:] {
			for idx := min(a.lastIndex(), b.lastIndex()); idx > 0; idx-- {
				if a.Log[idx].Term == b.Log[idx].Term {
					if !slices.Equal(a.Log[:idx+1], b.Log[:idx+1]) {
						return fmt.Errorf("t=%d: logs of n%d and n%d agree at index %d but differ before it", c.Now, a.ID, b.ID, idx)
					}
					break
				}
			}
		}
	}
	var longest []Entry
	for _, n := range c.Nodes {
		if len(n.Applied) > len(longest) {
			longest = n.Applied
		}
	}
	for _, n := range c.Nodes {
		if !slices.Equal(n.Applied, longest[:len(n.Applied)]) {
			return fmt.Errorf("t=%d: n%d applied a different sequence of commands", c.Now, n.ID)
		}
	}
	return nil
}

// Note records a line in the event log, stamped with the current tick.
func (c *Cluster) Note(line string) { c.logf("%s", line) }
