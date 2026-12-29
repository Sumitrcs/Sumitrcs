# Unicode and text

Unicode gives every character a number, called a code point. UTF-8 stores those numbers in one to four bytes, and plain English text stays exactly as it was in ASCII.

Not every character is a letter on its own. In Hindi, the word हिंदी contains vowel signs that combine with the consonants before them. A tokenizer that splits on anything that is not a letter would break the word apart, so it must keep combining marks.

Lowercasing is also language dependent, which is why search engines normalise text carefully before indexing it.
