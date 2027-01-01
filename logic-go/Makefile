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
NON_TEST_SRC := $(shell find . -type f -name '*.go' ! -name '*_test.go' | LC_ALL=C sort)
# Version key for the warm standby pool: hash of the build inputs (toolchain,
# go.mod, all non-test Go sources recursively). Matches the wrapper's key
# computation.
BUILD_KEY := $(shell { printf 'trich-service-build-key-v1\n'; $(GO) version; cat go.mod; for f in $(NON_TEST_SRC); do printf '\nFILE %s\n' "$$f"; cat "$$f"; done; } 2>/dev/null | sha256sum | cut -c1-24)
LDFLAGS := -X trich.BuildKey=v1-$(BUILD_KEY)

all: build

build: $(BIN) $(NATIVE_BIN) $(PROFILE_BIN) $(PROFILE_CONFIG_BIN) $(INIT_BIN) $(DEV_BIN) $(MOUNTS_BIN) $(SESSION_BIN) $(SERVE_BIN) $(CONTEXTS_BIN) $(BUILD_BIN)

$(BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/trich-service

$(NATIVE_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(NATIVE_BIN) ./cmd/trich

$(PROFILE_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(PROFILE_BIN) ./cmd/trich-profile

$(PROFILE_CONFIG_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(PROFILE_CONFIG_BIN) ./cmd/trich-profile-config

$(INIT_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(INIT_BIN) ./cmd/trich-init

$(DEV_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(DEV_BIN) ./cmd/trich-dev

$(MOUNTS_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(MOUNTS_BIN) ./cmd/trich-mounts

$(SESSION_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(SESSION_BIN) ./cmd/trich-session

$(SERVE_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(SERVE_BIN) ./cmd/trich-serve

$(CONTEXTS_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(CONTEXTS_BIN) ./cmd/trich-contexts

$(BUILD_BIN): go.mod Makefile $(NON_TEST_SRC)
	@mkdir -p $(OUT_DIR)
	cd . && GOTOOLCHAIN=local GOPROXY=off CGO_ENABLED=1 $(GO) build -ldflags "$(LDFLAGS)" -o $(BUILD_BIN) ./cmd/trich-build

test: build
	./test.sh

test-fast:
	./test.sh --fast

test-list:
	./test.sh --list

clean:
	rm -rf .build

.PHONY: all build test test-fast test-list clean
