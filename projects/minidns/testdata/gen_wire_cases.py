"""Writes wire_cases.txt: random DNS messages packed by dnspython, with the
records it reads back, so the Go tests can check minidns against it.

    uvx --with dnspython python testdata/gen_wire_cases.py > testdata/wire_cases.txt
"""
import random

import dns.flags
import dns.message
import dns.name
import dns.rdata
import dns.rdataclass
import dns.rdatatype
import dns.rrset

rng = random.Random(2027)
words = ["www", "mail", "api", "Example", "com", "net", "org", "cdn", "a", "b-2", "_tcp", "_sip", "x" * 63]


def name():
    labels = [rng.choice(words) for _ in range(rng.randint(1, 4))]
    while sum(len(l) + 1 for l in labels) + 1 > 255:
        labels.pop()
    return dns.name.from_text(".".join(labels))


def txt_string():
    return "".join(chr(rng.choice([rng.randint(32, 126), rng.randint(0, 255)])) for _ in range(rng.randint(0, 40)))


def rdata(t):
    if t == "A":
        return ".".join(str(rng.randint(0, 255)) for _ in range(4))
    if t == "AAAA":
        return rng.choice(["2001:db8::%x" % rng.randint(0, 0xFFFF), "::1", "fe80::1:2:3:4", "::ffff:192.0.2.1"])
    if t in ("NS", "CNAME", "PTR"):
        return name().to_text()
    if t == "MX":
        return "%d %s" % (rng.randint(0, 65535), name())
    if t == "SRV":
        return "%d %d %d %s" % (rng.randint(0, 65535), rng.randint(0, 65535), rng.randint(0, 65535), name())
    if t == "SOA":
        return "%s %s %d %d %d %d %d" % ((name(), name()) + tuple(rng.randint(0, 2**32 - 1) for _ in range(5)))
    if t == "TXT":
        parts = []
        for _ in range(rng.randint(1, 3)):
            s = txt_string()
            parts.append('"' + "".join(c if 32 <= ord(c) < 127 and c not in '"\\' else "\\%03d" % ord(c) for c in s) + '"')
        return " ".join(parts)
    if t == "TYPE65280":
        data = bytes(rng.randint(0, 255) for _ in range(rng.randint(0, 12)))
        return "\\# %d %s" % (len(data), data.hex())
    raise ValueError(t)


types = ["A", "AAAA", "NS", "CNAME", "PTR", "MX", "SRV", "SOA", "TXT", "TYPE65280"]
print("# id flags|hex|records as: section name ttl type data, separated by tabs")
for i in range(400):
    m = dns.message.Message(id=rng.randint(0, 65535))
    m.flags = rng.randint(0, 0xFFFF) & 0x87F0 | rng.randint(0, 5)  # QR, AA, TC, RD, RA, Z, AD, CD and an rcode
    m.flags &= ~0x7800  # standard query opcode
    qname = name()
    m.question.append(dns.rrset.RRset(qname, dns.rdataclass.IN, dns.rdatatype.from_text(rng.choice(types[:-1]))))
    expect = []
    for section_name, section in (("an", m.answer), ("au", m.authority), ("ad", m.additional)):
        for _ in range(rng.randint(0, 4)):
            t = rng.choice(types)
            owner = qname if rng.random() < 0.4 else name()
            ttl = rng.randint(0, 2**31 - 1)
            rd = dns.rdata.from_text(dns.rdataclass.IN, dns.rdatatype.from_text(t), rdata(t))
            rrset = dns.rrset.RRset(owner, dns.rdataclass.IN, rd.rdtype)
            rrset.add(rd, ttl)
            section.append(rrset)
            expect.append("%s %s %d %s %s" % (section_name, owner, ttl, dns.rdatatype.to_text(rd.rdtype), rd.to_text()))
    wire = m.to_wire()
    print("%d %d|%s|%s" % (m.id, m.flags, wire.hex(), "\t".join(expect)))
