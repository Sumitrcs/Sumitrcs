package minidns

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
)

// flagsOf rebuilds the 16-bit flags field from a header.
func flagsOf(h Header) int {
	f := h.Rcode | h.Opcode<<11
	for bit, on := range map[int]bool{15: h.Response, 10: h.Authoritative, 9: h.Truncated, 8: h.RecursionDesired,
		7: h.RecursionAvailable, 6: h.Zero, 5: h.AuthenticatedData, 4: h.CheckingDisabled} {
		if on {
			f |= 1 << bit
		}
	}
	return f
}

type wireCase struct {
	id, flags int
	wire      []byte
	records   []string
}

func loadWireCases(t testing.TB) []wireCase {
	f, err := os.Open("testdata/wire_cases.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var cases []wireCase
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "|", 3)
		var c wireCase
		fmt.Sscanf(parts[0], "%d %d", &c.id, &c.flags)
		c.wire, err = hex.DecodeString(parts[1])
		if err != nil {
			t.Fatal(err)
		}
		if parts[2] != "" {
			c.records = strings.Split(parts[2], "\t")
		}
		cases = append(cases, c)
	}
	return cases
}

// 400 random messages packed by dnspython: minidns must read the same
// header and the same records, and packing them again must give exactly
// the same bytes (including every compression pointer).
func TestWireCasesFromDNSPython(t *testing.T) {
	cases := loadWireCases(t)
	if len(cases) != 400 {
		t.Fatalf("got %d cases", len(cases))
	}
	records, identical, withSRV := 0, 0, 0
	for i, c := range cases {
		m, err := Unpack(c.wire)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		if int(m.ID) != c.id || flagsOf(m.Header) != c.flags {
			t.Errorf("case %d: id %d flags %#x, want %d %#x", i, m.ID, flagsOf(m.Header), c.id, c.flags)
		}
		var got []string
		for _, s := range []struct {
			tag string
			rrs []RR
		}{{"an", m.Answers}, {"au", m.Authority}, {"ad", m.Additional}} {
			for _, rr := range s.rrs {
				got = append(got, fmt.Sprintf("%s %s %d %s %s", s.tag, rr.Name, rr.TTL, rr.Type, rr.Data))
			}
		}
		if !reflect.DeepEqual(got, c.records) && !(len(got) == 0 && len(c.records) == 0) {
			t.Errorf("case %d:\n got %q\nwant %q", i, got, c.records)
		}
		records += len(got)
		packed, err := m.Pack()
		if err != nil {
			t.Fatalf("case %d: pack: %v", i, err)
		}
		// dnspython compresses SRV targets, which RFC 2782 forbids, so
		// messages with SRV records differ there. Those must still read
		// back to the same message; all others must match byte for byte.
		if hasSRV(m) {
			back, err := Unpack(packed)
			if err != nil || !reflect.DeepEqual(back, m) {
				t.Errorf("case %d: round trip failed: %v", i, err)
			}
			withSRV++
		} else if !bytes.Equal(packed, c.wire) {
			t.Errorf("case %d: packed bytes differ from dnspython's\n got %x\nwant %x", i, packed, c.wire)
		} else {
			identical++
		}
	}
	if records < 1500 || identical < 150 {
		t.Errorf("only %d records checked, %d byte-identical messages", records, identical)
	}
	t.Logf("%d records; %d messages byte-identical to dnspython's, %d with SRV compared by content", records, identical, withSRV)
}

func hasSRV(m *Message) bool {
	for _, rrs := range [][]RR{m.Answers, m.Authority, m.Additional} {
		for _, rr := range rrs {
			if rr.Type == TypeSRV {
				return true
			}
		}
	}
	return false
}

func TestNameCompression(t *testing.T) {
	m := &Message{
		Header:    Header{ID: 1, Response: true},
		Questions: []Question{{"www.example.com.", TypeA, ClassINET}},
		Answers: []RR{
			{"WWW.Example.COM.", TypeCNAME, ClassINET, 60, &CNAME{"web.example.com."}},
			{"web.example.com.", TypeMX, ClassINET, 60, &MX{10, "mail.example.com."}},
		},
	}
	wire, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	// Question name at 12 (17 bytes). Then: answer 1's name is a pointer to
	// 12 (compression ignores case); its CNAME data is "web" + pointer to
	// "example.com." at 16; answer 2's name points at "web..." in that data.
	want := "0001 8000 0001 0002 0000 0000" +
		"03777777076578616d706c6503636f6d00 0001 0001" +
		"c00c 0005 0001 0000003c 0006 03776562c010" +
		"c02d 000f 0001 0000003c 0009 000a 046d61696cc010"
	if got := hex.EncodeToString(wire); got != strings.ReplaceAll(want, " ", "") {
		t.Errorf("wire:\n got %s\nwant %s", got, strings.ReplaceAll(want, " ", ""))
	}
	back, err := Unpack(wire)
	if err != nil {
		t.Fatal(err)
	}
	// The pointer means the name is read from the question, so it comes
	// back spelled as the question spelled it. DNS names ignore case, so
	// it's the same name.
	if back.Answers[0].Name != "www.example.com." || back.Answers[1].Data.String() != "10 mail.example.com." {
		t.Errorf("round trip: %v", back.Answers)
	}
	// SRV targets are never compressed (RFC 2782).
	srv := &Message{Questions: []Question{{"example.com.", TypeSRV, ClassINET}},
		Answers: []RR{{"example.com.", TypeSRV, ClassINET, 1, &SRV{1, 2, 3, "example.com."}}}}
	wire, _ = srv.Pack()
	if !bytes.HasSuffix(wire, []byte("\x07example\x03com\x00")) {
		t.Errorf("SRV target was compressed: %x", wire)
	}
}

// header returns a 12-byte header with the given counts.
func header(qd, an int) []byte {
	return []byte{0, 1, 0x81, 0, 0, byte(qd), 0, byte(an), 0, 0, 0, 0}
}

func TestBadNames(t *testing.T) {
	cases := []struct {
		name string
		body string // hex after the header (1 question)
		want error
	}{
		{"pointer to itself", "c00c00010001", errBadPointer},
		{"pointer forward", "c01000010001", errBadPointer},
		{"label type 0x40", "4000", errBadLabelType},
		{"ends inside a label", "0361", errTruncated},
		{"no terminating zero", "0161", errTruncated},
		{"half a pointer", "c0", errTruncated},
		{"missing type and class", "00", errTruncated},
	}
	for _, c := range cases {
		body, _ := hex.DecodeString(c.body)
		_, err := Unpack(append(header(1, 0), body...))
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	// A name of 4 labels of 63 bytes is 257 bytes on the wire: too long,
	// even when it's assembled from pointers.
	var long []byte
	for range 4 {
		long = append(long, 63)
		long = append(long, bytes.Repeat([]byte("a"), 63)...)
	}
	long = append(long, 0, 0, 1, 0, 1)
	if _, err := Unpack(append(header(1, 0), long...)); !errors.Is(err, errNameTooLong) {
		t.Errorf("long name: %v", err)
	}
	// A chain of pointers that each go back a little: it terminates, but
	// the jump limit stops it first.
	msg := header(1, 0)
	msg = append(msg, 0) // offset 12: the root name
	for i := range 100 {
		prev := 11 + 2*i // the pointer before this one
		if i == 0 {
			prev = 12 // the root name
		}
		msg = append(msg, 0xC0, byte(prev))
	}
	if _, _, err := readName(msg, len(msg)-2); !errors.Is(err, errPointerLoop) {
		t.Errorf("long pointer chain: %v", err)
	}
	if _, err := Unpack(header(0, 0)[:11]); !errors.Is(err, errTruncated) {
		t.Errorf("short header: %v", err)
	}
	// Trailing junk is an error, not silently ignored.
	if _, err := Unpack(append(header(0, 0), 0)); err == nil {
		t.Error("trailing byte accepted")
	}
}

func TestNamesWhenPacking(t *testing.T) {
	long := strings.Repeat("a", 64) + ".com."
	for name, want := range map[string]error{
		long:                             errLabelTooLong,
		strings.Repeat("abc.", 64) + ".": errEmptyLabel,
		strings.Repeat("abc.", 64):       errNameTooLong, // 64 x 4 + 1 = 257 bytes
		"a..b.":                          errEmptyLabel,
	} {
		m := &Message{Questions: []Question{{name, TypeA, ClassINET}}}
		if _, err := m.Pack(); !errors.Is(err, want) {
			t.Errorf("%.20q...: got %v, want %v", name, err, want)
		}
	}
	// 63 x 3 + 61 + 5 = 255 bytes: the longest legal name.
	max := strings.Repeat(strings.Repeat("b", 63)+".", 3) + strings.Repeat("c", 61) + "."
	m := &Message{Questions: []Question{{max, TypeA, ClassINET}}}
	wire, err := m.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if back, err := Unpack(wire); err != nil || back.Questions[0].Name != max {
		t.Errorf("255-byte name: %v", err)
	}
	// An escaped dot is part of a label, not a separator.
	m = &Message{Questions: []Question{{`first\.last.example.com.`, TypeA, ClassINET}}}
	wire, _ = m.Pack()
	if !bytes.Contains(wire, []byte("\x0afirst.last\x07example")) {
		t.Errorf("escaped dot: %x", wire)
	}
	back, _ := Unpack(wire)
	if back.Questions[0].Name != `first\.last.example.com.` {
		t.Errorf("escaped dot round trip: %s", back.Questions[0].Name)
	}
	// The root name.
	m = &Message{Questions: []Question{{".", TypeNS, ClassINET}}}
	wire, _ = m.Pack()
	if back, _ := Unpack(wire); back.Questions[0].Name != "." {
		t.Errorf("root: %q", back.Questions[0].Name)
	}
}

func TestBadRecordData(t *testing.T) {
	rr := func(typ int, data string) []byte {
		msg := header(0, 1)
		msg = append(msg, 0, 0, byte(typ), 0, 1, 0, 0, 0, 0)
		d, _ := hex.DecodeString(data)
		return append(append(msg, 0, byte(len(d))), d...)
	}
	for _, c := range []struct {
		name string
		msg  []byte
	}{
		{"A with 3 bytes", rr(1, "010203")},
		{"AAAA with 4 bytes", rr(28, "01020304")},
		{"MX too short", rr(15, "00")},
		{"NS with bytes after the name", rr(2, "000000")},
		{"TXT string past the end", rr(16, "05616263")},
		{"empty TXT", rr(16, "")},
		{"SOA missing timers", rr(6, "0000000000")},
		{"name in data points outside it", rr(5, "01")},
	} {
		if _, err := Unpack(c.msg); err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
	// Data length past the end of the message.
	msg := rr(1, "01020304")
	msg[len(msg)-5] = 9
	if _, err := Unpack(msg); !errors.Is(err, errTruncated) {
		t.Errorf("rdlength past end: %v", err)
	}
	// Packing checks address families and string lengths.
	for _, d := range []RData{&A{netip.MustParseAddr("::1")}, &AAAA{netip.MustParseAddr("1.2.3.4")}, &AAAA{},
		&TXT{}, &TXT{[]string{strings.Repeat("x", 256)}}} {
		m := &Message{Answers: []RR{{"a.", TypeA, ClassINET, 1, d}}}
		if _, err := m.Pack(); err == nil {
			t.Errorf("%T %v: packed", d, d)
		}
	}
}

func TestTypesAndText(t *testing.T) {
	for s, want := range map[string]Type{"a": TypeA, "AAAA": TypeAAAA, "Mx": TypeMX, "TYPE65280": 65280, "any": TypeANY} {
		if got, ok := ParseType(s); !ok || got != want {
			t.Errorf("ParseType(%q) = %v %v", s, got, ok)
		}
	}
	for _, s := range []string{"", "AX", "TYPE", "TYPE0", "TYPEx"} {
		if _, ok := ParseType(s); ok {
			t.Errorf("ParseType(%q) accepted", s)
		}
	}
	if Type(99).String() != "TYPE99" || RcodeName(3) != "NXDOMAIN" || RcodeName(9) != "RCODE9" {
		t.Error("names")
	}
	txt := &TXT{[]string{"say \"hi\"", "tab\there", "\\", "\xff"}}
	if got := txt.String(); got != `"say \"hi\"" "tab\009here" "\\" "\255"` {
		t.Errorf("TXT text: %s", got)
	}
	if CanonicalName("WWW.Example.com") != "www.example.com." || CanonicalName("a.") != "a." {
		t.Error("CanonicalName")
	}
}

// Whatever bytes arrive, Unpack must not panic, and anything it accepts
// must survive a round trip through Pack and Unpack unchanged.
func FuzzUnpack(f *testing.F) {
	for _, c := range loadWireCases(f)[:50] {
		f.Add(c.wire)
	}
	f.Add(append(header(1, 0), 0xC0, 0x0C, 0, 1, 0, 1))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := Unpack(data)
		if err != nil {
			return
		}
		wire, err := m.Pack()
		if err != nil {
			// Possible for inputs we read but won't write (e.g. a label
			// with a dot in it that exceeds 255 bytes once escaped).
			return
		}
		back, err := Unpack(wire)
		if err != nil {
			t.Fatalf("re-reading our own output: %v\n%x", err, wire)
		}
		// Compression ignores case, so a name can come back spelled like an
		// earlier one ("mAiL." for "mail."). Compare names in lower case.
		if !reflect.DeepEqual(lowerNames(m), lowerNames(back)) {
			t.Fatalf("round trip changed the message:\n%v\n%v", m, back)
		}
		// And from then on the bytes are stable.
		again, err := back.Pack()
		if err != nil || !bytes.Equal(again, wire) {
			t.Fatalf("packing twice gave different bytes: %v", err)
		}
	})
}

// lowerNames returns a copy of m with every domain name in lower case.
func lowerNames(m *Message) *Message {
	c := *m
	c.Questions = append([]Question(nil), m.Questions...)
	for i := range c.Questions {
		c.Questions[i].Name = strings.ToLower(c.Questions[i].Name)
	}
	lower := func(rrs []RR) []RR {
		out := append([]RR(nil), rrs...)
		for i := range out {
			out[i].Name = strings.ToLower(out[i].Name)
			switch d := out[i].Data.(type) {
			case *NS:
				out[i].Data = &NS{strings.ToLower(d.Host)}
			case *CNAME:
				out[i].Data = &CNAME{strings.ToLower(d.Target)}
			case *PTR:
				out[i].Data = &PTR{strings.ToLower(d.Target)}
			case *MX:
				out[i].Data = &MX{d.Preference, strings.ToLower(d.Host)}
			case *SRV:
				out[i].Data = &SRV{d.Priority, d.Weight, d.Port, strings.ToLower(d.Target)}
			case *SOA:
				x := *d
				x.MName, x.RName = strings.ToLower(d.MName), strings.ToLower(d.RName)
				out[i].Data = &x
			}
		}
		return out
	}
	c.Answers, c.Authority, c.Additional = lower(m.Answers), lower(m.Authority), lower(m.Additional)
	return &c
}
