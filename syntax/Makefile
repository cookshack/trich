# M7-T26 production tree-sitter syntax library (D22).
#
# Builds the cached static archive build/libtrich_syntax.a from pinned vendor
# sources + the production engine. Each vendored component is a separate
# object so ordinary host-wayland edits never recompile tree-sitter/grammars;
# a host make target can depend on build/libtrich_syntax.a and the syntax make
# is a fast no-op while up to date. Clean -O2 build may exceed the 2 s host
# incremental budget (allowed by D22); incremental host builds stay <= 2 s.
#
# Parallel builds: all object compiles are independent (distinct outputs; no
# shared generated writes except queries_gen.h, which is an explicit
# prerequisite of trich_syntax.o before it compiles). Default parallelism is
# bounded to SYNTAX_JOBS (default 4) when invoked directly; an enclosing make
# jobserver (e.g. host-wayland passing -j) is inherited instead so the total
# stays bounded, and an explicit -jN/-j1 on the command line still wins. The
# archive recipe takes $(LIB_OBJS) in fixed order for deterministic content.

CC ?= gcc
AR ?= ar
OPT ?= -O2
SYNTAX_JOBS ?= 4
ifeq ($(MAKELEVEL),0)
MAKEFLAGS += -j$(SYNTAX_JOBS)
endif
BUILD := build
LIB := $(BUILD)/libtrich_syntax.a
TEST_BIN := $(BUILD)/syntax_test
HOST_BRIDGE_TEST_BIN := $(BUILD)/host_bridge_test
ACCEPTANCE_BIN := $(BUILD)/acceptance_test

COMMON_CFLAGS := -std=c11 -Wall -Wextra -Wno-unused-parameter -Wno-unused-variable \
	-Wno-unused-but-set-variable -Wno-unused-function
RUNTIME_CFLAGS := -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE -D_BSD_SOURCE \
	-D_DARWIN_C_SOURCE -fvisibility=hidden \
	-Ivendor/tree-sitter/src -Ivendor/tree-sitter/include
ENGINE_CFLAGS := -DTRICH_SYNTAX_HAVE_GO -DTRICH_SYNTAX_HAVE_JSON -DTRICH_SYNTAX_HAVE_C \
	-DTRICH_SYNTAX_HAVE_JS -DTRICH_SYNTAX_HAVE_PY \
	-DTRICH_SYNTAX_HAVE_SQL -DTRICH_SYNTAX_HAVE_HTML -DTRICH_SYNTAX_HAVE_XML \
	-DTRICH_SYNTAX_HAVE_MAKE -DTRICH_SYNTAX_HAVE_CMAKE -DTRICH_SYNTAX_HAVE_CSS \
	-I$(BUILD) -Iengine -Ivendor/tree-sitter/include

LIB_OBJS := $(BUILD)/tree-sitter.o \
	$(BUILD)/go_parser.o \
	$(BUILD)/json_parser.o \
	$(BUILD)/c_parser.o \
	$(BUILD)/js_parser.o \
	$(BUILD)/js_scanner.o \
	$(BUILD)/py_parser.o \
	$(BUILD)/py_scanner.o \
	$(BUILD)/sql_parser.o \
	$(BUILD)/sql_scanner.o \
	$(BUILD)/html_parser.o \
	$(BUILD)/html_scanner.o \
	$(BUILD)/xml_parser.o \
	$(BUILD)/xml_scanner.o \
	$(BUILD)/make_parser.o \
	$(BUILD)/cmake_parser.o \
	$(BUILD)/cmake_scanner.o \
	$(BUILD)/css_parser.o \
	$(BUILD)/css_scanner.o \
	$(BUILD)/trich_syntax.o \
	$(BUILD)/host_bridge.o

# The Makefile itself is a rebuild input: host freshness checks treat
# syntax/Makefile as a syntax dependency, so changing flags or the object list
# must rebuild objects/queries and refresh the cached archive.
$(LIB_OBJS) $(BUILD)/queries_gen.h: Makefile

.PHONY: all clean test check bench host-bridge-test acceptance-test acceptance

all: $(LIB)

$(BUILD):
	mkdir -p $(BUILD)

$(BUILD)/queries_gen.h: gen_queries.py \
	vendor/tree-sitter-go/queries/highlights.scm \
	vendor/tree-sitter-json/queries/highlights.scm \
	vendor/tree-sitter-c/queries/highlights.scm \
	vendor/tree-sitter-javascript/queries/highlights.scm \
	vendor/tree-sitter-python/queries/highlights.scm \
	vendor/tree-sitter-sql/queries/highlights.scm \
	vendor/tree-sitter-html/queries/highlights.scm \
	vendor/tree-sitter-xml/queries/xml/highlights.scm \
	vendor/tree-sitter-make/queries/highlights.scm \
	vendor/tree-sitter-cmake/queries/highlights.scm \
	vendor/tree-sitter-css/queries/highlights.scm \
	queries/go.scm queries/json.scm queries/c.scm \
	queries/js.scm queries/py.scm queries/sql.scm queries/html.scm \
	queries/xml.scm queries/make.scm queries/cmake.scm queries/css.scm | $(BUILD)
	python3 gen_queries.py vendor queries $@

$(BUILD)/tree-sitter.o: vendor/tree-sitter/src/lib.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) $(RUNTIME_CFLAGS) -c $< -o $@

$(BUILD)/go_parser.o: vendor/tree-sitter-go/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-go/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/json_parser.o: vendor/tree-sitter-json/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-json/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/c_parser.o: vendor/tree-sitter-c/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-c/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/js_parser.o: vendor/tree-sitter-javascript/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-javascript/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/js_scanner.o: vendor/tree-sitter-javascript/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-javascript/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/py_parser.o: vendor/tree-sitter-python/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-python/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/py_scanner.o: vendor/tree-sitter-python/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Wno-unused-value \
		-Ivendor/tree-sitter-python/src -Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/sql_parser.o: vendor/tree-sitter-sql/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-sql/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/sql_scanner.o: vendor/tree-sitter-sql/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Wno-sign-compare -Ivendor/tree-sitter-sql/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/html_parser.o: vendor/tree-sitter-html/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-html/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/html_scanner.o: vendor/tree-sitter-html/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Wno-sign-compare -Wno-implicit-fallthrough \
		-Ivendor/tree-sitter-html/src -Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/xml_parser.o: vendor/tree-sitter-xml/xml/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-xml/xml/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/xml_scanner.o: vendor/tree-sitter-xml/xml/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-xml/xml/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/make_parser.o: vendor/tree-sitter-make/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-make/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/cmake_parser.o: vendor/tree-sitter-cmake/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-cmake/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/cmake_scanner.o: vendor/tree-sitter-cmake/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-cmake/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/css_parser.o: vendor/tree-sitter-css/src/parser.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-css/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/css_scanner.o: vendor/tree-sitter-css/src/scanner.c | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Ivendor/tree-sitter-css/src \
		-Ivendor/tree-sitter/include -c $< -o $@

$(BUILD)/trich_syntax.o: engine/trich_syntax.c engine/trich_syntax.h \
	engine/trich_syntax_internal.h $(BUILD)/queries_gen.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) $(ENGINE_CFLAGS) -c $< -o $@

$(BUILD)/host_bridge.o: host_bridge.c host_bridge.h engine/trich_syntax.h \
	engine/trich_syntax_internal.h palette/palette_data.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) $(ENGINE_CFLAGS) -c $< -o $@

$(LIB): $(LIB_OBJS)
	rm -f $@
	$(AR) rcs $@ $(LIB_OBJS)

$(TEST_BIN): engine/engine_test.c $(LIB) | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -Iengine -Ivendor/tree-sitter/include \
		engine/engine_test.c $(LIB) -lpthread -o $@

$(HOST_BRIDGE_TEST_BIN): engine/host_bridge_test.c $(LIB) host_bridge.h \
	palette/palette_data.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -I. -Iengine -Ivendor/tree-sitter/include \
		engine/host_bridge_test.c $(LIB) -lpthread -o $@

$(ACCEPTANCE_BIN): engine/acceptance_test.c $(LIB) host_bridge.h | $(BUILD)
	$(CC) $(OPT) $(COMMON_CFLAGS) -I. -Iengine \
		engine/acceptance_test.c $(LIB) -lpthread -lm -o $@

test: $(TEST_BIN)
	./$(TEST_BIN)

host-bridge-test: $(HOST_BRIDGE_TEST_BIN)
	./$(HOST_BRIDGE_TEST_BIN)

acceptance-test: $(ACCEPTANCE_BIN)
	./$(ACCEPTANCE_BIN)

acceptance: $(LIB) $(ACCEPTANCE_BIN)
	./acceptance_check.sh

check: $(LIB) $(TEST_BIN) $(HOST_BRIDGE_TEST_BIN) $(ACCEPTANCE_BIN)
	./syntax_check.sh

bench: $(TEST_BIN)
	./$(TEST_BIN) --bench

host-bridge-bench: $(HOST_BRIDGE_TEST_BIN)
	./$(HOST_BRIDGE_TEST_BIN) --bench

clean:
	rm -rf $(BUILD)
