# M7-T17/M7-T20/M7-T21 tree-sitter pilot (standalone; not part of host build).
#
# Each component is a separate object so incremental host rebuilds only
# recompile what changed. Clean full build compiles the vendored runtime and
# the Go/JSON/C generated parsers. M7-T21 adds build/libtrich_syntax.a and
# build/engine_test (see engine/trich_syntax.h and engine_check.sh).

CC ?= gcc
OPT ?= -O2
BUILD := build
BIN := $(BUILD)/syntax-pilot
ENGINE_LIB := $(BUILD)/libtrich_syntax.a
ENGINE_BIN := $(BUILD)/engine_test

COMMON_CFLAGS := -std=c11 -Wall -Wextra -Wno-unused-parameter -Wno-unused-variable \
	-Wno-unused-but-set-variable -Wno-unused-function
RUNTIME_CFLAGS := -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE -D_BSD_SOURCE \
	-D_DARWIN_C_SOURCE -fvisibility=hidden \
	-Ivendor/tree-sitter/src -Ivendor/tree-sitter/include

OBJS := $(BUILD)/tree-sitter.o \
	$(BUILD)/go_parser.o \
	$(BUILD)/json_parser.o \
	$(BUILD)/c_parser.o \
	$(BUILD)/syntax_pilot.o

ENGINE_OBJS := $(BUILD)/tree-sitter.o \
	$(BUILD)/go_parser.o \
	$(BUILD)/json_parser.o \
	$(BUILD)/c_parser.o \
	$(BUILD)/trich_syntax.o

.PHONY: all clean bench check run normalize-check quality engine engine-check palette-check

all: $(BIN) $(ENGINE_LIB)

$(BUILD):
	mkdir -p $(BUILD)

$(BUILD)/queries_gen.h: gen_queries.py \
	vendor/tree-sitter-go/queries/highlights.scm \
	vendor/tree-sitter-json/queries/highlights.scm \
	vendor/tree-sitter-c/queries/highlights.scm \
	queries/go.scm queries/json.scm queries/c.scm | $(BUILD)
	python3 gen_queries.py vendor queries $@

$(BUILD)/tree-sitter.o: vendor/tree-sitter/src/lib.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) $(RUNTIME_CFLAGS) -c $< -o $@

$(BUILD)/go_parser.o: vendor/tree-sitter-go/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-go/src -Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/json_parser.o: vendor/tree-sitter-json/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-json/src -Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/c_parser.o: vendor/tree-sitter-c/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-c/src -Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/syntax_pilot.o: harness/syntax_pilot.c $(BUILD)/queries_gen.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -DPILOT_HAVE_GO -DPILOT_HAVE_JSON -DPILOT_HAVE_C \
		-I$(BUILD) -Ivendor/tree-sitter/include -c $< -o $@

$(BIN): $(OBJS)
	$(CC) $(OPT) $(OBJS) -o $@

$(BUILD)/trich_syntax.o: engine/trich_syntax.c engine/trich_syntax.h $(BUILD)/queries_gen.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -DPILOT_HAVE_GO -DPILOT_HAVE_JSON -DPILOT_HAVE_C \
		-I$(BUILD) -Iengine -Ivendor/tree-sitter/include -c $< -o $@

$(ENGINE_LIB): $(ENGINE_OBJS)
	ar rcs $@ $(ENGINE_OBJS)

$(ENGINE_BIN): engine/engine_test.c $(ENGINE_LIB) | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Iengine -Ivendor/tree-sitter/include \
		engine/engine_test.c $(ENGINE_LIB) -lpthread -o $@

clean:
	rm -rf $(BUILD)

run: $(BIN)
	./run.sh

bench: $(BIN)
	./bench.sh

quality: $(BIN)
	./quality.sh

normalize-check: $(BIN)
	./check_normalize.sh

check: $(BIN)
	./run.sh

engine: $(ENGINE_LIB) $(ENGINE_BIN)

engine-check: $(BIN) $(ENGINE_LIB) $(ENGINE_BIN)
	./engine_check.sh

palette-check:
	./palette_check.sh
