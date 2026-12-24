CC ?= cc
# -O0 without -g keeps the clean build under ~1 s on the dev host; override
# CFLAGS (e.g. -O2 -g) for debug/release builds.
CFLAGS ?= -O0
CFLAGS += -std=c11 -Wall -Wextra -D_POSIX_C_SOURCE=200809L

BIN := trich-slice
SRC := trich_slice.c sexpr.c scenario.c protocol.c cli.c
OBJ := $(SRC:.c=.o)

all: $(BIN)

$(BIN): $(OBJ)
	$(CC) $(CFLAGS) -o $@ $(OBJ)

%.o: %.c trich_slice.h sexpr.h scenario.h protocol.h
	$(CC) $(CFLAGS) -c -o $@ $<

clean:
	rm -f $(BIN) $(OBJ)

.PHONY: all clean
