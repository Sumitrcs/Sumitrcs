# Hash tables

A hash table stores key-value pairs and finds a value by its key in constant time on average. It runs the key through a hash function to pick a bucket, then looks only in that bucket.

Two keys can land in the same bucket. This is a collision. Chaining keeps a small list in each bucket; open addressing probes the next free slot instead. When the table gets too full, it doubles in size and every key is rehashed.

Python's dict and Go's map are hash tables. They are the reason looking up a word in a search index is fast.
