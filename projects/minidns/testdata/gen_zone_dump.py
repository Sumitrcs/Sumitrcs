"""Writes example.zone.txt: every record of example.zone as dnspython reads
it, one per line, for the Go tests to compare against.

    uvx --with dnspython python testdata/gen_zone_dump.py > testdata/example.zone.txt
"""
import dns.zone

zone = dns.zone.from_file("testdata/example.zone", relativize=False, check_origin=True)
print("# example.zone as read by dnspython: name ttl type data")
for name, node in zone.nodes.items():
    for rdataset in node.rdatasets:
        for rd in rdataset:
            print("%s %d %s %s" % (name, rdataset.ttl, rdataset.rdtype.name, rd.to_text()))
