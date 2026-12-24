# Small production Makefile fixture.
CC := gcc
CFLAGS += -Wall -O2
SRC_DIR = src
TARGET := app
VERSION := 1.2.3
MESSAGE = "release build"

export TARGET

.PHONY: all clean

all: $(TARGET)

$(TARGET): main.o util.o
	$(CC) $(CFLAGS) $^ -o $@

%.o: $(SRC_DIR)/%.c
	$(CC) $(CFLAGS) -c $< -o $@

clean:
	rm -f $(TARGET) *.o
	@echo $(MESSAGE)

