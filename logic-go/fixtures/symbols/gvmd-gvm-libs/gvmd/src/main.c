#include <gvm/base/foo.h>
#include "local_dup.h"
void use(void) {
  foo(1);
  dup_fn(2);
}
