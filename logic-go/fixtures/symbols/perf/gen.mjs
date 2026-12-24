#!/usr/bin/env node
// Deterministic large symbol-index perf fixture generator (todo 067).
// Usage: node gen.mjs <target-dir> [file-count=1000]
// Generates small C translation units plus a shared header (well under the
// 32 MiB / 1000-file acceptance fixture, deterministic bytes/order).

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

const target = Path.resolve(Process.argv[2] || Path.join(Path.dirname(new URL(import.meta.url).pathname), 'generated'))
const count = Number(Process.argv[3] || 1000)

if (!Number.isInteger(count) || count < 1 || count > 10000)
  throw new Error('file-count must be 1..10000')

Fs.mkdirSync(Path.join(target, 'include'), { recursive: true })
Fs.writeFileSync(Path.join(target, 'include', 'common.h'),
  '#ifndef PERF_COMMON_H\n#define PERF_COMMON_H\nint perf_fn_0(int x);\n#define PERF_LIMIT 16\n#endif\n')
for (let i = 0; i < count; i++) {
  const dir = Path.join(target, 'src', 'd' + String(i % 10).padStart(2, '0'))

  Fs.mkdirSync(dir, { recursive: true })
  let body = `#include "common.h"\nint perf_fn_${i}(int x) {\n`
  body += i > 0 ? `  int local_${i} = perf_fn_${i - 1}(x);\n  return local_${i};\n` : '  return x;\n'
  body += '}\n'
  Fs.writeFileSync(Path.join(dir, `f${i}.c`), body)
}
console.log(`perf fixture: ${count} files in ${target}`)
