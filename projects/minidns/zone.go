package minidns

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"
)

// Zone is the set of records one server is authoritative for, read from a
// zone file (RFC 1035 section 5) like this:
//
//	$ORIGIN example.com.
//	$TTL 3600
//	@     IN SOA ns1 admin ( 2026010101 7200 900 1209600 300 )
//	      IN NS  ns1
//	ns1   IN A   192.0.2.53
//	www      A   192.0.2.10
type Zone struct {
	Origin  string // canonical: lower case, trailing dot
	Records []RR
	names   map[string][]RR // canonical owner name -> its records
}

// ParseZone reads a zone file. origin is used until a $ORIGIN line
// changes it; it may be "" if the file sets $ORIGIN itself.
func ParseZone(r io.Reader, origin string) (*Zone, error) {
	p := &zoneParser{origin: origin, ttl: 3600}
	if origin != "" {
		p.origin = CanonicalName(origin)
	}
	z := &Zone{Origin: p.origin}
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 64*1024), 1024*1024)
	var fields []token
	depth, start := 0, 0 // open parentheses, and the line the entry began on
	for n := 1; lines.Scan(); n++ {
		toks, opens, err := tokenize(lines.Text())
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if depth == 0 {
			start = n
			fields = toks
		} else {
			// A continuation line never starts a new owner.
			for i := range toks {
				toks[i].leading = false
			}
			fields = append(fields, toks...)
		}
		depth += opens
		if depth < 0 {
			return nil, fmt.Errorf("line %d: ')' without '('", n)
		}
		if depth > 0 || len(fields) == 0 {
			continue
		}
		rr, err := p.entry(fields)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", start, err)
		}
		if rr != nil {
			z.Records = append(z.Records, *rr)
		}
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if depth > 0 {
		return nil, fmt.Errorf("line %d: '(' is never closed", start)
	}
	z.Origin = p.firstOrigin
	if z.Origin == "" {
		z.Origin = p.origin
	}
	return z, z.index()
}

// index builds the lookup table and checks the rules every zone must follow.
func (z *Zone) index() error {
	if z.Origin == "" {
		return errors.New("no origin: use $ORIGIN or pass one")
	}
	z.names = map[string][]RR{}
	// RFC 2181 section 5.2: all records with the same name and type (an
	// "RRset") share one TTL. Like BIND, give them all the first one's.
	first := map[string]uint32{}
	for i, rr := range z.Records {
		key := CanonicalName(rr.Name) + " " + rr.Type.String()
		if ttl, ok := first[key]; ok {
			z.Records[i].TTL = ttl
		} else {
			first[key] = rr.TTL
		}
	}
	for _, rr := range z.Records {
		name := CanonicalName(rr.Name)
		if !InZone(name, z.Origin) {
			return fmt.Errorf("%s is outside the zone %s", rr.Name, z.Origin)
		}
		z.names[name] = append(z.names[name], rr)
	}
	soa := z.rrset(z.Origin, TypeSOA)
	if len(soa) != 1 {
		return fmt.Errorf("the zone needs exactly one SOA record at %s, found %d", z.Origin, len(soa))
	}
	if len(z.rrset(z.Origin, TypeNS)) == 0 {
		return fmt.Errorf("the zone needs at least one NS record at %s", z.Origin)
	}
	for name, rrs := range z.names {
		// A CNAME says "this name is really that one", so nothing else can
		// live beside it (RFC 1034 section 3.6.2).
		if len(z.rrset(name, TypeCNAME)) > 0 && len(rrs) > 1 {
			return fmt.Errorf("%s has a CNAME and other records; a CNAME must be alone", name)
		}
	}
	return nil
}

func (z *Zone) rrset(name string, t Type) []RR {
	var out []RR
	for _, rr := range z.names[name] {
		if rr.Type == t {
			out = append(out, rr)
		}
	}
	return out
}

// SOA returns the zone's SOA record.
func (z *Zone) SOA() RR { return z.rrset(z.Origin, TypeSOA)[0] }

// InZone reports whether name is origin or below it. Both must be canonical.
func InZone(name, origin string) bool {
	return origin == "." || name == origin || strings.HasSuffix(name, "."+origin)
}

// ---- tokens -------------------------------------------------------------

type token struct {
	text    string
	quoted  bool
	leading bool // the line started with this token (no indent): it's an owner name
}

// tokenize splits one line into fields. It drops comments, reports quoted
// strings, and returns how many parentheses it opened minus closed.
func tokenize(line string) ([]token, int, error) {
	var toks []token
	opens := 0
	for i := 0; i < len(line); {
		c := line[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == ';':
			return toks, opens, nil
		case c == '(':
			opens++
			i++
		case c == ')':
			opens--
			i++
		case c == '"':
			var b strings.Builder
			i++
			for {
				if i >= len(line) {
					return nil, 0, errors.New("unterminated quoted string")
				}
				if line[i] == '"' {
					i++
					break
				}
				if line[i] == '\\' {
					n, width, err := unescape(line[i:])
					if err != nil {
						return nil, 0, err
					}
					b.WriteByte(n)
					i += width
					continue
				}
				b.WriteByte(line[i])
				i++
			}
			toks = append(toks, token{text: b.String(), quoted: true})
		default:
			j := i
			for j < len(line) && !strings.ContainsRune(" \t\r;()\"", rune(line[j])) {
				if line[j] == '\\' && j+1 < len(line) {
					j++
				}
				j++
			}
			toks = append(toks, token{text: line[i:j], leading: i == 0})
			i = j
		}
	}
	return toks, opens, nil
}

// unescape reads one escape at the start of s: \X or \DDD (a decimal byte).
func unescape(s string) (byte, int, error) {
	if len(s) >= 4 && isDigit(s[1]) && isDigit(s[2]) && isDigit(s[3]) {
		n, _ := strconv.Atoi(s[1:4])
		if n > 255 {
			return 0, 0, fmt.Errorf("bad escape %s", s[:4])
		}
		return byte(n), 4, nil
	}
	if len(s) < 2 {
		return 0, 0, errors.New("backslash at end of line")
	}
	return s[1], 2, nil
}

// unescapeAll decodes every \X and \DDD in s.
func unescapeAll(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			i++
			continue
		}
		c, width, err := unescape(s[i:])
		if err != nil {
			return "", err
		}
		b.WriteByte(c)
		i += width
	}
	return b.String(), nil
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// ---- entries ------------------------------------------------------------

type zoneParser struct {
	origin, firstOrigin string
	ttl                 uint32
	last                string // owner of the previous record, for lines that leave it out
}

// name turns a name as written in the file into a fully qualified one.
func (p *zoneParser) name(s string) (string, error) {
	var full string
	switch {
	case s == "@":
		full = p.origin
	case strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "\\."):
		full = s
	default:
		if p.origin == "" {
			return "", fmt.Errorf("relative name %q but no $ORIGIN", s)
		}
		if p.origin == "." {
			full = s + "."
		} else {
			full = s + "." + p.origin
		}
	}
	if full == "" {
		return "", errors.New("empty name")
	}
	if _, err := splitLabels(full); err != nil {
		return "", fmt.Errorf("name %q: %w", s, err)
	}
	return CanonicalName(full), nil
}

func (p *zoneParser) entry(f []token) (*RR, error) {
	switch strings.ToUpper(f[0].text) {
	case "$ORIGIN":
		if len(f) != 2 || !strings.HasSuffix(f[1].text, ".") {
			return nil, errors.New("$ORIGIN needs one absolute name (ending in '.')")
		}
		p.origin = CanonicalName(f[1].text)
		if p.firstOrigin == "" {
			p.firstOrigin = p.origin
		}
		return nil, nil
	case "$TTL":
		if len(f) != 2 {
			return nil, errors.New("$TTL needs one value")
		}
		ttl, err := parseTTL(f[1].text)
		if err != nil {
			return nil, err
		}
		p.ttl = ttl
		return nil, nil
	case "$INCLUDE", "$GENERATE":
		return nil, fmt.Errorf("%s is not supported", f[0].text)
	}
	if p.firstOrigin == "" {
		p.firstOrigin = p.origin
	}

	rr := &RR{Class: ClassINET, TTL: p.ttl}
	if f[0].leading {
		name, err := p.name(f[0].text)
		if err != nil {
			return nil, err
		}
		rr.Name = name
		f = f[1:]
	} else {
		if p.last == "" {
			return nil, errors.New("the first record needs an owner name")
		}
		rr.Name = p.last
	}
	p.last = rr.Name

	// Then TTL and class, in either order, then the type.
	for len(f) > 0 {
		word := strings.ToUpper(f[0].text)
		if word == "IN" {
			f = f[1:]
			continue
		}
		if word == "CH" || word == "HS" || word == "CS" {
			return nil, fmt.Errorf("class %s is not supported", word)
		}
		if ttl, err := parseTTL(word); err == nil && !f[0].quoted {
			rr.TTL = ttl
			f = f[1:]
			continue
		}
		break
	}
	if len(f) == 0 {
		return nil, errors.New("missing record type")
	}
	t, ok := ParseType(f[0].text)
	if !ok || t == TypeANY {
		return nil, fmt.Errorf("unknown record type %q", f[0].text)
	}
	rr.Type = t
	data, err := p.rdata(t, f[1:])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", t, err)
	}
	rr.Data = data
	return rr, nil
}

func (p *zoneParser) rdata(t Type, f []token) (RData, error) {
	want := map[Type]int{TypeA: 1, TypeAAAA: 1, TypeNS: 1, TypeCNAME: 1, TypePTR: 1, TypeMX: 2, TypeSRV: 4, TypeSOA: 7}
	if n, ok := want[t]; ok && len(f) != n {
		return nil, fmt.Errorf("needs %d fields, got %d", n, len(f))
	}
	names := func(idx ...int) ([]string, error) {
		out := make([]string, len(idx))
		for i, k := range idx {
			s, err := p.name(f[k].text)
			if err != nil {
				return nil, err
			}
			out[i] = s
		}
		return out, nil
	}
	switch t {
	case TypeA, TypeAAAA:
		addr, err := netip.ParseAddr(f[0].text)
		if err != nil || addr.Zone() != "" {
			return nil, fmt.Errorf("bad address %q", f[0].text)
		}
		if t == TypeA {
			if !addr.Is4() {
				return nil, fmt.Errorf("%q is not an IPv4 address", f[0].text)
			}
			return &A{addr}, nil
		}
		if !addr.Is6() {
			return nil, fmt.Errorf("%q is not an IPv6 address", f[0].text)
		}
		return &AAAA{addr}, nil
	case TypeNS, TypeCNAME, TypePTR:
		n, err := names(0)
		if err != nil {
			return nil, err
		}
		switch t {
		case TypeNS:
			return &NS{n[0]}, nil
		case TypeCNAME:
			return &CNAME{n[0]}, nil
		}
		return &PTR{n[0]}, nil
	case TypeMX:
		pref, err := uint16Field(f[0].text)
		if err != nil {
			return nil, err
		}
		n, err := names(1)
		if err != nil {
			return nil, err
		}
		return &MX{pref, n[0]}, nil
	case TypeSRV:
		var v [3]uint16
		for i := range v {
			x, err := uint16Field(f[i].text)
			if err != nil {
				return nil, err
			}
			v[i] = x
		}
		n, err := names(3)
		if err != nil {
			return nil, err
		}
		return &SRV{v[0], v[1], v[2], n[0]}, nil
	case TypeSOA:
		n, err := names(0, 1)
		if err != nil {
			return nil, err
		}
		var v [5]uint32
		for i := range v {
			x, err := parseTTL(f[2+i].text) // the timers accept 1h, 2d... too
			if err != nil {
				return nil, err
			}
			v[i] = x
		}
		return &SOA{n[0], n[1], v[0], v[1], v[2], v[3], v[4]}, nil
	case TypeTXT:
		if len(f) == 0 {
			return nil, errors.New("needs at least one string")
		}
		r := &TXT{}
		for _, tok := range f {
			if !tok.quoted { // quoted strings were unescaped by the tokenizer
				text, err := unescapeAll(tok.text)
				if err != nil {
					return nil, err
				}
				tok.text = text
			}
			if len(tok.text) > 255 {
				return nil, errors.New("string longer than 255 bytes")
			}
			r.Strings = append(r.Strings, tok.text)
		}
		return r, nil
	}
	return nil, errors.New("not supported in zone files")
}

func uint16Field(s string) (uint16, error) {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("bad number %q", s)
	}
	return uint16(n), nil
}

// parseTTL accepts seconds ("3600") or BIND's units ("1h30m", "2d", "1w").
func parseTTL(s string) (uint32, error) {
	if s == "" {
		return 0, errors.New("empty TTL")
	}
	var total, n uint64
	digits := false
	for i := range len(s) {
		c := s[i]
		if isDigit(c) {
			n = n*10 + uint64(c-'0')
			digits = true
			if n > 1<<32 {
				return 0, fmt.Errorf("TTL %q is too large", s)
			}
			continue
		}
		unit := map[byte]uint64{'s': 1, 'm': 60, 'h': 3600, 'd': 86400, 'w': 604800}[c|0x20]
		if unit == 0 || !digits {
			return 0, fmt.Errorf("bad TTL %q", s)
		}
		total += n * unit
		n, digits = 0, false
	}
	total += n
	if total > 1<<31-1 { // RFC 2181: TTLs are at most 2^31 - 1
		return 0, fmt.Errorf("TTL %q is too large", s)
	}
	return uint32(total), nil
}
