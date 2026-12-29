# Caching

A cache keeps the results of expensive work so the next request can reuse them. Memory is fast and small, disks are slow and large, and caches sit between them.

When a cache is full, something must be evicted. Least recently used (LRU) eviction throws out the entry that has gone longest without use, and can be built from a hash table plus a doubly linked list so every operation takes constant time.

The hard part is invalidation: knowing when a cached result is stale. Search engines cache popular queries, and clear those entries when the index changes.
