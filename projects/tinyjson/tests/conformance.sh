#!/bin/sh
# Every y_ file must be accepted and every n_ file rejected. i_ files are
# "implementation defined": either answer is allowed, but no crash.
# usage: conformance.sh BINARY DIR
bin=$1
dir=$2
[ -d "$dir" ] || { echo "usage: conformance.sh BINARY test_parsing-dir"; exit 2; }
pass=0 fail=0 i_ok=0 i_no=0
for f in "$dir"/*.json; do
    name=$(basename "$f")
    "$bin" --check "$f" >/dev/null 2>&1
    code=$?
    if [ $code -gt 1 ]; then
        echo "CRASH ($code): $name"; fail=$((fail + 1)); continue
    fi
    case $name in
        y_*) if [ $code -eq 0 ]; then pass=$((pass + 1)); else echo "should accept: $name"; fail=$((fail + 1)); fi ;;
        n_*) if [ $code -eq 1 ]; then pass=$((pass + 1)); else echo "should reject: $name"; fail=$((fail + 1)); fi ;;
        i_*) if [ $code -eq 0 ]; then i_ok=$((i_ok + 1)); else i_no=$((i_no + 1)); fi ;;
    esac
done
echo "y_/n_: $pass correct, $fail wrong; i_ (either is fine): $i_ok accepted, $i_no rejected"
[ $fail -eq 0 ]
