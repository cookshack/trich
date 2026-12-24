#include <stdio.h>
#define LIMIT 4
#define STR "hello"
#define ADD(a, b) ((a) + (b))

static char letter(void) {
	return 'x';
}

int main(void) {
	char multi = 'ab';
	char newline = '\n';
	printf("%s %d\n", STR, ADD(1, 2) + LIMIT);
	return 0;
}
