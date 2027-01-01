CC ?= cc
PKGS := wayland-client wayland-cursor xkbcommon fontconfig freetype2 harfbuzz
CFLAGS ?= -O1
CFLAGS += -std=c11 -Wall -Wextra $(shell pkg-config --cflags $(PKGS))
LDLIBS += $(shell pkg-config --libs $(PKGS)) -lm

BUILD_DIR := build
CORE_DIR := ../slice
CORE_CFLAGS ?= -O1 -std=c11 -Wall -Wextra -D_POSIX_C_SOURCE=200809L
CORE_HEADERS := $(CORE_DIR)/trich_slice.h $(CORE_DIR)/sexpr.h \
	$(CORE_DIR)/scenario.h
CORE_OBJS := $(BUILD_DIR)/trich_slice.o $(BUILD_DIR)/sexpr.o \
	$(BUILD_DIR)/scenario.o
# Bounded default build parallelism. Host and syntax object compiles are
# independent (distinct outputs); the recursive syntax build inherits this
# jobserver so total parallelism stays bounded. Explicit -jN on the make
# command line still wins; HOST_BUILD_JOBS=1 (or -j1) forces serial. Only set
# the default at top level so recursive makes inherit the caller's jobserver
# without forcing/resetting it.
HOST_BUILD_JOBS ?= 4
ifeq ($(MAKELEVEL),0)
MAKEFLAGS += -j$(HOST_BUILD_JOBS)
endif

SYNTAX_DIR := ../syntax
SYNTAX_LIB := $(SYNTAX_DIR)/build/libtrich_syntax.a
SYNTAX_HEADERS := $(SYNTAX_DIR)/host_bridge.h $(SYNTAX_DIR)/engine/trich_syntax.h \
	$(SYNTAX_DIR)/palette/palette_data.h
SYNTAX_CFLAGS := -I$(SYNTAX_DIR) -I$(SYNTAX_DIR)/engine

WAYLAND_PROTOCOLS_DIR ?= /usr/share/wayland-protocols
XDG_SHELL_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/xdg-shell/xdg-shell.xml
VIEWPORTER_XML := $(WAYLAND_PROTOCOLS_DIR)/stable/viewporter/viewporter.xml
PRIMARY_SELECTION_XML := $(WAYLAND_PROTOCOLS_DIR)/unstable/primary-selection/primary-selection-unstable-v1.xml

XDG_SHELL_HEADER := $(BUILD_DIR)/xdg-shell-client-protocol.h
XDG_SHELL_SOURCE := $(BUILD_DIR)/xdg-shell-protocol.c
VIEWPORTER_HEADER := $(BUILD_DIR)/viewporter-client-protocol.h
VIEWPORTER_SOURCE := $(BUILD_DIR)/viewporter-protocol.c
PRIMARY_SELECTION_HEADER := $(BUILD_DIR)/primary-selection-client-protocol.h
PRIMARY_SELECTION_SOURCE := $(BUILD_DIR)/primary-selection-protocol.c
BIN ?= trich-host
PPM_CHECK := build/ppm-check
HOST_UNIT_TESTS := build/host-unit-tests
HOST_SOURCES := wayland-host.c host_platform.c host_render.c host_cache.c host_input.c \
	host_input_queue.c host_prompts.c host_special_views.c host_commands.c \
	host_clipboard.c host_latency.c host_assist.c host_processes.c \
	host_vc.c host_markdown.c host_docker.c host_apt.c host_utility_views.c host_spell.c \
	host_visual.c host_compare.c host_shell.c host_tuning.c
HOST_HEADERS := host_internal.h host_latency.h service-client.h host_processes.h \
	host_docker.h host_apt.h host_utility_views.h host_spell.h host_shell.h
ROOT_PACKAGE_JSON := ../package.json
VERSION_HEADER := $(BUILD_DIR)/trich_version.h
HOST_OBJS := $(patsubst %.c,$(BUILD_DIR)/%.o,$(HOST_SOURCES))
CLIENT_SOURCE := service-client.c
CLIENT_OBJ := $(BUILD_DIR)/service-client.o
PROTO_OBJ := $(BUILD_DIR)/xdg-shell-protocol.o
VIEWPORTER_OBJ := $(BUILD_DIR)/viewporter-protocol.o
PRIMARY_SELECTION_OBJ := $(BUILD_DIR)/primary-selection-protocol.o

all: $(BIN) $(PPM_CHECK) $(HOST_UNIT_TESTS)

$(BUILD_DIR):
	mkdir -p $(BUILD_DIR)

# The native About buffer shows the Trich package version compiled from the
# repository root package.json (no runtime Node dependency and no hardcoded
# version in C). Bumping package.json regenerates this header on the next
# build, so About follows Trich version bumps.
$(VERSION_HEADER): $(ROOT_PACKAGE_JSON) | $(BUILD_DIR)
	@ver=$$(sed -n 's/^[[:space:]]*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' $(ROOT_PACKAGE_JSON) | head -n 1); \
	if [ -z "$$ver" ]; then \
	  echo "host: cannot read version from $(ROOT_PACKAGE_JSON)" >&2; exit 1; \
	fi; \
	printf '#ifndef TRICH_HOST_VERSION_H\n#define TRICH_HOST_VERSION_H\n#define TRICH_HOST_VERSION "%s"\n#endif\n' "$$ver" > $@.tmp && mv $@.tmp $@

$(XDG_SHELL_HEADER): $(XDG_SHELL_XML) | $(BUILD_DIR)
	wayland-scanner client-header $< $@

$(XDG_SHELL_SOURCE): $(XDG_SHELL_XML) | $(BUILD_DIR)
	wayland-scanner private-code $< $@

$(XDG_SHELL_SOURCE): $(XDG_SHELL_HEADER)

$(VIEWPORTER_HEADER): $(VIEWPORTER_XML) | $(BUILD_DIR)
	wayland-scanner client-header $< $@

$(VIEWPORTER_SOURCE): $(VIEWPORTER_XML) | $(BUILD_DIR)
	wayland-scanner private-code $< $@

$(VIEWPORTER_SOURCE): $(VIEWPORTER_HEADER)

$(PRIMARY_SELECTION_HEADER): $(PRIMARY_SELECTION_XML) | $(BUILD_DIR)
	wayland-scanner client-header $< $@

$(PRIMARY_SELECTION_SOURCE): $(PRIMARY_SELECTION_XML) | $(BUILD_DIR)
	wayland-scanner private-code $< $@

$(PRIMARY_SELECTION_SOURCE): $(PRIMARY_SELECTION_HEADER)

$(BUILD_DIR)/%.o: %.c $(HOST_HEADERS) $(VERSION_HEADER) $(CORE_HEADERS) $(SYNTAX_HEADERS) $(XDG_SHELL_HEADER) $(VIEWPORTER_HEADER) $(PRIMARY_SELECTION_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) $(SYNTAX_CFLAGS) -I$(BUILD_DIR) -I$(CORE_DIR) -c -o $@ $<

$(CLIENT_OBJ): $(CLIENT_SOURCE) service-client.h | $(BUILD_DIR)
	$(CC) $(CFLAGS) -c -o $@ $(CLIENT_SOURCE)

$(PROTO_OBJ): $(XDG_SHELL_SOURCE) $(XDG_SHELL_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) -I$(BUILD_DIR) -c -o $@ $(XDG_SHELL_SOURCE)

$(VIEWPORTER_OBJ): $(VIEWPORTER_SOURCE) $(VIEWPORTER_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) -I$(BUILD_DIR) -c -o $@ $(VIEWPORTER_SOURCE)

$(PRIMARY_SELECTION_OBJ): $(PRIMARY_SELECTION_SOURCE) $(PRIMARY_SELECTION_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) -I$(BUILD_DIR) -c -o $@ $(PRIMARY_SELECTION_SOURCE)

$(BUILD_DIR)/%.o: $(CORE_DIR)/%.c $(CORE_HEADERS) | $(BUILD_DIR)
	$(CC) $(CORE_CFLAGS) -I$(CORE_DIR) -c -o $@ $<

# The cached production archive lives under syntax/build; its own
# Makefile handles incremental builds. List its inputs explicitly so a changed
# host_bridge.c or grammar/query source triggers the submake exactly when
# needed, without relinking an already-current host on every launch.
SYNTAX_DEPS := $(SYNTAX_DIR)/Makefile \
	$(SYNTAX_DIR)/host_bridge.c $(SYNTAX_DIR)/host_bridge.h \
	$(SYNTAX_DIR)/palette/palette_data.h \
	$(SYNTAX_DIR)/engine/trich_syntax.c $(SYNTAX_DIR)/engine/trich_syntax.h \
	$(SYNTAX_DIR)/engine/trich_syntax_internal.h \
	$(SYNTAX_DIR)/gen_queries.py \
	$(wildcard $(SYNTAX_DIR)/queries/*.scm) \
	$(wildcard $(SYNTAX_DIR)/vendor/*/queries/highlights.scm) \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/queries/xml/highlights.scm \
	$(SYNTAX_DIR)/vendor/tree-sitter/src/lib.c \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/parser.c) \
	$(wildcard $(SYNTAX_DIR)/vendor/tree-sitter-*/src/scanner.c) \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/xml/src/parser.c \
	$(SYNTAX_DIR)/vendor/tree-sitter-xml/xml/src/scanner.c

$(SYNTAX_LIB): $(SYNTAX_DEPS)
	$(MAKE) -C $(SYNTAX_DIR) build/libtrich_syntax.a

syntax-lib: $(SYNTAX_LIB)

icons:
	../bin/trich-fetch-icons

$(BIN): $(HOST_OBJS) $(CLIENT_OBJ) $(PROTO_OBJ) $(VIEWPORTER_OBJ) $(PRIMARY_SELECTION_OBJ) $(CORE_OBJS) $(SYNTAX_LIB)
	$(CC) $(CFLAGS) -o $@ $(HOST_OBJS) $(CLIENT_OBJ) $(PROTO_OBJ) $(VIEWPORTER_OBJ) $(PRIMARY_SELECTION_OBJ) $(CORE_OBJS) $(SYNTAX_LIB) $(LDLIBS) -lpthread

# Direct runner: empty HOST_TEST_JOBS -> auto min(nproc,4) (conservative
# timing-flake default); explicit 1 = serial, explicit overrides win.
# HOST_TEST_RETRY (default 2; 0 disables) and HOST_TEST_RETRY_STAGES override
# the reported retry policy for identified timing-sensitive scripts.
HOST_TEST_JOBS ?=
HOST_TEST_TIMEOUT ?= 120
HOST_TEST_JSON ?=
HOST_TEST_RETRY ?= $(TRICH_HOST_TEST_RETRY)
HOST_TEST_RETRY_STAGES ?= $(TRICH_HOST_TEST_RETRY_SPECS)

check: $(BIN) $(PPM_CHECK) $(HOST_UNIT_TESTS)
	TRICH_HOST_TEST_JOBS="$(HOST_TEST_JOBS)" TRICH_HOST_TEST_TIMEOUT=$(HOST_TEST_TIMEOUT) \
	TRICH_HOST_TEST_JSON=$(HOST_TEST_JSON) TRICH_HOST_TEST_RETRY="$(HOST_TEST_RETRY)" \
	TRICH_HOST_TEST_RETRY_SPECS="$(HOST_TEST_RETRY_STAGES)" \
	./test-headless.sh --with-toplevel

check-fast: $(BIN) $(PPM_CHECK) $(HOST_UNIT_TESTS)
	TRICH_HOST_TEST_JOBS="$(HOST_TEST_JOBS)" TRICH_HOST_TEST_TIMEOUT=$(HOST_TEST_TIMEOUT) \
	TRICH_HOST_TEST_JSON=$(HOST_TEST_JSON) TRICH_HOST_TEST_RETRY="$(HOST_TEST_RETRY)" \
	TRICH_HOST_TEST_RETRY_SPECS="$(HOST_TEST_RETRY_STAGES)" \
	./test-headless.sh --fast

# Opt-in AddressSanitizer + UndefinedBehaviorSanitizer host unit-test run.
# Builds into build/san so the normal production objects are untouched.
# LeakSanitizer is disabled by default because ptrace-based leak checking is
# unreliable in nested containers; override SAN_ASAN_OPTIONS to enable it.
SAN_DIR := build/san
SAN_CFLAGS := -O1 -g -std=c11 -Wall -Wextra -fno-omit-frame-pointer \
	-fsanitize=address,undefined $(shell pkg-config --cflags $(PKGS))
SAN_CORE_CFLAGS := -O1 -g -std=c11 -Wall -Wextra -D_POSIX_C_SOURCE=200809L \
	-fno-omit-frame-pointer -fsanitize=address,undefined
SAN_LDLIBS := $(shell pkg-config --libs $(PKGS)) -lm -fsanitize=address,undefined
SAN_ASAN_OPTIONS ?= detect_leaks=0:abort_on_error=1
san:
	$(MAKE) --no-print-directory BUILD_DIR=$(SAN_DIR) \
	  HOST_UNIT_TESTS=$(SAN_DIR)/host-unit-tests \
	  CFLAGS="$(SAN_CFLAGS)" CORE_CFLAGS="$(SAN_CORE_CFLAGS)" \
	  LDLIBS="$(SAN_LDLIBS)" $(SAN_DIR)/host-unit-tests
	ASAN_OPTIONS="$(SAN_ASAN_OPTIONS)" UBSAN_OPTIONS=print_stacktrace=1:halt_on_error=1 \
	  $(SAN_DIR)/host-unit-tests

check-saveas: $(BIN)
	./test-saveas.sh

$(PPM_CHECK): ppm-check.c | $(BUILD_DIR)
	$(CC) -O2 -std=c11 -Wall -Wextra -o $@ $<

UNIT_TEST_OBJS := $(filter-out $(BUILD_DIR)/wayland-host.o,$(HOST_OBJS)) \
	$(BUILD_DIR)/wayland-host-test.o $(BUILD_DIR)/host_unit_tests.o

$(BUILD_DIR)/wayland-host-test.o: wayland-host.c $(HOST_HEADERS) $(VERSION_HEADER) $(CORE_HEADERS) $(SYNTAX_HEADERS) $(XDG_SHELL_HEADER) $(VIEWPORTER_HEADER) $(PRIMARY_SELECTION_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) $(SYNTAX_CFLAGS) -I$(BUILD_DIR) -I$(CORE_DIR) -Dmain=wayland_host_cli_main -c -o $@ $<

$(BUILD_DIR)/host_unit_tests.o: tests/host_unit_tests.c $(HOST_HEADERS) $(VERSION_HEADER) $(CORE_HEADERS) $(SYNTAX_HEADERS) $(XDG_SHELL_HEADER) $(VIEWPORTER_HEADER) $(PRIMARY_SELECTION_HEADER) | $(BUILD_DIR)
	$(CC) $(CFLAGS) $(SYNTAX_CFLAGS) -I. -I$(BUILD_DIR) -I$(CORE_DIR) -c -o $@ $<

$(HOST_UNIT_TESTS): $(UNIT_TEST_OBJS) $(CLIENT_OBJ) $(PROTO_OBJ) $(VIEWPORTER_OBJ) $(PRIMARY_SELECTION_OBJ) $(CORE_OBJS) $(SYNTAX_LIB)
	$(CC) $(CFLAGS) -o $@ $(UNIT_TEST_OBJS) $(CLIENT_OBJ) $(PROTO_OBJ) $(VIEWPORTER_OBJ) $(PRIMARY_SELECTION_OBJ) $(CORE_OBJS) $(SYNTAX_LIB) $(LDLIBS) -lpthread

clean:
	rm -rf $(BUILD_DIR) $(BIN)

.PHONY: all check check-fast check-saveas clean syntax-lib icons san
