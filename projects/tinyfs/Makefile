CC      ?= cc
CFLAGS  ?= -O2 -std=c11 -Wall -Wextra -Wpedantic -Wshadow -Wconversion
LIB     := src/fs.c
BUILD   := build
SAN     := -g -O1 -std=c11 -Wall -Wextra -fsanitize=address,undefined -fno-omit-frame-pointer -fno-sanitize-recover=all

.PHONY: all test sanitize clean

all: $(BUILD)/tinyfs

$(BUILD)/tinyfs: $(LIB) src/main.c src/tinyfs.h | $(BUILD)
	$(CC) $(CFLAGS) -o $@ $(LIB) src/main.c

$(BUILD)/test_fs: tests/test_fs.c $(LIB) src/tinyfs.h | $(BUILD)
	$(CC) $(CFLAGS) -Isrc -o $@ tests/test_fs.c $(LIB)

# Unit tests of the library, then the command-line tool.
test: $(BUILD)/test_fs $(BUILD)/tinyfs
	cd $(BUILD) && ./test_fs
	sh tests/test_cli.sh $(BUILD)/tinyfs

# The same under AddressSanitizer + UBSan (with leak checks).
sanitize: | $(BUILD)
	$(CC) $(SAN) -Isrc -o $(BUILD)/test_fs-san tests/test_fs.c $(LIB)
	$(CC) $(SAN) -o $(BUILD)/tinyfs-san $(LIB) src/main.c
	cd $(BUILD) && ASAN_OPTIONS=detect_leaks=1 ./test_fs-san
	ASAN_OPTIONS=detect_leaks=1 sh tests/test_cli.sh $(BUILD)/tinyfs-san

$(BUILD):
	mkdir -p $(BUILD)

clean:
	rm -rf $(BUILD)
