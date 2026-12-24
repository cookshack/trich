#!/usr/bin/env node

// Deterministic large procfs fixture generator (todo 059).
// Usage: node generate-large.mjs <dest-dir> [count]   (default count=1024)
// Writes /proc-shaped stat/loadavg/meminfo/uptime plus numeric PID directories
// 1000..1000+count-1. Every PID directory also carries decoy environ/cmdline
// files that must never be read.

import Fs from 'node:fs'
import Path from 'node:path'
import Process from 'node:process'

const dest = Process.argv[ 2 ]
if (dest == null || dest === '') {
  console.error('usage: node generate-large.mjs <dest-dir> [count]')
  Process.exit(2)
}
const count = Process.argv[ 3 ] == null ? 1024 : Number(Process.argv[ 3 ])
if (!Number.isInteger(count) || count < 1 || count > 100000) {
  console.error('generate-large: count must be an integer 1..100000')
  Process.exit(2)
}

function statLine(pid, comm, state, ppid, utime, stime, threads, starttime, rssPages) {
  const fields = [
    pid, `(${comm})`, state, ppid, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    utime, stime, 0, 0, 20, 0, threads, 0, starttime, 4194304, rssPages,
    18446744073709551615, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
    0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0
  ]
  return fields.join(' ')
}

Fs.mkdirSync(dest, { recursive: true })
Fs.writeFileSync(Path.join(dest, 'stat'),
  'cpu  100 0 50 10000 25 0 25 0 0 0\n' +
  'cpu0 50 0 25 5000 12 0 12 0 0 0\n' +
  'cpu1 50 0 25 5000 13 0 13 0 0 0\n' +
  'intr 0\nctxt 0\nbtime 1700000000\nprocesses 1\nprocs_running 1\nprocs_blocked 0\n')
Fs.writeFileSync(Path.join(dest, 'loadavg'), '0.25 0.50 0.75 1/1024 4567\n')
Fs.writeFileSync(Path.join(dest, 'meminfo'),
  'MemTotal:       4096000 kB\n' +
  'MemFree:        1024000 kB\n' +
  'MemAvailable:   2048000 kB\n' +
  'Buffers:         102400 kB\n' +
  'Cached:          512000 kB\n' +
  'SwapTotal:       102400 kB\n' +
  'SwapFree:         51200 kB\n')
Fs.writeFileSync(Path.join(dest, 'uptime'), '100.50 90.10\n')

for (let i = 0; i < count; i++) {
  const pid = 1000 + i
  const comm = 'proc-' + pid
  const state = pid % 37 === 0 ? 'R' : (pid % 101 === 0 ? 'Z' : 'S')
  const utime = pid % 50
  const stime = pid % 7
  const starttime = 500 + pid
  const threads = 1 + (pid % 8)
  const rssPages = (pid % 64) + 1
  const dir = Path.join(dest, String(pid))

  Fs.mkdirSync(dir, { recursive: true })
  Fs.writeFileSync(Path.join(dir, 'stat'),
    statLine(pid, comm, state, 1, utime, stime, threads, starttime, rssPages) + '\n')
  Fs.writeFileSync(Path.join(dir, 'statm'),
    `${rssPages * 4} ${rssPages} 0 0 0 0 0\n`)
  Fs.writeFileSync(Path.join(dir, 'status'),
    `Name:\t${comm}\nUid:\t0\t0\t0\t0\nState:\t${state} (synthetic)\nVmRSS:\t ${rssPages * 4} kB\n`)
  Fs.writeFileSync(Path.join(dir, 'comm'), comm + '\n')
  Fs.writeFileSync(Path.join(dir, 'environ'),
    `TRICH_SECRET_SHOULD_NOT_BE_READ=procfs-large-${pid}-ENV-DECOY\n`)
  Fs.writeFileSync(Path.join(dir, 'cmdline'),
    `proc-${pid}\u0000--password=TRICH_SECRET_SHOULD_NOT_BE_READ-cmdline-decoy\n`)
}
