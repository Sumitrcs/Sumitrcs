// Command minidns is a small authoritative DNS server and a dig-like client.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/Sumitrcs/minidns"
)

const usage = `usage:
  minidns serve [-addr 127.0.0.1:5353] [-quiet] zone-file...
  minidns query [-server 127.0.0.1:5353] [-tcp] [-dump] name [type]
  minidns check [-origin name] zone-file
  minidns decode hex-string        (or - to read hex from stdin)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "query":
		err = query(os.Args[2:])
	case "check":
		err = check(os.Args[2:])
	case "decode":
		err = decode(os.Args[2:])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "minidns:", err)
		os.Exit(1)
	}
}

func loadZone(path, origin string) (*minidns.Zone, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := minidns.ParseZone(f, origin)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return z, nil
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:5353", "address to listen on (UDP and TCP)")
	quiet := fs.Bool("quiet", false, "don't log each query")
	fs.Parse(args)
	if fs.NArg() == 0 {
		return fmt.Errorf("serve needs at least one zone file")
	}
	s := &minidns.Server{}
	if !*quiet {
		s.Logger = log.New(os.Stderr, "", log.Ltime)
	}
	for _, path := range fs.Args() {
		z, err := loadZone(path, "")
		if err != nil {
			return err
		}
		s.Zones = append(s.Zones, z)
		fmt.Fprintf(os.Stderr, "loaded %s: %d records\n", z.Origin, len(z.Records))
	}
	at, err := s.Listen(*addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "listening on %s (udp and tcp)\n", at)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	return s.Close()
}

func query(args []string) error {
	fs := flag.NewFlagSet("query", flag.ExitOnError)
	server := fs.String("server", "127.0.0.1:5353", "server to ask")
	tcp := fs.Bool("tcp", false, "use TCP instead of UDP")
	dump := fs.Bool("dump", false, "also show the query bytes, explained")
	timeout := fs.Duration("timeout", 3*time.Second, "give up after this long")
	fs.Parse(args)
	if fs.NArg() < 1 || fs.NArg() > 2 {
		return fmt.Errorf("query needs a name and optionally a type")
	}
	qtype := minidns.TypeA
	if fs.NArg() == 2 {
		t, ok := minidns.ParseType(fs.Arg(1))
		if !ok {
			return fmt.Errorf("unknown type %q", fs.Arg(1))
		}
		qtype = t
	}
	// A random ID makes it hard for someone else to forge the reply.
	var id [2]byte
	rand.Read(id[:])
	q := &minidns.Message{
		Header:    minidns.Header{ID: binary.BigEndian.Uint16(id[:]), RecursionDesired: true},
		Questions: []minidns.Question{{Name: minidns.CanonicalName(fs.Arg(0)), Type: qtype, Class: minidns.ClassINET}},
	}
	if *dump {
		raw, err := q.Pack()
		if err != nil {
			return err
		}
		fmt.Printf(";; query, %d bytes:\n%s\n", len(raw), minidns.Dump(raw))
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	start := time.Now()
	resp, err := minidns.Exchange(ctx, *server, q, *tcp)
	if err != nil {
		return err
	}
	took := time.Since(start)
	raw, _ := resp.Pack()
	if *dump {
		fmt.Printf(";; response, %d bytes:\n%s\n", len(raw), minidns.Dump(raw))
	}
	fmt.Print(resp)
	proto := "UDP"
	if *tcp || len(raw) > minidns.MaxUDP {
		proto = "TCP"
	}
	fmt.Printf("\n;; SERVER: %s (%s)\n;; Query time: %d ms\n;; MSG SIZE: %d\n", *server, proto, took.Milliseconds(), len(raw))
	return nil
}

func check(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	origin := fs.String("origin", "", "origin, if the file has no $ORIGIN")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("check needs one zone file")
	}
	z, err := loadZone(fs.Arg(0), *origin)
	if err != nil {
		return err
	}
	for _, rr := range z.Records {
		fmt.Println(rr)
	}
	fmt.Fprintf(os.Stderr, "%s: %d records, OK\n", z.Origin, len(z.Records))
	return nil
}

func decode(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("decode needs one hex string, or -")
	}
	text := args[0]
	if text == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return err
		}
		text = string(b)
	}
	text = strings.Join(strings.Fields(text), "")
	raw, err := hex.DecodeString(text)
	if err != nil {
		return fmt.Errorf("not hex: %w", err)
	}
	m, err := minidns.Unpack(raw)
	fmt.Print(minidns.Dump(raw))
	if err != nil {
		return err
	}
	fmt.Print("\n", m)
	return nil
}
