package minidns

import (
	"fmt"
	"strings"
)

// String formats a message the way dig does, so the output is familiar.
func (m *Message) String() string {
	var b strings.Builder
	op := "QUERY"
	if m.Opcode != 0 {
		op = fmt.Sprintf("OPCODE%d", m.Opcode)
	}
	fmt.Fprintf(&b, ";; ->>HEADER<<- opcode: %s, status: %s, id: %d\n", op, RcodeName(m.Rcode), m.ID)
	var flags []string
	for _, f := range []struct {
		on   bool
		name string
	}{{m.Response, "qr"}, {m.Authoritative, "aa"}, {m.Truncated, "tc"}, {m.RecursionDesired, "rd"}, {m.RecursionAvailable, "ra"}} {
		if f.on {
			flags = append(flags, f.name)
		}
	}
	fmt.Fprintf(&b, ";; flags: %s; QUERY: %d, ANSWER: %d, AUTHORITY: %d, ADDITIONAL: %d\n",
		strings.Join(flags, " "), len(m.Questions), len(m.Answers), len(m.Authority), len(m.Additional))
	if len(m.Questions) > 0 {
		b.WriteString("\n;; QUESTION SECTION:\n")
		for _, q := range m.Questions {
			fmt.Fprintf(&b, ";%s\t\tIN\t%s\n", q.Name, q.Type)
		}
	}
	for _, s := range []struct {
		title string
		rrs   []RR
	}{{"ANSWER", m.Answers}, {"AUTHORITY", m.Authority}, {"ADDITIONAL", m.Additional}} {
		if len(s.rrs) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n;; %s SECTION:\n", s.title)
		for _, rr := range s.rrs {
			b.WriteString(rr.String())
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Dump explains a raw message byte by byte, for learning the wire format.
func Dump(msg []byte) string {
	var b strings.Builder
	row := func(at, n int, what string) {
		end := at + n
		if end > len(msg) {
			end = len(msg)
		}
		hexs := make([]string, 0, end-at)
		for _, c := range msg[at:end] {
			hexs = append(hexs, fmt.Sprintf("%02x", c))
		}
		h := strings.Join(hexs, " ")
		if len(h) > 35 {
			h = h[:32] + "..."
		}
		fmt.Fprintf(&b, "%4d  %-35s  %s\n", at, h, what)
	}
	if len(msg) < 12 {
		row(0, len(msg), "too short for a header (12 bytes)")
		return b.String()
	}
	m, err := Unpack(msg)
	if err != nil {
		row(0, len(msg), "cannot decode: "+err.Error())
		return b.String()
	}
	row(0, 2, fmt.Sprintf("ID %d", m.ID))
	row(2, 2, "flags: "+flagSummary(m))
	names := []string{"question", "answer", "authority record", "additional record"}
	counts := []int{len(m.Questions), len(m.Answers), len(m.Authority), len(m.Additional)}
	for i := range names {
		row(4+2*i, 2, plural(counts[i], names[i]))
	}
	off := 12
	for _, q := range m.Questions {
		_, next, _ := readName(msg, off)
		row(off, next-off, "name "+q.Name+nameNote(msg, off, next))
		row(next, 4, fmt.Sprintf("type %s, class IN", q.Type))
		off = next + 4
	}
	for _, rr := range append(append(append([]RR{}, m.Answers...), m.Authority...), m.Additional...) {
		_, next, _ := readName(msg, off)
		row(off, next-off, "name "+rr.Name+nameNote(msg, off, next))
		row(next, 8, fmt.Sprintf("type %s, class IN, TTL %d", rr.Type, rr.TTL))
		n := int(msg[next+8])<<8 | int(msg[next+9])
		row(next+8, 2, fmt.Sprintf("data length %d", n))
		row(next+10, n, rr.Data.String())
		off = next + 10 + n
	}
	return b.String()
}

func flagSummary(m *Message) string {
	var parts []string
	if m.Response {
		parts = append(parts, "response")
	} else {
		parts = append(parts, "query")
	}
	if m.Authoritative {
		parts = append(parts, "authoritative")
	}
	if m.Truncated {
		parts = append(parts, "truncated")
	}
	if m.RecursionDesired {
		parts = append(parts, "recursion desired")
	}
	if m.RecursionAvailable {
		parts = append(parts, "recursion available")
	}
	return strings.Join(parts, ", ") + ", " + RcodeName(m.Rcode)
}

// nameNote says when a name ends in a compression pointer.
func nameNote(msg []byte, off, next int) string {
	for i := off; i < next; {
		c := int(msg[i])
		if c&0xC0 == 0xC0 {
			return fmt.Sprintf("  (ends with a pointer to offset %d)", (c&0x3F)<<8|int(msg[i+1]))
		}
		if c == 0 {
			break
		}
		i += 1 + c
	}
	return ""
}

// plural gives "1 answer", "2 answers".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
