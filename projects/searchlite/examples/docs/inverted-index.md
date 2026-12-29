# Inverted indexes

An inverted index maps each word to the documents that contain it. It is the data structure behind every search engine, from a book's index to a web search.

To build one, split each document into words, normalise them, and append the document id to each word's posting list. Storing positions as well allows phrase queries: "binary search" matches only when search comes right after binary.

Searching then means looking up a few posting lists and combining them, instead of reading every document. Ranking functions such as BM25 decide which matching documents come first.
