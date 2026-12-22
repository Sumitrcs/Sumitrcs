#!/bin/sh
# Runs each tests/*.scm through the interpreter (as piped input, so every
# value is printed) and compares the output with tests/*.out.
# usage: run_tests.sh BINARY [quick]   (quick skips the million-iteration tests)
bin=$1
dir=$(dirname "$0")
pass=0
fail=0
for scm in "$dir"/*.scm; do
    name=$(basename "$scm" .scm)
    if [ "$2" = quick ] && [ "$name" = tailcalls ]; then continue; fi
    actual=$("$bin" < "$scm" 2>&1)
    expected=$(cat "$dir/$name.out")
    if [ "$actual" = "$expected" ]; then
        pass=$((pass + 1))
    else
        fail=$((fail + 1))
        echo "FAIL: $name"
        printf '%s\n' "$actual" > /tmp/tinylisp-actual.txt
        printf '%s\n' "$expected" | diff - /tmp/tinylisp-actual.txt | head -20
    fi
done
# Running a file: output only from display, and errors stop the program.
out=$("$bin" "$dir/../examples/primes.scm" 2>&1)
case "$out" in
    "Primes below 50: (2 3 5 7 11 13 17 19 23 29 31 37 41 43 47)"*) pass=$((pass + 1)) ;;
    *) fail=$((fail + 1)); echo "FAIL: examples/primes.scm: $out" ;;
esac
out=$("$bin" -e '(car 5)' 2>&1); status=$?
if [ "$status" -ne 0 ] && [ "$out" = "error: car: expected a pair, got something else" ]; then pass=$((pass + 1)); else fail=$((fail + 1)); echo "FAIL: -e error: $status $out"; fi
echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
