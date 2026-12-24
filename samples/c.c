/* Concise C sample: structs, loops and a tiny string helper. */
#include <stdio.h>
#include <string.h>

#define MAX_NAME 32

typedef struct {
  char name[MAX_NAME];
  unsigned int count;
} Counter;

static int counter_add(Counter *c, const char *name)
{
  if (!c || !name)
    return -1;
  strncpy(c->name, name, MAX_NAME - 1);
  c->name[MAX_NAME - 1] = '\0';
  c->count += 1;
  return (int)c->count;
}

int main(void)
{
  Counter c = { "trich", 0 };

  for (int i = 0; i < 3; i++)
    counter_add(&c, "trich");
  printf("%s: %u\n", c.name, c.count);
  return 0;
}
