#include "demo.h"
int global_count = 0;
static int add_impl(int a, int b) {
  int sum = a + b;
  return sum;
}
int add(int a, int b) {
  int result = add_impl(a, b);
  return result;
}
int shadow_one(int x) {
  int value = x;
  return value;
}
int shadow_two(int x) {
  int value = x + 1;
  return value;
}
