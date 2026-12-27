#!/bin/sh
# Tests the tinyjson command. usage: test_cli.sh BINARY
bin=$1
dir=$(dirname "$0")/../examples
pass=0 fail=0
check() { # name, expected, actual
    if [ "$2" = "$3" ]; then pass=$((pass + 1)); else fail=$((fail + 1)); printf 'FAIL: %s\n--- expected\n%s\n--- got\n%s\n' "$1" "$2" "$3"; fi
}
check "compact" '{"a":[1,2],"b":"x"}' "$(printf '{ "a" : [1, 2], "b": "x" }' | "$bin" -c)"
check "pretty" '{
  "a": [
    1
  ]
}' "$(echo '{"a":[1]}' | "$bin")"
check "indent 4" '[
    true
]' "$(echo '[true]' | "$bin" -i 4)"
check "query" '"Basmati rice 5kg"' "$("$bin" -q '.orders[0].items[0].name' "$dir/orders.json")"
check "raw query" 'deliver after 6 pm' "$("$bin" -r -q .orders[1].note "$dir/orders.json")"
check "query object" '{"name":"Sunflower oil 1L","qty":3,"price":155}' "$("$bin" -c -q .orders[1].items[0] "$dir/orders.json")"
check "check ok" '0' "$("$bin" --check "$dir/orders.json"; echo $?)"
out=$("$bin" "$dir/broken.json" 2>&1); code=$?
check "error message" "1|$(printf '%s\n%s\n%s' "$dir/broken.json:5:3: expected ',' or '}' in object, found '\"'" '    "license": "MIT"' '    ^')" "$code|$out"
out=$("$bin" -q .nope "$dir/orders.json" 2>&1); code=$?
check "missing query" "1|tinyjson: $dir/orders.json: nothing at .nope" "$code|$out"
out=$("$bin" --check "$dir/orders.json" "$dir/broken.json" 2>/dev/null); code=$?
check "check several" "1|$dir/orders.json: ok" "$code|$out"
out=$(printf '' | "$bin" 2>&1); code=$?
check "empty input" "1" "$code"
out=$("$bin" --bogus 2>&1); code=$?
check "bad option" "2" "$code"
# Pretty output parses back to the same compact form.
a=$("$bin" -c "$dir/orders.json"); b=$("$bin" "$dir/orders.json" | "$bin" -c)
check "pretty round trip" "$a" "$b"
echo "cli: $pass passed, $fail failed"
[ "$fail" -eq 0 ]
