# M2-T2 Go logic backend. No network/module downloads; the cgo SQLite
# session-store reader links the system libsqlite3 (CGO_ENABLED=1).
# Override GO to use a different Go toolchain.
GO ?= /home/matt/tools/m2/go/bin/go
OUT_DIR ?= .build
BIN := $(OUT_DIR)/trich-service
NATIVE_BIN := $(OUT_DIR)/trich
PROFILE_BIN := $(OUT_DIR)/trich-profile
PROFILE_CONFIG_BIN := $(OUT_DIR)/trich-profile-config
INIT_BIN := $(OUT_DIR)/trich-init
DEV_BIN := $(OUT_DIR)/trich-dev
MOUNTS_BIN := $(OUT_DIR)/trich-mounts
SESSION_BIN := $(OUT_DIR)/trich-session
SERVE_BIN := $(OUT_DIR)/trich-serve
CONTEXTS_BIN := $(OUT_DIR)/trich-contexts
BUILD_BIN := $(OUT_DIR)/trich-build
OPENCODE_BIN := $(OUT_DIR)/trich-opencode
AGENT_CLI_BIN := $(OUT_DIR)/trich-agent-cli
BINS := $(BIN) $(NATIVE_BIN) $(PROFILE_BIN) $(PROFILE_CONFIG_BIN) $(INIT_BIN) $(DEV_BIN) $(MOUNTS_BIN) $(SESSION_BIN) $(SERVE_BIN) $(CONTEXTS_BIN) $(BUILD_BIN) $(OPENCODE_BIN) $(AGENT_CLI_BIN)
NON_TEST_SRC := $(shell find . -type f -name '*.go' ! -name '*_test.go' | LC_ALL=C sort)
# Version key for the warm standby pool: hash of the build inputs (toolchain,
# go.mod, all non-test Go sources recursively). Matches the wrapper's key
# computation. Keep this lazy (`=`) so a no-op make does not hash every source
# just to discover there is nothing to rebuild.
BUILD_KEY = $(shell { printf 'trich-service-build-key-v1\n'; $(GO) version; cat go.mod; for f in $(NON_TEST_SRC); do printf '\nFILE %s\n' "$$f"; cat "$$f"; done; } 2>/dev/null | sha256sum | cut -c1-24)
LDFLAGS = -X trich.BuildKey=v1-$(BUILD_KEY)

all: build

# One `go build` invocation for all commands: Go shares package loading and
# compiled-package cache lookups across all main packages, then links them
# (in parallel where possible). Grouped target (&:) lets make treat the 12
# outputs as one recipe so each binary path remains a valid target without
# launching 12 separate go builds.
build: $(BINS)

$(BINS) &: go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(OUT_DIR) ./cmd/...

test: build
	./test.sh

test-fast:
	./test.sh --fast

test-list:
	./test.sh --list

clean:
	rm -rf .build

.PHONY: all build test test-fast test-list clean
