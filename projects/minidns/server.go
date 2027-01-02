package minidns

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"time"
)

// Answer builds the response to a query from the zones this server is
// authoritative for. It is pure (no network), which makes it easy to test.
func Answer(zones []*Zone, q *Message) *Message {
	resp := &Message{Header: Header{
		ID:               q.ID,
		Response:         true,
		Opcode:           q.Opcode,
		RecursionDesired: q.RecursionDesired, // copied back, but we never recurse
	}}
	if q.Response {
		resp.Rcode = RcodeFormErr
		return resp
	}
	if q.Opcode != 0 {
		resp.Rcode = RcodeNotImp
		return resp
	}
	if len(q.Questions) != 1 {
		resp.Rcode = RcodeFormErr
		return resp
	}
	question := q.Questions[0]
	resp.Questions = []Question{question}
	if question.Class != ClassINET {
		resp.Rcode = RcodeRefused
		return resp
	}
	name := CanonicalName(question.Name)
	z := findZone(zones, name)
	if z == nil {
		resp.Rcode = RcodeRefused // not ours, and we don't recurse
		return resp
	}
	z.answer(resp, name, question.Type)
	return resp
}

// findZone picks the zone with the longest origin that contains name.
func findZone(zones []*Zone, name string) *Zone {
	var best *Zone
	for _, z := range zones {
		if InZone(name, z.Origin) && (best == nil || len(z.Origin) > len(best.Origin)) {
			best = z
		}
	}
	return best
}

func (z *Zone) answer(resp *Message, name string, qtype Type) {
	resp.Authoritative = true
	for hops := 0; ; hops++ {
		// 1. Delegation: if a name between the apex and this one has NS
		//    records, that part of the tree belongs to another server. Say
		//    who they are (a "referral"), with their addresses if we know them.
		if cut := z.delegation(name); cut != "" {
			resp.Authoritative = len(resp.Answers) > 0 // only our CNAMEs are authoritative
			resp.Authority = z.rrset(cut, TypeNS)
			z.addGlue(resp, resp.Authority)
			return
		}
		rrs, exists := z.names[name]
		if !exists {
			// 2. An "empty non-terminal": a.b.example.com exists, so
			//    b.example.com exists too, even with no records of its own.
			//    The answer is "no data", not "no such name".
			if !z.hasDescendant(name) {
				resp.Rcode = RcodeNXDomain
			}
			z.addNegative(resp)
			return
		}
		// 3. A CNAME redirects every type except CNAME itself.
		if cname := z.rrset(name, TypeCNAME); len(cname) > 0 && qtype != TypeCNAME && qtype != TypeANY {
			resp.Answers = append(resp.Answers, cname[0])
			target := CanonicalName(cname[0].Data.(*CNAME).Target)
			if !InZone(target, z.Origin) || hops >= 8 {
				return // the client follows it from here
			}
			name = target
			continue
		}
		// 4. The records themselves, or "no data" if this name has none of that type.
		var match []RR
		for _, rr := range rrs {
			if rr.Type == qtype || qtype == TypeANY {
				match = append(match, rr)
			}
		}
		if len(match) == 0 {
			z.addNegative(resp)
			return
		}
		resp.Answers = append(resp.Answers, match...)
		if name == z.Origin && qtype != TypeNS && qtype != TypeANY {
			resp.Authority = z.rrset(z.Origin, TypeNS)
		}
		z.addGlue(resp, append(append([]RR{}, match...), resp.Authority...))
		return
	}
}

// delegation returns the closest zone cut above or at name (below the
// apex), or "" if there is none.
func (z *Zone) delegation(name string) string {
	cut := ""
	for n := name; n != z.Origin && InZone(n, z.Origin); n = parent(n) {
		if len(z.rrset(n, TypeNS)) > 0 {
			cut = n // keep going: the one nearest the apex wins
		}
	}
	return cut
}

func parent(name string) string {
	i := strings.IndexByte(name, '.')
	if i < 0 || i == len(name)-1 {
		return "."
	}
	return name[i+1:]
}

func (z *Zone) hasDescendant(name string) bool {
	for n := range z.names {
		if strings.HasSuffix(n, "."+name) {
			return true
		}
	}
	return false
}

// addNegative puts the SOA in the authority section. Resolvers cache a
// negative answer for the smaller of the SOA's TTL and its MINIMUM field
// (RFC 2308), so we send it with that TTL.
func (z *Zone) addNegative(resp *Message) {
	soa := z.SOA()
	if min := soa.Data.(*SOA).Minimum; min < soa.TTL {
		soa.TTL = min
	}
	resp.Authority = []RR{soa}
}

// addGlue adds A and AAAA records for the hosts named by NS, MX and SRV
// records, when this zone has them, so the client needn't ask again.
func (z *Zone) addGlue(resp *Message, rrs []RR) {
	seen := map[string]bool{}
	for _, rr := range rrs {
		var host string
		switch d := rr.Data.(type) {
		case *NS:
			host = d.Host
		case *MX:
			host = d.Host
		case *SRV:
			host = d.Target
		default:
			continue
		}
		host = CanonicalName(host)
		if seen[host] || !InZone(host, z.Origin) {
			continue
		}
		seen[host] = true
		resp.Additional = append(resp.Additional, z.rrset(host, TypeA)...)
		resp.Additional = append(resp.Additional, z.rrset(host, TypeAAAA)...)
	}
}

// ---- network ------------------------------------------------------------

// MaxUDP is the largest UDP response without EDNS (RFC 1035 section 4.2.1).
const MaxUDP = 512

// Server answers DNS queries over UDP and TCP.
type Server struct {
	Zones  []*Zone
	Logger *log.Logger // nil for no logging

	mu     sync.Mutex
	closed bool
	udp    net.PacketConn
	tcp    net.Listener
	wg     sync.WaitGroup
}

// Listen binds UDP and TCP on addr ("127.0.0.1:5353"; port 0 picks one)
// and starts serving. It returns the UDP address actually used.
func (s *Server) Listen(addr string) (string, error) {
	udp, err := net.ListenPacket("udp", addr)
	if err != nil {
		return "", err
	}
	// TCP on the same port as UDP, so clients can fall back to it.
	tcp, err := net.Listen("tcp", udp.LocalAddr().String())
	if err != nil {
		udp.Close()
		return "", err
	}
	s.mu.Lock()
	s.udp, s.tcp = udp, tcp
	s.mu.Unlock()
	s.wg.Add(2)
	go s.serveUDP()
	go s.serveTCP()
	return udp.LocalAddr().String(), nil
}

// Close stops the server and waits for it to finish.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	udp, tcp := s.udp, s.tcp
	s.mu.Unlock()
	if udp != nil {
		udp.Close()
	}
	if tcp != nil {
		tcp.Close()
	}
	s.wg.Wait()
	return nil
}

func (s *Server) logf(format string, args ...any) {
	if s.Logger != nil {
		s.Logger.Printf(format, args...)
	}
}

// respond turns raw query bytes into raw response bytes. limit is the
// largest response allowed (512 for UDP).
func (s *Server) respond(query []byte, limit int, from net.Addr) []byte {
	q, err := Unpack(query)
	if err != nil {
		if len(query) < 12 {
			return nil // too short to even reply to
		}
		// Reply FORMERR with just the ID, so the client isn't left waiting.
		resp := &Message{Header: Header{ID: binary.BigEndian.Uint16(query), Response: true, Rcode: RcodeFormErr}}
		out, _ := resp.Pack()
		s.logf("%s: bad query: %v", from, err)
		return out
	}
	resp := Answer(s.Zones, q)
	out, err := resp.Pack()
	if err != nil {
		resp = &Message{Header: Header{ID: q.ID, Response: true, Rcode: RcodeServFail}, Questions: q.Questions}
		out, _ = resp.Pack()
	}
	if len(out) > limit {
		// Too big for UDP: send the header and question with TC set, and
		// the client asks again over TCP.
		resp.Truncated = true
		resp.Answers, resp.Authority, resp.Additional = nil, nil, nil
		out, _ = resp.Pack()
	}
	if len(q.Questions) == 1 {
		s.logf("%s %s %s -> %s, %s, %d bytes", from, q.Questions[0].Name, q.Questions[0].Type,
			RcodeName(resp.Rcode), plural(len(resp.Answers), "answer"), len(out))
	}
	return out
}

func (s *Server) serveUDP() {
	defer s.wg.Done()
	buf := make([]byte, 65535)
	for {
		n, from, err := s.udp.ReadFrom(buf)
		if err != nil {
			if s.isClosed() {
				return
			}
			continue
		}
		if out := s.respond(buf[:n], MaxUDP, from); out != nil {
			s.udp.WriteTo(out, from)
		}
	}
}

func (s *Server) serveTCP() {
	defer s.wg.Done()
	for {
		conn, err := s.tcp.Accept()
		if err != nil {
			if s.isClosed() {
				return
			}
			continue
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			defer conn.Close()
			// Over TCP each message is preceded by its length in 2 bytes.
			// One connection may carry several queries.
			for {
				conn.SetDeadline(time.Now().Add(10 * time.Second))
				query, err := readTCP(conn)
				if err != nil {
					return
				}
				out := s.respond(query, 0xFFFF, conn.RemoteAddr())
				if out == nil || writeTCP(conn, out) != nil {
					return
				}
			}
		}()
	}
}

func (s *Server) isClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

func readTCP(r io.Reader) ([]byte, error) {
	var size [2]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(r, msg)
	return msg, err
}

func writeTCP(w io.Writer, msg []byte) error {
	_, err := w.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...))
	return err
}

// ---- client -------------------------------------------------------------

// Exchange sends q to server ("host:port") and returns the response. It
// uses UDP, and repeats the query over TCP if the answer was truncated
// (or straight away if useTCP is set).
func Exchange(ctx context.Context, server string, q *Message, useTCP bool) (*Message, error) {
	query, err := q.Pack()
	if err != nil {
		return nil, err
	}
	if !useTCP {
		resp, err := exchangeUDP(ctx, server, query, q)
		if err != nil || !resp.Truncated {
			return resp, err
		}
	}
	return exchangeTCP(ctx, server, query, q)
}

func exchangeUDP(ctx context.Context, server string, query []byte, q *Message) (*Message, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "udp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	if _, err := conn.Write(query); err != nil {
		return nil, err
	}
	buf := make([]byte, 65535)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return nil, err
		}
		resp, err := Unpack(buf[:n])
		// Ignore anything that isn't the answer to our question: a stray
		// or forged packet must match the random ID and the question.
		if err == nil && matches(q, resp) {
			return resp, nil
		}
	}
}

func exchangeTCP(ctx context.Context, server string, query []byte, q *Message) (*Message, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", server)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		conn.SetDeadline(deadline)
	}
	if err := writeTCP(conn, query); err != nil {
		return nil, err
	}
	raw, err := readTCP(conn)
	if err != nil {
		return nil, err
	}
	resp, err := Unpack(raw)
	if err != nil {
		return nil, err
	}
	if !matches(q, resp) {
		return nil, errors.New("response does not match the query")
	}
	return resp, nil
}

func matches(q, resp *Message) bool {
	if !resp.Response || resp.ID != q.ID || len(resp.Questions) != len(q.Questions) {
		return false
	}
	for i := range q.Questions {
		a, b := q.Questions[i], resp.Questions[i]
		if a.Type != b.Type || a.Class != b.Class || CanonicalName(a.Name) != CanonicalName(b.Name) {
			return false
		}
	}
	return true
}
