package minidns

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func ask(zones []*Zone, name string, t Type) *Message {
	return Answer(zones, &Message{
		Header:    Header{ID: 7, RecursionDesired: true},
		Questions: []Question{{name, t, ClassINET}},
	})
}

// summary lists a section as "name type data" lines.
func summary(rrs []RR) string {
	var parts []string
	for _, rr := range rrs {
		parts = append(parts, rr.Name+" "+rr.Type.String()+" "+rr.Data.String())
	}
	return strings.Join(parts, " | ")
}

func TestAnswers(t *testing.T) {
	zones := []*Zone{loadExample(t)}
	soa := "example.com. SOA ns1.example.com. hostmaster.example.com. 2027010201 7200 900 1209600 300"
	cases := []struct {
		name  string
		qtype Type
		rcode int
		aa    bool
		an    string
		au    string
		ad    string
	}{
		{"www.example.com.", TypeA, 0, true, "www.example.com. A 192.0.2.10 | www.example.com. A 192.0.2.11", "", ""},
		{"WWW.EXAMPLE.COM", TypeAAAA, 0, true, "www.example.com. AAAA 2001:db8::10", "", ""},
		{"www.example.com.", TypeANY, 0, true, "www.example.com. A 192.0.2.10 | www.example.com. A 192.0.2.11 | www.example.com. AAAA 2001:db8::10", "", ""},
		// A CNAME chain is followed inside the zone.
		{"docs.example.com.", TypeA, 0, true, "docs.example.com. CNAME blog.example.com. | blog.example.com. CNAME www.example.com. | www.example.com. A 192.0.2.10 | www.example.com. A 192.0.2.11", "", ""},
		// Asking for the CNAME itself returns just that.
		{"blog.example.com.", TypeCNAME, 0, true, "blog.example.com. CNAME www.example.com.", "", ""},
		// A CNAME leaving the zone: the client follows it elsewhere.
		{"shop.example.com.", TypeA, 0, true, "shop.example.com. CNAME shops.example.org.", "", ""},
		// The name exists, but has no records of this type: NOERROR, no data.
		{"www.example.com.", TypeMX, 0, true, "", soa, ""},
		{"blog.example.com.", TypeMX, 0, true, "blog.example.com. CNAME www.example.com.", soa, ""},
		// No such name: NXDOMAIN, with the SOA so resolvers can cache it.
		{"nope.example.com.", TypeA, RcodeNXDomain, true, "", soa, ""},
		{"a.b.c.nope.example.com.", TypeTXT, RcodeNXDomain, true, "", soa, ""},
		// Empty non-terminals exist: no data, not NXDOMAIN.
		{"deep.tree.example.com.", TypeA, 0, true, "", soa, ""},
		{"tree.example.com.", TypeTXT, 0, true, "", soa, ""},
		{"_tcp.example.com.", TypeSRV, 0, true, "", soa, ""},
		// Extra addresses for the hosts that MX, SRV and NS name.
		{"example.com.", TypeMX, 0, true, "example.com. MX 10 mail.example.com. | example.com. MX 20 backup-mail.example.net.",
			"example.com. NS ns1.example.com. | example.com. NS ns2.example.net.",
			"mail.example.com. A 192.0.2.25 | mail.example.com. AAAA 2001:db8::25 | ns1.example.com. A 192.0.2.53"},
		{"example.com.", TypeNS, 0, true, "example.com. NS ns1.example.com. | example.com. NS ns2.example.net.", "", "ns1.example.com. A 192.0.2.53"},
		{"_sip._tcp.example.com.", TypeSRV, 0, true, "_sip._tcp.example.com. SRV 10 60 5060 sip.example.com.", "", "sip.example.com. A 192.0.2.60"},
		{"hello.example.com.", TypeTXT, 0, true, `hello.example.com. TXT "Hello, \"DNS\"!" "a second string"`, "", ""},
		// Delegation: dev.example.com belongs to another server. Not
		// authoritative; the NS records and their address ("glue").
		{"dev.example.com.", TypeA, 0, false, "", "dev.example.com. NS ns.dev.example.com.", "ns.dev.example.com. A 192.0.2.200"},
		{"x.y.dev.example.com.", TypeA, 0, false, "", "dev.example.com. NS ns.dev.example.com.", "ns.dev.example.com. A 192.0.2.200"},
		{"ns.dev.example.com.", TypeA, 0, false, "", "dev.example.com. NS ns.dev.example.com.", "ns.dev.example.com. A 192.0.2.200"},
		{"dev.example.com.", TypeNS, 0, false, "", "dev.example.com. NS ns.dev.example.com.", "ns.dev.example.com. A 192.0.2.200"},
		// Not our zone, and we don't recurse.
		{"example.org.", TypeA, RcodeRefused, false, "", "", ""},
		{"com.", TypeA, RcodeRefused, false, "", "", ""},
	}
	for _, c := range cases {
		r := ask(zones, c.name, c.qtype)
		if r.Rcode != c.rcode || r.Authoritative != c.aa || summary(r.Answers) != c.an || summary(r.Authority) != c.au || summary(r.Additional) != c.ad {
			t.Errorf("%s %s:\n got %s aa=%v\n   an: %s\n   au: %s\n   ad: %s\nwant %s aa=%v\n   an: %s\n   au: %s\n   ad: %s",
				c.name, c.qtype, RcodeName(r.Rcode), r.Authoritative, summary(r.Answers), summary(r.Authority), summary(r.Additional),
				RcodeName(c.rcode), c.aa, c.an, c.au, c.ad)
		}
		if r.ID != 7 || !r.Response || !r.RecursionDesired || r.RecursionAvailable {
			t.Errorf("%s: header %+v", c.name, r.Header)
		}
		if len(r.Questions) != 1 || r.Questions[0].Name != c.name {
			t.Errorf("%s: question not echoed as asked: %v", c.name, r.Questions)
		}
	}
	// The negative-answer SOA carries the smaller of its TTL and MINIMUM.
	if r := ask(zones, "nope.example.com.", TypeA); r.Authority[0].TTL != 300 {
		t.Errorf("negative TTL %d", r.Authority[0].TTL)
	}
}

func TestMalformedQueries(t *testing.T) {
	zones := []*Zone{loadExample(t)}
	q := func(h Header, qs ...Question) *Message { return Answer(zones, &Message{Header: h, Questions: qs}) }
	www := Question{"www.example.com.", TypeA, ClassINET}
	if r := q(Header{}); r.Rcode != RcodeFormErr {
		t.Errorf("no question: %s", RcodeName(r.Rcode))
	}
	if r := q(Header{}, www, www); r.Rcode != RcodeFormErr {
		t.Errorf("two questions: %s", RcodeName(r.Rcode))
	}
	if r := q(Header{Opcode: 2}, www); r.Rcode != RcodeNotImp {
		t.Errorf("status opcode: %s", RcodeName(r.Rcode))
	}
	if r := q(Header{Response: true}, www); r.Rcode != RcodeFormErr {
		t.Errorf("a response as a query: %s", RcodeName(r.Rcode))
	}
	if r := q(Header{}, Question{"www.example.com.", TypeA, 3}); r.Rcode != RcodeRefused {
		t.Errorf("class CH: %s", RcodeName(r.Rcode))
	}
}

func TestZoneSelectionAndLoops(t *testing.T) {
	parent, err := parse(t, base+"www A 192.0.2.1\nsub NS ns.sub\nns.sub A 192.0.2.99\nloop1 CNAME loop2\nloop2 CNAME loop1\n")
	if err != nil {
		t.Fatal(err)
	}
	child, err := ParseZone(strings.NewReader(base+"www A 198.51.100.1\n"), "sub.example.com.")
	if err != nil {
		t.Fatal(err)
	}
	zones := []*Zone{parent, child}
	// The longest matching origin wins: the server holds both zones, so
	// it answers for sub.example.com itself instead of referring.
	if r := ask(zones, "www.sub.example.com.", TypeA); summary(r.Answers) != "www.sub.example.com. A 198.51.100.1" || !r.Authoritative {
		t.Errorf("child zone: %s", summary(r.Answers))
	}
	if r := ask(zones[:1], "www.sub.example.com.", TypeA); summary(r.Authority) != "sub.example.com. NS ns.sub.example.com." {
		t.Errorf("referral: %s", summary(r.Authority))
	}
	// Below a cut, everything belongs to the child, even NS records
	// further down: the referral is to the cut nearest the apex.
	nested, err := parse(t, base+"sub NS ns.sub\nns.sub A 192.0.2.99\ndeeper.sub NS ns.elsewhere.example.\n")
	if err != nil {
		t.Fatal(err)
	}
	if r := ask([]*Zone{nested}, "a.deeper.sub.example.com.", TypeA); summary(r.Authority) != "sub.example.com. NS ns.sub.example.com." {
		t.Errorf("nested cut: %s", summary(r.Authority))
	}
	// A CNAME loop stops instead of spinning forever.
	r := ask(zones, "loop1.example.com.", TypeA)
	if len(r.Answers) != 9 || r.Rcode != 0 {
		t.Errorf("loop: %d answers, %s", len(r.Answers), RcodeName(r.Rcode))
	}
	// A CNAME to a name that doesn't exist: NXDOMAIN, with the CNAME kept (RFC 6604).
	dangling, _ := parse(t, base+"old CNAME gone\n")
	r = ask([]*Zone{dangling}, "old.example.com.", TypeA)
	if r.Rcode != RcodeNXDomain || summary(r.Answers) != "old.example.com. CNAME gone.example.com." {
		t.Errorf("dangling CNAME: %s %s", RcodeName(r.Rcode), summary(r.Answers))
	}
}

// ---- over the network ---------------------------------------------------

func startServer(t *testing.T, zones ...*Zone) string {
	t.Helper()
	s := &Server{Zones: zones}
	addr, err := s.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return addr
}

func query(name string, t Type) *Message {
	return &Message{Header: Header{ID: 4242, RecursionDesired: true}, Questions: []Question{{name, t, ClassINET}}}
}

func TestUDPAndTCP(t *testing.T) {
	addr := startServer(t, loadExample(t))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, useTCP := range []bool{false, true} {
		r, err := Exchange(ctx, addr, query("docs.example.com.", TypeA), useTCP)
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Answers) != 4 || r.ID != 4242 {
			t.Errorf("tcp=%v: %v", useTCP, r)
		}
	}
	// Several queries down one TCP connection.
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for i, name := range []string{"www.example.com.", "mail.example.com.", "nope.example.com."} {
		raw, _ := query(name, TypeA).Pack()
		if err := writeTCP(conn, raw); err != nil {
			t.Fatal(err)
		}
		back, err := readTCP(conn)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Unpack(back)
		if err != nil || m.Questions[0].Name != name {
			t.Errorf("query %d on the same connection: %v", i, err)
		}
	}
}

func TestTruncationFallsBackToTCP(t *testing.T) {
	var zone strings.Builder
	zone.WriteString(base)
	for i := range 20 {
		fmt.Fprintf(&zone, "big TXT \"record %02d %s\"\n", i, strings.Repeat("x", 40))
	}
	z, err := parse(t, zone.String())
	if err != nil {
		t.Fatal(err)
	}
	addr := startServer(t, z)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Over plain UDP the answer doesn't fit: TC is set, the records dropped.
	q, _ := query("big.example.com.", TypeTXT).Pack()
	r, err := exchangeUDP(ctx, addr, q, query("big.example.com.", TypeTXT))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Truncated || len(r.Answers) != 0 {
		t.Errorf("UDP: tc=%v answers=%d", r.Truncated, len(r.Answers))
	}
	// Exchange notices and asks again over TCP.
	r, err = Exchange(ctx, addr, query("big.example.com.", TypeTXT), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Truncated || len(r.Answers) != 20 {
		t.Errorf("after fallback: tc=%v answers=%d", r.Truncated, len(r.Answers))
	}
}

func TestGarbageGetsFormErr(t *testing.T) {
	addr := startServer(t, loadExample(t))
	conn, err := net.Dial("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	// A header that promises a question, then nothing.
	conn.Write([]byte{0xAB, 0xCD, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	buf := make([]byte, 512)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Unpack(buf[:n])
	if err != nil || m.ID != 0xABCD || m.Rcode != RcodeFormErr || !m.Response {
		t.Errorf("got %v %v", m, err)
	}
	// Too short to have an ID: no reply at all; the server keeps going.
	conn.Write([]byte{1, 2, 3})
	r, err := Exchange(context.Background(), addr, query("www.example.com.", TypeA), false)
	if err != nil || len(r.Answers) != 2 {
		t.Errorf("server after garbage: %v %v", r, err)
	}
}

func TestClientIgnoresWrongReplies(t *testing.T) {
	// A fake server that first sends a reply with the wrong ID, then one
	// for a different question, then the right one.
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go func() {
		buf := make([]byte, 512)
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		q, _ := Unpack(buf[:n])
		reply := func(id uint16, name string, ip string) {
			r := &Message{Header: Header{ID: id, Response: true}, Questions: []Question{{name, TypeA, ClassINET}}}
			r.Answers = []RR{{name, TypeA, ClassINET, 1, mustA(ip)}}
			raw, _ := r.Pack()
			pc.WriteTo(raw, from)
		}
		reply(q.ID+1, q.Questions[0].Name, "6.6.6.6")
		reply(q.ID, "evil.example.", "6.6.6.7")
		reply(q.ID, q.Questions[0].Name, "192.0.2.1")
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := Exchange(ctx, pc.LocalAddr().String(), query("www.example.com.", TypeA), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Answers[0].Data.String() != "192.0.2.1" {
		t.Errorf("accepted a forged reply: %v", r.Answers)
	}
}

func TestTimeout(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0") // never answers
	defer pc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := Exchange(ctx, pc.LocalAddr().String(), query("a.", TypeA), false); err == nil {
		t.Error("no error from a silent server")
	}
	if time.Since(start) > 2*time.Second {
		t.Error("timeout not respected")
	}
}

func TestConcurrentQueries(t *testing.T) {
	addr := startServer(t, loadExample(t))
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			names := []string{"www.example.com.", "mail.example.com.", "docs.example.com.", "nope.example.com."}
			r, err := Exchange(ctx, addr, query(names[i%4], TypeA), i%3 == 0)
			if err != nil {
				errs <- err
				return
			}
			want := map[int]int{0: 2, 1: 1, 2: 4, 3: 0}[i%4]
			if len(r.Answers) != want {
				errs <- fmt.Errorf("%s: %d answers", names[i%4], len(r.Answers))
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestDump(t *testing.T) {
	r := ask([]*Zone{loadExample(t)}, "www.example.com.", TypeA)
	raw, _ := r.Pack()
	d := Dump(raw)
	for _, want := range []string{"ID 7", "flags: response, authoritative, recursion desired, NOERROR",
		"name www.example.com.  (ends with a pointer to offset 12)", "type A, class IN, TTL 300", "192.0.2.10"} {
		if !strings.Contains(d, want) {
			t.Errorf("dump lacks %q:\n%s", want, d)
		}
	}
	if !strings.Contains(Dump([]byte{1, 2}), "too short") || !strings.Contains(Dump(append(header(1, 0), 0xC0, 0x0C)), "cannot decode") {
		t.Error("dump of bad input")
	}
	s := r.String()
	if !strings.Contains(s, ";; flags: qr aa rd; QUERY: 1, ANSWER: 2") || !strings.Contains(s, "www.example.com.\t300\tIN\tA\t192.0.2.10") {
		t.Errorf("dig-style text:\n%s", s)
	}
}

func mustA(s string) *A {
	return &A{netip.MustParseAddr(s)}
}
