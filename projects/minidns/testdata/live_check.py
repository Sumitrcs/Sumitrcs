"""Asks a running minidns server about every name in example.zone, over UDP
and TCP, using dnspython as the client, and checks the answers.

    go run ./cmd/minidns serve -quiet -addr 127.0.0.1:5399 testdata/example.zone &
    uvx --with dnspython python testdata/live_check.py 127.0.0.1 5399
"""
import sys

import dns.message
import dns.query
import dns.rcode
import dns.rdatatype
import dns.zone

host, port = sys.argv[1], int(sys.argv[2])
zone = dns.zone.from_file("testdata/example.zone", relativize=False)
types = ["A", "AAAA", "NS", "MX", "TXT", "SOA", "SRV", "CNAME", "PTR"]
delegated = dns.name.from_text("dev.example.com.")
checked = 0
for name, node in zone.nodes.items():
    for t in types:
        rdtype = dns.rdatatype.from_text(t)
        want = node.get_rdataset(dns.rdataclass.IN, rdtype)
        cname = node.get_rdataset(dns.rdataclass.IN, dns.rdatatype.CNAME)
        for proto in (dns.query.udp, dns.query.tcp):
            q = dns.message.make_query(name, rdtype)
            r = proto(q, host, port=port, timeout=3)
            checked += 1
            assert r.id == q.id and r.rcode() == dns.rcode.NOERROR, (name, t, r)
            if name.is_subdomain(delegated):
                assert not r.answer and r.authority, (name, t, "expected a referral")
                continue
            if want is not None:
                got = r.find_rrset(r.answer, name, dns.rdataclass.IN, rdtype)
                assert set(got) == set(want) and got.ttl == want.ttl, (name, t, got, want)
            elif cname is not None:
                assert r.answer[0].rdtype == dns.rdatatype.CNAME, (name, t, r)
            else:
                assert not r.answer and r.authority[0].rdtype == dns.rdatatype.SOA, (name, t, r)
# And a name that doesn't exist.
r = dns.query.udp(dns.message.make_query("nope.example.com.", "A"), host, port=port, timeout=3)
assert r.rcode() == dns.rcode.NXDOMAIN and r.authority[0].ttl == 300
print("live check: %d queries over UDP and TCP answered correctly" % (checked + 1))
