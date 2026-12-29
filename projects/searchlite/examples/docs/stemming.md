# Stemming

A stemmer cuts words down to a common root so that related forms match each other. Connect, connected, connecting and connection all become connect.

The Porter stemmer, published by Martin Porter in 1980, removes suffixes in five steps using simple rules. It does not need a dictionary, so its stems are not always real words: happy becomes happi and relational becomes relat. That is fine for searching, because the query is stemmed the same way.

Stemming improves recall, finding more relevant documents, but can hurt precision when unrelated words share a stem, such as university and universe.
