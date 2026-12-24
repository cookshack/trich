CC ?= cc
PKGS := x11 fontconfig freetype2
CFLAGS ?= -O2 -g
CFLAGS += -std=c11 -Wall -Wextra $(shell pkg-config --cflags $(PKGS))
LDLIBS += $(shell pkg-config --libs $(PKGS)) -lm

# Prefer HarfBuzz dev headers via pkg-config. This container has the runtime
# libharfbuzz.so.0 but no libharfbuzz-dev, so fall back to the stable public ABI
# declarations in host.c linked against the runtime library path.
HB_PKG := $(shell pkg-config --exists harfbuzz && echo yes)
ifeq ($(HB_PKG),yes)
  CFLAGS += -DHAVE_HARFBUZZ $(shell pkg-config --cflags harfbuzz)
  LDLIBS += $(shell pkg-config --libs harfbuzz)
else
  HB_LIBDIR := $(shell pkg-config --variable=libdir freetype2)
  HB_RUNTIME := $(firstword $(wildcard $(HB_LIBDIR)/libharfbuzz.so.0 /usr/lib/x86_64-linux-gnu/libharfbuzz.so.0 /usr/lib/aarch64-linux-gnu/libharfbuzz.so.0 /usr/lib64/libharfbuzz.so.0))
  ifeq ($(HB_RUNTIME),)
    $(error harfbuzz not found; install libharfbuzz-dev)
  endif
  CFLAGS += -DHAVE_HARFBUZZ=0
  LDLIBS += $(HB_RUNTIME)
endif

BIN := host-spike

all: $(BIN)

$(BIN): host.c
	$(CC) $(CFLAGS) -o $@ $< $(LDLIBS)

clean:
	rm -f $(BIN)

.PHONY: all clean
