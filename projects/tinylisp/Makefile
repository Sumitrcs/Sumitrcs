CC      ?= cc
CFLAGS  ?= -O2 -std=c11 -Wall -Wextra -Wpedantic -Wshadow
DEFS    := -D_POSIX_C_SOURCE=200809L
SRC     := src/gc.c src/reader.c src/printer.c src/eval.c src/builtins.c src/main.c
BUILD   := build

.PHONY: all test sanitize clean

all: $(BUILD)/tinylisp

$(BUILD)/tinylisp: $(SRC) src/lisp.h | $(BUILD)
	$(CC) $(CFLAGS) $(DEFS) -o $@ $(SRC)

test: $(BUILD)/tinylisp
	sh tests/run_tests.sh $(BUILD)/tinylisp

# The same tests under AddressSanitizer + UBSan, then again with the
# garbage collector running on every single allocation: a missing ROOT()
# anywhere shows up as a use-after-free.
sanitize: | $(BUILD)
	$(CC) -g -O1 -std=c11 -Wall -Wextra $(DEFS) -fsanitize=address,undefined -fno-omit-frame-pointer \
		-o $(BUILD)/tinylisp-san $(SRC)
	ASAN_OPTIONS=detect_leaks=1 sh tests/run_tests.sh $(BUILD)/tinylisp-san
	TINYLISP_GC_STRESS=1 ASAN_OPTIONS=detect_leaks=1 sh tests/run_tests.sh $(BUILD)/tinylisp-san quick

$(BUILD):
	mkdir -p $(BUILD)

clean:
	rm -rf $(BUILD)
