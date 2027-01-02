# minidns

[![CI](https://github.com/Sumitrcs/minidns/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/minidns/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**DNS from scratch in Go.** minidns includes:

- a packet encoder and decoder that writes and reads every byte by hand (RFC 1035), with name compression;
- a zone-file parser;
- an authoritative DNS server over UDP and TCP;
- a `dig`-like client that can explain every byte of a DNS message.

It uses only the standard library and is checked against [dnspython](https://www.dnspython.org/), a widely used DNS library.

```text
$ minidns serve testdata/example.zone
loaded example.com.: 22 records
listening on 127.0.0.1:5353 (udp and tcp)
```

```text
$ minidns query docs.example.com
;; ->>HEADER<<- opcode: QUERY, status: NOERROR, id: 42961
;; flags: qr aa rd; QUERY: 1, ANSWER: 4, AUTHORITY: 0, ADDITIONAL: 0

;; QUESTION SECTION:
;docs.example.com.		IN	A

;; ANSWER SECTION:
docs.example.com.	3600	IN	CNAME	blog.example.com.
blog.example.com.	3600	IN	CNAME	www.example.com.
www.example.com.	300	IN	A	192.0.2.10
www.example.com.	300	IN	A	192.0.2.11

;; SERVER: 127.0.0.1:5353 (UDP)
;; Query time: 0 ms
;; MSG SIZE: 103
```

`-dump` shows what those 103 bytes actually are:

```text
$ minidns query -dump docs.example.com
;; response, 103 bytes:
   0  a7 d1                                ID 42961
   2  85 00                                flags: response, authoritative, recursion desired, NOERROR
   4  00 01                                1 question
   6  00 04                                4 answers
   8  00 00                                0 authority records
  10  00 00                                0 additional records
  12  04 64 6f 63 73 07 65 78 61 6d 70...  name docs.example.com.
  30  00 01 00 01                          type A, class IN
  34  c0 0c                                name docs.example.com.  (ends with a pointer to offset 12)
  36  00 05 00 01 00 00 0e 10              type CNAME, class IN, TTL 3600
  44  00 07                                data length 7
  46  04 62 6c 6f 67 c0 11                 blog.example.com.
  53  c0 2e                                name blog.example.com.  (ends with a pointer to offset 46)
  ...
  83  c0 00 02 0a                          192.0.2.10
```

## Install and use

```bash
go install github.com/Sumitrcs/minidns/cmd/minidns@latest   # or: go build ./cmd/minidns

minidns serve [-addr 127.0.0.1:5353] zone-file...         # authoritative server
minidns query [-server 127.0.0.1:5353] [-tcp] [-dump] name [type]
minidns check zone-file                                   # parse and print a zone
minidns decode 'abcd 0100 0001 0000 0000 0000 ...'        # explain a packet from hex
```

Port 53 needs root, so the default is 5353. Other DNS clients can query it too, for example `dig @127.0.0.1 -p 5353 www.example.com`. The tests use dnspython as the outside client.

As a library, `minidns.Unpack` / `(*Message).Pack` handle the wire format, `ParseZone` reads zone files, `Answer(zones, query)` is the server's logic with no networking, and `Exchange` sends a query.

## How it works

```text
name.go      domain names on the wire, compression pointers
message.go   header, questions, records: Pack and Unpack
rdata.go     the data of each record type: A, AAAA, NS, CNAME, PTR, MX, TXT, SRV, SOA
zone.go      the zone-file parser
server.go    answering queries; the UDP/TCP server and the client
format.go    dig-style text and the byte-by-byte dump
```

### 1. What DNS does

When you type `www.example.com`, your computer asks a **resolver** (usually your router or ISP) for its address. The resolver asks **authoritative servers**: first the root, then `com.`, then the servers for `example.com`. Each one either answers or refers it further down.

minidns is one of those authoritative servers. It answers for the zones it holds and refuses everything else.

### 2. A DNS message

Every query and answer has the same shape: a 12-byte header, then four lists.

```text
+-----------+  ID (the answer copies it, so you can match them up), flags, four counts
|  header   |  flags: QR (is it a response?), AA (authoritative), TC (truncated),
+-----------+         RD/RA (recursion), and RCODE: NOERROR, NXDOMAIN, REFUSED...
| question  |  what's being asked: name, type (A, MX...), class (IN)
| answer    |  the records that answer it
| authority |  who is responsible: NS records, or the zone's SOA for "no"
| additional|  helpful extras, like the IP addresses of the hosts named above
+-----------+
```

All numbers are big-endian ("network byte order"). Each record is its name, its type, class, TTL (seconds it may be cached), the data length, and then the data.

### 3. Names and compression

A name is written as length-prefixed labels, ending with a zero:

```text
docs.example.com.  ->  04 'd' 'o' 'c' 's'  07 'e' 'x' 'a' 'm' 'p' 'l' 'e'  03 'c' 'o' 'm'  00
```

The same names repeat all through an answer. So when the top two bits of a length byte are set (`0xC0`), the byte is instead a **pointer**: the other 14 bits give the offset where the rest of the name can be found. In the dump above:

- `c0 0c` at offset 34 means "the name at offset 12": the question's `docs.example.com.`, in 2 bytes instead of 18;
- `04 62 6c 6f 67 c0 11` means "`blog`, then whatever is at offset 17". Offset 17 is the `example.com.` inside the question.

Compression matches names without regard to case (`WWW.Example.COM` is the same name as `www.example.com`). So a compressed name comes back spelled the way it was first written in the message.

A decoder has to be careful with pointers, because a bad or malicious packet can use them to loop forever. minidns:

- only allows pointers that go backwards;
- caps the number of jumps;
- enforces the 63-byte label limit and the 255-byte name limit;
- rejects a message with bytes left over.

A fuzz test throws millions of random packets at it.

### 4. Zone files

A zone is written in the standard format that BIND and most DNS software use:

```text
$ORIGIN example.com.
$TTL 1h
@       IN  SOA  ns1 hostmaster ( 2027010201 2h 15m 2w 5m )
        IN  NS   ns1
        IN  MX   10 mail
www 300 IN  A    192.0.2.10
blog        CNAME www
```

The rules a beginner trips over:

- `@` means the origin.
- A name without a trailing dot is **relative**: `www` means `www.example.com.`. The classic bug is writing `mail.example.com` without the dot, which becomes `mail.example.com.example.com.`.
- A line that starts with a space has no owner name of its own, so it reuses the one above.
- Parentheses join lines, `;` starts a comment, TXT strings go in quotes, and TTLs can be written as `1h`, `2d` or `1w`.

The parser also checks the rules every zone must follow:

- exactly one SOA;
- at least one NS;
- nothing outside the origin;
- a CNAME alone at its name.

### 5. Answering a query

`Answer` is the server's logic. It has no networking, so it's easy to test. In order:

1. **Delegation.** If a name on the way down has NS records (`dev.example.com` in the example), that part of the tree belongs to another server. minidns sends a **referral**: the NS records, plus their addresses ("glue") if it has them. The AA flag is not set, because minidns isn't the authority for that part.
2. **No such name.** The answer is `NXDOMAIN`, with the zone's SOA in the authority section. Resolvers cache a "no" for the SOA's MINIMUM field (RFC 2308), so a typo doesn't hammer the server.
3. **Empty non-terminals.** `a.deep.tree.example.com` exists, so `deep.tree.example.com` exists too, even with no records. The answer is "no data" (`NOERROR` with 0 answers), not `NXDOMAIN`. This is easy to get wrong.
4. **CNAME.** This name is an alias. minidns adds the CNAME record, then repeats the whole process for the target while it stays inside the zone, with a limit in case of a loop.
5. **The records themselves.** minidns adds them, plus the addresses of any hosts named by NS, MX or SRV records.

```text
$ minidns query www.dev.example.com          $ minidns query deep.tree.example.com
;; flags: qr rd; ... AUTHORITY: 1            ;; ->>HEADER<<- ... status: NOERROR
;; AUTHORITY SECTION:                        ;; flags: qr aa rd; QUERY: 1, ANSWER: 0, AUTHORITY: 1
dev.example.com.   3600 IN NS ns.dev...      ;; AUTHORITY SECTION:
;; ADDITIONAL SECTION:                       example.com.  300 IN SOA ns1.example.com. ...
ns.dev.example.com. 3600 IN A 192.0.2.200
```

### 6. UDP, TCP and truncation

Queries normally go over **UDP**, one packet each way. Without extensions, a UDP answer may be at most 512 bytes. When it doesn't fit, the server sends just the header and question with the **TC** (truncated) flag set, and the client asks again over **TCP**. Over TCP, each message is preceded by its length in two bytes. `Exchange` does that fallback automatically.

The client also checks that a reply has the ID it chose at random, and repeats the question it asked. Anything else is ignored: forged replies are how **DNS cache poisoning** works.

## How it's tested

24 tests (`go test -race ./...`), plus `go vet` and `gofmt` in CI:

- **Against dnspython, packets:**
  - 400 random messages packed by dnspython, covering every record type, random TXT bytes including unprintable ones, and names that repeat so compression kicks in. minidns reads the same headers and all 2,379 records.
  - Packing them again gives **byte-for-byte the same message** for the 225 messages without SRV records. The other 175 differ only because dnspython compresses SRV targets, which RFC 2782 forbids; those are compared by content.
- **Against dnspython, zone files:** the example zone must read exactly as dnspython reads it.
- **Live, with dnspython as the client:** `testdata/live_check.py` sent 235 queries over UDP and TCP to a running server (every name × every type), and every answer was correct.
- **Fuzzing:** `FuzzUnpack` has run 15 million random inputs. Anything `Unpack` accepts must pack and unpack again to the same message, and packing twice must give the same bytes. It found no bug in the code. It did catch the test's own first version assuming names keep their case (they don't, see above), and that input is kept as a regression case.
- **Server logic:** 23 cases covering CNAME chains, outside CNAMEs, no-data versus NXDOMAIN, empty non-terminals, glue, referrals (and nested ones), refusals, CNAME loops, dangling CNAMEs and picking the longest zone.
- **Network:**
  - UDP and TCP, including several queries on one TCP connection;
  - truncation and the fallback to TCP;
  - a FORMERR reply to a broken query;
  - ignoring forged replies (wrong ID, wrong question);
  - timeouts;
  - 100 concurrent queries.
- **CLI:** `serve`, `query`, `check` and `decode`, run for real against a live server.
- **Mutation-checked:** 22 deliberate bugs were put in one at a time, and the tests caught every one. Among them:
  - no compression, or case-sensitive compression;
  - pointer and length limits;
  - compressed SRV targets;
  - no truncation;
  - the client skipping its ID check;
  - the wrong delegation cut;
  - missing empty non-terminals;
  - negative TTLs not capped;
  - RRset TTLs not unified;
  - TTL units ignored.

To regenerate the fixtures: `uvx --with dnspython python testdata/gen_wire_cases.py > testdata/wire_cases.txt` (and `gen_zone_dump.py`).

## What you'll learn

- How DNS works: resolvers, authoritative servers, zones, delegation and glue
- Reading and writing a binary protocol by hand: big-endian numbers, length fields, offsets
- Name compression, and how to decode untrusted input safely (no loops, no overreads)
- The zone-file format, and the details that trip people up (relative names, `@`, TTL units)
- The difference between NXDOMAIN and "no data", and why negative answers are cached
- UDP versus TCP, truncation, and why random IDs protect against cache poisoning
- Testing against an independent implementation, with fuzzing and with mutation testing

## Try it yourself

1. **Wildcards.** Support `*.example.com` records (RFC 4592): a wildcard only matches names that don't exist, and the answer's owner name is the one that was asked for.
2. **EDNS(0).** Read the OPT record (RFC 6891) so that clients can accept UDP answers larger than 512 bytes, and send it back.
3. **A recursive resolver.** Start from a root server's address, follow referrals down to the answer, and cache each record until its TTL runs out.
4. **Zone transfers.** Add AXFR over TCP: send the SOA, then every record, then the SOA again.
5. **Reverse DNS.** Generate the PTR records for `in-addr.arpa` automatically from the A records in a zone.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs)).
