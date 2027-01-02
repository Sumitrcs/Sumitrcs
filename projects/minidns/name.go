package minidns

import (
	"errors"
	"strings"
)

// Domain names on the wire (RFC 1035 section 3.1) are a list of labels,
// each prefixed with its length, ending with a zero byte:
//
//	www.example.com.  ->  3 'w' 'w' 'w' 7 'e' 'x' 'a' 'm' 'p' 'l' 'e' 3 'c' 'o' 'm' 0
//
// A length byte whose top two bits are set (0xC0) is instead a pointer: the
// other 14 bits give the offset of the rest of the name earlier in the
// message. That is "name compression", and it's why DNS answers stay small.

const (
	maxLabel = 63
	maxName  = 255 // bytes on the wire, including length bytes and the final zero
)

var (
	errLabelTooLong = errors.New("label longer than 63 bytes")
	errNameTooLong  = errors.New("name longer than 255 bytes")
	errEmptyLabel   = errors.New("empty label")
	errPointerLoop  = errors.New("compression pointer loop")
	errBadPointer   = errors.New("compression pointer points forward")
	errBadLabelType = errors.New("unknown label type")
	errTruncated    = errors.New("message ends too early")
)

// CanonicalName returns name in lower case with exactly one trailing dot.
// DNS names compare without regard to ASCII case.
func CanonicalName(name string) string {
	name = strings.ToLower(name)
	if !strings.HasSuffix(name, ".") {
		name += "."
	}
	return name
}

// splitLabels splits a fully qualified name into its labels. The root
// name "." has no labels. A backslash escapes the next character, so a
// label may contain a literal dot ("a\.b.example.").
func splitLabels(name string) ([]string, error) {
	if name == "." || name == "" {
		return nil, nil
	}
	var labels []string
	var cur strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '\\' && i+1 < len(name):
			i++
			cur.WriteByte(name[i])
		case c == '.':
			if cur.Len() == 0 {
				return nil, errEmptyLabel
			}
			labels = append(labels, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 { // no trailing dot
		labels = append(labels, cur.String())
	}
	size := 1
	for _, l := range labels {
		if len(l) > maxLabel {
			return nil, errLabelTooLong
		}
		size += 1 + len(l)
	}
	if size > maxName {
		return nil, errNameTooLong
	}
	return labels, nil
}

// joinLabel escapes dots and backslashes inside a label for display.
func joinLabel(b *strings.Builder, label []byte) {
	for _, c := range label {
		if c == '.' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	b.WriteByte('.')
}

// builder writes a message and remembers where each name suffix starts, so
// later names can point back at it instead of repeating it.
type builder struct {
	buf      []byte
	compress bool
	offsets  map[string]int // canonical suffix -> offset in buf
}

func (b *builder) name(name string) error {
	labels, err := splitLabels(name)
	if err != nil {
		return err
	}
	for i := range labels {
		suffix := strings.ToLower(strings.Join(labels[i:], "."))
		if off, ok := b.offsets[suffix]; ok && b.compress {
			b.buf = append(b.buf, 0xC0|byte(off>>8), byte(off))
			return nil
		}
		if len(b.buf) < 0x4000 { // a pointer holds only 14 bits
			b.offsets[suffix] = len(b.buf)
		}
		b.buf = append(b.buf, byte(len(labels[i])))
		b.buf = append(b.buf, labels[i]...)
	}
	b.buf = append(b.buf, 0)
	return nil
}

// readName decodes the name starting at off in msg. It returns the name and
// the offset just after it (after the first pointer, if one was followed).
func readName(msg []byte, off int) (string, int, error) {
	var b strings.Builder
	end := -1 // where reading resumes once we've followed a pointer
	wire := 1 // bytes the name takes when written out, for the 255 limit
	jumps := 0
	for {
		if off >= len(msg) {
			return "", 0, errTruncated
		}
		c := int(msg[off])
		switch c & 0xC0 {
		case 0x00:
			if c == 0 {
				if end < 0 {
					end = off + 1
				}
				if b.Len() == 0 {
					return ".", end, nil
				}
				return b.String(), end, nil
			}
			if off+1+c > len(msg) {
				return "", 0, errTruncated
			}
			wire += 1 + c
			if wire > maxName {
				return "", 0, errNameTooLong
			}
			joinLabel(&b, msg[off+1:off+1+c])
			off += 1 + c
		case 0xC0:
			if off+1 >= len(msg) {
				return "", 0, errTruncated
			}
			ptr := (c&0x3F)<<8 | int(msg[off+1])
			// Pointers must go backwards. That alone rules out most loops;
			// the jump limit catches the rest.
			if ptr >= off {
				return "", 0, errBadPointer
			}
			if jumps++; jumps > 64 {
				return "", 0, errPointerLoop
			}
			if end < 0 {
				end = off + 2
			}
			off = ptr
		default: // 0x40 and 0x80 were extended label types, never used
			return "", 0, errBadLabelType
		}
	}
}
