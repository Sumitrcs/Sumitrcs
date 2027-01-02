// Package minidns encodes and decodes DNS messages (RFC 1035), parses zone
// files, and runs a small authoritative DNS server and client.
package minidns

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// Type is a record type: A, MX, TXT and so on.
type Type uint16

// The record types minidns understands. Others are kept as raw bytes.
const (
	TypeA     Type = 1
	TypeNS    Type = 2
	TypeCNAME Type = 5
	TypeSOA   Type = 6
	TypePTR   Type = 12
	TypeMX    Type = 15
	TypeTXT   Type = 16
	TypeAAAA  Type = 28
	TypeSRV   Type = 33
	TypeANY   Type = 255 // only in questions
)

var typeNames = map[Type]string{
	TypeA: "A", TypeNS: "NS", TypeCNAME: "CNAME", TypeSOA: "SOA", TypePTR: "PTR",
	TypeMX: "MX", TypeTXT: "TXT", TypeAAAA: "AAAA", TypeSRV: "SRV", TypeANY: "ANY",
}

func (t Type) String() string {
	if s, ok := typeNames[t]; ok {
		return s
	}
	return fmt.Sprintf("TYPE%d", uint16(t)) // RFC 3597 style
}

// ParseType accepts a type name ("mx", "AAAA") or the TYPEnn form.
func ParseType(s string) (Type, bool) {
	for t, name := range typeNames {
		if equalFold(s, name) {
			return t, true
		}
	}
	var n uint16
	if _, err := fmt.Sscanf(s, "TYPE%d", &n); err == nil && n > 0 {
		return Type(n), true
	}
	return 0, false
}

// ClassINET is the Internet class, the only one anyone uses.
const ClassINET uint16 = 1

// Response codes.
const (
	RcodeSuccess  = 0
	RcodeFormErr  = 1 // the server couldn't understand the query
	RcodeServFail = 2
	RcodeNXDomain = 3 // the name does not exist
	RcodeNotImp   = 4
	RcodeRefused  = 5 // e.g. we're not authoritative for that name
)

var rcodeNames = []string{"NOERROR", "FORMERR", "SERVFAIL", "NXDOMAIN", "NOTIMP", "REFUSED"}

// RcodeName returns "NOERROR", "NXDOMAIN", ...
func RcodeName(rcode int) string {
	if rcode >= 0 && rcode < len(rcodeNames) {
		return rcodeNames[rcode]
	}
	return fmt.Sprintf("RCODE%d", rcode)
}

// Header is the fixed 12-byte start of every message.
type Header struct {
	ID                 uint16
	Response           bool // QR: 0 = query, 1 = response
	Opcode             int  // 0 = standard query
	Authoritative      bool // AA: the answer comes from the zone's own server
	Truncated          bool // TC: didn't fit; retry over TCP
	RecursionDesired   bool // RD
	RecursionAvailable bool // RA
	Zero               bool // Z: reserved, should be 0; kept so nothing is lost
	AuthenticatedData  bool // AD: DNSSEC-validated (RFC 4035)
	CheckingDisabled   bool // CD: don't validate DNSSEC (RFC 4035)
	Rcode              int
}

// Question asks for records of one type at one name.
type Question struct {
	Name  string
	Type  Type
	Class uint16
}

// RR is a resource record.
type RR struct {
	Name  string
	Type  Type
	Class uint16
	TTL   uint32
	Data  RData
}

// Message is a whole DNS message: a query or a response.
type Message struct {
	Header
	Questions  []Question
	Answers    []RR
	Authority  []RR // NS or SOA records: who is responsible
	Additional []RR // helpful extras, like the addresses of NS hosts ("glue")
}

// Pack encodes m in wire format, compressing names.
func (m *Message) Pack() ([]byte, error) {
	b := &builder{buf: make([]byte, 12, 512), compress: true, offsets: map[string]int{}}
	h := &m.Header
	binary.BigEndian.PutUint16(b.buf[0:], h.ID)
	var flags uint16
	if h.Response {
		flags |= 1 << 15
	}
	flags |= uint16(h.Opcode&0xF) << 11
	if h.Authoritative {
		flags |= 1 << 10
	}
	if h.Truncated {
		flags |= 1 << 9
	}
	if h.RecursionDesired {
		flags |= 1 << 8
	}
	if h.RecursionAvailable {
		flags |= 1 << 7
	}
	if h.Zero {
		flags |= 1 << 6
	}
	if h.AuthenticatedData {
		flags |= 1 << 5
	}
	if h.CheckingDisabled {
		flags |= 1 << 4
	}
	flags |= uint16(h.Rcode & 0xF)
	binary.BigEndian.PutUint16(b.buf[2:], flags)
	counts := []int{len(m.Questions), len(m.Answers), len(m.Authority), len(m.Additional)}
	for i, n := range counts {
		if n > 0xFFFF {
			return nil, errors.New("too many records")
		}
		binary.BigEndian.PutUint16(b.buf[4+2*i:], uint16(n))
	}
	for _, q := range m.Questions {
		if err := b.name(q.Name); err != nil {
			return nil, fmt.Errorf("question %q: %w", q.Name, err)
		}
		b.buf = binary.BigEndian.AppendUint16(b.buf, uint16(q.Type))
		b.buf = binary.BigEndian.AppendUint16(b.buf, q.Class)
	}
	for _, section := range [][]RR{m.Answers, m.Authority, m.Additional} {
		for _, rr := range section {
			if err := b.rr(rr); err != nil {
				return nil, fmt.Errorf("record %s %s: %w", rr.Name, rr.Type, err)
			}
		}
	}
	if len(b.buf) > 0xFFFF {
		return nil, errors.New("message longer than 65535 bytes")
	}
	return b.buf, nil
}

func (b *builder) rr(rr RR) error {
	if err := b.name(rr.Name); err != nil {
		return err
	}
	b.buf = binary.BigEndian.AppendUint16(b.buf, uint16(rr.Type))
	b.buf = binary.BigEndian.AppendUint16(b.buf, rr.Class)
	b.buf = binary.BigEndian.AppendUint32(b.buf, rr.TTL)
	// RDLENGTH isn't known until the data is written: leave room, then fill in.
	at := len(b.buf)
	b.buf = append(b.buf, 0, 0)
	if rr.Data == nil {
		return errors.New("no data")
	}
	if err := rr.Data.pack(b); err != nil {
		return err
	}
	n := len(b.buf) - at - 2
	if n > 0xFFFF {
		return errors.New("record data too long")
	}
	binary.BigEndian.PutUint16(b.buf[at:], uint16(n))
	return nil
}

// Unpack decodes a wire-format message.
func Unpack(msg []byte) (*Message, error) {
	if len(msg) < 12 {
		return nil, errTruncated
	}
	m := &Message{}
	h := &m.Header
	h.ID = binary.BigEndian.Uint16(msg[0:])
	flags := binary.BigEndian.Uint16(msg[2:])
	h.Response = flags&(1<<15) != 0
	h.Opcode = int(flags>>11) & 0xF
	h.Authoritative = flags&(1<<10) != 0
	h.Truncated = flags&(1<<9) != 0
	h.RecursionDesired = flags&(1<<8) != 0
	h.RecursionAvailable = flags&(1<<7) != 0
	h.Zero = flags&(1<<6) != 0
	h.AuthenticatedData = flags&(1<<5) != 0
	h.CheckingDisabled = flags&(1<<4) != 0
	h.Rcode = int(flags & 0xF)
	var counts [4]int
	for i := range counts {
		counts[i] = int(binary.BigEndian.Uint16(msg[4+2*i:]))
	}
	off := 12
	for range counts[0] {
		name, next, err := readName(msg, off)
		if err != nil {
			return nil, fmt.Errorf("question: %w", err)
		}
		if next+4 > len(msg) {
			return nil, errTruncated
		}
		m.Questions = append(m.Questions, Question{
			Name:  name,
			Type:  Type(binary.BigEndian.Uint16(msg[next:])),
			Class: binary.BigEndian.Uint16(msg[next+2:]),
		})
		off = next + 4
	}
	sections := []*[]RR{&m.Answers, &m.Authority, &m.Additional}
	for i, section := range sections {
		for range counts[i+1] {
			rr, next, err := readRR(msg, off)
			if err != nil {
				return nil, err
			}
			*section = append(*section, rr)
			off = next
		}
	}
	if off != len(msg) {
		return nil, fmt.Errorf("%d bytes left over after the last record", len(msg)-off)
	}
	return m, nil
}

func readRR(msg []byte, off int) (RR, int, error) {
	name, off, err := readName(msg, off)
	if err != nil {
		return RR{}, 0, fmt.Errorf("record name: %w", err)
	}
	if off+10 > len(msg) {
		return RR{}, 0, errTruncated
	}
	rr := RR{
		Name:  name,
		Type:  Type(binary.BigEndian.Uint16(msg[off:])),
		Class: binary.BigEndian.Uint16(msg[off+2:]),
		TTL:   binary.BigEndian.Uint32(msg[off+4:]),
	}
	n := int(binary.BigEndian.Uint16(msg[off+8:]))
	start := off + 10
	if start+n > len(msg) {
		return RR{}, 0, errTruncated
	}
	rr.Data, err = unpackRData(rr.Type, msg, start, n)
	if err != nil {
		return RR{}, 0, fmt.Errorf("%s record %s: %w", rr.Type, name, err)
	}
	return rr, start + n, nil
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}
