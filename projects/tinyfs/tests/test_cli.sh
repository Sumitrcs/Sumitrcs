#!/bin/sh
# End-to-end tests of the tinyfs command-line tool.
# Usage: sh tests/test_cli.sh path/to/tinyfs
set -u
BIN=$1
DIR=$(mktemp -d)
trap 'rm -rf "$DIR"' EXIT
IMG=$DIR/disk.img
pass=0 fail=0

check() { # name, expected, actual
    if [ "$2" = "$3" ]; then pass=$((pass + 1)); else
        fail=$((fail + 1)); printf 'FAIL %s\n  expected: %s\n  actual:   %s\n' "$1" "$2" "$3"; fi
}
code() { "$@" >/dev/null 2>&1; echo $?; }

check "mkfs" "$IMG: 1024 blocks of 1024 bytes, 256 inodes, data starts at block 20" "$("$BIN" "$IMG" mkfs 1024)"
check "mkdir" 0 "$(code "$BIN" "$IMG" mkdir /docs)"
check "write" 0 "$(code "$BIN" "$IMG" write /docs/a.txt 'hello there')"
check "cat" "hello there" "$("$BIN" "$IMG" cat /docs/a.txt)"
check "write replaces" "hi" "$("$BIN" "$IMG" write /docs/a.txt hi && "$BIN" "$IMG" cat /docs/a.txt)"

# put and cat round-trip a binary file that needs the indirect block.
head -c 50000 /dev/urandom > "$DIR/rand.bin"
"$BIN" "$IMG" put "$DIR/rand.bin" /rand.bin
"$BIN" "$IMG" cat /rand.bin > "$DIR/back.bin"
check "binary round trip" 0 "$(code cmp "$DIR/rand.bin" "$DIR/back.bin")"
check "blocks" "50 blocks:" "$("$BIN" "$IMG" blocks /rand.bin | cut -d' ' -f1,2)"
check "put from stdin" "piped" "$(printf piped | "$BIN" "$IMG" put - /p && "$BIN" "$IMG" cat /p)"

check "ln" 0 "$(code "$BIN" "$IMG" ln /docs/a.txt /alias)"
check "stat links" "inode 3  file  links 2  size 2" "$("$BIN" "$IMG" stat /alias | cut -c1-30)"
check "tree" "/
  docs/
    a.txt  (2 bytes, inode 3)
  rand.bin  (50000 bytes, inode 4)
  p  (5 bytes, inode 5)
  alias  (2 bytes, inode 3)" "$("$BIN" "$IMG" tree)"
check "ls" "d     2   2         96  docs/" "$("$BIN" "$IMG" ls / | grep docs)"
check "truncate" "he" "$("$BIN" "$IMG" write /t hello && "$BIN" "$IMG" truncate /t 2 && "$BIN" "$IMG" cat /t)"
check "fsck clean" "$IMG: clean" "$("$BIN" "$IMG" fsck)"

# Errors: a message on stderr and exit status 1.
check "missing file" "tinyfs: /nope: No such file or directory" "$("$BIN" "$IMG" cat /nope 2>&1)"
check "missing exit" 1 "$(code "$BIN" "$IMG" cat /nope)"
check "rmdir non-empty" "tinyfs: /docs: Directory not empty" "$("$BIN" "$IMG" rmdir /docs 2>&1)"
check "mkdir exists" "tinyfs: /docs: File exists" "$("$BIN" "$IMG" mkdir /docs 2>&1)"
check "rm a directory" "tinyfs: /docs: Is a directory" "$("$BIN" "$IMG" rm /docs 2>&1)"
check "not an image" "tinyfs: $DIR/rand.bin: not a tinyfs image" "$("$BIN" "$DIR/rand.bin" ls 2>&1)"
check "usage" 2 "$(code "$BIN" "$IMG" frobnicate)"
check "no args" 2 "$(code "$BIN")"

# Removing everything gives all the space back.
before=$("$BIN" "$IMG" df)
"$BIN" "$IMG" mkdir /tmp && "$BIN" "$IMG" put "$DIR/rand.bin" /tmp/r && "$BIN" "$IMG" rm /tmp/r && "$BIN" "$IMG" rmdir /tmp
check "space returned" "$before" "$("$BIN" "$IMG" df)"

# A full disk: the copy fails but the file system stays consistent.
"$BIN" "$IMG" mkfs 64 16 >/dev/null
head -c 200000 /dev/zero > "$DIR/zero.bin"
check "disk full" "tinyfs: /big: No space left on device" "$("$BIN" "$IMG" put "$DIR/zero.bin" /big 2>&1)"
check "fsck after full" "$IMG: clean" "$("$BIN" "$IMG" fsck)"

# fsck notices damage: after removing the file, mark an unused block as used in the block bitmap
# (the bitmap starts at block 2 of this small image; byte 7 covers blocks 56-63).
"$BIN" "$IMG" rm /big
printf '\377' | dd of="$IMG" bs=1 seek=$((2 * 1024 + 7)) conv=notrunc 2>/dev/null
out=$("$BIN" "$IMG" fsck)
check "fsck finds leak" 1 "$(code "$BIN" "$IMG" fsck)"
check "fsck message" "block 56 is marked used but nothing uses it (leaked)" "$(echo "$out" | head -1)"

echo "cli: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
