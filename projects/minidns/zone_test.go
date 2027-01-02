package minidns

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
)

func loadExample(t testing.TB) *Zone {
	f, err := os.Open("testdata/example.zone")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := ParseZone(f, "")
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// The example zone must read exactly as dnspython reads it.
func TestZoneMatchesDNSPython(t *testing.T) {
	z := loadExample(t)
	var got []string
	for _, rr := range z.Records {
		got = append(got, fmt.Sprintf("%s %d %s %s", rr.Name, rr.TTL, rr.Type, rr.Data))
	}
	f, _ := os.Open("testdata/example.zone.txt")
	defer f.Close()
	var want []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if !strings.HasPrefix(sc.Text(), "#") {
			want = append(want, sc.Text())
		}
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("zone differs from dnspython's reading:\n got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if z.Origin != "example.com." || len(z.Records) != 22 {
		t.Errorf("origin %s, %d records", z.Origin, len(z.Records))
	}
}

func parse(t *testing.T, text string) (*Zone, error) {
	t.Helper()
	return ParseZone(strings.NewReader(text), "example.com")
}

const base = "@ SOA ns hostmaster 1 2 3 4 5\n@ NS ns\nns A 192.0.2.1\n"

func TestZoneSyntax(t *testing.T) {
	z, err := parse(t, base+`
$TTL 1d
plain           A     192.0.2.2            ; a comment
Upper.Case  2h  IN    A     192.0.2.3      ; names are stored in lower case
reversed    IN  90    A     192.0.2.4      ; class before TTL is allowed too
abs.example.com.      A     192.0.2.5
                      AAAA  2001:db8::5    ; no owner: same as the line above
txt   TXT ( "split over"
            "two lines" )                  ; parentheses join lines
esc   TXT "semi;colon" "quote\"d" "\065\066C" back\\slash
mx    MX  0 .
$ORIGIN sub.example.com.
deeper      A     192.0.2.6
@           TXT   "the origin is now sub"
`)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"plain.example.com. A":      "86400 192.0.2.2",
		"upper.case.example.com. A": "7200 192.0.2.3",
		"reversed.example.com. A":   "90 192.0.2.4",
		"abs.example.com. A":        "86400 192.0.2.5",
		"abs.example.com. AAAA":     "86400 2001:db8::5",
		"txt.example.com. TXT":      `86400 "split over" "two lines"`,
		"esc.example.com. TXT":      `86400 "semi;colon" "quote\"d" "ABC" "back\\slash"`,
		"mx.example.com. MX":        "86400 0 .",
		"deeper.sub.example.com. A": "86400 192.0.2.6",
		"sub.example.com. TXT":      `86400 "the origin is now sub"`,
		"example.com. SOA":          "3600 ns.example.com. hostmaster.example.com. 1 2 3 4 5",
	}
	got := map[string]string{}
	for _, rr := range z.Records {
		got[rr.Name+" "+rr.Type.String()] = fmt.Sprintf("%d %s", rr.TTL, rr.Data)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestTTLs(t *testing.T) {
	for s, want := range map[string]uint32{"0": 0, "3600": 3600, "1h": 3600, "1H30m": 5400, "2d": 172800, "1w2d3h4m5s": 788645, "2147483647": 1<<31 - 1} {
		if got, err := parseTTL(s); err != nil || got != want {
			t.Errorf("parseTTL(%q) = %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{"", "h", "1x", "2147483648", "99999999999", "1h-5m", "-1"} {
		if _, err := parseTTL(s); err == nil {
			t.Errorf("parseTTL(%q) accepted", s)
		}
	}
}

func TestZoneErrors(t *testing.T) {
	cases := map[string]string{
		"@ NS ns\nns A 192.0.2.1\n":                       "exactly one SOA",
		base + "@ SOA a b 1 2 3 4 5\n":                    "exactly one SOA",
		"@ SOA ns hostmaster 1 2 3 4 5\n":                 "at least one NS",
		base + "www CNAME x\nwww A 192.0.2.9\n":           "a CNAME must be alone",
		base + "other.org. A 192.0.2.9\n":                 "outside the zone",
		base + "x A 300.1.1.1\n":                          "bad address",
		base + "x A 2001:db8::1\n":                        "not an IPv4 address",
		base + "x AAAA 192.0.2.1\n":                       "not an IPv6 address",
		base + "x MX mail\n":                              "needs 2 fields",
		base + "x MX 70000 mail\n":                        "bad number",
		base + "x WKS 1\n":                                "unknown record type",
		base + "x ANY 1\n":                                "unknown record type",
		base + "x CH A 192.0.2.1\n":                       "class CH is not supported",
		base + "x TXT \"open\n":                           "unterminated quoted string",
		base + "x TXT ( \"a\"\n":                          "never closed",
		base + "x TXT \"a\" )\n":                          "')' without '('",
		base + "$TTL\n":                                   "$TTL needs one value",
		base + "$ORIGIN relative\n":                       "absolute name",
		base + "$INCLUDE other.zone\n":                    "not supported",
		base + strings.Repeat("a", 64) + " A 192.0.2.1\n": "longer than 63",
		base + "x TXT \"\\999\"\n":                        "bad escape",
		base + "x\n":                                      "missing record type",
		base + "x TXT\n":                                  "needs at least one string",
		base + "x SOA a b 1 2 3 4\n":                      "needs 7 fields",
	}
	for text, want := range cases {
		_, err := parse(t, text)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q:\n got error %v\nwant one containing %q", strings.TrimPrefix(text, base), err, want)
		}
	}
	// Errors name the line where the entry starts.
	_, err := parse(t, base+"\n\nbad A nope\n")
	if err == nil || !strings.HasPrefix(err.Error(), "line 6:") {
		t.Errorf("line number: %v", err)
	}
	// Without an origin, relative names can't be resolved.
	if _, err := ParseZone(strings.NewReader("www A 192.0.2.1\n"), ""); err == nil {
		t.Error("relative name without origin accepted")
	}
	// The first record needs an owner.
	if _, err := parse(t, "   A 192.0.2.1\n"); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Errorf("no owner: %v", err)
	}
}

func TestRRsetTTLs(t *testing.T) {
	z, err := parse(t, base+"www 60 A 192.0.2.1\nwww 999 A 192.0.2.2\nwww 30 AAAA ::1\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, rr := range z.Records {
		if rr.Name == "www.example.com." {
			want := uint32(60)
			if rr.Type == TypeAAAA {
				want = 30
			}
			if rr.TTL != want {
				t.Errorf("%v: TTL %d, want %d", rr, rr.TTL, want)
			}
		}
	}
}
