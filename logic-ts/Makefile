QJS ?= /home/matt/tools/m2/quickjs-2025-09-13/qjs
CC ?= cc

.PHONY: all check test clean

all: check

check:
	QJS="$(QJS)" CC="$(CC)" ./test.sh

test: check

clean:
	@true
