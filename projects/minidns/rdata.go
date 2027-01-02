package minidns

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// RData is the type-specific part of a record.
type RData interface {
	pack(b *builder) error
	// String gives the data in zone-file form: "10 mail.example.com." for MX.
	String() string
}

// A is an IPv4 address.
type A struct{ Addr netip.Addr }

// AAAA is an IPv6 address.
type AAAA struct{ Addr netip.Addr }

// NS names an authoritative name server.
type NS struct{ Host string }

// CNAME says this name is an alias for another.
type CNAME struct{ Target string }

// PTR points from an address (under in-addr.arpa) back to a name.
type PTR struct{ Target string }

// MX names a mail server; lower preference is tried first.
type MX struct {
	Preference uint16
	Host       string
}

// TXT holds one or more strings of up to 255 bytes each.
type TXT struct{ Strings []string }

// SRV locates a service: _sip._tcp.example.com -> host and port.
type SRV struct {
	Priority, Weight, Port uint16
	Target                 string
}

// SOA starts every zone: its primary server, a contact mailbox, and timers.
type SOA struct {
	MName, RName                    string
	Serial                          uint32
	Refresh, Retry, Expire, Minimum uint32 // Minimum is also the TTL for "no such name" answers
}

// Unknown keeps the raw bytes of a type minidns doesn't know.
type Unknown struct{ Data []byte }

func (r *A) pack(b *builder) error {
	if !r.Addr.Is4() {
		return errors.New("A needs an IPv4 address")
	}
	a := r.Addr.As4()
	b.buf = append(b.buf, a[:]...)
	return nil
}

func (r *AAAA) pack(b *builder) error {
	if !r.Addr.Is6() { // ::ffff:192.0.2.1 (IPv4-mapped) is fine: it's still 16 bytes
		return errors.New("AAAA needs an IPv6 address")
	}
	a := r.Addr.As16()
	b.buf = append(b.buf, a[:]...)
	return nil
}

// Names inside NS, CNAME, PTR, MX and SOA data may be compressed (RFC 1035).
// Newer types such as SRV must not be (RFC 2782), so those turn it off.
func (r *NS) pack(b *builder) error    { return b.name(r.Host) }
func (r *CNAME) pack(b *builder) error { return b.name(r.Target) }
func (r *PTR) pack(b *builder) error   { return b.name(r.Target) }

func (r *MX) pack(b *builder) error {
	b.buf = binary.BigEndian.AppendUint16(b.buf, r.Preference)
	return b.name(r.Host)
}

func (r *TXT) pack(b *builder) error {
	if len(r.Strings) == 0 {
		return errors.New("TXT needs at least one string")
	}
	for _, s := range r.Strings {
		if len(s) > 255 {
			return errors.New("TXT string longer than 255 bytes")
		}
		b.buf = append(b.buf, byte(len(s)))
		b.buf = append(b.buf, s...)
	}
	return nil
}

func (r *SRV) pack(b *builder) error {
	b.buf = binary.BigEndian.AppendUint16(b.buf, r.Priority)
	b.buf = binary.BigEndian.AppendUint16(b.buf, r.Weight)
	b.buf = binary.BigEndian.AppendUint16(b.buf, r.Port)
	saved := b.compress
	b.compress = false
	err := b.name(r.Target)
	b.compress = saved
	return err
}

func (r *SOA) pack(b *builder) error {
	if err := b.name(r.MName); err != nil {
		return err
	}
	if err := b.name(r.RName); err != nil {
		return err
	}
	for _, v := range []uint32{r.Serial, r.Refresh, r.Retry, r.Expire, r.Minimum} {
		b.buf = binary.BigEndian.AppendUint32(b.buf, v)
	}
	return nil
}

func (r *Unknown) pack(b *builder) error {
	b.buf = append(b.buf, r.Data...)
	return nil
}

func unpackRData(t Type, msg []byte, off, n int) (RData, error) {
	end := off + n
	data := msg[off:end]
	// name reads a name that must end inside this record's data.
	name := func(at int) (string, int, error) {
		s, next, err := readName(msg, at)
		if err == nil && next > end {
			err = errTruncated
		}
		return s, next, err
	}
	exact := func(next int, r RData) (RData, error) {
		if next != end {
			return nil, fmt.Errorf("record data is %d bytes, expected %d", n, next-off)
		}
		return r, nil
	}
	switch t {
	case TypeA:
		if n != 4 {
			return nil, fmt.Errorf("A data is %d bytes, not 4", n)
		}
		return &A{netip.AddrFrom4([4]byte(data))}, nil
	case TypeAAAA:
		if n != 16 {
			return nil, fmt.Errorf("AAAA data is %d bytes, not 16", n)
		}
		return &AAAA{netip.AddrFrom16([16]byte(data))}, nil
	case TypeNS, TypeCNAME, TypePTR:
		s, next, err := name(off)
		if err != nil {
			return nil, err
		}
		var r RData = &NS{s}
		if t == TypeCNAME {
			r = &CNAME{s}
		} else if t == TypePTR {
			r = &PTR{s}
		}
		return exact(next, r)
	case TypeMX:
		if n < 3 {
			return nil, errTruncated
		}
		s, next, err := name(off + 2)
		if err != nil {
			return nil, err
		}
		return exact(next, &MX{binary.BigEndian.Uint16(data), s})
	case TypeTXT:
		r := &TXT{}
		for i := 0; i < n; {
			l := int(data[i])
			if i+1+l > n {
				return nil, errTruncated
			}
			r.Strings = append(r.Strings, string(data[i+1:i+1+l]))
			i += 1 + l
		}
		if len(r.Strings) == 0 {
			return nil, errors.New("empty TXT record")
		}
		return r, nil
	case TypeSRV:
		if n < 7 {
			return nil, errTruncated
		}
		s, next, err := name(off + 6)
		if err != nil {
			return nil, err
		}
		return exact(next, &SRV{binary.BigEndian.Uint16(data), binary.BigEndian.Uint16(data[2:]),
			binary.BigEndian.Uint16(data[4:]), s})
	case TypeSOA:
		mname, next, err := name(off)
		if err != nil {
			return nil, err
		}
		rname, next, err := name(next)
		if err != nil {
			return nil, err
		}
		if next+20 > end {
			return nil, errTruncated
		}
		v := func(i int) uint32 { return binary.BigEndian.Uint32(msg[next+4*i:]) }
		return exact(next+20, &SOA{mname, rname, v(0), v(1), v(2), v(3), v(4)})
	}
	return &Unknown{append([]byte(nil), data...)}, nil
}

func (r *A) String() string     { return r.Addr.String() }
func (r *AAAA) String() string  { return r.Addr.String() }
func (r *NS) String() string    { return r.Host }
func (r *CNAME) String() string { return r.Target }
func (r *PTR) String() string   { return r.Target }
func (r *MX) String() string    { return fmt.Sprintf("%d %s", r.Preference, r.Host) }
func (r *SRV) String() string {
	return fmt.Sprintf("%d %d %d %s", r.Priority, r.Weight, r.Port, r.Target)
}
func (r *SOA) String() string {
	return fmt.Sprintf("%s %s %d %d %d %d %d", r.MName, r.RName, r.Serial, r.Refresh, r.Retry, r.Expire, r.Minimum)
}
func (r *Unknown) String() string { // RFC 3597: \# length hex
	return fmt.Sprintf("\\# %d %s", len(r.Data), hex.EncodeToString(r.Data))
}

func (r *TXT) String() string {
	parts := make([]string, len(r.Strings))
	for i, s := range r.Strings {
		parts[i] = quote(s)
	}
	return strings.Join(parts, " ")
}

// quote writes a TXT string the way zone files do: in double quotes, with
// quotes and backslashes escaped and unprintable bytes as \DDD.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c > 0x7E:
			b.WriteString("\\" + fmt.Sprintf("%03d", c))
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// String formats a record as one zone-file line.
func (rr RR) String() string {
	return rr.Name + "\t" + strconv.FormatUint(uint64(rr.TTL), 10) + "\tIN\t" + rr.Type.String() + "\t" + rr.Data.String()
}
