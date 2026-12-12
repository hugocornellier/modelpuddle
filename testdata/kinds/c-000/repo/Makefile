# Locked build file. The test wrapper supplies TESTS (the suite plus its runner)
# and BUILD (a scratch directory); src/ is the only player-editable tree.
CC ?= cc
CFLAGS = -std=c11 -O1 -g -Wall -Wextra -Iinclude
SRCS = $(sort $(wildcard src/*.c))
OBJS = $(patsubst src/%.c,$(BUILD)/src/%.o,$(SRCS))

$(BUILD)/libsrc.a: $(OBJS)
	rm -f $@
	ar rcs $@ $(OBJS)

$(BUILD)/src/%.o: src/%.c include/stats.h
	@mkdir -p $(dir $@)
	$(CC) $(CFLAGS) -c $< -o $@

$(BUILD)/puddle-tests: $(TESTS) $(BUILD)/libsrc.a
	$(CC) $(CFLAGS) $(TESTS) $(BUILD)/libsrc.a -o $@

.PHONY: puddle-tests
puddle-tests: $(BUILD)/puddle-tests
