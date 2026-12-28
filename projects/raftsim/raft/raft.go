// Package raft implements the Raft consensus algorithm: leader election and
// log replication, as described in "In Search of an Understandable
// Consensus Algorithm" by Diego Ongaro and John Ousterhout.
//
// A Node is a pure state machine with no goroutines, clocks or sockets.
// Time passes when Tick is called, and messages arrive when Step is called;
// both return the messages to send. This keeps the algorithm separate from
// the network, so a simulator can drive it deterministically: the same
// seed always replays the same history, which makes bugs reproducible.
package raft

import (
	"fmt"
	"math/rand"
)

type Role int

const (
	Follower Role = iota
	Candidate
	Leader
)

func (r Role) String() string {
	return [...]string{"follower", "candidate", "leader"}[r]
}

// Entry is one command in the replicated log.
type Entry struct {
	Term    int
	Command string // "" for the no-op a new leader appends
}

type MsgType int

const (
	RequestVote MsgType = iota
	RequestVoteReply
	AppendEntries
	AppendEntriesReply
)

func (t MsgType) String() string {
	return [...]string{"RequestVote", "RequestVoteReply", "AppendEntries", "AppendEntriesReply"}[t]
}

// Message carries every field of every Raft RPC; Type says which are used.
type Message struct {
	Type     MsgType
	From, To int
	Term     int

	// RequestVote
	LastLogIndex, LastLogTerm int
	// RequestVoteReply
	VoteGranted bool

	// AppendEntries
	PrevLogIndex, PrevLogTerm int
	Entries                   []Entry
	LeaderCommit              int
	// AppendEntriesReply
	Success    bool
	MatchIndex int // on success: the follower's log matches up to here
	Hint       int // on failure: where the leader should try next
}

// Config holds the timing, counted in ticks.
type Config struct {
	ElectionMin, ElectionMax int // election timeout is random in [min, max)
	Heartbeat                int // a leader sends AppendEntries this often
	MaxBatch                 int // most entries in one AppendEntries
}

var DefaultConfig = Config{ElectionMin: 10, ElectionMax: 20, Heartbeat: 3, MaxBatch: 64}

// Node is one Raft server.
type Node struct {
	ID    int
	Peers []int // every other node's ID
	cfg   Config
	rng   *rand.Rand

	// Persistent state: survives a crash (it would be on disk).
	Term     int
	VotedFor int     // -1 for nobody
	Log      []Entry // Log[0] is a sentinel, so real entries start at index 1

	// Volatile state.
	Role        Role
	Leader      int // who we think leads, -1 if unknown
	CommitIndex int
	lastApplied int
	Applied     []Entry // the state machine: every committed entry, in order

	elapsed, timeout int
	votes            map[int]bool
	nextIndex        map[int]int
	matchIndex       map[int]int

	// Events, if set, is told about role changes and commits (for the CLI).
	Events func(format string, args ...any)
}

func NewNode(id int, peers []int, cfg Config, seed int64) *Node {
	n := &Node{
		ID: id, Peers: peers, cfg: cfg, rng: rand.New(rand.NewSource(seed)),
		VotedFor: -1, Log: []Entry{{}}, Leader: -1,
	}
	n.resetTimeout()
	return n
}

func (n *Node) event(format string, args ...any) {
	if n.Events != nil {
		n.Events(format, args...)
	}
}

func (n *Node) lastIndex() int { return len(n.Log) - 1 }
func (n *Node) lastTerm() int  { return n.Log[n.lastIndex()].Term }
func (n *Node) quorum() int    { return (len(n.Peers)+1)/2 + 1 }

// A random timeout stops nodes from all starting elections at once and
// splitting the vote forever.
func (n *Node) resetTimeout() {
	n.elapsed = 0
	n.timeout = n.cfg.ElectionMin + n.rng.Intn(n.cfg.ElectionMax-n.cfg.ElectionMin)
}

// Restart simulates a crash and reboot: the persistent state is kept, and
// everything else is lost. The state machine is rebuilt from the log as
// entries are learned to be committed again.
func (n *Node) Restart() {
	n.Role, n.Leader = Follower, -1
	n.CommitIndex, n.lastApplied, n.Applied = 0, 0, nil
	n.votes, n.nextIndex, n.matchIndex = nil, nil, nil
	n.resetTimeout()
}

// Propose appends a command to the leader's log. It returns false if this
// node isn't the leader; the client should then try another node.
func (n *Node) Propose(cmd string) (index int, ok bool) {
	if n.Role != Leader {
		return 0, false
	}
	n.Log = append(n.Log, Entry{Term: n.Term, Command: cmd})
	n.matchIndex[n.ID] = n.lastIndex()
	n.maybeCommit() // a one-node cluster commits at once
	return n.lastIndex(), true
}

// Tick advances time by one unit.
func (n *Node) Tick() []Message {
	n.elapsed++
	if n.Role == Leader {
		if n.elapsed >= n.cfg.Heartbeat {
			n.elapsed = 0
			return n.broadcastAppend()
		}
		return nil
	}
	if n.elapsed >= n.timeout {
		return n.startElection()
	}
	return nil
}

func (n *Node) becomeFollower(term, leader int) {
	if term > n.Term {
		n.Term, n.VotedFor = term, -1
	}
	if n.Role != Follower {
		n.event("n%d steps down to follower (term %d)", n.ID, n.Term)
	}
	n.Role, n.Leader = Follower, leader
}

func (n *Node) startElection() []Message {
	n.Role = Candidate
	n.Term++
	n.VotedFor = n.ID
	n.Leader = -1
	n.votes = map[int]bool{n.ID: true}
	n.resetTimeout()
	n.event("n%d starts an election for term %d", n.ID, n.Term)
	if len(n.votes) >= n.quorum() {
		return n.becomeLeader()
	}
	var out []Message
	for _, p := range n.Peers {
		out = append(out, Message{Type: RequestVote, From: n.ID, To: p, Term: n.Term, LastLogIndex: n.lastIndex(), LastLogTerm: n.lastTerm()})
	}
	return out
}

func (n *Node) becomeLeader() []Message {
	n.Role, n.Leader = Leader, n.ID
	n.nextIndex, n.matchIndex = map[int]int{}, map[int]int{}
	for _, p := range n.Peers {
		n.nextIndex[p] = n.lastIndex() + 1
		n.matchIndex[p] = 0
	}
	// A leader may only count replicas for entries of its own term (§5.4.2),
	// so it appends a no-op straight away: committing it also commits every
	// earlier entry from previous terms.
	n.Log = append(n.Log, Entry{Term: n.Term})
	n.matchIndex[n.ID] = n.lastIndex()
	n.event("n%d becomes leader for term %d", n.ID, n.Term)
	n.maybeCommit()
	n.elapsed = 0
	return n.broadcastAppend()
}

func (n *Node) broadcastAppend() []Message {
	var out []Message
	for _, p := range n.Peers {
		out = append(out, n.appendFor(p))
	}
	return out
}

func (n *Node) appendFor(peer int) Message {
	next := n.nextIndex[peer]
	end := min(n.lastIndex()+1, next+n.cfg.MaxBatch)
	entries := append([]Entry(nil), n.Log[next:end]...) // a copy: the receiver must not share our slice
	return Message{
		Type: AppendEntries, From: n.ID, To: peer, Term: n.Term,
		PrevLogIndex: next - 1, PrevLogTerm: n.Log[next-1].Term,
		Entries: entries, LeaderCommit: n.CommitIndex,
	}
}

// Step handles one incoming message.
func (n *Node) Step(m Message) []Message {
	// Rule for all servers: a newer term means we are out of date.
	if m.Term > n.Term {
		leader := -1
		if m.Type == AppendEntries {
			leader = m.From
		}
		n.becomeFollower(m.Term, leader)
	}
	switch m.Type {
	case RequestVote:
		return []Message{n.handleRequestVote(m)}
	case RequestVoteReply:
		return n.handleVoteReply(m)
	case AppendEntries:
		return []Message{n.handleAppend(m)}
	case AppendEntriesReply:
		return n.handleAppendReply(m)
	}
	panic(fmt.Sprintf("unknown message type %d", m.Type))
}

func (n *Node) handleRequestVote(m Message) Message {
	reply := Message{Type: RequestVoteReply, From: n.ID, To: m.From, Term: n.Term}
	if m.Term < n.Term {
		return reply // a candidate from an old term
	}
	// Only vote for a candidate whose log is at least as up to date as
	// ours (§5.4.1): later last term wins; same term, longer log wins.
	// This is what guarantees a new leader has every committed entry.
	upToDate := m.LastLogTerm > n.lastTerm() || (m.LastLogTerm == n.lastTerm() && m.LastLogIndex >= n.lastIndex())
	if (n.VotedFor == -1 || n.VotedFor == m.From) && upToDate {
		n.VotedFor = m.From
		n.resetTimeout() // we just helped someone; give them time to win
		reply.VoteGranted = true
	}
	return reply
}

func (n *Node) handleVoteReply(m Message) []Message {
	if n.Role != Candidate || m.Term != n.Term || !m.VoteGranted {
		return nil
	}
	n.votes[m.From] = true
	if len(n.votes) >= n.quorum() {
		return n.becomeLeader()
	}
	return nil
}

func (n *Node) handleAppend(m Message) Message {
	reply := Message{Type: AppendEntriesReply, From: n.ID, To: m.From, Term: n.Term}
	if m.Term < n.Term {
		return reply // from a deposed leader; our reply tells it so
	}
	// A valid leader for our term exists.
	if n.Role != Follower {
		n.becomeFollower(m.Term, m.From)
	}
	n.Leader = m.From
	n.resetTimeout()

	// Consistency check: we must have the entry just before the new ones.
	if m.PrevLogIndex > n.lastIndex() {
		reply.Hint = n.lastIndex() + 1 // we're missing entries: start from our end
		return reply
	}
	if n.Log[m.PrevLogIndex].Term != m.PrevLogTerm {
		// Skip back over the whole conflicting term at once, rather than
		// one entry per round trip.
		conflict := n.Log[m.PrevLogIndex].Term
		i := m.PrevLogIndex
		for i > 1 && n.Log[i-1].Term == conflict {
			i--
		}
		reply.Hint = i
		return reply
	}
	// Append, deleting our entries only where they actually conflict. A
	// delayed, older AppendEntries must not erase newer entries we have.
	for i, e := range m.Entries {
		idx := m.PrevLogIndex + 1 + i
		if idx <= n.lastIndex() {
			if n.Log[idx].Term == e.Term {
				continue
			}
			n.Log = n.Log[:idx]
		}
		n.Log = append(n.Log, m.Entries[i:]...)
		break
	}
	match := m.PrevLogIndex + len(m.Entries)
	if c := min(m.LeaderCommit, match); c > n.CommitIndex {
		n.CommitIndex = c
		n.apply()
	}
	reply.Success, reply.MatchIndex = true, match
	return reply
}

func (n *Node) handleAppendReply(m Message) []Message {
	if n.Role != Leader || m.Term != n.Term {
		return nil
	}
	if m.Success {
		// Replies can arrive out of order: never move matchIndex backwards.
		if m.MatchIndex > n.matchIndex[m.From] {
			n.matchIndex[m.From] = m.MatchIndex
		}
		n.nextIndex[m.From] = n.matchIndex[m.From] + 1
		n.maybeCommit()
		if n.nextIndex[m.From] <= n.lastIndex() {
			return []Message{n.appendFor(m.From)} // more to send
		}
		return nil
	}
	n.nextIndex[m.From] = max(n.matchIndex[m.From]+1, min(m.Hint, n.nextIndex[m.From]-1), 1)
	return []Message{n.appendFor(m.From)}
}

// maybeCommit advances CommitIndex to the highest entry of the current
// term that a majority has stored.
func (n *Node) maybeCommit() {
	for idx := n.lastIndex(); idx > n.CommitIndex; idx-- {
		if n.Log[idx].Term != n.Term {
			break // earlier entries are older terms: they commit indirectly
		}
		count := 0
		for _, m := range n.matchIndex {
			if m >= idx {
				count++
			}
		}
		if count >= n.quorum() {
			n.CommitIndex = idx
			n.apply()
			return
		}
	}
}

func (n *Node) apply() {
	for n.lastApplied < n.CommitIndex {
		n.lastApplied++
		e := n.Log[n.lastApplied]
		n.Applied = append(n.Applied, e)
		if e.Command != "" && n.Role == Leader {
			n.event("n%d commits %q at index %d", n.ID, e.Command, n.lastApplied)
		}
	}
}
