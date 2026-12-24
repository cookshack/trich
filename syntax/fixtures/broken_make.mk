# Broken Make fixture: missing endif and malformed reference.
ifeq ($(MODE),release)
all:
	$(CC) $(CFLAGS -o app main.c
