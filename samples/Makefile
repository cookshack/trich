# Concise Make sample for the bundled samples Dir.
CC ?= cc
CFLAGS ?= -O2 -Wall -Wextra
NAME := sample
SRC := sample.c
OBJ := $(SRC:.c=.o)

.PHONY: all clean test

all: $(NAME)

$(NAME): $(OBJ)
	$(CC) $(CFLAGS) -o $@ $^

%.o: %.c
	$(CC) $(CFLAGS) -c -o $@ $<

test: $(NAME)
	./$(NAME)

install: $(NAME)
	install -m 0755 $(NAME) /usr/local/bin/$(NAME)

clean:
	rm -f $(NAME) $(OBJ)

ifeq ($(DEBUG),1)
CFLAGS += -g -DDEBUG
endif
