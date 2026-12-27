CC      ?= cc
CFLAGS  ?= -O2 -std=c11 -Wall -Wextra -Wpedantic -Wshadow -Wconversion
LIB     := src/parse.c src/value.c
BUILD   := build
SAN     := -g -O1 -std=c11 -Wall -Wextra -fsanitize=address,undefined -fno-omit-frame-pointer -fno-sanitize-recover=all

.PHONY: all test sanitize conformance clean

all: $(BUILD)/tinyjson

$(BUILD)/tinyjson: $(LIB) src/main.c src/tinyjson.h | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $(LIB) src/main.c -lm

$(BUILD)/test_json: tests/test_json.c $(LIB) src/tinyjson.h | $(BUILD)
	$(CC) $(CFLAGS) -Isrc -o $@ tests/test_json.c $(LIB) -lm

# Unit tests of the library, then the command-line tool.
test: $(BUILD)/test_json $(BUILD)/tinyjson
	$(BUILD)/test_json
	sh tests/test_cli.sh $(BUILD)/tinyjson

# The same under AddressSanitizer + UBSan (with leak checks).
sanitize: | $(BUILD)
	$(CC) $(SAN) -Isrc -o $(BUILD)/test_json-san tests/test_json.c $(LIB) -lm
	$(CC) $(SAN) -o $(BUILD)/tinyjson-san $(LIB) src/main.c -lm
	ASAN_OPTIONS=detect_leaks=1 $(BUILD)/test_json-san
	ASAN_OPTIONS=detect_leaks=1 sh tests/test_cli.sh $(BUILD)/tinyjson-san

# Runs JSONTestSuite's 318 parsing tests (https://github.com/nst/JSONTestSuite):
#   git clone --depth 1 https://github.com/nst/JSONTestSuite /tmp/jts
#   make conformance SUITE=/tmp/jts/test_parsing
conformance: $(BUILD)/tinyjson
	sh tests/conformance.sh $(BUILD)/tinyjson $(SUITE)

$(BUILD):
	mkdir -p $(BUILD)

clean:
	rm -rf $(BUILD)
